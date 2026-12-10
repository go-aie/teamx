package room

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestLarkSelectionShortCLIShapeBeforeIO(t *testing.T) {
	base := []string{"member", "notifications", "--lark-from-selection", strings.Repeat("a", 32), "--result-version", "1", "--source-seq", "9", "--notification-version", "0", "--lark-selection-mode", "add"}
	for _, extra := range [][]string{
		{"--platform-id", ""}, {"--platform-version", "0"}, {"--operation-id", ""},
		{"--add-chat-id", "oc_other"}, {"--remove-chat-id", "oc_other"}, {"--group-chat-id", ""}, {"--group-scope", "all"},
		{"--private-chat-id", "oc_other"}, {"--private-scope", "all"}, {"--group-message-mode", "all"},
		{"--from-selection", strings.Repeat("b", 32)}, {"--scion-from-selection", strings.Repeat("b", 32)},
		{"--selection-operation-id", ""}, {"--selection-result-version", "0"},
		{"--notification-channel", "messages"}, {"--notification-config", "{}"}, {"--project-id", "7"},
		{"--group-enabled", "false"}, {"--lark-selection-mode", ""}, {"--lark-selection-mode", "guess"},
		{"--result-version", "0"}, {"--result-version", "2"}, {"--source-seq", "0"}, {"--lark-from-selection", ""},
	} {
		t.Run(strings.Join(extra, " "), func(t *testing.T) {
			err := runPlatformMemberCLI(t.Context(), append(append([]string{}, base...), extra...), io.Discard, io.Discard, func(string) string { t.Fatal("invalid combination reached context"); return "" }, nil)
			if !errors.Is(err, ErrRequest) {
				t.Fatal(err)
			}
		})
	}
	for _, index := range []int{2, 4, 6, 8, 10} {
		args := append(append([]string{}, base[:index]...), base[index+2:]...)
		err := runPlatformMemberCLI(t.Context(), args, io.Discard, io.Discard, func(string) string { t.Fatal("missing field reached context"); return "" }, nil)
		if !errors.Is(err, ErrRequest) {
			t.Fatal(args, err)
		}
	}
}

func TestLarkSelectionShortCLIHelpCapability(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		d := builtin.Definition()
		if !enabled {
			d.Sources[0].Application.Range.SelectionPatch = nil
			g := *d.Guidance
			g.MemberExamples = g.MemberExamples[:2]
			d.Guidance = &g
		}
		catalog, err := platforms.NewCatalog(func() platforms.Definition { return d })
		if err != nil {
			t.Fatal(err)
		}
		for _, flags := range [][]string{{"--provider", "lark", "--help"}, {"--help", "--provider", "lark"}, {"--help-all"}} {
			var out bytes.Buffer
			err = runPlatformMemberCLIWithCatalog(t.Context(), append([]string{"member", "notifications"}, flags...), &out, &out, func(string) string { t.Fatal("help read environment"); return "" }, nil, catalog)
			for _, name := range []string{"--lark-from-selection", "--lark-selection-mode", "--result-version"} {
				if err != nil || strings.Contains(out.String(), name) != enabled {
					t.Fatal(name, err, out.String())
				}
			}
		}
	}
	for _, provider := range []string{"", "scion", "gitlab", "gmail"} {
		args := []string{"member", "notifications", "--help"}
		if provider != "" {
			args = append(args, "--provider", provider)
		}
		var out bytes.Buffer
		if err := runPlatformMemberCLI(t.Context(), args, &out, &out, func(string) string { t.Fatal("help read environment"); return "" }, nil); err != nil || strings.Contains(out.String(), "--lark-from-selection") {
			t.Fatal(err, out.String())
		}
	}
}
