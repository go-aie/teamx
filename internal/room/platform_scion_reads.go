package room

import (
	"context"

	scionsettings "github.com/go-aie/teamx/internal/platform/scion/settings"
	sciontypes "github.com/go-aie/teamx/internal/platform/scion/types"
)

type scionReadRuntime interface {
	ListRepositories(context.Context, scionsettings.NativeExecute, scionsettings.QueryScope, string, string) (sciontypes.RepositoryPage, error)
}

func (m *roomManager) scionReads() (scionReadRuntime, error) {
	r, ok := m.connectionProviders["scion"].Runtime.Native.(scionReadRuntime)
	if !ok || r == nil {
		return nil, ErrRequest
	}
	return r, nil
}
