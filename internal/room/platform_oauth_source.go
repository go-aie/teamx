package room

import (
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func (m *roomManager) sourceApplications(provider string) registry.OAuthApplicationSource {
	a := m.connectionProviders[provider].Runtime.OAuthAccess
	if !a.Complete() {
		return registry.UnavailableOAuthApplications{}
	}
	return a.Applications(m.config.applicationSource(provider), m.platforms.Load)
}

func (m *roomManager) currentSourceApplicationLocked(provider string, app registry.OAuthApplication) (registry.OAuthApplication, error) {
	a := m.connectionProviders[provider].Runtime.OAuthAccess
	if !a.Complete() {
		return registry.OAuthApplication{}, ErrRequest
	}
	return a.CurrentApplication(m.sourceApplications(provider), app)
}

func (m *roomManager) sourceAccount(file registry.Snapshot, record registry.Record) (registry.Account, platform.Secret, error) {
	if a := m.connectionProviders[record.Provider].Runtime.OAuthAccess; a != nil {
		if !a.Complete() {
			return registry.Account{}, platform.Secret{}, ErrRequest
		}
		return a.Account(file, record)
	}
	return registry.ResolveAccessAccount(file, record)
}

// Pure setup/login planning receives metadata for its selected provider. Token
// material remains with the admitted lease/exchange and original grant writer.
func oauthPlanningSnapshot(file registry.Snapshot, provider, owner string) registry.Snapshot {
	out := registry.Snapshot{Version: file.Version, InstallationID: file.InstallationID}
	credentials, applications := map[string]bool{}, map[string]bool{}
	for _, record := range file.Platforms {
		if record.Provider == provider {
			out.Platforms = append(out.Platforms, record)
			credentials[record.CredentialID] = true
		}
	}
	for _, credential := range file.OAuthCredentials {
		if credentials[credential.ID] {
			credential.AccessToken, credential.RefreshToken = "", ""
			out.OAuthCredentials = append(out.OAuthCredentials, credential)
			applications[credential.ApplicationID] = true
		}
	}
	for _, application := range file.OAuthApplications {
		if applications[application.ID] {
			out.OAuthApplications = append(out.OAuthApplications, application)
		}
	}
	for _, candidate := range file.OAuthClientImports {
		if candidate.ActorID == owner && (candidate.ReplacesApplicationID == "" || applications[candidate.ReplacesApplicationID]) {
			out.OAuthClientImports = append(out.OAuthClientImports, candidate)
		}
	}
	return out
}

func (c serviceConfig) applicationSource(provider string) registry.OAuthApplicationSource {
	return c.applicationSources[provider]
}

// Assembly supplies sources by provider; a selected application cannot borrow
// another provider's deployment credentials or application authority.
func (c *serviceConfig) setApplicationSource(provider string, source registry.OAuthApplicationSource) {
	next := make(map[string]registry.OAuthApplicationSource, len(c.applicationSources)+1)
	for id, value := range c.applicationSources {
		next[id] = value
	}
	next[provider] = source
	c.applicationSources = next
}
