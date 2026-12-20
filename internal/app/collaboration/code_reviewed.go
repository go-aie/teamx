package collaboration

import (
	"context"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// The executor comes from the frozen workflow. An ordinary auto task with
// an explicit reviewed operation keeps its original verifier-owned path.
func (d Definition) serviceReviewedTask(task taskapi.TaskRef) bool {
	if d.Version != CodeDefinitionVersion || d.CodePolicy == nil || d.CodePolicy.Version != CodePolicyVersion && d.CodePolicy.Version != IndependentPolicyVersion {
		return false
	}
	mode, err := d.EffectiveCodeMergeMode(task)
	return err == nil && mode == SubtaskMergeLeadReview
}

// ServiceReviewed identifies assignments with service-owned handoff and completion.
func (e Execution) ServiceReviewed(d Definition) bool {
	return e.Version == reviewedExecutionVersion && d.serviceReviewedTask(e.Assignment.Task)
}

func (a Acceptance) validCodeReviewer(d Definition, assignment Assignment) bool {
	verifier, err := codeVerifier(d, assignment, a.Reviewer)
	return err == nil && reflect.DeepEqual(verifier, a.Verifier)
}

// Recheck the stored report, including its original reviewer, required checks
// and resolutions. AcceptanceID preserves provenance without copying evidence.
func (e Execution) reviewedServiceBasis(d Definition, action taskapi.Action) (CodeActionBasis, error) {
	a := e.currentAcceptance()
	if !e.ServiceReviewed(d) || a == nil || a.Subject == nil || !codeText(a.ID) || !e.acceptanceAllows(a.ID, action) {
		return CodeActionBasis{}, codeapi.ErrConflict
	}
	if !a.validCodeReviewer(d, e.Assignment) {
		return CodeActionBasis{}, taskapi.ErrPermissionDenied
	}
	if err := validateCodeAcceptance(a.AcceptanceInput, e, a.Reviewer); err != nil {
		return CodeActionBasis{}, err
	}
	target := d.CodePolicy.Epic
	if e.Assignment.Task == d.Integration {
		target = d.CodePolicy.Target
	}
	if a.Subject.Snapshot.Target.Branch != target {
		return CodeActionBasis{}, codeapi.ErrConflict
	}
	b := e.actionBasis(a.ID, false, action)
	b.Actor = "service"
	switch action {
	case taskapi.Submit:
		if e.appliedMerge() != nil || a.Subject.Stage != codeapi.VerifyAuthor {
			return CodeActionBasis{}, codeapi.ErrConflict
		}
	case taskapi.CloseCompleted:
		m := e.appliedMerge()
		if m == nil || m.Basis.Kind != "reviewed" || m.Basis.DeliveryID != b.DeliveryID || m.Basis.DeliveryDigest != b.DeliveryDigest || m.Basis.Epoch != b.Epoch || m.Assignment != e.Assignment {
			return CodeActionBasis{}, codeapi.ErrConflict
		}
		if m.Basis.Actor != "verifier" || m.Input.DeliveryID != b.DeliveryID || m.Input.AcceptanceID == "" || m.Input.AcceptanceID != m.Basis.AcceptanceID {
			return CodeActionBasis{}, codeapi.ErrConflict
		}
		if m.Receipt.RequestID != m.Request.RequestID || m.Receipt.State != codeapi.MergeApplied || !m.Receipt.Snapshot.SameVersion(m.Request.Expected) || m.Receipt.AuthorHead != m.Request.Expected.Head || a.Subject.Stage != codeapi.VerifyResult {
			return CodeActionBasis{}, codeapi.ErrConflict
		}
		b.MergeRequestID, b.Result = a.Subject.MergeRequestID, a.Subject.Version
	default:
		return CodeActionBasis{}, codeapi.ErrConflict
	}
	return b, nil
}

// prepareReviewedFinish is host-only. It constructs an unsaved intent from
// the current snapshot. No client-supplied actor, action or acceptance is used.
func (r *Runner) prepareReviewedFinish() (FinishReceipt, error) {
	if err := r.checkReviewedHost(); err != nil {
		return FinishReceipt{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.prepareReviewedFinishLocked()
}

func (r *Runner) prepareReviewedFinishLocked() (FinishReceipt, error) {
	e, d, c := r.record, r.definition, r.host.Code
	if !e.ServiceReviewed(d) || c == nil || c.Reviews == nil || c.Authority == nil || c.Bindings != d.CodePolicy.Bindings || e.Assignment != r.assignment || e.Claim == "" {
		return FinishReceipt{}, codeapi.ErrConflict
	}
	if e.FinishID != "" || r.preparationDone != nil || e.RenewalFailure != nil || e.RecoveryFailure != nil || e.Error != "" {
		return FinishReceipt{}, codeapi.ErrConflict
	}
	n := e.CodeReviewNext(d, time.Now())
	if n == nil || n.Owner != "service" || n.OperationID != "" {
		return FinishReceipt{}, codeapi.ErrConflict
	}
	var action taskapi.Action
	switch n.Action {
	case "reviewed_submit":
		action = taskapi.Submit
		review := e.currentCodeReviewRecord()
		if e.Authority == nil || e.Authority.Task != e.Assignment.Task || e.Authority.ClaimRef != e.Claim || !e.Authority.Allows(taskapi.EnterReview, time.Now()) {
			return FinishReceipt{}, taskapi.ErrOwnershipLost
		}
		if e.Phase != "delivery_ready" || review == nil || !r.reviewMatches(*review) {
			return FinishReceipt{}, codeapi.ErrConflict
		}
		if err := r.codeTechnicalSafety(""); err != nil {
			return FinishReceipt{}, err
		}
	case "reviewed_finish":
		action = taskapi.CloseCompleted
		if !r.mergeMatches(*e.appliedMerge()) || !e.reviewHandedOff() {
			return FinishReceipt{}, codeapi.ErrConflict
		}
		if !c.Closure.SafeTaskCompletion {
			return FinishReceipt{}, codeapi.ErrUnsupported
		}
		if err := r.resultSafety(""); err != nil {
			return FinishReceipt{}, err
		}
	default:
		return FinishReceipt{}, codeapi.ErrConflict
	}
	b, err := e.reviewedServiceBasis(d, action)
	if err != nil {
		return FinishReceipt{}, err
	}
	return FinishReceipt{Basis: b, Action: action, DeliveryID: b.DeliveryID, AcceptanceID: b.AcceptanceID}, nil
}

func (r *Runner) checkReviewedHost() error {
	if r.host.CheckTechnical == nil {
		return taskapi.ErrPermissionDenied
	}
	return r.host.CheckTechnical()
}

// Saved operations keep their original request even across observation changes.
func (r *Runner) advanceReviewed(ctx context.Context, n *CodeNext) error {
	if err := r.checkReviewedHost(); err != nil {
		return err
	}
	id := n.OperationID
	if id == "" {
		r.mu.Lock()
		f, err := r.prepareReviewedFinishLocked()
		if err == nil && (f.AcceptanceID != n.AcceptanceID || f.DeliveryID != n.DeliveryID) {
			err = codeapi.ErrConflict
		}
		if err == nil {
			id = r.record.codeActionID(f.AcceptanceID, string(f.Action))
			switch f.Action {
			case taskapi.Submit:
				err = r.planCodeSubmitLocked(id, f)
			case taskapi.CloseCompleted:
				err = r.planCodeCompletionLocked(id, f)
			}
		}
		r.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if n.Action == "reviewed_finish" {
		return r.runCodeCompletion(ctx, false)
	}
	return r.runCodeTransition(ctx, id, false)
}

// ReviewedServiceNext lets the host wake the dispatcher without settling
// the reporting tool in its own acceptance call.
func (r *Runner) ReviewedServiceNext(e Execution) *CodeNext {
	if e.ServiceReviewed(r.definition) {
		n := e.CodeReviewNext(r.definition, time.Now())
		if n != nil && n.Owner == "service" && (n.Action == "reviewed_submit" || n.Action == "reviewed_finish") {
			return n
		}
	}
	return nil
}

// HandoffEvidence indexes the original report. It is a read-only projection,
// never a replacement acceptance or an admission decision.
type HandoffEvidence struct {
	AcceptanceID   string `json:"acceptance_id"`
	ReusableChecks []int  `json:"reusable_check_indices,omitempty"`
	Recheck        []int  `json:"recheck_indices,omitempty"`
	Pending        []int  `json:"pending_unverified_indices,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

func (e Execution) handoffEvidence(now time.Time) *HandoffEvidence {
	if e.Version != reviewedExecutionVersion || !e.reviewHandedOff() || e.appliedMerge() != nil || e.TechnicalID != "" {
		return nil
	}
	if a := e.currentAcceptance(); a != nil && a.Decision != "ready_for_review" {
		return nil
	}
	for i := len(e.CodeTransitions) - 1; i >= 0; i-- {
		t := e.CodeTransitions[i]
		if t.State != "applied" {
			continue
		}
		b := t.Basis
		if b.Actor != "service" || b.DeliveryID != e.DeliveryID || b.DeliveryDigest != DeliveryDigest(e.Assignment.Task, e.Delivery) {
			return nil
		}
		for _, a := range e.Acceptances {
			if a.ID != b.AcceptanceID || a.Subject == nil {
				continue
			}
			h := &HandoffEvidence{AcceptanceID: a.ID}
			for _, v := range a.Resolutions {
				if v.Outcome == "review_pending" {
					h.Pending = append(h.Pending, v.Index)
				}
			}
			// Separate candidate validity from target-dependent checks while
			// retaining the same exact-subject predicate as admission.
			candidate := a
			candidate.Checks = nil
			switch {
			case e.CodeReviewObservation == nil || !freshProgressTime(now, e.CodeReviewObservation.Snapshot.ObservedAt):
				h.Reason = "source_stale"
			case a.Epoch != e.AcceptanceEpoch || !e.acceptanceCandidateMatches(candidate):
				h.Reason = "candidate_changed"
			case !e.acceptanceCandidateMatches(a):
				h.Reason = "target_input_changed"
			}
			for j, c := range a.Checks {
				if c.Result == "passed" && (h.Reason == "" || h.Reason == "target_input_changed" && !c.TargetInput) {
					h.ReusableChecks = append(h.ReusableChecks, j)
				} else {
					h.Recheck = append(h.Recheck, j)
				}
			}
			return h
		}
		return nil
	}
	return nil
}
