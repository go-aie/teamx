//go:build integration || e2e

package room

import (
	"context"
	"net/http"
	"sync/atomic"

	builtingitlab "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Used by the real HTTP ownership fixture: its accepted and rejected branches
// must both cross the selected driver with the exact exchanged candidate.
type observedGitLabAuthorization struct {
	builtingitlab.Accounts
	urls, ownership atomic.Int32
}

func (a *observedGitLabAuthorization) AuthorizationURL(app registry.OAuthApplication, scopes []string, state, verifier string) string {
	a.urls.Add(1)
	return a.Accounts.AuthorizationURL(app, scopes, state, verifier)
}
func (a *observedGitLabAuthorization) VerifyApplicationOwnership(ctx context.Context, app registry.OAuthApplication, token platform.Secret, transport http.RoundTripper) ([]string, error) {
	a.ownership.Add(1)
	return a.Accounts.VerifyApplicationOwnership(ctx, app, token, transport)
}
