package room

import (
	"bytes"
	"encoding/json"
	"flag"
	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/platforms"
	"strings"
	"testing"
)

func TestPlatformMemberProviderHelpIsOfflineAndOrderIndependent(t *testing.T) {
	env := func(string) string { t.Fatal("help inspected environment"); return "" }
	for _, args := range [][]string{
		{"--provider", "scion", "--help"}, {"--help", "--provider", "scion"}, {"--help=true", "--provider=scion"}, {"-h", "--provider=scion"},
	} {
		var out, errs bytes.Buffer
		if err := runPlatformMemberCLI(t.Context(), append([]string{"member", "notifications"}, args...), &out, &errs, env, nil); err != nil {
			t.Fatal(err)
		}
		text := out.String()
		for _, want := range []string{"--scion-repository", "--scion-from-selection", "--result-version", "--notification-version", "--source-seq", "OWNER/REPO"} {
			if !strings.Contains(text, want) {
				t.Fatal(want, text)
			}
		}
		for _, absent := range []string{"--group-chat-id", "--project-id", "--selection-operation-id", "--notification-config", "--from-selection"} {
			if strings.Contains(text, absent) {
				t.Fatal("unavailable syntax", absent, text)
			}
		}
	}
	for _, args := range [][]string{{"--help"}, {"--help-all"}, {"--provider", "lark", "--help"}, {"--provider", "gitlab", "--help"}} {
		var out bytes.Buffer
		if err := runPlatformMemberCLI(t.Context(), append([]string{"member", "notifications"}, args...), &out, &out, env, nil); err != nil {
			t.Fatal(err)
		}
		all := args[0] == "--help-all"
		if strings.Contains(out.String(), "--scion-repository") != all {
			t.Fatal(out.String())
		}
		if strings.Contains(out.String(), "--group-chat-id") != (all || len(args) > 1 && args[1] == "lark") {
			t.Fatal(out.String())
		}
		if strings.Contains(out.String(), "--project-id") != (all || len(args) > 1 && args[1] == "gitlab") {
			t.Fatal(out.String())
		}
	}
	for _, args := range [][]string{{"--provider", "missing", "--help"}, {"--provider", "scion"}, {"--provider="}} {
		var out bytes.Buffer
		if err := runPlatformMemberCLI(t.Context(), append([]string{"member", "notifications"}, args...), &out, &out, env, nil); err == nil {
			t.Fatal("invalid provider or write selector accepted", args)
		}
	}
}

func TestPlatformMemberDuplicateFlagOwnershipFails(t *testing.T) {
	d := builtin.Definition()
	original := d.NotificationGroup.ConfigureMemberFlags
	d.NotificationGroup.ConfigureMemberFlags = func(f *flag.FlagSet) func() json.RawMessage {
		collect := original(f)
		f.String("platform-id", "", "invalid duplicate owner")
		return collect
	}
	catalog, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = runPlatformMemberCLIWithCatalog(t.Context(), []string{"member", "notifications", "--help"}, &out, &out, func(string) string { t.Fatal("duplicate declaration inspected context"); return "" }, nil, catalog)
	if err == nil || !strings.Contains(err.Error(), "duplicate member parameter ownership") {
		t.Fatal(err)
	}
}

func TestPlatformMemberUnknownExampleFlagFailsBeforeIO(t *testing.T) {
	var out bytes.Buffer
	args := []string{"member", "notifications", "--platform-id", "ID", "--platform-version", "1", "--notification-version", "0", "--operation-id", "STEP_ID", "--source-seq", "1", "--invented-example-field", "value"}
	err := runPlatformMemberCLI(t.Context(), args, &out, &out, func(string) string { t.Fatal("bad example inspected context"); return "" }, nil)
	if err == nil {
		t.Fatal("unregistered example field accepted")
	}
}
