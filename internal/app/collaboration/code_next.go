package collaboration

import (
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// CodeNext is a read-only explanation of the frozen code workflow.
// It grants no admission. Room-wide controls and visibility remain with the
// host. OperationID denotes a saved operation, never an acceptance to act on.
type CodeNext struct {
	Owner, Action, OperationID                                string
	DeliveryID, AcceptanceID, ReviewRequestID, MergeRequestID string
	Reasons                                                   []string
}

// CodeReferences keeps evidence separate from an original operation to recover.
type CodeReferences struct {
	DeliveryID      string `json:"delivery_id,omitempty"`
	AcceptanceID    string `json:"acceptance_id,omitempty"`
	ReviewRequestID string `json:"review_request_id,omitempty"`
	MergeRequestID  string `json:"merge_request_id,omitempty"`
	OperationID     string `json:"operation_id,omitempty"`
}

func (n CodeNext) References() CodeReferences {
	return CodeReferences{DeliveryID: n.DeliveryID, AcceptanceID: n.AcceptanceID, ReviewRequestID: n.ReviewRequestID, MergeRequestID: n.MergeRequestID, OperationID: n.OperationID}
}

// SavedCodeNext identifies the original handoff or completion owner before
// considering any new action. A planned request retains its original ID.
func (e Execution) SavedCodeNext() *CodeNext {
	n := e.savedCodeOperation()
	if n == nil {
		return nil
	}
	if f, ok := e.FinishReceipts[n.OperationID]; ok {
		n.DeliveryID, n.AcceptanceID = f.DeliveryID, f.AcceptanceID
	}
	if c := e.CodeCompletion; c != nil && string(c.Request.RequestID) == n.OperationID {
		n.MergeRequestID = c.Request.Merge.RequestID
	}
	return n
}

func (e Execution) savedCodeOperation() *CodeNext {
	for _, v := range e.CodeTransitions {
		id := string(v.Request.RequestID)
		if v.State == "pending" {
			if id != "" && id == e.liveFinishID && v.Request.Action == taskapi.EnterReview {
				return &CodeNext{Owner: "service", Action: "await_transition", OperationID: id}
			}
			return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: id, Reasons: []string{"write_outcome_unknown"}}
		}
		if v.State == "not_applied" && id != "" && id == e.FinishID {
			if v.Failure != nil && !e.FinishReceipts[id].NativeStarted {
				if accessDenied(v.Failure.Reason) {
					return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: id, Reasons: []string{"platform_access_denied"}}
				}
				switch v.Failure.Reason {
				case "candidate_changed":
					return &CodeNext{Owner: "lead", Action: "request_changes", OperationID: id, Reasons: []string{v.Failure.Reason}}
				case "target_input_changed":
					return &CodeNext{Owner: "lead", Action: "verify_delivery", OperationID: id, Reasons: []string{v.Failure.Reason}}
				}
			}
			return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: id, Reasons: []string{"transition_not_applied"}}
		}
		if v.State == "planned" {
			f := e.FinishReceipts[id]
			if id != "" && id == e.FinishID && f.Action == taskapi.Submit && (f.Basis.Kind == "reviewed" || e.Version == 1) {
				if f.Basis.Actor == "service" && e.Version == reviewedExecutionVersion {
					return &CodeNext{Owner: "service", Action: "reviewed_submit", OperationID: id, Reasons: []string{"transition_planned"}}
				}
				return &CodeNext{Owner: "lead", Action: "await_transition", OperationID: id, Reasons: []string{"transition_planned"}}
			}
			if id != "" && id == e.FinishID && f.Basis.Kind == "automatic" && f.Action == taskapi.Submit {
				return &CodeNext{Owner: "service", Action: "automatic_submit", OperationID: id}
			}
			return &CodeNext{Owner: "none", Action: "await_transition", OperationID: id}
		}
	}
	c := e.CodeCompletion
	if c == nil || e.BusinessCompleted() {
		return nil
	}
	id := string(c.Request.RequestID)
	if c.State == "pending" && id != "" && id == e.liveFinishID {
		return &CodeNext{Owner: "service", Action: "await_completion", OperationID: id}
	}
	if c.State == "pending" || c.State == "not_applied" {
		reason := "write_outcome_unknown"
		if c.State == "not_applied" {
			reason = "completion_not_applied"
		}
		return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: id, Reasons: []string{reason}}
	}
	if e.Version == reviewedExecutionVersion && e.FinishReceipts[id].Basis.Actor == "service" {
		reason := "completion_planned"
		if c.State == "acknowledged" {
			reason = "completion_inspection_pending"
		} else if c.State == "applied" {
			reason = "settlement_pending"
		}
		return &CodeNext{Owner: "service", Action: "reviewed_finish", OperationID: id, Reasons: []string{reason}}
	}
	if e.FinishReceipts[id].Basis.Kind == "automatic" {
		return &CodeNext{Owner: "service", Action: "automatic_finish", OperationID: id}
	}
	return &CodeNext{Owner: "lead", Action: "retry_original_finish", OperationID: id}
}

func (e Execution) rejectedDeliveryMerge() *CodeNext {
	for i := len(e.CodeMerges) - 1; i >= 0; i-- {
		m := e.CodeMerges[i]
		if m.Input.DeliveryID != e.DeliveryID {
			continue
		}
		n := &CodeNext{Owner: "operator", Action: "reconcile", OperationID: m.Request.RequestID, MergeRequestID: m.Request.RequestID, DeliveryID: m.Input.DeliveryID}
		switch m.State {
		case codeapi.MergeRejected:
			n.Reasons = []string{"code_merge_rejected"}
			if m.Receipt != nil {
				switch m.Receipt.Rejection {
				case codeapi.MergeConflict:
					n.Owner, n.Action, n.Reasons = "lead", "request_changes", []string{codeapi.MergeConflict}
				case "permission_denied", "ownership_lost", "candidate_changed":
					n.Reasons = []string{"merge_" + m.Receipt.Rejection}
				}
			}
		case codeapi.MergeNotApplied:
			if e.checkMergeGates(m) {
				if gate := reviewGateNext(e.CodeReviewObservation); gate != nil {
					gate.OperationID, gate.MergeRequestID, gate.DeliveryID = m.Request.RequestID, m.Request.RequestID, m.Input.DeliveryID
					return gate
				}
			}
			if m.Check != nil {
				return m.Check.next(m.Request.RequestID)
			}
			n.Reasons = []string{"merge_check_failed"}
			if m.Failure != nil {
				switch m.Failure.Reason {
				case "permission_denied", "ownership_lost", "candidate_changed":
					n.Reasons = []string{"merge_" + m.Failure.Reason}
				case codeapi.NativeApprovalRequired, codeapi.NativeChecksPending, codeapi.NativeGateUnknown:
					n.Reasons = []string{m.Failure.Reason}
				}
			}
		default:
			return nil
		}
		return n
	}
	return nil
}

func (e Execution) unresolvedCodeWriteID() string {
	if e.pendingCommit() {
		return e.activeDeliverySubmission().Managed.ID
	}
	for _, p := range e.CodePublications {
		if p.State != "not_applied" && (p.State != "published" || p.Receipt == nil) {
			return p.Request.RequestID
		}
	}
	if id := e.pendingReviewID(); id != "" {
		return id
	}
	if e.PendingActionUnresolved() {
		return e.PendingID
	}
	return ""
}

// A heartbeat can coexist with a pending business write. Preserve the
// business receipt and its stricter guidance whenever one is outstanding.
func (e Execution) unresolvedWriteReason() string {
	if e.PendingAction == "maintain" && e.PendingActionUnresolved() && !e.pendingCommit() && !e.publicationPending() && !e.reviewPending() && !e.codeTransitionPending() && e.unresolvedMerge() == nil && e.CodeCompletion == nil {
		return "authority_renewal_unconfirmed"
	}
	return "write_outcome_unknown"
}

func (e Execution) CodeReviewNext(d Definition, now time.Time) *CodeNext {
	n := e.codeReviewNext(d, now)
	if n != nil && n.Action == "verify_delivery" && e.Delivery != nil && n.DeliveryID == e.DeliveryID && e.Delivery.ReviewSnapshot != nil {
		if r := e.currentCodeReviewRecord(); r != nil && r.Assignment == e.Assignment && r.Input.PublicationID == e.Delivery.PublicationID && r.Snapshot.SameCandidate(*e.Delivery.ReviewSnapshot) {
			n.ReviewRequestID = r.Request.RequestID
		}
	}
	return n
}

// Only a source observation can distinguish an ended claim from a takeover.
// Neither a local deadline nor a rejected heartbeat proves that distinction.
func (e Execution) authorityLoss() string {
	if e.Phase != "blocked" || e.Error != "code_authority_requires_reconciliation" || e.Authority == nil || e.Authority.Task != e.Assignment.Task || e.Authority.ObservedAt.IsZero() || e.appliedMerge() != nil || e.CodeCompletion != nil {
		return ""
	}
	switch e.Authority.Responsibility {
	case taskapi.ResponsibilityEnded:
		return "execution_authority_ended"
	case taskapi.ResponsibilityLost:
		return "execution_authority_lost"
	}
	return ""
}

func (e Execution) lostAuthorityNext(reason string) *CodeNext {
	n := &CodeNext{Owner: "operator", Action: "reconcile", Reasons: []string{reason}, DeliveryID: e.DeliveryID}
	if e.Delivery == nil || e.Delivery.ReviewSnapshot == nil {
		return n
	}
	saved := e.Delivery.ReviewSnapshot
	result := "saved_review_unverified"
	if o := e.CodeReviewObservation; o != nil && o.Snapshot.Review == saved.Review && o.Snapshot.ObservedAt.After(e.Authority.ObservedAt) {
		result = "saved_review_changed"
		if saved.SameCandidate(o.Snapshot) {
			result = "saved_review_unchanged"
		}
	}
	n.Reasons = append(n.Reasons, result)
	return n
}

func (e Execution) codeReviewNext(d Definition, now time.Time) *CodeNext {
	if d.CodePolicy == nil {
		return nil
	}
	if m := e.unresolvedMerge(); m != nil {
		owner, reason := "operator", "write_outcome_unknown"
		if m.State == codeapi.MergePending {
			owner, reason = "service", "merge_pending"
		} else if !m.UnknownSince.IsZero() && now.Before(m.UnknownSince.Add(MergeObservationGrace)) {
			owner, reason = "service", "merge_observing"
		}
		if e.StopRequested || e.ControlPending != "" {
			owner = "operator"
		}
		return &CodeNext{Owner: owner, Action: "reconcile", OperationID: m.Request.RequestID,
			MergeRequestID: m.Request.RequestID, DeliveryID: m.Input.DeliveryID, AcceptanceID: m.Input.AcceptanceID, Reasons: []string{reason}}
	}
	if id := e.publishingSubmission(); id != "" {
		return &CodeNext{Owner: "service", Action: "submit_delivery", OperationID: id}
	}
	if i := e.publicationCheckIndex(); i >= 0 {
		return &CodeNext{Owner: "service", Action: "inspect_publication", OperationID: e.CodePublications[i].Request.RequestID}
	}
	if check := e.submissionAuthorityCheck(); check != nil {
		id := check.OperationID
		if e.reviewCheckID() == id {
			return &CodeNext{Owner: "service", Action: "inspect_authority", OperationID: id}
		}
		reason := "execution_authority_unavailable"
		if check.Failure != nil && accessDenied(check.Failure.Reason) || e.ScopeFailure != nil && accessDenied(e.ScopeFailure.Failure.Reason) {
			reason = "platform_access_denied"
		}
		return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: id, Reasons: []string{reason}}
	}
	if e.technicalRecovery() {
		return &CodeNext{Owner: "service", Action: "deliver_rework", OperationID: e.TechnicalPending, DeliveryID: e.DeliveryID}
	}
	if e.TechnicalPending != "" && e.TechnicalAttempts >= 3 {
		return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: e.TechnicalPending}
	}
	saved := e.SavedCodeNext()
	if saved != nil && (e.codeTransitionUnknown() || e.CodeCompletion != nil && e.CodeCompletion.State == "pending") {
		return saved
	}
	if e.checkingAuthority(now) {
		return &CodeNext{Owner: "service", Action: "inspect_authority", OperationID: e.PendingID, DeliveryID: e.DeliveryID}
	}
	if id := e.unresolvedCodeWriteID(); id != "" {
		if id == e.liveCommitID {
			return &CodeNext{Owner: "service", Action: "submit_delivery", OperationID: id}
		}
		if id == e.liveReviewID || id == e.reviewCheckID() {
			return &CodeNext{Owner: "service", Action: "await_review_create", OperationID: id}
		}
		return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: id, Reasons: []string{e.unresolvedWriteReason()}}
	}
	if e.CodingEnded() {
		return nil
	}
	if e.StopRequested || e.Phase == "stopping" {
		return &CodeNext{Owner: "none", Action: "await_settlement", OperationID: e.StopID, Reasons: []string{"execution_stopping"}}
	}
	if e.ControlPending != "" {
		return &CodeNext{Owner: "operator", Action: "inspect_execution", OperationID: e.ControlPending, Reasons: []string{"control_pending"}}
	}
	if reason := e.authorityLoss(); reason != "" {
		return e.lostAuthorityNext(reason)
	}
	if s := e.ownedSubmission(); s != nil && s.Proof != nil && s.Proof.RetryAt.IsZero() {
		return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: s.ID, Reasons: []string{s.Proof.reason()}}
	}
	if e.Paused {
		return &CodeNext{Owner: "operator", Action: "continue_execution", Reasons: []string{"execution_paused"}}
	}
	if saved != nil && saved.Action == "reconcile" {
		return saved
	}
	if saved != nil && saved.Action == "automatic_submit" && e.Phase == "delivery_ready" && e.Error == "" && e.RenewalFailure == nil && e.RecoveryFailure != nil && !e.FinishReceipts[e.FinishID].NativeStarted {
		for _, t := range e.CodeTransitions {
			if string(t.Request.RequestID) == e.FinishID && t.State == "planned" && t.Failure != nil && *t.Failure == *e.RecoveryFailure && (t.Failure.Reason == "timeout" || t.Failure.Reason == "unavailable") {
				return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: e.FinishID, Reasons: []string{"handoff_check_failed"}}
			}
		}
	}
	if e.Phase == "blocked" || e.Phase == "outcome_unknown" || e.Phase == "claim_unknown" || e.RecoveryFailure != nil || e.RenewalFailure != nil {
		reason := "execution_authority_unavailable"
		if e.ScopeFailure != nil && accessDenied(e.ScopeFailure.Failure.Reason) || e.RecoveryFailure != nil && accessDenied(e.RecoveryFailure.Reason) || e.RenewalFailure != nil && accessDenied(e.RenewalFailure.Reason) {
			reason = "platform_access_denied"
		}
		if c := e.CodeCompletion; c != nil && e.RenewalFailure == nil && string(c.Request.RequestID) == e.FinishID {
			switch {
			case e.appliedCompletion() && e.FinishReceipts[e.FinishID].FailureStage == "local_cleanup":
				reason = "local_cleanup_failed"
			case e.appliedCompletion():
				reason = "post_merge_verification_failed"
			case c.State == "acknowledged":
				reason = "completion_inspection_failed"
			case c.State == "planned":
				reason = "completion_preflight_failed"
			}
		}
		return &CodeNext{Owner: "operator", Action: "reconcile", OperationID: e.FinishID, Reasons: []string{reason}}
	}
	if saved != nil {
		return saved
	}
	if s := e.activeDeliverySubmission(); s != nil {
		return &CodeNext{Owner: "service", Action: "submit_delivery", OperationID: s.ID}
	}
	if e.TechnicalID != "" || e.FinishID != "" || e.Delivery == nil {
		return nil
	}
	n := e.reviewStep(d, now)
	n.DeliveryID = e.DeliveryID
	if m := e.appliedMerge(); m != nil {
		n.MergeRequestID = m.Request.RequestID
	}
	return n
}

func (e Execution) reviewStep(d Definition, now time.Time) *CodeNext {
	automatic := automaticTask(d, e)
	if m := e.appliedMerge(); m != nil && m.Basis.Kind != "automatic" {
		n := &CodeNext{Owner: "lead", Action: "verify_merge_result", Reasons: []string{"merge_result_verification_pending"}}
		a := e.currentAcceptance()
		if a != nil && a.Subject != nil && a.Subject.Stage == codeapi.VerifyResult {
			n.AcceptanceID = a.ID
			if a.Decision == "accepted" {
				if e.ServiceReviewed(d) {
					if _, err := e.reviewedServiceBasis(d, taskapi.CloseCompleted); err != nil {
						n.Reasons = append(n.Reasons, "reviewed_basis_invalid")
						return n
					}
					n.Owner, n.Action = "service", "reviewed_finish"
				} else {
					n.Action = "finish"
				}
				n.Reasons = []string{"task_completion_pending"}
			} else {
				n.Reasons = append(n.Reasons, "merge_result_verification_failed_or_pending")
			}
		}
		return n
	}
	if rejected := e.rejectedDeliveryMerge(); rejected != nil {
		return rejected
	}
	if automatic {
		if c := e.currentMergeCheck(); c != nil {
			return c.next("")
		}
		action, basisAction := "automatic_submit", taskapi.Submit
		if e.appliedMerge() != nil {
			action, basisAction = "automatic_finish", taskapi.CloseCompleted
		} else if e.reviewHandedOff() {
			action, basisAction = "automatic_merge", taskapi.Action(taskapi.MergeReview)
		}
		b := e.actionBasis("", true, basisAction)
		if err := e.requireCodeBasis(d, b, "", basisAction, ""); err != nil {
			return &CodeNext{Owner: "lead", Action: "request_changes", Reasons: []string{"automatic_basis_invalid"}}
		}
		if action != "automatic_merge" {
			return &CodeNext{Owner: "service", Action: action}
		}
	} else if !e.reviewHandedOff() {
		n := &CodeNext{Owner: "lead", Action: "verify_delivery"}
		if a := e.currentAcceptance(); a != nil {
			n.AcceptanceID = a.ID
			switch a.Decision {
			case "ready_for_review":
				if a.Subject == nil || a.Subject.Stage != codeapi.VerifyAuthor {
					return n
				}
				if e.ServiceReviewed(d) {
					if _, err := e.reviewedServiceBasis(d, taskapi.Submit); err != nil {
						n.Reasons = []string{"reviewed_basis_invalid"}
						return n
					}
					n.Owner, n.Action = "service", "reviewed_submit"
				} else {
					n.Action = "submit_review"
				}
			case "changes_requested":
				n.Action = "request_changes"
			}
		}
		return n
	}
	n := &CodeNext{Owner: "lead", Action: "verify_delivery"}
	s, o := e.currentCodeReview(), e.CodeReviewObservation
	if s != nil && o != nil && freshProgressTime(now, o.Snapshot.ObservedAt) && !s.SameCandidate(o.Snapshot) {
		if !automatic {
			return &CodeNext{Owner: "lead", Action: "request_changes", Reasons: []string{"candidate_changed"}}
		}
		return &CodeNext{Owner: "lead", Action: "request_changes", Reasons: []string{"automatic_basis_invalid"}}
	}
	if s == nil || o == nil || !s.SameCandidate(o.Snapshot) || !freshProgressTime(now, o.Snapshot.ObservedAt) {
		n.Owner, n.Action, n.Reasons = "external", "refresh_source", []string{"source_stale"}
		return n
	}
	if e.ServiceReviewed(d) {
		if a := e.currentAcceptance(); a != nil && a.Decision == "changes_requested" {
			n.Action, n.AcceptanceID = "request_changes", a.ID
			return n
		}
	}
	if gate := reviewGateNext(o); gate != nil {
		return gate
	}
	if !automatic {
		a := e.currentAcceptance()
		if a == nil || a.Decision != "accepted" || a.Subject == nil || a.Subject.Stage != codeapi.VerifyAuthor {
			return n
		}
		n.AcceptanceID = a.ID
	}
	if !e.LocalSettled {
		n.Owner, n.Action, n.Reasons = "none", "await_settlement", []string{"author_settlement_pending"}
		return n
	}
	p := d.CodePolicy
	allowed := p.Authorization.MergeEpic
	if e.Assignment.Task == d.Integration {
		allowed = p.Authorization.MergeFinal
		if grant := e.FinalAuthorization; grant != nil {
			allowed = allowed || grant.Matches(d, e.Assignment.ID)
		}
		if !allowed {
			n.Owner, n.Action, n.Reasons = "operator", "authorize_final_merge", []string{"final_authorization_required"}
			return n
		}
	}
	if !allowed {
		n.Owner, n.Action, n.Reasons = "operator", "inspect_merge_authorization", []string{"merge_not_authorized"}
		return n
	}
	n.Action = "merge"
	if automatic {
		n.Owner, n.Action = "service", "automatic_merge"
	}
	return n
}

func reviewGateNext(o *codeapi.ReviewObservation) *CodeNext {
	if o == nil || o.MergeAllowed && len(o.Gates) == 0 {
		return nil
	}
	n := &CodeNext{}
	for _, g := range o.Gates {
		switch {
		case g.Code == codeapi.NativeChecksFailed && g.State == "failed",
			(g.Code == codeapi.ReviewDraft || g.Code == codeapi.NativeChecksPending || g.Code == codeapi.NativeApprovalRequired) && g.State == "waiting":
			n.Reasons = append(n.Reasons, g.Code)
		default:
			n.Reasons = append(n.Reasons, codeapi.NativeGateUnknown)
		}
	}
	if len(n.Reasons) == 0 {
		switch o.BlockReason {
		case string(codeapi.MissingTargetProtection):
			n.Owner, n.Action, n.Reasons = "external", "await_managed_merge", []string{"managed_merge_unavailable"}
			return n
		case codeapi.ReviewDraft, codeapi.NativeChecksPending, codeapi.NativeChecksFailed, codeapi.NativeApprovalRequired:
			n.Reasons = []string{o.BlockReason}
		default:
			n.Reasons = []string{codeapi.NativeGateUnknown}
		}
	}
	// Keep all causes, with deterministic priority for the actionable hint.
	n.Owner, n.Action = "external", "refresh_source"
	for _, reason := range n.Reasons {
		switch reason {
		case codeapi.NativeChecksFailed:
			n.Owner, n.Action = "lead", "request_changes"
			return n
		case codeapi.ReviewDraft:
			n.Owner, n.Action = "lead", "prepare_review"
		}
	}
	if n.Action == "prepare_review" {
		return n
	}
	for _, reason := range n.Reasons {
		if reason == codeapi.NativeApprovalRequired {
			n.Action = "await_native_approval"
			return n
		}
	}
	for _, reason := range n.Reasons {
		if reason == codeapi.NativeChecksPending {
			n.Action = "await_native_checks"
		}
	}
	return n
}
