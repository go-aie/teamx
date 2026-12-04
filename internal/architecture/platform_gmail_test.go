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

func TestRoomProductionHasNoGmailImplementationImports(t *testing.T) {
	entries, err := os.ReadDir("../room")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../room", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(p, "github.com/go-aie/teamx/internal/platform/gmail") || strings.HasPrefix(p, "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail") {
				t.Errorf("%s imports %s", name, p)
			}
		}
	}
}
