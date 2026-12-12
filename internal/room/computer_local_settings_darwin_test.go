package room

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestComputerMacControlFollowsTeamXExecutable(t *testing.T) {
	if runtime.GOARCH != "arm64" {
		t.Skip("Apple Silicon only")
	}
	root := t.TempDir()
	native := filepath.Join(root, "runtime/dsh/node_modules/@deepseek-ai/dsh-cua-macos/native/bin/darwin-arm64")
	if err := os.MkdirAll(native, 0700); err != nil {
		t.Fatal(err)
	}
	revision := strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(native, "current.json"), []byte(`{"bundle":"`+revision+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	x := &computerMembers{connection: &computerController{localBinary: filepath.Join(root, "bin/dsh")}}
	installLocalComputer(x)
	mac, ok := x.local.(*macComputer)
	if !ok {
		t.Fatal("missing Mac computer")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		t.Fatal(err)
	}
	if mac.control != filepath.Join(filepath.Dir(exe), "teamx-mac-control") || mac.helper != filepath.Join(native, revision, "DSH Computer Use.app") {
		t.Fatalf("control=%q helper=%q", mac.control, mac.helper)
	}
}

func TestComputerMacSettingsOwnerVersionAndRestart(t *testing.T) {
	f, _ := localComputerFixture(t)
	c := f.c
	id := f.opts.MemberIdentity
	mac := &macComputer{members: f.x, path: filepath.Join(t.TempDir(), "mac-access.json"), root: t.TempDir(), control: "/usr/bin/false", name: "test"}
	f.x.local = mac
	old := macAuthorization{Owner: c.owner, Enabled: true, Version: f.capability.AuthorizationVersion}
	if err := c.writer.Save(mac.path, old, 4096); err != nil {
		t.Fatal(err)
	}
	if !mac.selected(id, 1, old.Version) || mac.selected(id, 2, old.Version) {
		t.Fatal("wrong member grant")
	}
	post := func(owner string, v uint64) int {
		raw, _ := json.Marshal(map[string]any{"action": "disable", "caller": map[string]string{"kind": "human", "id": owner}, "service_epoch": c.service.ServiceEpoch, "installation_id": c.owner.InstallationID, "expected_version": v})
		w := httptest.NewRecorder()
		serveComputer(w, httptest.NewRequest(http.MethodPost, "/v1/computer/local", bytes.NewReader(raw)), c)
		return w.Code
	}
	if post("other", old.Version) < 400 || post(c.owner.OwnerID, old.Version+1) < 400 {
		t.Fatal("accepted invalid caller/version")
	}
	if got := post(c.owner.OwnerID, old.Version); got != 200 {
		t.Fatalf("disable %d", got)
	}
	if post(c.owner.OwnerID, old.Version) < 400 {
		t.Fatal("accepted stale version")
	}
	restart := &macComputer{members: f.x, path: mac.path}
	a, err := restart.access()
	if err != nil || a.Enabled || a.Version != old.Version+1 || restart.selected(id, 1, a.Version) {
		t.Fatal("revoked grant restored", a, err)
	}
	restart.reconcile()
	if !f.x.memberPending(id) {
		t.Fatal("missing durable off operation")
	}
}
