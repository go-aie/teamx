package architecture_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestReferenceAndWorkspaceConsumersDoNotImportNativeProviders(t *testing.T) {
	for _, name := range []string{"platform_references.go", "platform_reference_runtime.go", "platform_account_reference.go", "platform_binding_evidence.go", "platform_inbox_admission.go", "platform_action_diagnostics.go", "platform_capability_types.go", "tools_capability_configuration.go", "tool_entries.go", "workspace_adapters.go", "workspace_platforms.go", "workspace_platform_runtime.go", "workspace_git_cli.go", "workspace_preparation.go", "workspace_backend_config.go", "workspace_git_managed.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../room", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p, "/builtinplatforms/") || p == "github.com/go-aie/teamx/internal/platform/lark" || p == "github.com/go-aie/teamx/internal/platform/gitlab" || p == "github.com/go-aie/teamx/internal/platform/scion" || p == "github.com/go-aie/teamx/internal/workspace/scion" {
				t.Errorf("%s imports native implementation %s", name, p)
			}
		}
	}
}

// Migrated read families use selected declarations and share account admission.
// Remaining M2c authorization/settings paths are audited separately on completion.
func TestSelectedLarkReadConsumersHaveNoNativeImports(t *testing.T) {
	for _, name := range []string{"platform_tool_read_routes.go", "platform_directory.go", "platform_account_query.go", "actions_agent_view.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../room", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p, "/builtinplatforms/") || strings.HasPrefix(p, "github.com/go-aie/teamx/internal/platform/lark") {
				t.Errorf("%s imports native implementation %s", name, p)
			}
		}
	}
}
