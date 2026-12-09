// Package scion assembles the existing scion capabilities without starting resources.
package scion

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Definition declares static capabilities; it does not access accounts or start queries.
func Definition() platforms.Definition {
	return platforms.Definition{
		Collaboration: taskSource(),
		Queries:       repositoryQueries(),
		Workspace:     workspaceApplication(),
		Selection:     selection(),
		Guidance:      platformGuidance(),
		Type:          platform.TypeDefinition{Provider: "scion", ToolType: "scion", NotificationChannels: []string{"workitems"}},
		Sources:       []platforms.Source{{ID: scion.WorkitemsSourceID, Application: notificationApplication(), BindExecution: BindExecution, New: func() notification.Source { return &scion.Source{} }, Bind: BindRuntime}},
		Notifications: scion.NotificationCapabilities(),
		Connection:    &platforms.Connection{Authentication: &platforms.Authentication{New: newAuthentication, Actions: []string{"discover", "login", "logout", "status", "cancel"}}, ValidMemberAccount: validMemberAccount, Bind: BindConnection, Normalize: registry.Normalize, ValidProfile: func(_ string, p platform.CLIProfile) bool { return scion.ValidProfile(p) }},
		Tool: &platforms.Tool{Process: processAdapter(), Guidance: toolGuidance(), Executable: "teamx-scion", OverrideEnvironment: "TEAMX_SCION_BIN", Definition: tool.Definition{
			Name: "scion", Description: "Scion native repository and Review CLI; uses account permissions", Version: "scn " + scion.CLIVersion, Provider: "scion",
			Environment: map[string]string{"SCION_ENDPOINT": "instance", "SCION_HUB": "instance", "SCION_CREDENTIALS_FILE": "credentials_file", "SCION_CREDENTIALS": "credential_mode", "SCION_NO_DAEMON": "no_daemon", "SCION_CONFIG_FILE": "config_file"},
		}},
	}
}
