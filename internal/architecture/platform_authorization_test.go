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
		"platform_profile_authorization.go", "platform_profile_setup.go", "platform_profile_grant.go", "platform_profile_runtime.go",
		"platform_authentication.go",
		"platform_browser_authorization.go", "platform_browser_grant.go", "platform_authorization_callbacks.go", "platform_oauth_source.go", "platform_oauth_setup.go",
		"platform_oauth.go", "platform_connect_source.go", "platform_connect_profile.go", "platform_connect_interaction.go", "platform_connect_store.go",
		"platform_account_oauth.go", "platform_connect_native.go",
		"space_server.go", "service_config.go", "service_applications.go", "application_catalogs.go", "application_management_cli.go",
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
			if strings.Contains(p, "/builtinplatforms/") || p == "github.com/go-aie/teamx/internal/platform/lark" || p == "github.com/go-aie/teamx/internal/platform/scion" || p == "github.com/go-aie/teamx/internal/platform/gitlab" || strings.HasPrefix(p, "github.com/go-aie/teamx/internal/platform/gitlab") {
				t.Errorf("%s imports native implementation %s", name, p)
			}
		}
	}
}
