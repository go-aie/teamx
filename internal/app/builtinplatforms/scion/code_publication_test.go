package scion

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

type nativePublication struct {
	*scionPreparationFixture
	q                 codeapi.PublishRequest
	base, local       string
	pending           bool
	lost              bool
	publicationWrites int
	status            map[string]any
}

func nativePublicationFixture(t *testing.T) *nativePublication {
	t.Helper()
	f := nativePreparationFixture(t)
	if _, err := f.a.Prepare(t.Context(), f.q); err != nil {
		t.Fatal(err)
	}
	n := &nativePublication{scionPreparationFixture: f, base: f.q.Base.ID, local: "c1" + strings.Repeat("c", 64), pending: true}
	n.q = codeapi.PublishRequest{RequestID: "original-publication", Directory: f.q.Directory, Branch: f.q.Branch, ExpectedHead: codeapi.VersionRef{Repository: f.q.Branch.Repository, ID: n.local}}
	n.status = map[string]any{"schema": "scion.cli.land-status/v1", "repo": f.a.binding.Repository.RepositoryID, "request_id": n.q.RequestID, "state": "unknown"}
	f.a.run = n.run
	n.state()
	return n
}
func (n *nativePublication) state() {
	var head any
	if n.pending {
		head = n.local
	}
	n.write("state.json", map[string]any{"format": 1, "endpoint": n.a.binding.Repository.Instance, "repo": n.a.binding.Repository.RepositoryID, "ref": n.ref, "base": n.base, "head": head, "stack": []string{}, "sparse": nil, "conflict": nil, "detached": false})
}
func (n *nativePublication) run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if len(args) < 4 {
		n.t.Fatal(args)
	}
	switch args[3] {
	case "status":
		var pending any
		count := 0
		added := []string{}
		if n.pending {
			pending = n.local
			count = 1
		}
		if n.dirty {
			added = []string{"keep.txt"}
		}
		return json.Marshal(map[string]any{"schema": "scion.cli.status/v1", "base": n.base, "pending": pending, "ahead": count, "added": added, "modified": []string{}, "deleted": []string{}, "conflicted": []string{}})
	case "rev-parse":
		if args[4] == "HEAD" {
			return json.Marshal(map[string]any{"schema": "scion.cli.rev-parse/v1", "id": n.local})
		}
	case "land":
		if len(args) == 6 && args[4] == "--status" {
			if args[5] != n.q.RequestID || dir != "" {
				n.t.Fatal("unbound status", dir, args)
			}
			return json.Marshal(n.status)
		}
		if len(args) != 7 || args[4] != "--fast-forward-only" || args[5] != "--request-id" || args[6] != n.q.RequestID || dir != n.q.Directory {
			n.t.Fatal("unsafe publication argv", dir, args)
		}
		n.publicationWrites++
		n.branches[n.ref] = n.local
		n.base = n.local
		n.pending = false
		n.state()
		n.status["state"], n.status["tip"], n.status["version"], n.status["rebased"] = "landed", n.local, 2, false
		if n.lost {
			return nil, context.DeadlineExceeded
		}
		return json.Marshal(map[string]any{"schema": "scion.cli.land/v1", "ref": n.ref, "tip": n.local, "request_id": n.q.RequestID})
	}
	return n.scionPreparationFixture.run(ctx, dir, args...)
}
func TestScionCodePublicationCommittedHeadAndReadonlyRecovery(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "lost-response"}[lost], func(t *testing.T) {
			n := nativePublicationFixture(t)
			n.lost = lost
			p, err := n.a.Publish(t.Context(), n.q)
			if lost {
				var op *codeapi.OperationError
				if !errors.As(err, &op) || op.Reason != "timeout" || op.Stage != "publication_land" || !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal(err)
				}
				p, err = n.a.InspectPublication(t.Context(), n.q)
			}
			if err != nil || p.Head.Branch != n.q.Branch || p.Head.Version != n.q.ExpectedHead || p.RequestID != n.q.RequestID || n.publicationWrites != 1 {
				t.Fatal(p, err)
			}
			if _, err = n.a.Publish(t.Context(), n.q); err == nil || n.publicationWrites != 1 {
				t.Fatal("replayed native land", err)
			}
			if _, err = n.a.InspectPublication(t.Context(), n.q); err != nil || n.publicationWrites != 1 {
				t.Fatal(err)
			}
			info, err := os.Stat(publicationPath(n.q))
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("private intent permissions", err)
			}
		})
	}
}
func TestScionCodePublicationPrewritePreservesCopy(t *testing.T) {
	for _, mode := range []string{"dirty", "wrong-head", "short-id", "branch-as-version", "tag-as-version", "wrong-branch", "wrong-repository", "sparse", "conflict", "metadata-symlink"} {
		t.Run(mode, func(t *testing.T) {
			n := nativePublicationFixture(t)
			switch mode {
			case "dirty":
				n.dirty = true
			case "wrong-head":
				n.q.ExpectedHead.ID = n.base
			case "short-id":
				n.q.ExpectedHead.ID = n.local[:12]
			case "branch-as-version":
				n.q.ExpectedHead.ID = n.q.Branch.Name
			case "tag-as-version":
				n.q.ExpectedHead.ID = "v1.0"
			case "wrong-branch":
				n.q.Branch.Name = "main"
			case "wrong-repository":
				n.q.ExpectedHead.Repository.RepositoryID = "other"
			case "sparse":
				n.write("state.json", map[string]any{"format": 1, "endpoint": n.a.binding.Repository.Instance, "repo": n.a.binding.Repository.RepositoryID, "ref": n.ref, "base": n.base, "head": n.local, "sparse": []string{"src"}})
			case "conflict":
				n.write("state.json", map[string]any{"format": 1, "endpoint": n.a.binding.Repository.Instance, "repo": n.a.binding.Repository.RepositoryID, "ref": n.ref, "base": n.base, "head": n.local, "conflict": map[string]any{"path": "keep"}})
			case "metadata-symlink":
				if err := os.Symlink(t.TempDir(), n.q.Directory+"/.scion/elsewhere"); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(n.q.Directory + "/.scion/state.json")
			if _, err := n.a.Publish(t.Context(), n.q); !errors.Is(err, codeapi.ErrNotApplied) || n.publicationWrites != 0 {
				t.Fatal("prewrite refusal", err)
			}
			after, _ := os.ReadFile(n.q.Directory + "/.scion/state.json")
			if string(before) != string(after) {
				t.Fatal("changed obstructing copy")
			}
		})
	}
}
func TestScionCodePublicationUnknownAndIdentityNeverRepublish(t *testing.T) {
	for _, mode := range []string{"unknown", "queued", "verifying", "rejected", "wrong-request", "wrong-repo", "missing-marker", "wrong-tip", "missing-rebased", "rewritten", "remote-drift", "new-request", "new-preparation"} {
		t.Run(mode, func(t *testing.T) {
			n := nativePublicationFixture(t)
			if _, err := n.a.Publish(t.Context(), n.q); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "unknown", "queued", "verifying", "rejected":
				n.status["state"] = mode
			case "wrong-request":
				n.status["request_id"] = "other"
			case "wrong-repo":
				n.status["repo"] = "other"
			case "missing-marker":
				if err := os.Remove(publicationPath(n.q)); err != nil {
					t.Fatal(err)
				}
			case "wrong-tip":
				n.status["tip"] = n.scionPreparationFixture.q.Base.ID
			case "missing-rebased":
				delete(n.status, "rebased")
			case "rewritten":
				n.status["rebased"] = true
			case "remote-drift":
				n.branches[n.ref] = n.scionPreparationFixture.q.Base.ID
			case "new-request":
				n.q.RequestID = "replacement"
			case "new-preparation":
				n.scionPreparationFixture.q.RequestID = "replacement"
				n.write("teamx-preparation.json", preparationMarker{Version: 1, Binding: n.a.binding, Request: n.scionPreparationFixture.q})
			}
			if _, err := n.a.InspectPublication(t.Context(), n.q); err == nil || n.publicationWrites != 1 {
				t.Fatal("adopted unknown or different intent", err)
			}
		})
	}
}

func TestScionPublicationChecksOnlyDistinctAncestryWithinEachInspection(t *testing.T) {
	for _, mode := range []string{"same", "remote-moved", "workspace-moved"} {
		t.Run(mode, func(t *testing.T) {
			n := nativePublicationFixture(t)
			base := n.base
			other := "c1" + strings.Repeat("e", 64)
			var calls int
			n.a.run = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
				if args[3] == "merge-base" {
					calls++
					if args[5] != base {
						return []byte(`{"schema":"scion.cli.merge-base/v1","bases":[]}`), nil
					}
				}
				return n.run(ctx, dir, args...)
			}
			if mode == "remote-moved" {
				n.branches[n.ref] = other
			}
			_, err := n.a.Publish(t.Context(), n.q)
			if mode == "remote-moved" {
				if !errors.Is(err, codeapi.ErrNotApplied) || n.publicationWrites != 0 || calls != 2 {
					t.Fatal(err, n.publicationWrites, calls)
				}
				return
			}
			if err != nil || calls != 2 || n.publicationWrites != 1 {
				t.Fatal(err, calls, n.publicationWrites)
			}
			if mode == "workspace-moved" {
				n.local, n.pending = other, true
				n.state()
				if _, err := n.a.InspectPublication(t.Context(), n.q); !errors.Is(err, codeapi.ErrConflict) || calls != 4 || n.publicationWrites != 1 {
					t.Fatal(err, calls, n.publicationWrites)
				}
			}
		})
	}
}
