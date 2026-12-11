package collaboration

import (
	"context"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// AcceptanceReference is an Agent input only; Accept still owns the complete
// persisted conclusion, original receipt comparison and all verification gates.
type AcceptanceReference struct {
	Stage           codeapi.VerificationStage `json:"stage"`
	ReviewRequestID string                    `json:"review_request_id,omitempty"`
	MergeRequestID  string                    `json:"merge_request_id,omitempty"`
	Commit          string                    `json:"commit"`
}

func (r *Runner) AcceptReport(ctx context.Context, id, by string, revision uint64, a AcceptanceInput, ref *AcceptanceReference) error {
	r.mu.Lock()
	if ref != nil || r.definition.CodePolicy != nil {
		if _, err := r.codeVerifier(by); err != nil {
			r.mu.Unlock()
			return err
		}
		// Only an omitted executor on this authenticated member's independent
		// execution is supplied. Explicit identities and external reports survive.
		a.Checks = append([]AcceptanceCheck(nil), a.Checks...)
		for i := range a.Checks {
			if strings.HasPrefix(by, "agent:") && a.Checks[i].Source == "independent_execution" && a.Checks[i].Executor == "" {
				a.Checks[i].Executor = by
			}
		}
	}
	if ref != nil {
		var err error
		a.Subject, err = r.acceptanceSubject(id, a, *ref)
		if err != nil {
			r.mu.Unlock()
			return err
		}
	}
	r.mu.Unlock()
	return r.Accept(ctx, id, by, revision, a)
}

// Caller holds mu. Resolve a saved original conclusion before consulting any
// current delivery, observation, phase or grant. Accept compares the full input.
func (r *Runner) acceptanceSubject(id string, a AcceptanceInput, ref AcceptanceReference) (*codeapi.VerificationSubject, error) {
	var subject *codeapi.VerificationSubject
	for _, old := range r.record.Acceptances {
		if old.ID == id {
			if old.Subject == nil {
				return nil, codeapi.ErrConflict
			}
			copy := *old.Subject
			subject = &copy
			break
		}
	}
	original := subject != nil
	fail := func(field, hint string) (*codeapi.VerificationSubject, error) {
		if original {
			return nil, codeapi.ErrConflict
		}
		return nil, rejected(codeapi.ErrConflict, "acceptance_reference_invalid", field, hint, id)
	}
	if a.Subject != nil {
		return fail("acceptance.subject", "Use either a compact reference or the complete subject, never both.")
	}
	if ref.Stage == codeapi.VerifyAuthor {
		for _, c := range a.Checks {
			if c.TargetInput {
				return fail("acceptance.checks.target_input", "target_input=true requires the complete subject.snapshot/version actually checked. Read acceptance --help; a Review request ID cannot identify the observed target input.")
			}
		}
	}
	if !codeText(ref.Commit) || (ref.Stage != codeapi.VerifyAuthor && ref.Stage != codeapi.VerifyResult) || ref.Stage == codeapi.VerifyAuthor && (!codeText(ref.ReviewRequestID) || ref.MergeRequestID != "") || ref.Stage == codeapi.VerifyResult && (!codeText(ref.MergeRequestID) || ref.ReviewRequestID != "") {
		return fail("acceptance.subject", "Specify stage=author with review_request_id, or stage=merge_result with merge_request_id, and the actual complete checked commit.")
	}
	if subject == nil && (r.definition.CodePolicy == nil || r.host.Code == nil) {
		return nil, codeapi.ErrUnsupported
	}
	if subject != nil && (subject.Stage != ref.Stage || subject.Version.ID != ref.Commit) {
		return nil, codeapi.ErrConflict
	}
	if ref.Stage == codeapi.VerifyAuthor {
		for _, review := range r.record.CodeReviews {
			if review.Request.RequestID != ref.ReviewRequestID || review.Assignment != r.assignment {
				continue
			}
			if subject == nil {
				if review.State != "saved" || review.Snapshot == nil || !r.reviewMatches(review) || r.record.Delivery == nil || review.Input.PublicationID != r.record.Delivery.PublicationID {
					break
				}
				s := *review.Snapshot
				subject = &codeapi.VerificationSubject{Stage: ref.Stage, Snapshot: s, Version: s.Head}
			}
			// The immutable request and Review identity prove the selected
			// operation even if later observations have advanced its target tip.
			if review.Snapshot != nil && review.Request.Publication.Head.Version == subject.Version && review.Request.Target == subject.Snapshot.Target.Branch && review.Snapshot.Review == subject.Snapshot.Review && review.Snapshot.Token == subject.Snapshot.Token && subject.Version.ID == ref.Commit {
				return subject, nil
			}
			break
		}
	} else {
		for _, merge := range r.record.CodeMerges {
			if merge.Request.RequestID != ref.MergeRequestID || merge.Assignment != r.assignment || merge.State != codeapi.MergeApplied || merge.Receipt == nil || merge.Receipt.Result == nil {
				continue
			}
			resolved := codeapi.VerificationSubject{Stage: ref.Stage, Snapshot: merge.Receipt.Snapshot, Version: *merge.Receipt.Result, MergeRequestID: ref.MergeRequestID}
			if subject == nil {
				subject = &resolved
			}
			if subject.SameSubject(resolved) && subject.Version.ID == ref.Commit {
				return subject, nil
			}
			break
		}
	}
	return fail("acceptance.subject", "Use the exact successful Review or applied merge operation from this Assignment and its actual checked commit. Never select latest or an unknown write; read acceptance --help.")
}
