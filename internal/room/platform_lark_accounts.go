package room

import (
	"context"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/larkauth"
)

// The account family consumes only this native contract; its DTOs stay owned
// by Lark. Other native consumers migrate in their respective batches.
type larkAccountRuntime interface {
	Discover(context.Context, string, string) (larkauth.Discovery, error)
	Verify(context.Context, platform.CLIProfile) (platform.Validation, error)
	CheckPermissions(context.Context, platform.CLIProfile, platform.AccountIdentity) (larkauth.PermissionCheck, error)
}

func (m *roomManager) larkAccounts() (larkAccountRuntime, error) {
	r, ok := m.connectionProviders["lark"].Runtime.Native.(larkAccountRuntime)
	if !ok || r == nil {
		return nil, ErrRequest
	}
	return r, nil
}

// Temporary assembly bridge for the remaining legacy chat-picker
// and UI consumers. This aliases the selected factory, never another resource.
func (m *roomManager) bindLarkNativeConsumers() {
	m.larkClients = nil
	if r, ok := m.connectionProviders["lark"].Runtime.Native.(interface{ Clients() *lark.ClientFactory }); ok {
		m.larkClients = r.Clients()
	}
}

func (m *roomManager) larkSupportsPin() bool {
	r, ok := m.connectionProviders["lark"].Runtime.Native.(interface{ SupportsPin() bool })
	return ok && r.SupportsPin()
}
