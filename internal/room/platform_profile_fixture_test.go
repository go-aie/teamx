package room

import (
	"context"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/larkauth"
	"github.com/go-aie/teamx/internal/platform/permission"
)

type larkAccountRuntime interface {
	Discover(context.Context, string, string) (larkauth.Discovery, error)
	Verify(context.Context, platform.CLIProfile) (platform.Validation, error)
	CheckPermissions(context.Context, platform.CLIProfile, platform.AccountIdentity) (larkauth.PermissionCheck, error)
}

func (m *roomManager) larkAccounts() (larkAccountRuntime, error) {
	r, ok := m.connectionProviders["lark"].Runtime.Native.(larkAccountRuntime)
	if !ok {
		return nil, ErrRequest
	}
	return r, nil
}
func (m *roomManager) larkAuthorization() (platforms.ProfileRuntime, error) {
	return m.profileRuntime("lark")
}
func (m *roomManager) applyLarkAccountCheckLocked(p platform.CLIProfile, a platform.AccountIdentity, c *permission.PermissionCheck) error {
	return m.applyAccountCheckLocked("lark", p, a, c)
}
func validLarkConnectInput(in platformConnectInput) bool {
	return defaultPlatformCatalog().ProfileAuthorization("lark").ValidInput(in)
}
func validLarkConnect(op platformConnectOperation) bool {
	return defaultPlatformCatalog().ProfileAuthorization("lark").ValidState(profileConnectionEvidence(op))
}
func validLarkAuthorizationTargets(op platformConnectOperation) bool { return validLarkConnect(op) }
func larkConnectOrigin() string                                      { return defaultPlatformCatalog().ProfileAuthorization("lark").Origin }
func connectOrigin(in platformConnectInput) string {
	if app := defaultPlatformCatalog().ProfileAuthorization(in.Provider); app != nil {
		return app.Origin
	}
	return in.Origin
}
func connectOperationOrigin(op platformConnectOperation) string {
	if op.ConfiguredOrigin != "" {
		return op.ConfiguredOrigin
	}
	return connectOrigin(op.Input)
}

func (m *roomManager) larkManagedProgram() bool { return m.profileManagedProgram("lark") }
