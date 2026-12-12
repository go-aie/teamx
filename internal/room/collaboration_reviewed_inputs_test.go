package room

import (
	"strings"
	"testing"
	"time"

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
	_, d, e := reviewedRoomSnapshot(t)
	if final {
		d.Integration = e.Assignment.Task
		d.CodePolicy.SubtaskMergeMode = collaboration.SubtaskMergeAuto
		d.CodePolicy.Target, d.CodePolicy.Epic = d.CodePolicy.Epic, d.CodePolicy.Target
		d.CodePolicy.Authorization.MergeFinal = false
	}
	h, session := unifiedReaderFixture(t, 0)
	svc := session.service
	d.Lead = session.storage.id
	e.Assignment.Worker.RoomIdentity = h.id
	e.CodeReviews[0].Assignment = e.Assignment
	a := e.Acceptances[0]
	a.Verifier = &d.Lead
	a.Reviewer = "agent:" + d.Lead.AgentID + "/" + d.Lead.MembershipID
	a.Checks[0].Executor = a.Reviewer
	e.Acceptances = nil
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
	read := func(id string) {
		t.Helper()
		page := deliverRoom(t, session, inputstream.ReadRequest{Turn: session.execution.Turn, Stream: roomStreamRef(d.Lead), ID: id})
		if len(page.RoomEntries) != 1 || page.RoomEntries[0].Event == nil || page.RoomEntries[0].Event.Result != "assignment:"+e.Assignment.ID {
			t.Fatal(page)
		}
	}
	read("initial")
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
	read("after-handoff")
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
	e.CodeReviewObservation.MergeAllowed = false
	e.CodeReviewObservation.BlockReason = codeapi.NativeChecksFailed
	check("request_changes", 4)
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
	changes := *accepted
	changes.ID, changes.Decision = "rework", "changes_requested"
	changes.Checks = nil
	e.Acceptances = append(e.Acceptances, changes)
	check("request_changes", 7)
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
