package collaboration

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func (e Execution) automaticActionID(action string) string {
	return e.codeActionID(action)
}

func (e Execution) codeActionID(parts ...string) string {
	// Formal rework requires a new delivery ID; observation/control revisions
	// must never manufacture a different write on each tick or after restart.
	key := []string{e.Assignment.ID, e.StartID, e.DeliveryID, DeliveryDigest(e.Assignment.Task, e.Delivery)}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q", append(key, parts...))))
	return fmt.Sprintf("%x", sum[:16])
}

// CodeAdvancedSince excludes freshness-only saves so polling a waiting Review
// cannot continuously wake the Room dispatcher.
func (e Execution) CodeAdvancedSince(before Execution) bool {
	return before.Phase != e.Phase || before.FinishID != e.FinishID ||
		len(before.CodeMerges) != len(e.CodeMerges) ||
		before.HasActiveDeliverySubmission() && before.Revision != e.Revision
}

// AdvanceCode owns one dispatch turn. Each write re-enters its original
// admission and receipt path. No caller supplies a step, mode or write ID.
func (r *Runner) AdvanceCode(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	if r.preparationDone != nil || r.record.FinishID == r.handoffRetryID && time.Now().Before(r.handoffRetryAt) {
		r.mu.Unlock()
		return nil
	}
	e := cloneExecution(r.record)
	r.mu.Unlock()
	if r.definition.CodePolicy == nil || r.externallyPaused.Load() || e.Paused || e.StopRequested || e.ControlPending != "" || e.CodingEnded() {
		return nil
	}

	automatic := automaticTask(r.definition, e)
	attention := func() error {
		if e.Delivery != nil && e.TechnicalID == "" && r.host.Attention != nil && (automatic || e.RecoveryFailure != nil || e.SavedCodeNext() != nil || e.reviewHandedOff()) {
			return r.host.Attention(ctx, e)
		}
		return nil
	}
	// Unresolved merges have a separately budgeted, read-only observer.
	if e.PendingID != "" || e.unresolvedMerge() != nil || e.codeTransitionUnknown() || e.publicationPending() || e.reviewPending() {
		return attention()
	}

	// A submission can itself belong to a technical rework request. Unknown
	// publication/Review receipts stay with the original inspection owner.
	if e.HasActiveDeliverySubmission() {
		return r.advanceDeliverySubmission(ctx)
	}
	if err := r.notifyDeliverySubmission(ctx, e); err != nil {
		return err
	}
	if e.Delivery == nil || e.TechnicalID != "" {
		return nil
	}
	if e.RecoveryFailure != nil || automatic && (e.RenewalFailure != nil || e.Error != "") {
		return attention()
	}

	if n := r.ReviewedServiceNext(e); n != nil {
		return r.advanceReviewed(ctx, n)
	}
	if saved := e.SavedCodeNext(); saved != nil {
		if !automatic || saved.Owner != "service" {
			return attention()
		}
		var noticeErr error
		if saved.Action == "automatic_finish" && e.FinishReceipts[saved.OperationID].FailureStage != "" {
			noticeErr = attention()
		}
		return errors.Join(noticeErr, r.advanceAutomaticAction(ctx, saved.Action, saved.OperationID))
	}
	if e.FinishID != "" {
		return attention()
	}
	if automatic && e.rejectedDeliveryMerge() != nil {
		return attention()
	}

	// Both policies observe the original Review. Reviewed merges stay explicit.
	if e.reviewHandedOff() && e.appliedMerge() == nil {
		if err := r.refreshCodeReview(ctx); err != nil {
			return err
		}
		e = r.Snapshot()
	}
	n := e.CodeReviewNext(r.definition, time.Now())
	if !automatic {
		if n != nil && len(n.Reasons) > 0 && n.Reasons[0] == "candidate_changed" {
			return attention()
		}
		return nil
	}
	if n == nil {
		return nil
	}
	if n.Owner == "lead" || n.Owner == "operator" {
		return attention()
	}
	if n.Owner != "service" {
		return nil
	}
	return r.advanceAutomaticAction(ctx, n.Action, e.automaticActionID(n.Action))
}

func (r *Runner) advanceAutomaticAction(ctx context.Context, action, id string) error {
	switch action {
	case "automatic_submit":
		return r.SubmitAutomatic(ctx, id)
	case "automatic_merge":
		return r.MergeAutomatic(ctx, id)
	case "automatic_finish":
		return r.FinishAutomatic(ctx, id)
	}
	return nil
}

// refreshCodeReview observes the original handed-off Review for either mode.
// The retained dispatcher owns this read; projections never poll the platform.
// It does not accept, merge, or settle work on the Lead's behalf.
func (r *Runner) refreshCodeReview(ctx context.Context) error {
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
	if r.record.ControlRevision != before.ControlRevision || r.record.DeliveryID != before.DeliveryID {
		return codeapi.ErrConflict
	}
	if err == nil {
		err = use.Err()
	}
	if err == nil && !freshCode(o.Snapshot.ObservedAt) {
		err = codeapi.ErrUnavailable
	}
	if err != nil {
		if r.retryCodeObservation("review_observation", err) && r.record.RecoveryFailure != nil {
			return errors.Join(err, r.save())
		}
		return err
	}
	r.codeReadFailures = 0
	r.record.CodeReviewObservation = &o
	return r.saveFreshness()
}
