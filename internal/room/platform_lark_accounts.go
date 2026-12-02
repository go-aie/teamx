package room

import (
	"context"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/larkauth"
)

// The account family consumes Lark-owned pure authorization values. The
// selected runtime retains its native factory and request queues.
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

// A display-only observation of the same selected runtime; never probes a program.
func (m *roomManager) larkManagedProgram() bool {
	r, ok := m.connectionProviders["lark"].Runtime.Native.(interface{ ManagedProgram() bool })
	return ok && r.ManagedProgram()
}

func (m *roomManager) larkSupportsPin() bool {
	r, ok := m.connectionProviders["lark"].Runtime.Native.(interface{ SupportsPin() bool })
	return ok && r.SupportsPin()
}
