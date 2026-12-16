package scion

import (
	"context"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func loginConnect() *platforms.LoginConnect {
	return &platforms.LoginConnect{
		InteractionKind: "scion_login",
		InvalidField:    invalidLoginField,
		ValidAccount: func(a platform.AccountIdentity) bool {
			return a.Valid() && a.Provider == "scion" && a.ID.Namespace == "scion:subject" && a.Tenant == (platform.ExternalID{})
		},
		Prepare: prepareLogin,
		Settle: func(e platforms.ConnectionEnvironment, id, owner string, publish bool) error {
			return scion.SettlePending(e.DataRoot, id, owner, publish)
		},
	}
}

func invalidLoginField(in platforms.ConnectionInput) string {
	switch {
	case in.Intent != "" && in.Intent != "connect":
		return "intent"
	case in.Notifications != nil:
		return "notifications"
	case in.OnlyPlatform:
		return "only_platform"
	case in.ApplicationID != "":
		return "application_id"
	case in.AccountUsername != "":
		return "account_username"
	case in.PlatformID != "" && !tool.OpaqueID(in.PlatformID):
		return "platform_id"
	case (in.PlatformID == "") != (in.PlatformVersion == 0):
		return "platform_version"
	case strings.TrimSpace(in.Name) != in.Name:
		return "name"
	}
	if in.Origin != "" {
		name, origin, err := registry.Normalize(in.Name, in.Origin)
		if err != nil || name != in.Name || origin != in.Origin {
			return "origin"
		}
	}
	return ""
}

func prepareLogin(r platforms.ConnectionRuntime, e platforms.ConnectionEnvironment, origin, id, owner string, pat platform.Secret) (platforms.LoginAttempt, error) {
	a, ok := r.Authentication.(*authentication)
	if !ok || r.Program == nil {
		return platforms.LoginAttempt{}, registry.ErrRequest
	}
	execution, err := r.Program(e, nil)
	if err != nil {
		return platforms.LoginAttempt{}, authFailure("cli_unavailable")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pruneLocked()
	if !a.hasCapacityLocked() {
		return platforms.LoginAttempt{}, registry.ErrCapacity
	}
	a.connecting++
	return platforms.LoginAttempt{
		Release: func() { a.mu.Lock(); a.connecting--; a.mu.Unlock() },
		Run: func(ctx context.Context) (platform.CLIProfile, platform.Validation, error) {
			ctx, cancel := context.WithTimeout(ctx, loginTimeout)
			defer cancel()
			p, v, err := scion.LoginPending(ctx, e.DataRoot, origin, id, owner, pat, execution)
			pat = platform.Secret{}
			if err != nil && err.Error() == "credential_rejected" {
				err = &platforms.AuthenticationFailure{Code: "credential_rejected", Message: "Scion rejected the credential"}
			}
			return p, v, err
		},
	}, nil
}
