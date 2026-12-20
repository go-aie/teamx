package scion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/workspace"
	workspacescion "github.com/go-aie/teamx/internal/workspace/scion"
)

// A committed pending head/stack is ordinary unpublished code in Scion. It is
// not an unknown managed write. Preserve it, and reject dirty/conflicted copies.
func (a *scionPreparation) InspectWorkspace(ctx context.Context, q codeapi.PrepareRequest) (codeapi.VersionObservation, error) {
	return a.inspectWorkspace(ctx, q, nil)
}

func (a *scionPreparation) inspectWorkspace(ctx context.Context, q codeapi.PrepareRequest, dirty *map[string]string) (codeapi.VersionObservation, error) {
	if !a.valid(q) {
		return codeapi.VersionObservation{}, codeapi.ErrInvalid
	}
	fail := codeapi.VersionObservation{}
	if _, err := (workspacescion.Adapter{Source: workspace.Source{URL: a.binding.Repository.Instance + "/" + a.binding.Repository.RepositoryID}}).Check(ctx, q.Directory, false); err != nil {
		return fail, codeapi.ErrConflict
	}
	var marker preparationMarker
	if err := readPreparationJSON(filepath.Join(q.Directory, ".scion/teamx-preparation.json"), &marker); err != nil {
		return fail, codeapi.ErrConflict
	}
	if marker.Version != 1 || marker.Binding != a.binding || !reflect.DeepEqual(marker.Request, q) {
		return fail, codeapi.ErrConflict
	}
	var remote struct{ Schema, Name, Endpoint, Repo string }
	if err := a.read(ctx, q.Directory, &remote, "remote", "-v"); err != nil {
		return fail, err
	}
	if remote.Schema != "scion.cli.remote/v1" {
		return fail, codeExecutionFailure("scion_remote", taskapi.ErrInvalidResponse)
	}
	if remote.Name != "origin" || remote.Endpoint != a.binding.Repository.Instance || remote.Repo != a.binding.Repository.RepositoryID {
		return fail, codeapi.ErrConflict
	}
	var state struct {
		Format                        int
		Endpoint, Repo, Ref           string
		Base, Head                    *string
		Stack                         []string
		Detached                      bool
		Sparse, Conflict, Merge, Pick json.RawMessage
	}
	if err := readPreparationJSON(filepath.Join(q.Directory, ".scion/state.json"), &state); err != nil {
		return fail, err
	}
	absent := func(b json.RawMessage) bool { return len(b) == 0 || string(b) == "null" }
	if state.Format != 1 || state.Endpoint != a.binding.Repository.Instance || state.Repo != a.binding.Repository.RepositoryID || state.Ref != q.Branch.Name || state.Base == nil || !scionCodeID(*state.Base) || state.Detached || !absent(state.Sparse) || !absent(state.Conflict) || !absent(state.Merge) || !absent(state.Pick) {
		return fail, codeapi.ErrConflict
	}
	var status struct {
		Schema                               string
		Base, Pending                        *string
		Ahead                                *int
		Added, Modified, Deleted, Conflicted *[]string
	}
	if err := a.read(ctx, q.Directory, &status, "status", "--no-ahead-behind"); err != nil {
		return fail, err
	}
	count := len(state.Stack)
	head := *state.Base
	if state.Head != nil {
		if !scionCodeID(*state.Head) {
			return fail, codeapi.ErrConflict
		}
		count++
		head = *state.Head
	}
	for _, id := range state.Stack {
		if !scionCodeID(id) {
			return fail, codeapi.ErrConflict
		}
	}
	if count > 0 && state.Head == nil {
		return fail, codeapi.ErrConflict
	}
	if status.Schema != "scion.cli.status/v1" || status.Base == nil || !scionCodeID(*status.Base) || status.Ahead == nil || status.Added == nil || status.Modified == nil || status.Deleted == nil || status.Conflicted == nil {
		return fail, codeExecutionFailure("scion_status", taskapi.ErrInvalidResponse)
	}
	if *status.Base != *state.Base || !reflect.DeepEqual(status.Pending, state.Head) || *status.Ahead != count || len(*status.Conflicted) != 0 || dirty == nil && len(*status.Added)+len(*status.Modified)+len(*status.Deleted) != 0 {
		return fail, codeapi.ErrConflict
	}
	if dirty != nil {
		*dirty = map[string]string{}
		for k, paths := range map[string][]string{"A": *status.Added, "M": *status.Modified, "D": *status.Deleted} {
			for _, p := range paths {
				if (*dirty)[p] != "" {
					return fail, codeapi.ErrConflict
				}
				(*dirty)[p] = k
			}
		}
	}
	var rev struct{ Schema, ID string }
	if err := a.read(ctx, q.Directory, &rev, "rev-parse", "HEAD"); err != nil {
		return fail, err
	}
	if rev.Schema != "scion.cli.rev-parse/v1" || !scionCodeID(rev.ID) {
		return fail, codeExecutionFailure("scion_rev-parse", taskapi.ErrInvalidResponse)
	}
	if rev.ID != head {
		return fail, codeapi.ErrConflict
	}
	v := codeapi.VersionRef{Repository: q.Branch.Repository, ID: head}
	contains, err := a.Contains(ctx, codeapi.ContainmentRequest{Version: v, Required: []codeapi.VersionRef{q.Base}})
	if err != nil {
		return fail, err
	}
	if !contains.Contains {
		return fail, codeapi.ErrConflict
	}
	return codeapi.VersionObservation{Version: v, ObservedAt: time.Now().UTC()}, nil
}

type publicationMarker struct {
	Version     int
	Binding     codeapi.RepositoryBinding
	Preparation codeapi.PrepareRequest
	Request     codeapi.PublishRequest
}

func publicationPath(q codeapi.PublishRequest) string {
	h := sha256.Sum256([]byte(q.RequestID))
	return filepath.Join(q.Directory, ".scion/teamx-publication-"+hex.EncodeToString(h[:])+".json")
}
func (a *scionPreparation) publicationWorkspace(ctx context.Context, q codeapi.PublishRequest, exact bool) (codeapi.PrepareRequest, error) {
	if strings.TrimSpace(q.RequestID) != q.RequestID || len(q.RequestID) == 0 || len(q.RequestID) > 128 || q.Branch.Repository != a.binding.Repository || q.ExpectedHead.Repository != a.binding.Repository || !scionCodeID(q.ExpectedHead.ID) || !filepath.IsAbs(q.Directory) {
		return codeapi.PrepareRequest{}, codeapi.ErrInvalid
	}
	for _, c := range q.RequestID {
		if c < 0x21 || c > 0x7e {
			return codeapi.PrepareRequest{}, codeapi.ErrInvalid
		}
	}
	// Check the metadata tree before reading any private intent (including symlinks).
	if _, err := (workspacescion.Adapter{Source: workspace.Source{URL: a.binding.Repository.Instance + "/" + a.binding.Repository.RepositoryID}}).Check(ctx, q.Directory, false); err != nil {
		return codeapi.PrepareRequest{}, codeapi.ErrConflict
	}
	var p preparationMarker
	if err := readPreparationJSON(filepath.Join(q.Directory, ".scion/teamx-preparation.json"), &p); err != nil {
		return p.Request, err
	}
	if p.Version != 1 || p.Binding != a.binding || p.Request.Directory != q.Directory || p.Request.Branch != q.Branch {
		return p.Request, codeapi.ErrConflict
	}
	o, err := a.InspectWorkspace(ctx, p.Request)
	if err != nil {
		return p.Request, err
	}
	if exact && o.Version != q.ExpectedHead {
		return p.Request, codeapi.ErrConflict
	}
	// InspectWorkspace already resolved this exact immutable version. Only a
	// later workspace head needs a separate proof against the submitted head.
	if !exact && o.Version != q.ExpectedHead {
		contains, e := a.Contains(ctx, codeapi.ContainmentRequest{Version: o.Version, Required: []codeapi.VersionRef{q.ExpectedHead}})
		if e != nil {
			return p.Request, e
		}
		if !contains.Contains {
			return p.Request, codeapi.ErrConflict
		}
	}
	return p.Request, nil
}

// Only retry the read-only workspace preflight, before any commit or
// publication marker. Rebuild the observation from scratch under the original
// deadline so a changed copy cannot pass on evidence from the first attempt.
func readBeforeWrite[T any](ctx context.Context, read func() (T, error)) (T, error) {
	v, err := read()
	var op *codeapi.OperationError
	if ctx.Err() == nil && errors.As(err, &op) && !op.ReadRetriesExhausted && (op.Reason == "timeout" || op.Reason == "unavailable") {
		return read()
	}
	return v, err
}

func (a *scionPreparation) Publish(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	prep, err := readBeforeWrite(ctx, func() (codeapi.PrepareRequest, error) {
		return a.publicationWorkspace(ctx, q, true)
	})
	if err != nil {
		return codeapi.Publication{}, errors.Join(codeapi.ErrNotApplied, err)
	}
	remote, err := a.ReadBranch(ctx, q.Branch)
	if err != nil {
		return codeapi.Publication{}, errors.Join(codeapi.ErrNotApplied, err)
	}
	if remote.Head.Version == q.ExpectedHead {
		return codeapi.Publication{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
	}
	// The exact workspace inspection just proved ExpectedHead contains
	// prep.Base. Keep the fresh branch read and check any different tip.
	if remote.Head.Version != prep.Base {
		contains, err := a.Contains(ctx, codeapi.ContainmentRequest{Version: q.ExpectedHead, Required: []codeapi.VersionRef{remote.Head.Version}})
		if err != nil {
			return codeapi.Publication{}, errors.Join(codeapi.ErrNotApplied, err)
		}
		if !contains.Contains {
			return codeapi.Publication{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
		}
	}
	marker := publicationMarker{1, a.binding, prep, q}
	b, _ := json.Marshal(marker)
	f, err := os.OpenFile(publicationPath(q), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return codeapi.Publication{}, codeapi.ErrOutcomeUnknown
	}
	d, err := os.Open(filepath.Dir(publicationPath(q)))
	if err != nil {
		return codeapi.Publication{}, codeapi.ErrOutcomeUnknown
	}
	err = errors.Join(d.Sync(), d.Close())
	if err != nil {
		return codeapi.Publication{}, codeapi.ErrOutcomeUnknown
	}
	// No native branch/repo argument can be supplied by the worker. Fast-forward
	// only prevents native rebasing from silently changing the tested candidate.
	startedCall := time.Now()
	_, err = a.run(ctx, q.Directory, "--json", "--repo", a.binding.Repository.RepositoryID, "land", "--fast-forward-only", "--request-id", q.RequestID)
	codetiming.Record(ctx, "write", "publish", startedCall, err)
	if err != nil {
		reason := "outcome_unknown"
		switch {
		case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
			reason = "cancelled"
		case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
			reason = "timeout"
		case errors.Is(err, codeapi.ErrUnavailable):
			reason = "unavailable"
		}
		return codeapi.Publication{}, &codeapi.OperationError{Failure: codeapi.Failure{Stage: "publication_land", Reason: reason}, Cause: codeapi.ErrOutcomeUnknown}
	}
	return a.InspectPublication(ctx, q)
}
func (a *scionPreparation) InspectPublication(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	ctx = codetiming.Verification(ctx)
	prep, err := a.publicationWorkspace(ctx, q, false)
	if err != nil {
		return codeapi.Publication{}, err
	}
	var marker publicationMarker
	if err = readPreparationJSON(publicationPath(q), &marker); err != nil {
		return codeapi.Publication{}, codeapi.ErrOutcomeUnknown
	}
	if marker.Version != 1 || marker.Binding != a.binding || !reflect.DeepEqual(marker.Preparation, prep) || marker.Request != q {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	var status struct {
		Schema, Repo, State string
		RequestID           string `json:"request_id"`
		Tip                 *string
		Version             *uint64
		Rebased             *bool
	}
	if err = a.read(ctx, "", &status, "land", "--status", q.RequestID); err != nil {
		return codeapi.Publication{}, err
	}
	if status.Schema != "scion.cli.land-status/v1" {
		return codeapi.Publication{}, errors.Join(codeapi.ErrOutcomeUnknown, codeExecutionFailure("publication_status", taskapi.ErrInvalidResponse))
	}
	if status.Repo != a.binding.Repository.RepositoryID || status.RequestID != q.RequestID {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	if status.State == "rejected" {
		return codeapi.Publication{}, codeapi.ErrNotApplied
	}
	if status.State != "landed" {
		return codeapi.Publication{}, &codeapi.OperationError{Failure: codeapi.Failure{Stage: "publication_status", Reason: "outcome_unknown"}, Cause: codeapi.ErrOutcomeUnknown}
	}
	if status.Tip == nil || !scionCodeID(*status.Tip) || status.Version == nil || *status.Version == 0 || status.Rebased == nil || *status.Rebased || *status.Tip != q.ExpectedHead.ID {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	branch, err := a.ReadBranch(ctx, q.Branch)
	if err != nil {
		return codeapi.Publication{}, err
	}
	if branch.Head.Version.ID != *status.Tip {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	return codeapi.Publication{RequestID: q.RequestID, Head: branch.Head, ObservedAt: time.Now().UTC()}, nil
}

var _ codeapi.WorkspaceInspector = (*scionPreparation)(nil)
