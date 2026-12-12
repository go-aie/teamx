package collaboration

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

type slowSubmissionProof struct {
	codeapi.Repository
	reads atomic.Int32
}

func (s *slowSubmissionProof) InspectWorkspace(ctx context.Context, q codeapi.PrepareRequest) (codeapi.VersionObservation, error) {
	return s.Repository.(codeapi.WorkspaceInspector).InspectWorkspace(ctx, q)
}

func (s *slowSubmissionProof) ReadBranch(ctx context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	s.reads.Add(1)
	timer := time.NewTimer(6 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return codeapi.BranchObservation{}, ctx.Err()
	case <-timer.C:
		return s.Repository.ReadBranch(ctx, q)
	}
}

func TestCodeAdvanceDeliveryProofHasCompleteWindow(t *testing.T) {
	h, reviews, git, input := submissionFixture(t)
	submitFixture(t, h, "original-delivery", input)
	advanceSubmission(t, h) // Original publication.
	advanceSubmission(t, h) // Original Review.
	before := h.r.Snapshot()
	probe := &slowSubmissionProof{Repository: h.r.host.Code.Repository}
	h.r.host.Code.Repository = probe
	// The next dispatch must yield before starting an expensive proof when its
	// remaining window is insufficient, retaining the exact original operation.
	short, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := h.r.AdvanceCode(short); err != nil {
		t.Fatal("delivery proof did not defer for a complete window", err)
	}
	if probe.reads.Load() != 0 || h.r.Snapshot().Revision != before.Revision {
		t.Fatal("insufficient budget started the proof or changed the original intent")
	}
	// A read longer than the observation budget must still finish on the next
	// dispatch. Publishing and creating the Review must each remain single writes.
	advanceSubmission(t, h)
	after := h.r.Snapshot()
	if after.DeliveryID != "original-delivery" || after.Delivery == nil || after.Delivery.Commit != input.Commit || after.HasActiveDeliverySubmission() {
		t.Fatal("original delivery did not complete", after.View())
	}
	if probe.reads.Load() != 1 || git.published.Load() != 1 || reviews.creates.Load() != 1 || reviews.updates.Load() != 0 {
		t.Fatal("proof retry repeated native writes", probe.reads.Load(), git.published.Load(), reviews.creates.Load(), reviews.updates.Load())
	}
	if after.DeliverySubmissions[0].PublicationID != before.DeliverySubmissions[0].PublicationID || after.DeliverySubmissions[0].ReviewRequestID != before.DeliverySubmissions[0].ReviewRequestID {
		t.Fatal("proof deferred by replacing the original child operations")
	}
}
