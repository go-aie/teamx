package room

import (
	"context"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/larkauth"
)

// The selected native factory retains its original account queues and gates.
type larkAuthorizationRuntime interface {
	larkAccountRuntime
	Login(context.Context, platform.CLIProfile, func(string, string)) (larkauth.LoginResult, error)
	Logout(context.Context, platform.CLIProfile) error
	ConfigureApplication(context.Context, string, string, func(larkauth.SetupProgress)) (larkauth.SetupResult, error)
}

func (m *roomManager) larkAuthorization() (larkAuthorizationRuntime, error) {
	r, ok := m.connectionProviders["lark"].Runtime.Native.(larkAuthorizationRuntime)
	if !ok || r == nil {
		return nil, ErrRequest
	}
	return r, nil
}
