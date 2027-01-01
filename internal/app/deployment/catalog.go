// Package deployment selects trusted login and personal gateway capabilities.
// Resolution only handles public parameters. The host binds private files once
// at startup, after validating the selection.
package deployment

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/authn"
	"github.com/go-aie/teamx/internal/modelrouting"
)

type VerifyPassword func(password, digest string) bool
type OpenProvider func(secret string) (authn.Provider, error)

type External struct {
	Provider, DisplayName string
	Resolve               func(issuer, clientID string) (authority string, open OpenProvider, err error)
}

type GatewaySource interface {
	GatewayAPIKey(context.Context, authn.Identity, string) (string, error)
}

// The trusted destination and credential format apply to existing keys even
// when the deployment no longer requests new ones.
type Gateway struct {
	Provider, BaseURL string
	Preset            func(modelID string) agent.ModelConfig
	ValidKey          func(string) bool
	ValidateOrigin    func(string) error
	Open              func(origin string) (GatewaySource, error)
}

func (g Gateway) Matches(base string) bool {
	return g.BaseURL != "" && modelrouting.MatchBase(base, g.BaseURL)
}

type Catalog struct {
	Local    VerifyPassword
	External External
	Gateway  Gateway
}

type Selection struct {
	Local                            VerifyPassword
	Provider, Authority, DisplayName string
	Open                             OpenProvider
	Gateway                          Gateway
}

func (s Selection) Source(installation string) [2]string {
	if s.Local != nil {
		return [2]string{"local", installation}
	}
	return [2]string{s.Provider, s.Authority}
}

func (c Catalog) Resolve(provider, issuer, clientID, hubOrigin string) (Selection, error) {
	s := Selection{Provider: provider, Gateway: c.Gateway}
	switch {
	case provider == "local" && c.Local != nil:
		s.Local = c.Local
	case provider != "" && provider != "local" && provider == c.External.Provider && c.External.Resolve != nil:
		authority, open, err := c.External.Resolve(issuer, clientID)
		if err != nil {
			return Selection{}, fmt.Errorf("deployment.authentication: %w", err)
		}
		if authority == "" || open == nil {
			return Selection{}, errors.New("deployment.authentication: external identity source or provider missing")
		}
		s.Authority, s.Open, s.DisplayName = authority, open, c.External.DisplayName
	default:
		return Selection{}, errors.New("deployment.authentication.provider requires an explicit supported authentication provider")
	}
	if hubOrigin != "" {
		g := s.Gateway
		if !s.SupportsGateway() || g.Open == nil || g.ValidateOrigin == nil {
			return Selection{}, errors.New("deployment.authentication.hub_origin requires a compatible personal gateway and login provider")
		}
		if err := g.ValidateOrigin(hubOrigin); err != nil {
			return Selection{}, fmt.Errorf("deployment.authentication.hub_origin: %w", err)
		}
	}
	return s, nil
}

func (s Selection) SupportsGateway() bool {
	return s.Open != nil && s.Provider == s.Gateway.Provider && s.Gateway.ValidKey != nil && s.Gateway.BaseURL != ""
}

// PluginIDs describes the actual factories, independent of extension names,
// deployment parameters and whether a particular Home enables them.
func (c Catalog) PluginIDs() []string {
	ids := []string{}
	if c.Local != nil {
		ids = append(ids, "teamx/auth/local")
	}
	if c.External.Resolve != nil {
		ids = append(ids, "teamx/auth/"+c.External.Provider)
	}
	if c.Gateway.Open != nil {
		ids = append(ids, "teamx/model-gateway/"+c.Gateway.Provider)
	}
	return ids
}
