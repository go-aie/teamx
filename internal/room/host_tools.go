package room

import (
	"fmt"
	"strings"
)

// Selected once by deployment assembly. Shared hosts constrain filesystem
// operations and resource use; platform availability belongs to the catalog.
type hostToolPolicy struct{ restricted bool }

func deploymentHostTools(mode string) (hostToolPolicy, error) {
	switch mode {
	case "", "personal":
		return hostToolPolicy{}, nil
	case "multi-user":
		return hostToolPolicy{restricted: true}, nil
	default:
		return hostToolPolicy{}, fmt.Errorf("unsupported deployment mode")
	}
}

func (p hostToolPolicy) checkRepository(w *workspaceConfig) error {
	if p.restricted && w != nil && (w.Repository != nil || w.Binding != nil) {
		return hostToolUnavailable("managed_repository")
	}
	return nil
}

func hostToolUnavailable(capability string) error {
	return invalidField("capability", capability+" is not available in this deployment")
}

// Defense for old clients and routes that predate catalog contributions. Local
// input, matters, calendar, files and model operations keep their own owners.
func (p hostToolPolicy) checkHTTP(path string) error {
	if !p.restricted {
		return nil
	}
	if path == "/v1/members/computer" || path == "/v1/computer" || strings.HasPrefix(path, "/v1/computer/") {
		return hostToolUnavailable("computer")
	}
	return nil
}

const sharedToolsContract = "shared-api"

const sharedScionSkill = `# Scion

Use the exact enabled ENTRY with its selected Space connection. Commands run in
a private directory, without a work copy. Name the repository with --repo OWNER/REPO.
Use native --help for the pinned scn syntax. Remote issue and review commands,
whoami, and repo ls/info/rules are available. Host paths, -C, clone/import and
work-copy commands are unavailable; --suggest - reads stdin instead of a file.
Native account permissions still apply. Tool access does not authorize publishing;
follow the user's requested scope. After interruption check the original remote
result before retrying a write. Never search credentials or switch accounts.
Open Issue creation notifications use the normal member settings and Inbox.
`

const sharedGitLabSkill = `# GitLab

Use the exact bound ENTRY and its selected account. The existing CLI supports
tools run ENTRY api ENDPOINT --method METHOD [-f key=value | -F key=value]
[--input -] [--paginate], plus work-items and issue discussions extensions.
Use explicit project IDs/paths; read tools run ENTRY --help for current flags.
Files must be supplied through stdin. Repository commands, host overrides and
repository placeholders are unavailable. For managed comments/replies, use
TeamX actions resolve/execute/status and their existing authorization/receipt
workflow (actions --help); preserve the original action ID after interruption.
Never switch connections or retry an unconfirmed write without checking it.
`

func (p hostToolPolicy) resourceLimits(l executionResourceLimits) executionResourceLimits {
	if p.restricted {
		for _, entry := range []struct {
			value    *int
			fallback int
		}{
			{&l.Spaces, 64}, {&l.ActiveSpaces, 16}, {&l.SpacesPerUser, 16}, {&l.ActiveSpacesPerUser, 8},
			{&l.Sessions, 32}, {&l.SessionsPerUser, 8}, {&l.SessionsPerSpace, 4},
		} {
			if *entry.value == 0 {
				*entry.value = entry.fallback
			}
		}
	}
	return l
}
