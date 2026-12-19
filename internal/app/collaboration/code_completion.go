package collaboration

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/identity"
)

// One completion intent extends the original FinishReceipt owner. Claim is the
// original private generation, including after native liveness has ended.
type CodeCompletion struct {
	Assignment Assignment
	Bindings   codeapi.Bindings
	BindingID  string
	Claim      taskapi.ClaimRef
	Request    taskapi.CompletionRequest
	State      string // planned, pending, acknowledged, applied, not_applied
	Receipt    *taskapi.CompletionObservation
	Failure    *codeapi.Failure `json:",omitempty"`
}
type CompletionView struct {
	Basis           CodeActionBasis  `json:"basis,omitzero"`
	ResultVerified  bool             `json:"result_verified"`
	RequestID       string           `json:"request_id"`
	MergeRequestID  string           `json:"merge_request_id"`
	State           string           `json:"state"`
	Failure         *codeapi.Failure `json:"failure,omitempty"`
	SourceCompleted bool             `json:"source_completed"`
}

func (e Execution) completionView() *CompletionView {
	c := e.CodeCompletion
	if c == nil {
		return nil
	}
	f := e.FinishReceipts[string(c.Request.RequestID)]
	return &CompletionView{f.Basis, f.ResultVerified, string(c.Request.RequestID), c.Request.Merge.RequestID, c.State, c.Failure, c.State == "applied" && c.Receipt != nil}
}

// A later human grant is bounded to one Assignment, repository/target and
// authenticated human message. It does not mutate the frozen Definition.
type FinalMergeAuthorization struct {
	CreatedAt    time.Time             `json:"created_at,omitempty"`
	ID           string                `json:"id"`
	By           string                `json:"by"`
	Source       identity.RoomIdentity `json:"source"`
	SourceSeq    uint64                `json:"source_seq"`
	AssignmentID string                `json:"assignment_id"`
	Target       codeapi.BranchRef     `json:"target"`
	Revision     uint64                `json:"revision"`
}

// Matches retains historical source grants and accepts grants recorded in the
// exact collaboration Room. Both require the frozen original human and target.
func (a FinalMergeAuthorization) Matches(d Definition, assignmentID string) bool {
	return d.CodePolicy != nil && a.AssignmentID == assignmentID && a.Target == d.CodePolicy.Target &&
		(a.Source == d.Source || a.Source == d.Lead.RoomIdentity) && a.SourceSeq > 0 && a.By == d.CodePolicy.Authorization.HumanID
}

// AuthorizeFinalMerge is called only by the authenticated human host after it
// verifies the actual human message. No technical verdict grants it.
func (r *Runner) AuthorizeFinalMerge(ctx context.Context, id, by string, revision uint64, source identity.RoomIdentity, seq uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.definition.CodePolicy
	if p == nil || r.assignment.Task != r.definition.Integration {
		return codeapi.ErrUnsupported
	}
	grant := FinalMergeAuthorization{ID: id, By: by, Source: source, SourceSeq: seq, AssignmentID: r.assignment.ID, Target: p.Target, Revision: revision}
	if r.record.FinalAuthorization != nil {
		grant.CreatedAt = r.record.FinalAuthorization.CreatedAt
	} else {
		grant.CreatedAt = time.Now().UTC()
	}
	if old := r.record.FinalAuthorization; old != nil {
		if *old == grant {
			return nil
		}
		return codeapi.ErrConflict
	}
	if by != p.Authorization.HumanID || (source != r.definition.Source && source != r.definition.Lead.RoomIdentity) || seq == 0 {
		return taskapi.ErrPermissionDenied
	}
	if err := r.codeTechnicalSafety(id); err != nil {
		return err
	}
	if r.record.ScopeFailure != nil {
		return rejected(taskapi.ErrConflict, "task_facts_require_reconciliation", "execution", "Task facts require reconciliation before final authorization. Refresh the task and wait for the authorization step.", id)
	}
	if revision == 0 || revision != r.record.Revision {
		return revisionRejected(revision, r.record.Revision, id)
	}
	if !codeText(id) || r.record.idUsed(id) {
		return codeapi.ErrConflict
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	before := cloneExecution(r.record)
	r.record.FinalAuthorization = &grant
	if err := r.save(); err != nil {
		r.record = before
		r.publishAdmission()
		return err
	}
	return nil
}

func completionUnknown(id string, cause error) error {
	return &Diagnostic{Cause: errors.Join(codeapi.ErrOutcomeUnknown, cause), Reason: "code_completion_unknown", Field: "operation_id", OperationID: id, Outcome: "unknown", Hint: "Code is already merged. Preserve the original finish ID/body and responsibility. Only operator reconcile inspects official completion read-only; do not merge again, reacquire or issue an unfenced close."}
}
func (r *Runner) completionMatches(c *CodeCompletion) bool {
	m := r.record.appliedMerge()
	return c != nil && r.host.Code != nil && c.Assignment == r.assignment && c.Bindings == r.host.Code.Bindings && c.BindingID == r.host.Code.BindingID && c.Claim == r.record.Claim && c.Request.Task == r.assignment.Task && m != nil && reflect.DeepEqual(c.Request.Merge, *m.Receipt)
}

func (e Execution) appliedCompletion() bool {
	c := e.CodeCompletion
	return c != nil && c.State == "applied" && c.Receipt != nil && e.appliedMerge() != nil
}

func (r *Runner) checkCompletion(c *CodeCompletion, o taskapi.CompletionObservation) error {
	if o.RequestID != c.Request.RequestID || o.Task != c.Request.Task || o.MergeRequestID != c.Request.Merge.RequestID || o.Fact.Ref != o.Task || o.Fact.State != taskapi.Completed || o.Fact.Claimed || o.Fact.Handoff != nil || !freshCode(o.ObservedAt) {
		return codeapi.ErrConflict
	}
	return nil
}

func (r *Runner) finishCode(ctx context.Context, id, by string, refs ...string) error {
	return r.finishCodeWithBasis(ctx, id, by, false, refs...)
}

func (r *Runner) finishCodeWithBasis(ctx context.Context, id, by string, automatic bool, refs ...string) error {
	if len(refs) != 2 {
		return taskapi.ErrInvalid
	}
	r.mu.Lock()
	if !automatic {
		if _, err := r.codeVerifier(by); err != nil {
			r.mu.Unlock()
			return err
		}
	}
	if old, ok := r.record.FinishReceipts[id]; ok {
		if (old.Basis.Kind == "automatic") != automatic || old.By != by || old.Action != taskapi.CloseCompleted || old.DeliveryID != refs[0] || old.AcceptanceID != refs[1] {
			r.mu.Unlock()
			return codeapi.ErrConflict
		}
		if old.Done {
			r.mu.Unlock()
			return nil
		}
		c := r.record.CodeCompletion
		if c == nil || string(c.Request.RequestID) != id {
			r.mu.Unlock()
			return codeapi.ErrConflict
		}
		state := c.State
		r.mu.Unlock()
		if state == "pending" {
			return completionUnknown(id, nil)
		}
		if state == "not_applied" {
			return codeapi.ErrNotApplied
		}
		return r.runCodeCompletion(ctx, false)
	}
	basis := r.record.actionBasis(refs[1], automatic, taskapi.CloseCompleted)
	err := r.planCodeCompletionLocked(id, FinishReceipt{Basis: basis, By: by, Action: taskapi.CloseCompleted, DeliveryID: refs[0], AcceptanceID: refs[1]})
	r.mu.Unlock()
	if err != nil {
		return err
	}
	return r.runCodeCompletion(ctx, false)
}

func (r *Runner) planCodeCompletionLocked(id string, f FinishReceipt) error {
	if err := r.resultSafety(id); err != nil {
		return err
	}
	if !r.host.Code.Closure.SafeTaskCompletion {
		return &codeapi.ClosureUnsupported{Missing: []codeapi.ClosureBlocker{codeapi.MissingSafeTaskCompletion}}
	}
	if !codeText(id) || r.record.idUsed(id) || r.record.CodeCompletion != nil || r.record.FinishID != "" || r.record.DeliveryID != f.DeliveryID || len(r.record.FinishReceipts) >= 64 {
		return codeapi.ErrConflict
	}
	if err := r.record.requireCodeBasis(r.definition, f.Basis, f.AcceptanceID, taskapi.CloseCompleted, id); err != nil {
		return err
	}
	before := cloneExecution(r.record)
	if r.record.FinishReceipts == nil {
		r.record.FinishReceipts = map[string]FinishReceipt{}
	}
	r.record.FinishReceipts[id] = f
	r.record.FinishID = id
	r.record.FinishAction = taskapi.CloseCompleted
	r.record.CodeCompletion = &CodeCompletion{Assignment: r.assignment, Bindings: r.host.Code.Bindings, BindingID: r.host.Code.BindingID, Claim: r.record.Claim, State: "planned", Request: taskapi.CompletionRequest{Task: r.assignment.Task, RequestID: taskapi.RequestID(id), Merge: *r.record.appliedMerge().Receipt}}
	err := r.save()
	if err != nil {
		r.record = before
	}
	return err
}

// Called with mu held and the inspection slot reserved. Recovery and scheduled
// verification must prove the same request and source lifecycle.
func (r *Runner) inspectCompletionLocked(ctx context.Context, c *CodeCompletion) (taskapi.CompletionObservation, error) {
	q := c.Request
	q.ClaimRef = c.Claim
	r.mu.Unlock()
	o, err := r.host.Code.Authority.InspectCompletion(ctx, q)
	r.mu.Lock()
	if err == nil {
		err = r.checkCompletion(c, o)
	}
	return o, err
}

func (r *Runner) runCodeCompletion(ctx context.Context, inspect bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := cloneExecution(r.record).CodeCompletion
	if !r.completionMatches(c) {
		return codeapi.ErrConflict
	}
	id := string(c.Request.RequestID)
	basis := r.record.FinishReceipts[id].Basis
	scheduled := basis.Actor == "service" || basis.Kind == "automatic"
	if c.State == "planned" && inspect {
		return nil
	}
	if c.State == "pending" && !inspect {
		return completionUnknown(id, nil)
	}
	if c.State == "not_applied" {
		return codeapi.ErrNotApplied
	}
	if !inspect {
		e := r.record
		if f := e.FinishReceipts[id]; f.Basis.Actor == "service" {
			if e.FinishID != id || e.FinishAction != taskapi.CloseCompleted || f.Done || f.Superseded ||
				(c.State != "planned" && c.State != "acknowledged" && c.State != "applied") || f.NativeStarted != (c.State != "planned") ||
				!e.validServiceReceipt(id, f) {
				return codeapi.ErrConflict
			}
			if err := e.requireCodeBasis(r.definition, f.Basis, f.AcceptanceID, taskapi.CloseCompleted, id); err != nil {
				return err
			}
		}
		if err := r.resultSafety(id); err != nil {
			return err
		}
	}
	if !r.host.Code.Closure.SafeTaskCompletion {
		return &codeapi.ClosureUnsupported{Missing: []codeapi.ClosureBlocker{codeapi.MissingSafeTaskCompletion}}
	}
	before := cloneExecution(r.record)
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return err
	}
	defer finish()
	// Only the retained service retries failed verification or local
	// settlement. A native attempt always keeps its own receipt owner.
	recordFailure := func(stage string, err error) {
		failure := codeFailure(stage, err)
		if before.CodeCompletion.Failure == nil {
			slog.InfoContext(ctx, "collaboration first finish failure", "assignment", r.assignment.ID,
				"revision", before.Revision, "control_revision", before.ControlRevision, "stage", stage, "reason", failure.Reason)
		}
		r.record.CodeCompletion.Failure = failure
		if stage == "task_completion" || inspect || before.ControlRevision != r.record.ControlRevision ||
			!scheduled || r.record.RecoveryFailure != nil {
			return
		}
		if !r.retryCodeObservation(stage, err) {
			r.record.RecoveryFailure = failure
		}
	}
	stage := "settlement"
	if c.State == "planned" {
		r.mu.Unlock()
		started := time.Now()
		err = r.host.Settle(use)
		codetiming.Cleanup(use, started, err)
		r.mu.Lock()
		if err == nil {
			r.record.LocalSettled = true
			stage = "result_verification"
			r.mu.Unlock()
			err = r.inspectCodeResult(use, before)
			r.mu.Lock()
		}
		if err == nil {
			err = r.resultSafety(id)
		}
		if err == nil && (use.Err() != nil || r.record.ControlRevision != before.ControlRevision) {
			err = codeapi.ErrConflict
		}
		if err == nil {
			err = r.record.requireCodeBasis(r.definition, r.record.FinishReceipts[id].Basis, r.record.FinishReceipts[id].AcceptanceID, taskapi.CloseCompleted, id)
		}
		if err == nil {
			r.record.CodeCompletion.State = "pending"
			r.codeReadFailures = 0
			r.record.CodeCompletion.Failure = nil
			f := r.record.FinishReceipts[id]
			f.NativeStarted = true
			f.ResultVerified = r.record.Version >= 2
			f.FailureStage = ""
			r.record.FinishReceipts[id] = f
			err = r.save()
			// A failed persistence is never permission to issue the write.
			if err != nil {
				return completionUnknown(id, err)
			}
			c.State = "pending"
			stage = "task_completion"
			c.Request.ClaimRef = c.Claim
			r.activeFinish.Store(&nativeWriteCall{id, r.record.Revision, use})
			r.mu.Unlock()
			var start taskapi.CompletionStart
			if scheduled {
				start, err = taskapi.BeginCompletion(use, r.host.Code.Authority, c.Request)
			} else {
				start.Observation, err = r.host.Code.Authority.Complete(use, c.Request)
			}
			r.activeFinish.Store(nil)
			r.mu.Lock()
			if err == nil && start.Acknowledged {
				// Only a saved acknowledgement permits automatic inspection. On
				// persistence failure retain the original unknown write for recovery.
				r.record.CodeCompletion.State = "acknowledged"
				if err = r.save(); err != nil {
					r.record.CodeCompletion.State = "pending"
					return completionUnknown(id, err)
				}
				return nil
			}
			if err == nil {
				err = r.checkCompletion(c, start.Observation)
			}
			if err == nil {
				r.record.CodeCompletion.State = "applied"
				r.record.CodeCompletion.Receipt = &start.Observation
			}
		}
	} else if c.State == "acknowledged" || c.State == "pending" && inspect {
		stage = "task_completion"
		if c.State == "acknowledged" {
			stage = "completion_inspection"
		}
		var o taskapi.CompletionObservation
		o, err = r.inspectCompletionLocked(use, c)
		if err == nil {
			r.record.CodeCompletion.State = "applied"
			r.record.CodeCompletion.Receipt = &o
		}
	}
	if err != nil {
		f := r.record.FinishReceipts[id]
		f.FailureStage = stage
		recordFailure(stage, err)
		r.record.FinishReceipts[id] = f
		if stage == "task_completion" && f.NativeStarted && errors.Is(err, codeapi.ErrNotApplied) {
			r.record.CodeCompletion.State = "not_applied"
		}
		if saveErr := r.save(); saveErr != nil {
			return saveErr
		}
		if r.record.CodeCompletion.State == "pending" {
			return completionUnknown(id, err)
		}
		return err
	}
	if r.record.CodeCompletion.State != "applied" {
		return codeapi.ErrConflict
	}
	reuseInspection := !inspect && c.State == "applied" && c.Receipt != nil &&
		r.inspectedCompletionRevision != 0 && r.inspectedCompletionRevision == r.record.Revision && r.checkCompletion(c, *c.Receipt) == nil
	r.inspectedCompletionRevision = 0
	r.record.CodeCompletion.Failure = nil
	// Persist proven remote completion before local cleanup; cleanup failure never
	// repeats Complete. Recover re-inspects the exact remote generation before join.
	if c.State != "applied" {
		f := r.record.FinishReceipts[id]
		f.FailureStage = ""
		r.record.FinishReceipts[id] = f
		if err = r.save(); err != nil {
			r.record.CodeCompletion.State = c.State
			r.record.CodeCompletion.Receipt = nil
			return completionUnknown(id, err)
		}
		if c.State == "acknowledged" && !inspect {
			r.codeReadFailures = 0
			if before.ControlRevision == r.record.ControlRevision && use.Err() == nil {
				r.inspectedCompletionRevision = r.record.Revision
			}
			return nil
		}
	}
	if c.State == "applied" && !reuseInspection {
		_, err = r.inspectCompletionLocked(use, c)
		if err != nil {
			// A failed recheck cannot erase a confirmed native receipt or
			// authorize another Complete. Block archival until revalidated.
			recordFailure("completion_inspection", err)
			if inspect || !scheduled || r.record.RecoveryFailure != nil {
				r.record.Phase = "blocked"
			}
			r.record.AcceptedBy = ""
			f := r.record.FinishReceipts[id]
			f.Done = false
			f.FailureStage = "completion_inspection"
			r.record.FinishReceipts[id] = f
			if saveErr := r.save(); saveErr != nil {
				return saveErr
			}
			return completionUnknown(id, err)
		}
	}
	// Recheck exact result acceptance, current target and dependency ancestry
	// after source completion too; an early source close cannot skip this gate.
	err = r.record.requireCodeBasis(r.definition, r.record.FinishReceipts[id].Basis, r.record.FinishReceipts[id].AcceptanceID, taskapi.CloseCompleted, id)
	if err == nil {
		completedSnapshot := cloneExecution(r.record)
		r.mu.Unlock()
		err = r.inspectCodeResult(use, completedSnapshot)
		r.mu.Lock()
	}
	if err != nil {
		f := r.record.FinishReceipts[id]
		f.Done = false
		f.ResultVerified = false
		f.FailureStage = "result_verification"
		recordFailure(f.FailureStage, err)
		r.record.FinishReceipts[id] = f
		if r.record.BusinessCompleted() {
			r.record.Phase = "blocked"
			r.record.AcceptedBy = ""
		}
		if saveErr := r.save(); saveErr != nil {
			return saveErr
		}
		return err
	}
	r.mu.Unlock()
	started := time.Now()
	err = r.host.Settle(use)
	if err == nil {
		err = r.closeWork(use, false)
	}
	codetiming.Cleanup(use, started, err)
	r.mu.Lock()
	f := r.record.FinishReceipts[id]
	if err != nil {
		r.record.LocalSettled = false
		f.FailureStage = "local_cleanup"
		recordFailure(f.FailureStage, err)
		r.record.FinishReceipts[id] = f
		return errors.Join(err, r.save())
	}
	r.codeReadFailures = 0
	r.record.LocalSettled = true
	// Late facts survive pause/stop, but do not advance business under its control.
	if use.Err() != nil || r.record.StopRequested || r.record.ControlRevision != before.ControlRevision ||
		!inspect && (r.record.Paused || r.externallyPaused.Load() || r.record.Error != "" || r.record.RecoveryFailure != nil || r.record.RenewalFailure != nil) {
		return r.save()
	}
	// A successful recheck supersedes the old scope error, never a newer
	// conflicting observation that arrived while the lock was released.
	if !reflect.DeepEqual(before.ScopeFailure, r.record.ScopeFailure) || r.record.RenewalFailure != nil ||
		(r.record.Error != "" && r.record.Error != "task_facts_require_reconciliation" && r.record.Error != "code_recovery_requires_reconciliation") {
		return errors.Join(codeapi.ErrConflict, r.save())
	}
	previous := cloneExecution(r.record)
	r.record.Verification = &taskapi.DeliveryVerification{Base: r.record.Delivery.Base, Commit: r.record.Delivery.Commit, ObservedAt: r.record.CodeCompletion.Receipt.ObservedAt}
	r.record.ScopeFailure = nil
	r.record.Phase = "completed"
	r.record.AcceptedBy = f.By
	r.record.Error = ""
	r.record.PendingID = ""
	r.record.PendingAction = ""
	f.Done = true
	f.ResultVerified = r.record.Version >= 2
	f.FailureStage = ""
	r.record.FinishReceipts[id] = f
	if err = r.save(); err != nil {
		r.record = previous
		return err
	}
	return nil
}

// A merge can end responsibility while a maintenance response is lost. Clear
// only that original maintenance intent after a fresh exact-generation read;
// neither an editing grant nor an open task is required after landing.
func (r *Runner) reconcileMergedAuthority(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.record.PendingID == "" {
		return nil
	}
	if r.record.PendingAction != "maintain" {
		return taskapi.ErrOutcomeUnknown
	}
	pending, claim := r.record.PendingID, r.record.Claim
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return err
	}
	defer finish()
	r.mu.Unlock()
	o, err := r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: claim})
	r.mu.Lock()
	if err != nil {
		return err
	}
	if use.Err() != nil || r.record.PendingID != pending || o.Task != r.assignment.Task || o.ClaimRef != claim || !freshCode(o.ObservedAt) {
		return taskapi.ErrOutcomeUnknown
	}
	if o.Responsibility == taskapi.ResponsibilityEnded {
		r.record.Authority = &o
	} else if err = r.acceptAuthority(o); err != nil {
		return err
	}
	r.record.PendingID = ""
	r.record.PendingAction = ""
	r.record.RenewalFailure = nil
	if r.record.Error == "code_authority_requires_reconciliation" {
		r.record.Error = ""
	}
	return r.save()
}
