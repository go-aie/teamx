package lark

import (
	_ "embed"

	"github.com/go-aie/teamx/guidance"
)

//go:embed guidance/SKILL.md
var toolSkill string

//go:embed guidance/configuration.md
var setupConfiguration string

//go:embed guidance/notifications.md
var setupNotifications string

//go:embed guidance/tools.md
var setupTools string

//go:embed guidance/selection.md
var setupSelection string

//go:embed guidance/action-resolve.md
var resolveHelp string

//go:embed guidance/action-execute.md
var executeHelp string

func platformGuidance() *guidance.Platform {
	return &guidance.Platform{MemberExamples: []guidance.MemberExample{
		{Action: "notifications", Summary: "Add a verified group, preserving the other saved settings.", Args: []string{"--platform-id", "ID", "--platform-version", "V", "--notification-version", "N", "--operation-id", "STEP_ID", "--source-seq", "SEQ", "--add-chat-id", "CHAT_ID"}},
		{Action: "tool", Summary: "Initial tool setup for the exact verified account; saved grants can later use the short switch.", Args: []string{"--platform-id", "ID", "--platform-version", "V", "--operation-id", "TOOL_STEP_ID", "--source-seq", "SEQ", "--enabled", "true"}},
		{Action: "notifications", Summary: "Add confirmed card groups with the original notification observation; preserve unrelated settings.", Args: []string{"--lark-from-selection", "PICK_ID", "--result-version", "RESULT_VERSION", "--source-seq", "SEQ", "--notification-version", "N", "--lark-selection-mode", "add"}},
	}, Label: "飞书", Summary: "会话消息、文档读取与已授权的消息发送。", Onboarding: &guidance.Onboarding{Label: "接入飞书", Request: "帮我接入飞书"}, Setup: map[string]string{
		"configuration": setupConfiguration,
		"notifications": setupNotifications,
		"tools":         setupTools,
		"selection":     setupSelection,
	}}
}

func toolGuidance() *guidance.Tool {
	v := guidance.ToolText{Skill: toolSkill, Workflow: `Managed sends/replies: actions resolve/execute --tool {{ENTRY}} --request JSON. Reuse a verified target and valid contract; read the Skill when workflow guidance is missing. Current message content/context: tools run {{ENTRY}} read. Document URL: tools run {{ENTRY}} docs fetch --url URL (no saved refs required). Unknown: actions read --id ORIGINAL_ID, never resend.`}

	v.ActionHelp = map[string]string{"resolve": resolveHelp, "execute": executeHelp}
	return &guidance.Tool{Default: v}
}
