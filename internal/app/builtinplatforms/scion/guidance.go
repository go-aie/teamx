package scion

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/go-aie/teamx/guidance"
)

//go:embed guidance/SKILL.md
var toolSkill string

//go:embed guidance/managed-code.md
var managedCodeSkill string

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
	v := guidance.ToolText{Skill: toolSkill, Topics: map[string]string{"managed-code": managedCodeSkill}, Workflow: "For explicit code_policy Assignments, read tools skill {{ENTRY}} --topic managed-code directly. Ordinary Rooms use the native Skill; help never grants execution authority."}

	r := v
	r.Skill = restrictedSkill
	return &guidance.Tool{Default: v, Restricted: &r}
}

// Native-write help is scoped to the requested operation. The complete managed
// workflow remains a separately declared topic, never copied into every reply.
func managedNativeHelp(path []string, entry string) string {
	if len(path) == 0 || (path[0] == "pr" || path[0] == "review") && (len(path) == 1 || path[1] == "ls" || path[1] == "list" || path[1] == "show" || path[1] == "diff") {
		return fmt.Sprintf("Managed code commands on the bound Workspace: status, diff, log, commit.\nRead PRs with tools run %s pr list, pr show NUMBER or pr diff NUMBER.\nUse collaboration submit_delivery --help for delivery. TeamX owns PR writes.\nWorkflow: tools skill %s --topic managed-code\n", entry, entry)
	}
	next := "Read the prepared Assignment and its stage before changing the work copy; use collaboration status --assignment ID."
	switch path[0] {
	case "review", "pr":
		path = append([]string{"pr"}, path[1:]...)
		next = "Use collaboration submit_delivery --help for one worker report; the service creates or updates the original PR."
		if len(path) > 1 {
			switch path[1] {
			case "land":
				next = "Lead: use collaboration merge --help for an explicitly authorized merge of the saved PR."
			case "approve", "close", "comment", "verdict", "checks":
				next = "Lead: use collaboration acceptance --help for independent conclusions and collaboration finish --help for managed handoff/completion."
			}
		}
	case "land", "push":
		next = "Worker: use collaboration submit_delivery --help with the exact authored version and evidence, then end the turn. For a saved legacy publication, see collaboration publish --help and preserve the original request."
	case "branch":
		next = "The original preparation owns the fixed task branch; do not create/move its pointer. Worker delivery uses collaboration submit_delivery --help; legacy requests retain publish --help."
	case "issue":
		next = "The service owns native claims and responsibility. Technical handoff/completion uses collaboration finish --help; operator settlement/release uses collaboration stop --help."
	}
	return fmt.Sprintf("Managed Scion code_policy help: %s\nRepository, account and Workspace are already bound; the native write remains service owned.\n%s\nRead that TeamX command's help for its exact current contract. Help grants no current tool, phase, merge or completion authority.\nBound query: \"$TEAMX_CLI\" tools run %s pr list (also pr show NUMBER and pr diff NUMBER)\nWorkflow: \"$TEAMX_CLI\" tools skill %s --topic managed-code\nA local parameter rejection is not evidence of Hub failure. Preserve original operation IDs/body/revision after response loss; unknown writes require original-intent operator read-only reconcile.\n", strings.Join(path, " "), next, entry, entry)
}
