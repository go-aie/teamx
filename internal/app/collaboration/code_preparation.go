package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// CodeDependency preserves the author's delivery and the actual merged result
// separately. The original host supplies only completed, locally settled work.
// P3.6 owns establishing those completion facts, not the preparation adapter.
type CodeDependency struct {
	Delivery taskapi.DependencyVersion
	Result   codeapi.VersionRef
	Review   codeapi.ReviewRef
}

// CodePreparation is a bounded step on the original execution journal. It does
// not use PendingID: authority maintenance can proceed while Prepare is in I/O.
// Directory and BindingID are private host evidence, excluded from public views.
type CodePreparation struct {
	Assignment   Assignment
	Bindings     codeapi.Bindings
	BindingID    string
	Request      codeapi.PrepareRequest
	Dependencies []CodeDependency
	Receipt      *codeapi.Preparation
	State        string // pending, unknown, blocked, prepared
}
type PreparationView struct {
	RequestID  string               `json:"request_id"`
	State      string               `json:"state"`
	Branch     codeapi.BranchRef    `json:"branch"`
	Base       codeapi.VersionRef   `json:"base"`
	Required   []codeapi.VersionRef `json:"required,omitempty"`
	ObservedAt time.Time            `json:"observed_at,omitempty"`
}

func (e Execution) preparationView() *PreparationView {
	p := e.CodePreparation
	if p == nil {
		return nil
	}
	v := &PreparationView{RequestID: p.Request.RequestID, State: p.State, Branch: p.Request.Branch, Base: p.Request.Base, Required: slices.Clone(p.Request.Required)}
	if p.Receipt != nil {
		v.ObservedAt = p.Receipt.ObservedAt
	}
	return v
}
func freshCode(t time.Time) bool {
	now := time.Now()
	return !t.IsZero() && !now.Before(t) && now.Sub(t) < time.Minute
}
func (r *Runner) codeAllowed() bool {
	return r.hasCodeAuthority(taskapi.EditCode)
}
func (r *Runner) hasCodeAuthority(action taskapi.AuthorityAction) bool {
	return r.record.Authority != nil && r.record.Authority.Task == r.assignment.Task && r.record.Authority.ClaimRef == r.record.Claim && r.record.Authority.Allows(action, time.Now())
}
func (r *Runner) publishCodeAdmission() {
	a := &executionAdmission{code: true, reportable: r.record.canReport()}
	if r.record.PendingAction == "maintain" {
		a.maintenanceDone = r.maintenanceDone
	}
	p := r.record.CodePreparation
	if r.record.Authority != nil {
		a.observed = r.record.Authority.ObservedAt
		a.grantUntil = r.record.Authority.ValidUntil
	}
	a.coding = !r.record.submissionOwnsCoding() && r.record.codingPhaseAllowed() && r.record.unresolvedMerge() == nil && r.record.appliedMerge() == nil && !r.record.publicationPending() && !r.record.StopRequested && r.record.ControlPending == "" && r.record.PendingID == "" && p != nil && p.State == "prepared" && p.Receipt != nil && r.record.HandoffSeq != 0 && !r.record.reviewPending() && !r.record.codeTransitionPending() && (r.record.TechnicalID == "" || r.record.TechnicalRequests[len(r.record.TechnicalRequests)-1].Seq != 0) && r.codeAllowed()
	r.admission.Store(a)
}
func (r *Runner) acceptAuthority(o taskapi.AuthorityObservation) error {
	if o.Task != r.assignment.Task || o.ClaimRef == "" || (r.record.Claim != "" && o.ClaimRef != r.record.Claim) || !freshCode(o.ObservedAt) || o.Responsibility != taskapi.ResponsibilityHeld || !time.Now().Before(o.ValidUntil) || len(o.Allowed) == 0 ||
		(o.Maintenance.Kind != taskapi.ObserveAuthority && o.Maintenance.Kind != taskapi.MaintainAuthority) || o.Maintenance.DueAt.IsZero() || o.Maintenance.DueAt.After(o.ValidUntil) {
		return taskapi.ErrOwnershipLost
	}
	// A read started before concurrent maintenance must not shorten its grant.
	if current := r.record.Authority; current != nil && current.ObservedAt.After(o.ObservedAt) {
		if current.Responsibility != taskapi.ResponsibilityHeld || !time.Now().Before(current.ValidUntil) {
			return taskapi.ErrOwnershipLost
		}
		return nil
	}
	r.record.Claim = o.ClaimRef
	r.record.Authority = &o
	r.maintenanceReady.Store(true)
	return nil
}

// beginCode stays under the original control owner through acquisition. Only
// code preparation releases controlMu and mu; its completion re-enters them.
func (r *Runner) beginCode(ctx context.Context) error {
	r.controlMu.Lock()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	r.mu.Lock()
	if r.record.Phase != "reserved" || r.record.Paused || r.record.StopRequested || r.externallyPaused.Load() {
		r.mu.Unlock()
		r.controlMu.Unlock()
		return taskapi.ErrConflict
	}
	r.mu.Unlock()
	o, err := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	var task taskapi.Task
	if err == nil {
		task, err = r.codeScopeCheck(o)
	}
	if err == nil {
		err = r.checkCodeDependencies(task)
		if err == nil && r.assignment.Task == r.definition.Integration {
			_, err = r.codeInputs(ctx, o, r.Snapshot())
		}
	}
	if err == nil {
		var ready taskapi.Observation
		ready, err = r.facts.Ready(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
		if err == nil && (ready.Root != r.definition.Root || ready.Truncated || !freshCode(ready.ObservedAt) || !slices.ContainsFunc(ready.Tasks, func(t taskapi.Task) bool {
			return t.Ref == r.assignment.Task && t.State == taskapi.Open && !t.Claimed && t.Handoff == nil
		})) {
			err = taskapi.ErrConflict
		}
	}
	if err == nil && r.host.CheckStart != nil {
		err = r.host.CheckStart("")
	}
	if err != nil {
		r.controlMu.Unlock()
		return err
	}
	r.mu.Lock()
	r.record.Phase = "claiming"
	r.record.PendingID = r.record.StartID
	r.record.PendingAction = "acquire"
	err = r.save()
	if err == nil {
		r.activeAuthority.Store(&authorityCall{nativeWriteCall{r.record.PendingID, r.record.Revision, ctx}, r.record.PendingAction})
	}
	r.mu.Unlock()
	if err != nil {
		r.controlMu.Unlock()
		return err
	}
	grant, err := r.host.Code.Authority.Acquire(ctx, taskapi.AcquireRequest{Task: r.assignment.Task, RequestID: taskapi.RequestID(r.record.StartID), AgentLabel: r.assignment.Worker.AgentID})
	r.activeAuthority.Store(nil)
	r.mu.Lock()
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err != nil {
		r.record.Phase = "claim_unknown"
		r.record.AcquireFailure = codeFailure("authority_acquire", err)
		r.record.Error = "code_authority_requires_reconciliation"
		_ = r.save()
		r.mu.Unlock()
		r.controlMu.Unlock()
		return err
	}
	r.record.PendingID = ""
	r.record.PendingAction = ""
	r.record.Phase = "preparing_code"
	r.record.ObservedAt = o.ObservedAt
	err = r.save()
	r.mu.Unlock()
	r.controlMu.Unlock()
	if err != nil {
		return err
	}
	// Recheck scope after acquisition; a ready observation alone is insufficient.
	o, err = r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if err == nil {
		task, err = r.codeScopeCheck(o)
	}
	if err == nil {
		err = r.checkCodeDependencies(task)
		if err == nil && r.assignment.Task == r.definition.Integration {
			_, err = r.codeInputs(ctx, o, r.Snapshot())
		}
	}
	if err == nil {
		err = r.prepareCode(ctx, false)
	}
	if err != nil {
		r.blockCode("code_preparation_requires_reconciliation")
		return err
	}
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	return r.handoffCode(ctx, o, task, "")
}
func (r *Runner) checkCodeDependencies(t taskapi.Task) error {
	r.mu.Lock()
	versions := slices.Clone(r.record.Dependencies)
	r.mu.Unlock()
	if !dependencySetMatches(t, versions) || len(versions) != len(r.host.Code.Dependencies) {
		return taskapi.ErrConflict
	}
	repo := r.definition.CodePolicy.Bindings.Repository.Repository
	review := r.definition.CodePolicy.Bindings.Review
	seen := map[taskapi.TaskRef]bool{}
	for _, v := range r.host.Code.Dependencies {
		if !slices.Contains(versions, v.Delivery) || seen[v.Delivery.Task] || v.Result.Repository != repo || !codeText(v.Result.ID) || v.Review.Repository != repo || v.Review.Provider != review.Provider || v.Review.Instance != review.Instance || v.Review.Scope != review.Scope || !codeText(v.Review.NativeID) {
			return taskapi.ErrConflict
		}
		seen[v.Delivery.Task] = true
	}
	return nil
}

// Retain the original claim and intent for inspection. Close would convert
// a failed preparation into a durable Stop, which cannot be continued.
func (e Execution) PreparationBlocked() bool {
	return e.Phase == "blocked" && e.Claim != "" && e.Error == "code_preparation_requires_reconciliation" && !e.StopRequested
}

func (r *Runner) blockCode(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.record.StopRequested {
		r.record.Phase = "blocked"
		r.record.Error = reason
		_ = r.save()
	}
}
func (r *Runner) preparationMatches(p *CodePreparation) bool {
	c := r.host.Code
	policy := r.definition.CodePolicy
	required := make([]codeapi.VersionRef, 0, len(c.Dependencies))
	for _, d := range c.Dependencies {
		required = append(required, d.Result)
	}
	return p != nil && p.Request.Base.Repository == policy.Bindings.Repository.Repository && codeText(p.Request.Base.ID) && slices.Equal(p.Request.Required, required) && p.Assignment == r.assignment && p.Bindings == policy.Bindings && p.BindingID == c.BindingID && p.Request.Directory == c.Directory &&
		p.Request.RequestID == "prepare-code-"+r.record.StartID && p.Request.Branch == (codeapi.BranchRef{Repository: policy.Bindings.Repository.Repository, Name: policy.TaskBranchPrefix + r.assignment.ID}) &&
		reflect.DeepEqual(p.Dependencies, c.Dependencies)
}

// prepareCode is the only native preparation write. Once an intent exists,
// every subsequent invocation is inspection, including after failed persistence.
func (r *Runner) preparationControlAllows() bool {
	if r.record.Paused || r.externallyPaused.Load() {
		return false
	}
	if r.record.ControlPending == "" {
		return true
	}
	c := r.record.ControlReceipts[r.record.ControlPending]
	return c.Action == "continue" && !c.Cancelled
}
func (r *Runner) prepareCode(ctx context.Context, inspect bool) error {
	r.mu.Lock()
	if r.preparationDone != nil || r.record.StopRequested || r.record.PendingID != "" || !r.codeAllowed() || (!inspect && !r.preparationControlAllows()) {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	c := r.host.Code
	if !filepath.IsAbs(c.Directory) || !codeText(c.BindingID) {
		r.mu.Unlock()
		return codeapi.ErrInvalid
	}
	use, cancel := context.WithTimeout(ctx, 45*time.Second)
	// The Runner shutdown context is also an owner of the original I/O.
	stop := context.AfterFunc(r.ctx, cancel)
	done := make(chan struct{})
	r.preparationCancel = cancel
	r.preparationDone = done
	existing := r.record.CodePreparation != nil
	controlRevision := r.record.ControlRevision
	r.mu.Unlock()
	defer func() {
		cancel()
		stop()
		r.mu.Lock()
		r.preparationCancel = nil
		r.preparationDone = nil
		close(done)
		r.mu.Unlock()
	}()
	if !existing {
		if inspect {
			return codeapi.ErrOutcomeUnknown
		}
		base, err := c.Repository.ReadBranch(use, r.definition.CodePolicy.Epic)
		if err != nil {
			return err
		}
		if base.Head.Branch != r.definition.CodePolicy.Epic || base.Head.Version.Repository != base.Head.Branch.Repository || !codeText(base.Head.Version.ID) || !freshCode(base.ObservedAt) {
			return codeapi.ErrConflict
		}
		required := make([]codeapi.VersionRef, 0, len(c.Dependencies))
		for _, d := range c.Dependencies {
			required = append(required, d.Result)
		}
		p := &CodePreparation{Assignment: r.assignment, Bindings: c.Bindings, BindingID: c.BindingID, Dependencies: slices.Clone(c.Dependencies), State: "pending", Request: codeapi.PrepareRequest{RequestID: "prepare-code-" + r.record.StartID, Directory: c.Directory, Branch: codeapi.BranchRef{Repository: c.Bindings.Repository.Repository, Name: r.definition.CodePolicy.TaskBranchPrefix + r.assignment.ID}, Base: base.Head.Version, Required: required}}
		r.mu.Lock()
		if r.record.StopRequested || !r.preparationControlAllows() || r.record.ControlRevision != controlRevision || !r.codeAllowed() || use.Err() != nil {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		r.record.CodePreparation = p
		err = r.save()
		r.mu.Unlock()
		if err != nil {
			return err
		}
	}
	r.mu.Lock()
	p := cloneExecution(r.record).CodePreparation
	if !r.preparationMatches(p) {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	r.mu.Unlock()
	var receipt codeapi.Preparation
	var err error
	if (existing || inspect) && r.Snapshot().HandoffSeq != 0 {
		e := r.Snapshot()
		submission := e.activeDeliverySubmission()
		if repo, ok := c.Repository.(codeapi.Committer); ok && r.ManagedCommit() && submission != nil && submission.Managed.State == "ready" && p.Receipt != nil {
			var delta codeapi.Changes
			delta, err = repo.Changes(use, p.Request)
			if err == nil && !reflect.DeepEqual(delta, submission.Managed.Changes) {
				err = codeapi.ErrConflict
			}
			receipt = *p.Receipt
		} else if workspace, ok := c.Repository.(codeapi.WorkspaceInspector); ok {
			var observation codeapi.VersionObservation
			observation, err = workspace.InspectWorkspace(use, p.Request)
			if err == nil && (observation.Version.Repository != p.Request.Branch.Repository || !codeText(observation.Version.ID) || !freshCode(observation.ObservedAt)) {
				err = codeapi.ErrConflict
			}
			if review := e.sealedReview(); review != nil {
				if err != nil {
					return err
				}
				if observation.Version.ID != submission.report().Commit {
					return codeapi.ErrConflict
				}
				if e.ControlPending != "" {
					if _, err = r.deliveryCandidate(use, *review.Snapshot, p.Request.Branch); err != nil {
						return err
					}
				}
			}
			receipt = codeapi.Preparation{RequestID: p.Request.RequestID, Branch: p.Request.Branch, Base: p.Request.Base, Required: p.Request.Required, ObservedAt: observation.ObservedAt}
		} else if e.sealedReview() != nil {
			return codeapi.ErrUnsupported
		} else {
			receipt, err = c.Repository.InspectPreparation(use, p.Request)
		}
	} else if existing || inspect {
		receipt, err = c.Repository.InspectPreparation(use, p.Request)
	} else {
		receipt, err = c.Repository.Prepare(use, p.Request)
		// A lost read may follow a successful branch switch. Within the same
		// deadline, inspect the exact intent once. Never replay Prepare.
		if use.Err() == nil && (retryImmediateRead(err) || errors.Is(err, codeapi.ErrOutcomeUnknown)) {
			original := err
			receipt, err = c.Repository.InspectPreparation(use, p.Request)
			if errors.Is(err, codeapi.ErrOutcomeUnknown) && retryableRead(original) {
				// Missing marker after a failed preflight adds no diagnosis.
				err = original
			}
		}
	}
	if err == nil && (receipt.RequestID != p.Request.RequestID || receipt.Branch != p.Request.Branch || receipt.Base != p.Request.Base || !slices.Equal(receipt.Required, p.Request.Required) || !freshCode(receipt.ObservedAt)) {
		err = codeapi.ErrConflict
	}
	// Re-observe the original responsibility, never acquire a replacement.
	var grant taskapi.AuthorityObservation
	if err == nil {
		grant, err = c.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.Snapshot().Claim, AcquireRequestID: taskapi.RequestID(r.recordStartID())})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current := r.record.CodePreparation
	if !r.preparationMatches(current) || !reflect.DeepEqual(current.Request, p.Request) {
		return codeapi.ErrConflict
	}
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err == nil && (use.Err() != nil || r.record.StopRequested || r.record.ControlRevision != controlRevision || r.record.PendingID != "" || (!inspect && r.record.Phase == "blocked")) {
		err = codeapi.ErrOutcomeUnknown
	}
	if err != nil {
		current.State = "unknown"
		if !inspect {
			r.record.RecoveryFailure = codeFailure("preparation", err)
		}
		if errors.Is(err, codeapi.ErrConflict) {
			current.State = "blocked"
		}
		r.record.Error = "code_preparation_requires_reconciliation"
		if !r.record.StopRequested {
			r.record.Phase = "blocked"
		}
		_ = r.save()
		return err
	}
	if r.record.Baseline != "" && r.record.Baseline != receipt.Base.ID {
		return codeapi.ErrConflict
	}
	previousBaseline := r.record.Baseline
	current.Receipt = &receipt
	current.State = "prepared"
	r.record.Baseline = receipt.Base.ID
	if !r.record.Paused && r.record.ControlPending == "" && !r.externallyPaused.Load() {
		r.record.Phase = "handing_off"
	}
	r.record.Error = ""
	if err = r.save(); err != nil {
		current.Receipt = nil
		r.record.Baseline = previousBaseline
		current.State = "unknown"
		return err
	}
	return nil
}
func (r *Runner) recordStartID() string { r.mu.Lock(); defer r.mu.Unlock(); return r.record.StartID }

// Called with controlMu held. No model runs before both the accurate receipt
// and the stable directed-message sequence have been durably saved.
func (r *Runner) handoffCode(ctx context.Context, scope taskapi.Observation, task taskapi.Task, continueID string) error {
	r.mu.Lock()
	p := r.record.CodePreparation
	if r.record.StopRequested || r.externallyPaused.Load() || (continueID == "" && (r.record.Paused || r.record.ControlPending != "")) || !r.codeAllowed() || r.record.PendingID != "" || p == nil || p.State != "prepared" || p.Receipt == nil {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	if r.host.CheckStart != nil {
		if err := r.host.CheckStart(continueID); err != nil {
			r.mu.Unlock()
			return err
		}
	}
	if r.record.HandoffText == "" {
		text := r.handoffText(task)
		if publication := r.definition.CodePolicy.Publication; publication != nil {
			for _, root := range scope.Tasks {
				if root.Ref != r.definition.Root {
					continue
				}
				shared, _ := json.Marshal(root)
				text += "\nShared task requirements: " + string(shared)
				break
			}
			if len(text) > 10<<10 {
				// Keep execution scope and dependency evidence even for a large package.
				text = r.handoffText(taskapi.Task{Ref: task.Ref, Kind: task.Kind, State: task.State}) + "\nRead the full requirements before starting."
			}
			text += fmt.Sprintf("\nFrozen task package v%d. Read shared and assigned Markdown with teamx collaboration tasks material. For an attachment add --path assets/FILE.", publication.Version)
		}
		r.record.HandoffText = text + fmt.Sprintf("\nAccurate preparation: branch=%s base=%s operation=%s", p.Request.Branch.Name, p.Receipt.Base.ID, p.Request.RequestID)
		if r.record.ConstraintRevision > 0 {
			r.record.HandoffText += fmt.Sprintf("\nSupplemental constraints revision %d (does not grant permissions):\n%s", r.record.ConstraintRevision, r.record.Constraints)
		}
	}
	err := r.save()
	snapshot := cloneExecution(r.record)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if snapshot.HandoffSeq == 0 {
		seq, e := r.host.Handoff(ctx, snapshot)
		if e != nil {
			return e
		}
		if seq == 0 {
			return taskapi.ErrInvalidResponse
		}
		r.mu.Lock()
		r.record.HandoffSeq = seq
		err = r.save()
		r.mu.Unlock()
		if err != nil {
			return err
		}
	}
	r.mu.Lock()
	if r.record.StopRequested || !r.codeAllowed() || r.record.PendingID != "" || r.externallyPaused.Load() {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	r.record.Phase = "running"
	r.record.Paused = false
	r.record.LocalSettled = false
	r.record.Error = ""
	err = r.save()
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if r.Snapshot().submissionOwnsCoding() {
		return nil
	}
	start := r.host.Start
	if continueID != "" && r.host.Continue != nil {
		start = r.host.Continue
	}
	if err = start(ctx); err != nil {
		r.blockCode("code_start_failed")
	}
	return err
}

func (r *Runner) joinPreparation(ctx context.Context) error {
	r.mu.Lock()
	cancel, done := r.preparationCancel, r.preparationDone
	if cancel != nil {
		cancel()
	}
	r.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// After a long sleep the first fenced heartbeat may be rejected. The
// rejection cannot distinguish expiry from a takeover. Inspect only the
// original responsibility, with the same backoff as a lost response.
func inspectHeartbeat(reason string) bool {
	return reason == "ownership_lost" || transientCodeFailure(reason)
}

func (r *Runner) observedAuthorityLoss(o taskapi.AuthorityObservation) bool {
	return o.Task == r.assignment.Task && o.ClaimRef != "" && o.ClaimRef == r.record.Claim && freshCode(o.ObservedAt) &&
		(r.record.Authority == nil || !o.ObservedAt.Before(r.record.Authority.ObservedAt)) &&
		(o.Responsibility == taskapi.ResponsibilityEnded || o.Responsibility == taskapi.ResponsibilityLost)
}

// Uses the existing maintenance loop and PendingID. Preparation has its own
// bounded intent and never prevents the source's maintenance or observation.
func (r *Runner) maintainCode(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.maintenanceReady.Load() || r.record.Authority == nil || r.record.CodingEnded() || r.record.CodeCompletion != nil && (r.record.CodeCompletion.State == "pending" || r.record.CodeCompletion.State == "acknowledged" || r.record.CodeCompletion.State == "applied") {
		return
	}
	if r.record.PendingID != "" {
		// After landing, reconcileMergedAuthority drops the lock while
		// inspecting this same pending heartbeat. Let it consume the result.
		if r.preparationDone != nil && r.record.appliedMerge() != nil {
			return
		}
		// A pending heartbeat is not a business mutation. Inspect its ORIGINAL
		// private responsibility before allowing any later maintenance; never
		// send that heartbeat again or inspect a different pending action here.
		failure, recovery := r.record.RenewalFailure, r.record.RecoveryFailure
		canInspect := failure == nil || inspectHeartbeat(failure.Reason)
		if recovery != nil && recovery.Stage == "authority_observe" {
			canInspect = canInspect && transientCodeFailure(recovery.Reason)
		}
		// A denied task read can clear DeliveryRecovery. Do not fall back
		// to periodic inspection after losing the original recovery owner.
		codingUnknown := r.record.Delivery == nil && failure != nil && failure.OutcomeUnknown
		if recovery != nil && (recovery.Stage == "task_read" || r.record.DeliveryRecovery != nil) &&
			(codingUnknown || r.record.mergedReview()) {
			canInspect = canInspect && r.record.checkingDeliveryAuthority(time.Now())
		}
		if r.record.PendingAction == "maintain" && ctx.Err() == nil && !time.Now().Before(r.codeMaintenanceRetryAt) && canInspect {
			_ = r.inspectCodeMaintenance(ctx)
		}
		return
	}
	if r.record.Authority.Responsibility != taskapi.ResponsibilityHeld {
		return
	}
	if time.Now().Before(r.record.Authority.Maintenance.DueAt) && r.record.Authority.Responsibility == taskapi.ResponsibilityHeld && time.Now().Before(r.record.Authority.ValidUntil) {
		return
	}
	use, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	previous := *r.record.Authority
	var o taskapi.AuthorityObservation
	var err error
	if r.record.Authority.Maintenance.Kind == taskapi.MaintainAuthority {
		r.record.PendingID = "maintain-" + r.record.UpdatedAt.Format("20060102T150405.000000000")
		r.record.PendingAction = "maintain"
		r.maintenanceDone = make(chan struct{})
		defer func() {
			close(r.maintenanceDone)
			r.maintenanceDone = nil
		}()
		if r.saveFreshness() != nil {
			return
		}
		r.activeAuthority.Store(&authorityCall{nativeWriteCall{r.record.PendingID, r.record.Revision, use}, r.record.PendingAction})
		o, err = r.host.Code.Authority.Maintain(use, taskapi.RenewRequest{Task: r.assignment.Task, ClaimRef: r.record.Claim, RequestID: taskapi.RequestID(r.record.PendingID), Checkpoint: r.record.Checkpoint})
		r.activeAuthority.Store(nil)
	} else {
		o, err = r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.record.Claim})
	}
	if err == nil {
		if r.record.appliedMerge() != nil && o.Task == r.assignment.Task && o.ClaimRef == r.record.Claim && freshCode(o.ObservedAt) && o.Responsibility == taskapi.ResponsibilityEnded {
			r.record.Authority = &o
		} else {
			err = r.acceptAuthority(o)
		}
	}
	if err != nil {
		failure := codeFailure("authority_maintain", err)
		r.record.RenewalFailure = &RenewalFailure{Stage: failure.Stage, Reason: failure.Reason, ObservedAt: time.Now().UTC(), OutcomeUnknown: transientCodeFailure(failure.Reason) || failure.Reason == "invalid_response"}
		if r.record.PendingAction == "maintain" && inspectHeartbeat(failure.Reason) && ctx.Err() == nil {
			_ = r.inspectCodeMaintenance(ctx)
			return
		}
		if !r.record.StopRequested {
			r.record.Phase = "blocked"
		}
		r.record.Error = "code_authority_requires_reconciliation"
		_ = r.save()
		return
	}
	r.record.PendingID = ""
	r.record.PendingAction = ""
	r.record.RenewalFailure = nil
	if sameAuthorityGrant(previous, *r.record.Authority, time.Now()) {
		_ = r.saveFreshness()
	} else {
		_ = r.save()
	}
}

// Caller holds mu, as in maintainCode. Every Observe rejoins a fresh Account
// Call after the original write/process has settled. A matching live grant
// settles maintenance uncertainty; it never settles Review/close/merge writes.
func (r *Runner) inspectCodeMaintenance(ctx context.Context) error {
	r.codeMaintenanceRetryAt = time.Now().Add(30 * time.Second)
	use, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	previous := *r.record.Authority
	// During the immediate inspection Room progress still sees the persisted
	// heartbeat intent. Keep that exact call live until its first result is saved.
	recovery := r.record.beginDeliveryRecovery()
	if recovery != nil {
		r.activeAuthority.Store(&authorityCall{nativeWriteCall{r.record.PendingID, r.record.Revision, use}, r.record.PendingAction})
		defer r.activeAuthority.Store(nil)
	}
	o, err := r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.record.Claim})
	terminal := err == nil && r.observedAuthorityLoss(o)
	if terminal {
		r.record.Authority = &o
		r.record.PendingID, r.record.PendingAction = "", ""
		err = taskapi.ErrOwnershipLost
		if r.record.RenewalFailure == nil {
			r.record.RenewalFailure = &RenewalFailure{Stage: "authority_observe", Reason: "ownership_lost", ObservedAt: o.ObservedAt}
		}
	} else if err == nil {
		err = r.acceptAuthority(o)
	}
	if err != nil {
		failure := codeFailure("authority_observe", err)
		if !transientCodeFailure(failure.Reason) && !r.record.retryHeartbeatTaskRead(failure) {
			r.record.DeliveryRecovery = nil
		} else if recovery != nil && !r.externallyPaused.Load() {
			r.record.DeliveryRecovery = recovery
		}
		changed := !r.record.StopRequested && r.record.Phase != "blocked" || r.record.Error != "code_authority_requires_reconciliation" || !reflect.DeepEqual(r.record.RecoveryFailure, failure)
		r.record.RecoveryFailure = failure
		if !r.record.StopRequested {
			r.record.Phase = "blocked"
		}
		r.record.Error = "code_authority_requires_reconciliation"
		if changed || terminal {
			if saveErr := r.save(); saveErr != nil {
				return errors.Join(err, saveErr)
			}
			if terminal {
				return errors.Join(err, r.observeLostReview(ctx))
			}
		}
		return err
	}
	recoverDelivery := r.record.checkingDeliveryAuthority(time.Now()) && !r.externallyPaused.Load() &&
		r.hasCodeAuthority(r.record.acceptanceAction()) && o.ObservedAt.After(r.record.DeliveryRecovery.StartedAt)
	r.record.PendingID, r.record.PendingAction = "", ""
	r.record.RenewalFailure = nil
	if recoverDelivery || r.record.RecoveryFailure != nil && r.record.RecoveryFailure.Stage == "authority_observe" {
		r.record.RecoveryFailure = nil
	}
	if recoverDelivery {
		// Leave the worker settled. Only a validated scope refresh can return
		// the original work to its owner, even if the grant recovered first.
		return r.save()
	}
	r.record.DeliveryRecovery = nil
	// A worker already physically paused is never restarted by this ticker.
	// Preserve controls and let the original explicit continue own resumption.
	if r.record.Phase == "blocked" && r.record.Error == "code_authority_requires_reconciliation" {
		r.record.Error = ""
		if r.record.LocalSettled {
			r.record.Phase, r.record.Paused = "paused", true
		}
		return r.save()
	}
	if sameAuthorityGrant(previous, *r.record.Authority, time.Now()) {
		return r.saveFreshness()
	}
	return r.save()
}

// Time refreshes do not change the business observation. Any change of owner,
// responsibility, allowed actions, maintenance mode or source facts still does.
func sameAuthorityGrant(previous, current taskapi.AuthorityObservation, now time.Time) bool {
	if previous.Responsibility != taskapi.ResponsibilityHeld || !now.Before(previous.ValidUntil) {
		return false
	}
	previous.ObservedAt, current.ObservedAt = time.Time{}, time.Time{}
	previous.ValidUntil, current.ValidUntil = time.Time{}, time.Time{}
	previous.Maintenance.DueAt, current.Maintenance.DueAt = time.Time{}, time.Time{}
	previous.Allowed, current.Allowed = slices.Clone(previous.Allowed), slices.Clone(current.Allowed)
	slices.Sort(previous.Allowed)
	slices.Sort(current.Allowed)
	previous.Allowed, current.Allowed = slices.Compact(previous.Allowed), slices.Compact(current.Allowed)
	return reflect.DeepEqual(previous, current)
}

func (r *Runner) reconcileCode(ctx context.Context, controlID string) (err error) {
	// Room opening can retain an unavailable Runner for operator repair. Keep
	// the failure durable even when that caller cannot return it, and clear it
	// when the original explicit reconciliation later succeeds.
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		failure := codeFailure("recovery", err)
		if err == nil {
			r.codeReadFailures = 0
			r.handoffRetryID, r.handoffRetryAt = "", time.Time{}
			if r.record.Error == "code_recovery_requires_reconciliation" {
				r.record.Error = ""
			}
		}
		if reflect.DeepEqual(r.record.RecoveryFailure, failure) {
			return
		}
		r.record.RecoveryFailure = failure
		if err != nil && r.record.Error == "" {
			r.record.Error = "code_recovery_requires_reconciliation"
		}
		err = errors.Join(err, r.save())
	}()
	if err := r.joinPreparation(ctx); err != nil {
		return err
	}
	if r.host.CheckRecovery != nil {
		if err := r.host.CheckRecovery(ctx); err != nil {
			return err
		}
	}
	if err := r.reconcileMerges(ctx); err != nil {
		return err
	}
	if r.Snapshot().appliedMerge() != nil {
		if err := r.reconcileMergedAuthority(ctx); err != nil {
			return err
		}
		e := r.Snapshot()
		if c := e.CodeCompletion; c != nil && c.State != "planned" {
			return r.runCodeCompletion(ctx, true)
		}
		// Before the close intent reaches the platform, reconcile can
		// verify the merged result but must never start the write.
		if e.ScopeFailure != nil || e.CodeCompletion != nil && e.RecoveryFailure != nil {
			return r.recheckMergedResult(ctx)
		}
		return nil
	}
	// Resolve original remote results before requiring a live editing grant.
	// A lost/expired responsibility must not make confirmed writes unknowable.
	// Recheck the live candidate of a sealed delivery in the preparation
	// slot. A changed candidate cannot invalidate confirmed write receipts.
	r.mu.Lock()
	review := r.record.sealedReview()
	if review != nil && (!r.reviewMatches(*review) || !review.matchesSnapshot(*review.Snapshot) || r.host.Code.Reviews == nil || r.record.HandoffSeq == 0 || r.record.reviewHandedOff()) {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	r.mu.Unlock()
	if review == nil {
		if err := r.reconcilePublications(ctx); err != nil {
			return err
		}
		if err := r.reconcileReviews(ctx); err != nil {
			return err
		}
	}
	if err := r.reconcileCodeTransitions(ctx); err != nil {
		return err
	}
	if r.Snapshot().StopRequested {
		return r.inspectCodeStop(ctx, false)
	}
	r.mu.Lock()
	ref, start, pending := r.record.Claim, r.record.StartID, r.record.PendingAction
	controlRevision := r.record.ControlRevision
	r.mu.Unlock()
	if pending != "" && pending != "acquire" && pending != "maintain" && pending != "release_responsibility" {
		return taskapi.ErrOutcomeUnknown
	}
	o, err := r.host.Code.Authority.Observe(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: ref, AcquireRequestID: taskapi.RequestID(start)})
	if err != nil {
		return err
	}
	if pending == "release_responsibility" {
		r.mu.Lock()
		defer r.mu.Unlock()
		if o.Task != r.assignment.Task || o.ClaimRef != ref || !freshCode(o.ObservedAt) || o.Responsibility != taskapi.ResponsibilityEnded {
			return taskapi.ErrOutcomeUnknown
		}
		r.record.Authority = &o
		r.record.Phase = "released"
		r.record.PendingID = ""
		r.record.PendingAction = ""
		return r.save()
	}
	r.mu.Lock()
	if r.record.ControlRevision != controlRevision || r.record.StopRequested {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	// Definite loss ends uncertainty about a maintenance intent, without
	// restoring authority or proving any other native operation successful.
	maintenance := pending == "maintain" || pending == "" && r.record.Error == "code_authority_requires_reconciliation"
	if maintenance && r.observedAuthorityLoss(o) {
		r.record.Authority = &o
		r.record.PendingID, r.record.PendingAction = "", ""
		r.record.Phase = "blocked"
		r.record.Error = "code_authority_requires_reconciliation"
		err = r.save()
		if err == nil {
			err = r.observeLostReview(ctx)
		}
		// A confirmed negative result completes an explicit inspection only.
		// Neither startup nor continue may treat the lost grant as usable.
		if controlID == "" || r.record.ControlPending != controlID || r.record.ControlReceipts[controlID].Action != "reconcile" {
			err = errors.Join(taskapi.ErrOwnershipLost, err)
		}
		r.mu.Unlock()
		return err
	}
	err = r.acceptAuthority(o)
	if err == nil {
		r.record.PendingID = ""
		r.record.PendingAction = ""
		if maintenance {
			r.record.RenewalFailure = nil
		}
		err = r.save()
	}
	r.mu.Unlock()
	if err != nil {
		return err
	}
	facts, err := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if err != nil {
		return err
	}
	task, err := r.codeScopeCheck(facts)
	if err == nil {
		err = r.checkCodeDependencies(task)
	}
	if err != nil {
		return err
	}
	r.mu.Lock()
	hasIntent := r.record.CodePreparation != nil
	r.mu.Unlock()
	if hasIntent && !r.Snapshot().reviewHandedOff() {
		if err = r.prepareCode(ctx, true); err != nil {
			return err
		}
	}
	// Recovery is read-only and keeps the retained operator pause. Handoff and
	// the model are resumed only by the original explicit continue operation.
	r.mu.Lock()
	if r.record.ControlRevision != controlRevision || r.record.StopRequested {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	if review != nil && controlID != "" {
		s := r.record.ownedSubmission()
		if s == nil || s.ReviewRequestID != review.Request.RequestID || !r.codeAllowed() || r.record.ControlPending != controlID {
			r.mu.Unlock()
			return codeapi.ErrConflict
		}
		s.Proof = nil
	}
	r.record.ScopeFailure = nil
	r.record.DeliveryRecovery = nil
	r.record.ObservedAt = facts.ObservedAt
	r.record.Phase = "paused"
	r.record.Error = ""
	err = r.save()
	r.mu.Unlock()
	return err
}

// Superseding a slow preparation control is durable. An old continue ID can
// never resume coding after the later pause/stop has physically joined it.
func (r *Runner) cancelCodeControl() {
	if id := r.record.ControlPending; id != "" {
		c := r.record.ControlReceipts[id]
		c.Cancelled = true
		r.record.ControlReceipts[id] = c
		r.record.ControlPending = ""
	}
}
func (r *Runner) controlCode(ctx context.Context, id, action string, revision uint64) error {
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()
	old, ok := r.record.ControlReceipts[id]
	if ok && (old.Action != action || old.Revision != revision || old.Cancelled) {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	if ok && old.Done {
		r.mu.Unlock()
		return nil
	}
	if !ok {
		if !codeText(id) || r.record.idUsed(id) || (revision != 0 && revision != r.record.ControlRevision) || r.record.StopRequested || r.record.CodingEnded() || !slices.Contains([]string{"pause", "reconcile", "continue"}, action) || len(r.record.ControlReceipts) >= 256 {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		if r.record.ControlPending != "" {
			pending := r.record.ControlReceipts[r.record.ControlPending]
			if action != "pause" || (pending.Action != "continue" && pending.Action != "reconcile") {
				r.mu.Unlock()
				return taskapi.ErrConflict
			}
			r.cancelCodeControl()
		}
		if r.record.ControlReceipts == nil {
			r.record.ControlReceipts = map[string]ExecutionControlReceipt{}
		}
		r.record.ControlReceipts[id] = ExecutionControlReceipt{Action: action, Revision: revision}
		r.record.ControlPending = id
		r.record.ControlRevision++
		r.record.Paused = true
		if err := r.save(); err != nil {
			r.mu.Unlock()
			return err
		}
	}
	r.mu.Unlock()
	if err := r.joinPreparation(ctx); err != nil {
		return err
	}
	pause := r.host.Pause
	if pause == nil {
		pause = r.host.Settle
	}
	if err := pause(ctx); err != nil {
		return err
	}
	r.mu.Lock()
	r.record.LocalSettled = true
	err := r.save()
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if action != "pause" {
		// Inspection can be as slow as preparation. Keep the intent, release the
		// control lock, and permit a subsequent pause/stop to cancel and join it.
		r.controlMu.Unlock()
		err = r.reconcileCode(ctx, id)
		r.controlMu.Lock()
		if err != nil {
			return err
		}
	}
	r.mu.Lock()
	current := r.record.ControlPending == id && !r.record.ControlReceipts[id].Cancelled && !r.record.StopRequested
	missing := r.record.CodePreparation == nil
	r.mu.Unlock()
	if !current {
		return taskapi.ErrConflict
	}
	if action == "continue" && missing {
		// There was no code intent and therefore no native preparation write. An
		// explicit continue may perform the first preparation with the same owner.
		r.mu.Lock()
		r.record.Paused = false
		r.record.Phase = "preparing_code"
		err = r.save()
		r.mu.Unlock()
		if err != nil {
			return err
		}
		r.controlMu.Unlock()
		err = r.prepareCode(ctx, false)
		r.controlMu.Lock()
		if err != nil {
			return err
		}
	}
	if action == "continue" && r.Snapshot().appliedMerge() != nil {
		r.mu.Lock()
		if r.record.StopRequested || r.record.ControlPending != id {
			r.mu.Unlock()
			return codeapi.ErrConflict
		}
		// An exact maintenance inspection may have consumed the last
		// blocker after landing. Only explicit continuation restores review.
		if r.record.Phase == "blocked" && r.record.Error == "" && r.record.RenewalFailure == nil && r.record.RecoveryFailure == nil && r.record.ScopeFailure == nil && r.record.PendingID == "" {
			r.record.Phase = "awaiting_review"
		}
		r.record.Paused = false
		receipt := r.record.ControlReceipts[id]
		receipt.Done = true
		r.record.ControlReceipts[id] = receipt
		r.record.ControlPending = ""
		err = r.save()
		r.mu.Unlock()
		return err
	}
	if action == "continue" {
		r.mu.Lock()
		if r.record.ControlPending != id || r.record.ControlReceipts[id].Cancelled || r.record.StopRequested {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		r.record.ControlPending = ""
		err = r.save()
		r.mu.Unlock()
		if err != nil {
			return err
		}
		o, e := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
		if e != nil {
			return e
		}
		task, e := r.codeScopeCheck(o)
		if e != nil {
			return e
		}
		r.mu.Lock()
		awaiting := r.record.Delivery != nil && r.record.TechnicalID == ""
		if awaiting {
			r.record.Paused = false
			r.record.Phase = "delivery_ready"
			if r.record.reviewHandedOff() {
				r.record.Phase = "awaiting_review"
			}
			r.record.LocalSettled = true
			err = r.save()
		}
		r.mu.Unlock()
		if err != nil {
			return err
		}
		if !awaiting && r.recordTechnicalPending() != "" {
			r.mu.Lock()
			r.record.Paused = false
			r.record.Phase = "delivery_ready"
			err = r.save()
			r.mu.Unlock()
			if err != nil {
				return err
			}
			r.controlMu.Unlock()
			err = r.resumeCodeTechnical(ctx)
			r.controlMu.Lock()
			if err != nil {
				return err
			}
		} else if !awaiting {
			if e = r.handoffCode(ctx, o, task, id); e != nil {
				return e
			}
		}
	}
	r.mu.Lock()
	receipt := r.record.ControlReceipts[id]
	receipt.Done = true
	r.record.ControlReceipts[id] = receipt
	r.record.ControlPending = ""
	err = r.save()
	r.mu.Unlock()
	return err
}
func (r *Runner) recoverCode(ctx context.Context) error {
	r.controlMu.Lock()
	r.mu.Lock()
	r.record.Paused = true
	r.record.ControlRevision++
	err := r.save()
	r.mu.Unlock()
	r.controlMu.Unlock()
	if err != nil {
		return err
	}
	return r.reconcileCode(ctx, "")
}

// A failed start has no worker or later business operation to resume.
// Only the original acquire intent can be settled without a private receipt.
func (e Execution) stoppingAcquire() bool {
	return e.StopRequested && e.Phase == "stopping" && e.PendingAction == "acquire" &&
		e.StartID != "" && e.PendingID == e.StartID && e.Claim == "" && e.Authority == nil &&
		e.CodePreparation == nil && e.HandoffSeq == 0 && e.Turn == 0 && e.Delivery == nil
}

// Recovery of an existing stop remains read-only: no release, reacquire or
// model turn. The original Stop owner performs any remaining transition.
func (r *Runner) inspectCodeStop(ctx context.Context, automatic bool) error {
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if automatic && (!r.record.stoppingAcquire() || r.record.ControlPending != "" || r.externallyPaused.Load()) {
		return nil
	}
	if r.record.stoppingAcquire() && !r.record.LocalSettled {
		// Older stops could lose the local receipt when inspection failed.
		r.mu.Unlock()
		err := r.host.Settle(ctx)
		if err == nil {
			err = r.closeWork(ctx, true)
		}
		r.mu.Lock()
		if err != nil {
			return err
		}
		r.record.LocalSettled = true
		if err := r.save(); err != nil {
			return err
		}
	}
	if !r.record.StopRequested || !r.record.LocalSettled || r.record.pendingCommit() || r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || r.record.unresolvedMerge() != nil {
		return taskapi.ErrOutcomeUnknown
	}
	if r.record.Claim == "" && r.record.PendingID == "" {
		return nil
	}
	return r.settleCodeStopAuthority(ctx, true)
}
func (r *Runner) stopCode(ctx context.Context, closing bool, ids ...string) error {
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()
	if len(ids) > 0 {
		if r.record.StopID != "" && r.record.StopID != ids[0] {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		r.record.StopID = ids[0]
	}
	if (r.record.Phase == "released" || r.record.BusinessCompleted()) && r.record.LocalSettled {
		r.mu.Unlock()
		return nil
	}
	r.cancelCodeControl()
	r.record.ControlRevision++
	r.record.StopRequested = true
	r.record.Paused = true
	r.record.Phase = "stopping"
	err := r.save()
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if err = r.joinPreparation(ctx); err != nil {
		return err
	}
	if err = r.host.Settle(ctx); err != nil {
		return err
	}
	if err = r.closeWork(ctx, true); err != nil {
		return err
	}
	r.mu.Lock()
	unresolved := r.record.pendingCommit() || r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || r.record.unresolvedMerge() != nil
	r.mu.Unlock()
	if unresolved {
		r.controlMu.Unlock()
		err = r.reconcileMerges(ctx)
		if err == nil && r.Snapshot().appliedMerge() == nil {
			err = r.reconcileCodeTransitions(ctx)
		}
		if err == nil && r.Snapshot().appliedMerge() == nil {
			err = r.reconcilePublications(ctx)
		}
		if err == nil && r.Snapshot().appliedMerge() == nil {
			err = r.reconcileReviews(ctx)
		}
		r.controlMu.Lock()
		if err != nil {
			r.mu.Lock()
			r.record.LocalSettled = true
			saveErr := r.save()
			r.mu.Unlock()
			if saveErr != nil {
				return errors.Join(err, saveErr)
			}
			// The worker and work owner have joined. A durable unresolved
			// write belongs to Recover, not the Room shutdown receipt.
			// Explicit Stop still reports it and cannot authorize archival.
			if d, ok := err.(*Diagnostic); closing && ok && d.Outcome == "unknown" && ctx.Err() == nil {
				switch d.Reason {
				case "code_merge_unknown", "code_publication_unknown", "code_review_unknown", "code_transition_unknown":
					return nil
				}
			}
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.LocalSettled = true
	if r.record.appliedMerge() != nil {
		_ = r.save()
		return rejected(codeapi.ErrUnsupported, "code_merge_completion_pending", "merge", "Code is merged; preserve the original responsibility for result verification and official closure. Do not release or reacquire it.", "")
	}
	if r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || r.record.unresolvedMerge() != nil {
		_ = r.save()
		return taskapi.ErrOutcomeUnknown
	}
	// Stop owns recovery after StopRequested: ordinary reconcile deliberately
	// cannot reopen this execution. Inspect the original authority without
	// replaying an acquire, heartbeat or uncertain release.
	if r.record.Claim != "" || r.record.PendingID != "" {
		if r.record.stoppingAcquire() {
			if err := r.save(); err != nil {
				return err
			}
		}
		if err := r.settleCodeStopAuthority(ctx, false); err != nil {
			return err
		}
		if r.record.Phase == "released" {
			return nil
		}
	}
	if r.record.Claim == "" && r.record.PendingID == "" {
		r.record.Phase = "released"
		return r.save()
	}
	if r.record.Claim == "" || r.record.PendingID != "" || r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || r.record.unresolvedMerge() != nil {
		_ = r.save()
		return taskapi.ErrOutcomeUnknown
	}
	r.record.PendingID = "release-" + r.record.StartID
	r.record.PendingAction = "release_responsibility"
	if err = r.save(); err != nil {
		return err
	}
	o, err := r.host.Code.Authority.Transition(ctx, taskapi.AuthorityTransition{Task: r.assignment.Task, ClaimRef: r.record.Claim, RequestID: taskapi.RequestID(r.record.PendingID), Action: taskapi.ReleaseResponsibility})
	if err != nil || o.Task != r.assignment.Task || o.ClaimRef != r.record.Claim || o.Responsibility != taskapi.ResponsibilityEnded || !freshCode(o.ObservedAt) {
		r.record.Error = "code_release_requires_reconciliation"
		_ = r.save()
		if err != nil {
			return err
		}
		return taskapi.ErrOutcomeUnknown
	}
	r.record.Authority = &o
	r.record.Phase = "released"
	r.record.PendingID = ""
	r.record.PendingAction = ""
	r.record.Error = ""
	return r.save()
}

// Called with mu and controlMu held, after physical settlement and inspection
// of outstanding code writes. Ended is responsibility settlement, not success
// of a release request or task completion.
func (r *Runner) settleCodeStopAuthority(ctx context.Context, inspectOnly bool) error {
	pending := r.record.PendingAction
	if pending != "" && pending != "acquire" && pending != "maintain" && pending != "release_responsibility" || r.record.PendingID != "" && pending == "" {
		return taskapi.ErrOutcomeUnknown
	}
	use, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	o, err := r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.record.Claim, AcquireRequestID: taskapi.RequestID(r.record.StartID)})
	if err != nil {
		return err
	}
	if o.ClaimRef == "" {
		if !r.record.stoppingAcquire() || o.Responsibility != taskapi.ResponsibilityEnded ||
			o.Fact == nil || o.Fact.Ref != r.assignment.Task || o.Fact.Claimed || o.Fact.Handoff != nil ||
			o.Fact.AwaitingIndependentReview || len(o.Allowed) != 0 || !time.Now().Before(o.ValidUntil) {
			return taskapi.ErrOutcomeUnknown
		}
	}
	if o.Task != r.assignment.Task || r.record.Claim != "" && o.ClaimRef != r.record.Claim || !freshCode(o.ObservedAt) {
		return taskapi.ErrOutcomeUnknown
	}
	if o.Responsibility == taskapi.ResponsibilityEnded {
		r.record.Authority = &o
		r.record.Claim = o.ClaimRef
		r.record.PendingID, r.record.PendingAction = "", ""
		r.record.Phase, r.record.Error = "released", ""
		if pending == "acquire" {
			r.record.RecoveryFailure = nil
		}
		return r.save()
	}
	// A read-only check must not enable heartbeats for a recovered grant.
	// The Stop owner can use the exact receipt to release it.
	if inspectOnly && pending == "acquire" {
		return taskapi.ErrOutcomeUnknown
	}
	// An uncertain release must never be issued a second time. A held grant
	// does not establish that the original request was not applied.
	if pending == "release_responsibility" {
		return taskapi.ErrOutcomeUnknown
	}
	if err := r.acceptAuthority(o); err != nil {
		return err
	}
	r.record.PendingID, r.record.PendingAction = "", ""
	return r.save()
}

// Match the original maintenance owner's physical pause behavior after a lost
// grant. Admission alone does not join an already running model or native I/O.
func (r *Runner) pauseBlockedCode(ctx context.Context) {
	blocked := func() bool { // caller holds mu
		if r.record.LocalSettled {
			return false
		}
		return r.maintenanceReady.Load() && !r.record.CodingEnded() && !r.record.StopRequested && (r.record.Phase == "blocked" && !r.record.checkingSubmission() || r.record.Authority == nil || r.record.Authority.Responsibility != taskapi.ResponsibilityHeld || !time.Now().Before(r.record.Authority.ValidUntil))
	}
	r.mu.Lock()
	needsPause := blocked()
	r.mu.Unlock()
	if !needsPause {
		return
	}
	if !r.controlMu.TryLock() {
		return
	}
	defer r.controlMu.Unlock()
	r.mu.Lock()
	needsPause = blocked() // recheck after acquiring the control owner
	r.mu.Unlock()
	if !needsPause {
		return
	}
	use, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if r.joinPreparation(use) != nil {
		return
	}
	pause := r.host.Pause
	if pause == nil {
		pause = r.host.Settle
	}
	if pause(use) != nil {
		return
	}
	r.mu.Lock()
	r.record.LocalSettled = true
	_ = r.save()
	r.mu.Unlock()
}
