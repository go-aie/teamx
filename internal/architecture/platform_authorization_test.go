package architecture_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Authorization owners consume pure provider values and selected drivers. The
// native factory bridge still serves notification/action/attachment consumers.
func TestAuthorizationConsumersDoNotImportNativeProviders(t *testing.T) {
	paths := []string{
		"platform_lark_auth.go", "platform_lark_setup.go", "platform_lark_authorization.go", "platform_lark_authorization_runtime.go",
		"platform_scion_auth.go", "platform_scion_authorization_runtime.go", "platform_scion_accounts.go",
		"platform_gitlab_auth.go", "platform_gitlab_setup.go", "platform_gitlab_authorization_runtime.go", "platform_gitlab_applications.go",
		"platform_oauth.go", "platform_connect_gitlab.go", "platform_connect_lark.go", "platform_connect_interaction.go", "platform_connect_store.go",
		"space_server.go", "service_config.go", "service_gitlab.go", "gitlab_service_applications.go", "gitlab_service_applications_cli.go",
	}
	for _, name := range paths {
		path := filepath.Join("../room", name)
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p, "/builtinplatforms/") || p == "github.com/go-aie/teamx/internal/platform/lark" || p == "github.com/go-aie/teamx/internal/platform/scion" || p == "github.com/go-aie/teamx/internal/platform/gitlab" || p == "github.com/go-aie/teamx/internal/platform/gitlaboauth" {
				t.Errorf("%s imports native implementation %s", name, p)
			}
		}
	}
}
