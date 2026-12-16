package collaboration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func expireMergeCheck(t *testing.T, r *Runner) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.record.currentMergeCheck()
	if c == nil || c.RetryAt.IsZero() {
		t.Fatal("missing scheduled check", c)
	}
	c.RetryAt = time.Now().UTC().Add(-time.Second)
	for i := range r.record.CodeMerges {
		m := &r.record.CodeMerges[i]
		if m.Check == c {
			m.CheckDigest = m.checkDigest(r.record)
		}
	}
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
}

func TestAutomaticCodeMergePrewriteRecovery(t *testing.T) {
	seed, _, reviews, _, d := automaticFixture(t)
	deliverAutomatic(t, seed, d)
	if err := seed.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	restore := mergeRecoveryCases(t, seed, reviews)
	for _, mode := range []string{"restart", "exhaust", "changed", "lost-save", "lost-retry", "crash-before-call", "pause"} {
		t.Run(mode, func(t *testing.T) {
			h, v, c := restore(t)
			adapter := &failingMergeReviews{Reviews: v, failure: &codeapi.OperationError{Failure: codeapi.Failure{Stage: codeapi.MergeAuthorityRead, Reason: "timeout"}, Cause: errors.Join(codeapi.ErrNotApplied, context.DeadlineExceeded)}}
			h.r.host.Code.Reviews = adapter
			if mode == "lost-save" {
				h.fail = func(e Execution) bool { return e.currentMergeCheck() != nil }
			}
			attention := 0
			h.r.host.Attention = func(context.Context, Execution) error { attention++; return nil }
			if err := h.r.AdvanceCode(t.Context()); err == nil {
				t.Fatal("missing prewrite failure")
			}
			e := h.r.Snapshot()
			if len(e.CodeMerges) != 1 || len(adapter.calls) != 1 || v.writes.Load() != 0 {
				t.Fatal("wrong boundary")
			}
			m := e.CodeMerges[0]
			if mode == "lost-save" {
				h.fail = nil
				if m.Check != nil || e.unresolvedMerge() == nil {
					t.Fatal("retained unsaved permission")
				}
				automaticRestart(t, h)
				_ = h.r.AdvanceCode(t.Context())
				if len(adapter.calls) != 1 || h.r.Snapshot().unresolvedMerge() == nil {
					t.Fatal("unsaved proof replayed")
				}
				return
			}
			if m.Check == nil || m.State != codeapi.MergeNotApplied || !m.validCheck(e) || e.unresolvedMerge() != nil || m.Check.Attempts != 1 {
				t.Fatal("no proof", m.Check)
			}
			if n := automaticProgress(t, h).Next; n.Owner != "service" || n.Action != "automatic_merge" || n.OperationID != m.Request.RequestID {
				t.Fatal(n)
			}
			if err := h.r.MergeAutomatic(t.Context(), m.Request.RequestID); !errors.Is(err, codeapi.ErrNotApplied) {
				t.Fatal("public same-ID retry", err)
			}
			if err := h.r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := h.r.ObservePendingMerge(t.Context()); err != nil || v.reads.Load() != 0 || len(adapter.calls) != 1 || attention != 0 {
				t.Fatal("inspection, alert or early retry", err)
			}
			invalid := cloneExecution(e)
			invalid.CodeMerges[0].Request.Expected.Target.Version.ID = "changed"
			if invalid.ValidateFormat() == nil {
				t.Fatal("proof detached from request")
			}
			peer := m
			peer.Assignment.ID = "competitor"
			coord := h.r.host.Code.Merges
			if err := coord.Restore([]Execution{e}); err != nil || !coord.reserve(peer) {
				t.Fatal("prewrite retained reservation", err)
			}
			expireMergeCheck(t, h.r)
			if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrConflict) || len(adapter.calls) != 1 {
				t.Fatal("target contention", err)
			}
			coord.release(peer)
			if mode == "exhaust" {
				for i := 2; i <= 4; i++ {
					automaticRestart(t, h)
					start := time.Now()
					if err := h.r.AdvanceCode(t.Context()); err == nil {
						t.Fatal("missing failure")
					}
					check := h.r.Snapshot().currentMergeCheck()
					if check == nil || check.Attempts != i || len(adapter.calls) != i {
						t.Fatal(i, check)
					}
					if i < 4 {
						if check.RetryAt.Before(start.Add(10 * time.Second << (i - 1))) {
							t.Fatal("early", check)
						}
						expireMergeCheck(t, h.r)
					} else if !check.RetryAt.IsZero() {
						t.Fatal("retry after exhaustion")
					}
				}
				automaticRestart(t, h)
				for range 2 {
					_ = h.r.AdvanceCode(t.Context())
				}
				if n := automaticProgress(t, h).Next; n.Owner != "operator" || n.Action != "reconcile" || len(adapter.calls) != 4 || v.writes.Load() != 0 || attention != 0 {
					t.Fatal(n)
				}
				return
			}
			adapter.failure = nil
			switch mode {
			case "restart", "pause":
				if mode == "restart" {
					automaticRestart(t, h)
					if err := h.r.Recover(t.Context()); err != nil {
						t.Fatal(err)
					}
				} else if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
				if err := h.r.AdvanceCode(t.Context()); err != nil || len(adapter.calls) != 1 || !h.r.Snapshot().Paused {
					t.Fatal("lifted pause", err)
				}
				if err := h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
					t.Fatal(err)
				}
			case "changed":
				v.reviewService.mu.Lock()
				v.current.Target.Version.ID = "moved"
				v.reviewService.mu.Unlock()
			case "lost-retry":
				v.lost = true
			case "crash-before-call":
				var pending Execution
				save := h.r.host.Save
				h.r.host.Save = func(e Execution) error {
					if len(e.CodeMerges) == 1 && e.CodeMerges[0].State == codeapi.MergePending {
						pending = cloneExecution(e)
						if err := save(e); err != nil {
							return err
						}
						return errors.New("crash after durable clear")
					}
					return save(e)
				}
				if err := h.r.AdvanceCode(t.Context()); err == nil || len(pending.CodeMerges) != 1 || pending.CodeMerges[0].Check != nil {
					t.Fatal(err)
				}
				automaticRestart(t, h)
				_ = h.r.AdvanceCode(t.Context())
				if err := h.r.ObservePendingMerge(t.Context()); err == nil || len(adapter.calls) != 1 || v.writes.Load() != 0 || coord.reserve(peer) {
					t.Fatal("crash led to replay")
				}
				return
			}
			err := h.r.AdvanceCode(t.Context())
			if mode == "changed" {
				if err == nil || len(adapter.calls) != 1 || automaticProgress(t, h).Next.Owner != "operator" || !coord.reserve(peer) {
					t.Fatal("changed target retried", err)
				}
				coord.release(peer)
				return
			}
			if mode == "lost-retry" {
				if err == nil || coord.reserve(peer) {
					t.Fatal("lost original reservation")
				}
				automaticRestart(t, h)
				if err = h.r.ObservePendingMerge(t.Context()); err != nil {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if err = h.r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			e = h.r.Snapshot()
			if len(e.CodeMerges) != 1 || !e.BusinessCompleted() || len(adapter.calls) != 2 || adapter.calls[0] != adapter.calls[1] || v.writes.Load() != 1 || c.writes.Load() != 1 || attention != 0 || !coord.reserve(peer) {
				t.Fatal("wrong settlement", len(adapter.calls), v.writes.Load(), c.writes.Load(), attention, e.Phase)
			}
			coord.release(peer)
		})
	}
}

func TestAutomaticCodeMergePreflightBackoff(t *testing.T) {
	h, _, v, _, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	reads := 0
	h.r.host.CheckRecovery = func(context.Context) error { reads++; return context.DeadlineExceeded }
	for i := 1; i <= 4; i++ {
		if i > 1 {
			expireMergeCheck(t, h.r)
		}
		if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if err := h.r.refreshCodeReview(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := h.r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
		e := h.r.Snapshot()
		if reads != i || len(e.CodeMerges) != 0 || e.MergePreflight == nil || e.MergePreflight.Attempts != i || v.writes.Load() != 0 {
			t.Fatal(i, reads, e.MergePreflight)
		}
	}
	if n := automaticProgress(t, h).Next; n.Action != "reconcile" || n.Owner != "operator" {
		t.Fatal(n)
	}
}

func TestCodeAdvanceAutomaticFirstRefreshAndCancellation(t *testing.T) {
	h, _, v, _, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.r.mu.Lock()
	h.r.record.CodeReviewObservation = nil
	h.r.mu.Unlock()
	reads := 0
	v.onRead = func() { reads++ }
	short, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := h.r.AdvanceCode(short); err != nil || reads != 1 || len(h.r.Snapshot().CodeMerges) != 0 || h.r.Snapshot().currentMergeCheck() != nil {
		t.Fatal("first read must yield without failure", err, reads)
	}
	// Other long steps can delay the next dispatch beyond PR freshness.
	h.r.mu.Lock()
	h.r.record.CodeReviewObservation.Snapshot.ObservedAt = time.Now().Add(-2 * time.Minute)
	h.r.mu.Unlock()
	if budget := h.r.CodeStepBudget(h.r.Snapshot()); budget.Limit != 20*time.Second || budget.Minimum != 18*time.Second {
		t.Fatal(budget)
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if err := h.r.AdvanceCode(cancelled); !errors.Is(err, context.Canceled) || reads != 1 {
		t.Fatal(err, reads)
	}
	if err := h.r.AdvanceCode(t.Context()); err != nil || reads != 2 || v.writes.Load() != 1 {
		t.Fatal("repeated refresh or skipped preflight", err, reads)
	}
}

func TestCodeMergePrewriteGateAndAuthorization(t *testing.T) {
	h, _, v, _, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	adapter := &failingMergeReviews{Reviews: v, failure: &codeapi.OperationError{Failure: codeapi.Failure{Stage: codeapi.MergeIssuerRead, Reason: "unavailable"}, Cause: errors.Join(codeapi.ErrNotApplied, codeapi.ErrUnavailable)}}
	gates := &automaticGateReviews{Reviews: adapter}
	h.r.host.Code.Reviews = gates
	if err := h.r.AdvanceCode(t.Context()); err == nil {
		t.Fatal("expected prewrite failure")
	}
	expireMergeCheck(t, h.r)
	gates.gate = codeapi.NativeApprovalRequired
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrConflict) {
		t.Fatal(err)
	}
	if n := automaticProgress(t, h).Next; n.Action != "await_native_approval" || n.Owner != "external" {
		t.Fatal(n)
	}
	if h.r.CodeStepBudget(h.r.Snapshot()).Limit != 5*time.Second {
		t.Fatal("gate wait retained long budget")
	}
	if err := h.r.AdvanceCode(t.Context()); err != nil || len(adapter.calls) != 1 {
		t.Fatal(err)
	}
	h.r.definition.CodePolicy.Authorization.SourceSeq++
	gates.gate = ""
	if err := h.r.AdvanceCode(t.Context()); err == nil || len(adapter.calls) != 1 || v.writes.Load() != 0 {
		t.Fatal("changed authorization admitted", err)
	}
	if n := automaticProgress(t, h).Next; n.Owner != "operator" || n.Action != "reconcile" {
		t.Fatal(n)
	}
}
