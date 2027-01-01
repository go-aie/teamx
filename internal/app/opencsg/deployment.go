// Package opencsg adapts OpenCSG login and personal model provisioning to TeamX.
package opencsg

import (
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/authn"
	"github.com/go-aie/teamx/internal/authn/opencsg"
	targets "github.com/go-aie/teamx/internal/opencsg"
)

func Login() deployment.External {
	return deployment.External{Provider: "opencsg", DisplayName: "OpenCSG", Resolve: func(issuer, clientID string) (string, deployment.OpenProvider, error) {
		issuer = strings.TrimRight(issuer, "/")
		if err := opencsg.ValidateClient(issuer, clientID); err != nil {
			return "", nil, err
		}
		return issuer, func(secret string) (authn.Provider, error) {
			return opencsg.NewRenewable(issuer, clientID, secret, nil)
		}, nil
	}}
}

func Gateway() deployment.Gateway {
	return deployment.Gateway{
		Provider: "opencsg", BaseURL: targets.GatewayBaseURL,
		ValidateOrigin: opencsg.ValidateHubOrigin, ValidKey: opencsg.ValidGatewayKey,
		Open: func(origin string) (deployment.GatewaySource, error) { return opencsg.NewOAuthGateway(origin, nil) },
		Preset: func(id string) agent.ModelConfig {
			m := agent.ModelConfig{Protocol: "openai-completions", ModelID: id}
			if id == "deepseek-v4.1-flash-1017" {
				m.InputModalities = []string{"text", "image"}
				m.ContextWindow, m.MaxTokens = dsh.DefaultContextWindow, dsh.DefaultMaxTokens
				m.ReasoningEffort = "off"
				m.Compat.SupportsDeveloperRole = new(false)
			}
			return m
		},
	}
}
