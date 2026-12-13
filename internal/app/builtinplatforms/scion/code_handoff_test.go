package scion

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// Exercise the existing partial adapters with shared native branch facts and
// their actual receipts. This is a component handoff, not Hub acceptance or
// permission to construct a complete managed workflow.
func TestScionCodePreparationPublicationReviewHandoff(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "lost-responses"}[lost], func(t *testing.T) {
			n := nativePublicationFixture(t) // Creates and prepares the original copy.
			n.lost = lost
			repository := n.a
			publish := func() codeapi.Publication {
				t.Helper()
				p, err := repository.Publish(t.Context(), n.q)
				if lost {
					if !errors.Is(err, codeapi.ErrOutcomeUnknown) {
						t.Fatal(err)
					}
					// Recreate the call-scoped adapter; recovery must rely on the
					// saved intent and native observations, not receiver state.
					repository = &scionPreparation{binding: n.a.binding, run: n.run}
					p, err = repository.InspectPublication(t.Context(), n.q)
				}
				if err != nil || p.Head.Version != n.q.ExpectedHead || p.Head.Branch != n.q.Branch {
					t.Fatal(p, err)
				}
				return p
			}
			publication := publish()
			f := newNativeReviewFixture(t)
			f.head = publication.Head.Version.ID
			f.q.Publication = publication
			f.lost = lost
			original := f.a.execute
			f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
				if len(args) > 3 && args[3] == "branch" {
					// Review reads the same remote pointers that publication
					// changed, rather than a separately fabricated publication.
					return n.run(ctx, "", args...)
				}
				return original(ctx, args...)
			}
			reviews := f.a
			writeReview := func(update bool) codeapi.ReviewSnapshot {
				t.Helper()
				var s codeapi.ReviewSnapshot
				var err error
				if update {
					s, err = reviews.Update(t.Context(), f.q)
				} else {
					s, err = reviews.Create(t.Context(), f.q)
				}
				if lost && update {
					if !errors.Is(err, codeapi.ErrOutcomeUnknown) {
						t.Fatal(err)
					}
					reviews = &scionReviews{binding: f.a.binding, execute: f.a.execute, fence: f.a.fence}
					s, err = reviews.InspectWrite(t.Context(), f.q)
				}
				if err != nil || s.Head != f.q.Publication.Head.Version || s.Target.Branch != f.q.Target || s.Target.Version != n.scionPreparationFixture.q.Base {
					t.Fatal(s, err)
				}
				return s
			}
			first := writeReview(false)
			// A later local commit publishes on the same prepared branch, and
			// the next Review revision consumes the new publication receipt.
			n.q.RequestID = "second-publication"
			n.local = "c1" + strings.Repeat("d", 64)
			n.q.ExpectedHead.ID = n.local
			n.pending = true
			n.status = map[string]any{"schema": "scion.cli.land-status/v1", "repo": n.a.binding.Repository.RepositoryID, "request_id": n.q.RequestID, "state": "unknown"}
			n.state()
			f.q.Publication = publish()
			f.q.RequestID, f.q.Existing = "original-update", &first
			second := writeReview(true)
			if second.Review != first.Review || second.Token == first.Token || second.Head == first.Head || n.writes != 1 || n.publicationWrites != 2 || f.writes != 2 {
				t.Fatal("handoff replaced the branch/Review or replayed a write", first, second)
			}
			observation, err := reviews.Read(t.Context(), second.Review)
			if err != nil || !observation.Snapshot.SameVersion(second) || observation.MergeAllowed || observation.BlockReason != string(codeapi.MissingTargetProtection) {
				t.Fatal(observation, err)
			}
			if _, err := reviews.Merge(t.Context(), codeapi.MergeRequest{RequestID: "unavailable-merge", Expected: second, Strategy: codeapi.MergeCommit}); !errors.Is(err, codeapi.ErrUnsupported) {
				t.Fatal("partial handoff enabled native merge", err)
			}
		})
	}
}
