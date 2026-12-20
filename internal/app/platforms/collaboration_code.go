package platforms

import (
	"context"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/workspace"
)

// These contributions use the existing selected Catalog, Workspace kind and
// account Call. They are not registrations of task scopes as repositories.
// Constructors must be pure; access is valid only inside the host's Call.
type CodeRepositorySource struct {
	// ResolveURL validates a user URL against a connected instance without I/O.
	ResolveURL    func(instance, link string, access codeapi.AccessRef) (codeapi.RepositoryBinding, codeapi.ReviewBinding, error)
	ManagedCommit bool
	// Preparation supplies partial code steps (prepare, inspect, publish) in the
	// original Workspace Call; it does not imply complete-workflow launch readiness.
	Preparation func(WorkspaceHost, codeapi.RepositoryBinding) (codeapi.Repository, error)
	Workspace   func(codeapi.RepositoryBinding) (workspace.Source, *platform.ProjectBinding, error)
	Bind        func(WorkspaceHost, codeapi.RepositoryBinding) (codeapi.Repository, error)
}

// PrivateCodeOperations stores provider evidence within one assignment.
// Missing records return os.ErrNotExist. Keys never select task claims.
type PrivateCodeOperations interface {
	Load(string) ([]byte, error)
	Save(string, []byte) error
}

// IndependentReviews receives no task claims. Protect checks the exact
// repository, review account and destination before admitting a write.
type IndependentReviews struct {
	Bind    func(SelectionAccess, codeapi.RepositoryBinding, codeapi.ReviewBinding, PrivateCodeOperations) (codeapi.Reviews, error)
	Protect func(context.Context, SelectionAccess, codeapi.RepositoryBinding, codeapi.ReviewBinding, codeapi.BranchRef) error
}
type CodeReviewSource struct {
	Independent *IndependentReviews
	// ReviewURL is a pure presentation contribution for this review provider.
	// Empty means that it has no supported web page; it never calls a backend.
	ReviewURL func(codeapi.ReviewRef) string
	// Drafts supplies isolated versioned Review operations, without advertising
	// target protection, merge or complete-workflow readiness.
	Drafts   func(SelectionAccess, codeapi.Bindings, taskapi.TaskRef, taskapi.ClaimRef, taskapi.PrivateClaims) (codeapi.Reviews, error)
	Validate func(codeapi.ReviewBinding, registry.Account) error
	Bind     func(SelectionAccess, codeapi.Bindings, taskapi.TaskRef, taskapi.ClaimRef, taskapi.PrivateClaims) (codeapi.Reviews, error)
	// Combination is read-only and resolves the particular account/identity
	// contract. Static factories alone cannot advertise its closure gates.
	Combination      func(context.Context, SelectionAccess, codeapi.Bindings) (codeapi.ClosureGates, error)
	MergeCommit      bool
	TargetProtection bool
}

func (r CodeReviewSource) valid() bool {
	if r.Validate == nil || (r.Bind == nil) != (r.Combination == nil) {
		return false
	}
	if i := r.Independent; i != nil && (i.Bind == nil || i.Protect == nil) {
		return false
	}
	return !r.MergeCommit && !r.TargetProtection || r.Bind != nil || r.Independent != nil
}

func (c *Catalog) CodeRepository(provider string) (CodeRepositorySource, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.CodeRepository != nil {
				return *d.CodeRepository, true
			}
		}
	}
	return CodeRepositorySource{}, false
}
func (c *Catalog) CodeReviews(provider string) (CodeReviewSource, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.CodeReviews != nil {
				return *d.CodeReviews, true
			}
		}
	}
	return CodeReviewSource{}, false
}
