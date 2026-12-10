package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func testAcceptance(e Execution) AcceptanceInput {
	return AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: DeliveryDigest(e.Assignment.Task, e.Delivery), Decision: "accepted", Summary: "Checked fixture delivery", Checks: []AcceptanceCheck{{Commit: e.Delivery.Commit, Description: "Fixture evidence", Result: "passed", Source: "manual", Executor: "operator", Evidence: []string{"fixture://check"}, Required: true}}}
}
func saveExecutionAcceptance(t *testing.T, r *Runner, by string) string {
	t.Helper()
	e := r.Snapshot()
	id := "accept-" + e.DeliveryID
	if err := r.Accept(t.Context(), id, by, e.Revision, testAcceptance(e)); err != nil {
		t.Fatal(err)
	}
	return id
}
func deliveredRunner(t *testing.T, s *executionSource, h ExecutionHost, unverified ...string) *Runner {
	t.Helper()
	r := executionFixture(t, s, h)
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	d := taskapi.Delivery{Base: "base", Branch: "task/one", Commit: "exact", Changes: []string{"file"}, VerificationRefs: []string{"fixture://author-report"}, Unverified: unverified}
	if err := r.Deliver(t.Context(), "delivery", d); err != nil {
		t.Fatal(err)
	}
	return r
}
func TestExecutionAcceptanceUnverifiedAndAccurateEvidence(t *testing.T) {
	s := &executionSource{}
	r := deliveredRunner(t, s, ExecutionHost{}, "old branch cleanup")
	e := r.Snapshot()
	a := testAcceptance(e)
	if err := r.Finish(t.Context(), "finish", "operator", taskapi.CloseCompleted); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal(err)
	}
	if err := r.Accept(t.Context(), "accept", "operator", e.Revision, a); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("unresolved item accepted", err)
	}
	a.Resolutions = []AcceptanceResolution{{Index: 0, Original: "old branch cleanup", Outcome: "out_of_scope", Reason: "Not required for this task; no deletion performed", Evidence: []string{"fixture://scope"}}}
	a.Checks[0].Result = "failed"
	if err := r.Accept(t.Context(), "accept", "operator", e.Revision, a); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("failed check accepted", err)
	}
	a.Checks[0].Result = "passed"
	a.Checks[0].Commit = "other"
	if err := r.Accept(t.Context(), "accept", "operator", e.Revision, a); err == nil {
		t.Fatal("wrong version accepted")
	}
	a.Checks[0].Commit = e.Delivery.Commit
	if err := r.Accept(t.Context(), "accept", "operator", e.Revision, a); err != nil {
		t.Fatal(err)
	}
	if err := r.Accept(t.Context(), "accept", "operator", e.Revision, a); err != nil {
		t.Fatal("receipt before revision", err)
	}
	a.Summary = "changed"
	if err := r.Accept(t.Context(), "accept", "operator", e.Revision, a); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal(err)
	}
	if err := r.Finish(t.Context(), "finish", "operator", taskapi.CloseCompleted, "delivery", "accept"); err != nil {
		t.Fatal(err)
	}
	if got := r.Snapshot(); got.Phase != "completed" || !got.View().DeliveryAccepted || len(got.Delivery.Unverified) != 1 || s.transitioned.Load() != 1 {
		t.Fatal(got.View())
	}
}
func TestExecutionTechnicalRevisionInvalidatesAcceptanceAndKeepsReceipts(t *testing.T) {
	s := &executionSource{}
	var posts, starts atomic.Int32
	r := deliveredRunner(t, s, ExecutionHost{TechnicalReady: func(context.Context, Execution, TechnicalRequest) (uint64, error) { posts.Add(1); return 2, nil }, Start: func(context.Context) error { starts.Add(1); return nil }})
	old := r.Snapshot()
	acceptanceID := saveExecutionAcceptance(t, r, "lead")
	e := r.Snapshot()
	q := TechnicalInput{DeliveryID: "delivery", AcceptanceID: acceptanceID, Kind: "rework", Summary: "Fix failed edge case"}
	if r.Admitted() {
		t.Fatal("ordinary delivery admitted")
	}
	if err := r.RequestChanges(t.Context(), "rework", "lead", e.Revision, q); err != nil {
		t.Fatal(err)
	}
	if !r.Admitted() || s.acquired.Load() != 1 || posts.Load() != 1 {
		t.Fatal(r.Snapshot().View())
	}
	if err := r.RequestChanges(t.Context(), "rework", "lead", e.Revision, q); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 1 {
		t.Fatal("duplicate directed input")
	}
	if err := r.Finish(t.Context(), "old-finish", "lead", taskapi.CloseCompleted, "delivery", acceptanceID); err == nil {
		t.Fatal("old acceptance remained valid")
	}
	current := r.Snapshot()
	d := *current.Delivery
	if err := r.DeliverRevision(t.Context(), "v2", "worker", current.Revision, "delivery", d); err == nil {
		t.Fatal("same commit asserted code repair")
	}
	d.Commit = "repaired"
	if err := r.DeliverRevision(t.Context(), "v2", "worker", current.Revision, "delivery", d); err != nil {
		t.Fatal(err)
	}
	if err := r.Deliver(t.Context(), "delivery", *old.Delivery); err != nil {
		t.Fatal(err)
	}
	if got := r.Snapshot(); got.DeliveryID != "v2" || len(got.DeliveryVersions) != 2 || got.currentAcceptance() != nil {
		t.Fatal(got.View())
	}
	nextAcceptance := saveExecutionAcceptance(t, r, "lead")
	if err := r.Finish(t.Context(), "finish", "lead", taskapi.CloseCompleted, "v2", nextAcceptance); err != nil {
		t.Fatal(err)
	}
	if starts.Load() != 2 || s.acquired.Load() != 1 {
		t.Fatal("new claim or model replay", starts.Load())
	}
	// All new records survive persistence; public projection contains no claim.
	b, _ := json.Marshal(r.Snapshot())
	var restored Execution
	if err := json.Unmarshal(b, &restored); err != nil {
		t.Fatal(err)
	}
	if len(restored.Acceptances) != 2 || !restored.acceptanceAllows(nextAcceptance, taskapi.CloseCompleted) {
		t.Fatal(restored.View())
	}
}
func TestExecutionFinishPrewriteRetryAndExplicitSupersession(t *testing.T) {
	for _, retry := range []bool{true, false} {
		t.Run(map[bool]string{true: "retry", false: "supersede"}[retry], func(t *testing.T) {
			s := &executionSource{}
			r := deliveredRunner(t, s, ExecutionHost{TechnicalReady: func(context.Context, Execution, TechnicalRequest) (uint64, error) { return 2, nil }})
			acceptanceID := saveExecutionAcceptance(t, r, "operator")
			var fail atomic.Bool
			fail.Store(true)
			s.scope = func(int) error {
				if fail.Load() {
					return taskapi.ErrUnavailable
				}
				return nil
			}
			if err := r.Finish(t.Context(), "finish", "operator", taskapi.CloseCompleted, "delivery", acceptanceID); !errors.Is(err, taskapi.ErrUnavailable) {
				t.Fatal(err)
			}
			e := r.Snapshot()
			f := e.FinishReceipts["finish"]
			if f.NativeStarted || f.FailureStage != "scope" || !e.LocalSettled || s.transitioned.Load() != 0 {
				t.Fatal(e.View())
			}
			fail.Store(false)
			if retry {
				if err := r.Finish(t.Context(), "finish", "operator", taskapi.CloseCompleted, "delivery", acceptanceID); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := r.RequestChanges(t.Context(), "verify", "operator", e.Revision, TechnicalInput{DeliveryID: "delivery", AcceptanceID: acceptanceID, Kind: "verification", Summary: "Supplement missing evidence"}); err != nil {
					t.Fatal(err)
				}
				if err := r.Finish(t.Context(), "finish", "operator", taskapi.CloseCompleted, "delivery", acceptanceID); !errors.Is(err, ErrSuperseded) {
					t.Fatal(err)
				}
				current := r.Snapshot()
				if err := r.DeliverRevision(t.Context(), "v2", "worker", current.Revision, "delivery", *current.Delivery); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
func TestExecutionTechnicalRequestsRespectUnknownPauseAndCapacity(t *testing.T) {
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{TechnicalReady: func(context.Context, Execution, TechnicalRequest) (uint64, error) { return 2, nil }})
	acceptanceID := saveExecutionAcceptance(t, r, "operator")
	q := TechnicalInput{DeliveryID: "delivery", AcceptanceID: acceptanceID, Kind: "verification", Summary: "Run exact version tests"}
	r.Freeze(true)
	if err := r.RequestChanges(t.Context(), "q", "operator", r.Snapshot().Revision, q); err == nil {
		t.Fatal("global pause bypassed")
	}
	r.Freeze(false)
	r.mu.Lock()
	r.record.PendingID = "unknown"
	r.record.PendingAction = "close_completed"
	r.mu.Unlock()
	if err := r.RequestChanges(t.Context(), "q", "operator", r.Snapshot().Revision, q); err == nil {
		t.Fatal("unknown write bypassed")
	}
	r.mu.Lock()
	r.record.PendingID = ""
	r.record.PendingAction = ""
	r.record.Acceptances = make([]Acceptance, 64)
	r.mu.Unlock()
	e := r.Snapshot()
	if err := r.Accept(t.Context(), "a", "operator", e.Revision, testAcceptance(e)); !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
}

func TestExecutionTechnicalPublicationRecoveryKeepsOriginalIntent(t *testing.T) {
	s := &executionSource{}
	var attempts atomic.Int32
	var started atomic.Int32
	h := ExecutionHost{SharedFacts: true, Save: func(Execution) error { return nil }, Start: func(context.Context) error { started.Add(1); return nil }, Settle: func(context.Context) error { return nil }, Handoff: func(context.Context, Execution) (uint64, error) { return 1, nil }, TechnicalReady: func(_ context.Context, _ Execution, q TechnicalRequest) (uint64, error) {
		if q.ID != "technical-original" {
			t.Error("new intent manufactured", q.ID)
		}
		if attempts.Add(1) == 1 {
			return 0, taskapi.ErrUnavailable
		}
		return 2, nil
	}}
	r := deliveredRunner(t, s, h)
	aid := saveExecutionAcceptance(t, r, "lead")
	e := r.Snapshot()
	q := TechnicalInput{DeliveryID: e.DeliveryID, AcceptanceID: aid, Kind: "verification", Summary: "Supplement exact version evidence"}
	if err := r.RequestChanges(t.Context(), "technical-original", "lead", e.Revision, q); !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	saved := r.Snapshot()
	if saved.TechnicalPending != "technical-original" || saved.currentAcceptance() != nil || r.Admitted() {
		t.Fatal(saved.View())
	}
	r.cancel()
	<-r.done
	restored, err := NewRunner(r.definition, saved, s, s, s, h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.Close(context.Background()) })
	if err = restored.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if restored.Admitted() || started.Load() != 1 || attempts.Load() != 1 {
		t.Fatal("restart replayed business", started.Load(), attempts.Load())
	}
	if err = restored.Control(t.Context(), "human-continue", "continue", restored.Snapshot().ControlRevision); err != nil {
		t.Fatal(err)
	}
	if err = restored.resumeTechnical(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := restored.Snapshot()
	if got.TechnicalPending != "" || got.TechnicalRequests[0].ID != saved.TechnicalRequests[0].ID || got.TechnicalRequests[0].Seq != 2 || s.acquired.Load() != 1 || started.Load() != 2 {
		t.Fatal(got.View())
	}
	if err = restored.RequestChanges(t.Context(), "technical-original", "lead", e.Revision, q); err != nil {
		t.Fatal(err)
	}
	if started.Load() != 2 || attempts.Load() != 2 {
		t.Fatal("receipt replay repeated publication or business")
	}
}

func TestExecutionFinishSerializesTechnicalChangesAndRejectsUnknownSettlement(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	s := &executionSource{}
	r := deliveredRunner(t, s, ExecutionHost{Settle: func(ctx context.Context) error {
		close(entered)
		select {
		case <-release:
			return taskapi.ErrUnavailable
		case <-ctx.Done():
			return ctx.Err()
		}
	}, TechnicalReady: func(context.Context, Execution, TechnicalRequest) (uint64, error) { return 2, nil }})
	aid := saveExecutionAcceptance(t, r, "lead")
	done := make(chan error, 1)
	go func() { done <- r.Finish(t.Context(), "finish", "lead", taskapi.CloseCompleted, "delivery", aid) }()
	<-entered
	q := TechnicalInput{DeliveryID: "delivery", AcceptanceID: aid, Kind: "rework", Summary: "Repair"}
	if err := r.RequestChanges(t.Context(), "repair", "lead", r.Snapshot().Revision, q); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal(err)
	}
	// A worker receipt retry must not wait behind the owner joining this worker.
	if err := r.Deliver(t.Context(), "delivery", *r.Snapshot().Delivery); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	if err := r.RequestChanges(t.Context(), "repair", "lead", r.Snapshot().Revision, q); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal("unknown physical settlement bypassed", err)
	}
	// Permit cleanup without repeating the intentionally blocked settlement hook.
	r.host.Settle = func(context.Context) error { return nil }
}

func TestExecutionAcceptanceCapacityIsCheckedBeforePublication(t *testing.T) {
	var publications atomic.Int32
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{TechnicalReady: func(context.Context, Execution, TechnicalRequest) (uint64, error) { publications.Add(1); return 2, nil }})
	aid := saveExecutionAcceptance(t, r, "lead")
	r.mu.Lock()
	r.record.Constraints = string(make([]byte, 8<<20))
	r.mu.Unlock()
	before := r.Snapshot()
	err := r.RequestChanges(t.Context(), "over-capacity", "lead", before.Revision, TechnicalInput{DeliveryID: "delivery", AcceptanceID: aid, Kind: "verification", Summary: "Check evidence"})
	if !errors.Is(err, ErrCapacity) || publications.Load() != 0 || r.Snapshot().TechnicalID != "" || r.Snapshot().Revision != before.Revision {
		t.Fatal(err, publications.Load())
	}
	r.mu.Lock()
	r.record.Constraints = ""
	r.mu.Unlock()
}
