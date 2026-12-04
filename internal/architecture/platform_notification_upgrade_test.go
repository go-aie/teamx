package architecture_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestPlatformUpgradeConsumersDoNotImportNativePlatforms(t *testing.T) {
	for _, name := range []string{"member_notifications_upgrade.go", "legacy_notification_upgrade.go", "notifications_upgrade_cli.go", "platform_notification_upgrade.go", "input_upgrade.go", "input_upgrade_legacy.go", "input_upgrade_notices.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../room", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p, "/builtinplatforms/") || p == "github.com/go-aie/teamx/internal/platform/gitlab" || p == "github.com/go-aie/teamx/internal/platform/lark" || p == "github.com/go-aie/teamx/internal/platform/scion" || p == "github.com/go-aie/teamx/internal/platform/gitlaboauth" {
				t.Errorf("%s imports native upgrade implementation %s", name, p)
			}
		}
	}
}
