package room

// Restricted deployments reuse the selected Workspace and account capabilities.
// Admission requires the registered owner and verified execution assembly;
// availability is never a mutable Space setting.
func (m *roomManager) collaborationProviderAvailable(provider string) bool {
	if !m.config.hostTools.restricted {
		return true
	}
	source, ok := m.platformCatalog.TaskSource(provider)
	return m.config.execution != nil &&
		m.config.ownerUserID != "" &&
		ok && source.Claims != nil && source.Deliveries != nil && source.WorkspaceVersion != nil &&
		m.workspaceProviderAvailable(provider)
}
