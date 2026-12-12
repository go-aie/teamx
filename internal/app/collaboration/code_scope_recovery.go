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
			if r.record.Phase != "blocked" {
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
	_ = r.saveFreshness()
	recoverable := r.record.scopeRecoveryAllowed() && r.record.LocalSettled
	r.mu.Unlock()
	if recoverable {
		r.recoverCodeScope(ctx, o)
	}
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
	if !r.record.scopeRecoveryAllowed() || !r.record.LocalSettled || r.externallyPaused.Load() || r.host.Resume == nil {
		r.mu.Unlock()
		return
	}
	failure := *r.record.ScopeFailure
	claim := r.record.Claim
	r.mu.Unlock()
	use, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var err error
	if r.host.CheckRecovery != nil {
		err = r.host.CheckRecovery(use)
	}
	var grant taskapi.AuthorityObservation
	if err == nil {
		grant, err = r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: claim})
	}
	r.mu.Lock()
	if !r.record.scopeRecoveryAllowed() || !reflect.DeepEqual(r.record.ScopeFailure, &failure) || r.externallyPaused.Load() {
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
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err == nil && !r.codeAllowed() {
		err = taskapi.ErrOwnershipLost
	}
	if err == nil && r.host.CheckStart != nil {
		err = r.host.CheckStart()
	}
	if err == nil && r.host.CheckTechnical != nil {
		err = r.host.CheckTechnical()
	}
	if err != nil {
		f := codeFailure("scope_recovery", err)
		changed := !reflect.DeepEqual(r.record.RecoveryFailure, f)
		if !transientCodeFailure(f.Reason) {
			changed = changed || r.record.ScopeFailure.ResumePhase != ""
			r.record.ScopeFailure.ResumePhase = ""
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
	r.record.Phase = failure.ResumePhase
	r.record.LocalSettled = false
	r.record.Error = ""
	err = r.save()
	submitted := r.record.submissionOwnsCoding()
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
