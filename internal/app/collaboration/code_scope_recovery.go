package collaboration

import (
	"context"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Only a classified failed read can retain automatic continuation intent.
// Validation failures and records predating this evidence need explicit control.
type ScopeFailure struct {
	Failure         codeapi.Failure
	ObservedAt      time.Time
	ResumePhase     string
	ControlRevision uint64
}

func (e Execution) scopeFailureView() *codeapi.Failure {
	if e.ScopeFailure == nil {
		return nil
	}
	f := e.ScopeFailure.Failure
	return &f
}

func (e Execution) scopeRecoveryAllowed() bool {
	f := e.ScopeFailure
	return f != nil && f.ResumePhase != "" && f.ControlRevision == e.ControlRevision &&
		e.Phase == "blocked" && e.Error == "task_facts_require_reconciliation" &&
		!e.Paused && !e.StopRequested && e.ControlPending == "" && e.PendingID == "" &&
		e.RenewalFailure == nil && (e.RecoveryFailure == nil || e.RecoveryFailure.Stage == "scope_recovery") &&
		e.TechnicalPending == "" && !e.publicationPending() && !e.reviewPending() &&
		!e.codeTransitionPending() && e.unresolvedMerge() == nil && e.appliedMerge() == nil &&
		e.CodeCompletion == nil && e.CodePreparation != nil && e.CodePreparation.State == "prepared" &&
		e.CodePreparation.Receipt != nil && e.HandoffSeq != 0
}

// DeliveryRecovery pins the owner at the first failed heartbeat inspection.
// Before delivery the original worker owns the input until a saved submission
// takes over. A saved delivery returns to the existing review policy.
type DeliveryRecovery struct {
	DeliveryID      string
	SubmissionID    string
	ControlRevision uint64
	StartedAt       time.Time
}

func (e Execution) deliveryRecoveryOwner() (DeliveryRecovery, bool) {
	d := DeliveryRecovery{DeliveryID: e.DeliveryID, ControlRevision: e.ControlRevision}
	if e.Paused || e.StopRequested || e.ControlPending != "" || e.TechnicalID != "" || e.TechnicalPending != "" ||
		e.FinishID != "" || e.publicationPending() || e.reviewPending() || e.codeTransitionPending() ||
		e.unresolvedMerge() != nil || e.appliedMerge() != nil || e.CodeCompletion != nil || e.reviewHandedOff() {
		return d, false
	}
	if e.Delivery != nil {
		return d, e.DeliveryID != "" && !e.HasActiveDeliverySubmission() && e.ScopeFailure == nil
	}
	if e.DeliveryID != "" || e.CodePreparation == nil || e.CodePreparation.State != "prepared" ||
		e.CodePreparation.Receipt == nil || e.HandoffSeq == 0 || e.Claim == "" {
		return d, false
	}
	if s := e.activeDeliverySubmission(); s != nil {
		if s.Author != e.Assignment.Worker || s.TechnicalID != "" || s.Input.SupersedesDeliveryID != "" || !e.submissionOwnsCoding() {
			return d, false
		}
		d.SubmissionID = s.ID
	}
	return d, true
}

// A scope timeout can win the race with the heartbeat. Retain only its
// original running intent, never a waiting, stopped or user-paused turn.
func (e Execution) beginDeliveryRecovery() *DeliveryRecovery {
	if e.RenewalFailure == nil || !e.RenewalFailure.OutcomeUnknown || e.RecoveryFailure != nil ||
		e.PendingAction != "maintain" || e.PendingID == "" {
		return nil
	}
	d, ok := e.deliveryRecoveryOwner()
	if !ok {
		return nil
	}
	if f := e.ScopeFailure; f != nil {
		if e.Phase != "blocked" || e.Error != "task_facts_require_reconciliation" || f.ControlRevision != e.ControlRevision || f.ResumePhase != "running" {
			return nil
		}
	} else if e.Error != "" || (e.Delivery != nil && e.Phase != "delivery_ready") ||
		(e.Delivery == nil && (e.Phase != "running" || e.LocalSettled)) {
		return nil
	}
	d.StartedAt = e.RenewalFailure.ObservedAt
	return &d
}

// Allow two 30s inspection intervals plus time for the last read and scope refresh.
const deliveryRecoveryWindow = 90 * time.Second

func (e Execution) checkingDeliveryAuthority(now time.Time) bool {
	d := e.DeliveryRecovery
	if d == nil || d.StartedAt.IsZero() || now.Before(d.StartedAt) || now.Sub(d.StartedAt) >= deliveryRecoveryWindow ||
		e.Phase != "blocked" || e.Error != "code_authority_requires_reconciliation" {
		return false
	}
	owner, ok := e.deliveryRecoveryOwner()
	if !ok || owner.ControlRevision != d.ControlRevision ||
		owner.DeliveryID != d.DeliveryID || owner.SubmissionID != d.SubmissionID {
		return false
	}
	if e.PendingID == "" {
		return e.RenewalFailure == nil && (e.RecoveryFailure == nil || e.RecoveryFailure.Stage == "scope_recovery" && transientCodeFailure(e.RecoveryFailure.Reason))
	}
	return e.PendingAction == "maintain" && e.RenewalFailure != nil && e.RenewalFailure.OutcomeUnknown &&
		e.RecoveryFailure != nil && e.RecoveryFailure.Stage == "authority_observe" && transientCodeFailure(e.RecoveryFailure.Reason)
}

// A settled author cannot resume coding. Keep only the intent to return to
// the existing review, and recheck the candidate before offering a decision.
func (e Execution) waitingForFinalGrant(d Definition) bool {
	if e.Phase != "awaiting_review" || !e.LocalSettled || e.Paused || e.Error != "" ||
		e.Assignment.Task != d.Integration || e.FinalAuthorization != nil || e.CodeReviewObservation == nil {
		return false
	}
	// The last observation identifies the prior step, never grants freshness.
	n := e.CodeReviewNext(d, e.CodeReviewObservation.Snapshot.ObservedAt)
	return n != nil && n.Action == "authorize_final_merge"
}

func (e Execution) checkingFinalScope(now time.Time) bool {
	f := e.ScopeFailure
	return f != nil && f.ResumePhase == "awaiting_review" && e.scopeRecoveryAllowed() &&
		e.LocalSettled && e.reviewHandedOff() && e.Delivery != nil && e.FinalAuthorization == nil &&
		e.TechnicalID == "" && e.RecoveryFailure == nil && !e.HasActiveDeliverySubmission() &&
		!now.Before(f.ObservedAt) && now.Sub(f.ObservedAt) < deliveryRecoveryWindow
}

func (e Execution) checkingAuthority(now time.Time) bool {
	return e.checkingDeliveryAuthority(now) || e.checkingFinalScope(now)
}

// Called with mu held. Join the normal cancellable inspection so an explicit
// pause or stop can interrupt the reads without waiting on the control lock.
func (r *Runner) recoverFinalScope(ctx context.Context) {
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return
	}
	defer finish()
	before := cloneExecution(r.record)
	r.mu.Unlock()
	review, grant, err := r.inspectCodeCandidate(use, before, taskapi.MergeReview)
	r.mu.Lock()
	e := &r.record
	if use.Err() != nil || r.externallyPaused.Load() || e.Revision != before.Revision || !e.checkingFinalScope(time.Now()) {
		return
	}
	if err == nil {
		err = r.acceptAuthority(grant)
		if err == nil && !e.Authority.Allows(taskapi.MergeReview, time.Now()) {
			err = taskapi.ErrOwnershipLost
		}
	}
	if err != nil {
		failure := codeFailure("scope_recovery", err)
		if transientCodeFailure(failure.Reason) {
			return
		}
		e.ScopeFailure.Failure = *failure
		e.ScopeFailure.ResumePhase = ""
	} else {
		e.CodeReviewObservation = &review
		e.Phase, e.Error, e.ScopeFailure = "awaiting_review", "", nil
	}
	_ = r.save()
}

func (r *Runner) refreshCodeFacts(ctx context.Context, o taskapi.Observation, err error) {
	r.mu.Lock()
	if !r.maintenanceReady.Load() || r.record.CodingEnded() || r.record.StopRequested {
		r.mu.Unlock()
		return
	}
	stage := "scope_read"
	if err == nil {
		stage = "scope_validation"
		var task taskapi.Task
		task, err = scopeCheckCode(r.definition, r.record, o)
		if err == nil && !freshCode(o.ObservedAt) {
			err = taskapi.ErrInvalidResponse
		}
		if err == nil && !dependencySetMatches(task, r.record.Dependencies) {
			err = taskapi.ErrConflict
		}
	}
	if err != nil {
		// An unresolved write or another failure keeps its original recovery
		// owner. Repeated scope errors must not replace that diagnostic/intent.
		if r.record.Error != "" && r.record.Error != "task_facts_require_reconciliation" {
			invalidDelivery := r.record.DeliveryRecovery != nil && (stage != "scope_read" || !transientCodeFailure(codeFailure(stage, err).Reason))
			if invalidDelivery || r.record.Phase != "blocked" {
				r.record.DeliveryRecovery = nil
				r.record.Phase = "blocked"
				_ = r.save()
			}
			r.mu.Unlock()
			return
		}
		failure := *codeFailure(stage, err)
		resume := ""
		// Only transport/read uncertainty is recoverable; an unavailable result
		// from scope validation can also mean truncated or unresolved task facts.
		if stage == "scope_read" && failure.Stage == stage && transientCodeFailure(failure.Reason) && ctx.Err() == nil {
			if r.record.ScopeFailure != nil && r.record.scopeRecoveryAllowed() {
				resume = r.record.ScopeFailure.ResumePhase
			} else if !r.externallyPaused.Load() && r.record.waitingForFinalGrant(r.definition) {
				resume = "awaiting_review"
			} else if r.record.Error == "" && !r.record.Paused && !r.record.LocalSettled && r.record.codingPhaseAllowed() {
				resume = r.record.Phase
			}
		}
		previous := r.record.ScopeFailure
		next := &ScopeFailure{Failure: failure, ResumePhase: resume, ControlRevision: r.record.ControlRevision}
		if previous != nil {
			next.ObservedAt = previous.ObservedAt
		} else {
			next.ObservedAt = time.Now().UTC()
		}
		changed := r.record.Phase != "blocked" || r.record.Error == "" || !reflect.DeepEqual(previous, next)
		r.record.ScopeFailure = next
		r.record.Phase = "blocked"
		if r.record.Error == "" {
			r.record.Error = "task_facts_require_reconciliation"
		}
		if changed {
			_ = r.save()
		}
		r.mu.Unlock()
		return
	}
	r.record.ObservedAt = o.ObservedAt
	if r.record.checkingFinalScope(time.Now()) && o.ObservedAt.After(r.record.ScopeFailure.ObservedAt) && !r.externallyPaused.Load() && ctx.Err() == nil {
		r.recoverFinalScope(ctx)
		r.mu.Unlock()
		return
	}
	if r.record.Delivery != nil && r.record.checkingDeliveryAuthority(time.Now()) && r.record.PendingID == "" && r.record.LocalSettled &&
		o.ObservedAt.After(r.record.DeliveryRecovery.StartedAt) && !r.externallyPaused.Load() && ctx.Err() == nil && r.codeAllowed() {
		r.record.Phase, r.record.Error = "delivery_ready", ""
		r.record.DeliveryRecovery = nil
		_ = r.save()
		r.mu.Unlock()
		return
	}
	_ = r.saveFreshness()
	recoverable := r.record.codingRecoveryPhase(o.ObservedAt) != ""
	r.mu.Unlock()
	if recoverable {
		r.recoverCodeScope(ctx, o)
	}
}

func (e Execution) codingRecoveryPhase(observedAt time.Time) string {
	if !e.LocalSettled || e.PendingID != "" {
		return ""
	}
	if e.scopeRecoveryAllowed() && e.ScopeFailure.ResumePhase != "awaiting_review" {
		return e.ScopeFailure.ResumePhase
	}
	if e.Delivery == nil && e.checkingDeliveryAuthority(time.Now()) && observedAt.After(e.DeliveryRecovery.StartedAt) {
		return "running"
	}
	return ""
}

// Reuse the existing scope owner, original grant, input and Session. This is
// neither general reconciliation nor a replay of any native write. controlMu
// serializes the final checks/start with pause, stop and physical settlement.
func (r *Runner) recoverCodeScope(ctx context.Context, scope taskapi.Observation) {
	if ctx.Err() != nil || !r.controlMu.TryLock() {
		return
	}
	defer r.controlMu.Unlock()
	r.mu.Lock()
	phase := r.record.codingRecoveryPhase(scope.ObservedAt)
	submitted := r.record.submissionOwnsCoding()
	if phase == "" || r.externallyPaused.Load() || !submitted && r.host.Resume == nil {
		r.mu.Unlock()
		return
	}
	revision := r.record.Revision
	// A successful heartbeat inspection has already verified the original grant.
	inspected := r.record.DeliveryRecovery != nil
	claim := r.record.Claim
	r.mu.Unlock()
	use, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var err error
	if r.host.CheckRecovery != nil {
		err = r.host.CheckRecovery(use)
	}
	var grant taskapi.AuthorityObservation
	if err == nil && !inspected {
		grant, err = r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: claim})
	}
	r.mu.Lock()
	if r.record.Revision != revision || r.record.codingRecoveryPhase(scope.ObservedAt) != phase || r.externallyPaused.Load() {
		r.mu.Unlock()
		return
	}
	if err == nil && use.Err() != nil {
		err = use.Err()
	}
	if err == nil {
		var task taskapi.Task
		task, err = scopeCheckCode(r.definition, r.record, scope)
		if err == nil && (!freshCode(scope.ObservedAt) || !dependencySetMatches(task, r.record.Dependencies)) {
			err = taskapi.ErrConflict
		}
	}
	if err == nil && !inspected {
		err = r.acceptAuthority(grant)
	}
	if err == nil && !r.codeAllowed() {
		err = taskapi.ErrOwnershipLost
	}
	if err == nil && r.host.CheckStart != nil {
		err = r.host.CheckStart("")
	}
	if err == nil && r.host.CheckTechnical != nil {
		err = r.host.CheckTechnical()
	}
	if err != nil {
		f := codeFailure("scope_recovery", err)
		changed := !reflect.DeepEqual(r.record.RecoveryFailure, f)
		if !transientCodeFailure(f.Reason) {
			changed = true
			r.record.DeliveryRecovery = nil
			if r.record.ScopeFailure != nil {
				r.record.ScopeFailure.ResumePhase = ""
			}
		}
		if changed {
			r.record.RecoveryFailure = f
			_ = r.save()
		}
		r.mu.Unlock()
		return
	}
	// Consume continuation intent before starting. A failed/uncertain Start is
	// never retried by this path. A process restart retains explicit recovery.
	r.record.ScopeFailure = nil
	r.record.RecoveryFailure = nil
	r.record.DeliveryRecovery = nil
	r.record.Phase = phase
	r.record.LocalSettled = false
	r.record.Error = ""
	err = r.save()
	r.mu.Unlock()
	if err == nil && !submitted {
		if err = r.host.Resume(use); err != nil {
			r.mu.Lock()
			r.record.Phase = "blocked"
			r.record.Error = "code_start_failed"
			r.record.RecoveryFailure = codeFailure("scope_resume", err)
			_ = r.save()
			r.mu.Unlock()
		}
	}
}
