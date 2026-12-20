package collaboration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Crash between the production intent save and the first I/O slot.
func plannedOperation(t *testing.T, action taskapi.Action, legacy bool) (*preparationHarness, *codeReviewAuthority, *mergeReviews, *completionAuthority) {
	t.Helper()
	h, a, v, c, input := automaticFixture(t)
	r := h.r
	r.mu.Lock()
	r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
	r.record.Version = 4
	if !legacy {
		r.definition.Version, r.record.Version = CodeDefinitionVersion, reviewedExecutionVersion
	}
	r.host.CheckTechnical = func() error { return nil }
	r.mu.Unlock()
	deliverAutomatic(t, h, input)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	if action == taskapi.CloseCompleted {
		if legacy {
			submitCodeFixture(t, h, "handoff", "ready")
		} else if err := r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
		acceptCodeFixture(t, h, "author", "accepted")
		if err := runMerge(t, h, MergeInput{DeliveryID: "delivery-one", AcceptanceID: "author"}); err != nil {
			t.Fatal(err)
		}
		acceptResult(t, h)
	}
	e := r.Snapshot()
	id := "original-finish"
	aid := e.currentAcceptance().ID
	f := FinishReceipt{Basis: e.actionBasis(aid, false, action), By: codeReviewer(h), Action: action, DeliveryID: e.DeliveryID, AcceptanceID: aid}
	if !legacy {
		var err error
		f, err = r.prepareReviewedFinish()
		if err != nil {
			t.Fatal(err)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if action == taskapi.Submit {
		if err := r.planCodeSubmitLocked(id, f); err != nil {
			t.Fatal(err)
		}
	} else if err := r.planCodeCompletionLocked(id, f); err != nil {
		t.Fatal(err)
	}
	return h, a, v, c
}

func TestCodePlannedOperationRestart(t *testing.T) {
	for _, action := range []taskapi.Action{taskapi.Submit, taskapi.CloseCompleted} {
		for _, owner := range []string{"lead", "service"} {
			t.Run(string(action)+"/"+owner, func(t *testing.T) {
				legacy := owner == "lead"
				h, a, v, c := plannedOperation(t, action, legacy)
				automaticRestart(t, h)
				r := h.r
				if err := r.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if err := r.AdvanceCode(t.Context()); err != nil || !r.Snapshot().Paused || r.Snapshot().FinishReceipts["original-finish"].NativeStarted {
					t.Fatal("bypassed recovery pause", err)
				}
				if err := r.Control(t.Context(), "resume", "continue", 0); err != nil {
					t.Fatal(err)
				}
				e := r.Snapshot()
				n := e.CodeReviewNext(r.definition, time.Now())
				if n == nil || n.Owner != owner || n.OperationID != "original-finish" {
					t.Fatal(n)
				}
				if err := r.AdvanceCode(t.Context()); err != nil {
					t.Fatal(err)
				}
				if legacy {
					if r.Snapshot().FinishReceipts[n.OperationID].NativeStarted {
						t.Fatal("service took over")
					}
					if err := r.Finish(t.Context(), n.OperationID, codeReviewer(h), action, n.DeliveryID, n.AcceptanceID); err != nil {
						t.Fatal(err)
					}
				}
				if err := r.AdvanceCode(t.Context()); err != nil {
					t.Fatal(err)
				}
				e = r.Snapshot()
				if !e.FinishReceipts[n.OperationID].Done || a.writes.Load() != 1 || h.started.Load() != 1 || h.a.acquired.Load() != 1 {
					t.Fatal("original request did not finish once", e.SavedCodeNext())
				}
				if action == taskapi.CloseCompleted && (!e.CanArchive() || c.writes.Load() != 1 || v.writes.Load() != 1) {
					t.Fatal(e.Phase)
				}
			})
		}
	}
}

func TestCodeReviewedRecoveryCutPoints(t *testing.T) {
	for _, cut := range []string{"lost-handoff", "lost-close", "acknowledged", "inspection-conflict", "cleanup", "rejected", "revoked"} {
		t.Run(cut, func(t *testing.T) {
			action := taskapi.CloseCompleted
			if cut == "lost-handoff" {
				action = taskapi.Submit
			}
			h, a, v, c := plannedOperation(t, action, false)
			switch cut {
			case "lost-handoff":
				a.lose = taskapi.EnterReview
			case "lost-close":
				c.lose = true
			case "acknowledged", "inspection-conflict":
				h.r.host.Code.Authority = &stagedAuthority{Authority: c}
				if err := h.r.AdvanceCode(t.Context()); err != nil || h.r.Snapshot().CodeCompletion.State != "acknowledged" {
					t.Fatal(err)
				}
				if cut == "acknowledged" {
					automaticRestart(t, h)
					if err := h.r.Recover(t.Context()); err != nil || !h.r.Snapshot().CanArchive() || c.writes.Load() != 1 || c.reads.Load() != 1 || v.writes.Load() != 1 {
						t.Fatal("acknowledgement recovery", err)
					}
					return
				}
				c.reopened.Store(true)
			case "cleanup":
				h.r.host.CloseWork = func(context.Context, bool) error { return taskapi.ErrUnavailable }
			case "rejected":
				c.taken.Store(true)
			case "revoked":
				h.r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
			}
			err := h.r.AdvanceCode(t.Context())
			if err == nil {
				t.Fatal("missing injected failure")
			}
			e := h.r.Snapshot()
			if e.CanArchive() || e.BusinessCompleted() {
				t.Fatal("premature completion")
			}
			if cut == "inspection-conflict" {
				if e.CodeCompletion.State != "acknowledged" || e.RecoveryFailure == nil || e.CodeReviewNext(h.r.definition, time.Now()).Owner != "operator" || c.writes.Load() != 1 {
					t.Fatal("conflict did not block", e.completionView())
				}
				return
			}
			if cut == "revoked" {
				if c.writes.Load() != 0 || !errors.Is(err, taskapi.ErrPermissionDenied) {
					t.Fatal(err)
				}
				return
			}
			if cut == "cleanup" {
				if !e.completionView().SourceCompleted || e.LocalSettled {
					t.Fatal(e.completionView())
				}
				h.r.host.CloseWork = nil
			} else if cut == "rejected" {
				if e.CodeCompletion.State != "not_applied" || e.completionView().Failure == nil || e.completionView().Failure.Reason != "ownership_lost" || !errors.Is(err, codeapi.ErrNotApplied) {
					t.Fatal(err)
				}
			} else if !errors.Is(err, codeapi.ErrOutcomeUnknown) {
				t.Fatal(err)
			}
			if cut != "cleanup" {
				if n := e.SavedCodeNext(); n == nil || n.Owner != "operator" || n.OperationID != "original-finish" {
					t.Fatal(n)
				}
				if err = h.r.AdvanceCode(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			automaticRestart(t, h)
			if cut == "cleanup" {
				h.r.host.CheckRecovery = func(context.Context) error { return taskapi.ErrUnavailable }
				if err = h.r.Recover(t.Context()); err == nil || h.r.Snapshot().CanArchive() {
					t.Fatal("missing session evidence")
				}
				h.r.host.CheckRecovery = func(context.Context) error { return nil }
				c.unknown = true
				if err = h.r.Recover(t.Context()); err == nil || !h.r.Snapshot().completionView().SourceCompleted || h.r.Snapshot().CanArchive() {
					t.Fatal("failed inspection lost original completion or released archival")
				}
				c.unknown = false
			}
			err = h.r.Recover(t.Context())
			e = h.r.Snapshot()
			if cut == "rejected" {
				if e.CodeCompletion.State != "not_applied" || c.writes.Load() != 1 || c.reads.Load() != 0 {
					t.Fatal(err)
				}
				return
			}
			if err != nil || a.writes.Load() != 1 || !e.FinishReceipts["original-finish"].Done {
				t.Fatal(err, e.SavedCodeNext())
			}
			if action == taskapi.CloseCompleted && (!e.CanArchive() || c.writes.Load() != 1 || v.writes.Load() != 1 || c.reads.Load() == 0) {
				t.Fatal(e.Phase)
			}
		})
	}
}

type recoveryReviewReads struct {
	codeapi.Reviews
	failures, reads int
	stale           bool
	denied          bool
}

func (v *recoveryReviewReads) Read(ctx context.Context, ref codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	v.reads++
	o, err := v.Reviews.Read(ctx, ref)
	if v.denied {
		return o, errors.Join(context.DeadlineExceeded, taskapi.ErrPermissionDenied)
	}
	if v.reads <= v.failures {
		if !v.stale {
			return o, codeapi.ErrUnavailable
		}
		o.Snapshot.ObservedAt = time.Now().Add(-time.Hour)
		o.Snapshot.Token = "stale"
	}
	return o, err
}

func TestCodeReviewRefreshDenied(t *testing.T) {
	h, v, _ := mergeFixture(t)
	r := h.r
	reads := &recoveryReviewReads{Reviews: v, denied: true}
	r.host.Code.Reviews = reads
	if err := r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrPermissionDenied) {
		t.Fatal(err)
	}
	_ = r.AdvanceCode(t.Context())
	e := r.Snapshot()
	n := e.CodeReviewNext(r.definition, time.Now())
	p := automaticProgress(t, h)
	if reads.reads != 1 || v.writes.Load() != 0 || e.RecoveryFailure == nil || e.RecoveryFailure.Reason != "permission_denied" || n == nil || n.Owner != "operator" || n.Action != "reconcile" || p.Next.Owner != n.Owner || p.Next.Action != n.Action || !hasProgressReason(p, "platform_access_denied") {
		t.Fatal(reads.reads, e.RecoveryFailure, n, p.Next, p.Reasons)
	}
}

func TestCodeReviewedObservationRecovery(t *testing.T) {
	for _, mode := range []string{"transient", "expired", "changed", "exhausted", "stop"} {
		t.Run(mode, func(t *testing.T) {
			h, a, v, _ := plannedOperation(t, taskapi.Submit, false)
			r := h.r
			reads := &recoveryReviewReads{Reviews: v, failures: 1, stale: mode == "expired"}
			r.host.Code.Reviews = reads
			notices := 0
			r.host.Attention = func(context.Context, Execution) error { notices++; return nil }
			switch mode {
			case "changed":
				reads.failures = 0
				v.reviewService.mu.Lock()
				v.current.Token = "changed"
				v.reviewService.mu.Unlock()
			case "exhausted":
				reads.failures = 10
			case "stop":
				if err := r.Stop(t.Context(), "stop-original"); err != nil {
					t.Fatal(err)
				}
				if err := r.AdvanceCode(t.Context()); err != nil || reads.reads != 0 || a.writes.Load() != 0 {
					t.Fatal(err)
				}
				return
			}
			if err := r.AdvanceCode(t.Context()); err == nil || a.writes.Load() != 0 {
				t.Fatal(err)
			}
			for range 5 {
				_ = r.AdvanceCode(t.Context())
			}
			e := r.Snapshot()
			n := e.CodeReviewNext(r.definition, time.Now())
			switch mode {
			case "changed":
				if n == nil || n.Owner != "lead" || n.Action != "request_changes" || n.Reasons[0] != "candidate_changed" || notices == 0 || a.writes.Load() != 0 {
					t.Fatal(n, notices)
				}
			case "exhausted":
				if n == nil || n.Owner != "operator" || reads.reads != 3 || notices == 0 || a.writes.Load() != 0 || e.CodeTransitions[0].State != "planned" {
					t.Fatal(n, reads.reads, notices)
				}
			default:
				if !e.reviewHandedOff() || a.writes.Load() != 1 || !e.FinishReceipts["original-finish"].Done || notices != 0 {
					t.Fatal(n, notices)
				}
			}
		})
	}
}

func TestCodeReviewedTargetInputRecovery(t *testing.T) {
	h, a, v, _, input := automaticFixture(t)
	r := h.r
	r.mu.Lock()
	r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
	r.definition.Version, r.record.Version = CodeDefinitionVersion, reviewedExecutionVersion
	r.host.CheckTechnical = func() error { return nil }
	r.mu.Unlock()
	deliverAutomatic(t, h, input)
	report := codeAcceptance(h, "ready_for_review")
	report.Checks[0].TargetInput = true
	if err := r.Accept(t.Context(), "first", codeReviewer(h), r.Snapshot().Revision, report); err != nil {
		t.Fatal(err)
	}
	v.reviewService.mu.Lock()
	v.current.Target.Version.ID = "new-target"
	v.reviewService.mu.Unlock()
	if err := r.AdvanceCode(t.Context()); err == nil || a.writes.Load() != 0 {
		t.Fatal(err)
	}
	e := r.Snapshot()
	n := e.CodeReviewNext(r.definition, time.Now())
	if n == nil || n.Owner != "lead" || n.Action != "verify_delivery" || n.Reasons[0] != "target_input_changed" {
		t.Fatal(n)
	}
	report.Subject.Snapshot = e.CodeReviewObservation.Snapshot
	report.Checks[0].Evidence = []string{"controlled recheck with updated target"}
	if err := r.Accept(t.Context(), "rechecked", codeReviewer(h), e.Revision, report); err != nil {
		t.Fatal(err)
	}
	if err := r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	e = r.Snapshot()
	if !e.FinishReceipts[n.OperationID].Superseded || !e.reviewHandedOff() || a.writes.Load() != 1 || len(e.CodeTransitions) != 2 {
		t.Fatal(e.SavedCodeNext())
	}
}

func TestCodeReviewedHandoffInFlight(t *testing.T) {
	h, a, _, _ := plannedOperation(t, taskapi.Submit, false)
	r := h.r
	originalSettle := r.host.Settle
	defer func() { r.host.Settle = originalSettle }()
	entered, release := make(chan struct{}), make(chan struct{})
	r.host.Settle = func(ctx context.Context) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	result := make(chan error, 1)
	go func() { result <- r.AdvanceCode(t.Context()) }()
	select {
	case <-entered:
	case err := <-result:
		t.Fatal("did not enter settlement", err)
	case <-time.After(10 * time.Second):
		t.Fatal("settlement timed out")
	}
	err := r.AdvanceCode(t.Context())
	writes := a.writes.Load()
	close(release)
	if first := <-result; err != nil || first != nil || writes != 0 || a.writes.Load() != 1 {
		t.Fatal(err, first, writes)
	}
}
