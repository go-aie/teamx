package scion

import "testing"

func TestRemoteScionArgumentsKeepHostFilesOutOfHubCalls(t *testing.T) {
	for _, args := range [][]string{
		nil, {"--help"}, {"--version"}, {"help", "review", "comment"},
		{"--json", "--repo", "owner/repo", "issue", "create", "Title", "--body", "-C"},
		{"review", "comment", "12", "body", "--file", "src/main.go", "--line", "8", "--suggest", "-"},
		{"review", "comment", "12", "--", "--suggest=/private/credential"},
		{"review", "ls", "--state=all", "--limit", "20"},
		{"repo", "info", "owner/repo"}, {"repo", "ls", "--deleted", "--sort", "name"},
		{"whoami", "https://scion.invalid"},
	} {
		if _, err := RemoteArguments(args); err != nil {
			t.Errorf("remote call rejected: %q: %v", args, err)
		}
	}
	for _, args := range [][]string{
		{"-C", "/private", "review", "ls"}, {"-qC/private", "review", "ls"},
		{"review", "ls", "-C=/private"}, {"review", "comment", "12", "body", "--suggest", "/private/credential"},
		{"review", "comment", "12", "body", "--suggest=/private/credential"},
		{"clone", "owner/repo", "/private"}, {"help", "clone"}, {"clone", "--help"},
		{"import", "/private"}, {"grep", "credential"}, {"repo", "unknown-new-command"},
		{"review", "ls", "--unknown-file", "/private"}, {"--version=other"},
	} {
		if _, err := RemoteArguments(args); err == nil {
			t.Errorf("host operation admitted: %q", args)
		}
	}
}

func TestRemoteScionHelpDoesNotTreatBusinessValuesAsFlags(t *testing.T) {
	for _, args := range [][]string{
		{"issue", "create", "Title", "--body", "--help"},
		{"review", "create", "HEAD", "--title=--help"},
		{"review", "comment", "12", "--", "--help"},
	} {
		if help, err := RemoteArguments(args); err != nil || help {
			t.Fatal("business call skipped account admission", args, err)
		}
	}
}
