package collaboration

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/codetiming"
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
		e.CodeCompletion != nil && (before.CodeCompletion == nil || before.CodeCompletion.State != e.CodeCompletion.State) ||
		before.HasActiveDeliverySubmission() && (before.CodeStage() != e.CodeStage() || !e.HasActiveDeliverySubmission() || before.ControlRevision != e.ControlRevision)
}

const (
	codeRefreshLimit   = 5 * time.Second
	codeLongLimit      = 20 * time.Second
	codeLongMinimum    = 18 * time.Second
	codeHandoffLimit   = 15 * time.Second
	codeHandoffMinimum = 10 * time.Second
	codeMergeMinimum   = 15 * time.Second
)

// CodeBudget is a scheduling hint. Only the original operation may admit I/O.
type CodeBudget struct {
	Limit, Minimum time.Duration
}

// NeedsLongerTurn wakes the dispatcher once when a short observation
// unlocked a long step without changing the business revision.
func (b CodeBudget) NeedsLongerTurn(r *Runner, after Execution) bool {
	return b.Limit == codeRefreshLimit && r.CodeStepBudget(after).Minimum > b.Limit
}

// CanContinueSubmission only follows a confirmed receipt of the same first
// submission. Recovery, rework and Lead decisions keep their own turns.
func (r *Runner) CanContinueSubmission(before, after Execution) bool {
	if !before.InitialCodeSubmission() || before.ControlRevision != after.ControlRevision {
		return false
	}
	s := before.DeliverySubmissions[0]
	if s.Proof != nil || len(after.DeliverySubmissions) != 1 || after.DeliverySubmissions[0].ID != s.ID {
		return false
	}
	if after.InitialCodeSubmission() {
		next := after.submissionView(after.DeliverySubmissions[0])
		return next.State == "processing" && next.OperationID != before.submissionView(s).OperationID
	}
	if after.DeliveryID != s.ID || after.Phase != "delivery_ready" {
		return false
	}
	n := after.CodeReviewNext(r.definition, time.Now())
	return n != nil && n.Owner == "service" && (n.Action == "automatic_submit" || n.Action == "reviewed_submit")
}

// InitialCodeSubmission limits parallel work to the first ordinary submission.
// Rework, uncertain writes, handoff and merge keep their existing serial owner.
func (e Execution) InitialCodeSubmission() bool {
	return e.CodePreparation != nil && e.CodePreparation.Receipt != nil && e.codingPhaseAllowed() &&
		e.Delivery == nil && e.TechnicalID == "" && e.Error == "" && e.RecoveryFailure == nil && e.RenewalFailure == nil &&
		len(e.DeliverySubmissions) == 1 && e.HasActiveDeliverySubmission() &&
		!e.pendingCodeIO() && !e.technicalRecovery()
}

// CodeTiming links the original operation (including a newly saved intent)
// to the next owner. A zero retry time does not imply admission.
func (r *Runner) CodeTiming(before, after Execution) (operation, owner, action string, retryMS int64) {
	switch {
	case before.HasActiveDeliverySubmission():
		operation = before.submissionView(*before.activeDeliverySubmission()).OperationID
	case len(after.CodeTransitions) > len(before.CodeTransitions):
		operation = string(after.CodeTransitions[len(after.CodeTransitions)-1].Request.RequestID)
	case len(after.CodeMerges) > len(before.CodeMerges):
		operation = after.CodeMerges[len(after.CodeMerges)-1].Request.RequestID
	case after.CodeCompletion != nil:
		operation = string(after.CodeCompletion.Request.RequestID)
	case before.FinishID != "":
		operation = before.FinishID
	}
	if after.BusinessCompleted() {
		return operation, "", "completed", 0
	}
	if after.submissionAuthorityCheck() != nil {
		if n, _ := r.dispatchCodeNext(after); n != nil {
			return operation, n.Owner, n.Action, 0
		}
	}
	if s := after.activeDeliverySubmission(); s != nil {
		if c := s.Proof; c != nil {
			if c.RetryAt.IsZero() {
				return operation, "operator", "reconcile", 0
			}
			return operation, "service", "submit_delivery", c.RetryAt.UnixMilli()
		}
		return operation, after.submissionView(*s).Owner, after.CodeStage(), 0
	}
	if n, _ := r.dispatchCodeNext(after); n != nil {
		owner, action = n.Owner, n.Action
	}
	if c := after.currentMergeCheck(); c != nil && !c.RetryAt.IsZero() {
		retryMS = c.RetryAt.UnixMilli()
	}
	r.mu.Lock()
	if r.handoffRetryID == after.FinishID && !r.handoffRetryAt.IsZero() {
		retryMS = r.handoffRetryAt.UnixMilli()
	}
	r.mu.Unlock()
	return
}

// CodeStage labels service timings only. It never admits an action.
func (e Execution) CodeStage() string {
	if e.stoppingAcquire() {
		return "inspect_acquire"
	}
	if e.publicationCheckIndex() >= 0 {
		return "inspect_publication"
	}
	if e.submissionAuthorityCheck() != nil {
		return "inspect_authority"
	}
	if s := e.activeDeliverySubmission(); s != nil {
		if s.Managed != nil && s.Managed.Result == "" {
			return "commit"
		}
		switch e.submissionView(*s).OperationID {
		case s.ID:
			return "deliver"
		case s.ReviewRequestID:
			return "review"
		}
		return "publish"
	}
	if c := e.CodeCompletion; c != nil {
		switch c.State {
		case "acknowledged":
			return "inspect_completion"
		case "applied":
			return "settle_result"
		}
	}
	if e.appliedMerge() != nil {
		return "finish"
	}
	if e.reviewHandedOff() {
		return "review_or_merge"
	}
	return "handoff"
}

func (b CodeBudget) Fits(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	return ctx.Err() == nil && (!ok || time.Until(deadline) >= b.Minimum)
}

// A long rotation can outlive the observation freshness window. Preserve
// the scheduling decision of a deferred refresh for this delivery only.
// The merge itself always reads the candidate and gates again.
func (r *Runner) dispatchCodeNext(e Execution) (*CodeNext, bool) {
	r.mu.Lock()
	deferred := r.deferredMergeID != "" && r.deferredMergeID == e.DeliveryID
	r.mu.Unlock()
	now := time.Now()
	if deferred && e.CodeReviewObservation != nil {
		now = e.CodeReviewObservation.Snapshot.ObservedAt
	}
	return e.CodeReviewNext(r.definition, now), deferred
}

// CodeStepBudget uses only saved facts. When a short refresh makes a gate
// ready, the next turn can reserve a full merge window.
func (r *Runner) CodeStepBudget(e Execution) CodeBudget {
	short := CodeBudget{Limit: codeRefreshLimit}
	long := CodeBudget{Limit: codeLongLimit, Minimum: codeLongMinimum}
	handoff := CodeBudget{Limit: codeHandoffLimit, Minimum: codeHandoffMinimum}
	if r.definition.CodePolicy != nil && !r.externallyPaused.Load() && e.ControlPending == "" && e.stoppingAcquire() {
		return handoff
	}
	if r.definition.CodePolicy == nil || r.externallyPaused.Load() || e.Paused || e.ControlPending != "" || e.StopRequested || e.CodingEnded() || e.Delivery == nil && !e.HasActiveDeliverySubmission() {
		return CodeBudget{}
	}
	// The maintenance and scope readers own recovery. A saved submission
	// must not consume a publication turn until both checks have settled.
	if e.unresolvedMerge() != nil || e.checkingAuthority(time.Now()) {
		return CodeBudget{}
	}
	if e.pendingCommit() {
		return CodeBudget{}
	}
	if e.technicalRecovery() {
		return handoff
	}
	if e.checkingSubmission() {
		return long
	}
	if e.submissionAuthorityCheck() != nil {
		return CodeBudget{}
	}
	if e.pendingCodeIO() {
		return short
	}
	if c := e.currentMergeCheck(); c != nil && time.Now().Before(c.RetryAt) {
		return CodeBudget{}
	}
	if s := e.activeDeliverySubmission(); s != nil {
		if c := s.Proof; c != nil && (c.RetryAt.IsZero() || time.Now().Before(c.RetryAt) || !e.acceptsBusinessUpdates()) {
			return CodeBudget{}
		}
		// Final delivery assembly still checks the workspace, remote branch,
		// Review, task scope and authority. It needs the same complete window
		// as publication; saved references do not make these checks local.
		return long
	}
	if e.TechnicalID != "" || e.RecoveryFailure != nil || e.RenewalFailure != nil || e.Error != "" {
		return short
	}
	n, _ := r.dispatchCodeNext(e)
	if n != nil && n.Owner == "service" {
		switch n.Action {
		case "automatic_submit", "reviewed_submit":
			return handoff
		case "automatic_merge", "automatic_finish", "reviewed_finish":
			return long
		}
	}
	return short
}

func (e Execution) pendingCodeIO() bool {
	return e.PendingID != "" || e.unresolvedMerge() != nil || e.codeTransitionUnknown() || e.publicationPending() || e.reviewPending()
}

// AdvanceCode owns one dispatch turn. Each write re-enters its original
// admission and receipt path. No caller supplies a step, mode or write ID.
func (r *Runner) AdvanceCode(ctx context.Context) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	if r.preparationDone != nil {
		r.mu.Unlock()
		codetiming.Gate(ctx, "code_io_busy")
		return nil
	}
	if r.record.FinishID == r.handoffRetryID && time.Now().Before(r.handoffRetryAt) {
		r.mu.Unlock()
		codetiming.Gate(ctx, "handoff_backoff")
		return nil
	}
	e := cloneExecution(r.record)
	r.mu.Unlock()
	budget := r.CodeStepBudget(e)
	if budget.Limit == 0 || !budget.Fits(ctx) {
		return nil
	}
	if budget.Minimum > 0 {
		defer func(parent context.Context) { r.checkIdleCodeTurn(parent, e, err) }(ctx)
	}
	limit := budget.Limit
	// A standalone turn (without a Room deadline) may refresh a gate
	// and continue in the same turn. The read itself always stays short.
	if e.reviewHandedOff() && automaticTask(r.definition, e) && e.appliedMerge() == nil {
		limit = codeLongLimit
	}
	ctx, cancelStep := context.WithTimeout(ctx, limit)
	defer cancelStep()

	if e.stoppingAcquire() {
		if r.host.CheckRecovery != nil {
			if err := r.host.CheckRecovery(ctx); err != nil {
				return err
			}
		}
		return r.inspectCodeStop(ctx, true)
	}
	automatic := automaticTask(r.definition, e)
	attention := func() error {
		if e.Delivery != nil && e.TechnicalID == "" && r.host.Attention != nil && (automatic || e.RecoveryFailure != nil || e.SavedCodeNext() != nil || e.reviewHandedOff()) {
			return r.host.Attention(ctx, e)
		}
		return nil
	}
	if e.technicalRecovery() {
		return r.advanceTechnical(ctx, e.TechnicalPending)
	}
	if i := e.publicationCheckIndex(); i >= 0 {
		if !r.submissionMu.TryLock() {
			return nil
		}
		defer r.submissionMu.Unlock()
		r.mu.Lock()
		if r.externallyPaused.Load() || r.record.publicationCheckIndex() != i || r.preparationDone != nil {
			r.mu.Unlock()
			return nil
		}
		if err := r.publicationIO(ctx, i, true, true); err != nil {
			return err
		}
		after := r.Snapshot()
		if after.CodePublications[i].State == "not_applied" && r.host.Attention != nil && !after.Paused && !after.StopRequested {
			return r.host.Attention(ctx, after)
		}
		return nil
	}
	if id := e.reviewCheckID(); id != "" {
		if !r.submissionMu.TryLock() {
			return nil
		}
		defer r.submissionMu.Unlock()
		r.mu.Lock()
		if r.externallyPaused.Load() || r.record.reviewCheckID() != id || r.preparationDone != nil {
			r.mu.Unlock()
			return nil
		}
		return r.reviewIO(ctx, len(r.record.CodeReviews)-1, true, true)
	}
	// Unresolved merges have a separately budgeted, read-only observer.
	if e.pendingCodeIO() {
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

	n, deferred := r.dispatchCodeNext(e)
	if n != nil && n.Owner == "service" {
		switch n.Action {
		case "reviewed_submit", "reviewed_finish":
			if e.ServiceReviewed(r.definition) {
				return r.advanceReviewed(ctx, n)
			}
		case "automatic_submit", "automatic_finish":
			if automatic && n.OperationID != "" {
				return r.advanceAutomaticAction(ctx, n.Action, n.OperationID)
			}
		}
	}
	if e.FinishID != "" {
		return attention()
	}
	if n != nil && n.Action == "reconcile" {
		return nil
	}
	if n != nil && n.Action == "request_changes" && len(n.Reasons) > 0 && n.Reasons[0] == codeapi.MergeConflict {
		return attention()
	}

	// A paired preflight observes the original Review and source together.
	// Stale and waiting Reviews still need the short refresh to become ready.
	readyMerge := automatic && n != nil && n.Owner == "service" && n.Action == "automatic_merge"
	retryMerge := readyMerge && (e.currentMergeCheck() != nil || deferred)
	pairedRefresh := readyMerge && !retryMerge && r.host.Code.candidateReader() != nil
	if e.reviewHandedOff() && e.appliedMerge() == nil && !retryMerge && !pairedRefresh {
		use, cancel := context.WithTimeout(ctx, codeRefreshLimit)
		started := time.Now()
		err := r.refreshCodeReview(use)
		logCodeStep(ctx, use, e, "refresh_review", started, err)
		cancel()
		if err != nil {
			return err
		}
		e = r.Snapshot()
		n = e.CodeReviewNext(r.definition, time.Now())
	}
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
	if n.Action == "automatic_merge" {
		ready := (CodeBudget{Minimum: codeMergeMinimum}).Fits(ctx)
		r.mu.Lock()
		r.deferredMergeID = ""
		if !ready {
			r.deferredMergeID = e.DeliveryID
		}
		r.mu.Unlock()
		if !ready {
			return ctx.Err()
		}
		if n.MergeRequestID != "" {
			return r.mergeCode(ctx, n.MergeRequestID, "", e.Revision, MergeInput{DeliveryID: e.DeliveryID}, resumeAutomaticMerge)
		}
		if pairedRefresh {
			err := r.mergeCode(ctx, e.automaticActionID(n.Action), "", e.Revision, MergeInput{DeliveryID: e.DeliveryID}, dispatchAutomaticMerge)
			if err != errMergeReadinessChanged {
				return err
			}
			e = r.Snapshot()
			if next := e.CodeReviewNext(r.definition, time.Now()); next != nil && (next.Owner == "lead" || next.Owner == "operator") {
				return attention()
			}
			return nil
		}
	}
	return r.advanceAutomaticAction(ctx, n.Action, e.automaticActionID(n.Action))
}

// ErrSubmissionWaiting identifies a live member or outstanding tool call.
var ErrSubmissionWaiting = errors.New("delivery waiting for worker")

type idleCodeStep struct {
	control                          uint64
	operation, stage, action, reason string
}

// A revision alone can be a duplicate failure save. Diagnose only the
// same runnable step, without inferring a business outcome from the count.
func (r *Runner) checkIdleCodeTurn(ctx context.Context, before Execution, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var d *Diagnostic
	if errors.Is(err, ErrSubmissionWaiting) || errors.As(err, &d) && d.Reason == ReasonOperationPending || ctx.Err() != nil || before.ControlRevision != r.record.ControlRevision || r.preparationDone != nil ||
		r.externallyPaused.Load() || r.deferredMergeID != "" {
		r.idleCodeTurns = 0
		return
	}
	if s := r.record.ownedSubmission(); s != nil && s.Proof != nil {
		r.idleCodeTurns = 0
		return
	}
	n := r.record.CodeReviewNext(r.definition, time.Now())
	if n == nil || n.Owner != "service" || n.Action == "await_native_checks" || n.Action == "await_native_approval" {
		r.idleCodeTurns = 0
		return
	}
	previous := before.CodeReviewNext(r.definition, time.Now())
	if previous == nil || previous.Owner != n.Owner || previous.Action != n.Action || previous.OperationID != n.OperationID || before.CodeStage() != r.record.CodeStage() || before.Phase != r.record.Phase || before.DeliveryID != r.record.DeliveryID {
		r.idleCodeTurns = 0
		return
	}
	key := idleCodeStep{control: before.ControlRevision, operation: n.OperationID, stage: before.CodeStage(), action: n.Action}
	if err != nil {
		key.reason = codeFailure(key.stage, err).Reason
	}
	if key != r.idleCodeStep {
		r.idleCodeStep, r.idleCodeTurns = key, 0
	}
	if r.idleCodeTurns >= 3 {
		return
	}
	r.idleCodeTurns++
	if r.idleCodeTurns == 3 {
		slog.WarnContext(ctx, "collaboration service step did not advance", "room", r.assignment.Worker.RoomInstance,
			"assignment", r.assignment.ID, "revision", before.Revision, "control_revision", before.ControlRevision, "action", n.Action, "stage", key.stage, "reason", key.reason)
	}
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

// waitReviewRefreshLocked yields to the current read only. Keep new refreshes
// out until the caller has reacquired mu and can repeat admission. A true
// result means the wait expired. The caller checks cancellation separately.
func (r *Runner) waitReviewRefreshLocked(ctx context.Context) (expired bool) {
	done := r.preparationDone
	r.reviewWaiters++
	r.mu.Unlock()
	timer := time.NewTimer(codeRefreshLimit)
	select {
	case <-ctx.Done():
	case <-done:
	case <-timer.C:
		expired = true
	}
	timer.Stop()
	r.mu.Lock()
	r.reviewWaiters--
	return expired
}

// refreshCodeReview observes the original handed-off Review for either mode.
// The retained dispatcher owns this read; projections never poll the platform.
// It does not accept, merge, or settle work on the Lead's behalf.
func (r *Runner) refreshCodeReview(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.record
	if r.reviewWaiters > 0 || r.host.Code == nil || r.host.Code.Reviews == nil || r.externallyPaused.Load() || e.Paused || e.StopRequested || e.ControlPending != "" || e.CodingEnded() || e.TechnicalID != "" || e.Delivery == nil || !e.reviewHandedOff() || e.appliedMerge() != nil || e.unresolvedMerge() != nil || e.PendingID != "" {
		return nil
	}
	if err := r.codeTechnicalSafety(""); err != nil {
		return err
	}
	o, err := r.readDeliveryReview(ctx)
	if err != nil {
		if f := codeFailure("review_observation", err); accessDenied(f.Reason) && r.record.RecoveryFailure == nil && r.record.Phase == "awaiting_review" && r.record.Error == "" && r.record.acceptsBusinessUpdates() {
			r.record.RecoveryFailure = f
			r.record.Phase, r.record.Error = "blocked", "code_recovery_requires_reconciliation"
			return errors.Join(err, r.save())
		}
		if r.retryCodeObservation("review_observation", err) && r.record.RecoveryFailure != nil {
			return errors.Join(err, r.save())
		}
		return err
	}
	r.codeReadFailures = 0
	r.record.CodeReviewObservation = &o
	return r.saveFreshness()
}

// Called with mu held, after saving the original grant loss. This read is
// evidence for the operator only. It cannot resume work or settle a write.
func (r *Runner) observeLostReview(ctx context.Context) error {
	e := r.record
	if r.host.Code.Reviews == nil || !e.LocalSettled || e.StopRequested || (e.ControlPending != "" && e.ControlReceipts[e.ControlPending].Action != "reconcile") || e.TechnicalID != "" ||
		e.unresolvedCodeWriteID() != "" || e.unresolvedMerge() != nil || e.appliedMerge() != nil || e.codeTransitionPending() || e.CodeCompletion != nil {
		return nil
	}
	review := e.currentCodeReviewRecord()
	if review == nil || e.Delivery == nil || e.Delivery.ReviewSnapshot == nil || review.Input.PublicationID != e.Delivery.PublicationID ||
		!review.Snapshot.SameCandidate(*e.Delivery.ReviewSnapshot) || !r.reviewMatches(*review) {
		return nil
	}
	use, cancel := context.WithTimeout(ctx, codeRefreshLimit)
	defer cancel()
	o, err := r.readDeliveryReview(use)
	if err != nil || r.record.Authority != e.Authority || r.record.StopRequested || o.Snapshot.Review != e.Delivery.ReviewSnapshot.Review {
		return nil
	}
	r.record.CodeReviewObservation = &o
	return r.saveFreshness()
}

// Caller holds mu. Share the cancellable business I/O slot with regular refresh.
func (r *Runner) readDeliveryReview(ctx context.Context) (codeapi.ReviewObservation, error) {
	before := r.record
	review := before.currentCodeReview()
	if review == nil {
		return codeapi.ReviewObservation{}, codeapi.ErrConflict
	}
	ref := review.Review
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return codeapi.ReviewObservation{}, err
	}
	r.refreshingReview = true
	defer func() { r.refreshingReview = false; finish() }()
	r.mu.Unlock()
	o, err := r.host.Code.Reviews.Read(codetiming.Purpose(use, "refresh"), ref)
	r.mu.Lock()
	if r.record.ControlRevision != before.ControlRevision || r.record.DeliveryID != before.DeliveryID {
		return codeapi.ReviewObservation{}, codeapi.ErrConflict
	}
	if err == nil {
		err = use.Err()
	}
	if err == nil && !freshCode(o.Snapshot.ObservedAt) {
		err = codeapi.ErrUnavailable
	}
	return o, err
}
