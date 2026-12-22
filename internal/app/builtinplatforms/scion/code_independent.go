package scion

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

func resolveCodeURL(instance, link string, access codeapi.AccessRef) (codeapi.RepositoryBinding, codeapi.ReviewBinding, error) {
	scope, ok := strings.CutPrefix(link, instance+"/")
	// A task path is also syntactically a nested repository name. Never
	// reinterpret an Issue (even one with an invalid number) as code input.
	parts := strings.Split(scope, "/")
	if !ok || !validBindingProject(scope) || strings.HasPrefix(scope, "-") || len(parts) >= 4 && parts[len(parts)-2] == "issues" {
		return codeapi.RepositoryBinding{}, codeapi.ReviewBinding{}, codeapi.ErrInvalid
	}
	repo := codeapi.RepositoryRef{Provider: "scion", Instance: instance, RepositoryID: scope}
	b := codeapi.RepositoryBinding{Repository: repo, Kind: "scion", Access: access}
	if _, _, err := codeRepositorySource().Workspace(b); err != nil {
		return codeapi.RepositoryBinding{}, codeapi.ReviewBinding{}, err
	}
	return b, codeapi.ReviewBinding{Provider: repo.Provider, Instance: instance, Scope: scope, Repository: repo, Access: access}, nil
}

func independentBinding(a platforms.SelectionAccess, b codeapi.RepositoryBinding, r codeapi.ReviewBinding) error {
	if err := codeReviewSource().Validate(r, a.Account); err != nil {
		return err
	}
	if a.Execute == nil || a.WithPrepared == nil || a.Account.Identity.ID.Value == "" || b.Kind != "scion" || b.Repository != r.Repository || b.Access != r.Access || strings.HasPrefix(r.Scope, "-") {
		return codeapi.ErrUnsupported
	}
	return nil
}

func protectIndependent(ctx context.Context, a platforms.SelectionAccess, b codeapi.RepositoryBinding, r codeapi.ReviewBinding, target codeapi.BranchRef) error {
	if err := independentBinding(a, b, r); err != nil {
		return err
	}
	if err := checkDestination(ctx, a, r, target); err != nil {
		if errors.Is(err, codeapi.ErrUnsupported) {
			return err
		}
		return codeExecutionFailure("review_access", err)
	}
	return nil
}

func checkDestination(ctx context.Context, a platforms.SelectionAccess, r codeapi.ReviewBinding, target codeapi.BranchRef) error {
	if target.Repository != r.Repository || !validBindingProject(target.Name) || strings.HasPrefix(target.Name, "-") {
		return codeapi.ErrInvalid
	}
	data, err := a.Execute(ctx, "--json", "repo", "info", r.Scope)
	if err != nil {
		return err
	}
	var info struct {
		Schema, Name string
		Archived     bool
		Deleted      *int64 `json:"deleted_at_ms"`
		Default      string `json:"default_branch"`
		AutoClose    *bool  `json:"auto_close_issues_on_land"`
	}
	// Hub can close unrelated issues mentioned in Review text on default-branch land.
	if len(data) > 64<<10 || json.Unmarshal(data, &info) != nil || info.Schema != "scion.cli.repo/v1" || info.Name != r.Scope || info.Archived || info.Deleted != nil || info.Default == "" || info.AutoClose == nil {
		return codeapi.ErrUnsupported
	}
	if *info.AutoClose && info.Default == target.Name {
		return &codeapi.OperationError{Failure: codeapi.Failure{Stage: "review_access", Reason: "review_may_close_issues"}, Cause: codeapi.ErrUnsupported}
	}
	return a.WithPrepared(ctx, func(ctx context.Context, p platforms.PreparedAccount) error {
		if err := native.InspectTokenIssuer(ctx, r.Instance, a.Account.Identity.ID.Value, p.Values, p.Transport); err != nil {
			return err
		}
		return native.CheckCodeAccess(ctx, r.Instance, a.Account.Identity.ID.Value, r.Scope, target.Name, p.Values, p.Transport)
	})
}

func independentReviews(a platforms.SelectionAccess, b codeapi.RepositoryBinding, r codeapi.ReviewBinding, store platforms.PrivateCodeOperations) (codeapi.Reviews, error) {
	if err := independentBinding(a, b, r); err != nil {
		return nil, err
	}
	if store == nil {
		return nil, codeapi.ErrUnsupported
	}
	reviews := &scionReviews{binding: r, execute: a.Execute}
	reviews.managed = &scionManagedReviews{r: reviews, access: a, operations: store}
	return reviews, nil
}

// Hub request IDs are scoped to actor and repository, while Runner IDs
// are local to an assignment. Persist the mapping before crossing the wire.
type independentOperation struct {
	Binding  codeapi.ReviewBinding
	Subject  string
	Digest   [32]byte
	NativeID string
	Merge    *privateManagedMerge `json:",omitempty"`
}

func (a *scionManagedReviews) operation(key string, q any) (*independentOperation, func() error, error) {
	raw, err := json.Marshal(q)
	if err != nil {
		return nil, nil, err
	}
	op := &independentOperation{Binding: a.r.binding, Subject: a.access.Account.Identity.ID.Value, Digest: sha256.Sum256(raw)}
	data, err := a.operations.Load(key)
	if err == nil {
		var saved independentOperation
		if json.Unmarshal(data, &saved) != nil || saved.Subject != op.Subject || saved.Binding != op.Binding || saved.Digest != op.Digest || saved.NativeID == "" {
			return nil, nil, codeapi.ErrOutcomeUnknown
		}
		op = &saved
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	return op, func() error {
		data, err := json.Marshal(op)
		if err != nil || a.operations.Save(key, data) != nil {
			return codeapi.ErrOutcomeUnknown
		}
		return nil
	}, nil
}

func (a *scionManagedReviews) reviewID(q codeapi.ReviewWrite, create bool) (string, error) {
	op, save, err := a.operation("review/"+q.RequestID, q)
	if err != nil {
		return "", err
	}
	if op.NativeID == "" {
		if !create {
			return "", codeapi.ErrOutcomeUnknown
		}
		op.NativeID = "teamx-review-" + rand.Text()
		return op.NativeID, save()
	}
	if create {
		return "", codeapi.ErrOutcomeUnknown
	}
	return op.NativeID, nil
}
