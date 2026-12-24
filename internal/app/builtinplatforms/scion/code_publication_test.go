package scion

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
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
		n.checkLocalStatus(dir, args)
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
func TestScionPublicationWorkspaceTimeout(t *testing.T) {
	for _, mode := range []string{"recovered", "persistent", "changed", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			n := nativePublicationFixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads := 0
			n.a.run = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
				if args[3] == "rev-parse" && args[4] == "HEAD" {
					reads++
					if mode == "changed" {
						n.dirty = true
					}
					if mode == "cancelled" {
						cancel()
					}
					if reads == 1 || mode == "persistent" {
						return nil, context.DeadlineExceeded
					}
				}
				return n.run(ctx, dir, args...)
			}
			p, err := n.a.Publish(ctx, n.q)
			if mode == "recovered" {
				if err != nil || p.RequestID != n.q.RequestID || n.publicationWrites != 1 {
					t.Fatal("original publication", p, err, n.publicationWrites)
				}
				return
			}
			want := 1
			if mode == "persistent" {
				want = 2
			}
			if reads != want || !errors.Is(err, codeapi.ErrNotApplied) || n.publicationWrites != 0 || mode == "changed" && !errors.Is(err, codeapi.ErrConflict) {
				t.Fatal("unsafe retry", reads, n.publicationWrites, err)
			}
			if _, err := os.Stat(publicationPath(n.q)); !os.IsNotExist(err) {
				t.Fatal("publication marker before verification", err)
			}
		})
	}
}

func TestScionCodePublicationPrewritePreservesCopy(t *testing.T) {
	for _, mode := range []string{"dirty", "prepared-head", "wrong-head", "short-id", "branch-as-version", "tag-as-version", "wrong-branch", "wrong-repository", "sparse", "conflict", "metadata-symlink"} {
		t.Run(mode, func(t *testing.T) {
			n := nativePublicationFixture(t)
			switch mode {
			case "dirty":
				n.dirty = true
			case "prepared-head":
				n.pending = false
				n.local = n.base
				n.q.ExpectedHead.ID = n.base
				n.state()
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
			_, err := n.a.InspectPublication(t.Context(), n.q)
			if err == nil || n.publicationWrites != 1 {
				t.Fatal("adopted unknown or different intent", err)
			}
			if mode == "unknown" || mode == "queued" || mode == "verifying" {
				var op *codeapi.OperationError
				if !errors.Is(err, codeapi.ErrOutcomeUnknown) || !errors.As(err, &op) || op.Stage != "publication_status" {
					t.Fatal("missing status diagnostic", err)
				}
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

func TestScionCleanCollapsedDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src/sub"), 0700); err != nil {
		t.Fatal(err)
	}
	add := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	add("src/sub/main.py")
	dirty := map[string]string{"src/sub/main.py": "A"}
	if !onlyAdded(dir, "src/", dirty) {
		t.Fatal("tracked addition treated as ignored")
	}
	add("src/sub/.ignored")
	if onlyAdded(dir, "src/", dirty) {
		t.Fatal("ignored input hidden by collapsed directory")
	}
}

func TestScionManagedCommit(t *testing.T) {
	n := nativePublicationFixture(t)
	prep := n.scionPreparationFixture.q
	n.local, n.pending, n.dirty = n.base, false, true
	n.state()
	blob := "b1" + strings.Repeat("a", 64)
	parent := n.base
	author := "worker"
	writes := 0
	timeout := false
	n.a.run = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if timeout && args[3] == "rev-parse" && args[4] == "HEAD" {
			timeout = false
			return nil, context.DeadlineExceeded
		}
		files := []scionDeltaFile{{Path: "keep.txt", Status: "A", NewID: blob, NewMode: "file"}}
		switch args[3] {
		case "clean":
			if strings.Join(args[4:], " ") != "--dry-run -x" {
				t.Fatal("unsafe cleanup", args)
			}
			return []byte(`{"schema":"scion.cli.clean/v1","dry_run":true,"removed":["keep.txt"]}`), nil
		case "diff":
			return json.Marshal(scionDelta{Schema: "scion.cli.diff/v1", From: n.base[:12], To: "working copy", Files: files})
		case "commit":
			if dir != prep.Directory || strings.Join(args[4:], "|") != "-m|fix\n\nAgent: worker\nTeamX-Operation: original|--author|worker <member@teamx.invalid>|--|keep.txt" {
				t.Fatal(args)
			}
			writes++
			n.local, n.pending, n.dirty = n.q.ExpectedHead.ID, true, false
			n.state()
			return nil, context.DeadlineExceeded
		case "show":
			return json.Marshal(map[string]any{"schema": "scion.cli.show/v1", "commit": map[string]any{"id": n.local, "author": author, "email": "member@teamx.invalid", "message": "fix\n\nAgent: worker\nTeamX-Operation: original", "parents": []string{parent}}, "diff": scionDelta{Schema: "scion.cli.diff/v1", From: parent, To: n.local, Files: files}})
		}
		return n.run(ctx, dir, args...)
	}
	delta, err := n.a.Changes(t.Context(), prep)
	if err != nil {
		t.Fatal(err)
	}
	q := codeapi.CommitRequest{Preparation: prep, Changes: delta, ID: "original", Message: "fix", AgentID: "worker", MembershipID: "member"}
	run := n.a.run
	n.a.run = func(context.Context, string, ...string) ([]byte, error) { return nil, taskapi.ErrPermissionDenied }
	if _, err = n.a.Commit(t.Context(), q); !errors.Is(err, codeapi.ErrNotApplied) || !errors.Is(err, taskapi.ErrPermissionDenied) || errors.Is(err, codeapi.ErrConflict) {
		t.Fatal(err)
	}
	n.a.run = run
	blob = "b1" + strings.Repeat("b", 64)
	if _, err = n.a.Commit(t.Context(), q); !errors.Is(err, codeapi.ErrNotApplied) || writes != 0 {
		t.Fatal("changed blob committed", err)
	}
	blob = "b1" + strings.Repeat("a", 64)
	timeout = true
	if id, err := n.a.Commit(t.Context(), q); err != nil || id != n.local || timeout || writes != 1 {
		t.Fatal("lost response", id, err)
	}
	timeout = true
	if _, err := n.a.InspectCommit(t.Context(), q); !errors.Is(err, codeapi.ErrOutcomeUnknown) || !errors.Is(err, context.DeadlineExceeded) || writes != 1 {
		t.Fatal(err, writes)
	}
	if id, err := n.a.InspectCommit(t.Context(), q); err != nil || id != n.local {
		t.Fatal("inspection", id, err)
	}
	for _, change := range []string{"parent", "author", "blob", "operation"} {
		parent, author, blob = n.base, "worker", "b1"+strings.Repeat("a", 64)
		switch change {
		case "parent":
			parent = n.local
		case "author":
			author = "other"
		case "blob":
			blob = "b1" + strings.Repeat("c", 64)
		case "operation":
			q.ID = "another"
		}
		if _, err := n.a.InspectCommit(t.Context(), q); !errors.Is(err, codeapi.ErrOutcomeUnknown) || writes != 1 {
			t.Fatal(change, err, writes)
		}
	}
}
