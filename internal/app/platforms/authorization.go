package platforms

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"net/http"
)

// Authorization describes only the selected native OAuth protocol. The host
// owns operation identity, cancellation, waiting, registry and member commits.
// First native consumer is personal Desktop OAuth; remote deployments reject it.
type Authorization struct {
	Origin, InteractionKind string
	// Static provider copy follows the selected protocol; no native hints are
	// embedded in the common CLI or operation owner.
	CLIHelp, ApplicationRequiredMessage string
	Schema                              registry.OAuthSchema
	ParseApplication                    func(json.RawMessage) (registry.OAuthApplication, error)
	Begin                               func(context.Context, registry.OAuthApplication, http.RoundTripper, string) (AuthorizationSession, error)
	Refresh                             func(context.Context, registry.OAuthApplication, platform.Secret, []string, http.RoundTripper) (platform.OAuthTokens, error)
	RefreshOutcome                      func(error) string
	Diagnostic                          func(error) string
}
type AuthorizationSession = platform.AuthorizationSession
