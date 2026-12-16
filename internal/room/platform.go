package room

import (
	"context"
	"path/filepath"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Static composition points are independent: a provider can offer platforms,
// notification sources or tools without implementing the other capabilities.
type connectionProvider struct {
	LoginConnect         *platforms.LoginConnect
	BrowserAuthorization *platforms.BrowserAuthorization
	OAuthSetup           *platforms.OAuthSetup
	Profile              platforms.ProfileRuntime
	Capability           platforms.CapabilityRuntime
	Directory            platforms.DirectoryRuntime
	Queries              map[string]platforms.AccountQueryFunc
	Authorization        *platforms.Authorization
	Runtime              platforms.ConnectionRuntime
	LegacyIdentity       func(string, platform.Validation) (platform.AccountIdentity, bool)
	Normalize            func(name, origin string) (string, string, error)
	ValidProfile         func(string, platform.CLIProfile) bool
	ValidMemberAccount   func(registry.Account) bool
	VerifyProfile        func(context.Context, string, platform.CLIProfile) platform.Validation
}

func (m *roomManager) initPlatform() {
	if m.platformCatalog == nil {
		m.platformCatalog = m.store.catalog
		if m.platformCatalog == nil {
			m.platformCatalog = emptyPlatformCatalog()
		}
	}
	m.bindPlatformConnections()
	m.platforms = registry.New(registry.Store{
		Path: filepath.Join(m.store.dir, "platform-connections.json"),
		Check: func(writing bool) error {
			if writing && m.closing {
				return ErrClosing
			}
			return m.store.check(writing)
		},
		Save: m.store.save,
		Changed: func() {
			m.updates.mark(uiUpdate{Topic: "platforms"})
			m.updates.markSubscribedRooms("tools", "notifications", "interactions", "workspace")
		},
	}, func(name, provider, origin string) (string, string, error) {
		adapter, ok := m.connectionProviders[provider]
		if !ok || adapter.Normalize == nil {
			return "", "", registry.ErrRequest
		}
		return adapter.Normalize(name, origin)
	}, m.platformCatalog.Types())
	m.platforms.SetIdentityResolver(func(provider, origin string, v platform.Validation) (platform.AccountIdentity, bool) {
		a := m.connectionProviders[provider]
		if a.LegacyIdentity == nil {
			return v.Account, v.Account.Valid()
		}
		return a.LegacyIdentity(origin, v)
	})
	m.platforms.SetProfileSupport(func(provider string) bool {
		a := m.connectionProviders[provider]
		return a.VerifyProfile != nil
	}, func(provider, origin string, p platform.CLIProfile) bool {
		a, ok := m.connectionProviders[provider]
		return ok && a.ValidProfile != nil && a.ValidProfile(origin, p)
	}, func(ctx context.Context, provider, origin string, p platform.CLIProfile) platform.Validation {
		a := m.connectionProviders[provider]
		if a.VerifyProfile == nil {
			return platform.Validation{Status: "failed", CheckedAt: time.Now().UTC(), ErrorCode: "invalid_response"}
		}
		return a.VerifyProfile(ctx, origin, p)
	})
	schemas := map[string]registry.OAuthSchema{}
	for p, c := range m.connectionProviders {
		if c.Authorization != nil {
			schemas[p] = c.Authorization.Schema
		}
		if c.BrowserAuthorization != nil {
			schemas[p] = c.BrowserAuthorization.Schema
		}
	}
	m.platforms.SetOAuthSchemas(schemas)
	m.store.catalog = m.platformCatalog
	m.initPlatformNotifications()
	m.initPlatformReferences()
}

func staticConnectionProvider(c *platforms.Connection) connectionProvider {
	return connectionProvider{LoginConnect: c.LoginConnect, BrowserAuthorization: c.BrowserAuthorization, OAuthSetup: c.OAuthSetup, Authorization: c.Authorization, ValidMemberAccount: c.ValidMemberAccount, Normalize: c.Normalize, LegacyIdentity: c.LegacyIdentity, ValidProfile: c.ValidProfile}
}

func (m *roomManager) bindPlatformConnections() {
	if m.connectionProviders == nil {
		m.connectionProviders = make(map[string]connectionProvider)
		for _, definition := range m.platformCatalog.Definitions() {
			if definition.Connection == nil {
				continue
			}
			c := definition.Connection
			adapter := staticConnectionProvider(c)
			if c.Bind != nil {
				adapter.Runtime = c.Bind()
				if c.BrowserAuthorization != nil {
					adapter.Runtime.BrowserAuthorization = c.BrowserAuthorization.New(adapter.Runtime)
				}
				if c.Authentication != nil {
					adapter.Runtime.Authentication = c.Authentication.New()
				}
				if adapter.Runtime.VerifyIdentity != nil {
					verify := adapter.Runtime.VerifyIdentity
					adapter.VerifyProfile = func(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
						return verify(ctx, m.platformExecutionEnvironment(), origin, p)
					}
				}
			}
			if definition.ProfileAuthorization != nil {
				adapter.Profile = definition.ProfileAuthorization.Bind(adapter.Runtime)
			}
			if definition.Capabilities != nil {
				adapter.Capability = definition.Capabilities.Bind(adapter.Runtime)
			}
			if definition.Directory != nil {
				adapter.Directory = definition.Directory.Bind(adapter.Runtime)
			}
			if definition.Queries != nil {
				adapter.Queries = make(map[string]platforms.AccountQueryFunc)
				for _, op := range definition.Queries.Operations {
					adapter.Queries[op.OperationID] = op.Bind(adapter.Runtime)
				}
			}
			m.connectionProviders[definition.Type.Provider] = adapter
		}
	}
}
