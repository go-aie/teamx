package room

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestScionSelectionShortCLIShapeBeforeIO(t *testing.T) {
	base := []string{"member", "notifications", "--scion-from-selection", strings.Repeat("a", 32), "--result-version", "1", "--source-seq", "9", "--notification-version", "0"}
	for _, extra := range [][]string{
		{"--platform-id", ""}, {"--platform-version", "0"}, {"--operation-id", ""}, {"--scion-repository", "other/repo"},
		{"--from-selection", strings.Repeat("b", 32)}, {"--selection-operation-id", ""}, {"--selection-result-version", "0"},
		{"--notification-channel", "messages"}, {"--notification-config", "{}"}, {"--project-id", "7"}, {"--add-chat-id", "oc_group"},
		{"--scion-backfill-seconds", "0", "--scion-backfill-start", "2026-12-01T00:00:00Z"},
	} {
		t.Run(extra[0], func(t *testing.T) {
			err := runPlatformMemberCLI(t.Context(), append(append([]string{}, base...), extra...), io.Discard, io.Discard, func(string) string { t.Fatal("invalid combination reached context"); return "" }, nil)
			if !errors.Is(err, ErrRequest) {
				t.Fatal(err)
			}
		})
	}
	for _, index := range []int{2, 4, 6, 8} {
		args := append(append([]string{}, base[:index]...), base[index+2:]...)
		err := runPlatformMemberCLI(t.Context(), args, io.Discard, io.Discard, func(string) string { t.Fatal("missing field reached context"); return "" }, nil)
		if !errors.Is(err, ErrRequest) {
			t.Fatal(args, err)
		}
	}
}

func TestScionSelectionShortCLIHelpCapability(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		d := builtin.Definition()
		if !enabled {
			d.Sources[0].Application.LegacyMember.SelectionPatch = nil
			g := *d.Guidance
			g.MemberExamples = g.MemberExamples[:2]
			d.Guidance = &g
		}
		catalog, err := platforms.NewCatalog(func() platforms.Definition { return d })
		if err != nil {
			t.Fatal(err)
		}
		for _, flags := range [][]string{{"--provider", "scion", "--help"}, {"--help", "--provider", "scion"}, {"--help-all"}} {
			var out bytes.Buffer
			err = runPlatformMemberCLIWithCatalog(t.Context(), append([]string{"member", "notifications"}, flags...), &out, &out, func(string) string { t.Fatal("help read environment"); return "" }, nil, catalog)
			if err != nil || strings.Contains(out.String(), "--scion-from-selection") != enabled || strings.Contains(out.String(), "--result-version") != enabled {
				t.Fatal(err, out.String())
			}
		}
	}
}
