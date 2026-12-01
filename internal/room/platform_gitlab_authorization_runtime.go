package room

import (
	"context"
	"net/http"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

type gitlabAuthorizationRuntime interface {
	AuthorizationURL(registry.OAuthApplication, []string, string, string) string
	VerifyApplicationOwnership(context.Context, registry.OAuthApplication, platform.Secret, http.RoundTripper) ([]string, error)
	MissingScopes([]string, []string) []string
}

func (m *roomManager) gitlabAuthorization() (gitlabAuthorizationRuntime, error) {
	a, ok := m.connectionProviders["gitlab"].Runtime.Native.(gitlabAuthorizationRuntime)
	if !ok || a == nil {
		return nil, ErrRequest
	}
	return a, nil
}
