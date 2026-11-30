package scion

import (
	_ "embed"

	"github.com/go-aie/teamx/guidance"
)

//go:embed guidance/SKILL.md
var toolSkill string

//go:embed guidance/restricted.md
var restrictedSkill string

//go:embed guidance/configuration.md
var setupConfiguration string

//go:embed guidance/notifications.md
var setupNotifications string

//go:embed guidance/tools.md
var setupTools string

//go:embed guidance/selection.md
var setupSelection string

func platformGuidance() *guidance.Platform {
	return &guidance.Platform{Label: "Scion", Summary: "仓库工作项通知与已授权的仓库工具。", Onboarding: &guidance.Onboarding{Label: "接入 Scion", Request: "帮我接入Scion"}, Setup: map[string]string{
		"configuration": setupConfiguration,
		"notifications": setupNotifications,
		"tools":         setupTools,
		"selection":     setupSelection,
	}}
}

func toolGuidance() *guidance.Tool {
	v := guidance.ToolText{Skill: toolSkill}

	r := v
	r.Skill = restrictedSkill
	return &guidance.Tool{Default: v, Restricted: &r}
}
