package collaboration

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/codetiming"
)

func (e Execution) resultSubject() *codeapi.VerificationSubject {
	m := e.appliedMerge()
	if m == nil || m.Receipt.Result == nil {
		return nil
	}
	return &codeapi.VerificationSubject{Stage: codeapi.VerifyResult, Snapshot: m.Receipt.Snapshot, Version: *m.Receipt.Result, MergeRequestID: m.Request.RequestID}
}

func validateResultAcceptance(a AcceptanceInput, e Execution, by string) error {
	s := e.resultSubject()
	if s == nil || a.Subject == nil || !a.Subject.SameSubject(*s) || a.Decision == "ready_for_review" {
		return codeapi.ErrConflict
	}
	if err := validateAcceptance(a, e); err != nil {
		return err
	}
	if a.Decision == "accepted" {
		independent := false
		optional := -1
		for i, c := range a.Checks {
			if c.Source == "independent_execution" {
				if c.Executor != by {
					return taskapi.ErrPermissionDenied
				}
				independent = independent || c.Required && c.Result == "passed"
				if !c.Required && c.Result == "passed" && optional < 0 {
					optional = i
				}
			}
		}
		if !independent {
			if optional >= 0 {
				return rejected(codeapi.ErrConflict, ReasonAcceptanceChecks, fmt.Sprintf("acceptance.checks[%d].required", optional), "The verifier matches. No passed independent check is marked required. Set required=true only for a mandatory check actually run on this merge result, or perform the missing verification.", "")
			}
			return rejected(codeapi.ErrConflict, ReasonAcceptanceChecks, "acceptance.checks", "Verify this exact merge result and report at least one passed independent_execution check with required=true. Author-version reports cannot verify this result.", "")
		}
	}
	return nil
}

// Unlike author safety, this admits only verification/closure of an already
// merged result. It grants neither editing nor a new merge, even after the
// source has ended the original authority or completed the task early.
func (r *Runner) resultSafety(id string) error {
	if r.record.StopRequested {
		return r.controlRejection(ReasonExecutionStopped, "assignment_id", "The original stop remains authoritative.", id)
	}
	if r.record.Paused || r.externallyPaused.Load() {
		return r.controlRejection(ReasonExecutionPaused, "assignment_id", "Use the original operator continue path before advancing completion.", id)
	}
	if r.record.Phase == "blocked" || r.record.Error != "" || r.record.RenewalFailure != nil || r.record.RecoveryFailure != nil {
		return codeapi.ErrConflict
	}
	if r.record.ControlPending != "" || r.record.PendingID != "" || r.record.unresolvedMerge() != nil || r.record.codeTransitionPending() || r.record.publicationPending() || r.record.reviewPending() || r.record.CodingEnded() {
		return codeapi.ErrConflict
	}
	if r.host.Code == nil || r.host.Code.Reviews == nil || r.record.appliedMerge() == nil {
		return codeapi.ErrUnsupported
	}
	return nil
}

// Reuse the normal verification and cancellation boundary. A newer scope
// conflict or a superseding control cannot be cleared by this older read.
func (r *Runner) recheckMergedResult(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	before := cloneExecution(r.record)
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return err
	}
	defer finish()
	r.mu.Unlock()
	err = r.inspectCodeResult(use, before)
	r.mu.Lock()
	if err != nil {
		return err
	}
	if use.Err() != nil || before.ControlRevision != r.record.ControlRevision ||
		r.record.StopRequested || !reflect.DeepEqual(before.ScopeFailure, r.record.ScopeFailure) {
		return codeapi.ErrConflict
	}
	if before.ScopeFailure != nil && r.record.Error == "task_facts_require_reconciliation" {
		r.record.ScopeFailure, r.record.Error = nil, ""
		return r.save()
	}
	return nil
}

// Check the original source facts before scopeCheckCode normalizes closed tasks.
func (e Execution) closedInScope(scope taskapi.Observation) bool {
	for _, fact := range scope.Tasks {
		if fact.Ref == e.Assignment.Task {
			return fact.State == taskapi.Completed && !fact.Claimed && fact.Handoff == nil
		}
	}
	return false
}

// Inspect the original applied merge and real target ancestry. Neither an open
// task/Review nor a live editing claim is a prerequisite for result validation.
func (r *Runner) inspectCodeResult(ctx context.Context, e Execution) error {
	ctx = codetiming.Purpose(ctx, "result_verification")
	if r.host.CheckTechnical != nil {
		if err := r.host.CheckTechnical(); err != nil {
			return err
		}
	}
	if r.host.CheckRecovery != nil {
		if err := r.host.CheckRecovery(ctx); err != nil {
			return err
		}
	}
	m := e.appliedMerge()
	if m == nil || !r.mergeMatches(*m) {
		return codeapi.ErrConflict
	}
	// Both reads describe an already applied merge. Join the scope read even
	// on failure so no account call outlives verification. Keep the branch
	// observation and all dependency checks after both proofs.
	scopeCtx, cancel := context.WithCancel(ctx)
	var scope taskapi.Observation
	var scopeErr error
	var reads sync.WaitGroup
	reads.Go(func() {
		scope, scopeErr = r.facts.ReadScope(scopeCtx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	})
	observed, err := r.inspectAppliedMerge(ctx, *m)
	if err != nil {
		cancel()
	}
	reads.Wait()
	cancel()
	if err != nil {
		return err
	}
	if scopeErr != nil {
		return scopeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !freshCode(scope.ObservedAt) {
		return taskapi.ErrInvalidResponse
	}
	// The final task must account for every required leaf from the original
	// task source. Parentage identifies containers, never creates a task graph.
	if e.CodeCompletion != nil && e.CodeCompletion.State == "applied" && !e.closedInScope(scope) {
		return codeapi.ErrConflict
	}
	task, err := scopeCheckCode(r.definition, e, scope)
	if err != nil {
		return err
	}
	if err = r.checkCodeDependencies(task); err != nil {
		return err
	}
	deps, err := r.codeInputs(ctx, scope, e)
	if err != nil {
		return err
	}
	branch, err := r.host.Code.Repository.ReadBranch(ctx, m.Request.Expected.Target.Branch)
	if err != nil {
		return err
	}
	if !freshCode(branch.ObservedAt) {
		return codeapi.ErrUnavailable
	}
	if branch.Head.Branch != m.Request.Expected.Target.Branch || branch.Head.Version.Repository != m.Bindings.Repository.Repository || !codeText(branch.Head.Version.ID) {
		return codeapi.ErrConflict
	}
	return r.checkResultAncestry(ctx, observed, branch.Head.Version, deps)
}

// inspectAppliedMerge has just proved both inputs against this exact result.
// Compare full version identities only after resolving every task in the graph.
func (r *Runner) checkResultAncestry(ctx context.Context, merge codeapi.MergeResult, target codeapi.VersionRef, deps []CodeDependency) error {
	result := *merge.Result
	var remaining []CodeDependency
	for _, dep := range deps {
		if dep.Result != merge.TargetBefore && dep.Result != merge.AuthorHead {
			remaining = append(remaining, dep)
		}
	}
	if err := r.checkContainment(ctx, "不可变合入结果", result, remaining, nil); err != nil {
		return err
	}
	if target == result {
		return nil
	}
	// Ancestry is transitive within one repository. The fresh target
	// must contain the result even if it contains every dependency.
	return r.checkContainment(ctx, "当前目标", target, nil, &result)
}

func (r *Runner) inspectAppliedMerge(ctx context.Context, m CodeMerge) (codeapi.MergeResult, error) {
	observed, err := r.host.Code.Reviews.InspectMerge(ctx, m.Request)
	if err != nil {
		return codeapi.MergeResult{}, err
	}
	if !freshCode(observed.ObservedAt) {
		return codeapi.MergeResult{}, codeapi.ErrUnavailable
	}
	if err = r.checkMergeResult(ctx, m, observed); err != nil {
		return codeapi.MergeResult{}, err
	}
	if observed.State != codeapi.MergeApplied || observed.Result == nil || *observed.Result != *m.Receipt.Result || observed.TargetBefore != m.Receipt.TargetBefore {
		return codeapi.MergeResult{}, codeapi.ErrConflict
	}
	return observed, nil
}

func (r *Runner) acceptCodeResult(ctx context.Context, id, by string, revision uint64, a AcceptanceInput) error {
	a = canonicalAcceptance(a)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, old := range r.record.Acceptances {
		if old.ID == id {
			if old.Reviewer == by && old.Revision == revision && reflect.DeepEqual(canonicalAcceptance(old.AcceptanceInput), a) {
				return nil
			}
			return codeapi.ErrConflict
		}
	}
	verifier, err := r.codeVerifier(by)
	if err != nil {
		return err
	}
	if err = r.resultSafety(id); err != nil {
		return err
	}
	if r.record.CodeCompletion != nil || !codeText(id) || r.record.idUsed(id) || len(r.record.Acceptances) >= 64 {
		return codeapi.ErrConflict
	}
	if revision == 0 || revision != r.record.Revision {
		return revisionRejected(revision, r.record.Revision, id)
	}
	if err = validateResultAcceptance(a, r.record, by); err != nil {
		var d *Diagnostic
		if errors.As(err, &d) {
			d.OperationID = id
		}
		return err
	}
	before := cloneExecution(r.record)
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return err
	}
	defer finish()
	r.mu.Unlock()
	err = r.inspectCodeResult(use, before)
	r.mu.Lock()
	if err != nil {
		return r.acceptanceInspectionError(id, err)
	}
	if use.Err() != nil || r.record.ControlRevision != before.ControlRevision || r.record.AcceptanceEpoch != before.AcceptanceEpoch || r.record.DeliveryID != before.DeliveryID {
		return codeapi.ErrConflict
	}
	if err = r.resultSafety(id); err != nil {
		return err
	}
	next := cloneExecution(r.record)
	next.Acceptances = append(next.Acceptances, Acceptance{AcceptanceInput: a, Verifier: verifier, ID: id, Reviewer: by, Revision: revision, Epoch: next.AcceptanceEpoch, CreatedAt: time.Now().UTC()})
	if err = r.commitTechnical(next); err != nil {
		r.record.Acceptances = before.Acceptances
		return err
	}
	return nil
}
