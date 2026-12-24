package collaboration

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

func (e Execution) acceptanceCandidateMatches(a Acceptance) bool {
	if a.Subject == nil {
		return true
	}
	if a.Subject.Stage == codeapi.VerifyResult {
		s := e.resultSubject()
		return s != nil && a.Subject.SameSubject(*s)
	}
	s := e.currentCodeReview()
	if s == nil || !a.Subject.SameSubject(codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: *s, Version: s.Head}) {
		return false
	}
	if observed := e.CodeReviewObservation; observed != nil {
		if !s.SameCandidate(observed.Snapshot) || a.Decision == "accepted" && !observed.MergeAllowed {
			return false
		}
		s = &observed.Snapshot
	}
	for _, c := range a.Checks {
		if c.TargetInput && !a.Subject.Snapshot.SameVersion(*s) {
			return false
		}
	}
	return true
}

// The Room has already authenticated the caller. Core binds an agent report to
// the frozen Lead membership, never to an executor name supplied in the body.
func (r *Runner) codeVerifier(by string) (*identity.MemberIdentity, error) {
	return codeVerifier(r.definition, r.assignment, by)
}

func codeVerifier(d Definition, assignment Assignment, by string) (*identity.MemberIdentity, error) {
	worker := assignment.Worker
	if by == "" || by == worker.AgentID || by == "agent:"+worker.AgentID+"/"+worker.MembershipID {
		return nil, taskapi.ErrPermissionDenied
	}
	if strings.HasPrefix(by, "agent:") {
		lead := d.Lead
		if by != "agent:"+lead.AgentID+"/"+lead.MembershipID || lead.MembershipID == worker.MembershipID {
			return nil, taskapi.ErrPermissionDenied
		}
		return &lead, nil
	}
	return nil, nil // authenticated human operator; retained as Reviewer
}

func validateCodeAcceptance(a AcceptanceInput, e Execution, by string) error {
	if a.Subject != nil && a.Subject.Stage == codeapi.VerifyResult {
		return validateResultAcceptance(a, e, by)
	}
	if a.Subject == nil || a.Subject.Stage != codeapi.VerifyAuthor || a.Subject.MergeRequestID != "" || e.Delivery == nil || e.Delivery.ReviewSnapshot == nil || !a.Subject.SameSubject(codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: *e.Delivery.ReviewSnapshot, Version: e.Delivery.ReviewSnapshot.Head}) {
		return rejected(codeapi.ErrConflict, ReasonAcceptanceStale, "acceptance.subject", "Bind author acceptance to the saved delivery's exact PR snapshot and immutable head; merge-result acceptance is a separate later step.", "")
	}
	if a.Decision == "accepted" && !e.reviewHandedOff() || a.Decision == "ready_for_review" && e.reviewHandedOff() {
		return rejected(codeapi.ErrConflict, ReasonAcceptanceDecision, "acceptance.decision", "Before handoff use ready_for_review; after handoff independently verify the current author candidate before accepted. Neither conclusion completes or merges the task.", "")
	}
	if err := validateAcceptance(a, e); err != nil {
		return err
	}
	if a.Decision == "accepted" || a.Decision == "ready_for_review" {
		independent := false
		for _, c := range a.Checks {
			if c.Source == "independent_execution" {
				if c.Executor != by {
					return rejected(codeapi.ErrConflict, ReasonAcceptanceChecks, "acceptance.checks.executor", "Independent execution must name the authenticated reviewer (agent:ID/MEMBERSHIP or operator ID). Evidence remains that reviewer's report.", "")
				}
				independent = independent || c.Required && c.Result == "passed"
			}
		}
		if !independent {
			return rejected(codeapi.ErrConflict, ReasonAcceptanceChecks, "acceptance.checks", "Run and report at least one required independent check on this exact version. Author reports alone cannot authorize handoff or acceptance.", "")
		}
	}
	return nil
}

// The original cancellable slot serializes business I/O while maintenance and
// controls can proceed. Call with mu held; finish consumes mu when called.
func (r *Runner) codeInspection(ctx context.Context) (context.Context, func(), error) {
	if r.preparationDone != nil {
		return nil, nil, codeapi.ErrConflict
	}
	use, cancel := context.WithTimeout(ctx, 45*time.Second)
	stop := context.AfterFunc(r.ctx, cancel)
	done := make(chan struct{})
	r.preparationCancel, r.preparationDone = cancel, done
	return use, func() { cancel(); stop(); r.preparationCancel, r.preparationDone = nil, nil; close(done) }, nil
}

func (e Execution) acceptanceAction() taskapi.AuthorityAction {
	if e.reviewHandedOff() {
		return taskapi.MergeReview
	}
	return taskapi.EditCode
}

// Read only. Never infer a transition from the current grant. Review identity,
// token, author head and authorized target identity must still match; a target
// tip change only invalidates conclusions explicitly dependent on that input.
func (r *Runner) inspectCodeCandidate(ctx context.Context, e Execution, action taskapi.AuthorityAction) (codeapi.ReviewObservation, taskapi.AuthorityObservation, error) {
	return r.inspectCandidate(ctx, e, action, false)
}

func (r *Runner) inspectCandidate(ctx context.Context, e Execution, action taskapi.AuthorityAction, refreshMerge bool) (codeapi.ReviewObservation, taskapi.AuthorityObservation, error) {
	var observed codeapi.ReviewObservation
	var grant taskapi.AuthorityObservation
	if r.host.CheckTechnical != nil {
		if err := r.host.CheckTechnical(); err != nil {
			return observed, grant, err
		}
	}
	if r.host.CheckRecovery != nil {
		if err := r.host.CheckRecovery(ctx); err != nil {
			return observed, grant, err
		}
	}
	s := e.currentCodeReview()
	review := e.currentCodeReviewRecord()
	publication := e.currentCodePublication()
	if s == nil || review == nil || publication == nil || review.Assignment != r.assignment || publication.Assignment != r.assignment || review.Bindings != r.host.Code.Bindings || publication.Bindings != r.host.Code.Bindings || review.BindingID != r.host.Code.BindingID || publication.BindingID != r.host.Code.BindingID || e.Delivery == nil || review.Input.PublicationID != e.Delivery.PublicationID || publication.Request.RequestID != e.Delivery.PublicationID || publication.Receipt.Head.Version != s.Head || review.Request.Target != r.reviewTarget() {
		return observed, grant, codeapi.ErrConflict
	}
	if s == nil || e.Delivery == nil || e.Delivery.ReviewSnapshot == nil || !s.SameCandidate(*e.Delivery.ReviewSnapshot) || !r.preparationMatches(e.CodePreparation) || e.CodePreparation.Receipt == nil {
		return observed, grant, codeapi.ErrConflict
	}
	expected := codeapi.BranchHead{Branch: e.CodePreparation.Request.Branch, Version: s.Head}
	changed := candidateChanged()
	observed, err := r.readPublishedReview(ctx, s.Review, expected, codeapi.ErrUnavailable, changed)
	// A paired read can report both a changed source and a changed Review.
	// Only a fresh observation of the same Review can replace the refresh.
	if refreshMerge && observed.Snapshot.Review == s.Review && freshCode(observed.Snapshot.ObservedAt) &&
		(err == nil || err == changed) &&
		(!s.SameCandidate(observed.Snapshot) || err == nil && reviewGateNext(&observed) != nil) {
		return observed, grant, errMergeReadinessChanged
	}
	if err != nil {
		return observed, grant, err
	}
	if !freshCode(observed.Snapshot.ObservedAt) {
		return observed, grant, codeapi.ErrUnavailable
	}
	if !s.SameCandidate(observed.Snapshot) {
		return observed, grant, candidateChanged()
	}
	if !r.validReview(observed.Snapshot, s.Head) {
		return observed, grant, codeapi.ErrConflict
	}
	facts, err := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if err != nil {
		return observed, grant, err
	}
	task, err := r.codeScopeCheck(facts)
	if err != nil {
		return observed, grant, err
	}
	if err = r.checkCodeDependencies(task); err != nil {
		return observed, grant, err
	}
	if err = r.inspectFinalCodeInputs(ctx, facts, e, s.Head); err != nil {
		return observed, grant, err
	}
	grant, err = r.host.Code.Authority.Observe(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: e.Claim})
	if err == nil && (grant.ClaimRef != e.Claim || grant.Task != r.assignment.Task || !freshCode(grant.ObservedAt) || !grant.Allows(action, time.Now())) {
		err = taskapi.ErrOwnershipLost
	}
	return observed, grant, err
}

func (r *Runner) codeTechnicalSafety(id string) error {
	if r.record.HasActiveDeliverySubmission() {
		return submissionBusy(id)
	}
	if err := r.technicalSafety(id); err != nil {
		return err
	}
	for _, v := range r.record.CodeTransitions {
		if v.State == "pending" {
			return transitionUnknown(string(v.Request.RequestID), codeapi.ErrOutcomeUnknown)
		}
		if v.State == "planned" {
			return &Diagnostic{Cause: codeapi.ErrConflict, Reason: ReasonOperationPending, Field: "operation_id", OperationID: string(v.Request.RequestID), Outcome: "attempt_saved", Hint: "The original responsibility transition is saved before writing. Preserve that finish/request_changes intent; wait for its settlement or use the original control path."}
		}
	}
	if p := r.record.pendingReviewID(); p != "" {
		return reviewUnknown(p, codeapi.ErrOutcomeUnknown)
	}
	for _, p := range r.record.CodePublications {
		if p.State != "not_applied" && (p.State != "published" || p.Receipt == nil) {
			return publicationUnknown(p.Request.RequestID, codeapi.ErrOutcomeUnknown)
		}
	}
	return nil
}

// A reminder contains no verdict or evidence and grants no authority.
type AcceptanceRetry struct {
	ID, DeliveryID, Phase string
	Control, Epoch        uint64
	Count                 int
}

func (e Execution) AcceptanceRetryID() string {
	a := e.AcceptanceRetry
	if a == nil || a.DeliveryID != e.DeliveryID || a.Phase != e.Phase || a.Control != e.ControlRevision || a.Epoch != e.AcceptanceEpoch || a.Count != len(e.Acceptances) || e.TechnicalID != "" || e.Paused || e.StopRequested || e.ControlPending != "" {
		return ""
	}
	return a.ID
}

func (r *Runner) acceptCode(ctx context.Context, id, by string, revision uint64, a AcceptanceInput) error {
	if a.Subject != nil && a.Subject.Stage == codeapi.VerifyResult {
		return r.acceptCodeResult(ctx, id, by, revision, a)
	}
	a = canonicalAcceptance(a)
	r.mu.Lock()
	defer r.mu.Unlock()
	waited, expired := false, false
recheck:
	for _, old := range r.record.Acceptances {
		if old.ID == id {
			if old.Reviewer == by && old.Revision == revision && reflect.DeepEqual(canonicalAcceptance(old.AcceptanceInput), a) {
				return nil
			}
			return taskapi.ErrConflict
		}
	}
	verifier, err := r.codeVerifier(by)
	if err != nil {
		return err
	}
	if err = r.codeTechnicalSafety(id); err != nil {
		return err
	}
	if r.host.Code == nil || r.host.Code.Reviews == nil {
		return codeapi.ErrUnsupported
	}
	if revision == 0 || revision != r.record.Revision {
		return revisionRejected(revision, r.record.Revision, id)
	}
	if !codeText(id) || r.record.idUsed(id) || r.record.TechnicalID != "" || (r.record.Phase != "delivery_ready" && r.record.Phase != "awaiting_review") || len(r.record.Acceptances) >= 64 {
		return codeapi.ErrConflict
	}
	// A new positive verdict cannot repair the author's automatic handoff
	// basis. Preserve historical receipts above and allow technical blockers.
	if (a.Decision == "ready_for_review" || a.Decision == "accepted") && automaticTask(r.definition, r.record) && r.record.Delivery != nil && a.DeliveryID == r.record.DeliveryID {
		if err := validateAuthorChecks(*r.record.Delivery, true); err != nil {
			var d *Diagnostic
			if errors.As(err, &d) {
				d.OperationID = id
				d.Hint = "No acceptance saved. " + d.Hint + " Set automatic_delivery_id equal to delivery_id without acceptance_id or question_ref."
			}
			return err
		}
	}
	if err = validateCodeAcceptance(a, r.record, by); err != nil {
		var d *Diagnostic
		if errors.As(err, &d) {
			d.OperationID = id
		}
		return err
	}
	if !waited && verifier != nil && r.refreshingReview && r.preparationDone != nil {
		waited = true
		expired = r.waitReviewRefreshLocked(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		goto recheck
	}
	if expired {
		e := &r.record
		e.AcceptanceRetry = &AcceptanceRetry{ID: id, DeliveryID: e.DeliveryID, Phase: e.Phase, Control: e.ControlRevision, Epoch: e.AcceptanceEpoch, Count: len(e.Acceptances)}
		if err := r.saveFreshness(); err != nil {
			return err
		}
		return rejected(codeapi.ErrConflict, ReasonOperationPending, "operation_id", "Acceptance was not saved. Read collaboration status --assignment again. Continue the original request only if the revision, candidate and evidence still match.", id)
	}
	if r.preparationDone != nil {
		return rejected(codeapi.ErrConflict, ReasonOperationPending, "operation_id", "The original code I/O owner is inspecting this Assignment. No acceptance has been saved by this call. Wait for that read to finish, then reassess the same exact evidence and original request; do not create replacement IDs.", id)
	}
	before := cloneExecution(r.record)
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return err
	}
	defer finish()
	action := before.acceptanceAction()
	r.mu.Unlock()
	observed, grant, err := r.inspectCodeCandidate(use, before, action)
	r.mu.Lock()
	if err != nil {
		// A known changed candidate invalidates prior conclusions immediately. The
		// caller must refresh/perform legal rework; returning a read error is no grant.
		if errors.Is(err, codeapi.ErrConflict) || errors.Is(err, taskapi.ErrOwnershipLost) {
			r.record.AcceptanceEpoch++
			if saveErr := r.save(); saveErr != nil {
				return saveErr
			}
		}
		return r.acceptanceInspectionError(id, err)
	}
	if use.Err() != nil || r.record.ControlRevision != before.ControlRevision || r.record.DeliveryID != before.DeliveryID || r.record.AcceptanceEpoch != before.AcceptanceEpoch {
		return codeapi.ErrConflict
	}
	if err = r.codeTechnicalSafety(id); err != nil {
		return err
	}
	if err = r.acceptAuthority(grant); err != nil {
		return err
	}
	r.record.CodeReviewObservation = &observed
	if !a.Subject.Snapshot.SameCandidate(observed.Snapshot) {
		return codeapi.ErrConflict
	}
	for _, c := range a.Checks {
		if c.TargetInput && !a.Subject.Snapshot.SameVersion(observed.Snapshot) {
			if err = r.save(); err != nil {
				return err
			}
			return rejected(codeapi.ErrConflict, ReasonAcceptanceStale, "acceptance.subject.snapshot", "The target input changed. Re-run target-dependent checks and save a conclusion on the current exact snapshot.", id)
		}
	}
	if a.Decision == "accepted" && !observed.MergeAllowed {
		if err = r.save(); err != nil {
			return err
		}
		return rejected(codeapi.ErrConflict, ReasonAcceptanceChecks, "acceptance.checks", "The selected review source has not satisfied its required checks/approval gates. Inspect those facts; a report cannot bypass them.", id)
	}
	next := cloneExecution(r.record)
	// A replacement ready report may supersede only a proven pre-write
	// failure on target-dependent evidence. Never replace an issued request.
	if f := next.FinishReceipts[next.FinishID]; f.Basis.Actor == "service" && !f.NativeStarted && a.Decision == "ready_for_review" {
		if n := next.SavedCodeNext(); n != nil && n.Action == "verify_delivery" && n.OperationID == next.FinishID {
			f.Superseded = true
			next.FinishReceipts[next.FinishID] = f
			next.FinishID, next.FinishAction = "", ""
		}
	}
	next.AcceptanceRetry = nil
	next.Acceptances = append(next.Acceptances, Acceptance{AcceptanceInput: a, Verifier: verifier, ID: id, Reviewer: by, Revision: revision, CreatedAt: time.Now().UTC(), Epoch: next.AcceptanceEpoch})
	previousCount := len(r.record.Acceptances)
	if err = r.commitTechnical(next); err != nil {
		if len(r.record.Acceptances) > previousCount {
			r.record.Acceptances = r.record.Acceptances[:previousCount]
		}
		return err
	}
	return nil
}
