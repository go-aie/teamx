package room

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestGitLabSelectionShortCLIShapeBeforeIO(t *testing.T) {
	base := []string{"member", "notifications", "--gitlab-from-selection", strings.Repeat("a", 32), "--result-version", "1", "--source-seq", "9", "--notification-version", "0"}
	for _, extra := range [][]string{
		{"--platform-id", ""}, {"--platform-version", "0"}, {"--operation-id", ""},
		{"--project-id", "7"}, {"--project-path", "team/project"}, {"--event-type", ""},
		{"--from-selection", strings.Repeat("b", 32)}, {"--scion-from-selection", strings.Repeat("b", 32)}, {"--lark-from-selection", strings.Repeat("b", 32)},
		{"--selection-operation-id", ""}, {"--selection-result-version", "0"}, {"--notification-channel", "messages"}, {"--notification-config", "{}"},
		{"--private-enabled", "true"}, {"--scion-object-type", "issue"},
		{"--result-version", "0"}, {"--result-version", "2"}, {"--source-seq", "0"}, {"--gitlab-from-selection", ""},
	} {
		t.Run(strings.Join(extra, " "), func(t *testing.T) {
			err := runPlatformMemberCLI(t.Context(), append(append([]string{}, base...), extra...), io.Discard, io.Discard, func(string) string { t.Fatal("invalid shape reached context"); return "" }, nil)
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

func TestGitLabSelectionShortCLIHelpCapability(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		d := builtin.Definition()
		if !enabled {
			d.NotificationGroup.SelectionPatch = nil
			g := *d.Guidance
			g.MemberExamples = nil
			for _, example := range d.Guidance.MemberExamples {
				if !slices.Contains(example.Args, "--gitlab-from-selection") {
					g.MemberExamples = append(g.MemberExamples, example)
				}
			}
			d.Guidance = &g
		}
		catalog, err := platforms.NewCatalog(func() platforms.Definition { return d })
		if err != nil {
			t.Fatal(err)
		}
		for _, flags := range [][]string{{"--provider", "gitlab", "--help"}, {"--help", "--provider", "gitlab"}, {"--help-all"}} {
			var out bytes.Buffer
			err = runPlatformMemberCLIWithCatalog(t.Context(), append([]string{"member", "notifications"}, flags...), &out, &out, func(string) string { t.Fatal("help read context"); return "" }, nil, catalog)
			for _, name := range []string{"--gitlab-from-selection", "--result-version"} {
				if err != nil || strings.Contains(out.String(), name) != enabled {
					t.Fatal(name, err, out.String())
				}
			}
		}
	}
	for _, provider := range []string{"", "scion", "lark", "gmail"} {
		args := []string{"member", "notifications", "--help"}
		if provider != "" {
			args = append(args, "--provider", provider)
		}
		var out bytes.Buffer
		if err := runPlatformMemberCLI(t.Context(), args, &out, &out, func(string) string { t.Fatal("help read context"); return "" }, nil); err != nil || strings.Contains(out.String(), "--gitlab-from-selection") {
			t.Fatal(err, out.String())
		}
	}
}
