// Package opencsg contributes the optional OpenCSG Auto provider.
package opencsg

import (
	_ "embed"

	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/modelrouting"
	targets "github.com/go-aie/teamx/internal/opencsg"
)

//go:embed provider.mjs
var provider string

func Extension() extension.Extension {
	return extensions.ModelRouting("opencsg-auto", modelrouting.Plugin{
		ID: "llm-opencsg-auto", Ready: "teamxRoutingReady", Source: provider, FailurePrefix: "OPENCSG_AUTO_",
		Protocol: "openai-completions", ModelID: "auto", BaseURL: targets.GatewayBaseURL,
		Profiles: []modelrouting.Profile{{Value: "economy", Label: "经济"}, {Value: "balanced", Label: "均衡"}, {Value: "quality", Label: "高质量"}},
	})
}
