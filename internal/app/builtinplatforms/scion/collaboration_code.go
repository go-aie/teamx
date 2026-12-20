package scion

import (
	"context"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	native "github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/workspace"
)

func defaultCodeBindings(t taskapi.TaskRef, a codeapi.AccessRef) (codeapi.Bindings, error) {
	if t.Provider != "scion" || !validBindingProject(t.Scope) || t.Instance == "" {
		return codeapi.Bindings{}, codeapi.ErrInvalid
	}
	r := codeapi.RepositoryRef{Provider: "scion", Instance: t.Instance, RepositoryID: t.Scope}
	return codeapi.Bindings{
		Task:       codeapi.TaskBinding{Provider: t.Provider, Instance: t.Instance, Scope: t.Scope, Access: a},
		Repository: codeapi.RepositoryBinding{Repository: r, Kind: "scion", Access: a},
		Review:     codeapi.ReviewBinding{Provider: "scion", Instance: t.Instance, Scope: t.Scope, Repository: r, Access: a},
	}, nil
}

func codeRepositorySource() *platforms.CodeRepositorySource {
	return &platforms.CodeRepositorySource{ResolveURL: resolveCodeURL, ManagedCommit: true, Preparation: preparationRepository, Bind: preparationRepository, Workspace: func(b codeapi.RepositoryBinding) (workspace.Source, *platform.ProjectBinding, error) {
		r := b.Repository
		if r.Provider != "scion" || b.Kind != "scion" || b.Access.PlatformID == "" || b.Access.PlatformVersion == 0 {
			return workspace.Source{}, nil, codeapi.ErrInvalid
		}
		// Reuse native Workspace normalization rather than parsing Scion in Room.
		return normalizeWorkspace(workspace.Source{URL: r.Instance + "/" + r.RepositoryID}, &platform.ProjectBinding{Provider: r.Provider, URL: r.Instance, Project: r.RepositoryID, PlatformID: b.Access.PlatformID}, true)
	}}
}
func codeReviewSource() *platforms.CodeReviewSource {
	return &platforms.CodeReviewSource{Independent: &platforms.IndependentReviews{Bind: independentReviews, Protect: protectIndependent}, ReviewURL: reviewURL, Drafts: reviewDrafts, Bind: managedReviews, MergeCommit: true, TargetProtection: true, Combination: retainedCombination, Validate: func(b codeapi.ReviewBinding, a registry.Account) error {
		if b.Provider != "scion" || b.Repository.Provider != "scion" || b.Repository.Instance != b.Instance || b.Scope != b.Repository.RepositoryID ||
			a.Identity.Provider != b.Provider || a.Identity.Instance != b.Instance || a.PlatformID != b.Access.PlatformID || a.PlatformVersion != b.Access.PlatformVersion || !validBindingProject(b.Scope) {
			return codeapi.ErrInvalid
		}
		return nil
	}}
}

func retainedCombination(ctx context.Context, a platforms.SelectionAccess, b codeapi.Bindings) (codeapi.ClosureGates, error) {
	r := b.Review
	if err := codeReviewSource().Validate(r, a.Account); err != nil {
		return codeapi.ClosureGates{}, err
	}
	if b.Task.Provider != r.Provider || b.Task.Instance != r.Instance || b.Task.Scope != r.Scope || b.Task.Access != r.Access || b.Repository.Repository != r.Repository || b.Repository.Access != r.Access || b.Repository.Kind != "scion" || a.WithPrepared == nil || a.Account.Identity.ID.Value == "" {
		return codeapi.ClosureGates{}, codeapi.ErrUnsupported
	}
	err := a.WithPrepared(ctx, func(ctx context.Context, p platforms.PreparedAccount) error {
		return native.InspectTokenIssuer(ctx, r.Instance, a.Account.Identity.ID.Value, p.Values, p.Transport)
	})
	if err != nil {
		return codeapi.ClosureGates{}, err
	}
	return codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, nil
}
