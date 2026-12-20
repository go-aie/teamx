package collaboration

import (
	"context"
	"errors"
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
func (r *Runner) inspectCodeDelivery(ctx context.Context, d taskapi.Delivery) (result *codeDeliveryProof, failure error) {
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
	step, managed := ctx.Value(deliveryStepKey{}).(deliveryStep)
	stage := "delivery_authority"
	defer func() {
		cancel()
		stop()
		r.mu.Lock()
		r.preparationCancel, r.preparationDone = nil, nil
		close(done)
		if managed && failure != nil && !errors.Is(failure, context.Canceled) {
			if err := r.failDeliveryProof(step.id, control, stage, failure); err != nil {
				failure = errors.Join(failure, err)
			}
		}
		r.mu.Unlock()
	}()
	if r.host.CheckTechnical != nil {
		if err := r.host.CheckTechnical(); err != nil {
			return nil, err
		}
	}
	if managed {
		stage = "delivery_workspace"
		if err := r.checkSubmissionWorkspace(use); err != nil {
			return nil, err
		}
	}
	stage = "delivery_candidate"
	observed, err := r.deliveryCandidate(use, current, branch)
	if err != nil {
		return nil, err
	}
	stage = "delivery_scope"
	facts, err := r.facts.ReadScope(use, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if err != nil {
		return nil, err
	}
	task, err := r.codeScopeCheck(facts)
	if err != nil {
		return nil, err
	}
	stage = "delivery_dependencies"
	if err = r.checkCodeDependencies(task); err != nil {
		return nil, err
	}
	stage = "delivery_authority"
	grant, err := r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.Snapshot().Claim})
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err = r.acceptAuthority(grant); err != nil {
		return nil, err
	}
	if managed && !r.codeAllowed() {
		return nil, taskapi.ErrOwnershipLost
	}
	proof := &codeDeliveryProof{Control: control, Snapshot: observed}
	if use.Err() != nil {
		return nil, use.Err()
	}
	if !r.active() || r.record.ControlRevision != control {
		return nil, codeapi.ErrConflict
	}
	stage = "delivery_candidate"
	if err = r.checkCodeDelivery(d, proof); err != nil {
		return nil, err
	}
	return proof, nil
}

func (r *Runner) deliveryCandidate(ctx context.Context, current codeapi.ReviewSnapshot, branch codeapi.BranchRef) (codeapi.ReviewSnapshot, error) {
	observed, err := r.readPublishedReview(ctx, current.Review, codeapi.BranchHead{Branch: branch, Version: current.Head}, codeapi.ErrConflict, codeapi.ErrConflict)
	if err == nil && (!observed.Snapshot.SameCandidate(current) || !r.validReview(observed.Snapshot, current.Head)) {
		err = codeapi.ErrConflict
	}
	return observed.Snapshot, err
}

// Keep source drift distinct from a changed Review. Adapters with a shared
// account may prove both tips in one read. Others still check the source first.
func (c *CodeServices) candidateReader() codeapi.CandidateReader {
	if c == nil || c.Bindings.Repository.Access != c.Bindings.Review.Access || c.Bindings.Repository.Repository != c.Bindings.Review.Repository {
		return nil
	}
	reader, _ := c.Reviews.(codeapi.CandidateReader)
	return reader
}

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
	if reader := c.candidateReader(); reader != nil {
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

// DeliveryProofFailure belongs to the original submission after both native
// writes succeeded. A zero RetryAt reserves recovery for explicit inspection.
type DeliveryProofFailure struct {
	Failure  codeapi.Failure `json:"failure"`
	FirstAt  time.Time       `json:"first_at"`
	Attempts int             `json:"attempts"`
	RetryAt  time.Time       `json:"retry_at,omitzero"`
}

const maxDeliveryChecks = 4

func (c DeliveryProofFailure) valid() bool {
	switch c.Failure.Stage {
	case "delivery_workspace", "delivery_candidate", "delivery_scope", "delivery_dependencies", "delivery_authority":
	default:
		return false
	}
	return c.Failure.Reason != "" && !c.FirstAt.IsZero() && c.Attempts > 0 && c.Attempts <= maxDeliveryChecks && (c.RetryAt.IsZero() || c.RetryAt.After(c.FirstAt) && c.Attempts < maxDeliveryChecks && (c.Failure.Reason == "timeout" || c.Failure.Reason == "unavailable"))
}

func (c DeliveryProofFailure) reason() string {
	if accessDenied(c.Failure.Reason) || c.Failure.Reason == "ownership_lost" {
		return "delivery_authority"
	}
	switch c.Failure.Reason {
	case "timeout", "unavailable":
		return "delivery_read_failed"
	}
	return c.Failure.Stage
}

// Caller holds mu while releasing the proof slot. Never replace a concurrent
// control, maintenance failure or another submission's result.
func (r *Runner) failDeliveryProof(id string, control uint64, stage string, err error) error {
	s := r.record.ownedSubmission()
	if s == nil || s.ID != id || !r.active() || r.record.ControlRevision != control || r.record.Error != "" || r.record.submissionView(*s).OperationID != id {
		return nil
	}
	now := time.Now().UTC()
	c := &DeliveryProofFailure{Failure: codeapi.Failure{Stage: stage, Reason: codeFailure(stage, err).Reason}, FirstAt: now, Attempts: 1}
	if prior := s.Proof; prior != nil {
		c.FirstAt = prior.FirstAt
		c.Attempts += prior.Attempts
	}
	if retryableRead(err) && (c.Failure.Reason == "timeout" || c.Failure.Reason == "unavailable") && c.Attempts < maxDeliveryChecks {
		c.RetryAt = now.Add(10 * time.Second << (c.Attempts - 1))
	} else {
		r.record.Phase, r.record.Error = "blocked", "delivery_proof_requires_reconciliation"
	}
	s.Proof = c
	return r.save()
}
