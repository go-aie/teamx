package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestExecutionRenewalFailureReportsAndReconcilesWithoutReplay(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		reason  string
		unknown bool
	}{
		{"timeout", errors.Join(taskapi.ErrOutcomeUnknown, context.DeadlineExceeded), "timeout", true},
		{"cancelled", errors.Join(taskapi.ErrOutcomeUnknown, context.Canceled), "cancelled", true},
		{"permission", taskapi.ErrPermissionDenied, "permission_denied", false},
		{"lost", taskapi.ErrOwnershipLost, "ownership_lost", false},
		{"unknown", errors.Join(taskapi.ErrOutcomeUnknown, errors.New("PRIVATE-NATIVE-TOKEN")), "outcome_unknown", true},
		{"unavailable", taskapi.ErrUnavailable, "unavailable", true},
		{"invalid-response", errors.Join(taskapi.ErrOutcomeUnknown, taskapi.ErrInvalidResponse), "invalid_response", true},
		{"invalid-request", taskapi.ErrInvalid, "invalid_request", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := &executionSource{expires: 90 * time.Second, renew: func(taskapi.RenewRequest) (taskapi.ClaimResult, error) { return taskapi.ClaimResult{}, tc.err }}
			s.inspect = func(taskapi.InspectRequest) (taskapi.ClaimResult, error) {
				v := s.result()
				if s.renewed.Load() > 0 {
					v.ExpiresAt = time.Now().Add(5 * time.Minute)
				}
				return v, nil
			}
			alerts := make(chan Execution, 4)
			var starts, paused atomic.Int32
			r := executionFixture(t, s, ExecutionHost{Start: func(context.Context) error { starts.Add(1); return nil }, Pause: func(context.Context) error { paused.Add(1); return nil }, Attention: func(_ context.Context, e Execution) error { alerts <- e; return nil }})
			if err := r.Begin(t.Context()); err != nil {
				t.Fatal(err)
			}
			d := taskapi.Delivery{Base: "base", Commit: "saved-version", Branch: "task/one", Changes: []string{"file"}, VerificationRefs: []string{"saved tests"}}
			if err := r.Deliver(t.Context(), "saved-delivery", d); err != nil {
				t.Fatal(err)
			}
			select {
			case a := <-alerts:
				if a.RenewalFailure == nil || a.RenewalFailure.Reason != tc.reason || a.RenewalFailure.OutcomeUnknown != tc.unknown {
					t.Fatal(a.View())
				}
			case <-time.After(4 * time.Second):
				t.Fatal("renewal failure did not notify lead")
			}
			v := r.Snapshot()
			if v.Phase != "blocked" || v.PendingAction != "renew" || v.PendingID == "" || r.Admitted() || !r.CanReport() {
				t.Fatal(v.View())
			}
			data, _ := json.Marshal(v.View())
			if strings.Contains(string(data), "PRIVATE-NATIVE-TOKEN") {
				t.Fatal("native details leaked")
			}
			if err := r.Control(t.Context(), "inspect-original-renewal", "reconcile", v.ControlRevision); err != nil {
				t.Fatal(err)
			}
			v = r.Snapshot()
			if v.PendingID != "" || v.PendingAction != "" || v.RenewalFailure != nil || v.Phase != "delivery_ready" || !v.Paused || s.renewed.Load() != 1 || starts.Load() != 1 {
				t.Fatal("reconciliation replayed work or lost delivery", v.View(), s.renewed.Load(), starts.Load())
			}
			if err := r.Control(t.Context(), "continue-saved-delivery", "continue", v.ControlRevision); err != nil {
				t.Fatal(err)
			}
			if v = r.Snapshot(); v.DeliveryID != "saved-delivery" || v.Delivery.Commit != "saved-version" || !v.LocalSettled || v.Paused || starts.Load() != 1 || s.acquired.Load() != 1 {
				t.Fatal(v.View(), starts.Load(), s.acquired.Load())
			}
		})
	}
}

func TestExecutionRenewalLostOrUnknownClaimNeverReacquires(t *testing.T) {
	for _, ownership := range []taskapi.Ownership{taskapi.Released, taskapi.Unknown} {
		t.Run(string(ownership), func(t *testing.T) {
			s := &executionSource{expires: 90 * time.Second, renew: func(taskapi.RenewRequest) (taskapi.ClaimResult, error) {
				return taskapi.ClaimResult{}, taskapi.ErrOutcomeUnknown
			}}
			s.inspect = func(taskapi.InspectRequest) (taskapi.ClaimResult, error) {
				v := s.result()
				if s.renewed.Load() > 0 {
					v.Ownership = ownership
				}
				return v, nil
			}
			alerts := make(chan Execution, 1)
			var starts atomic.Int32
			r := executionFixture(t, s, ExecutionHost{Start: func(context.Context) error { starts.Add(1); return nil }, Attention: func(_ context.Context, v Execution) error { alerts <- v; return nil }})
			if err := r.Begin(t.Context()); err != nil {
				t.Fatal(err)
			}
			d := taskapi.Delivery{Base: "base", Commit: "saved-version", Branch: "task/one", Changes: []string{"file"}, VerificationRefs: []string{"saved tests"}}
			if err := r.Deliver(t.Context(), "retained-delivery", d); err != nil {
				t.Fatal(err)
			}
			select {
			case <-alerts:
			case <-time.After(4 * time.Second):
				t.Fatal("no renewal failure")
			}
			err := r.Control(t.Context(), "inspect-lost-renewal", "reconcile", r.Snapshot().ControlRevision)
			v := r.Snapshot()
			if ownership == taskapi.Released {
				if err != nil || v.Phase != "released" || !v.LocalSettled {
					t.Fatal(v.View(), err)
				}
			} else if !errors.Is(err, taskapi.ErrOwnershipLost) || v.Phase != "blocked" || v.PendingAction != "renew" || v.RenewalFailure == nil {
				t.Fatal(v.View(), err)
			}
			if v.DeliveryID != "retained-delivery" || v.Delivery.Commit != "saved-version" || r.Admitted() || s.acquired.Load() != 1 || s.renewed.Load() != 1 || starts.Load() != 1 {
				t.Fatal("lease recovery replayed work", v.View())
			}
		})
	}
}

func TestExecutionRenewalRejectsMismatchedSuccessfulResponse(t *testing.T) {
	s := &executionSource{expires: 90 * time.Second}
	s.renew = func(taskapi.RenewRequest) (taskapi.ClaimResult, error) {
		v := s.result()
		v.Task.NativeID = "other-task"
		return v, nil
	}
	alerts := make(chan Execution, 1)
	r := executionFixture(t, s, ExecutionHost{Attention: func(_ context.Context, v Execution) error { alerts <- v; return nil }})
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case v := <-alerts:
		if v.RenewalFailure == nil || v.RenewalFailure.Reason != "invalid_response" || !v.RenewalFailure.OutcomeUnknown || v.PendingID == "" {
			t.Fatal(v.View())
		}
	case <-time.After(4 * time.Second):
		t.Fatal("mismatched renewal was accepted")
	}
	if r.Admitted() {
		t.Fatal("invalid response granted execution")
	}
}

func TestExecutionRenewalLateAttentionCannotPauseSuccessfulContinue(t *testing.T) {
	s := &executionSource{expires: 90 * time.Second, renew: func(taskapi.RenewRequest) (taskapi.ClaimResult, error) {
		return taskapi.ClaimResult{}, taskapi.ErrOutcomeUnknown
	}}
	s.inspect = func(taskapi.InspectRequest) (taskapi.ClaimResult, error) {
		v := s.result()
		if s.renewed.Load() > 0 {
			v.ExpiresAt = time.Now().Add(5 * time.Minute)
		}
		return v, nil
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var pauses atomic.Int32
	r := executionFixture(t, s, ExecutionHost{Pause: func(context.Context) error { pauses.Add(1); return nil }, Attention: func(ctx context.Context, _ Execution) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.Deliver(t.Context(), "saved-before-renewal", taskapi.Delivery{Base: "base", Commit: "saved-version", Branch: "task/one", Changes: []string{"file"}, VerificationRefs: []string{"saved tests"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(4 * time.Second):
		t.Fatal("attention did not run")
	}
	if err := r.Control(t.Context(), "continue-before-attention-finishes", "continue", r.Snapshot().ControlRevision); err != nil {
		t.Fatal(err)
	}
	if pauses.Load() != 1 {
		t.Fatal("operator control did not settle the original worker")
	}
	close(release)
	select {
	case <-time.After(1100 * time.Millisecond):
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	if pauses.Load() != 1 || r.Snapshot().Phase != "delivery_ready" || r.Snapshot().Paused {
		t.Fatal("late maintenance pause overrode successful continue", pauses.Load(), r.Snapshot().View())
	}
}
