package gitlab

import (
	_ "embed"

	"github.com/go-aie/teamx/guidance"
)

//go:embed guidance/SKILL.md
var toolSkill string

//go:embed guidance/restricted.md
var restrictedSkill string

//go:embed guidance/managed-send.md
var managedSend string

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
		{Action: "notifications", Summary: "Apply confirmed project/filter; account and operation IDs are derived: omit their flags. Enable activity only if requested.", Args: []string{"--gitlab-from-selection", "PICK_ID", "--result-version", "RESULT_VERSION", "--source-seq", "SEQ", "--notification-version", "N", "--events-enabled", "true"}},
		{Action: "notifications", Summary: "Enable personal to-dos only; false disables this source only.", Args: []string{"--platform-id", "ID", "--platform-version", "V", "--notification-version", "N", "--operation-id", "STEP_ID", "--source-seq", "SEQ", "--todos-enabled", "true"}},
		{Action: "notifications", Summary: "Receive activity for the exact verified project.", Args: []string{"--platform-id", "ID", "--platform-version", "V", "--notification-version", "N", "--operation-id", "STEP_ID", "--source-seq", "SEQ", "--events-enabled", "true", "--project-id", "PROJECT_ID", "--project-path", "namespace/project"}},
		{Action: "tool", Summary: "Initial tool setup for the exact verified account; saved grants can later use the short switch.", Args: []string{"--platform-id", "ID", "--platform-version", "V", "--operation-id", "TOOL_STEP_ID", "--source-seq", "SEQ", "--enabled", "true"}},
	}, Label: "GitLab", Summary: "个人待办、项目 Issue／MR 进展与已授权的项目操作。", Onboarding: &guidance.Onboarding{Label: "接入 GitLab", Request: "帮我接入GitLab"}, Setup: map[string]string{
		"configuration": setupConfiguration,
		"notifications": setupNotifications,
		"tools":         setupTools,
		"selection":     setupSelection,
	}}
}

func toolGuidance() *guidance.Tool {
	v := guidance.ToolText{Skill: toolSkill + "\n" + managedSend, Workflow: `Managed project issue/MR/work item comments/replies: actions resolve/execute --tool {{ENTRY}} --request JSON. Reuse a verified target and valid contract; a full project issue/MR/work item/comment URL needs no native ID lookup or Workspace. For text/image sending guidance, read tools skill {{ENTRY}} --topic managed-send directly; no complete-Skill read first. Omit --topic for development/review/merge guidance. Execute once, report the receipt; unknown: actions read --id ORIGINAL_ID, never resend. Native CLI: tools run {{ENTRY}} ... .`}
	v.Topics = map[string]string{"managed-send": managedSend + "\nFor development, exact-version review, merge or other authorized operations, the complete tools skill {{ENTRY}} remains available."}
	v.ActionHelp = map[string]string{"resolve": resolveHelp, "execute": executeHelp}
	r := v
	r.Skill = restrictedSkill + "\n" + managedSend
	r.Workflow = "Managed comments/replies: actions resolve/execute --tool {{ENTRY}} --request JSON. Read tools skill {{ENTRY}} --topic managed-send directly when guidance is missing; reuse verified targets/contracts. Repository operations are unavailable. Unknown: actions read --id ORIGINAL_ID, never resend."
	r.Topics = map[string]string{"managed-send": restrictedSkill + "\n" + managedSend}
	return &guidance.Tool{Default: v, Restricted: &r}
}
