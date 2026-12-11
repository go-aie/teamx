package collaboration

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func deliveryReferences(h *preparationHarness, reviewID string) DeliveryReferences {
	d := reviewDelivery(h)
	return DeliveryReferences{PublicationID: d.PublicationID, ReviewRequestID: reviewID, Commit: d.Commit,
		Changes: d.Changes, VerificationRefs: d.VerificationRefs, Unverified: []string{"Actual pending check"}, Notes: []string{"Actual author note"}}
}

func TestCodePublishCommitOriginalIntentAndUnknown(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "published", true: "unknown"}[lost], func(t *testing.T) {
			h, g, in := publicationFixture(t)
			g.lost.Store(lost)
			revision := h.r.Snapshot().Revision
			err := h.r.PublishCommit(t.Context(), "original", h.r.Worker(), revision, in.ExpectedHead.ID)
			if lost != errors.Is(err, codeapi.ErrOutcomeUnknown) || !lost && err != nil {
				t.Fatal(err)
			}
			for range 2 {
				err = h.r.Publish(t.Context(), "original", h.r.Worker(), revision, in)
				if lost != errors.Is(err, codeapi.ErrOutcomeUnknown) || !lost && err != nil {
					t.Fatal(err)
				}
				err = h.r.PublishCommit(t.Context(), "original", h.r.Worker(), revision, in.ExpectedHead.ID)
				if lost != errors.Is(err, codeapi.ErrOutcomeUnknown) || !lost && err != nil {
					t.Fatal(err)
				}
			}
			if g.publications.Load() != 1 {
				t.Fatal("retry published again")
			}
			if err = h.r.PublishCommit(t.Context(), "original", h.r.Worker(), revision+1, in.ExpectedHead.ID); !errors.Is(err, codeapi.ErrConflict) {
				t.Fatal("revision changed", err)
			}
			if err = h.r.PublishCommit(t.Context(), "original", h.r.Worker(), revision, h.g.base); !errors.Is(err, codeapi.ErrConflict) {
				t.Fatal("commit changed", err)
			}
			other := h.r.Worker()
			other.MembershipID = "replacement"
			if err = h.r.PublishCommit(t.Context(), "original", other, revision, in.ExpectedHead.ID); !errors.Is(err, taskapi.ErrPermissionDenied) {
				t.Fatal("identity changed", err)
			}
			if err = h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
				t.Fatal(err)
			}
			if err = h.r.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err = h.r.PublishCommit(t.Context(), "original", h.r.Worker(), revision, in.ExpectedHead.ID); err != nil || g.publications.Load() != 1 {
				t.Fatal("recovery replay", err)
			}
		})
	}
}

func TestCodeDeliveryReferencesLegacyReceiptAndDependencies(t *testing.T) {
	h := preparationFixture(t)
	dep := h.r.definition.Root
	dep.NativeID = "completed-dependency"
	h.r.definition.Tasks = append(h.r.definition.Tasks, dep)
	h.f.d = h.r.definition
	h.f.relations = []taskapi.Relation{{Kind: "blocked_by", Target: &dep, State: taskapi.Completed}}
	version := taskapi.DependencyVersion{Task: dep, Commit: "actual-author-version"}
	h.r.record.Dependencies = []taskapi.DependencyVersion{version}
	reviews := &reviewService{binding: h.r.host.Code.Bindings.Review}
	h.r.host.Code.Repository = &reviewGit{preparationGit: h.g}
	h.r.host.Code.Reviews = reviews
	h.r.host.Code.Dependencies = []CodeDependency{{Delivery: version, Result: codeapi.VersionRef{Repository: h.g.ref, ID: h.g.base}, Review: codeapi.ReviewRef{Provider: reviews.binding.Provider, Instance: reviews.binding.Instance, Scope: reviews.binding.Scope, Repository: h.g.ref, NativeID: "completed-review"}}}
	if err := h.r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	in := reviewPublish(t, h, "one")
	revision := h.r.Snapshot().Revision
	// A full historical publication can be retried through the short input.
	head := h.r.Snapshot().CodePublications[0].Request.ExpectedHead
	pubRevision := h.r.Snapshot().CodePublications[0].Revision
	if err := h.r.PublishCommit(t.Context(), in.PublicationID, h.r.Worker(), pubRevision, head.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), revision, in); err != nil {
		t.Fatal(err)
	}
	full := reviewDelivery(h)
	full.Dependencies = []taskapi.DependencyVersion{version}
	if err := h.r.DeliverRevision(t.Context(), "legacy-delivery", "author", 0, "", full); err != nil {
		t.Fatal(err)
	}
	q := DeliveryReferences{PublicationID: in.PublicationID, ReviewRequestID: "review-one", Commit: full.Commit, Changes: full.Changes, VerificationRefs: full.VerificationRefs}
	if err := h.r.DeliverReferences(t.Context(), "legacy-delivery", "author", 0, "", q); err != nil {
		t.Fatal("legacy receipt did not normalize", err)
	}
	e := h.r.Snapshot()
	if !reflect.DeepEqual(e.Delivery, &full) {
		t.Fatal("dependency versions lost", e.View())
	}
}

func TestCodeDeliveryReferencesEquivalenceAndOriginalReceipt(t *testing.T) {
	h, _, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
		t.Fatal(err)
	}
	input := deliveryReferences(h, "review-one")
	// Dependencies are recovered from execution, never from the caller. Their
	// scope/merge legality remains checked by the original delivery inspection.
	h.r.mu.Lock()
	expected, err := h.r.deliveryFromReferences("delivery-one", input)
	h.r.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = h.r.DeliverReferences(t.Context(), "delivery-one", "author", 0, "", input); err != nil {
		t.Fatal(err)
	}
	if err = h.r.DeliverRevision(t.Context(), "delivery-one", "author", 0, "", expected); err != nil {
		t.Fatal("complete retry", err)
	}
	before := h.r.Snapshot()
	// Later snapshots and execution state cannot change the saved delivery body.
	h.r.mu.Lock()
	h.r.record.CodeReviews[0].Snapshot.ObservedAt = h.r.record.CodeReviews[0].Snapshot.ObservedAt.Add(1)
	h.r.record.CodeReviews[0].Snapshot.Target.Version.ID = "advanced-target"
	h.r.record.Dependencies = []taskapi.DependencyVersion{{Task: h.r.definition.Root, Commit: "later-dependency"}}
	h.r.record.Phase = "completed"
	h.r.mu.Unlock()
	if err = h.r.DeliverReferences(t.Context(), "delivery-one", "author", 0, "", input); err != nil {
		t.Fatal("receipt depends on current state", err)
	}
	if !reflect.DeepEqual(before.Delivery, h.r.Snapshot().Delivery) {
		t.Fatal("historical body changed")
	}
	for name, change := range map[string]func(*DeliveryReferences){
		"commit":      func(q *DeliveryReferences) { q.Commit = "different" },
		"publication": func(q *DeliveryReferences) { q.PublicationID = "foreign" },
		"review":      func(q *DeliveryReferences) { q.ReviewRequestID = "foreign" },
		"evidence":    func(q *DeliveryReferences) { q.VerificationRefs = []string{"different"} },
		"unverified":  func(q *DeliveryReferences) { q.Unverified = nil },
		"notes":       func(q *DeliveryReferences) { q.Notes = nil },
	} {
		t.Run(name, func(t *testing.T) {
			q := input
			change(&q)
			if err := h.r.DeliverReferences(t.Context(), "delivery-one", "author", 0, "", q); !errors.Is(err, codeapi.ErrConflict) && !errors.Is(err, taskapi.ErrConflict) {
				t.Fatal("changed receipt accepted", err)
			}
		})
	}
	if err = h.r.DeliverReferences(t.Context(), "delivery-one", "author", 1, "", input); err == nil {
		t.Fatal("revision changed")
	}
	if err = h.r.DeliverReferences(t.Context(), "delivery-one", "other", 0, "", input); err == nil {
		t.Fatal("author changed")
	}
	if err = h.r.DeliverReferences(t.Context(), "delivery-one", "author", 0, "other", input); err == nil {
		t.Fatal("supersedes changed")
	}
}

func TestCodeDeliveryReferencesRejectWrongRecordsAndRemoteDrift(t *testing.T) {
	for _, mode := range []string{"missing-review", "foreign-publication", "commit", "old-review", "unknown-review", "retarget", "remote-head", "closed", "pause"} {
		t.Run(mode, func(t *testing.T) {
			h, reviews, g := reviewFixture(t)
			in := reviewPublish(t, h, "one")
			if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
				t.Fatal(err)
			}
			q := deliveryReferences(h, "review-one")
			switch mode {
			case "missing-review":
				q.ReviewRequestID = "native-review-id"
			case "foreign-publication":
				q.PublicationID = "foreign-publication"
			case "commit":
				q.Commit = g.base
			case "old-review", "unknown-review":
				in = reviewPublish(t, h, "two")
				reviews.lost = mode == "unknown-review"
				err := h.r.Review(t.Context(), "review-two", h.r.Worker(), h.r.Snapshot().Revision, in)
				if mode == "old-review" && err != nil || mode == "unknown-review" && !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal(err)
				}
			case "retarget":
				reviews.mu.Lock()
				reviews.current.Target.Branch.Name = "unapproved-target"
				reviews.mu.Unlock()
			case "closed":
				reviews.mu.Lock()
				reviews.current.State = codeapi.ReviewClosed
				reviews.mu.Unlock()
			case "remote-head":
				g.git("push", "--force", "origin", g.base+":refs/heads/"+h.r.Snapshot().CodePreparation.Request.Branch.Name)
			case "pause":
				if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.r.DeliverReferences(t.Context(), "rejected-delivery", "author", 0, "", q); err == nil {
				t.Fatal("invalid references/drift admitted")
			}
			if h.r.Snapshot().Delivery != nil {
				t.Fatal("rejected delivery saved")
			}
		})
	}
}

func TestCodeDeliveryReferencesReworkAndRestart(t *testing.T) {
	h, _, _ := mergeFixture(t)
	h.r.host.Code.Closure.SafeTaskCompletion = true
	initial := h.r.Snapshot()
	// The existing full-delivery workflow and acceptance gates admit rework.
	if err := h.r.RequestChanges(t.Context(), "compact-rework", codeReviewer(h), initial.Revision, TechnicalInput{DeliveryID: initial.DeliveryID, AcceptanceID: "accepted", Kind: "rework", Summary: "Implement two.txt and retest"}); err != nil {
		t.Fatal(err)
	}
	in := reviewPublish(t, h, "two")
	if err := h.r.Review(t.Context(), "review-two", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
		t.Fatal(err)
	}
	q := deliveryReferences(h, "review-two")
	revision := h.r.Snapshot().Revision
	if err := h.r.DeliverReferences(t.Context(), "delivery-two", "author", revision, initial.DeliveryID, q); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if e.View().CurrentAcceptanceID != "" || e.Assignment != initial.Assignment || e.Baseline != initial.Baseline || len(e.DeliveryVersions) != 2 {
		t.Fatal(e.View())
	}
	completionRestart(t, h)
	if err := h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := h.r.DeliverReferences(t.Context(), "delivery-two", "author", revision, initial.DeliveryID, q); err != nil {
		t.Fatal("restart receipt", err)
	}
	old := initial.Delivery
	oldInput := DeliveryReferences{PublicationID: old.PublicationID, ReviewRequestID: "review-one", Commit: old.Commit, Changes: old.Changes, VerificationRefs: old.VerificationRefs, Unverified: old.Unverified, Notes: old.Notes}
	if err := h.r.DeliverReferences(t.Context(), initial.DeliveryID, "", 0, "", oldInput); err != nil || h.r.Snapshot().DeliveryID != "delivery-two" {
		t.Fatal("historical retry selected or replaced the new delivery", err)
	}
	// The persisted contract is still only the original full delivery records.
	raw, err := os.ReadFile(h.journal)
	var persisted Execution
	if err != nil || json.Unmarshal(raw, &persisted) != nil || persisted.Delivery.ReviewSnapshot == nil || persisted.Delivery.Base != initial.Baseline {
		t.Fatal("full persisted receipt lost", err)
	}
}
