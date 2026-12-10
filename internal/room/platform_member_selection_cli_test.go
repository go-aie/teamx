package room

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/go-aie/teamx/extension"
	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/platform/account"
)

func TestPlatformMemberFromSelectionRejectsOverridesBeforeIO(t *testing.T) {
	base := []string{"member", "notifications", "--from-selection", strings.Repeat("a", 32), "--result-version", "1", "--source-seq", "9"}
	for _, extra := range [][]string{
		{"--platform-id", ""}, {"--platform-version", "0"}, {"--notification-version", "0"}, {"--operation-id", ""},
		{"--enabled", "false"}, {"--notification-channel", "messages"}, {"--notification-config", "{}"},
		{"--selection-operation-id", ""}, {"--selection-result-version", "0"}, {"--scion-repository", "owner/repo"},
		{"--project-id", "0"}, {"--add-chat-id", ""}, {"--provider="},
		{"--scion-from-selection", strings.Repeat("b", 32)},
	} {
		t.Run(extra[0], func(t *testing.T) {
			err := runPlatformMemberCLI(t.Context(), append(append([]string{}, base...), extra...), io.Discard, io.Discard, func(string) string { t.Fatal("override reached context/network"); return "" }, nil)
			if !errors.Is(err, ErrRequest) {
				t.Fatal(err)
			}
			if extra[0] != "--provider=" {
				var d *requestDiagnostic
				if !errors.As(err, &d) || d.Reason != "invalid_combination" || d.Outcome != "not_applied" {
					t.Fatal(err)
				}
			}
		})
	}
	for _, fields := range [][]string{
		{"--from-selection", ""}, {"--from-selection", strings.Repeat("a", 32)}, {"--result-version", "1"},
		{"--from-selection", strings.Repeat("a", 32), "--result-version", "0"},
		{"--from-selection", strings.Repeat("a", 32), "--result-version", "2"},
		{"--from-selection", strings.Repeat("a", 32), "--result-version", "1"},
	} {
		err := runPlatformMemberCLI(t.Context(), append([]string{"member", "notifications"}, fields...), io.Discard, io.Discard, func(string) string { t.Fatal("missing/invalid input reached context"); return "" }, nil)
		if !errors.Is(err, ErrRequest) {
			t.Fatal(fields, err)
		}
	}
}

func TestPlatformMemberFromSelectionHelpUsesSelectedCapability(t *testing.T) {
	full, err := platforms.NewCatalog(builtin.Definition)
	if err != nil {
		t.Fatal(err)
	}
	composition, err := extension.Compose(extension.Extension{Name: "gmail-account", Accounts: []account.Declaration{builtin.Declaration()}})
	if err != nil {
		t.Fatal(err)
	}
	accountOnly, err := extensions.Catalog(composition)
	if err != nil {
		t.Fatal(err)
	}
	for _, catalog := range []*platforms.Catalog{full, accountOnly} {
		hasSource := len(catalog.Definitions()[0].Sources) != 0
		for _, flags := range [][]string{{"--provider", "gmail", "--help"}, {"--help", "--provider", "gmail"}, {"--help-all"}} {
			var out bytes.Buffer
			err = runPlatformMemberCLIWithCatalog(t.Context(), append([]string{"member", "notifications"}, flags...), &out, &out, func(string) string { t.Fatal("help inspected context"); return "" }, nil, catalog)
			if err != nil || strings.Contains(out.String(), "--from-selection") != hasSource || strings.Contains(out.String(), "--result-version") != hasSource {
				t.Fatal(err, out.String())
			}
		}
	}
}
