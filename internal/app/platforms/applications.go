package platforms

import "github.com/go-aie/teamx/internal/platform/registry"

// OAuthApplications supplies the existing hosted application control plane.
// Catalog construction only copies these callbacks; Open runs at service startup.
type OAuthApplications struct {
	Open    func(registry.ApplicationStore) (registry.OAuthApplicationCatalog, error)
	Prepare func(registry.Application, string) registry.Application
}

func (c *Catalog) OAuthApplications(provider string) *OAuthApplications {
	if c == nil {
		return nil
	}
	for _, d := range c.definitions {
		if d.Type.Provider == provider && d.OAuthApplications != nil {
			v := *d.OAuthApplications
			return &v
		}
	}
	return nil
}
