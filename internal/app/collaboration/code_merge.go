package collaboration

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// The same grace covers service observation, operator notices and progress.
// Repeated failed inspections never renew it.
const MergeObservationGrace = time.Minute

type MergeInput struct {
	DeliveryID   string `json:"delivery_id"`
	AcceptanceID string `json:"acceptance_id"`
}

// CodeMerge belongs to the original execution owner, independently of finish.
// In particular a merged receipt never completes the task or releases its slot.
type CodeMerge struct {
	UnknownSince       time.Time       `json:",omitzero"`
	Basis              CodeActionBasis `json:",omitzero"`
	Assignment         Assignment
	Bindings           codeapi.Bindings
	BindingID          string
	By                 string
	Revision           uint64
	Input              MergeInput
	Request            codeapi.MergeRequest
	State              codeapi.MergeState
	Receipt            *codeapi.MergeResult
	Failure            *codeapi.Failure   `json:",omitempty"`
	Check              *MergeCheck        `json:",omitempty"`
	CheckDigest        string             `json:",omitempty"`
	CheckAuthorization *CodeAuthorization `json:",omitempty"`
}
type MergeView struct {
	UnknownSince time.Time       `json:"unknown_since,omitzero"`
	Basis        CodeActionBasis `json:"basis,omitzero"`
	RequestID    string          `json:"request_id"`
	MergeInput
	State   codeapi.MergeState   `json:"state"`
	Receipt *codeapi.MergeResult `json:"receipt,omitempty"`
	Failure *codeapi.Failure     `json:"failure,omitempty"`
}

func (e Execution) mergeViews() []MergeView {
	var out []MergeView
	for _, m := range e.CodeMerges {
		out = append(out, MergeView{UnknownSince: m.UnknownSince, Basis: m.Basis, RequestID: m.Request.RequestID, MergeInput: m.Input, State: m.State, Receipt: m.Receipt, Failure: m.Failure})
	}
	return out
}
func (m CodeMerge) unresolved() bool {
	return m.State != codeapi.MergeRejected && m.State != codeapi.MergeNotApplied && (m.State != codeapi.MergeApplied || m.Receipt == nil)
}
func (e Execution) unresolvedMerge() *CodeMerge {
	for i := range e.CodeMerges {
		m := &e.CodeMerges[i]
		if m.unresolved() {
			return m
		}
	}
	return nil
}
func (e Execution) appliedMerge() *CodeMerge {
	for i := range e.CodeMerges {
		if e.CodeMerges[i].State == codeapi.MergeApplied && e.CodeMerges[i].Receipt != nil {
			return &e.CodeMerges[i]
		}
	}
	return nil
}

// MergeCoordinator is shared by all execution hosts in one application,
// regardless of task/review provider or Room. The key is the code repository
// and target branch. Unknown/queued writes retain the reservation until an
// original-intent inspection proves rejection or a verified merge result.
// Restore retained intents before admitting new writes after application boot.
type MergeCoordinator struct {
	mu     sync.Mutex
	owners map[codeapi.BranchRef]mergeOwner
}
type mergeOwner struct {
	Assignment Assignment
	RequestID  string
}

// Restore is atomic and read-only with respect to execution records. The
// application calls it for every Room before admitting its first code write.
func (c *MergeCoordinator) Restore(executions []Execution) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := make(map[codeapi.BranchRef]mergeOwner, len(c.owners))
	for k, v := range c.owners {
		next[k] = v
	}
	for _, e := range executions {
		for _, m := range e.CodeMerges {
			if !m.validCheck(e) {
				return codeapi.ErrConflict
			}
			if !m.unresolved() {
				continue
			}
			k := m.Request.Expected.Target.Branch
			owner := mergeOwner{m.Assignment, m.Request.RequestID}
			if m.Assignment != e.Assignment || m.Request.RequestID == "" || k.Name == "" || k.Repository != m.Bindings.Repository.Repository || m.Request.Strategy != codeapi.MergeCommit {
				return codeapi.ErrConflict
			}
			if old, ok := next[k]; ok && old != owner {
				return codeapi.ErrConflict
			}
			next[k] = owner
		}
	}
	c.owners = next
	return nil
}

func (c *MergeCoordinator) reserve(m CodeMerge) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owners == nil {
		c.owners = make(map[codeapi.BranchRef]mergeOwner)
	}
	k, owner := m.Request.Expected.Target.Branch, mergeOwner{m.Assignment, m.Request.RequestID}
	if old, ok := c.owners[k]; ok && old != owner {
		return false
	}
	c.owners[k] = owner
	return true
}
func (c *MergeCoordinator) release(m CodeMerge) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := m.Request.Expected.Target.Branch
	if c.owners[k] == (mergeOwner{m.Assignment, m.Request.RequestID}) {
		delete(c.owners, k)
	}
}

func mergeStatus(id string, state codeapi.MergeState, cause error) error {
	if state == codeapi.MergeNotApplied {
		return rejected(errors.Join(codeapi.ErrNotApplied, cause), "code_merge_not_applied", "merge", "The adapter stopped before writing. Preserve the original ID and follow the current owner. Do not resubmit or infer a technical defect.", id)
	}
	if state == codeapi.MergeRejected {
		return rejected(errors.Join(codeapi.ErrNotApplied, cause), "code_merge_rejected", "merge", "The original merge was definitely not applied. Follow the recorded platform refusal and current owner. Only confirmed technical conflicts call for rework.", id)
	}
	if state == codeapi.MergePending {
		return &Diagnostic{Cause: codeapi.ErrConflict, Reason: "code_merge_pending", Field: "merge", OperationID: id, Outcome: "pending", Hint: "The original merge is queued or gate-pending. The retained service observes its result read-only; manual reconcile remains operator-only. Do not issue another merge or complete the task."}
	}
	return &Diagnostic{Cause: errors.Join(codeapi.ErrOutcomeUnknown, cause), Reason: "code_merge_unknown", Field: "merge", OperationID: id, Outcome: "unknown", Hint: "Preserve the exact original merge intent. The retained service first observes that request read-only; unresolved manual reconcile remains operator-only. Do not replay merge, change IDs, rework, release responsibility or complete the task."}
}
func mergeTargetBusy(id string) error {
	return rejected(codeapi.ErrConflict, "code_merge_target_busy", "merge", "Another original merge owns this repository/target. Wait for its verified result or operator reconciliation, then reassess current status before retrying. No merge intent was saved by this invocation.", id)
}
func (r *Runner) mergeMatches(m CodeMerge) bool {
	return r.host.Code != nil && m.Assignment == r.assignment && m.Bindings == r.host.Code.Bindings && m.BindingID == r.host.Code.BindingID && m.Request.Expected.Target.Branch == r.reviewTarget() && m.Request.Expected.Head.Repository == m.Bindings.Repository.Repository && m.Request.Strategy == codeapi.MergeCommit
}
func (r *Runner) mergeAuthorization(id string) error {
	p, s := r.definition.CodePolicy, r.host.Code
	if p == nil || s == nil || s.Reviews == nil || s.Repository == nil || s.Merges == nil || !s.MergeCommit {
		return codeapi.ErrUnsupported
	}
	if !s.Closure.TargetProtection {
		return &codeapi.ClosureUnsupported{Missing: []codeapi.ClosureBlocker{codeapi.MissingTargetProtection}}
	}
	allowed := p.Authorization.MergeEpic
	if r.assignment.Task == r.definition.Integration {
		allowed = p.Authorization.MergeFinal
		if a := r.record.FinalAuthorization; a != nil {
			allowed = allowed || a.Matches(r.definition, r.assignment.ID)
		}
	}
	if !allowed {
		hint := "The frozen policy does not permit this subtask target. Report the missing permission. Do not retarget or bypass managed merge."
		if r.assignment.Task == r.definition.Integration {
			hint = "No matching final grant was found. Only the original human can authorize this target via the Room card or authorize_final. A saved grant wakes the Lead. Reuse matching status.final_authorization and follow current guidance. Native gates still apply."
		}
		return rejected(taskapi.ErrPermissionDenied, "code_merge_not_authorized", "merge", hint, id)
	}
	return nil
}

// Merge accepts only saved delivery/conclusion IDs; the host fixes all native
// write parameters. Same-ID replay returns evidence before revision/control
// checks, and never calls Merge a second time.
func (r *Runner) Merge(ctx context.Context, id, by string, revision uint64, input MergeInput) error {
	return r.mergeCode(ctx, id, by, revision, input, reviewedMerge)
}

var errMergeReadinessChanged = errors.New("automatic merge readiness changed")

type mergeAdmission int

const (
	reviewedMerge mergeAdmission = iota
	automaticMerge
	dispatchAutomaticMerge
	resumeAutomaticMerge
)

func (r *Runner) mergeCode(ctx context.Context, id, by string, revision uint64, input MergeInput, mode mergeAdmission) error {
	automatic, resume := mode != reviewedMerge, mode == resumeAutomaticMerge
	r.mu.Lock()
	defer r.mu.Unlock()
	waited, expired := false, false
recheck:
	lead := false
	if !automatic {
		verifier, err := r.codeVerifier(by)
		if err != nil {
			return err
		}
		lead = verifier != nil
	}
	index := -1
	for i, old := range r.record.CodeMerges {
		if old.Request.RequestID != id {
			continue
		}
		if resume && old.Check != nil && old.validCheck(r.record) && old.Input == input && r.mergeMatches(old) && old.Check == r.record.currentMergeCheck() {
			index = i
			break
		}
		if (old.Basis.Kind == "automatic") != automatic || old.By != by || old.Revision != revision || old.Input != input || !r.mergeMatches(old) {
			return &Diagnostic{Cause: codeapi.ErrConflict, Reason: ReasonOperationConflict, Field: "operation_id", OperationID: id, Outcome: "attempt_saved",
				Hint: "This merge ID already has a saved intent. Find the ID in status.code_merges. If omitted, use status --assignment ID --detail. Preserve the original caller, ID, body and revision. Do not start a replacement merge."}
		}
		if old.State == codeapi.MergeApplied && old.Receipt != nil {
			return nil
		}
		return mergeStatus(id, old.State, nil)
	}
	if resume && index < 0 {
		return codeapi.ErrConflict
	}
	if automatic {
		if r.record.Error != "" || r.record.RecoveryFailure != nil || r.record.RenewalFailure != nil || r.record.TechnicalID != "" {
			return codeapi.ErrConflict
		}
		if n := r.record.rejectedDeliveryMerge(); n != nil && !resume {
			return codeapi.ErrConflict
		}
		if c := r.record.currentMergeCheck(); c != nil && (c.RetryAt.IsZero() || time.Now().Before(c.RetryAt) || id != r.record.automaticActionID("automatic_merge")) {
			return codeapi.ErrConflict
		}
	}
	// Legacy assignments have no code candidate to validate. Keep the
	// capability check separate from target authorization below.
	if r.definition.CodePolicy == nil {
		return codeapi.ErrUnsupported
	}
	if err := r.codeTechnicalSafety(id); err != nil {
		return err
	}
	if revision == 0 || revision != r.record.Revision {
		d := revisionRejected(revision, r.record.Revision, id).(*Diagnostic)
		d.Hint = "No merge intent was saved by this invocation. Check status.code_merges for original receipts and reassess the current delivery, PR head and accepted evidence. Do not just refresh --revision and resend. Follow the current owner and action."
		return d
	}
	if !codeText(id) || !resume && (r.record.idUsed(id) || len(r.record.CodeMerges) >= 32) || !codeText(input.DeliveryID) || r.record.DeliveryID != input.DeliveryID {
		return codeapi.ErrConflict
	}
	if !r.record.reviewHandedOff() {
		if r.record.ServiceReviewed(r.definition) {
			return rejected(codeapi.ErrConflict, "code_merge_handoff_required", "acceptance_id", "Save ready_for_review for the exact author candidate and allow the service to settle the author. After handoff save an independent accepted author conclusion before requesting merge.", id)
		}
		return rejected(codeapi.ErrConflict, "code_merge_handoff_required", "finish", "ready_for_review is a technical conclusion, not a completed handoff. Use the existing finish entry with action=submit and the saved ready_for_review acceptance_id/delivery_id to hand off and settle the author. This does not require final-target authorization. Then save the actual post-handoff accepted author conclusion and follow next; do not wait for an authorization card before handoff.", id)
	}
	if r.record.Phase != "awaiting_review" || !r.record.LocalSettled {
		return rejected(codeapi.ErrConflict, ReasonSettlementPending, "finish", "The original handoff must finish settling the author before merge. Preserve its original finish ID and receipt; wait for settlement, not final authorization.", id)
	}
	basis := r.record.actionBasis(input.AcceptanceID, automatic, taskapi.Action(taskapi.MergeReview))
	if err := r.record.requireCodeBasis(r.definition, basis, input.AcceptanceID, taskapi.Action(taskapi.MergeReview), id); err != nil {
		if resume {
			return r.mergePreflightFailed(r.record.CodeMerges[index], index, err)
		}
		return err
	}
	// Explain the missing author conclusion before requesting final authority.
	// Authorization is still mandatory before reservation, I/O or saving intent.
	if err := r.mergeAuthorization(id); err != nil {
		if resume {
			return r.mergePreflightFailed(r.record.CodeMerges[index], index, err)
		}
		return err
	}
	// No target reservation or intent exists yet. Only the Lead can yield
	// to a background PR refresh. Never wait for or replay another write.
	if lead && !waited && r.refreshingReview && r.preparationDone != nil {
		waited = true
		expired = r.waitReviewRefreshLocked(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		goto recheck
	}
	if expired {
		return rejected(codeapi.ErrConflict, ReasonOperationPending, "operation_id", "No merge intent was saved by this call. Check status for the original ID and current guidance before continuing the same request.", id)
	}
	before := cloneExecution(r.record)
	m := CodeMerge{Basis: basis, Assignment: r.assignment, Bindings: r.host.Code.Bindings, BindingID: r.host.Code.BindingID, By: by, Revision: revision, Input: input, State: codeapi.MergePending, Request: codeapi.MergeRequest{RequestID: id, Expected: *before.currentCodeReview(), Strategy: codeapi.MergeCommit}}
	if resume {
		m = before.CodeMerges[index]
		if m.Basis != basis || *m.CheckAuthorization != r.definition.CodePolicy.Authorization || !m.Request.Expected.SameCandidate(*before.currentCodeReview()) {
			return r.mergePreflightFailed(m, index, codeapi.ErrConflict)
		}
	}
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return err
	}
	defer finish()
	if !r.host.Code.Merges.reserve(m) {
		return mergeTargetBusy(id)
	}
	// All preflight I/O runs after target reservation and outside Runner.mu.
	r.mu.Unlock()
	started := time.Now()
	observed, grant, err := r.inspectCandidate(use, before, taskapi.MergeReview, mode == dispatchAutomaticMerge)
	if err == errMergeReadinessChanged {
		logCodeStep(ctx, use, before, "refresh_review", started, nil)
	} else {
		logCodeStep(ctx, use, before, "merge_preflight", started, err)
	}
	if err == nil && r.host.CheckTechnical != nil {
		// Recheck local admission after potentially slow reads, without
		// acquiring a Room/manager lock beneath Runner.mu.
		err = r.host.CheckTechnical()
	}
	r.mu.Lock()
	if err == errMergeReadinessChanged {
		r.host.Code.Merges.release(m)
		if use.Err() != nil {
			return use.Err()
		}
		if r.record.ControlRevision != before.ControlRevision || r.record.DeliveryID != before.DeliveryID || r.externallyPaused.Load() {
			return codeapi.ErrConflict
		}
		r.codeReadFailures = 0
		r.record.CodeReviewObservation = &observed
		if saveErr := r.saveFreshness(); saveErr != nil {
			return saveErr
		}
		return err
	}
	if err == nil {
		err = use.Err()
	}
	if err == nil && (r.record.ControlRevision != before.ControlRevision || r.record.AcceptanceEpoch != before.AcceptanceEpoch || r.record.DeliveryID != before.DeliveryID || !r.record.LocalSettled) {
		err = codeapi.ErrConflict
	}
	if err == nil {
		err = r.codeTechnicalSafety(id)
	}
	if err == nil {
		err = r.mergeAuthorization(id)
	}
	if err == nil && (r.record.Claim != before.Claim || !r.mergeMatches(m) || automatic && (r.record.RecoveryFailure != nil || r.record.RenewalFailure != nil || r.record.Error != "" || r.record.TechnicalID != "")) {
		err = codeapi.ErrConflict
	}
	if err == nil && resume && (!m.Request.Expected.SameVersion(observed.Snapshot) || !m.validCheck(r.record) || r.record.CodeMerges[index].CheckDigest != m.CheckDigest) {
		err = codeapi.ErrConflict
	}
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err == nil {
		if mode == dispatchAutomaticMerge {
			r.codeReadFailures = 0
		}
		r.record.CodeReviewObservation = &observed
		err = r.record.requireCodeBasis(r.definition, basis, input.AcceptanceID, taskapi.Action(taskapi.MergeReview), id)
		if err == nil && (!observed.MergeAllowed || len(observed.Gates) != 0) {
			if automatic {
				r.host.Code.Merges.release(m)
				// A newly observed gate is a wait. It cannot consume or confer
				// permission to retry an existing adapter call.
				r.record.MergePreflight = nil
				return errors.Join(codeapi.ErrConflict, r.saveFreshness())
			}
			err = codeapi.ErrConflict
		}
	}
	if err != nil {
		r.host.Code.Merges.release(m)
		if automatic && id == before.automaticActionID("automatic_merge") && before.ControlRevision == r.record.ControlRevision && !r.externallyPaused.Load() && (resume || retryableRead(err) || errors.Is(err, taskapi.ErrPermissionDenied) || errors.Is(err, taskapi.ErrOwnershipLost)) {
			return r.mergePreflightFailed(m, index, err)
		}
		if errors.Is(err, codeapi.ErrConflict) || errors.Is(err, taskapi.ErrOwnershipLost) {
			r.record.AcceptanceEpoch++
			if saveErr := r.save(); saveErr != nil {
				return saveErr
			}
		}
		return err
	}
	r.record.MergePreflight = nil
	if resume {
		// Burn the single re-entry permission before calling the adapter.
		// A crash after this save is inspection-only.
		pending := m
		pending.CheckAuthorization = nil
		pending.State, pending.Failure, pending.Check, pending.CheckDigest = codeapi.MergePending, nil, nil, ""
		r.record.CodeMerges[index] = pending
	} else {
		m.Request.Expected = observed.Snapshot // actual preflight tip, never called actual merge input
		index = len(r.record.CodeMerges)
		r.record.CodeMerges = append(r.record.CodeMerges, m)
	}
	if err = r.save(); err != nil {
		return err
	} // retain reservation; inspect only
	r.mu.Unlock()
	started = time.Now()
	result, err := r.host.Code.Reviews.Merge(use, m.Request)
	logCodeStep(ctx, use, before, "merge_adapter", started, err)
	adapterFailed := err != nil
	if err == nil {
		started = time.Now()
		err = r.checkMergeResult(use, m, result)
		logCodeStep(ctx, use, before, "merge_verify", started, err)
	}
	r.mu.Lock()
	return r.saveMergeResult(index, m, result, err, adapterFailed)
}

func (r *Runner) checkMergeResult(ctx context.Context, m CodeMerge, result codeapi.MergeResult) error {
	q := m.Request
	if err := ctx.Err(); err != nil {
		return err
	}
	if result.RequestID != q.RequestID || !result.Snapshot.SameVersion(q.Expected) || result.AuthorHead != q.Expected.Head || !freshCode(result.ObservedAt) {
		return codeapi.ErrConflict
	}
	switch result.State {
	case codeapi.MergePending, codeapi.MergeRejected, codeapi.MergeUnknown:
		if result.Result != nil || result.DirectParents != nil {
			return codeapi.ErrConflict
		}
		return nil
	case codeapi.MergeApplied:
		if result.Result == nil || result.Result.Repository != q.Expected.Head.Repository || !codeText(result.Result.ID) || result.TargetBefore.Repository != q.Expected.Head.Repository || !codeText(result.TargetBefore.ID) {
			return codeapi.ErrConflict
		}
		if p := result.DirectParents; p != nil && q.Strategy == codeapi.MergeCommit {
			if p.Result != *result.Result || p.TargetID != result.TargetBefore.ID || p.AuthorID != result.AuthorHead.ID {
				return codeapi.ErrConflict
			}
			// Reviews and Repository can be selected independently.
			b := m.Bindings
			if b.Review.Repository == p.Result.Repository && b.Repository.Repository == p.Result.Repository && b.Review.Access == b.Repository.Access {
				return nil
			}
		}
		// Both actual parents must be present in the result. Mere object
		// existence and a current branch read are not a merge receipt.
		required := []codeapi.VersionRef{result.AuthorHead, result.TargetBefore}
		proof, err := r.host.Code.Repository.Contains(ctx, codeapi.ContainmentRequest{Version: *result.Result, Required: required})
		if err != nil {
			return err
		}
		if proof.Version != *result.Result || !reflect.DeepEqual(proof.Required, required) || !proof.Contains || !freshCode(proof.ObservedAt) {
			return codeapi.ErrConflict
		}
		return nil
	default:
		return codeapi.ErrConflict
	}
}

// Called under mu. Actual facts survive a concurrent pause/stop or ended
// authority. No follow-on write, model resume, finish or dependency release.
func (r *Runner) saveMergeResult(index int, m CodeMerge, result codeapi.MergeResult, err error, submitted bool) error {
	current := &r.record.CodeMerges[index]
	if !r.mergeMatches(*current) || !reflect.DeepEqual(current.Request, m.Request) {
		return codeapi.ErrConflict
	}
	if err != nil {
		current.State, current.Receipt = codeapi.MergeUnknown, nil
		current.Failure = codeFailure("merge_result", err)
		// Only the direct adapter response can certify the prewrite boundary.
		// Neither an inspection nor failed post-write verification can do so.
		if op, ok := err.(*codeapi.OperationError); submitted && result == (codeapi.MergeResult{}) && ok && op.MergePrewrite() && errors.Is(err, codeapi.ErrNotApplied) && !errors.Is(err, codeapi.ErrOutcomeUnknown) && !errors.Is(err, taskapi.ErrOutcomeUnknown) {
			current.State = codeapi.MergeNotApplied
			switch op.Reason {
			case codeapi.NativeApprovalRequired, codeapi.NativeChecksPending, codeapi.NativeChecksFailed, codeapi.ReviewDraft, codeapi.NativeGateUnknown:
				// The adapter reread this exact candidate after the Runner preflight.
				r.record.CodeReviewObservation = &codeapi.ReviewObservation{Snapshot: m.Request.Expected, BlockReason: op.Reason}
			}
			if m.Basis.Kind == "automatic" && m.Request.RequestID == r.record.automaticActionID("automatic_merge") && (op.Reason == "timeout" || op.Reason == "unavailable") {
				auth := r.definition.CodePolicy.Authorization
				current.CheckAuthorization = &auth
				current.Check = newMergeCheck(m.Input.DeliveryID, op.Failure, m.Check)
				current.CheckDigest = current.checkDigest(r.record)
			}
		}
	} else {
		if result.Result != nil {
			version := *result.Result
			result.Result = &version
		}
		result.DirectParents = nil // Never carry read evidence into a completion request.
		current.State, current.Receipt, current.Failure = result.State, &result, nil
	}
	if current.State == codeapi.MergeUnknown && current.UnknownSince.IsZero() && m.State != codeapi.MergeUnknown {
		current.UnknownSince = time.Now().UTC()
	}
	if !current.unresolved() {
		current.UnknownSince = time.Time{}
	}
	if saveErr := r.save(); saveErr != nil {
		current.UnknownSince = m.UnknownSince
		current.State, current.Receipt, current.Failure = codeapi.MergeUnknown, nil, nil
		current.Check, current.CheckDigest, current.CheckAuthorization = nil, "", nil
		return saveErr
	}
	if !current.unresolved() {
		r.host.Code.Merges.release(m)
	}
	if current.State == codeapi.MergeApplied {
		return nil
	}
	return mergeStatus(m.Request.RequestID, current.State, err)
}

func (r *Runner) reconcileMerges(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.record.CodeMerges {
		m := r.record.CodeMerges[i]
		if !m.unresolved() {
			continue
		}
		if !r.mergeMatches(m) || r.host.Code.Merges == nil || !r.host.Code.Merges.reserve(m) {
			return codeapi.ErrConflict
		}
		use, finish, err := r.codeInspection(ctx)
		if err != nil {
			return err
		}
		r.mu.Unlock()
		if r.host.CheckRecovery != nil {
			if err = r.host.CheckRecovery(use); err != nil {
				r.mu.Lock()
				finish()
				return err
			}
		}
		result, err := r.host.Code.Reviews.InspectMerge(use, m.Request)
		if err == nil {
			err = r.checkMergeResult(use, m, result)
		}
		r.mu.Lock()
		err = r.saveMergeResult(i, m, result, err, false)
		finish()
		if err != nil {
			return err
		}
	}
	return nil
}

// ObservePendingMerge lets the retained service inspect already-issued merges.
// It shares the original recovery checks and cancellable I/O slot, and cannot
// issue a merge, change controls, resume a worker or complete a task.
func (r *Runner) ObservePendingMerge(ctx context.Context) error {
	r.mu.Lock()
	eligible := r.host.Code != nil && r.host.Code.Reviews != nil && r.record.unresolvedMerge() != nil && !r.record.StopRequested && r.record.ControlPending == "" && r.record.TechnicalID == "" && r.preparationDone == nil
	r.mu.Unlock()
	if !eligible {
		return nil
	}
	return r.reconcileMerges(ctx)
}
