package room

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	scion "github.com/go-aie/teamx/internal/platform/scionauth"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type scionAccountRuntime interface {
	Program(platforms.ConnectionEnvironment, *platform.CLIProfile) (tool.Definition, error)
	Discover(context.Context, platforms.ConnectionEnvironment, string, tool.Definition) (scion.Discovery, error)
}

func (m *roomManager) scionAccounts() (scionAccountRuntime, error) {
	a, ok := m.connectionProviders["scion"].Runtime.Native.(scionAccountRuntime)
	if !ok || a == nil {
		return nil, ErrRequest
	}
	return a, nil
}
