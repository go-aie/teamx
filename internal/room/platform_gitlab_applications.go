package room

import (
	"github.com/go-aie/teamx/internal/platform/registry"
)

func (m *roomManager) gitlabApplications() registry.OAuthApplicationSource {
	accounts, err := m.gitlabAccounts()
	if err != nil {
		return registry.UnavailableOAuthApplications{}
	}
	return accounts.Applications(m.config.gitlabApplications, m.platforms.Load)
}

// Discovery overlays public application metadata in memory only. Grant reads
// and writes continue to use the original Space snapshot and its writer.
func (m *roomManager) gitlabDiscoveryLocked(file registry.Snapshot) (registry.Snapshot, error) {
	apps, err := m.gitlabApplications().Applications()
	if err != nil {
		return file, err
	}
	file.OAuthApplications = apps
	return file, nil
}
func (m *roomManager) currentGitLabApplicationLocked(saved registry.OAuthApplication) (registry.OAuthApplication, error) {
	accounts, err := m.gitlabAccounts()
	if err != nil {
		return registry.OAuthApplication{}, err
	}
	return accounts.CurrentApplication(m.gitlabApplications(), saved)
}

func (m *roomManager) gitlabEnabled() bool {
	_, disabled := m.gitlabApplications().(registry.UnavailableOAuthApplications)
	return !disabled
}
