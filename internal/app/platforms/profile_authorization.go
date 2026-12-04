package platforms

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/permission"
	"github.com/go-aie/teamx/internal/platform/registry"
	"time"
)

// ProfileAuthorization is the existing shared-CLI-profile operation family.
// It does not replace native OAuth/device protocols or the other authorization
// contracts. Its host owns impact/version admission and the original writers.
type ProfileAuthorization struct {
	Origin, SetupBrand, InteractionKind, Label, CapabilityKey string
	Schema                                                    int
	Actions                                                   []string
	Decode                                                    func(json.RawMessage) (ProfileAuthRequest, error)
	Validate                                                  func(string, ProfileAuthRequest) error
	ValidInput                                                func(ConnectionInput) bool
	ValidState                                                func(ProfileConnectionEvidence) bool
	Bind                                                      func(ConnectionRuntime) ProfileRuntime
	ErrorCode                                                 func(error) string
	IdentityError                                             func() error
	ConfigurationError                                        func() error
	Image                                                     func(string) ([]byte, error)
}
type ProfileAuthRequest struct {
	ServiceEpoch string                 `json:"service_epoch"`
	Caller       identity.Caller        `json:"caller"`
	Executable   string                 `json:"executable,omitempty"`
	Brand        string                 `json:"brand,omitempty"`
	Profile      *platform.CLIProfile   `json:"cli_profile,omitempty"`
	SessionID    string                 `json:"session_id,omitempty"`
	Affected     []AuthenticationImpact `json:"affected,omitempty"`
}
type ProfileAuthorizationTarget struct {
	ID                string                   `json:"id"`
	Version           uint64                   `json:"version"`
	Generation        string                   `json:"generation"`
	CredentialVersion uint64                   `json:"credential_version"`
	Profile           platform.CLIProfile      `json:"cli_profile"`
	Account           platform.AccountIdentity `json:"account"`
}
type ProfileConnectionEvidence struct {
	Input           ConnectionInput
	Schema          int
	InteractionKind string
	PlatformID      string
	Account         platform.AccountIdentity
	Profile         *platform.CLIProfile
	Targets         []ProfileAuthorizationTarget
	Impact          []AuthenticationImpact
	Permissions     *permission.PermissionCheck
	ForeignFields   bool
}
type ProfileRuntime struct {
	Discover             func(context.Context, string, string) (any, error)
	Verify               func(context.Context, platform.CLIProfile) (platform.Validation, error)
	CheckPermissions     func(context.Context, platform.CLIProfile, platform.AccountIdentity) (permission.PermissionCheck, error)
	Login                func(context.Context, platform.CLIProfile, func(string, string)) (ProfileLoginResult, error)
	Logout               func(context.Context, platform.CLIProfile) error
	ConfigureApplication func(context.Context, string, string, func(ProfileSetupProgress)) (ProfileSetupResult, error)
	ManagedProgram       func() bool
}
type ProfileLoginResult struct {
	Validation         platform.Validation
	Permissions        *permission.PermissionCheck
	RenewalUnavailable bool
	ExpiresAt          time.Time
}
type ProfileSetupResult struct {
	Profile        platform.CLIProfile
	AppID, AppName string
	Found          bool
}
type ProfileSetupProgress struct {
	Profile     platform.CLIProfile
	URL, QRCode string
}

func (c *Catalog) ProfileAuthorization(provider string) *ProfileAuthorization {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.ProfileAuthorization != nil {
				return cloneProfileAuthorization(d.ProfileAuthorization)
			}
		}
	}
	return nil
}
func (c *Catalog) ProfileAuthorizationRoute(path string) (string, string, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if a := d.ProfileAuthorization; a != nil {
				for _, action := range a.Actions {
					if path == "/v1/platforms/"+d.Type.Provider+"/"+action {
						return d.Type.Provider, action, true
					}
				}
			}
		}
	}
	return "", "", false
}
func cloneProfileAuthorization(a *ProfileAuthorization) *ProfileAuthorization {
	if a == nil {
		return nil
	}
	v := *a
	v.Actions = append([]string{}, a.Actions...)
	return &v
}

// MatchProfile is common impact identity, not a native profile parser.
func MatchProfile(c registry.Record, provider string, p platform.CLIProfile) bool {
	return c.Provider == provider && c.CLIProfile != nil && c.CLIProfile.Profile == p.Profile
}
