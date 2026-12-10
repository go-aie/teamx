package collaboration

import (
	"context"
	"strconv"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// P4.1 joins the existing real-Git fixtures into one durable workflow. Task,
// repository and review identities are independent; the task source has no
// native submission. Neither this fixture nor its services enter the catalog.
func TestCodeWorkflowIndependentGitContract(t *testing.T) {
	t.Setenv("TEAMX_SCN_BIN", "/nonexistent/p41/scn")
	t.Setenv("SCION_CREDENTIALS_FILE", "/nonexistent/p41/credentials")
	h, reviews, _ := mergeFixture(t)
	h.r.host.Code.Closure.SafeTaskCompletion = true
	initial := h.r.Snapshot()
	bindings := h.r.definition.CodePolicy.Bindings
	if bindings.Task.Scope == bindings.Repository.Repository.RepositoryID || bindings.Review.Scope == bindings.Task.Scope || bindings.Review.Provider == bindings.Task.Provider || !initial.ExpiresAt.IsZero() {
		t.Fatal("fixture coupled independent sources or invented a native lease")
	}
	if _, err := strconv.ParseUint(initial.Delivery.ReviewSnapshot.Token, 10, 64); err == nil {
		t.Fatal("review token must be opaque")
	}
	// The same original author edits after formal handoff. A new published head
	// updates the original Review and invalidates every old conclusion.
	if err := h.r.RequestChanges(t.Context(), "contract-rework", codeReviewer(h), initial.Revision, TechnicalInput{DeliveryID: initial.DeliveryID, AcceptanceID: "accepted", Kind: "rework", Summary: "Add two.txt and independently verify the revised tree"}); err != nil {
		t.Fatal(err)
	}
	in := reviewPublish(t, h, "two")
	reviews.reviewService.lost = true
	if err := h.r.Review(t.Context(), "contract-review-update", h.r.Worker(), h.r.Snapshot().Revision, in); err == nil {
		t.Fatal("lost update response reported success")
	}
	// Restart at a cross-step boundary and inspect the original update only.
	completionRestart(t, h)
	if err := h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if reviews.creates.Load() != 1 || reviews.updates.Load() != 1 || reviews.inspects.Load() == 0 {
		t.Fatal("review recovery repeated a write")
	}
	if err := h.r.Control(t.Context(), "contract-continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	if err := h.r.DeliverRevision(t.Context(), "contract-delivery", "agent:worker/original-membership", h.r.Snapshot().Revision, initial.DeliveryID, reviewDelivery(h)); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Finish(t.Context(), "contract-stale-submit", codeReviewer(h), taskapi.Submit, "contract-delivery", "ready"); err == nil {
		t.Fatal("stale author conclusion survived rework")
	}
	acceptCodeFixture(t, h, "contract-ready", "ready_for_review")
	submitCodeFixture(t, h, "contract-submit", "contract-ready")
	acceptCodeFixture(t, h, "contract-accepted", "accepted")
	reworked := h.r.Snapshot()
	if reworked.Assignment != initial.Assignment || reworked.Baseline != initial.Baseline || reworked.Delivery.ReviewSnapshot.Review != initial.Delivery.ReviewSnapshot.Review || h.a.acquired.Load() != 1 {
		t.Fatal("rework replaced original responsibility, baseline or review")
	}
	// Actual Git merge on an independent clone; a lost response cannot lead to
	// replay. Recovery retains pause and the exact original merge/result.
	reviews.lost = true
	merge := MergeInput{DeliveryID: reworked.DeliveryID, AcceptanceID: "contract-accepted"}
	if err := h.r.Merge(t.Context(), "contract-merge", codeReviewer(h), reworked.Revision, merge); err == nil {
		t.Fatal("lost merge response reported success")
	}
	completionRestart(t, h)
	if err := h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if !e.Paused || e.appliedMerge() == nil || e.BusinessCompleted() || reviews.writes.Load() != 1 || reviews.reads.Load() == 0 {
		t.Fatal("merge recovery replayed or declared completion", e.View())
	}
	if err := h.r.Control(t.Context(), "contract-result-continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	a := &completionAuthority{Authority: h.r.host.Code.Authority, h: h}
	h.r.host.Code.Authority = a
	h.r.host.Code.Closure.SafeTaskCompletion = true
	h.r.facts = &completionFacts{h.f, a}
	acceptResult(t, h) // Independent clone of the exact actual merge result.
	if err := finishResult(h); err != nil {
		t.Fatal(err)
	}
	completionRestart(t, h)
	if err := h.r.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	e = h.r.Snapshot()
	if !e.BusinessCompleted() || !e.LocalSettled || !e.CanArchive() || a.writes.Load() != 1 || reviews.writes.Load() != 1 || h.a.acquired.Load() != 1 {
		t.Fatal("durable completion replayed or did not settle", e.View())
	}
	result := e.CodeMerges[0].Receipt.Result
	if result == nil || reviews.git.git("rev-parse", "origin/main") != result.ID || reviews.git.git("show", result.ID+":two.txt") != "two" || result.ID == e.Delivery.Commit || e.CodeMerges[0].State != codeapi.MergeApplied {
		t.Fatal("real remote did not contain the revised merge result")
	}
}
