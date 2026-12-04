package platforms

import (
	"context"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// OAuthAccess binds the application Source/Use protocol to the existing grant
// writer and Call owner. It owns neither refresh flights nor credential leases.
// Native refresh outcome and scope rules belong to the selected application.
type OAuthAccess struct {
	ValidateLogin      func(registry.Snapshot, OAuthLoginPlan, string, bool, registry.OAuthApplicationSource) ([]registry.Record, error)
	Connected          func(registry.Snapshot, string, string, int64) bool
	PrepareLogin       func(OAuthLoginInput, string, OAuthLoginHost) (OAuthLoginPlan, error)
	Applications       func(registry.OAuthApplicationSource, func() (registry.Snapshot, error)) registry.OAuthApplicationSource
	CurrentApplication func(registry.OAuthApplicationSource, registry.OAuthApplication) (registry.OAuthApplication, error)
	Account            func(registry.Snapshot, registry.Record) (registry.Account, platform.Secret, error)
	AllowAccess        func(registry.Account) bool
	RefreshOutcome     func(error) string
}

// Complete checks a runtime binding without acquiring resources. A partially
// bound adapter is unavailable, and must never fall back to another source.
func (a *OAuthAccess) Complete() bool {
	return a != nil && a.Applications != nil && a.CurrentApplication != nil && a.Account != nil && a.AllowAccess != nil && a.RefreshOutcome != nil
}

// Login planning interprets a frozen snapshot. The owner still observes actual
// Room references, checks acknowledgements, registers in-flight work and commits
// through Source.Use and its sole registry writer.
type OAuthLoginInput struct {
	ID, Name, Origin, ApplicationID, ClientImportID, Owner string
	Version                                                uint64
	Scopes                                                 []string
	Affected                                               []AuthenticationImpact
}
type OAuthLoginOnboarding struct{ ID, PlatformID, Origin, Generation string }
type OAuthLoginHost struct {
	Snapshot   registry.Snapshot
	Source     registry.OAuthApplicationSource
	Redirect   string
	Onboarding OAuthLoginOnboarding
	NewID      func() (string, error)
}
type OAuthLoginPlan struct {
	Input                            OAuthLoginInput
	Target                           registry.Record
	Application, PreviousApplication registry.OAuthApplication
	ImportID                         string
	Records                          []registry.Record
	Scopes                           []string
}

// AccountHTTP reads only through an already admitted, bounded credential lease.
// The adapter validates its own native path/header shapes.
type AccountHTTP func(context.Context, string, platform.AccessCredential, http.RoundTripper, string, url.Values, http.Header, int64) (SelectionHTTPResponse, error)
