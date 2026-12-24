package room

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/inputstream"
)

func TestCollaborationReviewedInputRecovery(t *testing.T) {
	t.Run("strict", func(t *testing.T) { checkReviewedInputs(t, false) })
	t.Run("auto-final", func(t *testing.T) { checkReviewedInputs(t, true) })
}

func checkReviewedInputs(t *testing.T, final bool) {
	h, session := unifiedReaderFixture(t, 0)
	svc := session.service
	d, e := reviewedDeliverySnapshot(t, session.storage.id)
	if final {
		d.Integration = e.Assignment.Task
		d.CodePolicy.SubtaskMergeMode = collaboration.SubtaskMergeAuto
		d.CodePolicy.Target, d.CodePolicy.Epic = d.CodePolicy.Epic, d.CodePolicy.Target
		d.CodePolicy.Authorization.MergeFinal = false
	}
	a := readyForReview(d, e)
	in := collaboration.ProgressInput{Definition: d, Assignments: []collaboration.Assignment{e.Assignment}, Scope: taskapi.Observation{Root: d.Root}}
	for _, ref := range d.Tasks {
		in.Scope.Tasks = append(in.Scope.Tasks, taskapi.Task{Ref: ref, State: taskapi.Open, Kind: "code"})
	}
	check := func(action string, count uint64) {
		t.Helper()
		for range 2 {
			e.Revision++
			in.Now = time.Now().UTC()
			in.Scope.ObservedAt = in.Now
			if e.CodeReviewObservation != nil {
				e.CodeReviewObservation.Snapshot.ObservedAt = in.Now
			}
			in.Executions = []collaboration.Execution{e}
			progress := collaboration.ProjectProgress(in)
			var next collaboration.ProgressNext
			for _, p := range progress.Tasks {
				if p.Task == e.Assignment.Task {
					next = p.Next
				}
			}
			g := localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
			if g == nil || g.Action != action || next.Action != action || g.Owner != next.Owner || g.CodeReferences != next.CodeReferences || g.AssignmentID != e.Assignment.ID || next.AssignmentID != e.Assignment.ID || next.DeliveryID != e.DeliveryID {
				t.Fatalf("want %s, guidance %+v next %+v", action, g, next)
			}
			if action == "verify_delivery" && next.ReviewRequestID != "auto-room-review" {
				t.Fatal(next)
			}
			if err := svc.syncReviewedInputs(h.ctx, in, progress); err != nil {
				t.Fatal(err)
			}
			if got := h.list(t).LatestSeq; got != count {
				t.Fatalf("%s: got %d events, want %d", action, got, count)
			}
		}
	}
	// No delivery callback was received. Recover through the dispatcher and
	// consume the original receipt before the service takes over.
	check("verify_delivery", 1)
	read := func(id string, want ...string) {
		t.Helper()
		page := deliverRoom(t, session, inputstream.ReadRequest{Turn: session.execution.Turn, Stream: roomStreamRef(d.Lead), ID: id})
		if len(page.RoomEntries) != 1 || page.RoomEntries[0].Event == nil || page.RoomEntries[0].Event.Result != "assignment:"+e.Assignment.ID {
			t.Fatal(page)
		}
		text := page.RoomEntries[0].Text
		for _, part := range append(want, "Assignment "+e.Assignment.ID, "lead/", "delivery_id="+fmt.Sprintf("%q", e.DeliveryID), "Snapshot only") {
			if !strings.Contains(text, part) {
				t.Fatalf("%s missing %q: %s", id, part, text)
			}
		}
		for _, private := range []string{"Check current guidance", "fixture://", "Controlled independent", "author test output"} {
			if strings.Contains(text, private) {
				t.Fatal(text)
			}
		}
	}
	read("initial", "verify_delivery", `pr_request_id="auto-room-review"`, `commit="`+e.Delivery.Commit+`"`, "unverified_count=0")
	if err := finishContinuationTest(h, session, "completed"); err != nil {
		t.Fatal(err)
	}
	e.Acceptances = []collaboration.Acceptance{a}
	check("reviewed_submit", 1)
	e.CodeTransitions = []collaboration.CodeTransition{{State: "applied", Request: taskapi.AuthorityTransition{Action: taskapi.EnterReview}, Basis: collaboration.CodeActionBasis{Kind: "reviewed", Actor: "service", DeliveryID: e.DeliveryID, DeliveryDigest: a.DeliveryDigest, AcceptanceID: a.ID}}}
	e.Phase, e.LocalSettled = "awaiting_review", true
	e.CodeReviewObservation = &codeapi.ReviewObservation{Snapshot: a.Subject.Snapshot, BlockReason: codeapi.NativeChecksPending}
	check("await_native_checks", 1)
	e.CodeReviewObservation.BlockReason = codeapi.NativeApprovalRequired
	check("await_native_approval", 1)
	// Lose the first publication opportunity, restart the Room and rebuild
	// the actionable input without another worker message or human prompt.
	h.reload(t, true)
	svc.room, svc.store = h.addr, h.store
	var err error
	session.storage, err = h.store.openPlatformInputStorage(d.Lead, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	e.CodeReviewObservation.BlockReason = ""
	e.CodeReviewObservation.MergeAllowed = true
	check("verify_delivery", 2)
	session = nextHistoryTurn(t, h, session)
	read("after-handoff", `ready="ready"`, "reusable=[0]", "independent_execution", a.Reviewer, "without rerunning unchanged tests", "separate accepted author verdict")
	check("verify_delivery", 2)
	if h.list(t).Members[1].UnreadCount != 0 {
		t.Fatal("wrong audience")
	}
	a.ID, a.Decision = "accepted", "accepted"
	e.Acceptances = append(e.Acceptances, a)
	// A final task still requires authorization even under auto. Grant
	// recovery and a gate refresh must not publish two Lead inputs.
	if final {
		check("authorize_final_merge", 2)
		e.FinalAuthorization = &collaboration.FinalMergeAuthorization{ID: "grant", CreatedAt: time.Now(), AssignmentID: e.Assignment.ID, Target: d.CodePolicy.Target, Source: h.id, SourceSeq: 42, By: d.CodePolicy.Authorization.HumanID}
		if err := (&roomManager{}).notifyCollaborationFinalAuthorization(h.ctx, svc, d, e); err != nil {
			t.Fatal(err)
		}
	}
	check("merge", 3)
	read("merge", "lead/merge ", `acceptance_id="accepted"`, fmt.Sprintf("revision=%d ", e.Revision-1), "rechecked on write", "Keep stderr separate")
	if final {
		grant := e.FinalAuthorization
		e.FinalAuthorization = nil
		check("authorize_final_merge", 3)
		e.FinalAuthorization = grant
	}
	e.CodeReviewObservation.MergeAllowed = false
	e.CodeReviewObservation.BlockReason = codeapi.NativeChecksFailed
	check("request_changes", 4)
	read("changes", "request_changes", codeapi.NativeChecksFailed)
	e.CodeReviewObservation.MergeAllowed = true
	e.CodeReviewObservation.BlockReason = ""
	check("merge", 4)
	s := a.Subject.Snapshot
	result := s.Head
	result.ID = strings.Repeat("d", 40)
	e.CodeMerges = []collaboration.CodeMerge{{
		Assignment: e.Assignment,
		Basis:      collaboration.CodeActionBasis{Kind: "reviewed", Actor: "verifier", AcceptanceID: a.ID, DeliveryID: e.DeliveryID, DeliveryDigest: a.DeliveryDigest, Epoch: a.Epoch},
		Input:      collaboration.MergeInput{DeliveryID: e.DeliveryID, AcceptanceID: a.ID},
		Request:    codeapi.MergeRequest{RequestID: "merge", Expected: s}, State: codeapi.MergeApplied,
		Receipt: &codeapi.MergeResult{RequestID: "merge", Snapshot: s, State: codeapi.MergeApplied, Result: &result, AuthorHead: s.Head}}}
	check("verify_merge_result", 5)
	read("result", "verify_merge_result", `merge_request_id="merge"`, `stage=merge_result`, `commit="`+result.ID+`"`)
	a.ID = "result"
	a.Subject = &codeapi.VerificationSubject{Stage: codeapi.VerifyResult, Snapshot: s, Version: result, MergeRequestID: "merge"}
	a.Checks = append([]collaboration.AcceptanceCheck(nil), a.Checks...)
	a.Checks[0].Commit = result.ID
	e.Acceptances = append(e.Acceptances, a)
	check("reviewed_finish", 5)
	// Only the post-handoff verdict used the old target. Losing it must
	// generate a fresh verification input despite the original ready receipt.
	e.CodeMerges = nil
	e.Acceptances = e.Acceptances[:2]
	accepted := &e.Acceptances[1]
	accepted.Checks = append([]collaboration.AcceptanceCheck(nil), accepted.Checks...)
	accepted.Checks[0].TargetInput = true
	e.CodeReviewObservation.Snapshot.Target.Version.ID = "advanced"
	check("verify_delivery", 6)
	read("reverify", "prior verdict", `ready="ready"`, "reusable=[0]")
	if final {
		// A confirmed pause can invalidate acceptance without changing the PR.
		// The old verification receipt must not suppress the resumed review.
		e.AcceptanceEpoch++
		e.FinalAuthorization = nil
		e.Phase, e.Paused = "paused", true
		in.Executions = []collaboration.Execution{e}
		if err := svc.syncReviewedInputs(h.ctx, in, collaboration.ProjectProgress(in)); err != nil {
			t.Fatal(err)
		}
		if h.list(t).LatestSeq != 6 {
			t.Fatal("review dispatched during pause")
		}
		e.Phase, e.Paused = "awaiting_review", false
		check("verify_delivery", 7)
		renewed := *accepted
		renewed.Checks = append([]collaboration.AcceptanceCheck(nil), renewed.Checks...)
		renewed.Checks[0].TargetInput = false
		renewed.ID, renewed.Epoch = "renewed", e.AcceptanceEpoch
		e.Acceptances = append(e.Acceptances, renewed)
		check("authorize_final_merge", 7)
	} else {
		changes := *accepted
		changes.ID, changes.Decision = "rework", "changes_requested"
		changes.Checks = nil
		e.Acceptances = append(e.Acceptances, changes)
		check("request_changes", 7)
	}
}

// ProjectProgress owns the complete native and local evidence checks. Exercise
// the Room consumer even after the final Runner has been retired.
func TestCollaborationReviewedSummaryInput(t *testing.T) {
	h, session := unifiedReaderFixture(t, 0)
	task := taskapi.TaskRef{NativeID: "final"}
	d := collaboration.Definition{Version: 4, Lead: session.storage.id, Integration: task, Tasks: []taskapi.TaskRef{task}, CodePolicy: &collaboration.CodePolicy{Version: collaboration.CodePolicyVersion, SubtaskMergeMode: collaboration.SubtaskMergeAuto}}
	e := collaboration.Execution{Version: 5, Assignment: collaboration.Assignment{ID: "archived", Task: task, Phase: "archived"}, DeliveryID: "delivery", Delivery: &taskapi.Delivery{}, DeliveryAt: time.Now(), FinishID: "close", Phase: "completed", LocalSettled: true}
	in := collaboration.ProgressInput{Definition: d, Executions: []collaboration.Execution{e}}
	check := func(stage string, want uint64) {
		t.Helper()
		p := collaboration.Progress{Tasks: []collaboration.TaskProgress{{AssignmentID: e.Assignment.ID, Task: task, Stage: stage}}}
		if err := session.service.syncReviewedInputs(h.ctx, in, p); err != nil {
			t.Fatal(err)
		}
		if h.list(t).LatestSeq != want {
			t.Fatal(stage, h.list(t))
		}
	}
	check("source_completed_awaiting_settlement", 0)
	in.Definition.Integration = taskapi.TaskRef{NativeID: "another"}
	check("completed", 0)
	in.Definition = d
	check("completed", 1)
	check("completed", 1)
}

func TestCollaborationReviewedDeliveryReplay(t *testing.T) {
	h, session := unifiedReaderFixture(t, 0)
	svc := session.service
	d, e := reviewedDeliverySnapshot(t, session.storage.id)
	send := func() {
		t.Helper()
		if err := svc.collaborationDeliveryReady(h.ctx, d, e, nil); err != nil {
			t.Fatal(err)
		}
	}
	e.Paused = true
	send()
	e.Paused = false
	if h.list(t).LatestSeq != 0 {
		t.Fatal("paused delivery woke Lead")
	}
	// A pre-upgrade receipt must remain readable with its original digest.
	event := RoomEvent{ID: collaborationDerivedID("delivery", e.DeliveryID, e.Assignment.ID), Kind: "delivery_ready", OperationID: e.DeliveryID, ResultVersion: 1, ResultRef: "assignment:" + e.Assignment.ID, Targets: []string{d.Lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}
	old := fmt.Sprintf("Assignment %s · verify_delivery. Inspect delivery %s and independently verify the exact author candidate.", e.Assignment.ID, e.DeliveryID)
	roomCall[PostReceipt](t, h, AppendRoomEvent{RoomIdentity: h.id, Event: event, Summary: old, CreatedAt: e.DeliveryAt})
	e.Revision++
	send()
	wrong := d
	wrong.Lead.MembershipID = "replacement"
	if err := svc.collaborationDeliveryReady(h.ctx, wrong, e, nil); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	// A replacement delivery must not retarget an unread notification.
	e.DeliveryID = "replacement"
	e.Delivery.Commit = strings.Repeat("a", 40)
	e.Delivery.ReviewSnapshot.Head.ID = e.Delivery.Commit
	e.CodeReviews[0].Snapshot = e.Delivery.ReviewSnapshot
	e.CodeReviews[0].Request.RequestID = "replacement-review"
	e.Delivery.Unverified = []string{"private material"}
	send()
	e.Revision++
	send()
	page := deliverRoom(t, session, inputstream.ReadRequest{Turn: session.execution.Turn, Stream: roomStreamRef(d.Lead), ID: "late"})
	if len(page.RoomEntries) != 2 || page.RoomEntries[0].Text != old {
		t.Fatal(page)
	}
	text := page.RoomEntries[1].Text
	for _, part := range []string{"replacement-review", e.Delivery.Commit, "unverified_count=1", "collaboration acceptance", "decision=ready_for_review", "status --assignment " + e.Assignment.ID} {
		if !strings.Contains(text, part) || strings.Contains(text, "private material") {
			t.Fatal(text)
		}
	}
}

func TestCollaborationReviewedInputEvidenceBoundaries(t *testing.T) {
	e := collaboration.Execution{Revision: 7, DeliveryID: "d", Delivery: &taskapi.Delivery{Commit: "author"}, Acceptances: []collaboration.Acceptance{
		{ID: "ready", AcceptanceInput: collaboration.AcceptanceInput{DeliveryID: "d", Checks: []collaboration.AcceptanceCheck{{Source: "manual", Executor: "private identity", Description: "private details"}}}},
	}}
	n := collaboration.ProgressNext{Owner: "lead", Action: "verify_delivery", AssignmentID: "task", CodeReferences: collaboration.CodeReferences{DeliveryID: "d", ReviewRequestID: "review"}}
	h := &collaboration.HandoffEvidence{AcceptanceID: "ready", Reason: "target_input_changed", Recheck: []int{0}, Pending: []int{1}}
	text := reviewedInputSummary(e, n, h, nil, nil)
	if strings.Contains(text, "private") || !strings.Contains(text, "recheck=[0] pending_unverified=[1] reason=target_input_changed") || !strings.Contains(text, "manual/executor-in-status") || strings.Contains(text, "without rerunning") {
		t.Fatal(text)
	}
	e.Assignment.Task = taskapi.TaskRef{Provider: "builtin", NativeID: "/integration"}
	tasks := []taskapi.Task{{Ref: taskapi.TaskRef{NativeID: "component"}, Acceptance: "component default"}, {Ref: e.Assignment.Task, Acceptance: "发布标签由用户书面决定"}}
	text = reviewedInputSummary(e, n, h, nil, tasks)
	if !strings.Contains(text, tasks[1].Acceptance) || strings.Contains(text, tasks[0].Acceptance) {
		t.Fatal(text)
	}
	tasks[1].Acceptance = strings.Repeat("要求", maxTextBytes)
	text = reviewedInputSummary(e, n, nil, nil, tasks)
	if !strings.Contains(text, "tasks material") || !strings.Contains(text, "blocks both ready_for_review and accepted") || strings.Contains(text, "要求") || len(text) > maxTextBytes {
		t.Fatal("incomplete frozen criteria", len(text))
	}
	n.Action = "verify_merge_result"
	n.CodeReferences = collaboration.CodeReferences{DeliveryID: "d", MergeRequestID: "original"}
	e.CodeMerges = []collaboration.CodeMerge{{Input: collaboration.MergeInput{DeliveryID: "d"}, Request: codeapi.MergeRequest{RequestID: "original"}, State: codeapi.MergeApplied, Receipt: &codeapi.MergeResult{RequestID: "other", State: codeapi.MergeApplied, Result: &codeapi.VersionRef{ID: "unrelated"}}}}
	text = reviewedInputSummary(e, n, nil, nil, nil)
	if strings.Contains(text, "unrelated") || !strings.Contains(text, "Read missing evidence in collaboration status --assignment task") {
		t.Fatal(text)
	}
	n.Action = "report_result"
	text = reviewedInputSummary(e, n, nil, nil, nil)
	if !strings.Contains(text, "in overview before reporting") || !strings.Contains(text, "accepted independent merge_result checks for the same commit and unchanged verification conditions") || strings.Contains(text, "unrelated") {
		t.Fatal(text)
	}
}

func TestCollaborationReviewedRetryAfterConsumedInput(t *testing.T) {
	h, session := unifiedReaderFixtureWithTimeout(t, 0, 30*time.Second)
	svc := session.service
	task := taskapi.TaskRef{NativeID: "final"}
	d := collaboration.Definition{Version: 4, Lead: session.storage.id, Integration: task, Tasks: []taskapi.TaskRef{task}, CodePolicy: &collaboration.CodePolicy{Version: collaboration.CodePolicyVersion, SubtaskMergeMode: collaboration.SubtaskMergeAuto}}
	e := collaboration.Execution{Version: 5, Assignment: collaboration.Assignment{ID: "original", Task: task}, DeliveryID: "delivery", Delivery: &taskapi.Delivery{}, DeliveryAt: time.Now(), Phase: "awaiting_review", LocalSettled: true}
	n := collaboration.ProgressNext{Owner: "lead", Action: "verify_delivery", AssignmentID: e.Assignment.ID, CodeReferences: collaboration.CodeReferences{DeliveryID: e.DeliveryID}}
	progress := collaboration.Progress{Tasks: []collaboration.TaskProgress{{AssignmentID: e.Assignment.ID, Task: e.Assignment.Task, Next: n}}}
	in := collaboration.ProgressInput{Definition: d}
	check := func(want uint64) {
		t.Helper()
		in.Executions = []collaboration.Execution{e}
		for range 2 {
			if err := svc.syncReviewedInputs(h.ctx, in, progress); err != nil {
				t.Fatal(err)
			}
			if got := h.list(t).LatestSeq; got != want {
				t.Fatalf("got %d inputs want %d", got, want)
			}
		}
	}
	check(1)
	deliverRoom(t, session, inputstream.ReadRequest{Turn: session.execution.Turn, Stream: roomStreamRef(d.Lead), ID: "first"})
	if err := finishContinuationTest(h, session, "completed"); err != nil {
		t.Fatal(err)
	}
	e.AcceptanceRetry = &collaboration.AcceptanceRetry{ID: "original", Phase: e.Phase, DeliveryID: e.DeliveryID, Control: e.ControlRevision, Epoch: e.AcceptanceEpoch, Count: len(e.Acceptances)}
	check(1)
	attach := func() {
		target, err := h.rt.Spawn(&notificationObserver{Identity: d.Lead})
		if err != nil {
			t.Fatal(err)
		}
		svc.targets = map[string]actorx.Addr{d.Lead.MembershipID: target}
	}
	attach()
	e.Paused = true
	check(1)
	e.Paused = false
	check(2)
	h.reload(t, true)
	svc.room, svc.store = h.addr, h.store
	attach()
	check(2)
	e.Acceptances = append(e.Acceptances, collaboration.Acceptance{ID: "original"})
	e.AcceptanceRetry.ID = "stale"
	check(2)
}
