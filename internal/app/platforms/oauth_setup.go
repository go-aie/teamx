package platforms

import (
	"encoding/json"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// OAuthSetup describes the existing application setup actions. All callbacks
// are pure except the host's exact import operation, executed by its writer.
type OAuthSetup struct {
	UnavailableGuidance string
	Impact              func(registry.Snapshot, string, registry.OAuthApplication, ...bool) ([]registry.Record, error)
	Prefix              string
	Parse               func(json.RawMessage) (OAuthSetupRequest, error)
	Apply               func(string, any, OAuthSetupHost) (any, error)
	Redirect            func(string) (string, error)
}
type OAuthSetupRequest struct {
	ServiceEpoch string
	Caller       identity.Caller
	Native       any
}
type OAuthSetupHost struct {
	Snapshot                             registry.Snapshot
	Source                               registry.OAuthApplicationSource
	Redirect                             string
	Import                               func(string, registry.OAuthClientImport) (string, error)
	Uses                                 []OAuthSetupUse
	References                           func([]registry.Record) ([]AuthenticationImpact, error)
	Request, Conflict, Busy, Unavailable error
}

func (c *Catalog) OAuthSetupRoute(path string) (string, string, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Connection == nil || d.Connection.OAuthSetup == nil {
				continue
			}
			for _, action := range []string{"prepare", "initialize", "applications"} {
				if path == d.Connection.OAuthSetup.Prefix+action {
					return d.Type.Provider, action, true
				}
			}
		}
	}
	return "", "", false
}

type OAuthSetupUse struct{ Origin, ClientID, ImportID, ApplicationID string }
