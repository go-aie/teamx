package room

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationExecutionGuidanceLocalFacts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		e         collaboration.Execution
		c         collaborationControl
		owner, id string
	}{
		{name: "ordinary running has no extra prerequisite", e: collaboration.Execution{Phase: "running"}},
		{name: "error text alone proves no current block", e: collaboration.Execution{Phase: "running", Error: "historical failure text"}},
		{name: "delivery alone proves no acceptance", e: collaboration.Execution{Phase: "delivery_ready", DeliveryID: "delivery", Delivery: &taskapi.Delivery{Unverified: []string{"actual check"}}}},
		{name: "unknown keeps original operation during pause", e: collaboration.Execution{Phase: "outcome_unknown", PendingID: "original-write", Paused: true}, owner: "operator", id: "original-write"},
		{name: "unknown review keeps original operation after stop", e: collaboration.Execution{StopRequested: true, StopID: "original-stop", CodeReviews: []collaboration.CodeReview{{State: "unknown", Request: codeapi.ReviewWrite{RequestID: "original-review"}}}}, owner: "operator", id: "original-review"},
		{name: "unknown merge survives end", e: collaboration.Execution{CodeMerges: []collaboration.CodeMerge{{State: codeapi.MergeUnknown, Request: codeapi.MergeRequest{RequestID: "original-merge"}}}}, c: collaborationControl{Ended: true}, owner: "operator", id: "original-merge"},
		{name: "pending native completion", e: collaboration.Execution{CodeCompletion: &collaboration.CodeCompletion{State: "pending", Request: taskapi.CompletionRequest{RequestID: "original-completion"}}}, owner: "operator", id: "original-completion"},
		{name: "rejected completion cannot be replayed", e: collaboration.Execution{CodeCompletion: &collaboration.CodeCompletion{State: "not_applied", Request: taskapi.CompletionRequest{RequestID: "rejected"}}}, owner: "operator", id: "rejected"},
		{name: "planned completion retains original finish", e: collaboration.Execution{CodeCompletion: &collaboration.CodeCompletion{State: "planned", Request: taskapi.CompletionRequest{RequestID: "original-completion"}}}, owner: "lead", id: "original-completion"},
		{name: "planned transition awaits original owner", e: collaboration.Execution{CodeTransitions: []collaboration.CodeTransition{{State: "planned", Request: taskapi.AuthorityTransition{RequestID: "original-transition"}}}}, owner: "none", id: "original-transition"},
		{name: "confirmed completion awaiting settlement", e: collaboration.Execution{Phase: "finalizing", CodeCompletion: &collaboration.CodeCompletion{State: "applied", Receipt: &taskapi.CompletionObservation{}, Request: taskapi.CompletionRequest{RequestID: "original-completion"}}}, owner: "lead", id: "original-completion"},
		{name: "finalizing prewrite failure", e: collaboration.Execution{Phase: "finalizing", FinishID: "original-finish", FinishReceipts: map[string]collaboration.FinishReceipt{"original-finish": {FailureStage: "verification"}}}, owner: "lead", id: "original-finish"},
		{name: "finalizing native started", e: collaboration.Execution{Phase: "finalizing", FinishID: "original-finish", FinishReceipts: map[string]collaboration.FinishReceipt{"original-finish": {NativeStarted: true}}}, owner: "none", id: "original-finish"},
		{name: "paused", e: collaboration.Execution{Paused: true, ControlPending: "original-control"}, owner: "operator", id: "original-control"},
		{name: "global pause", c: collaborationControl{Paused: true}, owner: "operator"},
		{name: "ended", c: collaborationControl{Ended: true}, owner: "operator"},
		{name: "task stopped", c: collaborationControl{Stopped: []taskapi.TaskRef{{}}}, owner: "operator"},
		{name: "archived", e: collaboration.Execution{Assignment: collaboration.Assignment{Phase: "archived"}}, owner: "operator"},
		{name: "submitted is only end of author attempt", e: collaboration.Execution{Phase: "submitted", FinishID: "submit"}, owner: "operator", id: "submit"},
		{name: "completed still needs local settlement", e: collaboration.Execution{Phase: "completed", FinishID: "finish"}, owner: "operator", id: "finish"},
		{name: "completed and settled needs no new action", e: collaboration.Execution{Phase: "completed", LocalSettled: true, FinishID: "finish", FinishReceipts: map[string]collaboration.FinishReceipt{"finish": {Done: true}}}, owner: "none", id: "finish"},
		{name: "revoked responsibility", e: collaboration.Execution{Phase: "blocked", RecoveryFailure: &codeapi.Failure{Reason: "permission_denied"}}, owner: "operator"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, _ := json.Marshal(tc.e)
			v := tc.e.View()
			v.Guidance = localCollaborationExecutionGuidance(tc.e, v, tc.c, collaboration.Definition{})
			if tc.owner == "" {
				if v.Guidance != nil {
					t.Fatal("unnecessary guidance", v.Guidance)
				}
			} else if v.Guidance == nil || v.Guidance.Owner != tc.owner || v.Guidance.OperationID != tc.id || v.Guidance.Hint == "" {
				t.Fatal("lost original owner or operation", v.Guidance)
			}
			after, _ := json.Marshal(tc.e)
			if !bytes.Equal(before, after) {
				t.Fatal("guidance mutated durable facts")
			}
			for _, projection := range []any{v, compactCollaborationExecution(v, "")} {
				body, err := json.Marshal(projection)
				var got collaboration.ExecutionView
				if err != nil || json.Unmarshal(body, &got) != nil || !reflect.DeepEqual(got.Guidance, v.Guidance) {
					t.Fatal("projection lost guidance", err)
				}
			}
		})
	}
}

func TestCollaborationExecutionGuidanceRejectedManagedPublication(t *testing.T) {
	e := collaboration.Execution{
		Phase: "running", ManagedCommit: true,
		DeliverySubmissions: []collaboration.DeliverySubmission{
			{ID: "first", PublicationID: "p1", Managed: &collaboration.CommitIntent{State: "committed", Result: "head"}},
		},
		CodePublications: []collaboration.CodePublication{{Request: codeapi.PublishRequest{RequestID: "p1"}, State: "not_applied"}},
	}
	guide := func() *collaboration.ExecutionGuidance {
		return localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, collaboration.Definition{})
	}
	if g := guide(); g == nil || g.Owner != "worker" || g.OperationID != "first" || !strings.Contains(g.Hint, "paths:[]") {
		t.Fatal(g)
	}
	e.DeliverySubmissions = append(e.DeliverySubmissions, collaboration.DeliverySubmission{ID: "retry", PublicationID: "p2", Managed: &collaboration.CommitIntent{State: "committed", Result: "head"}})
	if g := guide(); g == nil || g.Owner != "service" || g.OperationID != "retry" {
		t.Fatal(g)
	}
}

func TestCollaborationExecutionGuidanceKeepsAllUnresolvedReceipts(t *testing.T) {
	e := collaboration.Execution{
		CodePublications: []collaboration.CodePublication{{State: "unknown", Request: codeapi.PublishRequest{RequestID: "publication"}}},
		CodeReviews:      []collaboration.CodeReview{{State: "unknown", Request: codeapi.ReviewWrite{RequestID: "review"}}},
		CodeMerges:       []collaboration.CodeMerge{{State: codeapi.MergeUnknown, Request: codeapi.MergeRequest{RequestID: "merge"}}},
		CodeTransitions:  []collaboration.CodeTransition{{State: "pending", Request: taskapi.AuthorityTransition{RequestID: "transition"}}},
		FinishReceipts:   map[string]collaboration.FinishReceipt{"finish": {}},
	}
	v := e.View()
	v.Guidance = localCollaborationExecutionGuidance(e, v, collaborationControl{}, collaboration.Definition{})
	body, _ := json.Marshal(compactCollaborationExecution(v, ""))
	var got collaboration.ExecutionView
	if err := json.Unmarshal(body, &got); err != nil || len(got.Publications) != 1 || len(got.CodeReviews) != 1 || len(got.CodeMerges) != 1 || len(got.CodeTransitions) != 1 || len(got.FinishReceipts) != 1 || got.Guidance.OperationID != "transition" {
		t.Fatal("a short hint hid another unresolved operation", string(body), err)
	}
}

func TestCollaborationExecutionGuidanceAuthenticatedCLI(t *testing.T) {
	parallelFixtureTest(t)
	m, req, svc := collaborationDiagnosticFixture(t)
	runner := svc.collaborationExecution(req.AssignmentID)
	before := runner.Snapshot()
	req.OperationID, req.ExpectedRevision = "guidance-acceptance", before.Revision
	req.Acceptance = &collaboration.AcceptanceInput{DeliveryID: before.DeliveryID, DeliveryDigest: collaboration.DeliveryDigest(before.Assignment.Task, before.Delivery), Decision: "accepted", Summary: "Actual fixture conclusion", Checks: []collaboration.AcceptanceCheck{{Commit: before.Delivery.Commit, Description: "Actual controlled check", Result: "passed", Source: "manual", Executor: "operator", Required: true, Evidence: []string{"fixture://actual-check"}}}}
	saved := collaborationExecutionOperation(t, m, "acceptance", req)
	if saved.Guidance == nil || saved.Guidance.Owner != "lead" || saved.Guidance.OperationID != "" || saved.Guidance.AcceptanceID != req.OperationID || saved.CurrentAcceptanceID != req.OperationID || saved.Phase != "delivery_ready" {
		t.Fatal("acceptance must explain remaining finish without completing it", saved)
	}
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	binary := productionFixtureCLI(t)
	for _, paused := range []bool{false, true} {
		if paused {
			m.mu.Lock()
			c, err := m.loadCollaborationControl(req.RoomIdentity)
			if err == nil {
				c.Paused = true
				c.Revision++
				err = m.saveCollaborationControl(c)
			}
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, detail := range []bool{false, true} {
			args := []string{"collaboration", "status", "--assignment", req.AssignmentID}
			if detail {
				args = append(args, "--detail")
			}
			command := exec.CommandContext(t.Context(), binary, args...)
			command.Env = os.Environ()
			for k, v := range env {
				command.Env = append(command.Env, k+"="+v)
			}
			var stderr bytes.Buffer
			command.Stderr = &stderr
			body, err := command.Output()
			var got collaboration.ExecutionView
			if err != nil || stderr.Len() != 0 || json.Unmarshal(body, &got) != nil || got.Guidance == nil || !got.DeliveryAccepted || got.CurrentAcceptanceID != req.OperationID {
				t.Fatal(string(body), stderr.String(), err)
			}
			if paused && (got.Guidance.Owner != "operator" || strings.Contains(got.Guidance.Hint, "existing finish path")) {
				t.Fatal("pause must take priority over finish", got.Guidance)
			}
			if !paused && !reflect.DeepEqual(got.Guidance, saved.Guidance) {
				t.Fatal("CLI changed service guidance", got.Guidance)
			}
		}
	}
	foreign := req
	foreign.Caller.MembershipID = "foreign-member"
	w := managerHTTP(m, "/v1/collaboration/status", foreign)
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "guidance") {
		t.Fatal("guidance leaked before identity checks", w.Code, w.Body.String())
	}
	// Worker access remains confined to its original Assignment, without Lead overview.
	worker := req
	worker.Caller = agentCallerIdentity(before.Assignment.Worker)
	w = managerHTTP(m, "/v1/collaboration/status", worker)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "guidance") {
		t.Fatal(w.Code, w.Body.String())
	}
	worker.AssignmentID = strings.Repeat("f", 32)
	w = managerHTTP(m, "/v1/collaboration/status", worker)
	if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "guidance") {
		t.Fatal("peer information leaked", w.Code, w.Body.String())
	}
	after := runner.Snapshot()
	if after.FinishID != "" || len(after.FinishReceipts) != 0 || len(after.Acceptances) != 1 || after.Phase != "delivery_ready" {
		t.Fatal("reading guidance advanced workflow", after.View())
	}
}

func TestCollaborationExecutionGuidanceControlReadFailure(t *testing.T) {
	parallelFixtureTest(t)
	m, req, _ := collaborationDiagnosticFixture(t)
	req = collaborationTestAccept(t, m, req)
	path := m.collaborationControlPath(req.RoomIdentity)
	original, readErr := os.ReadFile(path)
	t.Cleanup(func() {
		if os.IsNotExist(readErr) {
			_ = os.Remove(path)
		} else if readErr == nil {
			_ = os.WriteFile(path, original, 0600)
		}
	})
	if err := os.WriteFile(path, []byte("invalid control"), 0600); err != nil {
		t.Fatal(err)
	}
	w := managerHTTP(m, "/v1/collaboration/status", req)
	var got collaboration.ExecutionView
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Guidance != nil || got.DeliveryID == "" {
		t.Fatal("uncertain controls must omit guidance while retaining readable receipts", w.Code, w.Body.String())
	}
}

func TestCollaborationExecutionGuidanceAuthorConclusionIsNotFinish(t *testing.T) {
	parallelFixtureTest(t)
	m, svc, req, backend := collaborationAcceptanceInputFixture(t)
	e := svc.collaborationExecution(req.AssignmentID).Snapshot()
	req.OperationID, req.ExpectedRevision = "guidance-author-acceptance", e.Revision
	req.AcceptanceReference = &collaboration.AcceptanceReference{Stage: "author", ReviewRequestID: "acceptance-review", Commit: backend.commit}
	req.Acceptance = &collaboration.AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: e.View().DeliveryDigest, Decision: "ready_for_review", Summary: "Controlled author conclusion", Checks: []collaboration.AcceptanceCheck{{Commit: backend.commit, Description: "Controlled independent check", Result: "passed", Source: "independent_execution", Required: true, Evidence: []string{"fixture://independent-interface-only"}}}}
	v := collaborationExecutionOperation(t, m, "acceptance", req)
	// The stored code policy must guide handoff after ready_for_review.
	// An author conclusion never authorizes merge-result completion.
	if v.Guidance == nil || v.Guidance.Owner != "lead" || v.Guidance.Action != "submit_review" || v.Guidance.AcceptanceID != req.OperationID || v.Guidance.DeliveryID != e.DeliveryID || v.DeliveryAccepted || v.CurrentAcceptanceID != req.OperationID || v.Acceptances[0].Subject.Stage != codeapi.VerifyAuthor || len(v.FinishReceipts) != 0 {
		t.Fatal("author conclusion must guide review handoff without result finish", v.Guidance, v.DeliveryAccepted, v.CurrentAcceptanceID)
	}
}

func TestCollaborationExecutionGuidanceConfirmedWriteRemainsApplied(t *testing.T) {
	e := collaboration.Execution{Phase: "blocked", RecoveryFailure: &codeapi.Failure{Reason: "permission_denied"}, CodeMerges: []collaboration.CodeMerge{{State: codeapi.MergeApplied, Request: codeapi.MergeRequest{RequestID: "confirmed-merge"}, Receipt: &codeapi.MergeResult{Result: &codeapi.VersionRef{ID: "confirmed-result"}}}}}
	v := e.View()
	v.Guidance = localCollaborationExecutionGuidance(e, v, collaborationControl{}, collaboration.Definition{})
	body, _ := json.Marshal(compactCollaborationExecution(v, ""))
	var got collaboration.ExecutionView
	if err := json.Unmarshal(body, &got); err != nil || got.Guidance == nil || got.Guidance.Owner != "operator" || len(got.CodeMerges) != 1 || got.CodeMerges[0].State != codeapi.MergeApplied || got.CodeMerges[0].Receipt.Result.ID != "confirmed-result" || strings.Contains(got.Guidance.Hint, "is unresolved") {
		t.Fatal("blocked continuation lost confirmed result", string(body), err)
	}
}

func TestCollaborationExecutionGuidanceStrictCodeNext(t *testing.T) {
	for _, tc := range []struct {
		name, gate, owner, hint string
		control                 collaborationControl
	}{
		{name: "accepted author proceeds to merge", owner: "lead", hint: "existing managed merge entry"},
		{name: "checks wait", gate: codeapi.NativeChecksPending, owner: "external", hint: "queued or running"},
		{name: "checks failed", gate: codeapi.NativeChecksFailed, owner: "lead", hint: "formal request_changes"},
		{name: "approval does not name the initiator", gate: codeapi.NativeApprovalRequired, owner: "external", hint: "approver is unknown"},
		{name: "unknown", gate: codeapi.NativeGateUnknown, owner: "external", hint: "not a request for human approval"},
		{name: "pause before merge", control: collaborationControl{Paused: true}, owner: "operator", hint: "Original controls block continuation"},
		{name: "end before merge", control: collaborationControl{Ended: true}, owner: "operator", hint: "stopped or ending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{NativeID: "23"}, Head: codeapi.VersionRef{ID: "author"}, Token: "1", State: codeapi.ReviewOpen, ObservedAt: time.Now()}
			e := collaboration.Execution{Phase: "awaiting_review", LocalSettled: true, DeliveryID: "delivery", Delivery: &taskapi.Delivery{Commit: "author"}, CodeReviews: []collaboration.CodeReview{{State: "saved", Snapshot: &s}}, CodeReviewObservation: &codeapi.ReviewObservation{Snapshot: s, MergeAllowed: true}, CodeTransitions: []collaboration.CodeTransition{{State: "applied", Request: taskapi.AuthorityTransition{Action: taskapi.EnterReview}}}}
			e.Assignment.Task.NativeID = "ordinary-subtask"
			e.Acceptances = []collaboration.Acceptance{{ID: "independent-author", AcceptanceInput: collaboration.AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: collaboration.DeliveryDigest(e.Assignment.Task, e.Delivery), Decision: "accepted", Subject: &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: s, Version: s.Head}}}}
			d := collaboration.Definition{CodePolicy: &collaboration.CodePolicy{Authorization: collaboration.CodeAuthorization{MergeEpic: true}}}
			if tc.gate != "" {
				e.CodeReviewObservation.MergeAllowed = false
				state := "waiting"
				if tc.gate == codeapi.NativeGateUnknown {
					state = "unknown"
				} else if tc.gate == codeapi.NativeChecksFailed {
					state = "failed"
				}
				e.CodeReviewObservation.Gates = []codeapi.ReviewGate{{Code: tc.gate, State: state}}
			}
			v := e.View()
			g := localCollaborationExecutionGuidance(e, v, tc.control, d)
			if g == nil || g.Owner != tc.owner || !strings.Contains(g.Hint, tc.hint) || strings.Contains(g.Hint, "existing finish path") {
				t.Fatal(g)
			}
			if tc.gate == "" && !tc.control.Paused && !tc.control.Ended && (g.OperationID != "" || g.AcceptanceID != "independent-author") {
				t.Fatal("author acceptance ID lost", g)
			}
		})
	}
}

// Seed the delivered candidate for projection and replay. Input tests supply
// the actual Room member so the review and its verifier share that identity.
func reviewedDeliverySnapshot(t *testing.T, lead MemberIdentity) (collaboration.Definition, collaboration.Execution) {
	t.Helper()
	root := taskapi.TaskRef{Provider: "fixture", Instance: "tasks", Scope: "project", NativeID: "epic"}
	task, final := root, root
	task.NativeID, final.NativeID = "change", "final"
	source := RoomIdentity{RoomID: "source", RoomInstance: "original"}
	p := roomCodePolicy(collaborationCreateRequest{Caller: humanCaller, collaborationSelection: collaborationSelection{Root: root, Source: source, SourceSeq: 1}})
	d := collaboration.Definition{
		Version: collaboration.CodeDefinitionVersion, ID: "reviewed", Source: source, SourceSeq: 1, Lead: lead,
		Root: root, Integration: final, Tasks: []taskapi.TaskRef{root, task, final}, MaxParallelWorkers: 1,
		CodePolicy: p, BranchScope: []string{p.TaskBranchPrefix + "*"}, OperationScope: []string{"code-workflow"},
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	worker := MemberIdentity{RoomIdentity: lead.RoomIdentity, AgentID: "worker", MembershipID: "worker-member"}
	assignment := collaboration.Assignment{ID: "assignment-1", Task: task, Worker: worker, Phase: "prepared", Preset: "developer", PrepareID: "prepare"}
	binding := p.Bindings.Review
	now := time.Now().UTC()
	snapshot := codeapi.ReviewSnapshot{
		Review: codeapi.ReviewRef{Provider: binding.Provider, Instance: binding.Instance, Scope: binding.Scope, Repository: binding.Repository, NativeID: "review-1"},
		Head:   codeapi.VersionRef{Repository: binding.Repository, ID: strings.Repeat("b", 40)},
		Target: codeapi.BranchHead{Branch: p.Epic, Version: codeapi.VersionRef{Repository: binding.Repository, ID: strings.Repeat("a", 40)}},
		Token:  "candidate", State: codeapi.ReviewOpen, ObservedAt: now,
	}
	candidate := snapshot
	delivery := &taskapi.Delivery{
		PublicationID: "auto-room-publish", ReviewSnapshot: &candidate, Commit: snapshot.Head.ID, Base: snapshot.Target.Version.ID,
		Branch: p.TaskBranchPrefix + task.NativeID, Changes: []string{"one.txt"}, VerificationRefs: []string{"author check"},
		AuthorChecks: []taskapi.AuthorCheck{{Commit: snapshot.Head.ID, Description: "Check actual change", Result: "passed", Required: true, Evidence: []string{"author test output"}}},
	}
	e := collaboration.Execution{
		Version: 5, Revision: 7, Assignment: assignment, StartID: "start", Phase: "delivery_ready",
		DeliveryID: "auto-room-delivery", Delivery: delivery, DeliveryAt: now,
		CodeReviews: []collaboration.CodeReview{{Assignment: assignment, State: "saved", Snapshot: &snapshot,
			Input: collaboration.ReviewInput{PublicationID: delivery.PublicationID}, Request: codeapi.ReviewWrite{RequestID: "auto-room-review"}}},
	}
	return d, e
}

func reviewedRoomSnapshot(t *testing.T) (collaboration.Definition, collaboration.Execution) {
	t.Helper()
	lead := MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "room", RoomInstance: "original"}, AgentID: "lead", MembershipID: "lead-member"}
	d, e := reviewedDeliverySnapshot(t, lead)
	e.Acceptances = []collaboration.Acceptance{readyForReview(d, e)}
	return d, e
}

// Build the future workflow only on a detached snapshot. The Room and the
// running dispatcher keep their original definition and execution formats.
func liveReviewedRoomSnapshot(t *testing.T) (*service, collaboration.Definition, collaboration.Execution) {
	t.Helper()
	_, svc, _, r, d, b := automaticRoomFixture(t)
	deliverAutomaticRoom(t, r, b, false)
	e := r.Snapshot()
	policy := *d.CodePolicy
	policy.SubtaskMergeMode = collaboration.SubtaskMergeLeadReview
	d.CodePolicy = &policy
	d.Version, e.Version = 4, 5
	e.Acceptances = []collaboration.Acceptance{readyForReview(d, e)}
	return svc, d, e
}

func readyForReview(d collaboration.Definition, e collaboration.Execution) collaboration.Acceptance {
	reviewer := "agent:" + d.Lead.AgentID + "/" + d.Lead.MembershipID
	s := *e.Delivery.ReviewSnapshot
	a := collaboration.AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: collaboration.DeliveryDigest(e.Assignment.Task, e.Delivery),
		Subject:  &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: s, Version: s.Head},
		Decision: "ready_for_review", Summary: "Controlled independent author check",
		Checks: []collaboration.AcceptanceCheck{{Commit: s.Head.ID, Description: "Controlled independent check", Executor: reviewer, Source: "independent_execution", Result: "passed", Required: true, Evidence: []string{"fixture://reviewed-author"}}}}
	return collaboration.Acceptance{ID: "ready", AcceptanceInput: a, Epoch: e.AcceptanceEpoch, Reviewer: reviewer, Verifier: &d.Lead}
}

func TestAutomaticUnverifiedGuidance(t *testing.T) {
	d, e := reviewedRoomSnapshot(t)
	d.CodePolicy.SubtaskMergeMode = collaboration.SubtaskMergeAuto
	e.Acceptances = nil
	e.Delivery.Unverified = []string{"cross-component agreement"}
	g := localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
	if g == nil || g.Owner != "lead" || g.Action != "request_changes" || !strings.Contains(g.Hint, "delivery.unverified") || !strings.Contains(g.Hint, "kind=verification") || !strings.Contains(g.Hint, "author_checks") || !strings.Contains(g.Hint, "notes") {
		t.Fatal(g)
	}
}

func TestCollaborationReviewedSnapshot(t *testing.T) {
	parallelFixtureTest(t)
	svc, d, e := liveReviewedRoomSnapshot(t)
	n := e.CodeReviewNext(d, time.Now())
	g := localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
	if n == nil || n.Action != "reviewed_submit" || g == nil || g.Owner != n.Owner || (g.OperationID != "" || g.AcceptanceID != "ready") || !strings.Contains(g.Hint, "Do not call finish") {
		t.Fatal(n, g)
	}
	if err := svc.collaborationExecutionAttention(t.Context(), d, e); err != nil {
		t.Fatal(err)
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.ResultRef == "assignment:"+e.Assignment.ID && msg.Event.Kind == "attention_required" {
			t.Fatal("service step woke Lead")
		}
	}
	d.Version, e.Version = 3, 4
	g = localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
	if g == nil || g.Owner != "lead" || (g.OperationID != "" || g.AcceptanceID != "ready") || !strings.Contains(g.Hint, "action=submit") {
		t.Fatal(g)
	}
}

func TestCollaborationReviewedHandoffEvidence(t *testing.T) {
	d, e := reviewedRoomSnapshot(t)
	a := &e.Acceptances[0]
	a.Checks[0].TargetInput = true
	e.Delivery.Unverified = []string{"native verification"}
	a.DeliveryDigest = collaboration.DeliveryDigest(e.Assignment.Task, e.Delivery)
	a.Resolutions = []collaboration.AcceptanceResolution{{Index: 0, Original: e.Delivery.Unverified[0], Outcome: "review_pending"}}
	e.CodeTransitions = []collaboration.CodeTransition{{State: "applied", Request: taskapi.AuthorityTransition{Action: taskapi.EnterReview}, Basis: collaboration.CodeActionBasis{Actor: "service", Kind: "reviewed", DeliveryID: e.DeliveryID, DeliveryDigest: a.DeliveryDigest, AcceptanceID: a.ID}}}
	e.Phase, e.LocalSettled = "awaiting_review", true
	e.CodeReviewObservation = &codeapi.ReviewObservation{Snapshot: a.Subject.Snapshot, MergeAllowed: true}
	e.CodeReviewObservation.Snapshot.ObservedAt = time.Now()
	e.CodeReviewObservation.Snapshot.Target.Version.ID = "advanced"
	v := e.View()
	g := localCollaborationExecutionGuidance(e, v, collaborationControl{}, d)
	if g == nil || g.Owner != "lead" || !strings.Contains(g.Hint, "handoff_evidence.acceptance_id") || v.CurrentAcceptanceID != "" {
		t.Fatal(g, v.CurrentAcceptanceID)
	}
	for _, text := range []string{g.Hint, collaborationCodeAcceptanceHelp} {
		if !strings.Contains(text, "acceptance.checks") || !strings.Contains(text, "indices are output only") {
			t.Fatal(text)
		}
	}
	raw, err := json.Marshal(compactCollaborationExecution(v, ""))
	var got collaboration.ExecutionView
	if err != nil || json.Unmarshal(raw, &got) != nil || len(got.Acceptances) != 1 || got.Acceptances[0].ID != a.ID || got.HandoffEvidence == nil || got.HandoffEvidence.Reason != "target_input_changed" || !reflect.DeepEqual(got.HandoffEvidence.Pending, []int{0}) {
		t.Fatal(err, string(raw))
	}
}

func TestCollaborationReviewedResultGuidance(t *testing.T) {
	d, e := reviewedRoomSnapshot(t)
	a := e.Acceptances[0]
	s := a.Subject.Snapshot
	result := s.Head
	result.ID = strings.Repeat("d", 40)
	e.Phase = "awaiting_review"
	e.CodeMerges = []collaboration.CodeMerge{{
		Assignment: e.Assignment,
		Basis:      collaboration.CodeActionBasis{Kind: "reviewed", Actor: "verifier", AcceptanceID: "author", DeliveryID: e.DeliveryID, DeliveryDigest: a.DeliveryDigest, Epoch: a.Epoch},
		Input:      collaboration.MergeInput{DeliveryID: e.DeliveryID, AcceptanceID: "author"},
		Request:    codeapi.MergeRequest{RequestID: "merge", Expected: s},
		State:      codeapi.MergeApplied,
		Receipt:    &codeapi.MergeResult{RequestID: "merge", Snapshot: s, State: codeapi.MergeApplied, Result: &result, AuthorHead: s.Head},
	}}
	a.ID, a.Decision = "result", "accepted"
	a.Subject = &codeapi.VerificationSubject{Stage: codeapi.VerifyResult, Snapshot: s, Version: result, MergeRequestID: "merge"}
	a.Checks[0].Commit = result.ID
	e.Acceptances = []collaboration.Acceptance{a}
	g := localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
	if g == nil || g.Owner != "service" || (g.OperationID != "" || g.AcceptanceID != "result") || !strings.Contains(g.Hint, "Do not call finish") {
		t.Fatal(g)
	}
	d.Version, e.Version = 3, 4
	g = localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
	if g == nil || g.Owner != "lead" || !strings.Contains(g.Hint, "existing finish path") {
		t.Fatal(g)
	}
}

func TestCollaborationExecutionGuidanceAfterLeaseLoss(t *testing.T) {
	d := collaboration.Definition{CodePolicy: &collaboration.CodePolicy{}}
	e := collaboration.Execution{Phase: "blocked", Error: "code_authority_requires_reconciliation", Paused: true, LocalSettled: true}
	e.Assignment.Task.NativeID = "220"
	e.Authority = &taskapi.AuthorityObservation{Task: e.Assignment.Task, Responsibility: taskapi.ResponsibilityEnded, ObservedAt: time.Now()}
	for _, tc := range []struct {
		state taskapi.Responsibility
		hint  string
	}{
		{taskapi.ResponsibilityEnded, "archive"},
		{taskapi.ResponsibilityLost, "native owner"},
	} {
		e.Authority.Responsibility = tc.state
		g := localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
		if g == nil || g.Owner != "operator" || g.Action != "reconcile" || !strings.Contains(g.Hint, tc.hint) {
			t.Fatal(g)
		}
	}
}
