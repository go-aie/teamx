// Package opencsg supplies the trusted personal gateway and Hub client.
package opencsg

import (
	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/authn/opencsg/gateway"
	targets "github.com/go-aie/teamx/internal/opencsg"
)

func Extension() extension.Extension {
	return extensions.Application("model-gateway-opencsg", deployment.Catalog{Gateway: Gateway()})
}

func Gateway() deployment.Gateway {
	return deployment.Gateway{
		Provider: "opencsg", BaseURL: targets.GatewayBaseURL,
		ValidateOrigin: gateway.ValidateHubOrigin, ValidKey: gateway.ValidGatewayKey,
		Open: func(origin string) (deployment.GatewaySource, error) { return gateway.NewOAuthGateway(origin, nil) },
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
