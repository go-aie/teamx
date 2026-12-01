package room

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type scionReadRuntime interface {
	ListRepositories(context.Context, scion.NativeExecute, scion.QueryScope, string, string) (scion.RepositoryPage, error)
	PrepareCredentials(context.Context, platforms.ConnectionEnvironment, registry.Account, tool.Definition, string) (map[string]string, error)
	NativeErrorCode(int, []byte) string
}

func (m *roomManager) scionReads() (scionReadRuntime, error) {
	r, ok := m.connectionProviders["scion"].Runtime.Native.(scionReadRuntime)
	if !ok || r == nil {
		return nil, ErrRequest
	}
	return r, nil
}
