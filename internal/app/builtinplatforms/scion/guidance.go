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
	return &guidance.Platform{MemberExamples: []guidance.MemberExample{
		{Action: "notifications", Summary: "Enable the confirmed repository using the exact observed notification version (0 only when absent).", Args: []string{"--platform-id", "ID", "--platform-version", "V", "--notification-version", "N", "--operation-id", "STEP_ID", "--source-seq", "SEQ", "--enabled", "true", "--scion-repository", "OWNER/REPO", "--scion-object-type", "issue", "--scion-backfill-start", "RFC3339"}},
		{Action: "tool", Summary: "Initial tool setup for the exact verified account; saved grants can later use the short switch.", Args: []string{"--platform-id", "ID", "--platform-version", "V", "--operation-id", "TOOL_STEP_ID", "--source-seq", "SEQ", "--enabled", "true"}},
		{Action: "notifications", Summary: "Apply the human-confirmed Scion repository choice with the original observed notification version (explicit 0 if absent); the CLI derives the account, repository and stable operation ID.", Args: []string{"--scion-from-selection", "PICK_ID", "--result-version", "RESULT_VERSION", "--source-seq", "SEQ", "--notification-version", "N", "--enabled", "true"}},
	}, Label: "Scion", Summary: "仓库工作项通知与已授权的仓库工具。", Onboarding: &guidance.Onboarding{Label: "接入 Scion", Request: "帮我接入Scion"}, Setup: map[string]string{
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
