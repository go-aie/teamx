package architecture_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestNotificationConsumersDoNotImportNativeProviders(t *testing.T) {
	for _, name := range []string{
		"platform_notifications.go", "platform_notification_bindings.go", "notification_runtime_host.go", "platform_notification_application.go", "platform_notification_recovery.go", "platform_notification_execution.go",
		"platform_notification_channel.go", "platform_notification_group.go", "platform_notification_ranges.go", "platform_notification_settings.go",
		"platform_onboarding_settings.go",
		"platform_notifications_http.go", "platform_member_group.go", "platform_member_store.go", "member_notifications_upgrade.go", "platform_member_repository.go", "notification_workspace.go", "ui_update_notifications.go",
	} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../room", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p, "/builtinplatforms/") || p == "github.com/go-aie/teamx/internal/platform/lark" || strings.HasPrefix(p, "github.com/go-aie/teamx/internal/platform/gitlab") || p == "github.com/go-aie/teamx/internal/platform/scion" {
				t.Errorf("%s imports native notification implementation %s", name, p)
			}
		}
	}
}
