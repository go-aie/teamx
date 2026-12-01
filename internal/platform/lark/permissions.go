package lark

import (
	"context"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/larkauth"
)

const (
	readerScopes       = larkauth.ReaderScopes
	SendScopes         = larkauth.SendScopes
	SendTargetScopes   = larkauth.SendTargetScopes
	PeopleSearchScopes = larkauth.PeopleSearchScopes
	ImageUploadScopes  = larkauth.ImageUploadScopes
	DocumentReadScopes = larkauth.DocumentReadScopes
)

type CapabilityDependency = larkauth.CapabilityDependency
type ScopeCheck = larkauth.ScopeCheck
type Capability = larkauth.Capability
type PermissionCheck = larkauth.PermissionCheck

func DefaultScopes() []string                        { return larkauth.DefaultScopes() }
func CapabilityDependencies() []CapabilityDependency { return larkauth.CapabilityDependencies() }
func CheckPermissions(ctx context.Context, profile platform.CLIProfile, expected platform.AccountIdentity) (PermissionCheck, error) {
	return (*ClientFactory)(nil).CheckPermissions(ctx, profile, expected)
}

// CheckPermissions performs bounded reads on the original profile even on
// hosts without sending support. It never logs in, grants, or sends a message.
func (f *ClientFactory) CheckPermissions(ctx context.Context, profile platform.CLIProfile, expected platform.AccountIdentity) (PermissionCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	c, err := f.New(profile)
	if err != nil {
		return PermissionCheck{}, err
	}
	p := PermissionCheck{Account: expected}
	err = c.guarded(ctx, expected, func(ctx context.Context) error {
		p.Application, p.User = c.inspectScopes(ctx, expected, DefaultScopes())
		p.Renewal = c.inspectRenewal(ctx, expected)
		if p.Application.ReasonCode == "identity_mismatch" || p.Renewal.ReasonCode == "identity_mismatch" {
			return failure("identity_mismatch")
		}
		return nil
	})
	if err != nil {
		return PermissionCheck{}, err
	}
	pinReason := "account_pinning_unavailable"
	if f.SupportsPin() {
		pin, pinErr := f.Pin(ctx, profile, expected)
		if pinErr == nil {
			p.AccountFixed = true
			pin.Close()
			pinReason = ""
		} else {
			pinReason = ErrorCode(pinErr)
			if pinReason == "identity_mismatch" {
				return PermissionCheck{}, pinErr
			}
		}
	}
	if ctx.Err() != nil {
		return PermissionCheck{}, ctx.Err()
	}
	p.CheckedAt = time.Now().UTC()
	p.Capabilities = permissionCapabilities(p, runtime.GOOS, pinReason)
	return p, nil
}

func (c *Client) inspectScopes(ctx context.Context, account platform.AccountIdentity, required []string) (ScopeCheck, ScopeCheck) {
	app := ScopeCheck{State: "unchecked"}
	user := ScopeCheck{State: "unchecked"}
	data, err := c.run(ctx, "auth", "scopes", "--json")
	if err == nil {
		app, err = parseApplicationScopes(data, account, required)
	}
	if err != nil {
		app = ScopeCheck{State: "unchecked", ReasonCode: ErrorCode(err)}
	}
	data, err = c.runCheck(ctx, "auth", "check", "--scope", strings.Join(required, " "), "--json")
	if err == nil {
		user, err = parseUserScopes(data, required)
	}
	if err != nil {
		user = ScopeCheck{State: "unchecked", ReasonCode: ErrorCode(err)}
	}
	return app, user
}

func parseApplicationScopes(data []byte, account platform.AccountIdentity, required []string) (ScopeCheck, error) {
	var wire struct {
		AppID      string          `json:"appId"`
		TokenType  string          `json:"tokenType"`
		Scopes     json.RawMessage `json:"scopes"`
		UserScopes json.RawMessage `json:"userScopes"`
	}
	if decode(data, &wire) != nil || !validAppID(wire.AppID) {
		return ScopeCheck{}, failure("invalid_response")
	}
	if "lark:open_id:"+wire.AppID != account.ID.Namespace {
		return ScopeCheck{}, failure("identity_mismatch")
	}
	scopes := wire.Scopes
	if wire.TokenType == "user" {
		scopes = wire.UserScopes
	} else if wire.TokenType != "" {
		return ScopeCheck{}, failure("invalid_response")
	}
	var granted []string
	if len(scopes) == 0 || decode(scopes, &granted) != nil {
		return ScopeCheck{}, failure("invalid_response")
	}
	p := ScopeCheck{State: "granted"}
	for _, scope := range required {
		if scope == "offline_access" {
			continue
		}
		if slices.Contains(granted, scope) {
			p.Granted = append(p.Granted, scope)
		} else {
			p.Missing = append(p.Missing, scope)
		}
	}
	if len(p.Missing) > 0 {
		p.State = "missing"
	}
	return p, nil
}

func parseUserScopes(data []byte, required []string) (ScopeCheck, error) {
	var wire struct {
		OK      *bool    `json:"ok"`
		Granted []string `json:"granted"`
		Missing []string `json:"missing"`
		Error   string   `json:"error"`
	}
	if decode(data, &wire) != nil || wire.OK == nil {
		return ScopeCheck{}, failure("invalid_response")
	}
	if wire.Error == "not_logged_in" || wire.Error == "no_token" {
		return ScopeCheck{}, failure("credential_unavailable")
	}
	if wire.Error != "" || *wire.OK != (len(wire.Missing) == 0) {
		return ScopeCheck{}, failure("invalid_response")
	}
	seen := map[string]bool{}
	for _, scope := range append(slices.Clone(wire.Granted), wire.Missing...) {
		if seen[scope] || !slices.Contains(required, scope) {
			return ScopeCheck{}, failure("invalid_response")
		}
		seen[scope] = true
	}
	if len(seen) != len(required) {
		return ScopeCheck{}, failure("invalid_response")
	}
	p := ScopeCheck{State: "granted", Granted: wire.Granted, Missing: wire.Missing}
	if !*wire.OK {
		p.State = "missing"
	}
	return p, nil
}

func (c *Client) inspectRenewal(ctx context.Context, account platform.AccountIdentity) ScopeCheck {
	data, err := c.run(ctx, "auth", "status", "--json")
	if err != nil {
		return ScopeCheck{State: "unchecked", ReasonCode: ErrorCode(err)}
	}
	var wire struct {
		AppID      string `json:"appId"`
		Identities struct {
			User struct {
				OpenID           string `json:"openId"`
				TokenStatus      string `json:"tokenStatus"`
				RefreshExpiresAt string `json:"refreshExpiresAt"`
			} `json:"user"`
		} `json:"identities"`
	}
	if decode(data, &wire) != nil {
		return ScopeCheck{State: "unchecked", ReasonCode: "invalid_response"}
	}
	u := wire.Identities.User
	if !validAppID(wire.AppID) || !strings.HasPrefix(u.OpenID, "ou_") {
		return ScopeCheck{State: "unchecked", ReasonCode: "invalid_response"}
	}
	if "lark:open_id:"+wire.AppID != account.ID.Namespace || u.OpenID != account.ID.Value {
		return ScopeCheck{State: "unchecked", ReasonCode: "identity_mismatch"}
	}
	if u.TokenStatus != "valid" && u.TokenStatus != "needs_refresh" {
		return ScopeCheck{State: "unchecked", ReasonCode: "credential_unavailable"}
	}
	// v1.0.99 emits refreshExpiresAt only when a refresh token actually exists.
	if u.RefreshExpiresAt == "" {
		return ScopeCheck{State: "missing", ReasonCode: "refresh_token_missing"}
	}
	expires, err := time.Parse(time.RFC3339, u.RefreshExpiresAt)
	if err != nil {
		return ScopeCheck{State: "unchecked", ReasonCode: "invalid_response"}
	}
	if !expires.After(time.Now()) {
		return ScopeCheck{State: "missing", ReasonCode: "refresh_token_expired"}
	}
	return ScopeCheck{State: "granted"}
}

func permissionCapabilities(p PermissionCheck, goos, pinReason string) []Capability {
	result := []Capability{}
	for _, d := range CapabilityDependencies() {
		v := Capability{Name: d.Name, State: "ready", EvidenceState: "not_required"}
		for _, scope := range d.Scopes {
			if slices.Contains(p.Application.Missing, scope) {
				v.MissingApplicationScopes = append(v.MissingApplicationScopes, scope)
			}
			if slices.Contains(p.User.Missing, scope) {
				v.MissingUserScopes = append(v.MissingUserScopes, scope)
			}
		}
		switch {
		case d.RequiresPin && goos != "darwin" && (goos != "linux" || !p.AccountFixed):
			v.State, v.ReasonCode = "unsupported", "account_pinning_unavailable"
		case len(v.MissingApplicationScopes) > 0:
			v.State, v.ReasonCode, v.NextAction = "blocked", "application_scopes_missing", "configure_application"
		case p.Application.State != "granted" && p.Application.State != "missing" && d.Name != "token.renew":
			v.State, v.ReasonCode, v.NextAction = "unchecked", p.Application.ReasonCode, "retry_check"
		case len(v.MissingUserScopes) > 0:
			v.State, v.ReasonCode, v.NextAction = "blocked", "user_scopes_missing", "authorize_user"
		case p.User.State != "granted" && p.User.State != "missing":
			v.State, v.ReasonCode, v.NextAction = "unchecked", p.User.ReasonCode, "retry_check"
		case d.Name == "token.renew" && p.Renewal.State != "granted":
			v.State, v.ReasonCode, v.NextAction = "unchecked", p.Renewal.ReasonCode, "retry_check"
			if p.Renewal.State == "missing" {
				v.State, v.NextAction = "blocked", "authorize_user"
			}
		case d.RequiresPin && !p.AccountFixed:
			v.State, v.ReasonCode, v.NextAction = "unchecked", pinReason, "revalidate_account"
		}
		result = append(result, v)
	}
	return result
}
