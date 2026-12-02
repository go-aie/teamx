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
	for _, name := range []string{"platform_references.go", "platform_reference_runtime.go", "platform_lark_references.go", "platform_lark_self_send.go", "platform_lark_conversation.go", "platform_action_diagnostics.go", "platform_lark_tools.go", "tools_lark_configuration.go", "tool_entries.go", "workspace_adapters.go", "workspace_platforms.go", "workspace_platform_runtime.go", "workspace_git_cli.go", "workspace_scion.go", "workspace_git_managed.go"} {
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
