package room

import (
	"encoding/json"
	"reflect"
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// A replay may return a newer execution. Only summarize the receipt matching
// this command and ID. The top-level guidance always describes current work.
type collaborationWriteReceipt struct {
	Action         string                    `json:"action"`
	ID             string                    `json:"id"`
	State          string                    `json:"state"`
	Decision       string                    `json:"decision,omitempty"`
	DeliveryID     string                    `json:"delivery_id,omitempty"`
	AcceptanceID   string                    `json:"acceptance_id,omitempty"`
	Stage          codeapi.VerificationStage `json:"stage,omitempty"`
	MergeRequestID string                    `json:"merge_request_id,omitempty"`
	Result         *codeapi.VersionRef       `json:"result,omitempty"`
}

func executionWriteReceipt(v collaboration.ExecutionView, action, id string) *collaborationWriteReceipt {
	if id == "" || v.Error == "execution_persistence_unavailable" {
		return nil
	}
	r := &collaborationWriteReceipt{Action: action, ID: id}
	switch action {
	case "acceptance":
		for _, a := range v.Acceptances {
			if a.ID == id {
				r.State, r.Decision, r.DeliveryID = "saved", a.Decision, a.DeliveryID
				if a.Subject != nil {
					r.Stage, r.MergeRequestID = a.Subject.Stage, a.Subject.MergeRequestID
				}
				return r
			}
		}
	case "merge":
		for _, m := range v.CodeMerges {
			if m.RequestID == id {
				r.State, r.DeliveryID, r.AcceptanceID = string(m.State), m.DeliveryID, m.AcceptanceID
				if m.State == codeapi.MergeApplied {
					if !hasMergeResult(m) {
						r.State = "unknown"
					} else {
						r.Result = m.Receipt.Result
					}
				}
				return r
			}
		}
	case "request_changes":
		for _, t := range v.TechnicalRequests {
			if t.ID == id {
				r.State, r.DeliveryID, r.AcceptanceID = "saved", t.DeliveryID, t.AcceptanceID
				return r
			}
		}
	case "finish":
		if f, ok := v.FinishReceipts[id]; ok {
			r.DeliveryID, r.AcceptanceID = f.DeliveryID, f.AcceptanceID
			switch {
			case f.Superseded:
				r.State = "superseded"
			case f.Done:
				r.State = "done"
			default:
				r.State = "saved"
			}
			return r
		}
	case "delivery":
		for _, d := range v.DeliveryVersions {
			if d.ID == id {
				r.State, r.DeliveryID = "saved", id
				return r
			}
		}
	case "publish":
		for _, p := range v.Publications {
			if p.RequestID == id {
				r.State = p.State
				if p.State == "published" && p.Receipt == nil {
					r.State = "unknown"
				}
				return r
			}
		}
	case "review":
		for _, c := range v.CodeReviews {
			if c.RequestID == id {
				r.State = c.State
				if c.State == "saved" && c.Snapshot == nil {
					r.State = "unknown"
				}
				return r
			}
		}
	}
	return nil
}

func hasMergeResult(m collaboration.MergeView) bool {
	return m.State == codeapi.MergeApplied && m.Receipt != nil && m.Receipt.Result != nil && m.Receipt.Result.ID != ""
}

// Presentation only: HTTP, operator views and all durable receipts stay complete.
// Keep current evidence, the explicitly requested operation and EVERY unresolved
// operation. Older successful/superseded history is available through --detail.
func compactCollaborationExecution(v collaboration.ExecutionView, operation string) any {
	return agentExecutionView(v, "", operation)
}

func agentExecutionView(v collaboration.ExecutionView, action, operation string) any {
	count := func(v collaboration.ExecutionView) int {
		return len(v.OperationNotices) + len(v.CodeTransitions) + len(v.DeliverySubmissions) + len(v.DeliveryVersions) + len(v.Acceptances) + len(v.Publications) + len(v.CodeReviews) + len(v.CodeMerges) + len(v.TechnicalRequests) + len(v.FinishReceipts)
	}
	before := count(v)
	var refs collaboration.CodeReferences
	if v.Guidance != nil {
		refs = v.Guidance.CodeReferences
	}
	keepOperation := func(id string) bool { return id != "" && (id == operation || id == refs.OperationID) }
	// Published approval prompts are historical after replacement or settled
	// completion. Keep deferred, unrecognized and operator notices intact.
	completed := v.Phase == "completed" && v.LocalSettled
	v.OperationNotices = slices.DeleteFunc(slices.Clone(v.OperationNotices), func(n collaboration.OperationNotice) bool {
		if n.Seq == 0 || n.Deferred || keepOperation(n.Key) || v.DeliveryID == "" || (n.Kind != "native_approval" && n.Kind != "final_authorization") {
			return false
		}
		var basis collaborationOperationBasis
		if json.Unmarshal([]byte(n.Basis), &basis) != nil || basis.DeliveryID == "" || basis.OriginalOperationID != "" || keepOperation(basis.DeliveryID) {
			return false
		}
		return completed || basis.DeliveryID != v.DeliveryID
	})
	v.CodeTransitions = slices.DeleteFunc(slices.Clone(v.CodeTransitions), func(t collaboration.CodeTransitionView) bool {
		if keepOperation(t.RequestID) || keepOperation(t.Basis.DeliveryID) || t.Basis.DeliveryID == "" || v.DeliveryID == "" || t.Basis.DeliveryID == v.DeliveryID {
			return false
		}
		return t.State == "not_applied" || t.State == "applied" && t.Snapshot != nil
	})
	v.DeliverySubmissions = slices.DeleteFunc(slices.Clone(v.DeliverySubmissions), func(s collaboration.DeliverySubmissionView) bool {
		return !keepOperation(s.ID) && s.ID != v.DeliveryID && !keepOperation(s.OperationID) && (s.State == "delivered" || s.State == "not_applied")
	})
	publication := ""
	if v.Delivery != nil {
		publication = v.Delivery.PublicationID
	}
	v.DeliveryVersions = slices.DeleteFunc(slices.Clone(v.DeliveryVersions), func(d collaboration.DeliveryVersion) bool {
		return d.ID != v.DeliveryID && !keepOperation(d.ID)
	})
	v.Acceptances = slices.DeleteFunc(slices.Clone(v.Acceptances), func(a collaboration.Acceptance) bool {
		return a.ID != refs.AcceptanceID && a.ID != v.CurrentAcceptanceID && !keepOperation(a.ID) && (v.HandoffEvidence == nil || a.ID != v.HandoffEvidence.AcceptanceID)
	})
	v.Publications = slices.DeleteFunc(slices.Clone(v.Publications), func(p collaboration.PublicationView) bool {
		last := v.Publications[len(v.Publications)-1].RequestID
		return !keepOperation(p.RequestID) && p.RequestID != publication && p.RequestID != last && (p.State == "not_applied" || p.State == "published" && p.Receipt != nil)
	})
	v.CodeReviews = slices.DeleteFunc(slices.Clone(v.CodeReviews), func(r collaboration.ReviewView) bool {
		last := v.CodeReviews[len(v.CodeReviews)-1].RequestID
		return r.RequestID != refs.ReviewRequestID && !keepOperation(r.RequestID) && r.PublicationID != publication && r.RequestID != last && (r.State == "not_applied" || r.State == "saved" && r.Snapshot != nil)
	})
	resultMerge := ""
	for _, a := range v.Acceptances {
		if a.ID == v.CurrentAcceptanceID && a.Subject != nil {
			resultMerge = a.Subject.MergeRequestID
		}
	}
	v.CodeMerges = slices.DeleteFunc(slices.Clone(v.CodeMerges), func(m collaboration.MergeView) bool {
		last := v.CodeMerges[len(v.CodeMerges)-1].RequestID
		if m.RequestID == refs.MergeRequestID || keepOperation(m.RequestID) || m.RequestID == resultMerge || m.RequestID == last || v.CodeCompletion != nil && m.RequestID == v.CodeCompletion.MergeRequestID {
			return false
		}
		return m.State == codeapi.MergeNotApplied || m.State == codeapi.MergeRejected || hasMergeResult(m)
	})
	v.TechnicalRequests = slices.DeleteFunc(slices.Clone(v.TechnicalRequests), func(r collaboration.TechnicalRequest) bool {
		return r.ID != v.TechnicalID && !keepOperation(r.ID) && r.Seq != 0
	})
	if v.FinishReceipts != nil {
		receipts := make(map[string]collaboration.FinishReceipt)
		for id, r := range v.FinishReceipts {
			if keepOperation(id) || !r.Superseded && (r.DeliveryID == v.DeliveryID || !r.Done) {
				receipts[id] = r
			}
		}
		v.FinishReceipts = receipts
	}
	detail := "Full records: collaboration status --assignment " + v.Assignment.ID + " --detail"
	type executionResponse struct {
		Receipt             *collaborationWriteReceipt       `json:"receipt,omitempty"`
		Guidance            *collaboration.ExecutionGuidance `json:"guidance,omitempty"`
		Revision            uint64                           `json:"revision"`
		Phase               string                           `json:"phase"`
		Paused              bool                             `json:"paused"`
		LocalSettled        bool                             `json:"local_settled"`
		Error               string                           `json:"error,omitempty"`
		DeliveryID          string                           `json:"delivery_id,omitempty"`
		DeliveryDigest      string                           `json:"delivery_digest,omitempty"`
		CurrentAcceptanceID string                           `json:"current_acceptance_id,omitempty"`
		collaboration.ExecutionView
		History string `json:"history,omitempty"`
	}
	response := executionResponse{
		Receipt: executionWriteReceipt(v, action, operation), Guidance: v.Guidance, Revision: v.Revision,
		Phase: v.Phase, Paused: v.Paused, LocalSettled: v.LocalSettled, Error: v.Error,
		DeliveryID: v.DeliveryID, DeliveryDigest: v.DeliveryDigest, CurrentAcceptanceID: v.CurrentAcceptanceID,
		ExecutionView: v,
	}
	// A later status read may be handling the actual reminder. Only end
	// the acceptance turn for the verdict that currently needs authorization.
	if r, g := response.Receipt, response.Guidance; r != nil && r.Action == "acceptance" && r.Decision == "accepted" &&
		g != nil && g.Action == "authorize_final_merge" && g.AcceptanceID == r.ID {
		current := *g
		current.Hint = "Independent acceptance saved. Final merge requires the original human’s authorization. The Room handles the reminder separately. End this turn without sending a message or polling."
		response.Guidance = &current
	}
	if count(v) < before {
		response.History = detail
	}
	// Only shorten a single confirmed pair. Mixed history, original-operation
	// lookups and unresolved submissions retain their complete evidence.
	if publication == "" || v.DeliveryID == "" || keepOperation(v.DeliveryID) ||
		len(v.DeliveryVersions) != 1 || len(v.DeliverySubmissions) != 1 {
		return response
	}
	d, s := v.DeliveryVersions[0], v.DeliverySubmissions[0]
	if d.ID != v.DeliveryID || s.State != "delivered" || s.Failure != nil || keepOperation(s.OperationID) ||
		!s.MatchesDeliveryVersion(d) || !reflect.DeepEqual(d.Delivery, *v.Delivery) {
		return response
	}
	if s.Managed != nil {
		// The original input predates commit binding. Show the bound checks
		// on the delivery and keep the original input available via --detail.
		response.DeliverySubmissions[0].Input.AuthorChecks = nil
		response.History = detail
		return response
	}
	// Shadow only the repeated bodies. Keep the version and submission
	// envelopes, including authorship, supersession and technical request IDs.
	type deliveryRef struct {
		Commit     string   `json:"commit"`
		Unverified []string `json:"unverified,omitempty"`
	}
	type version struct {
		collaboration.DeliveryVersion
		Delivery struct {
			deliveryRef
			PublicationID string `json:"publication_id"`
			ReviewID      string `json:"review_id,omitempty"`
		} `json:"delivery"`
	}
	type submission struct {
		collaboration.DeliverySubmissionView
		Input struct {
			deliveryRef
			Review     any    `json:"review"`
			Supersedes string `json:"supersedes_delivery_id,omitempty"`
		} `json:"input"`
	}
	ref := deliveryRef{Commit: v.Delivery.Commit, Unverified: v.Delivery.Unverified}
	ver := version{DeliveryVersion: d}
	ver.Delivery.deliveryRef = ref
	ver.Delivery.PublicationID = d.Delivery.PublicationID
	ver.Delivery.ReviewID = d.Delivery.ReviewID
	sub := submission{DeliverySubmissionView: s}
	sub.Input.deliveryRef, sub.Input.Review, sub.Input.Supersedes = ref, s.Input.Review, s.Input.SupersedesDeliveryID
	response.History = detail
	return struct {
		executionResponse
		Versions    []version    `json:"delivery_versions"`
		Submissions []submission `json:"delivery_submissions"`
	}{response, []version{ver}, []submission{sub}}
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
