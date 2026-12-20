package room

func (in collaborationSelection) repositoryProvider() string {
	if in.CodePolicy != nil {
		return in.CodePolicy.Bindings.Repository.Repository.Provider
	}
	return in.Root.Provider
}

// Restricted deployments reuse the selected Workspace and account capabilities.
// Admission requires the registered owner and verified execution assembly;
// availability is never a mutable Space setting.
func (m *roomManager) collaborationProviderAvailable(provider string) bool {
	return m.collaborationRuntimeAvailable() && (!m.config.hostTools.restricted || m.workspaceProviderAvailable(provider))
}

func (m *roomManager) collaborationRuntimeAvailable() bool {
	return !m.config.hostTools.restricted || m.config.execution != nil && m.config.ownerUserID != ""
}
