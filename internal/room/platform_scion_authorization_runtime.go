package room

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type scionAuthorizationRuntime interface {
	Login(context.Context, platforms.ConnectionEnvironment, string, string, platform.Secret, tool.Definition) (platform.CLIProfile, platform.Validation, error)
	Logout(platforms.ConnectionEnvironment, string, platform.CLIProfile) error
}

func (m *roomManager) scionAuthorization() (scionAuthorizationRuntime, error) {
	r, ok := m.connectionProviders["scion"].Runtime.Native.(scionAuthorizationRuntime)
	if !ok || r == nil {
		return nil, ErrRequest
	}
	return r, nil
}
