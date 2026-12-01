package architecture_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Selection persistence/lifecycle/CLI and member admission consume selected
// contracts. Provider-native objects and query rules belong to their factories;
// Workspace and credential owners are checked in their respective families.
func TestSelectionConsumersDoNotImportNativeProviders(t *testing.T) {
	paths, err := filepath.Glob("../room/platform_selection*.go")
	if err != nil {
		t.Fatal(err)
	}
	paths = append(paths, "../room/platform_member_accounts.go", "../room/platform_operation_summary.go")
	checked := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, i := range f.Imports {
			imported, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			for _, prefix := range []string{"github.com/go-aie/teamx/internal/app/builtinplatforms/", "github.com/go-aie/teamx/builtin/platforms", "github.com/go-aie/teamx/internal/platform/lark", "github.com/go-aie/teamx/internal/platform/gitlab", "github.com/go-aie/teamx/internal/platform/scion"} {
				if strings.HasPrefix(imported, prefix) {
					t.Errorf("%s imports native provider %s", path, imported)
				}
			}
		}
	}
	if checked < 5 {
		t.Fatal("selection consumers not inspected")
	}
}
