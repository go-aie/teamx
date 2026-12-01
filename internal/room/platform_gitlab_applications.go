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

// The user lifecycle and this final grant write share the user directory gate.
// Disabling a user cannot interleave between its final check and activation of
// a grant. No network call or application lookup runs inside this callback.
func (m *roomManager) withGitLabGrantOwnerLocked(owner string, commit func() error) error {
	a := m.config.access
	if a == nil {
		return commit()
	}
	subject := a.subject()
	if owner != "" && owner != subject.UserID {
		return ErrIdentity
	}
	if a.revoked.Load() {
		return ErrIdentity
	}
	users := a.authority().users
	if users == nil {
		if _, err := a.authorizeSpace(subject, a.space.SpaceID); err != nil {
			return err
		}
		return commit()
	}
	users.mu.Lock()
	defer users.mu.Unlock()
	if users.failed || a.revoked.Load() || a.identity == nil || a.identity.Space.Status != "active" || a.identity.Space.ID != a.space.SpaceID || a.space.OwnerUserID != subject.UserID || a.identity.Space.OwnerUserID != subject.UserID {
		return ErrIdentity
	}
	for _, entry := range users.saved.Users {
		if entry.ID == subject.UserID && entry.Status == "active" && entry.AuthVersion == subject.AuthVersion {
			return commit()
		}
	}
	return ErrIdentity
}
