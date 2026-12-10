package scion

import "testing"

func TestWorkspaceArguments(t *testing.T) {
	for _, args := range [][]string{
		{"--json", "status", "--no-ahead-behind"}, {"switch", "-c", "task/member"},
		{"commit", "-m", "change", "--author", "Dev <dev@example.invalid>", "main.py"},
		{"land"}, {"review", "push", "12", "c1head"}, {"switch", "--detach", "c1head"},
		{"--repo=owner/repo", "review", "ls"},
	} {
		if _, err := WorkspaceArguments(args); err != nil {
			t.Fatal(args, err)
		}
	}
	for _, args := range [][]string{
		{"clone", "https://host/repo", "/tmp/other"}, {"import", "/tmp/repo"},
		{"init"}, {"login"}, {"logout"}, {"daemon"}, {"self-update"}, {"config", "set"},
		{"-C", "../other", "status"}, {"-qC../other", "status"}, {"status", "-C=../other"},
		{"--repo", "-C/other", "status"}, {"--", "clone"},
	} {
		if _, err := WorkspaceArguments(args); err == nil {
			t.Fatal("unmanaged operation admitted", args)
		}
	}
}
