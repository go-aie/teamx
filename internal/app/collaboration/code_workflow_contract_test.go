package collaboration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/persistence"
)

type contractAuthority struct {
	taskapi.Authority
	h                       *preparationHarness
	acquired, writes, reads atomic.Int32
}

func (a *contractAuthority) Acquire(ctx context.Context, q taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	a.acquired.Add(1)
	return a.Authority.Acquire(ctx, q)
}

func (a *contractAuthority) Complete(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	a.writes.Add(1)
	var durable Execution
	b, err := os.ReadFile(a.h.journal)
	if err != nil || json.Unmarshal(b, &durable) != nil || durable.CodeCompletion == nil || durable.CodeCompletion.State != "pending" || !durable.FinishReceipts[string(q.RequestID)].NativeStarted {
		a.h.g.t.Error("write before saved finish intent")
	}
	o, err := a.Authority.Complete(ctx, q)
	if err != nil {
		return o, err
	}
	return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
}

func (a *contractAuthority) InspectCompletion(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	a.reads.Add(1)
	return a.Authority.InspectCompletion(ctx, q)
}

func builtinContract(t *testing.T) (*preparationHarness, *mergeReviews, *contractAuthority) {
	t.Helper()
	d, _ := codePolicyFixture()
	s := localtasks.NewStore(t.TempDir(), persistence.NewWriter(persistence.DefaultOperations()))
	owner := localtasks.Owner{Space: "space", RoomIdentity: d.Source, Human: "human"}
	p, err := (localtasks.Plan{Document: localtasks.Document{Title: "Project"}, Tasks: []localtasks.PlanTask{{Key: "work", Document: localtasks.Document{Title: "Work", Body: "Implement and verify"}}}}).Package()
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Apply(owner, "create", localtasks.Change{Operation: "draft"}, p)
	if err != nil {
		t.Fatal(err)
	}
	version := localtasks.Version{Owner: owner, ID: v.ID, Version: v.Version, Digest: v.Digest}
	if err = s.Reserve(version, d.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.Bind(version, d.ID, d.Lead.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	d.Root = version.Root()
	d.Integration = d.Root
	d.Integration.NativeID = p.Tasks[0].ID
	d.Tasks = []taskapi.TaskRef{d.Root, d.Integration}
	b := &d.CodePolicy.Bindings
	b.Task = codeapi.TaskBinding{Provider: d.Root.Provider, Instance: owner.Space, Scope: v.ID, Access: codeapi.AccessRef{SpaceID: owner.Space}}
	g := newPreparationGit(t, b.Repository.Repository)
	assignment := Assignment{ID: "assignment", Task: d.Integration, Worker: identity.MemberIdentity{RoomIdentity: d.Lead.RoomIdentity, AgentID: "worker", MembershipID: "original-membership"}, PrepareID: "prepare-member", Phase: "prepared"}
	h := preparationRunner(t, d, g, filepath.Join(t.TempDir(), "execution.json"), Execution{Version: 1, Assignment: assignment, StartID: "original-start", Phase: "reserved"})
	a := &contractAuthority{h: h, Authority: s.Authority(version, assignment.Task, localtasks.Holder{Assignment: assignment.ID, Worker: assignment.Worker}, b.Review, d.CodePolicy.Target)}
	h.r.facts = s.Facts(version, d.Lead.RoomIdentity)
	h.r.host.Code.Facts = h.r.facts
	h.r.host.Code.Authority = a
	_, service, _ := beginReviewFixture(t, h)
	reviews := attachMerger(t, h, deliverReviewFixture(t, h, service, a))
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	submitCodeFixture(t, h, "handoff", "ready")
	acceptCodeFixture(t, h, "accepted", "accepted")
	return h, reviews, a
}

// P4.1 joins the existing real-Git fixtures into one durable workflow. Task,
// repository and review identities are independent; the task source has no
// native submission. Neither this fixture nor its services enter the catalog.
func TestCodeWorkflowIndependentGitContract(t *testing.T) {
	// Compact inputs are the normal path; the full-input retry assertions below
	// cover historical receipts without repeating the complete Git workflow.
	t.Setenv("TEAMX_SCN_BIN", "/nonexistent/p41/scn")
	t.Setenv("SCION_CREDENTIALS_FILE", "/nonexistent/p41/credentials")
	h, reviews, a := builtinContract(t)
	h.r.host.Code.Closure.SafeTaskCompletion = true
	initial := h.r.Snapshot()
	bindings := h.r.definition.CodePolicy.Bindings
	if bindings.Task.Access != (codeapi.AccessRef{SpaceID: "space"}) || initial.Claim == "" || bindings.Task.Scope == bindings.Repository.Repository.RepositoryID || bindings.Review.Scope == bindings.Task.Scope || bindings.Review.Provider == bindings.Task.Provider || !initial.ExpiresAt.IsZero() {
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
	if err := os.WriteFile(filepath.Join(h.g.dir, "two.txt"), []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	h.g.git("add", "two.txt")
	h.g.git("commit", "-m", "two")
	if err := h.r.PublishCommit(t.Context(), "publish-two", h.r.Worker(), h.r.Snapshot().Revision, h.g.git("rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}
	in := ReviewInput{PublicationID: "publish-two", Title: "Review two", Body: "Actual code and verification"}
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
	delivery := reviewDelivery(h)
	revision := h.r.Snapshot().Revision
	if err := h.r.DeliverReferences(t.Context(), "contract-delivery", "agent:worker/original-membership", revision, initial.DeliveryID, DeliveryReferences{PublicationID: delivery.PublicationID, ReviewRequestID: "contract-review-update", Commit: delivery.Commit, Changes: delivery.Changes, VerificationRefs: delivery.VerificationRefs, Unverified: delivery.Unverified, Notes: delivery.Notes}); err != nil {
		t.Fatal(err)
	}
	// Full historical input must recover the same compact operation after the
	// original response was discarded, without consulting a newer revision.
	if err := h.r.DeliverRevision(t.Context(), "contract-delivery", "agent:worker/original-membership", revision, initial.DeliveryID, delivery); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Finish(t.Context(), "contract-stale-submit", codeReviewer(h), taskapi.Submit, "contract-delivery", "ready"); err == nil {
		t.Fatal("stale author conclusion survived rework")
	}
	accept := func(id string, input AcceptanceInput) {
		t.Helper()
		revision := h.r.Snapshot().Revision
		full := input
		s := *input.Subject
		ref := AcceptanceReference{Stage: s.Stage, Commit: s.Version.ID, MergeRequestID: s.MergeRequestID}
		if s.Stage == codeapi.VerifyAuthor {
			ref.ReviewRequestID = "contract-review-update"
		}
		input.Subject = nil
		input.Checks = append([]AcceptanceCheck(nil), input.Checks...)
		for i := range input.Checks {
			input.Checks[i].Executor = ""
		}
		if err := h.r.AcceptReport(t.Context(), id, codeReviewer(h), revision, input, &ref); err != nil {
			t.Fatal(err)
		}
		if err := h.r.Accept(t.Context(), id, codeReviewer(h), revision, full); err != nil {
			t.Fatal("complete recovery of compact acceptance", err)
		}
	}
	accept("contract-ready", codeAcceptance(h, "ready_for_review"))
	submitCodeFixture(t, h, "contract-submit", "contract-ready")
	accept("contract-accepted", codeAcceptance(h, "accepted"))
	reworked := h.r.Snapshot()
	if reworked.Assignment != initial.Assignment || reworked.Baseline != initial.Baseline || reworked.Delivery.ReviewSnapshot.Review != initial.Delivery.ReviewSnapshot.Review || reworked.Claim != initial.Claim || a.acquired.Load() != 1 {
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

	accept("result-accepted", resultAcceptance(t, h)) // Independent exact-result clone.
	if err := finishResult(h); err == nil {
		t.Fatal("lost completion response reported success")
	}
	completionRestart(t, h)
	if err := h.r.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	e = h.r.Snapshot()
	if !e.BusinessCompleted() || !e.LocalSettled || !e.CanArchive() || a.writes.Load() != 1 || a.reads.Load() == 0 || reviews.writes.Load() != 1 || a.acquired.Load() != 1 {
		t.Fatal("durable completion replayed or did not settle", e.View())
	}
	result := e.CodeMerges[0].Receipt.Result
	if result == nil || reviews.git.git("rev-parse", "origin/main") != result.ID || reviews.git.git("show", result.ID+":two.txt") != "two" || result.ID == e.Delivery.Commit || e.CodeMerges[0].State != codeapi.MergeApplied {
		t.Fatal("real remote did not contain the revised merge result")
	}
}
