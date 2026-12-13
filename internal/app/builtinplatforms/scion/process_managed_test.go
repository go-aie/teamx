package scion

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func TestWorkspaceReadHelp(t *testing.T) {
	read := processAdapter().WorkspaceRead
	for _, args := range [][]string{
		{"--help"}, {"-h"}, {"help"}, {"status", "--help"}, {"help", "commit"},
		{"--json", "review", "create", "-h"}, {"pr", "show", "--help"},
	} {
		if !read(args) {
			t.Errorf("pure help blocked: %q", args)
		}
	}
	for _, args := range [][]string{
		nil, {"--json"}, {"version"}, {"--version"}, {"-V"},
		{"--repo=other", "status", "--help"}, {"-C", "other", "status", "-h"},
		{"help", "commit", "file"}, {"commit", "-m", "message", "--help"}, {"review", "create"},
	} {
		if read(args) {
			t.Errorf("unexpected workspace read: %q", args)
		}
	}
}

func TestManagedArgumentsExposeOnlyLocalDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		args          []string
		reason, field string
	}{
		{[]string{"review", "ls", "--repo=PRIVATE"}, "managed_repository_override", "args.--repo"},
		{[]string{"-qCPRIVATE", "status"}, "managed_repository_override", "args.-C"},
		{[]string{"review", "create"}, "managed_code_write_required", "args"},
		{[]string{"review", "create", "--help", "--head=PRIVATE"}, "managed_help_arguments", "args"},
		{[]string{"op-status", "PRIVATE"}, "managed_command_unavailable", "args"},
		{[]string{"repo", "info"}, "managed_command_unavailable", "args"},
	} {
		var d *platformtools.Diagnostic
		err := processAdapter().CodeArguments(tc.args)
		if !errors.As(err, &d) || d.Reason != tc.reason || d.Field != tc.field || d.Outcome != "not_applied" || d.Hint == "" || strings.Contains(d.Error()+d.Hint, "PRIVATE") {
			t.Fatalf("unsafe diagnostic: %v", err)
		}
	}
	// Untyped native/transport failures are never recast as local not_applied.
	native := errors.New("PRIVATE native response lost")
	if codeArgumentsDiagnostic(native) != native {
		t.Fatal("unknown failure was rewritten")
	}
}

func TestManagedVerifierSyntaxDiagnosticIsLocal(t *testing.T) {
	var diagnostic *platformtools.Diagnostic
	args := []string{"switch", "--detach", "c1" + strings.Repeat("a", 64), "--json"}
	err := processAdapter().CodeVerificationArguments(args)
	if !errors.As(err, &diagnostic) || diagnostic.Reason != "managed_verification_arguments" || diagnostic.Outcome != "not_applied" || diagnostic.Field != "args" || !strings.Contains(diagnostic.Hint, "--json switch --detach FULL_OBJECT_ID") || strings.Contains(diagnostic.Hint, args[2]) {
		t.Fatal("local verifier rejection lost correction or leaked input", err)
	}
}

func TestManagedWriteHelpUsesTeamXWithoutNativeProcess(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		command string
	}{
		{[]string{"review", "create", "--help"}, "submit_delivery"},
		{[]string{"help", "review", "create"}, "submit_delivery"},
		{[]string{"land", "--help"}, "publish"},
		{[]string{"issue", "claim", "--help"}, "finish"},
	} {
		args := tc.args
		if err := processAdapter().CodeArguments(args); err != nil {
			t.Fatal(err)
		}
		if err := taskSource().ManagedArguments(args); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		// The nonexistent executable and empty account prove this documentation
		// path cannot invoke a native write or prepare account credentials.
		p, err := processAdapter().Prepare(platforms.ProcessRequest{Entry: "scion-exact-account", ManagedCode: true, Help: true, Args: args, Process: tool.Process{Definition: tool.Definition{Executable: "/missing/native-must-not-run"}, Output: &out, Error: io.Discard}})
		if err != nil || p.Prepare != nil {
			t.Fatal(err)
		}
		if code := p.Run(t.Context(), args); code != 0 || !strings.Contains(out.String(), "collaboration "+tc.command+" --help") || !strings.Contains(out.String(), "scion-exact-account pr list") || strings.Contains(out.String(), "{{ENTRY}}") {
			t.Fatal(code, out.String())
		}
	}
	if err := processAdapter().CodeArguments([]string{"review", "create"}); err == nil {
		t.Fatal("help granted execution")
	}
	// The broader native Workspace remains available for ordinary Rooms.
	if _, err := scion.WorkspaceArguments([]string{"land"}); err != nil {
		t.Fatal(err)
	}
}

func TestManagedPRReads(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"pr --help", "review --help"}, {"help pr diff", "review --help"}, {"pr list", "review ls"}, {"pr show 13", "review show 13"}, {"--json pr diff 13", "--json review diff 13"},
		{"pr show 0", ""}, {"pr merge 1", ""}, {"pr show 1 --download-attachments dir", ""}, {"pr diff 1 --repo fake", ""},
	} {
		args := strings.Fields(tc.in)
		got, err := managedReadArgs(args)
		if tc.want == "" {
			if err == nil {
				t.Fatal(tc.in)
			}
			continue
		}
		if _, workspaceErr := scion.WorkspaceArguments(got); workspaceErr != nil {
			t.Fatal(got, workspaceErr)
		}
		if err != nil || strings.Join(got, " ") != tc.want || scion.CodeArguments(got) != nil || strings.Join(args, " ") != tc.in {
			t.Fatal(tc.in, got, err)
		}
	}
}

func TestManagedUpdateSuggestsLocalCommit(t *testing.T) {
	a := processAdapter()
	var d *platformtools.Diagnostic
	err := a.CodeArguments([]string{"--json", "update", "-m", "PRIVATE", "file"})
	if !errors.As(err, &d) || d.Outcome != "not_applied" || !strings.Contains(d.Hint, "commit -m") || !strings.Contains(d.Hint, "--author") || strings.Contains(d.Hint, "PRIVATE") {
		t.Fatal(err)
	}
	if err := a.CodeArguments([]string{"commit", "-m", "change", "--author", "Name <email>", "--", "file"}); err != nil {
		t.Fatal(err)
	}
}
