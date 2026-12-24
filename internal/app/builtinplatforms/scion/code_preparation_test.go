package scion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type scionPreparationFixture struct {
	t                                          *testing.T
	a                                          *scionPreparation
	q                                          codeapi.PrepareRequest
	head, ref                                  string
	branches                                   map[string]string
	writes                                     int
	lost                                       bool
	dirty, pending, sparse, conflict, detached bool
	contains                                   bool
	truncated                                  bool
}

func nativePreparationFixture(t *testing.T) *scionPreparationFixture {
	t.Helper()
	repo := codeapi.RepositoryRef{Provider: "scion", Instance: "https://scion.invalid", RepositoryID: "code/independent"}
	base := "c1" + strings.Repeat("a", 64)
	dir := t.TempDir()
	if e := os.Mkdir(filepath.Join(dir, ".scion"), 0700); e != nil {
		t.Fatal(e)
	}
	f := &scionPreparationFixture{t: t, head: "c1" + strings.Repeat("b", 64), ref: "main", branches: map[string]string{"main": "c1" + strings.Repeat("b", 64), "epics/one": base}, contains: true}
	f.q = codeapi.PrepareRequest{RequestID: "original-operation", Directory: dir, Branch: codeapi.BranchRef{Repository: repo, Name: "tasks/one"}, Base: codeapi.VersionRef{Repository: repo, ID: base}, Required: []codeapi.VersionRef{{Repository: repo, ID: base}}}
	f.a = &scionPreparation{binding: codeapi.RepositoryBinding{Repository: repo, Kind: "scion", Access: codeapi.AccessRef{SpaceID: "space", PlatformID: "account", PlatformVersion: 1}}, run: f.run}
	f.state()
	f.write("dirstate.json", map[string]any{"format": 1, "files": map[string]any{}})
	return f
}
func (f *scionPreparationFixture) write(name string, v any) {
	f.t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		f.t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(f.q.Directory, ".scion", name), b, 0600); e != nil {
		f.t.Fatal(e)
	}
}
func (f *scionPreparationFixture) state() {
	state := map[string]any{"format": 1, "endpoint": f.a.binding.Repository.Instance, "repo": f.a.binding.Repository.RepositoryID, "ref": f.ref, "base": f.head, "head": nil, "sparse": nil, "stack": []string{}, "conflict": nil, "detached": f.detached}
	if f.sparse {
		state["sparse"] = []string{"src"}
	}
	if f.conflict {
		state["conflict"] = map[string]any{"path": "keep"}
	}
	f.write("state.json", state)
}
func (f *scionPreparationFixture) checkLocalStatus(dir string, args []string) {
	f.t.Helper()
	if dir != f.q.Directory || len(args) != 5 || args[4] != "--no-ahead-behind" {
		f.t.Fatal("expected local workspace status", dir, args)
	}
}

func (f *scionPreparationFixture) run(_ context.Context, dir string, args ...string) ([]byte, error) {
	if len(args) < 4 || args[0] != "--json" || args[1] != "--repo" || args[2] != f.a.binding.Repository.RepositoryID {
		f.t.Fatal("unbound native argv", args)
	}
	var v any
	switch args[3] {
	case "remote":
		v = map[string]any{"schema": "scion.cli.remote/v1", "name": "origin", "endpoint": f.a.binding.Repository.Instance, "repo": f.a.binding.Repository.RepositoryID}
	case "status":
		f.checkLocalStatus(dir, args)
		added := []string{}
		if f.dirty {
			added = []string{"keep.txt"}
		}
		var pending any
		if f.pending {
			pending = "pending-operation"
		}
		v = map[string]any{"schema": "scion.cli.status/v1", "base": f.head, "pending": pending, "ahead": 0, "added": added, "modified": []string{}, "deleted": []string{}, "conflicted": []string{}}
	case "rev-parse":
		id := args[4]
		if id == "HEAD" {
			id = f.head
		}
		v = map[string]any{"schema": "scion.cli.rev-parse/v1", "id": id}
	case "branch":
		branches := []map[string]string{}
		for name, head := range f.branches {
			branches = append(branches, map[string]string{"name": name, "changeset": head})
		}
		v = map[string]any{"schema": "scion.cli.branches/v1", "repo": f.a.binding.Repository.RepositoryID, "branches": branches, "truncated": f.truncated}
	case "merge-base":
		bases := []string{}
		if f.contains {
			bases = []string{args[5]}
		}
		v = map[string]any{"schema": "scion.cli.merge-base/v1", "bases": bases}
	case "switch":
		if dir != f.q.Directory || len(args) != 8 || args[4] != "-c" || args[6] != "--base" {
			f.t.Fatal("unexpected switch", args)
		}
		if _, exists := f.branches[args[5]]; exists {
			return nil, errors.New("exists")
		}
		f.writes++
		f.ref = args[5]
		f.head = args[7]
		f.branches[f.ref] = f.head
		f.state()
		v = map[string]any{"ok": true}
		if f.lost {
			return nil, errors.New("lost response")
		}
	default:
		f.t.Fatal("unexpected native command", args)
	}
	return json.Marshal(v)
}
func TestScionCodePreparationExactAndInspectOnlyRecovery(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{true: "lost-response", false: "success"}[lost], func(t *testing.T) {
			f := nativePreparationFixture(t)
			f.lost = lost
			p, e := f.a.Prepare(context.Background(), f.q)
			if lost {
				if !errors.Is(e, codeapi.ErrOutcomeUnknown) {
					t.Fatal(e)
				}
				p, e = f.a.InspectPreparation(context.Background(), f.q)
			}
			if e != nil || p.Base != f.q.Base || p.Branch != f.q.Branch || f.writes != 1 || f.head != f.q.Base.ID {
				t.Fatal(p, e, f.writes)
			}
			if _, e = f.a.Prepare(context.Background(), f.q); !errors.Is(e, codeapi.ErrConflict) {
				t.Fatal("replayed preparation", e)
			}
			if _, e = f.a.InspectPreparation(context.Background(), f.q); e != nil || f.writes != 1 {
				t.Fatal(e, f.writes)
			}
			info, e := os.Stat(filepath.Join(f.q.Directory, ".scion/teamx-preparation.json"))
			if e != nil || info.Mode().Perm() != 0600 {
				t.Fatal("private intent permissions", e)
			}
		})
	}
}
func TestScionCodePreparationPreservesObstructions(t *testing.T) {
	for _, mode := range []string{"dirty", "pending", "sparse", "conflict", "detached", "uncontained", "existing-branch", "truncated", "wrong-origin", "metadata-symlink"} {
		t.Run(mode, func(t *testing.T) {
			f := nativePreparationFixture(t)
			if e := os.WriteFile(filepath.Join(f.q.Directory, "keep.txt"), []byte("preserve"), 0600); e != nil {
				t.Fatal(e)
			}
			switch mode {
			case "dirty":
				f.dirty = true
			case "pending":
				f.pending = true
			case "sparse":
				f.sparse = true
			case "conflict":
				f.conflict = true
			case "detached":
				f.detached = true
			case "uncontained":
				f.contains = false
			case "existing-branch":
				f.branches[f.q.Branch.Name] = f.q.Base.ID
			case "truncated":
				f.truncated = true
			}
			f.state()
			if mode == "wrong-origin" {
				f.write("state.json", map[string]any{"format": 1, "endpoint": "https://other.invalid", "repo": "code/independent", "ref": "main", "base": f.head})
			}
			if mode == "metadata-symlink" {
				if e := os.Symlink(t.TempDir(), filepath.Join(f.q.Directory, ".scion/external")); e != nil {
					t.Fatal(e)
				}
			}
			if _, e := f.a.Prepare(context.Background(), f.q); e == nil || f.writes != 0 {
				t.Fatal("obstruction allowed write", e, f.writes)
			}
			if b, _ := os.ReadFile(filepath.Join(f.q.Directory, "keep.txt")); string(b) != "preserve" {
				t.Fatal("obstructing data destroyed")
			}
		})
	}
}
func TestScionCodePreparationRejectsUnprovenOrChangedIntent(t *testing.T) {
	f := nativePreparationFixture(t)
	f.ref = f.q.Branch.Name
	f.head = f.q.Base.ID
	f.branches[f.ref] = f.head
	f.state()
	if _, e := f.a.InspectPreparation(context.Background(), f.q); !errors.Is(e, codeapi.ErrOutcomeUnknown) {
		t.Fatal("adopted same-name branch without original intent", e)
	}
	for _, change := range []func(*codeapi.PrepareRequest){func(q *codeapi.PrepareRequest) { q.RequestID = "other" }, func(q *codeapi.PrepareRequest) { q.Base.ID = "c1" + strings.Repeat("b", 64) }, func(q *codeapi.PrepareRequest) { q.Required = nil }, func(q *codeapi.PrepareRequest) { q.Branch.Repository.RepositoryID = "other" }} {
		f := nativePreparationFixture(t)
		if _, e := f.a.Prepare(context.Background(), f.q); e != nil {
			t.Fatal(e)
		}
		q := f.q
		change(&q)
		if _, e := f.a.InspectPreparation(context.Background(), q); e == nil || f.writes != 1 {
			t.Fatal("changed intent adopted", e)
		}
	}
}

func TestScionPreparationReadFailure(t *testing.T) {
	a := scionPreparation{run: func(context.Context, string, ...string) ([]byte, error) { return nil, context.DeadlineExceeded }}
	err := a.read(context.Background(), "", nil, "branch", "ls", "private")
	var op *codeapi.OperationError
	if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &op) || op.Stage != "scion_branch" || op.Reason != "timeout" || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	a.run = func(context.Context, string, ...string) ([]byte, error) { return nil, taskapi.ErrPermissionDenied }
	if err := a.read(t.Context(), "", nil, "branch", "ls"); !errors.Is(err, taskapi.ErrPermissionDenied) || errors.Is(err, codeapi.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestScionPreparationDependencyLimit(t *testing.T) {
	f := nativePreparationFixture(t)
	for i := 1; i <= 32; i++ {
		v := f.q.Base
		v.ID = fmt.Sprintf("c1%064x", i)
		f.q.Required = append(f.q.Required, v)
	}
	if _, err := f.a.Prepare(t.Context(), f.q); !errors.Is(err, codeapi.ErrInvalid) || f.writes != 0 {
		t.Fatal("oversized preparation", err, f.writes)
	}
	if _, err := f.a.Contains(t.Context(), codeapi.ContainmentRequest{Version: f.q.Base, Required: f.q.Required}); !errors.Is(err, codeapi.ErrInvalid) {
		t.Fatal("oversized proof", err)
	}
	f.q.Required = f.q.Required[1:]
	p, err := f.a.Prepare(t.Context(), f.q)
	if err != nil || !slices.Equal(p.Required, f.q.Required) || f.writes != 1 {
		t.Fatal("full preparation", err, f.writes)
	}
}
