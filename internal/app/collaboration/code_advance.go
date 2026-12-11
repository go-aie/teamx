package collaboration

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// AutomaticSubtask reads the sole frozen policy. Integration is always reviewed.
func (r *Runner) AutomaticSubtask() bool {
	return automaticTask(r.definition, Execution{Assignment: r.assignment})
}

func (e Execution) automaticActionID(action string) string {
	// Formal rework requires a new delivery ID; observation/control revisions
	// must never manufacture a different write on each tick or after restart.
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q", []string{e.Assignment.ID, e.StartID, e.DeliveryID, DeliveryDigest(e.Assignment.Task, e.Delivery), action})))
	return fmt.Sprintf("%x", sum[:16])
}

// AdvanceAutomatic executes at most one original business step. Only the
// retained Room dispatcher calls it; no caller-supplied identity or parameters
// can grant policy authority. Pending/unknown writes keep operator recovery.
func (r *Runner) AdvanceAutomatic(ctx context.Context) error {
	if !r.AutomaticSubtask() || ctx.Err() != nil {
		return ctx.Err()
	}
	e := r.Snapshot()
	if r.externallyPaused.Load() || e.Paused || e.StopRequested || e.ControlPending != "" || e.CodingEnded() || e.Delivery == nil || e.TechnicalID != "" {
		return nil
	}
	attention := func() error {
		if r.host.Attention != nil {
			return r.host.Attention(ctx, e)
		}
		return nil
	}
	if e.PendingID != "" || e.unresolvedMerge() != nil || e.codeTransitionUnknown() || e.publicationPending() || e.reviewPending() || e.RenewalFailure != nil || e.Error != "" {
		return attention()
	}
	// Saved actions always retain their original ID/body. Never turn a definite
	// remote rejection into an unchanged retry, or replay an uncertain write.
	if c := e.CodeCompletion; c != nil {
		if c.State == "pending" || c.State == "not_applied" {
			return attention()
		}
		if f := e.FinishReceipts[string(c.Request.RequestID)]; f.FailureStage != "" {
			// A failed exact-result check needs visibility even while safe local
			// preflight/settlement retries retain this same unwritten intent.
			noticeErr := attention()
			return errors.Join(noticeErr, r.FinishAutomatic(ctx, string(c.Request.RequestID)))
		}
		return r.FinishAutomatic(ctx, string(c.Request.RequestID))
	}
	if e.FinishID != "" {
		f := e.FinishReceipts[e.FinishID]
		if f.Basis.Kind != "automatic" || f.Action != taskapi.Submit {
			return nil
		}
		for _, v := range e.CodeTransitions {
			if string(v.Request.RequestID) == e.FinishID && v.State == "planned" {
				return r.SubmitAutomatic(ctx, e.FinishID)
			}
		}
		return attention()
	}
	for _, m := range e.CodeMerges {
		if m.State == codeapi.MergeRejected && m.Input.DeliveryID == e.DeliveryID {
			return attention()
		}
	}
	// Poll the original Review so waiting checks/approval can become ready.
	// GET projections never own this I/O. The actual merge repeats all checks.
	if e.reviewHandedOff() && e.appliedMerge() == nil {
		if err := r.RefreshCodeReview(ctx); err != nil {
			return err
		}
		e = r.Snapshot()
	}
	n := e.CodeReviewNext(r.definition, time.Now())
	if n == nil {
		return nil
	}
	if n.Owner == "lead" || n.Owner == "operator" {
		return attention()
	}
	if n.Owner != "service" {
		return nil
	}
	id := e.automaticActionID(n.Action)
	switch n.Action {
	case "automatic_submit":
		return r.SubmitAutomatic(ctx, id)
	case "automatic_merge":
		return r.MergeAutomatic(ctx, id)
	case "automatic_finish":
		return r.FinishAutomatic(ctx, id)
	}
	return nil
}

// RefreshCodeReview observes the original handed-off Review for either mode.
// The retained dispatcher owns this read; projections never poll the platform.
// It does not accept, merge, or settle work on the Lead's behalf.
func (r *Runner) RefreshCodeReview(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.record
	if r.host.Code == nil || r.host.Code.Reviews == nil || r.externallyPaused.Load() || e.Paused || e.StopRequested || e.ControlPending != "" || e.CodingEnded() || e.TechnicalID != "" || e.Delivery == nil || !e.reviewHandedOff() || e.appliedMerge() != nil || e.unresolvedMerge() != nil || e.PendingID != "" {
		return nil
	}
	if err := r.codeTechnicalSafety(""); err != nil {
		return err
	}
	before := cloneExecution(r.record)
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return err
	}
	defer finish()
	r.mu.Unlock()
	o, err := r.host.Code.Reviews.Read(use, before.currentCodeReview().Review)
	r.mu.Lock()
	if err != nil {
		return err
	}
	if use.Err() != nil || r.record.ControlRevision != before.ControlRevision || r.record.DeliveryID != before.DeliveryID || !freshCode(o.Snapshot.ObservedAt) {
		return codeapi.ErrConflict
	}
	r.record.CodeReviewObservation = &o
	return r.saveFreshness()
}
