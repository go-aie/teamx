package architecture_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// M2a includes pure native value packages: their algorithms and Go type methods
// must not reenter Room through a supposedly harmless alias.
func TestRoomProductionHasNoScionImplementationImports(t *testing.T) {
	entries, err := os.ReadDir("../room")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../room", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			for _, prefix := range []string{"github.com/go-aie/teamx/internal/platform/scion", "github.com/go-aie/teamx/internal/workspace/scion", "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"} {
				if strings.HasPrefix(path, prefix) {
					t.Errorf("%s imports %s", name, path)
				}
			}
		}
	}
}
