package scion

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/workspace"
	workspacescion "github.com/go-aie/teamx/internal/workspace/scion"
)

// Preparation and the complete repository contribution share the original
// Workspace Account Call, including credential/program pinning and joins.
func preparationRepository(h platforms.WorkspaceHost, b codeapi.RepositoryBinding) (codeapi.Repository, error) {
	if b.Kind != "scion" || b.Repository.Provider != "scion" || b.Repository.Instance != h.Account.URL || b.Access.PlatformID != h.Account.PlatformID || b.Access.PlatformVersion != h.Account.PlatformVersion || h.Check == nil || h.Run == nil || !validBindingProject(b.Repository.RepositoryID) {
		return nil, codeapi.ErrInvalid
	}
	// Room binds a fresh repository for each account call. Only the managed
	// sandbox pins both executables in the read-only deployment.
	var verified *operationVerification
	if h.Environment.RequireIsolation && h.Environment.ManagedProgram {
		verified = &operationVerification{}
	}
	return &scionPreparation{binding: b, run: func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		return runWorkspace(ctx, h, dir, verified, args...)
	}}, nil
}

type scionPreparation struct {
	binding codeapi.RepositoryBinding
	run     func(context.Context, string, ...string) ([]byte, error)
}
type preparationMarker struct {
	Version int
	Binding codeapi.RepositoryBinding
	Request codeapi.PrepareRequest
}

func (a *scionPreparation) valid(q codeapi.PrepareRequest) bool {
	r := a.binding.Repository
	if q.RequestID == "" || len(q.RequestID) > 4096 || !filepath.IsAbs(q.Directory) || q.Branch.Repository != r || q.Base.Repository != r || !scionCodeID(q.Base.ID) || !validBindingProject(q.Branch.Name) || strings.HasPrefix(q.Branch.Name, "-") || len(q.Required) > 32 {
		return false
	}
	for _, v := range q.Required {
		if v.Repository != r || !scionCodeID(v.ID) {
			return false
		}
	}
	return true
}
func scionCodeID(id string) bool {
	if len(id) != 66 || !strings.HasPrefix(id, "c1") {
		return false
	}
	for _, c := range id[2:] {
		if !(c >= 'a' && c <= 'f' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func (a *scionPreparation) read(ctx context.Context, dir string, v any, args ...string) error {
	startedCall := time.Now()
	b, e := a.run(ctx, dir, append([]string{"--json", "--repo", a.binding.Repository.RepositoryID}, args...)...)
	op := recordScionRead(ctx, args, startedCall, e)
	if e != nil {
		failure := codeExecutionFailure("scion_"+op, e)
		switch {
		case errors.Is(e, context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
			failure.Reason, failure.Cause = "timeout", codeapi.ErrUnavailable
		case errors.Is(e, context.Canceled), errors.Is(ctx.Err(), context.Canceled):
			failure.Reason, failure.Cause = "cancelled", context.Canceled
		}
		return failure
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(b) > 1<<20 || json.Unmarshal(b, v) != nil {
		return codeapi.ErrConflict
	}
	return nil
}
func (a *scionPreparation) check(ctx context.Context, dir string, exact *codeapi.PrepareRequest) error {
	source := workspace.Source{URL: a.binding.Repository.Instance + "/" + a.binding.Repository.RepositoryID}
	if _, e := (workspacescion.Adapter{Source: source}).Check(ctx, dir, false); e != nil {
		return codeapi.ErrConflict
	}
	var remote struct{ Schema, Name, Endpoint, Repo string }
	if e := a.read(ctx, dir, &remote, "remote", "-v"); e != nil {
		return e
	}
	if remote.Schema != "scion.cli.remote/v1" || remote.Name != "origin" || remote.Endpoint != a.binding.Repository.Instance || remote.Repo != a.binding.Repository.RepositoryID {
		return codeapi.ErrConflict
	}
	var status struct {
		Schema                               string
		Base                                 *string
		Pending                              json.RawMessage
		Ahead                                *int
		Added, Modified, Deleted, Conflicted *[]string
	}
	if e := a.read(ctx, dir, &status, "status"); e != nil {
		return e
	}
	if status.Schema != "scion.cli.status/v1" || status.Base == nil || !scionCodeID(*status.Base) || status.Ahead == nil || *status.Ahead != 0 || len(status.Pending) > 0 && string(status.Pending) != "null" || status.Added == nil || status.Modified == nil || status.Deleted == nil || status.Conflicted == nil || len(*status.Added)+len(*status.Modified)+len(*status.Deleted)+len(*status.Conflicted) != 0 {
		return codeapi.ErrConflict
	}
	var state struct {
		Format              int
		Endpoint, Repo, Ref string
		Base                *string
		Detached            bool
		Sparse              json.RawMessage
		Head                json.RawMessage
		Stack               []string
		Conflict            json.RawMessage
	}
	if e := readPreparationJSON(filepath.Join(dir, ".scion/state.json"), &state); e != nil {
		return e
	}
	if state.Format != 1 || state.Endpoint != a.binding.Repository.Instance || state.Repo != a.binding.Repository.RepositoryID || state.Detached || state.Base == nil || *state.Base != *status.Base || len(state.Stack) != 0 || len(state.Sparse) > 0 && string(state.Sparse) != "null" || len(state.Head) > 0 && string(state.Head) != "null" || len(state.Conflict) > 0 && string(state.Conflict) != "null" {
		return codeapi.ErrConflict
	}
	var rev struct{ Schema, ID string }
	if e := a.read(ctx, dir, &rev, "rev-parse", "HEAD"); e != nil {
		return e
	}
	if rev.Schema != "scion.cli.rev-parse/v1" || rev.ID != *status.Base {
		return codeapi.ErrConflict
	}
	if exact != nil && (state.Ref != exact.Branch.Name || rev.ID != exact.Base.ID) {
		return codeapi.ErrConflict
	}
	return nil
}
func readPreparationJSON(path string, v any) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return codeapi.ErrConflict
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, v) != nil {
		return codeapi.ErrConflict
	}
	return nil
}

type nativeBranchList struct {
	Schema, Repo string
	Branches     *[]struct{ Name, Changeset string }
	Truncated    bool
}

func (list nativeBranchList) tips(repo string) (map[string]string, error) {
	if list.Schema != "scion.cli.branches/v1" || list.Repo != repo || list.Branches == nil || list.Truncated {
		return nil, codeapi.ErrConflict
	}
	tips := make(map[string]string, len(*list.Branches))
	for _, b := range *list.Branches {
		if tips[b.Name] != "" || b.Name == "" || !scionCodeID(b.Changeset) {
			return nil, codeapi.ErrConflict
		}
		tips[b.Name] = b.Changeset
	}
	return tips, nil
}
func (a *scionPreparation) branches(ctx context.Context) (map[string]string, error) {
	var list nativeBranchList
	if e := a.read(codetiming.Purpose(ctx, "repository"), "", &list, "branch", "ls"); e != nil {
		return nil, e
	}
	return list.tips(a.binding.Repository.RepositoryID)
}
func (a *scionPreparation) Prepare(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	if !a.valid(q) {
		return codeapi.Preparation{}, codeapi.ErrInvalid
	}
	if e := a.check(ctx, q.Directory, nil); e != nil {
		return codeapi.Preparation{}, e
	}
	branches, e := a.branches(ctx)
	if e != nil {
		return codeapi.Preparation{}, e
	}
	if branches[q.Branch.Name] != "" {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	if _, e = a.InspectVersion(ctx, q.Base); e != nil {
		return codeapi.Preparation{}, e
	}
	contains, e := a.Contains(ctx, codeapi.ContainmentRequest{Version: q.Base, Required: q.Required})
	if e != nil {
		return codeapi.Preparation{}, e
	}
	if !contains.Contains {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	// Exclusive creation precedes the native mutation. An existing marker always
	// requires the original inspection path, never a second switch or new clone.
	marker := preparationMarker{Version: 1, Binding: a.binding, Request: q}
	b, _ := json.Marshal(marker)
	path := filepath.Join(q.Directory, ".scion/teamx-preparation.json")
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	e = errors.Join(e, f.Close())
	if e != nil {
		return codeapi.Preparation{}, codeapi.ErrOutcomeUnknown
	}
	// Persist the marker's directory entry before a branch can be created.
	d, e := os.Open(filepath.Dir(path))
	if e != nil {
		return codeapi.Preparation{}, codeapi.ErrOutcomeUnknown
	}
	e = errors.Join(d.Sync(), d.Close())
	if e != nil {
		return codeapi.Preparation{}, codeapi.ErrOutcomeUnknown
	}
	if _, e = a.run(ctx, q.Directory, "--json", "--repo", a.binding.Repository.RepositoryID, "switch", "-c", q.Branch.Name, "--base", q.Base.ID); e != nil {
		return codeapi.Preparation{}, codeapi.ErrOutcomeUnknown
	}
	return a.InspectPreparation(ctx, q)
}
func (a *scionPreparation) InspectPreparation(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	if !a.valid(q) {
		return codeapi.Preparation{}, codeapi.ErrInvalid
	}
	// Reuse directory identity/symlink checks before opening the private marker.
	source := workspace.Source{URL: a.binding.Repository.Instance + "/" + a.binding.Repository.RepositoryID}
	if _, e := (workspacescion.Adapter{Source: source}).Check(ctx, q.Directory, false); e != nil {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	var marker preparationMarker
	if e := readPreparationJSON(filepath.Join(q.Directory, ".scion/teamx-preparation.json"), &marker); e != nil {
		return codeapi.Preparation{}, codeapi.ErrOutcomeUnknown
	}
	if marker.Version != 1 || marker.Binding != a.binding || !reflect.DeepEqual(marker.Request, q) {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	if e := a.check(ctx, q.Directory, &q); e != nil {
		return codeapi.Preparation{}, e
	}
	branch, e := a.ReadBranch(ctx, q.Branch)
	if e != nil {
		return codeapi.Preparation{}, e
	}
	if branch.Head.Version != q.Base {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	contains, e := a.Contains(ctx, codeapi.ContainmentRequest{Version: q.Base, Required: q.Required})
	if e != nil {
		return codeapi.Preparation{}, e
	}
	if !contains.Contains {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	return codeapi.Preparation{RequestID: q.RequestID, Branch: q.Branch, Base: q.Base, Required: slices.Clone(q.Required), ObservedAt: time.Now().UTC()}, nil
}
func (a *scionPreparation) ReadBranch(ctx context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	if q.Repository != a.binding.Repository || !validBindingProject(q.Name) {
		return codeapi.BranchObservation{}, codeapi.ErrInvalid
	}
	branches, e := a.branches(ctx)
	if e != nil {
		return codeapi.BranchObservation{}, e
	}
	tip := branches[q.Name]
	if tip == "" {
		return codeapi.BranchObservation{}, codeapi.ErrConflict
	}
	return codeapi.BranchObservation{Head: codeapi.BranchHead{Branch: q, Version: codeapi.VersionRef{Repository: q.Repository, ID: tip}}, ObservedAt: time.Now().UTC()}, nil
}
func (a *scionPreparation) InspectVersion(ctx context.Context, q codeapi.VersionRef) (codeapi.VersionObservation, error) {
	if q.Repository != a.binding.Repository || !scionCodeID(q.ID) {
		return codeapi.VersionObservation{}, codeapi.ErrInvalid
	}
	var rev struct{ Schema, ID string }
	if e := a.read(ctx, "", &rev, "rev-parse", q.ID); e != nil {
		return codeapi.VersionObservation{}, e
	}
	if rev.Schema != "scion.cli.rev-parse/v1" || rev.ID != q.ID {
		return codeapi.VersionObservation{}, codeapi.ErrConflict
	}
	return codeapi.VersionObservation{Version: q, ObservedAt: time.Now().UTC()}, nil
}
func (a *scionPreparation) Contains(ctx context.Context, q codeapi.ContainmentRequest) (codeapi.Containment, error) {
	if q.Version.Repository != a.binding.Repository || !scionCodeID(q.Version.ID) || len(q.Required) > 32 {
		return codeapi.Containment{}, codeapi.ErrInvalid
	}
	for _, v := range q.Required {
		if v.Repository != a.binding.Repository || !scionCodeID(v.ID) {
			return codeapi.Containment{}, codeapi.ErrInvalid
		}
	}
	// Each read has a private Scion invocation. Join every pair inside the
	// account call and evaluate in request order, even on failure.
	const parallelism = 2
	for batch := range slices.Chunk(q.Required, parallelism) {
		if err := ctx.Err(); err != nil {
			return codeapi.Containment{}, err
		}
		var results [parallelism]struct {
			contains bool
			err      error
		}
		var wg sync.WaitGroup
		for i, v := range batch {
			read := func() {
				results[i].contains, results[i].err = a.containsVersion(ctx, q.Version.ID, v.ID)
			}
			if i == len(batch)-1 {
				read()
			} else {
				wg.Go(read)
			}
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return codeapi.Containment{}, err
		}
		for i := range batch {
			if results[i].err != nil {
				return codeapi.Containment{}, results[i].err
			}
			if !results[i].contains {
				return codeapi.Containment{ContainmentRequest: q, ObservedAt: time.Now().UTC()}, nil
			}
		}
	}
	return codeapi.Containment{ContainmentRequest: q, Contains: true, ObservedAt: time.Now().UTC()}, nil
}

func (a *scionPreparation) containsVersion(ctx context.Context, head, required string) (bool, error) {
	var result struct {
		Schema string
		Bases  *[]string
	}
	if err := a.read(ctx, "", &result, "merge-base", head, required); err != nil {
		return false, err
	}
	if result.Schema != "scion.cli.merge-base/v1" || result.Bases == nil {
		return false, codeapi.ErrConflict
	}
	return slices.Contains(*result.Bases, required), nil
}

var _ codeapi.Repository = (*scionPreparation)(nil)

// Classify only known verbs. Arguments may contain credentials or user text.
func recordScionRead(ctx context.Context, args []string, start time.Time, err error) string {
	kind, op := "read", "other"
	switch args[0] {
	case "remote", "status", "rev-parse", "branch", "log", "merge-base", "issue":
		op = args[0]
	case "land":
		kind, op = "verify", "land_status"
	case "review":
		op = "review_show"
		if len(args) > 1 && args[1] == "op-status" {
			kind, op = "verify", "review_status"
		}
	}
	codetiming.Record(ctx, kind, op, start, err)
	return op
}
