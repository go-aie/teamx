package srt

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/execution/command"
)

func TestWorkspaceCommandGrantsOnlyBoundCopy(t *testing.T) {
	f, _ := policyFixture(t)
	space := f.config.PrivateRoots[0]
	root, member, sibling := filepath.Join(space, "tmp"), filepath.Join(space, "room", "member-a"), filepath.Join(space, "room", "member-b")
	for _, path := range []string{root, member, sibling} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	private, err := os.MkdirTemp(root, "call-")
	if err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(f.config.ReadOnly[0].Path, "helper")
	if err := os.WriteFile(helper, []byte("fixture"), 0500); err != nil {
		t.Fatal(err)
	}
	r := command.Request{Executable: helper, Directory: member, WritePaths: []string{member, private}}
	p, err := f.workspaceCommandPolicy(root, helper, member, r)
	if err != nil || !slices.Contains(p.Filesystem.AllowWrite, member) || slices.Contains(p.Filesystem.AllowRead, filepath.Dir(member)) {
		t.Fatal(p, err)
	}
	if _, err := f.commandPolicy(root, helper, r); err == nil {
		t.Fatal("ordinary command acquired workspace authority")
	}
	for _, path := range []string{sibling, filepath.Dir(member), space, root} {
		q := r
		q.WritePaths = []string{member, private, path}
		if _, err := f.workspaceCommandPolicy(root, helper, member, q); err == nil {
			t.Fatal("unbound resource granted", path)
		}
	}
	secret := filepath.Join(sibling, "secret")
	alias := filepath.Join(member, "alias")
	if err := os.WriteFile(secret, []byte("other member"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, link := range []func(string, string) error{os.Symlink, os.Link} {
		if err := link(secret, alias); err != nil {
			t.Fatal(err)
		}
		if _, err := f.workspaceCommandPolicy(root, helper, member, r); err == nil {
			t.Fatal("pre-exposed private material granted")
		}
		if err := os.Remove(alias); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCommandEnvironmentClearsAbsentOverrides(t *testing.T) {
	f, _ := policyFixture(t)
	env, err := f.commandEnvironment([]string{"SSL_CERT_FILE=", "SSL_CERT_DIR=", "SCION_TLS_CA_FILE=", "TEAMX_SCN_BIN=", "NO_PROXY=*", "SCION_PROXY=off"})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range env {
		if strings.Contains(entry, "CERT") || strings.Contains(entry, "PROXY") || strings.HasPrefix(entry, "TEAMX_SCN_BIN=") {
			t.Fatal("empty or inherited override forwarded", entry)
		}
	}
}
