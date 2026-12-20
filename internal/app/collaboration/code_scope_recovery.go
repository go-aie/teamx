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

// A confirmed reviewed merge can return to result verification. Never
// recover an unresolved merge, an automatic finish or a partial receipt here.
func (e Execution) mergedReview() bool {
	m := e.appliedMerge()
	return m != nil && m.Receipt.Result != nil && m.Basis.Kind != "automatic" &&
		e.reviewHandedOff() && e.LocalSettled && e.FinishID == "" && e.CodeCompletion == nil
}

// A failed task read can leave the grant unknown after a confirmed merge.
// Keep its original diagnostic and allow only the bounded read-only checks.
func (e Execution) retryMergedTaskRead(f *codeapi.Failure) bool {
	return f.Stage == "task_read" && (transientCodeFailure(f.Reason) || f.Reason == "unclassified") && e.mergedReview()
}

func (e Execution) scopeRecoveryAllowed() bool {
	f := e.ScopeFailure
	return f != nil && f.ResumePhase != "" && f.ControlRevision == e.ControlRevision &&
		e.Phase == "blocked" && e.Error == "task_facts_require_reconciliation" &&
		!e.Paused && !e.StopRequested && e.ControlPending == "" && e.PendingID == "" &&
		e.RenewalFailure == nil && (e.RecoveryFailure == nil || e.RecoveryFailure.Stage == "scope_recovery") &&
		e.TechnicalPending == "" && !e.publicationPending() && !e.reviewPending() &&
		!e.codeTransitionPending() && e.unresolvedMerge() == nil && (e.appliedMerge() == nil || e.mergedReview()) &&
		e.CodeCompletion == nil && e.CodePreparation != nil && e.CodePreparation.State == "prepared" &&
		e.CodePreparation.Receipt != nil && e.HandoffSeq != 0
}

// DeliveryRecovery pins the owner at the first failed heartbeat inspection.
// Before delivery the original worker owns the input until a saved submission
// takes over. A saved delivery returns to the existing review policy.
type DeliveryRecovery struct {
	DeliveryID      string
	SubmissionID    string
	AwaitingReview  bool `json:",omitempty"`
	ControlRevision uint64
	StartedAt       time.Time
}

func (e Execution) deliveryRecoveryOwner() (DeliveryRecovery, bool) {
	d := DeliveryRecovery{DeliveryID: e.DeliveryID, ControlRevision: e.ControlRevision}
	if e.Paused || e.StopRequested || e.ControlPending != "" || e.TechnicalID != "" || e.TechnicalPending != "" ||
		e.FinishID != "" || e.publicationPending() || e.reviewPending() || e.codeTransitionPending() ||
		e.unresolvedMerge() != nil || e.CodeCompletion != nil ||
		e.FinalAuthorization != nil && !e.reviewHandedOff() || e.appliedMerge() != nil && !e.mergedReview() {
		return d, false
	}
	d.AwaitingReview = e.reviewHandedOff()
	if d.AwaitingReview && (!e.LocalSettled || e.Delivery == nil) {
		return d, false
	}
	if e.Delivery != nil {
		if f := e.ScopeFailure; f != nil && (!d.AwaitingReview || f.ResumePhase != "awaiting_review" || f.ControlRevision != e.ControlRevision) {
			return d, false
		}
		return d, e.DeliveryID != "" && !e.HasActiveDeliverySubmission()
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

// A scope timeout can precede the heartbeat failure. Keep the original
// deadline and owner when the two checks overlap.
func (e Execution) beginDeliveryRecovery() *DeliveryRecovery {
	if e.RenewalFailure == nil || !e.RenewalFailure.OutcomeUnknown || e.RecoveryFailure != nil ||
		e.PendingAction != "maintain" || e.PendingID == "" {
		return nil
	}
	d, ok := e.deliveryRecoveryOwner()
	if !ok {
		return nil
	}
	d.StartedAt = e.RenewalFailure.ObservedAt
	if f := e.ScopeFailure; f != nil {
		if f.ObservedAt.Before(d.StartedAt) {
			d.StartedAt = f.ObservedAt
		}
		if e.Phase != "blocked" || e.Error != "task_facts_require_reconciliation" || f.ControlRevision != e.ControlRevision || (!d.AwaitingReview && f.ResumePhase != "running") {
			return nil
		}
	} else if d.AwaitingReview {
		if e.Error != "" || e.Phase != "awaiting_review" {
			return nil
		}
	} else if e.Error != "" || (e.Delivery != nil && e.Phase != "delivery_ready") ||
		(e.Delivery == nil && (e.Phase != "running" || e.LocalSettled)) {
		return nil
	}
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
		owner.AwaitingReview != d.AwaitingReview || owner.DeliveryID != d.DeliveryID || owner.SubmissionID != d.SubmissionID {
		return false
	}
	if e.PendingID == "" {
		return e.RenewalFailure == nil && (e.RecoveryFailure == nil || e.RecoveryFailure.Stage == "scope_recovery" && transientCodeFailure(e.RecoveryFailure.Reason))
	}
	f := e.RecoveryFailure
	return e.PendingAction == "maintain" && e.RenewalFailure != nil && e.RenewalFailure.OutcomeUnknown &&
		f != nil && (f.Stage == "authority_observe" && transientCodeFailure(f.Reason) || e.retryHeartbeatTaskRead(f))
}

// A settled delivery can return only to its original side of the handoff.
// Neither phase permits restarting the worker or inferring a transition.
func (e Execution) reviewScopeOwner(phase string) bool {
	if e.Paused || e.Delivery == nil || e.DeliveryID == "" || e.FinalAuthorization != nil && !e.reviewHandedOff() || e.appliedMerge() != nil && !e.mergedReview() ||
		e.TechnicalID != "" || e.RecoveryFailure != nil || e.HasActiveDeliverySubmission() {
		return false
	}
	if e.reviewHandedOff() {
		return phase == "awaiting_review"
	}
	return phase == "delivery_ready" && e.FinishID == ""
}

func (e Execution) withinScopeWindow(now time.Time) bool {
	f := e.ScopeFailure
	return e.scopeRecoveryAllowed() && !now.Before(f.ObservedAt) && now.Sub(f.ObservedAt) < deliveryRecoveryWindow
}

func (e Execution) checkingReviewScope(now time.Time) bool {
	return e.withinScopeWindow(now) && e.reviewScopeOwner(e.ScopeFailure.ResumePhase)
}

// A recovered heartbeat only establishes the grant. Recheck the same
// Review candidate before returning to the post-handoff phase.
func (e Execution) reviewRecoveryReady(now, observed time.Time) bool {
	if d := e.DeliveryRecovery; d != nil {
		return d.AwaitingReview && e.PendingID == "" && observed.After(d.StartedAt) && e.checkingDeliveryAuthority(now)
	}
	return e.checkingReviewScope(now) && observed.After(e.ScopeFailure.ObservedAt)
}

func (e Execution) checkingCodingScope(now time.Time) bool {
	if !e.withinScopeWindow(now) {
		return false
	}
	switch e.ScopeFailure.ResumePhase {
	case "running", "waiting", "needs_attention":
		return true
	}
	return false
}

func (e Execution) checkingAuthority(now time.Time) bool {
	return e.checkingDeliveryAuthority(now) || e.checkingReviewScope(now) || e.checkingCodingScope(now)
}

// Only these owners inspect an existing request or independently re-read
// scope and authority before writing. A validation error still fences them.
func (r *Runner) independentScopeCheck() bool {
	e := r.record
	if e.unresolvedMerge() != nil || e.checkingSubmission() {
		return true
	}
	if e.FinishID == "" && e.appliedMerge() == nil {
		return false
	}
	n := e.CodeReviewNext(r.definition, time.Now())
	if n == nil || n.Owner != "service" {
		return false
	}
	switch n.Action {
	case "automatic_submit", "reviewed_submit", "automatic_finish", "reviewed_finish", "await_transition", "await_completion":
		return true
	}
	return false
}

// Called with mu held. Join the normal cancellable inspection so an explicit
// pause or stop can interrupt the reads without waiting on the control lock.
func (r *Runner) recoverReviewScope(ctx context.Context) {
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return
	}
	defer finish()
	before := cloneExecution(r.record)
	r.mu.Unlock()
	action := before.acceptanceAction()
	var review codeapi.ReviewObservation
	var grant taskapi.AuthorityObservation
	merged := before.mergedReview()
	if a := before.FinalAuthorization; a != nil && !a.Matches(r.definition, before.Assignment.ID) {
		err = taskapi.ErrPermissionDenied
	} else if merged {
		err = r.inspectCodeResult(use, before)
		if err == nil {
			grant, err = r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: before.Assignment.Task, ClaimRef: before.Claim})
		}
	} else {
		review, grant, err = r.inspectCodeCandidate(use, before, action)
	}
	r.mu.Lock()
	e := &r.record
	if use.Err() != nil || r.externallyPaused.Load() || e.Revision != before.Revision || !e.LocalSettled || !e.reviewRecoveryReady(time.Now(), before.ObservedAt) {
		return
	}
	if err == nil {
		err = r.acceptAuthority(grant)
		if err == nil && !e.Authority.Allows(action, time.Now()) {
			err = taskapi.ErrOwnershipLost
		}
	}
	if err != nil {
		failure := codeFailure("scope_recovery", err)
		if transientCodeFailure(failure.Reason) || e.retryMergedTaskRead(failure) {
			return
		}
		if e.DeliveryRecovery != nil {
			e.DeliveryRecovery = nil
			e.RecoveryFailure = failure
		} else {
			e.ScopeFailure.Failure = *failure
			e.ScopeFailure.ResumePhase = ""
		}
	} else {
		if !merged {
			e.CodeReviewObservation = &review
		}
		if e.DeliveryRecovery != nil {
			e.Phase, e.Error, e.DeliveryRecovery, e.ScopeFailure = "awaiting_review", "", nil, nil
		} else {
			e.Phase, e.Error, e.ScopeFailure = e.ScopeFailure.ResumePhase, "", nil
		}
	}
	_ = r.save()
}

// A confirmed pause may shed a transient read error, never the pause itself.
func (e Execution) pausedScopeOwner() bool {
	if !e.Paused || e.ControlPending != "" || e.PendingID != "" || e.RenewalFailure != nil || e.RecoveryFailure != nil || e.DeliveryRecovery != nil || e.StopRequested {
		return false
	}
	f := e.ScopeFailure
	if f == nil {
		return e.Phase == "paused" && e.Error == ""
	}
	return e.Phase == "blocked" && e.Error == "task_facts_require_reconciliation" && f.ResumePhase == "paused" && f.ControlRevision == e.ControlRevision
}

func codingTaskRead(f *codeapi.Failure) bool {
	return f.Stage == "task_read" && (transientReadReason(f.Reason) || f.Reason == "unclassified")
}

// Only the original pre-delivery owner or a confirmed reviewed merge can
// wait out a task read failure during heartbeat inspection.
func (e Execution) retryHeartbeatTaskRead(f *codeapi.Failure) bool {
	return e.Delivery == nil && codingTaskRead(f) || e.retryMergedTaskRead(f)
}

func (e Execution) retryCodingTaskRead(f *codeapi.Failure) bool {
	if !codingTaskRead(f) {
		return false
	}
	return e.codingPhaseAllowed() && !e.LocalSettled || e.checkingCodingScope(time.Now())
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
		if err == nil && r.record.appliedCompletion() && !o.ObservedAt.Before(r.record.CodeCompletion.Receipt.ObservedAt) && !r.record.closedInScope(o) {
			err = codeapi.ErrConflict
		}
		if err == nil && !dependencySetMatches(task, r.record.Dependencies) {
			err = taskapi.ErrConflict
		}
	}
	if err != nil {
		// Room records the unavailable observation. Do not transfer the
		// original operation's retry budget to the background scope reader.
		if stage == "scope_read" && retryableRead(err) && r.independentScopeCheck() {
			r.mu.Unlock()
			return
		}
		// An unresolved write or another failure keeps its original recovery
		// owner. Repeated scope errors must not replace that diagnostic/intent.
		failure := codeFailure(stage, err)
		if r.record.Error != "" && r.record.Error != "task_facts_require_reconciliation" {
			// A confirmed write may be waiting only for its authority check.
			// Keep that receipt and its failure, but fence even an in-flight
			// successful check if the independent scope read lost access.
			if accessDenied(failure.Reason) && r.record.submissionAuthorityCheck() != nil && r.record.ScopeFailure == nil {
				r.record.ScopeFailure = &ScopeFailure{Failure: *failure, ObservedAt: time.Now().UTC(), ControlRevision: r.record.ControlRevision}
				_ = r.save()
			}
			invalidDelivery := r.record.DeliveryRecovery != nil && (stage != "scope_read" ||
				!transientCodeFailure(failure.Reason) && !r.record.retryHeartbeatTaskRead(failure))
			if invalidDelivery || r.record.Phase != "blocked" {
				r.record.DeliveryRecovery = nil
				r.record.Phase = "blocked"
				_ = r.save()
			}
			r.mu.Unlock()
			return
		}
		resume := ""
		// Only transport/read uncertainty is recoverable; an unavailable result
		// from scope validation can also mean truncated or unresolved task facts.
		if stage == "scope_read" && (failure.Stage == stage && transientCodeFailure(failure.Reason) ||
			failure.Stage == "task_read" && transientReadReason(failure.Reason) ||
			r.record.retryMergedTaskRead(failure) || r.record.retryCodingTaskRead(failure)) && ctx.Err() == nil {
			if r.record.pausedScopeOwner() {
				resume = "paused"
			} else if r.record.ScopeFailure != nil && r.record.scopeRecoveryAllowed() {
				resume = r.record.ScopeFailure.ResumePhase
			} else if r.record.Error == "" && !r.externallyPaused.Load() && r.record.reviewScopeOwner(r.record.Phase) {
				resume = r.record.Phase
			} else if r.record.Error == "" && !r.record.Paused && !r.record.LocalSettled && r.record.codingPhaseAllowed() {
				resume = r.record.Phase
			}
		}
		previous := r.record.ScopeFailure
		next := &ScopeFailure{Failure: *failure, ResumePhase: resume, ControlRevision: r.record.ControlRevision}
		if previous != nil {
			// A later outage must not hide a denial or reopen its recovery window.
			if accessDenied(previous.Failure.Reason) && transientCodeFailure(failure.Reason) {
				r.mu.Unlock()
				return
			}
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
	if f := r.record.ScopeFailure; f != nil && r.record.pausedScopeOwner() && o.ObservedAt.After(f.ObservedAt) && ctx.Err() == nil {
		r.record.Phase, r.record.Error, r.record.ScopeFailure = "paused", "", nil
		_ = r.save()
		r.mu.Unlock()
		return
	}
	if r.record.LocalSettled && r.record.reviewRecoveryReady(time.Now(), o.ObservedAt) && !r.externallyPaused.Load() && ctx.Err() == nil {
		r.recoverReviewScope(ctx)
		r.mu.Unlock()
		return
	}
	if r.record.Delivery != nil && r.record.checkingDeliveryAuthority(time.Now()) && !r.record.DeliveryRecovery.AwaitingReview && r.record.PendingID == "" && r.record.LocalSettled &&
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
	if e.checkingCodingScope(time.Now()) && observedAt.After(e.ScopeFailure.ObservedAt) {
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
