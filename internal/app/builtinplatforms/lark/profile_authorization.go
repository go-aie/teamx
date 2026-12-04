package lark

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	lark "github.com/go-aie/teamx/internal/platform/larkauth"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"strings"
	"time"
)

type profileAccountsDriver interface {
	Discover(context.Context, string, string) (lark.Discovery, error)
	Verify(context.Context, platform.CLIProfile) (platform.Validation, error)
	CheckPermissions(context.Context, platform.CLIProfile, platform.AccountIdentity) (lark.PermissionCheck, error)
}
type profileDriver interface {
	Discover(context.Context, string, string) (lark.Discovery, error)
	Verify(context.Context, platform.CLIProfile) (platform.Validation, error)
	CheckPermissions(context.Context, platform.CLIProfile, platform.AccountIdentity) (lark.PermissionCheck, error)
	Login(context.Context, platform.CLIProfile, func(string, string)) (lark.LoginResult, error)
	Logout(context.Context, platform.CLIProfile) error
	ConfigureApplication(context.Context, string, string, func(lark.SetupProgress)) (lark.SetupResult, error)
}

func profileIntent(in platforms.ConnectionInput) string {
	if in.Intent == "" {
		return "connect"
	}
	return in.Intent
}
func profileAuthorization() *platforms.ProfileAuthorization {
	return &platforms.ProfileAuthorization{Origin: lark.Origin("feishu"), SetupBrand: "feishu", InteractionKind: "lark_authorization", Label: "飞书", CapabilityKey: "native_lark_login_preserved", Schema: 2,
		Actions: []string{"discover", "setup", "login", "permissions", "logout", "status", "cancel", "qrcode"},
		Decode: func(raw json.RawMessage) (platforms.ProfileAuthRequest, error) {
			var r platforms.ProfileAuthRequest
			if !platforms.DecodeSelectionValue(raw, &r) {
				return r, registry.ErrRequest
			}
			return r, nil
		},
		Validate: func(action string, r platforms.ProfileAuthRequest) error {
			switch action {
			case "discover":
				if r.Profile != nil || r.SessionID != "" || len(r.Affected) != 0 {
					return registry.ErrRequest
				}
			case "setup":
				if r.Profile != nil || r.SessionID != "" || len(r.Affected) != 0 || lark.Origin(r.Brand) == "" {
					return registry.ErrRequest
				}
				if r.Brand != "feishu" {
					return &lark.Error{Code: "setup_brand_unverified"}
				}
			case "login", "permissions", "logout":
				if r.Profile == nil || !lark.ValidProfile(*r.Profile) || r.SessionID != "" || r.Executable != "" || r.Brand != "" || len(r.Affected) > 128 || action == "permissions" && len(r.Affected) != 0 {
					return registry.ErrRequest
				}
			}
			return nil
		},
		ValidInput: func(in platforms.ConnectionInput) bool {
			return in.Origin == "" && in.ApplicationID == "" && in.AccountUsername == "" && (profileIntent(in) != "authorize" || tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0)
		},
		ValidState: func(op platforms.ProfileConnectionEvidence) bool {
			return op.InteractionKind == "lark_authorization" && !op.ForeignFields && validAuthorizationTargets(op) && (op.Profile == nil || lark.ValidProfile(*op.Profile) && op.Profile.Brand == "feishu")
		},
		Bind: bindProfileAuthorization, ErrorCode: lark.ErrorCode, IdentityError: func() error { return &lark.Error{Code: "identity_mismatch"} }, ConfigurationError: func() error { return &lark.Error{Code: "configuration_changed"} },
		Image: func(qr string) ([]byte, error) {
			data, e := base64.StdEncoding.DecodeString(strings.TrimPrefix(qr, "data:image/png;base64,"))
			if e != nil || len(data) < 8 || string(data[:8]) != "\x89PNG\r\n\x1a\n" {
				return nil, registry.ErrInvalid
			}
			return data, nil
		},
	}
}
func bindProfileAuthorization(r platforms.ConnectionRuntime) platforms.ProfileRuntime {
	accounts, readable := r.Native.(profileAccountsDriver)
	if readable {
		if _, full := r.Native.(profileDriver); !full {
			partial := platforms.ProfileRuntime{Verify: accounts.Verify, CheckPermissions: accounts.CheckPermissions, Discover: func(ctx context.Context, e, b string) (any, error) { return accounts.Discover(ctx, e, b) }}
			if v, ok := r.Native.(interface{ ManagedProgram() bool }); ok {
				partial.ManagedProgram = v.ManagedProgram
			}
			return partial
		}
	}
	driver, ok := r.Native.(profileDriver)
	if !ok {
		return platforms.ProfileRuntime{}
	}
	run := platforms.ProfileRuntime{Verify: driver.Verify, CheckPermissions: driver.CheckPermissions, Logout: driver.Logout,
		Discover: func(ctx context.Context, exe, brand string) (any, error) { return driver.Discover(ctx, exe, brand) },
		ConfigureApplication: func(ctx context.Context, exe, brand string, ready func(platforms.ProfileSetupProgress)) (platforms.ProfileSetupResult, error) {
			result, e := driver.ConfigureApplication(ctx, exe, brand, func(p lark.SetupProgress) {
				ready(platforms.ProfileSetupProgress{Profile: p.Profile, URL: p.URL, QRCode: p.QRCode})
			})
			return platforms.ProfileSetupResult{Profile: result.Profile, AppID: result.AppID, AppName: result.AppName, Found: result.Found}, e
		},
		Login: func(ctx context.Context, p platform.CLIProfile, ready func(string, string)) (platforms.ProfileLoginResult, error) {
			result, e := driver.Login(ctx, p, ready)
			if e == nil {
				check, ce := driver.CheckPermissions(ctx, p, result.Validation.Account)
				if ce == nil {
					result.Permissions = &check
				} else if lark.ErrorCode(ce) == "identity_mismatch" {
					e = ce
				}
			}
			if e != nil {
				// A settled split login may have saved credentials. Observe without replaying
				// login, changing the outcome, or granting member authority.
				observe, stop := context.WithTimeout(context.Background(), 5*time.Second)
				if v, ve := driver.Verify(observe, p); ve == nil {
					if check, ce := driver.CheckPermissions(observe, p, v.Account); ce == nil {
						result.Permissions = &check
					}
				}
				stop()
			}
			return platforms.ProfileLoginResult{Validation: result.Validation, Permissions: result.Permissions, RenewalUnavailable: result.RenewalUnavailable, ExpiresAt: result.ExpiresAt}, e
		},
	}
	if v, ok := r.Native.(interface{ ManagedProgram() bool }); ok {
		run.ManagedProgram = v.ManagedProgram
	}
	return run
}
func validAuthorizationTargets(op platforms.ProfileConnectionEvidence) bool {
	if op.Schema == 2 && op.Input.Provider != "lark" {
		return false
	}
	if op.Permissions != nil && (!op.Permissions.Account.Valid() || op.Permissions.Account != op.Account || op.Permissions.CheckedAt.IsZero() || len(op.Permissions.Capabilities) > len(lark.CapabilityDependencies())) {
		return false
	}
	if profileIntent(op.Input) != "authorize" {
		return len(op.Targets) == 0 && len(op.Impact) == 0
	}
	if op.Schema != 2 || op.Profile == nil || !op.Account.Valid() || len(op.Targets) == 0 || len(op.Targets) > 128 {
		return false
	}
	if len(op.Impact) != len(op.Targets) {
		return false
	}
	seen := map[string]bool{}
	for _, t := range op.Targets {
		if seen[t.ID] || !tool.OpaqueID(t.ID) || t.Version == 0 || t.CredentialVersion == 0 || t.Generation == "" || !lark.ValidProfile(t.Profile) || t.Profile.Profile != op.Profile.Profile {
			return false
		}
		if t.Account != (platform.AccountIdentity{}) && (!t.Account.Valid() || t.Account.Provider != "lark") {
			return false
		}
		seen[t.ID] = true
		if t.ID == op.PlatformID && (t.Account != op.Account || t.Profile != *op.Profile || t.Version != op.Input.PlatformVersion+1) {
			return false
		}
	}
	impact := map[string]bool{}
	for _, a := range op.Impact {
		if impact[a.ID] || !seen[a.ID] {
			return false
		}
		impact[a.ID] = true
		for _, target := range op.Targets {
			if target.ID == a.ID && target.Version != a.Version+1 {
				return false
			}
		}
	}
	return seen[op.PlatformID]
}
