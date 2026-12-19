package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type stopAuthority struct {
	*preparationAuthority
	inspect         func(taskapi.AuthorityObservation) (taskapi.AuthorityObservation, error)
	reads, releases atomic.Int32
	loseRelease     bool
}

func (a *stopAuthority) Observe(_ context.Context, q taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	a.reads.Add(1)
	if q.Task != a.task || q.AcquireRequestID != "original-start" || q.ClaimRef != "" && q.ClaimRef != "private-original-owner" {
		return taskapi.AuthorityObservation{}, taskapi.ErrInvalid
	}
	return a.inspect(a.observation())
}

func (a *stopAuthority) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	a.releases.Add(1)
	if q.Task != a.task || q.ClaimRef != "private-original-owner" || q.RequestID != "release-original-start" {
		return taskapi.AuthorityObservation{}, taskapi.ErrInvalid
	}
	o, err := a.preparationAuthority.Transition(ctx, q)
	if a.loseRelease {
		return taskapi.AuthorityObservation{}, taskapi.ErrOutcomeUnknown
	}
	return o, err
}

func stopFixture(t *testing.T, pending string, inspect func(taskapi.AuthorityObservation) (taskapi.AuthorityObservation, error)) (*preparationHarness, *stopAuthority) {
	t.Helper()
	h := preparationFixture(t)
	if err := h.r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Join background owners before injecting the durable failure snapshot.
	crashMergeRunner(h.r)
	t.Cleanup(func() { crashMergeRunner(h.r) })
	a := &stopAuthority{preparationAuthority: h.a, inspect: inspect}
	h.r.host.Code.Authority = a
	h.r.mu.Lock()
	h.r.record.Phase, h.r.record.Error = "stopping", "code_authority_requires_reconciliation"
	h.r.record.StopRequested, h.r.record.Paused, h.r.record.LocalSettled = true, true, true
	h.r.record.StopID = "original-stop"
	h.r.record.PendingID, h.r.record.PendingAction = "original-pending", pending
	if pending == "acquire" {
		h.r.record.Claim = ""
	}
	if err := h.r.save(); err != nil {
		t.Fatal(err)
	}
	h.r.mu.Unlock()
	return h, a
}

func TestCodeStopReconcilesOriginalAuthority(t *testing.T) {
	for _, pending := range []string{"maintain", "acquire", "release_responsibility"} {
		for _, ended := range []bool{false, true} {
			t.Run(pending+"/"+map[bool]string{false: "held", true: "ended"}[ended], func(t *testing.T) {
				h, a := stopFixture(t, pending, func(o taskapi.AuthorityObservation) (taskapi.AuthorityObservation, error) {
					if ended {
						o.Responsibility = taskapi.ResponsibilityEnded
					}
					return o, nil
				})
				err := h.r.Stop(t.Context(), "original-stop")
				if pending == "release_responsibility" && !ended {
					if !errors.Is(err, taskapi.ErrOutcomeUnknown) || a.releases.Load() != 0 || h.r.Snapshot().PendingID != "original-pending" {
						t.Fatal("uncertain release replayed or forgotten", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				e := h.r.Snapshot()
				if !e.CanArchive() || e.BusinessCompleted() || e.Error != "" || e.PendingID != "" || e.PendingAction != "" || !e.StopRequested || !e.Paused || h.r.Admitted() {
					t.Fatal(e.View())
				}
				want := int32(1)
				if ended {
					want = 0
				}
				if a.releases.Load() != want || a.reads.Load() != 1 || a.acquired.Load() != 1 || h.started.Load() != 1 {
					t.Fatal("stop replayed business or changed responsibility")
				}
				if err := h.r.Stop(t.Context(), "original-stop"); err != nil || a.releases.Load() != want || a.reads.Load() != 1 {
					t.Fatal("saved stop was not idempotent", err)
				}
			})
		}
	}
}

func TestCodeStopPreservesUnverifiableAuthority(t *testing.T) {
	for _, mode := range []string{"read-failed", "wrong-task", "wrong-claim", "stale", "future", "lost", "unknown", "expired-held", "unrelated-pending"} {
		t.Run(mode, func(t *testing.T) {
			pending := "maintain"
			if mode == "unrelated-pending" {
				pending = "other-write"
			}
			h, a := stopFixture(t, pending, func(o taskapi.AuthorityObservation) (taskapi.AuthorityObservation, error) {
				switch mode {
				case "read-failed":
					return o, taskapi.ErrUnavailable
				case "wrong-task":
					o.Task.NativeID = "other"
				case "wrong-claim":
					o.ClaimRef = "other"
				case "stale":
					o.ObservedAt = time.Now().Add(-2 * time.Minute)
				case "future":
					o.ObservedAt = time.Now().Add(time.Minute)
				case "lost":
					o.Responsibility = taskapi.ResponsibilityLost
				case "unknown":
					o.Responsibility = taskapi.ResponsibilityUnknown
				case "expired-held":
					o.ValidUntil = time.Now().Add(-time.Second)
				}
				return o, nil
			})
			if err := h.r.Stop(t.Context(), "original-stop"); err == nil {
				t.Fatal("unverifiable authority retired")
			}
			e := h.r.Snapshot()
			if e.CanArchive() || !e.LocalSettled || !e.StopRequested || e.PendingID != "original-pending" || a.releases.Load() != 0 || h.r.Admitted() {
				t.Fatal(e.View())
			}
			if mode == "unrelated-pending" && a.reads.Load() != 0 {
				t.Fatal("unrelated intent inspected as authority")
			}
		})
	}
}

func TestCodeStopPersistsInspectionBeforeRelease(t *testing.T) {
	h, a := stopFixture(t, "maintain", func(o taskapi.AuthorityObservation) (taskapi.AuthorityObservation, error) { return o, nil })
	h.fail = func(e Execution) bool { return e.Phase == "stopping" && e.PendingID == "" }
	if err := h.r.Stop(t.Context(), "original-stop"); err == nil || a.releases.Load() != 0 {
		t.Fatal("release preceded durable inspection", err)
	}
	h.fail = nil
	if err := h.r.Stop(t.Context(), "original-stop"); err != nil || !h.r.Snapshot().CanArchive() || a.releases.Load() != 1 {
		t.Fatal("same stop could not recover persistence failure", err)
	}
}

func TestCodeStopRecoversLostReleaseAfterRestart(t *testing.T) {
	h, a := stopFixture(t, "maintain", func(o taskapi.AuthorityObservation) (taskapi.AuthorityObservation, error) { return o, nil })
	a.loseRelease = true
	if err := h.r.Stop(t.Context(), "original-stop"); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	b, err := os.ReadFile(h.journal)
	if err != nil {
		t.Fatal(err)
	}
	var saved Execution
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.PendingAction != "release_responsibility" {
		t.Fatal(saved.View())
	}
	h.r, err = newRunner(h.r.definition, saved, h.f, nil, nil, h.r.host)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.r.Stop(t.Context(), "original-stop"); err != nil {
		t.Fatal(err)
	}
	if !h.r.Snapshot().CanArchive() || a.releases.Load() != 1 || a.acquired.Load() != 1 || h.started.Load() != 1 {
		t.Fatal("restart replayed original release or business")
	}
}

type lostAcquireAuthority struct{ *stopAuthority }

func (a lostAcquireAuthority) Acquire(context.Context, taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	a.acquired.Add(1)
	return taskapi.AuthorityObservation{}, errors.Join(taskapi.ErrOutcomeUnknown, context.DeadlineExceeded)
}

func TestCodeStopLostAcquire(t *testing.T) {
	h := preparationFixture(t)
	a := lostAcquireAuthority{&stopAuthority{preparationAuthority: h.a}}
	h.r.host.Code.Authority = a
	a.inspect = func(o taskapi.AuthorityObservation) (taskapi.AuthorityObservation, error) {
		switch a.reads.Load() {
		case 1:
			return o, taskapi.ErrUnavailable
		case 3:
			return o, nil // A late private grant must not start maintenance.
		}
		o.ClaimRef, o.Responsibility, o.Allowed = "", taskapi.ResponsibilityEnded, nil
		o.Fact = &taskapi.Task{Ref: o.Task, State: taskapi.Open, Claimed: a.reads.Load() == 2}
		return o, nil
	}
	ctx := t.Context()
	if err := h.r.Begin(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := h.r.Close(ctx); !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	b, err := os.ReadFile(h.journal)
	if err != nil {
		t.Fatal(err)
	}
	var saved Execution
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.stoppingAcquire() || !saved.LocalSettled || saved.AcquireFailure == nil || saved.AcquireFailure.Stage != "authority_acquire" || saved.AcquireFailure.Reason != "timeout" {
		t.Fatal(saved.View())
	}
	if err := h.r.AdvanceCode(ctx); !errors.Is(err, taskapi.ErrOutcomeUnknown) || h.r.Snapshot().CanArchive() {
		t.Fatal("conflicting fact retired", err)
	}
	if err := h.r.AdvanceCode(ctx); !errors.Is(err, taskapi.ErrOutcomeUnknown) || !h.r.Snapshot().stoppingAcquire() || h.r.maintenanceReady.Load() {
		t.Fatal("inspection enabled grant", err)
	}
	if err := h.r.AdvanceCode(ctx); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if !e.CanArchive() || e.BusinessCompleted() || e.Claim != "" || e.PendingID != "" || e.PendingAction != "" || e.View().AcquireFailure.Reason != "timeout" || h.r.CodeStepBudget(e).Limit != 0 {
		t.Fatal(e.View())
	}
	crashMergeRunner(h.r)
	// Reopen a pre-fix stopping snapshot without a saved local receipt.
	saved.LocalSettled, saved.AcquireFailure = false, nil
	settled := false
	host := h.r.host
	host.Settle = func(context.Context) error { settled = true; return nil }
	h.r, err = newRunner(h.r.definition, saved, h.f, nil, nil, host)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.r.Recover(ctx); err != nil || !settled || !h.r.Snapshot().CanArchive() || a.acquired.Load() != 1 || a.releases.Load() != 0 || a.reads.Load() != 5 || h.started.Load() != 0 || h.g.writes.Load() != 0 {
		t.Fatal("restart did not settle read-only", err, h.r.Snapshot().View())
	}
}
