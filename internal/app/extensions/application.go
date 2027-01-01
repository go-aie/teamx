package extensions

import (
	"fmt"

	"github.com/go-aie/teamx/internal/app/deployment"
)

// Application is internal. Public tool declarations cannot install password,
// login or credential handlers by choosing a built-in extension name.
func Application(name string, provider deployment.Catalog) Extension {
	return Extension{Name: name, application: &provider}
}

func (e Extension) contributeApplication(c *deployment.Catalog) error {
	p := e.application
	if p == nil {
		switch e.Name {
		case "auth-local", "auth-opencsg", "model-gateway-opencsg":
			return fmt.Errorf("reserved application extension: %s", e.Name)
		}
		return nil
	}
	if len(p.PluginIDs()) != 1 || len(e.Tools)+len(e.Accounts)+len(e.Notifications)+len(e.platforms) != 0 || e.routing != nil {
		return fmt.Errorf("expected one application contribution: %s", e.Name)
	}
	switch e.Name {
	case "auth-local":
		if p.Local != nil && c.Local == nil {
			c.Local = p.Local
			return nil
		}
	case "auth-opencsg":
		a := p.External
		if a.Provider == "opencsg" && a.Resolve != nil && a.DisplayName != "" && c.External.Resolve == nil {
			c.External = a
			return nil
		}
	case "model-gateway-opencsg":
		g := p.Gateway
		if g.Provider == "opencsg" && g.Open != nil && g.Preset != nil && g.ValidKey != nil && g.ValidateOrigin != nil && g.BaseURL != "" && c.Gateway.Open == nil {
			c.Gateway = g
			return nil
		}
	}
	return fmt.Errorf("invalid or duplicate application contribution: %s", e.Name)
}

func Deployment(c *Composition) deployment.Catalog { return c.deployment }

// Only the historical boot.Run supplies implicit providers. Keep the caller's
// composition immutable, even when reused by the exact-selection entry.
func WithLegacyDeployment(c *Composition, defaults deployment.Catalog) *Composition {
	if c == nil || len(c.deployment.PluginIDs()) != 0 {
		return c
	}
	copy := *c
	copy.deployment = defaults
	return &copy
}
