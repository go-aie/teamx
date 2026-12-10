package scion

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/platform"
)

const origin = "https://scion.invalid"

func profileFixture(t *testing.T) (string, platform.CLIProfile, string) {
	t.Helper()
	root := t.TempDir()
	p := platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("a", 32), CLIVersion: CLIVersion, Executable: filepath.Join(t.TempDir(), "teamx-scion")}
	dir := filepath.Join(root, "scion-profiles", p.Profile)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "credentials.json")
	data, _ := json.Marshal(map[string]string{origin: "alice", "https://other.invalid": "unrelated-secret"})
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	script := `#!/usr/bin/env -S python3 -S
import os,sys,json
if sys.argv[1:]==['--version']:
 print('scn 0.1.33');sys.exit()
assert 'SCION_TOKEN' not in os.environ
assert os.environ['SCION_CONFIG_FILE'].startswith(os.path.dirname(os.environ['SCION_CREDENTIALS_FILE']))
assert os.environ['SCION_HUB']==os.environ['SCION_ENDPOINT']
credentials=json.load(open(os.environ['SCION_CREDENTIALS_FILE']))
assert len(credentials)==1
subject=credentials[os.environ['SCION_ENDPOINT']]
print(json.dumps({'schema':'scion.cli.whoami/v1','endpoint':os.environ['SCION_ENDPOINT'],'subject':subject}))
`
	if err := os.WriteFile(p.Executable, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return root, p, file
}

func TestProfileEvidenceAndSnapshotIdentity(t *testing.T) {
	t.Setenv("SCION_TOKEN", "must-not-inherit")
	t.Setenv("SCION_CONFIG_FILE", "must-not-inherit")
	root, p, file := profileFixture(t)
	v := VerifyProfile(context.Background(), root, origin, p, Definition(p.Executable))
	if v.Status != "valid" || v.UserID != 0 || v.Account.ID.Namespace != "scion:subject" || v.Account.ID.Value != "alice" {
		t.Fatal(v)
	}
	private := t.TempDir()
	values, err := Prepare(context.Background(), root, origin, p, v.Account, private, Definition(p.Executable))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte(`{"https://scion.invalid":"bob"}`), 0600); err != nil {
		t.Fatal(err)
	}
	// The admitted invocation still uses the same bytes whose subject was checked.
	if got := VerifyFile(context.Background(), origin, p, values["credentials_file"], Definition(p.Executable)); got.Account != v.Account {
		t.Fatal(got)
	}
	if _, err = Prepare(context.Background(), root, origin, p, v.Account, t.TempDir(), Definition(p.Executable)); err == nil || err.Error() != "identity_mismatch" {
		t.Fatal(err)
	}
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if got := VerifyProfile(context.Background(), root, origin, p, Definition(p.Executable)); got.ErrorCode != "credential_unavailable" {
		t.Fatal(got)
	}
}

func TestProfileDeploymentCAUsesSelectedProgramEnvironment(t *testing.T) {
	t.Setenv("SCION_TLS_CA_FILE", "/agent/untrusted.pem")
	t.Setenv("TEAMX_SCION_TLS_CA_FILE", "/host/unselected.pem")
	root, p, _ := profileFixture(t)
	data, err := os.ReadFile(p.Executable)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), "assert 'SCION_TOKEN' not in os.environ", "assert 'SCION_TOKEN' not in os.environ\nassert os.environ['SCION_TLS_CA_FILE']=='/deployment/selected.pem'\nassert os.environ['TEAMX_SCION_ISOLATED']=='1'", 1))
	if err = os.WriteFile(p.Executable, data, 0700); err != nil {
		t.Fatal(err)
	}
	execution := Definition(p.Executable)
	execution.ProcessEnvironment = []string{"PATH=" + os.Getenv("PATH"), "TEAMX_SCION_TLS_CA_FILE=/deployment/selected.pem"}
	v := VerifyProfile(t.Context(), root, origin, p, execution)
	if v.Status != "valid" {
		t.Fatal(v)
	}
	if _, err = Prepare(t.Context(), root, origin, p, v.Account, t.TempDir(), execution); err != nil {
		t.Fatal(err)
	}
	execution.ProcessEnvironment = []string{"PATH=" + os.Getenv("PATH"), "SCION_TLS_CA_FILE=/agent/untrusted.pem"}
	if VerifyProfile(t.Context(), root, origin, p, execution).Status == "valid" {
		t.Fatal("unselected native TLS environment admitted")
	}
}

func TestLegacyProfileRequiresCurrentPinnedCLI(t *testing.T) {
	root, p, file := profileFixture(t)
	p.CLIVersion = "0.1.13"
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	got := VerifyProfile(context.Background(), root, origin, p, Definition(p.Executable))
	if got.Status != "valid" || got.Account.ID.Value != "alice" {
		t.Fatalf("saved profile was rejected after CLI upgrade: %+v", got)
	}
	if _, err := Prepare(context.Background(), root, origin, p, got.Account, t.TempDir(), Definition(p.Executable)); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != string(before) {
		t.Fatal("CLI upgrade changed saved credentials", err)
	}
	if err := os.WriteFile(p.Executable, []byte("#!/bin/sh\nprintf 'scn 0.1.13\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := VerifyProfile(context.Background(), root, origin, p, Definition(p.Executable)); got.ErrorCode != "cli_version_mismatch" {
		t.Fatalf("legacy CLI was accepted: %+v", got)
	}
}

func TestProfileRejectsPathsPermissionsAndAnonymous(t *testing.T) {
	for _, mode := range []string{"traversal", "version", "binary-version", "brand", "directory-mode", "file-mode", "symlink-file", "symlink-directory", "anonymous", "bad-json"} {
		t.Run(mode, func(t *testing.T) {
			root, p, file := profileFixture(t)
			switch mode {
			case "traversal":
				p.Profile = "../other"
			case "version":
				p.CLIVersion = "0.2.0"
			case "binary-version":
				if err := os.WriteFile(p.Executable, []byte("#!/bin/sh\nprintf 'scn 0.2.0\\n'\n"), 0700); err != nil {
					t.Fatal(err)
				}
			case "brand":
				p.Brand = "feishu"
			case "directory-mode":
				if err := os.Chmod(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
			case "file-mode":
				if err := os.Chmod(file, 0644); err != nil {
					t.Fatal(err)
				}
			case "symlink-file":
				if err := os.Rename(file, file+".real"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(file+".real", file); err != nil {
					t.Fatal(err)
				}
			case "symlink-directory":
				dir := filepath.Dir(file)
				if err := os.Rename(dir, dir+".real"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(dir+".real", dir); err != nil {
					t.Fatal(err)
				}
			case "anonymous":
				if err := os.WriteFile(file, []byte(`{"https://scion.invalid":"anonymous"}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "bad-json":
				if err := os.WriteFile(file, []byte(`secret-malformed`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			v := VerifyProfile(context.Background(), root, origin, p, Definition(p.Executable))
			if v.Status != "failed" || v.Account.Valid() || strings.Contains(v.ErrorCode, "secret") {
				t.Fatal(v)
			}
		})
	}
}

func TestDestinationAndOperatorArguments(t *testing.T) {
	for _, args := range [][]string{
		{"--endpoint", "https://evil.invalid", "review", "ls"},
		{"review", "ls", "--hub=https://evil.invalid"},
		{"--repo=https://evil.invalid/repo", "review", "ls"},
		{"repo", "info", "https://evil.invalid/repo"},
		{"repo", "info", "--", "https://evil.invalid/repo"},
		{"clone", "http://scion.invalid/repo", "dir"},
		{"remote", "set-url", "origin", "https://evil.invalid/repo"},
		{"--json", "login", origin}, {"token", "ls"}, {"config", "set", "x", "y"}, {"daemon", "run"},
		{"self-update", "--version", "v0.1.33"}, {"-qC", "/tmp", "login", origin},
	} {
		if Help(args) || ValidateArguments(origin, args) == nil {
			t.Fatal("unsafe arguments accepted", args)
		}
	}
	for _, args := range [][]string{
		{"--json", "--repo", "Owner/Repo", "review", "ls"},
		{"repo", "info", origin + "/Owner/Repo"},
		{"--endpoint=" + origin, "review", "show", "1"},
		{"-qC", "subdir", "status"},
		{"review", "comment", "1", "See https://external.invalid/doc", "--revision", "1"},
	} {
		if err := ValidateArguments(origin, args); err != nil {
			t.Fatal(args, err)
		}
	}
	for _, args := range [][]string{nil, {"--version"}, {"--json", "--version"}, {"review", "create", "--help"}, {"login", "--help"}} {
		if !Help(args) {
			t.Fatal(args)
		}
	}
}
