package collaboration

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestExecutionRecoveryUnknownAcquireWaitsForProof(t *testing.T) {
	s := &executionSource{acquireErr: taskapi.ErrOutcomeUnknown}
	var released atomic.Bool
	s.inspect = func(req taskapi.InspectRequest) (taskapi.ClaimResult, error) {
		v := s.result()
		v.ClaimRef = ""
		v.Ownership = taskapi.Unknown
		if released.Load() {
			v.Ownership = taskapi.Released
			v.Fact = &taskapi.Task{Ref: s.d.Integration, State: taskapi.Open}
		}
		return v, nil
	}
	r := executionFixture(t, s, ExecutionHost{})
	if e := r.Begin(t.Context()); !errors.Is(e, taskapi.ErrOutcomeUnknown) {
		t.Fatal(e)
	}
	first := r.Snapshot()
	if e := r.Control(t.Context(), "inspect-unknown", "reconcile", first.ControlRevision); !errors.Is(e, taskapi.ErrOwnershipLost) {
		t.Fatal(e)
	}
	if r.Admitted() || s.acquired.Load() != 1 {
		t.Fatal("unknown claim executed or reacquired")
	}
	released.Store(true)
	if e := r.Control(t.Context(), "inspect-unknown", "reconcile", first.ControlRevision); e != nil {
		t.Fatal(e)
	}
	if r.Snapshot().Phase != "released" || s.acquired.Load() != 1 || s.transitioned.Load() != 0 {
		t.Fatal(r.Snapshot().View())
	}
}

func TestExecutionRecoveryLostCloseIsInspectedWithoutRepeating(t *testing.T) {
	s := &executionSource{transitionErr: taskapi.ErrOutcomeUnknown}
	var closed atomic.Bool
	s.inspect = func(req taskapi.InspectRequest) (taskapi.ClaimResult, error) {
		v := s.result()
		if closed.Load() {
			v.Ownership = taskapi.Released
			v.Fact = &taskapi.Task{Ref: s.d.Integration, State: taskapi.Completed}
		}
		return v, nil
	}
	r := executionFixture(t, s, ExecutionHost{})
	if e := r.Begin(t.Context()); e != nil {
		t.Fatal(e)
	}
	if e := r.Deliver(t.Context(), "delivery", taskapi.Delivery{Base: "base", Commit: "version", Branch: "task/one", Changes: []string{"file"}, VerificationRefs: []string{"saved test result"}}); e != nil {
		t.Fatal(e)
	}
	acceptanceID := saveExecutionAcceptance(t, r, "operator")
	if e := r.Finish(t.Context(), "finish", "operator", taskapi.CloseCompleted, "delivery", acceptanceID); !errors.Is(e, taskapi.ErrOutcomeUnknown) {
		t.Fatal(e)
	}
	closed.Store(true)
	before := r.Snapshot()
	if e := r.Control(t.Context(), "inspect-finish", "reconcile", before.ControlRevision); e != nil {
		t.Fatal(e)
	}
	if r.Snapshot().Phase != "completed" || s.transitioned.Load() != 1 {
		t.Fatal(r.Snapshot().View())
	}
}

func TestExecutionRecoveryPauseJoinsBeforeContinueAndMaintainsLease(t *testing.T) {
	s := &executionSource{expires: 90 * time.Second}
	entered, joined := make(chan struct{}), make(chan struct{})
	var starts atomic.Int32
	r := executionFixture(t, s, ExecutionHost{Start: func(context.Context) error { starts.Add(1); return nil }, Pause: func(ctx context.Context) error {
		select {
		case <-entered:
		default:
			close(entered)
		}
		select {
		case <-joined:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	if e := r.Begin(t.Context()); e != nil {
		t.Fatal(e)
	}
	before := r.Snapshot()
	done := make(chan error, 1)
	go func() { done <- r.Control(t.Context(), "pause", "pause", before.ControlRevision) }()
	<-entered
	if r.Admitted() {
		t.Fatal("pause failed to revoke admission")
	}
	deadline := time.After(4 * time.Second)
	for s.renewed.Load() == 0 {
		select {
		case <-deadline:
			t.Fatal("pause join starved renewal")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if starts.Load() != 1 {
		t.Fatal("replacement overlapped old execution")
	}
	close(joined)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	paused := r.Snapshot()
	if e := r.Control(t.Context(), "continue", "continue", paused.ControlRevision); e != nil {
		t.Fatal(e)
	}
	if starts.Load() != 2 || !r.Admitted() || s.acquired.Load() != 1 {
		t.Fatal(r.Snapshot().View())
	}
	if e := r.Control(t.Context(), "continue", "continue", paused.ControlRevision); e != nil || starts.Load() != 2 {
		t.Fatal("receipt replay started another execution", e)
	}
}

func TestExecutionRecoverySubmittedStopReleasesSubmission(t *testing.T) {
	s := &executionSource{}
	s.inspect = func(taskapi.InspectRequest) (taskapi.ClaimResult, error) {
		v := s.result()
		v.Ownership = taskapi.Submitted
		return v, nil
	}
	r := executionFixture(t, s, ExecutionHost{})
	r.mu.Lock()
	r.record.Phase = "submitted"
	r.record.Claim = "private-reference"
	r.mu.Unlock()
	if e := r.Stop(t.Context(), "stop-submission"); e != nil {
		t.Fatal(e)
	}
	if r.Snapshot().Phase != "released" || s.lastAction.Load() != taskapi.ReleaseSubmission {
		t.Fatal("submission responsibility was not released", r.Snapshot().View())
	}
}

func TestExecutionRecoveryDormantAssemblyDoesNotMutateNativeClaim(t *testing.T) {
	s := &executionSource{}
	r := executionFixture(t, s, ExecutionHost{})
	if e := r.AbortAssembly(t.Context()); e != nil {
		t.Fatal(e)
	}
	if s.acquired.Load() != 0 || s.transitioned.Load() != 0 || r.Admitted() {
		t.Fatal("failed assembly acquired execution or released an unverified claim")
	}
}

func TestExecutionFailedHostCloseCannotResumeAsOperatorPause(t *testing.T) {
	source := &executionSource{}
	fail := true
	runner := executionFixture(t, source, ExecutionHost{Settle: func(context.Context) error {
		if fail {
			return taskapi.ErrUnavailable
		}
		return nil
	}})
	if err := runner.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := runner.Close(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	saved := runner.Snapshot()
	if !saved.StopRequested || saved.Terminal() {
		t.Fatal("host stop intention lost", saved)
	}
	if err := runner.Control(t.Context(), "resume-failed-host-close", "continue", saved.ControlRevision); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("host stop became a resumable operator pause", err)
	}
	fail = false
	if err := runner.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if runner.Snapshot().Phase != "released" || source.transitioned.Load() != 1 {
		t.Fatal("retry did not release original responsibility", runner.Snapshot())
	}
}

func TestExecutionRecoveryContinuePreservesPendingDelivery(t *testing.T) {
	s := &executionSource{}
	var starts atomic.Int32
	r := executionFixture(t, s, ExecutionHost{Start: func(context.Context) error { starts.Add(1); return nil }})
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	delivery := taskapi.Delivery{Base: "base", Commit: "version", Branch: "task/one", Changes: []string{"file"}, VerificationRefs: []string{"saved test result"}}
	if err := r.Deliver(t.Context(), "saved-delivery", delivery); err != nil {
		t.Fatal(err)
	}
	if err := r.Control(t.Context(), "pause-delivered", "pause", r.Snapshot().ControlRevision); err != nil {
		t.Fatal(err)
	}
	if err := r.Control(t.Context(), "continue-delivered", "continue", r.Snapshot().ControlRevision); err != nil {
		t.Fatal(err)
	}
	got := r.Snapshot()
	if got.Phase != "delivery_ready" || got.Paused || !got.LocalSettled || got.DeliveryID != "saved-delivery" || got.Delivery.Commit != "version" || starts.Load() != 1 || s.acquired.Load() != 1 {
		t.Fatal(got.View(), starts.Load())
	}
	acceptanceID := saveExecutionAcceptance(t, r, "operator")
	if err := r.Finish(t.Context(), "accept-delivered", "operator", taskapi.CloseCompleted, "saved-delivery", acceptanceID); err != nil {
		t.Fatal(err)
	}
	if r.Snapshot().Phase != "completed" || s.transitioned.Load() != 1 {
		t.Fatal(r.Snapshot().View())
	}
}
