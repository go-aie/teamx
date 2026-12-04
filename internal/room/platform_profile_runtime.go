package room

import "github.com/go-aie/teamx/internal/app/platforms"

func (m *roomManager) profileRuntime(provider string) (platforms.ProfileRuntime, error) {
	r := m.connectionProviders[provider].Profile
	if r.Discover == nil || r.Verify == nil || r.CheckPermissions == nil || r.Login == nil || r.Logout == nil || r.ConfigureApplication == nil {
		return r, ErrRequest
	}
	return r, nil
}

func (m *roomManager) profileManagedProgram(provider string) bool {
	r := m.connectionProviders[provider].Profile
	return r.ManagedProgram != nil && r.ManagedProgram()
}

func (m *roomManager) profileAccounts(provider string) (platforms.ProfileRuntime, error) {
	r := m.connectionProviders[provider].Profile
	if r.Discover == nil || r.Verify == nil || r.CheckPermissions == nil {
		return r, ErrRequest
	}
	return r, nil
}
