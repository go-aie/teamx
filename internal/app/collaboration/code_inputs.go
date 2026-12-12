package collaboration

import (
	"context"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

func codeRevisionRejected(expected, actual uint64, id string) error {
	d := revisionRejected(expected, actual, id).(*Diagnostic)
	d.Cause = codeapi.ErrConflict
	d.Hint = "Read this Assignment's status.revision (Execution.Revision, never control_revision) and reassess the exact code input. Publish success advances revision for the next new Review. Preserve the ID/body/revision of any saved intent; do not refresh and replay an unknown write."
	return d
}

// PublishCommit only supplies the repository identity omitted at the Agent
// boundary. Publish remains the owner of admission, original intents and I/O.
// Call without Runner locks held; resolution releases mu before the step.
func (r *Runner) PublishCommit(ctx context.Context, id string, worker identity.MemberIdentity, revision uint64, commit string) error {
	r.mu.Lock()
	if worker != r.assignment.Worker {
		r.mu.Unlock()
		return taskapi.ErrPermissionDenied
	}
	var head codeapi.VersionRef
	found := false
	for _, p := range r.record.CodePublications {
		if p.Request.RequestID == id {
			head, found = p.Request.ExpectedHead, true
			break
		}
	}
	if !found {
		if r.definition.CodePolicy == nil || r.host.Code == nil {
			r.mu.Unlock()
			return codeapi.ErrUnsupported
		}
		if !r.preparationMatches(r.record.CodePreparation) || r.record.CodePreparation.Receipt == nil {
			r.mu.Unlock()
			return rejected(codeapi.ErrConflict, "code_preparation_required", "publish.expected_head", "Read the original Assignment code_preparation; publication requires its successful prepared workspace.", id)
		}
		head.Repository = r.record.CodePreparation.Request.Branch.Repository
	}
	head.ID = commit // Never read HEAD or select a version for the author.
	r.mu.Unlock()
	return r.Publish(ctx, id, worker, revision, PublishInput{ExpectedHead: head})
}

// DeliveryReferences is an Agent input only. The original full Delivery and
// DeliveryVersion remain the sole persisted contract and retry receipt.
type DeliveryReferences struct {
	AuthorChecks     []taskapi.AuthorCheck `json:"author_checks,omitempty"`
	PublicationID    string                `json:"publication_id"`
	ReviewRequestID  string                `json:"review_request_id"`
	Commit           string                `json:"commit"`
	Changes          []string              `json:"changes"`
	VerificationRefs []string              `json:"verification_refs"`
	Unverified       []string              `json:"unverified,omitempty"`
	Notes            []string              `json:"notes,omitempty"`
}

// DeliverReferences resolves exact saved references under mu, then enters the
// original delivery step unlocked. Call without mu or controlMu held.
func (r *Runner) DeliverReferences(ctx context.Context, id, by string, revision uint64, supersedes string, input DeliveryReferences) error {
	r.mu.Lock()
	d, err := r.deliveryFromReferences(id, input)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	// DeliverRevision repeats its original receipt comparison and all current
	// admission checks across remote reads. Resolution never grants execution.
	return r.DeliverRevision(ctx, id, by, revision, supersedes, d)
}

// Caller holds mu. Historical delivery receipts take precedence over current
// preparation, Review observations and dependencies, including after restart.
func (r *Runner) deliveryFromReferences(id string, input DeliveryReferences) (taskapi.Delivery, error) {
	var old *taskapi.Delivery
	for _, v := range r.record.deliveryVersions() {
		if v.ID == id {
			copy := v.Delivery
			old = &copy
			break
		}
	}
	fail := func(field string) (taskapi.Delivery, error) {
		if old != nil {
			return taskapi.Delivery{}, codeapi.ErrConflict
		}
		return taskapi.Delivery{}, rejected(codeapi.ErrConflict, "delivery_reference_invalid", field, "Use exact successful publication and Review request IDs from this Assignment, with their actual published commit. Read collaboration delivery --help; do not select a latest or uncertain Review.", id)
	}
	if r.definition.CodePolicy == nil || r.host.Code == nil {
		return taskapi.Delivery{}, codeapi.ErrUnsupported
	}
	var review *CodeReview
	for i := range r.record.CodeReviews {
		v := &r.record.CodeReviews[i]
		if v.Request.RequestID == input.ReviewRequestID && codeText(input.ReviewRequestID) {
			review = v
			break
		}
	}
	if review == nil || review.Assignment != r.assignment || review.Input.PublicationID != input.PublicationID {
		return fail("delivery.review_request_id")
	}
	if old != nil {
		// Use the immutable request to identify the selected Review operation;
		// its later inspection may have refreshed or invalidated the snapshot.
		if old.ReviewSnapshot == nil || review.Snapshot == nil || old.PublicationID != input.PublicationID || review.Request.Publication.RequestID != old.PublicationID || review.Request.Publication.Head.Version != old.ReviewSnapshot.Head || review.Request.Target != old.ReviewSnapshot.Target.Branch || review.Snapshot.Review != old.ReviewSnapshot.Review || review.Snapshot.Token != old.ReviewSnapshot.Token {
			return fail("delivery.review_request_id")
		}
	} else {
		if review.State != "saved" || review.Snapshot == nil || !r.reviewMatches(*review) {
			return fail("delivery.review_request_id")
		}
		var publication *CodePublication
		for i := range r.record.CodePublications {
			v := &r.record.CodePublications[i]
			if v.Request.RequestID == input.PublicationID && codeText(input.PublicationID) {
				publication = v
				break
			}
		}
		if publication == nil || publication.State != "published" || publication.Receipt == nil || !r.publicationMatches(*publication) || publication.Receipt.Head.Version != review.Snapshot.Head {
			return fail("delivery.publication_id")
		}
		if input.Commit != publication.Receipt.Head.Version.ID {
			return fail("delivery.commit")
		}
		snapshot := *review.Snapshot
		old = &taskapi.Delivery{PublicationID: input.PublicationID, ReviewID: snapshot.Review.NativeID, ReviewSnapshot: &snapshot,
			Base: r.record.Baseline, Branch: r.record.CodePreparation.Request.Branch.Name,
			Dependencies: append([]taskapi.DependencyVersion(nil), r.record.Dependencies...)}
	}
	d := *old
	d.Commit, d.Changes, d.VerificationRefs = input.Commit, input.Changes, input.VerificationRefs
	d.Unverified, d.Notes = input.Unverified, input.Notes
	d.AuthorChecks = input.AuthorChecks
	return d, nil
}
