package room

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func observeRoomWrite(t *testing.T, m *roomManager, req collaborationExecutionRequest, r *collaboration.Runner, d collaboration.Definition, b *automaticRoomBackend) {
	t.Helper()
	b.onWrite = func(action string, id taskapi.RequestID) {
		status := req
		status.Caller = agentCallerIdentity(d.Lead)
		v, err := m.collaborationExecutionOperation(t.Context(), status, "status")
		if g := v.Guidance; err != nil || g == nil || g.Owner != "service" || g.Action != action || g.OperationID != string(id) {
			t.Errorf("Lead status during %s: %+v, %v", action, g, err)
		}
		m.mu.Lock()
		_, in, _, err := m.collaborationProgressInputLocked(req.RoomIdentity)
		m.mu.Unlock()
		if err != nil {
			t.Error(err)
			return
		}
		// The first dispatch can enter review before its first scope refresh.
		// Supply the fixture observation for the projection in that case.
		if in.Scope.ObservedAt.IsZero() {
			in.Scope, err = b.facts.ReadScope(t.Context(), taskapi.Scope{Root: d.Root})
			if err != nil {
				t.Error(err)
				return
			}
			in.ReadyAt = in.Scope.ObservedAt
		}
		for _, p := range collaboration.ProjectProgress(in).Tasks {
			if p.Task == r.Snapshot().Assignment.Task {
				if p.Next.Owner != "service" || p.Next.Action != action || p.Next.OperationID != string(id) {
					t.Errorf("Room progress during %s: %+v", action, p.Next)
				}
				return
			}
		}
		t.Errorf("missing task during %s: %v", action, err)
	}
}

// Only a new durable input can start another turn. Never synthesize a prompt
// from Runner state when an event is missing.
func reviewedJourney(t *testing.T, open func(*roomManager, *service, Caller) func(string)) {
	t.Helper()
	reviewedWorkerJourney(t, open, nil)
}
func reviewedWorkerJourney(t *testing.T, open func(*roomManager, *service, Caller) func(string), worker func(*roomManager, *service, collaborationExecutionRequest, string)) {
	t.Helper()
	m, svc, req, r, d, b := codeRoomWorkflowStart(t, collaboration.SubtaskMergeLeadReview, true)
	if open == nil {
		observeRoomWrite(t, m, req, r, d, b)
	}
	if worker != nil {
		worker(m, svc, req, b.workspace)
	} else {
		if err := os.WriteFile(filepath.Join(b.workspace, "one.txt"), []byte("one"), 0600); err != nil {
			t.Fatal(err)
		}
		delta, err := r.WorkspaceChanges(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		in := collaboration.DeliverySubmissionInput{Message: "One", Paths: []string{"one.txt"}, Changes: []string{"Add one"}, CheckedDigest: delta.Digest, VerificationRefs: []string{"author check"}, AuthorChecks: []taskapi.AuthorCheck{{Description: "check one", Required: true, Result: "passed", Evidence: []string{"ok"}}}}
		in.Review.Title, in.Review.Body = "One", "Checked one"
		if err := r.SubmitDelivery(t.Context(), "auto-room-delivery", r.Worker(), r.Snapshot().Revision, in); err != nil {
			t.Fatal(err)
		}
	}
	for range 4 {
		if err := r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if r.Snapshot().DeliveryID != "auto-room-delivery" {
		t.Fatal("missing managed delivery")
	}
	var run func(string)
	if open != nil {
		run = open(m, svc, agentCallerIdentity(d.Lead))
	}
	m.mu.Lock()
	m.startCollaborationDispatchLocked(req.RoomIdentity)
	m.mu.Unlock()
	seen := map[string]bool{}
	deadline := time.Now().Add(35 * time.Second)
	for !r.Snapshot().BusinessCompleted() && time.Now().Before(deadline) {
		state, err := svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range state.Messages {
			if msg.Event == nil || msg.Event.ResultRef != "assignment:"+req.AssignmentID || seen[msg.Event.ID] {
				continue
			}
			seen[msg.Event.ID] = true
			e := r.Snapshot()
			n := e.CodeReviewNext(d, time.Now())
			if n == nil || n.Owner != "lead" || !strings.Contains(msg.Text, "lead/"+n.Action) {
				t.Fatal("unexpected input", msg.Text, n)
			}
			if run != nil {
				run(msg.Text)
			} else {
				err = controlledLeadStep(t, r, d, e, n)
				if err != nil {
					t.Fatal(n.Action, err)
				}
			}
			if run == nil {
				m.mu.Lock()
				m.wakeCollaborationDispatchLocked(req.RoomIdentity)
				m.mu.Unlock()
			}
			deadline = time.Now().Add(35 * time.Second)
		}
		time.Sleep(20 * time.Millisecond)
	}
	e := r.Snapshot()
	if !e.BusinessCompleted() || !e.LocalSettled || len(e.Acceptances) != 3 || len(e.CodeMerges) != 1 || b.transitions.Load() != 1 || b.merges.Load() != 1 || b.completions.Load() != 1 {
		t.Fatal("incomplete journey", len(seen), e.Phase, e.CodeReviewNext(d, time.Now()), len(e.Acceptances), b.transitions.Load(), b.merges.Load(), b.completions.Load())
	}
	a := e.Acceptances[2].Subject
	if a.Stage != codeapi.VerifyResult || a.MergeRequestID != e.CodeMerges[0].Request.RequestID || a.Version != *e.CodeMerges[0].Receipt.Result || a.Version.ID == e.Delivery.Commit {
		t.Fatal("missing exact result")
	}
}

func TestCollaborationReviewedJourney(t *testing.T) { reviewedJourney(t, nil) }

func independentReport(t *testing.T, r *collaboration.Runner, e collaboration.Execution, by, id, decision string, subject *codeapi.VerificationSubject) error {
	a := collaboration.AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: e.View().DeliveryDigest, Decision: decision, Subject: subject, Summary: "Controlled independent check", Checks: []collaboration.AcceptanceCheck{{Commit: subject.Version.ID, Description: "Controlled independent check", Executor: by, Source: "independent_execution", Result: "passed", Required: true, Evidence: []string{"fixture://" + subject.Version.ID}}}}
	return r.AcceptReport(t.Context(), id, by, e.Revision, a, nil)
}

func controlledLeadStep(t *testing.T, r *collaboration.Runner, d collaboration.Definition, e collaboration.Execution, n *collaboration.CodeNext) error {
	t.Helper()
	by := "agent:" + d.Lead.AgentID + "/" + d.Lead.MembershipID
	s := *e.Delivery.ReviewSnapshot
	subject := &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: s, Version: s.Head}
	decision, id := "ready_for_review", "ready"
	switch n.Action {
	case "merge":
		return r.Merge(t.Context(), "land", by, e.Revision, collaboration.MergeInput{DeliveryID: e.DeliveryID, AcceptanceID: n.AcceptanceID})
	case "verify_delivery", "verify_merge_result":
		if n.Action == "verify_merge_result" {
			result := e.CodeMerges[0].Receipt
			subject = &codeapi.VerificationSubject{Stage: codeapi.VerifyResult, Snapshot: result.Snapshot, Version: *result.Result, MergeRequestID: result.RequestID}
			decision, id = "accepted", "result"
		} else if e.View().CurrentAcceptanceID != "" {
			decision, id = "accepted", "author"
		}
		return independentReport(t, r, e, by, id, decision, subject)
	default:
		t.Fatal(n.Action)
		return nil
	}
}
