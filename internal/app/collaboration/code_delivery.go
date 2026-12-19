package collaboration

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/codetiming"
)

type codeDeliveryProof struct {
	Control  uint64
	Snapshot codeapi.ReviewSnapshot
}

// Caller holds mu. Explicit publication/snapshot references make the digest
// versioned; observing a ReviewID alone is insufficient for this workflow.
func (r *Runner) checkCodeDelivery(d taskapi.Delivery, proof *codeDeliveryProof) error {
	if r.host.Code == nil || r.host.Code.Reviews == nil {
		return codeapi.ErrUnsupported
	}
	if pending := r.record.pendingReviewID(); pending != "" {
		return reviewUnknown(pending, codeapi.ErrOutcomeUnknown)
	}
	current := r.record.currentCodeReview()
	if r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || current == nil || d.PublicationID == "" || d.ReviewSnapshot == nil || !d.ReviewSnapshot.SameVersion(*current) || !d.ReviewSnapshot.ObservedAt.Equal(current.ObservedAt) || d.ReviewID != current.Review.NativeID || d.Commit != current.Head.ID || !r.preparationMatches(r.record.CodePreparation) || r.record.CodePreparation.Receipt == nil || d.Branch != r.record.CodePreparation.Request.Branch.Name {
		return rejected(codeapi.ErrConflict, "review_binding_required", "delivery.review_snapshot", "Publish the exact task branch and create/update its managed Review, then use saved publication_id, review_request_id and the actual checked commit in delivery. Historical complete inputs must retain the exact saved review_snapshot and original baseline. Read collaboration delivery --help.", "")
	}
	review := r.record.currentCodeReviewRecord()
	if review == nil || review.Input.PublicationID != d.PublicationID || !r.reviewMatches(*review) {
		return codeapi.ErrConflict
	}
	publication := r.record.currentCodePublication()
	if publication == nil || publication.Request.RequestID != d.PublicationID || publication.Receipt.Head.Version != current.Head {
		return codeapi.ErrConflict
	}

	if proof != nil && (proof.Control != r.record.ControlRevision || !proof.Snapshot.SameCandidate(*current) || !r.validReview(proof.Snapshot, current.Head)) {
		return codeapi.ErrConflict
	}
	return nil
}

// Caller holds neither mu nor controlMu and does not reserve the I/O slot.
// This read-only inspection reserves/releases that slot itself. Its proof is
// bound to the observed candidate and control generation, not write permission;
// saveDeliveryRevision rechecks it after acquiring the local commit locks.
func (r *Runner) inspectCodeDelivery(ctx context.Context, d taskapi.Delivery) (*codeDeliveryProof, error) {
	r.mu.Lock()
	if err := r.technicalSafety(""); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if err := r.checkCodeDelivery(d, nil); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if !r.active() || !r.codeAllowed() || r.preparationDone != nil {
		r.mu.Unlock()
		return nil, codeapi.ErrConflict
	}
	control := r.record.ControlRevision
	current := *r.record.currentCodeReview()
	branch := r.record.CodePreparation.Request.Branch
	use, cancel := context.WithTimeout(ctx, 45*time.Second)
	stop := context.AfterFunc(r.ctx, cancel)
	done := make(chan struct{})
	r.preparationCancel, r.preparationDone = cancel, done
	r.mu.Unlock()
	defer func() {
		cancel()
		stop()
		r.mu.Lock()
		r.preparationCancel, r.preparationDone = nil, nil
		close(done)
		r.mu.Unlock()
	}()
	if r.host.CheckTechnical != nil {
		if err := r.host.CheckTechnical(); err != nil {
			return nil, err
		}
	}
	if _, ok := ctx.Value(deliveryStepKey{}).(deliveryStep); ok {
		if err := r.checkSubmissionWorkspace(use); err != nil {
			return nil, err
		}
	}
	observed, err := r.readPublishedReview(use, current.Review, codeapi.BranchHead{Branch: branch, Version: current.Head}, codeapi.ErrConflict, codeapi.ErrConflict)
	if err != nil {
		return nil, err
	}
	if !observed.Snapshot.SameCandidate(current) || !r.validReview(observed.Snapshot, current.Head) {
		return nil, codeapi.ErrConflict
	}
	facts, err := r.facts.ReadScope(use, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if err != nil {
		return nil, err
	}
	task, err := r.codeScopeCheck(facts)
	if err != nil {
		return nil, err
	}
	if err = r.checkCodeDependencies(task); err != nil {
		return nil, err
	}
	grant, err := r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.Snapshot().Claim})
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err = r.acceptAuthority(grant); err != nil {
		return nil, err
	}
	proof := &codeDeliveryProof{Control: control, Snapshot: observed.Snapshot}
	if use.Err() != nil || !r.active() || r.record.ControlRevision != control {
		return nil, codeapi.ErrConflict
	}
	if err = r.checkCodeDelivery(d, proof); err != nil {
		return nil, err
	}
	return proof, nil
}

// Keep source drift distinct from a changed Review. Adapters with a shared
// account may prove both tips in one read. Others still check the source first.
func (r *Runner) readPublishedReview(ctx context.Context, ref codeapi.ReviewRef, expected codeapi.BranchHead, stale, changed error) (codeapi.ReviewObservation, error) {
	c := r.host.Code
	check := func(remote codeapi.BranchObservation) error {
		if !freshCode(remote.ObservedAt) {
			return stale
		}
		if remote.Head.Branch != expected.Branch {
			return codeapi.ErrConflict
		}
		if remote.Head.Version != expected.Version {
			return changed
		}
		return nil
	}
	use := codetiming.Purpose(ctx, "candidate")
	if reader, ok := c.Reviews.(codeapi.CandidateReader); ok && c.Bindings.Repository.Access == c.Bindings.Review.Access && c.Bindings.Repository.Repository == c.Bindings.Review.Repository {
		pair, err := reader.ReadCandidate(use, ref, expected.Branch)
		if err == nil {
			return pair.Review, check(pair.Source)
		}
		if err != codeapi.ErrUnsupported {
			return codeapi.ReviewObservation{}, err
		}
	}
	remote, err := c.Repository.ReadBranch(ctx, expected.Branch)
	if err == nil {
		err = check(remote)
	}
	if err != nil {
		return codeapi.ReviewObservation{}, err
	}
	return c.Reviews.Read(use, ref)
}
