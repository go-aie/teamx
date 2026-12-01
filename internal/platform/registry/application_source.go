package registry

import (
	"context"
	"net/http"

	"github.com/go-aie/teamx/internal/platform"
)

// OAuthApplicationSource exposes application observations and bounded uses.
// The original deployment source owns secrets, version gates and cancellation.
// It has no access to the Space writer.
type OAuthApplicationSource interface {
	Applications() ([]OAuthApplication, error)
	Check(OAuthApplication) error
	Begin(context.Context, OAuthApplication, string) (OAuthApplicationUse, error)
	Managed() bool
	BeginRevoke(context.Context, OAuthApplication, string, int64) (OAuthApplicationUse, error)
}

type OAuthApplicationUse interface {
	Context() context.Context
	Close()
	Commit(func() error) error
	Exchange(platform.Secret, platform.Secret, int64, string, http.RoundTripper) (platform.OAuthTokens, platform.Validation, error)
	Refresh(platform.Secret, int64, string, http.RoundTripper) (platform.OAuthTokens, error)
	Revoke(platform.Secret, http.RoundTripper) error
}

// UnavailableOAuthApplications never falls back to private applications.
type UnavailableOAuthApplications struct{}

func (UnavailableOAuthApplications) Managed() bool { return true }
func (UnavailableOAuthApplications) Applications() ([]OAuthApplication, error) {
	return []OAuthApplication{}, nil
}
func (UnavailableOAuthApplications) Check(OAuthApplication) error { return platform.ErrCredential }
func (UnavailableOAuthApplications) Begin(context.Context, OAuthApplication, string) (OAuthApplicationUse, error) {
	return nil, platform.ErrCredential
}
func (UnavailableOAuthApplications) BeginRevoke(context.Context, OAuthApplication, string, int64) (OAuthApplicationUse, error) {
	return nil, platform.ErrCredential
}
