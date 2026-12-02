package architecture_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestSavedInputConsumersDoNotImportNativePlatforms(t *testing.T) {
	for _, name := range []string{"storage.go", "platform_saved_inputs.go", "notification_views.go", "platform_notification_capabilities.go", "shared_inbox.go", "shared_input_reader.go", "input_stream_storage.go", "input_stream_sources.go", "input_stream_body.go", "followups_entry.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../room", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p, "/builtinplatforms/") || p == "github.com/go-aie/teamx/internal/platform/gitlab" || p == "github.com/go-aie/teamx/internal/platform/lark" || p == "github.com/go-aie/teamx/internal/platform/scion" {
				t.Errorf("%s imports native saved-content implementation %s", name, p)
			}
		}
	}
}
