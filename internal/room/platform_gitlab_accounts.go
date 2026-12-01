package room

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

type gitlabAccountRuntime interface {
	CurrentApplication(registry.OAuthApplicationSource, registry.OAuthApplication) (registry.OAuthApplication, error)
	Applications(registry.OAuthApplicationSource, func() (registry.Snapshot, error)) registry.OAuthApplicationSource
	Account(registry.Snapshot, registry.Record) (registry.Account, platform.Secret, error)
	Program(platforms.ConnectionEnvironment) (string, error)
}

func (m *roomManager) gitlabAccounts() (gitlabAccountRuntime, error) {
	a, ok := m.connectionProviders["gitlab"].Runtime.Native.(gitlabAccountRuntime)
	if !ok || a == nil {
		return nil, ErrRequest
	}
	return a, nil
}
func (m *roomManager) gitlabAccount(file registry.Snapshot, c registry.Record) (registry.Account, platform.Secret, error) {
	a, err := m.gitlabAccounts()
	if err != nil {
		return registry.Account{}, platform.Secret{}, err
	}
	return a.Account(file, c)
}
