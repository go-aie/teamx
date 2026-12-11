package collaboration

import (
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// CodeNext is a read-only explanation of the frozen code workflow.
// It grants no admission. Controls and unresolved original writes take priority
// in its callers; the actual write entry points still recheck every prerequisite.
type CodeNext struct {
	Owner, Action, OperationID string
	Reasons                    []string
}

func (e Execution) CodeReviewNext(d Definition, now time.Time) *CodeNext {
	if d.CodePolicy == nil || e.TechnicalID != "" || e.unresolvedMerge() != nil {
		return nil
	}
	automatic := automaticTask(d, e)
	if m := e.appliedMerge(); m != nil && m.Basis.Kind != "automatic" {
		// An explicitly reviewed original merge retains its independent result
		// workflow, even if ordinary subtasks otherwise use automatic policy.
		return nil
	}
	if automatic && e.Delivery != nil && !e.BusinessCompleted() {
		for _, m := range e.CodeMerges {
			if m.State == codeapi.MergeRejected && m.Input.DeliveryID == e.DeliveryID {
				return &CodeNext{Owner: "lead", Action: "request_changes", OperationID: m.Request.RequestID, Reasons: []string{"code_merge_rejected"}}
			}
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
		if a := e.currentAcceptance(); a != nil && a.Decision == "ready_for_review" && a.Subject != nil && a.Subject.Stage == codeapi.VerifyAuthor {
			return &CodeNext{Owner: "lead", Action: "submit_review", OperationID: a.ID}
		}
		return nil
	} else if e.appliedMerge() != nil {
		return nil
	}
	n := &CodeNext{Owner: "lead", Action: "verify_delivery"}
	s, o := e.currentCodeReview(), e.CodeReviewObservation
	if automatic && s != nil && o != nil && freshProgressTime(now, o.Snapshot.ObservedAt) && !s.SameCandidate(o.Snapshot) {
		return &CodeNext{Owner: "lead", Action: "request_changes", Reasons: []string{"automatic_basis_invalid"}}
	}
	if s == nil || o == nil || !s.SameCandidate(o.Snapshot) || !freshProgressTime(now, o.Snapshot.ObservedAt) {
		n.Owner, n.Action, n.Reasons = "external", "refresh_source", []string{"source_stale"}
		return n
	}
	if !o.MergeAllowed || len(o.Gates) != 0 {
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
	if !automatic {
		a := e.currentAcceptance()
		if a == nil || a.Decision != "accepted" || a.Subject == nil || a.Subject.Stage != codeapi.VerifyAuthor {
			return n
		}
		n.OperationID = a.ID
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
			allowed = allowed || grant.AssignmentID == e.Assignment.ID && grant.Target == p.Target && grant.Source == d.Source && grant.SourceSeq > 0 && grant.By == p.Authorization.HumanID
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
