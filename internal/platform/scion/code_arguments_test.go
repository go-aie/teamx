package scion

import (
	"errors"
	"strings"
	"testing"
)

func TestCodeVerificationOnlyDetachesExactVersion(t *testing.T) {
	version := "c1" + strings.Repeat("a", 64)
	for _, args := range [][]string{{"switch", "--detach", version}, {"--json", "switch", "--detach", version}} {
		if CodeVerificationArguments(args) != nil || CodeArguments(args) == nil {
			t.Fatal("verifier exception changed author admission", args)
		}
	}
	for _, args := range [][]string{{"switch", "main"}, {"switch", "--detach", "HEAD"}, {"switch", "--detach", "abc"}, {"switch", "--detach", version, "--force"}, {"--repo", "other", "switch", "--detach", version}, {"switch", "-c", "other", "--base", version}, {"land"}, {"review", "land", "1"}} {
		if CodeVerificationArguments(args) == nil {
			t.Fatal("verifier bypass", args)
		}
	}
}

func TestCodeVerificationArgumentDiagnosticKeepsAdmission(t *testing.T) {
	version := "c1" + strings.Repeat("a", 64)
	for _, args := range [][]string{
		{"switch", "--detach", version, "--json"},
		{"switch", "--detach", version, "--force"},
		{"switch", "--detach", "HEAD"},
	} {
		var diagnostic *CodeArgumentError
		if err := CodeVerificationArguments(args); !errors.As(err, &diagnostic) || diagnostic.Reason != "managed_verification_arguments" || diagnostic.Field != "args" {
			t.Fatal("malformed verifier switch needs its exact syntax", args, err)
		}
		if CodeArguments(args) == nil {
			t.Fatal("author received verifier permission", args)
		}
	}
	var diagnostic *CodeArgumentError
	if err := CodeVerificationArguments([]string{"--repo", "PRIVATE", "switch", "--detach", version}); !errors.As(err, &diagnostic) || diagnostic.Reason != "managed_repository_override" {
		t.Fatal("destination guard must precede syntax advice", err)
	}
}

func TestCodeArgumentsProtectManagedPublication(t *testing.T) {
	for _, args := range [][]string{
		{"status"}, {"--json", "diff"}, {"commit", "-m", "change", "src/file"}, {"commit", "--amend", "--message=updated"},
		{"branch"}, {"branch", "ls", "--json"}, {"branch", "--show-current"}, {"remote", "-v"}, {"review", "show", "2"}, {"issue", "ready"}, {"land", "--status", "original"}, {"help", "land"}, {"resolve", "file"}, {"restore", "file"},
	} {
		if err := CodeArguments(args); err != nil {
			t.Errorf("allowed %q: %v", args, err)
		}
	}
	for _, args := range [][]string{
		{"land"}, {"land", "--ff-only"}, {"push"}, {"land", "--status=x", "--request-id", "new"}, {"land", "--status", "id", "--fast-forward-only"},
		{"branch", "other"}, {"branch", "create", "other"}, {"branch", "rm", "task"}, {"branch", "-d", "task"}, {"branch", "ls", "other"},
		{"switch", "main"}, {"checkout", "main"}, {"sync"}, {"pull"}, {"rebase"}, {"reset", "--hard"}, {"merge", "main"}, {"checkpoint", "restore", "id"}, {"undo"}, {"op", "restore", "1"},
		{"--repo=other", "status"}, {"status", "--repo", "other"}, {"--endpoint", "https://other", "land"}, {"commit", "-Cother", "-m", "x"},
		{"review", "create"}, {"review", "push", "1"}, {"review", "land", "1"}, {"repo", "edit"}, {"commit", "--future-publish-flag"}, {"commit", "-m"}, {"unknown-write"},
	} {
		if err := CodeArguments(args); err == nil {
			t.Errorf("write bypass %q", args)
		}
	}
	// The broader native Workspace tool remains available to ordinary Rooms.
	if _, err := WorkspaceArguments([]string{"land", "--fast-forward-only"}); err != nil {
		t.Fatal("ordinary Room regressed", err)
	}
}

func TestManagedCodeHelpCannotCarryExecution(t *testing.T) {
	for _, args := range [][]string{
		{}, {"--help"}, {"-h"}, {"--json", "--help"}, {"help", "review", "create"}, {"review", "create", "--help"},
		{"--json", "review", "create", "-h"}, {"help", "land"}, {"branch", "--help"}, {"issue", "claim", "--help"}, {"commit", "--help"},
	} {
		if _, help := CodeHelpPath(args); !help || CodeArguments(args) != nil || CodeVerificationArguments(args) != nil {
			t.Errorf("pure help rejected: %q", args)
		}
	}
	for _, args := range [][]string{
		{"review", "create", "--help", "--repo", "PRIVATE"}, {"help", "review", "create", "--repo=PRIVATE"},
		{"--help", "land"}, {"review", "--help", "create"}, {"help", "review", "create", "--head", "PRIVATE"},
		{"help", "review", "create", "/PRIVATE/file"}, {"review", "create", "PRIVATE", "--help"},
		{"commit", "file", "--help"}, {"restore", "file", "--help"}, {"help", "commit", "file"}, {"commit", "-m", "PRIVATE", "--help"}, {"review", "create", "--help", "--"},
		{"--repo", "PRIVATE", "--help"}, {"-qCPRIVATE", "review", "--help"},
		{"land"}, {"review", "create"}, {"review", "push", "1"}, {"branch", "list"},
	} {
		if CodeArguments(args) == nil || CodeVerificationArguments(args) == nil {
			t.Errorf("execution bypass: %q", args)
		}
	}
}
