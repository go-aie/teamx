package architecture_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAttachmentConsumersDoNotImportNativePlatforms(t *testing.T) {
	for _, name := range []string{"notification_images.go", "platform_attachments.go", "notification_materials.go", "dsh_materials.go", "mcp_inbox.go", "input_stream_reader.go", "input_stream_room.go", "history_materials.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("../room", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(p, "/builtinplatforms/") || p == "github.com/go-aie/teamx/internal/platform/lark" || p == "github.com/go-aie/teamx/internal/platform/gitlab" || p == "github.com/go-aie/teamx/internal/platform/scion" {
				t.Errorf("%s imports native implementation %s", name, p)
			}
		}
	}
}
