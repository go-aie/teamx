// Package extensions bridges public declarations to the single application catalog.
package extensions

import (
	"fmt"
	"slices"

	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/modelrouting"
	internalplatform "github.com/go-aie/teamx/internal/platform"
	internalnotification "github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
	"github.com/go-aie/teamx/platform"
	"github.com/go-aie/teamx/platform/account"
	"github.com/go-aie/teamx/platform/notification"
)

// Extension is a pure declaration. Full built-in platform contributions remain
// opaque; external authors declare only the account/tool/source contracts they use.
type Extension struct {
	Accounts      []account.Declaration
	Name          string
	Tools         []platform.Tool
	Notifications []notification.Provider
	platforms     []platforms.Factory
	routing       *modelrouting.Plugin
	application   *deployment.Catalog
}

// Composition is an immutable checked selection. It owns no runtime resources.
type Composition struct {
	catalog    *platforms.Catalog
	names      []string
	routing    modelrouting.Plugin
	deployment deployment.Catalog
}

// Platform is used by built-in adapters without exposing their internal
// notification, image or action contracts in the public author API.
func Platform(name string, factory platforms.Factory) Extension {
	return Extension{Name: name, platforms: []platforms.Factory{factory}}
}

// Only built-in adapters can supply executable provider code.
func ModelRouting(name string, p modelrouting.Plugin) Extension {
	p.Profiles = slices.Clone(p.Profiles)
	return Extension{Name: name, routing: &p}
}

func Routing(c *Composition) modelrouting.Plugin {
	p := c.routing
	p.Profiles = slices.Clone(p.Profiles)
	return p
}

func Compose(extensions ...Extension) (*Composition, error) {
	names := make(map[string]bool)
	var factories []platforms.Factory
	var tools []platforms.Tool
	var selected []string
	var routing modelrouting.Plugin
	var app deployment.Catalog
	for _, e := range extensions {
		if !tool.ValidName(e.Name) || names[e.Name] {
			return nil, fmt.Errorf("invalid or duplicate extension: %q", e.Name)
		}
		if err := e.contributeApplication(&app); err != nil {
			return nil, err
		}
		if e.routing != nil {
			if routing.ID != "" {
				return nil, fmt.Errorf("duplicate model routing extension: %s", e.Name)
			}
			routing = *e.routing
			if routing.ID == "" || routing.Source == "" || routing.Ready == "" || routing.BaseURL == "" || routing.Protocol != "openai-completions" || routing.ModelID == "" || len(routing.Profiles) == 0 || routing.FailurePrefix == "" {
				return nil, fmt.Errorf("invalid model routing extension: %s", e.Name)
			}
		}
		names[e.Name] = true
		selected = append(selected, e.Name)
		factories = append(factories, e.platforms...)
		for _, declaration := range e.Accounts {
			d := accountDefinition(declaration)
			factories = append(factories, func() platforms.Definition { return d })
		}
		for _, provider := range e.Notifications {
			if len(provider.Sources) == 0 {
				return nil, fmt.Errorf("%s: notification sources missing", provider.Provider)
			}
			d := platforms.Definition{Guidance: provider.Guidance, Type: internalplatform.TypeDefinition{Provider: provider.Provider},
				Notifications: internalnotification.Capabilities{Input: provider.Input, Project: provider.Project}}
			for _, source := range provider.Sources {
				if source.Bind == nil {
					return nil, fmt.Errorf("%s: notification runtime binding missing", provider.Provider)
				}
				d.Type.NotificationChannels = append(d.Type.NotificationChannels, source.ID.Channel)
				d.Sources = append(d.Sources, platforms.Source{ID: source.ID, New: source.New, Bind: source.Bind})
			}
			factories = append(factories, func() platforms.Definition { return d })
		}
		for _, t := range e.Tools {
			tools = append(tools, platforms.Tool{Guidance: t.Guidance, Executable: t.Executable, Definition: tool.Definition{
				Name: t.Name, Description: t.Description, Version: t.Version,
			}})
		}
	}
	if app.Gateway.Provider != "" && app.Gateway.Provider != app.External.Provider {
		return nil, fmt.Errorf("personal gateway requires a matching login provider")
	}
	catalog, err := platforms.NewCatalogWithTools(tools, factories...)
	if err != nil {
		return nil, err
	}
	return &Composition{catalog: catalog, names: selected, routing: routing, deployment: app}, nil
}

func Names(c *Composition) []string { return append([]string{}, c.names...) }

// Catalog is deliberately an internal free function, not a public method on
// Composition: external authors never need to name internal platform types.
func Catalog(c *Composition) (*platforms.Catalog, error) {
	if c == nil || c.catalog == nil {
		return nil, fmt.Errorf("extension composition missing; use extension.Compose")
	}
	return c.catalog, nil
}
