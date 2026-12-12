package room

import (
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// Presentation only: HTTP, operator views and all durable receipts stay complete.
// Keep current evidence, the explicitly requested operation and EVERY unresolved
// operation. Older successful/superseded history is available through --detail.
func compactCollaborationExecution(v collaboration.ExecutionView, operation string) any {
	count := func(v collaboration.ExecutionView) int {
		return len(v.DeliverySubmissions) + len(v.DeliveryVersions) + len(v.Acceptances) + len(v.Publications) + len(v.CodeReviews) + len(v.CodeMerges) + len(v.TechnicalRequests) + len(v.FinishReceipts)
	}
	before := count(v)
	var refs collaboration.CodeReferences
	if v.Guidance != nil {
		refs = v.Guidance.CodeReferences
	}
	v.DeliverySubmissions = slices.DeleteFunc(slices.Clone(v.DeliverySubmissions), func(s collaboration.DeliverySubmissionView) bool {
		return s.ID != operation && s.ID != v.DeliveryID && (s.State == "delivered" || s.State == "not_applied")
	})
	publication := ""
	if v.Delivery != nil {
		publication = v.Delivery.PublicationID
	}
	v.DeliveryVersions = slices.DeleteFunc(slices.Clone(v.DeliveryVersions), func(d collaboration.DeliveryVersion) bool {
		return d.ID != v.DeliveryID && d.ID != operation
	})
	v.Acceptances = slices.DeleteFunc(slices.Clone(v.Acceptances), func(a collaboration.Acceptance) bool {
		return a.ID != refs.AcceptanceID && a.ID != v.CurrentAcceptanceID && a.ID != operation && (v.HandoffEvidence == nil || a.ID != v.HandoffEvidence.AcceptanceID)
	})
	v.Publications = slices.DeleteFunc(slices.Clone(v.Publications), func(p collaboration.PublicationView) bool {
		last := v.Publications[len(v.Publications)-1].RequestID
		return p.RequestID != operation && p.RequestID != publication && p.RequestID != last && (p.State == "not_applied" || p.State == "published" && p.Receipt != nil)
	})
	v.CodeReviews = slices.DeleteFunc(slices.Clone(v.CodeReviews), func(r collaboration.ReviewView) bool {
		last := v.CodeReviews[len(v.CodeReviews)-1].RequestID
		return r.RequestID != refs.ReviewRequestID && r.RequestID != operation && r.PublicationID != publication && r.RequestID != last && (r.State == "not_applied" || r.State == "saved" && r.Snapshot != nil)
	})
	resultMerge := ""
	for _, a := range v.Acceptances {
		if a.ID == v.CurrentAcceptanceID && a.Subject != nil {
			resultMerge = a.Subject.MergeRequestID
		}
	}
	v.CodeMerges = slices.DeleteFunc(slices.Clone(v.CodeMerges), func(m collaboration.MergeView) bool {
		last := v.CodeMerges[len(v.CodeMerges)-1].RequestID
		return m.RequestID != refs.MergeRequestID && m.RequestID != operation && m.RequestID != resultMerge && m.RequestID != last && (m.State == codeapi.MergeRejected || m.State == codeapi.MergeApplied && m.Receipt != nil && m.Receipt.Result != nil)
	})
	v.TechnicalRequests = slices.DeleteFunc(slices.Clone(v.TechnicalRequests), func(r collaboration.TechnicalRequest) bool {
		return r.ID != v.TechnicalID && r.ID != operation && r.Seq != 0
	})
	if v.FinishReceipts != nil {
		receipts := make(map[string]collaboration.FinishReceipt)
		for id, r := range v.FinishReceipts {
			if id == refs.OperationID || id == operation || r.DeliveryID == v.DeliveryID || !r.Done && !r.Superseded {
				receipts[id] = r
			}
		}
		v.FinishReceipts = receipts
	}
	history := ""
	if count(v) < before {
		history = "Older successful/superseded history omitted. Use collaboration status --assignment " + v.Assignment.ID + " --detail only if an exact required prior operation is missing."
	}
	return struct {
		collaboration.ExecutionView
		History string `json:"history,omitempty"`
	}{v, history}
}

// The worker need not transport intermediate references or the accepted input.
// Full history remains on status --detail and the human HTTP projection.
func compactDeliverySubmission(v collaboration.ExecutionView, id string) any {
	for _, s := range v.DeliverySubmissions {
		if s.ID == id {
			state, owner := s.State, s.Owner
			if v.Error != "" || v.Paused {
				owner = "operator"
			}
			if v.Error == "execution_persistence_unavailable" {
				state = "unknown"
			}
			return struct {
				Assignment   string                           `json:"assignment"`
				SubmissionID string                           `json:"submission_id"`
				State        string                           `json:"state"`
				DeliveryID   string                           `json:"delivery_id,omitempty"`
				Owner        string                           `json:"owner"`
				OperationID  string                           `json:"operation_id,omitempty"`
				Failure      *codeapi.Failure                 `json:"failure,omitempty"`
				Guidance     *collaboration.ExecutionGuidance `json:"guidance,omitempty"`
			}{v.Assignment.ID, id, state, func() string {
				if state == "delivered" {
					return id
				}
				return ""
			}(), owner, s.OperationID, s.Failure, v.Guidance}
		}
	}
	return compactCollaborationExecution(v, id)
}
