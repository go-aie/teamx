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

	"github.com/go-aie/teamx/internal/computer"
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
	if !mac.selected(id, 1, old.Version, "") || mac.selected(id, 2, old.Version, "") {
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
	if err != nil || a.Enabled || a.Version != old.Version+1 || restart.selected(id, 1, a.Version, "") {
		t.Fatal("revoked grant restored", a, err)
	}
	restart.reconcile()
	if !f.x.memberPending(id) {
		t.Fatal("missing durable off operation")
	}
}

func TestComputerMacPermissionGuide(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "helper")
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
read -r first
echo '{"id":"1","result":{"accessibility":false,"screenRecording":true}}'
read -r second || exit
case "$second" in
 *requestPermission*accessibility*) ;;
 *) exit 1;;
esac
echo '{"id":"2","result":{"accessibility":false,"screenRecording":true}}'
read -r third
echo '{"id":"3","result":{"accessibility":true,"screenRecording":true}}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"permissions", "request_screen_recording", "request_accessibility"} {
		got, err := readMacPermissions(t.Context(), helper, action)
		if err != nil || !got.ScreenRecording || got.Accessibility != (action == "request_accessibility") {
			t.Fatal(action, got, err)
		}
	}
	if _, err := readMacPermissions(t.Context(), helper, "other"); err == nil {
		t.Fatal("accepted unknown method")
	}
}

func TestComputerMacPermissionBundle(t *testing.T) {
	bundle := os.Getenv("TEAMX_MAC_PERMISSION_BUNDLE")
	if bundle == "" {
		t.Skip("requires signed local bundle")
	}
	f, _ := localComputerFixture(t)
	mac := &macComputer{members: f.x, path: filepath.Join(t.TempDir(), "mac-access.json"), root: t.TempDir(), binary: filepath.Join(bundle, "bin/dsh"), control: os.Getenv("TEAMX_MAC_PERMISSION_CONTROL")}
	native := filepath.Join(bundle, "runtime/dsh/node_modules/@deepseek-ai/dsh-cua-macos/native/bin/darwin-arm64")
	var pointer struct{ Bundle string }
	if err := readSnapshot(filepath.Join(native, "current.json"), &pointer, 4096); err != nil {
		t.Fatal(err)
	}
	mac.helper = filepath.Join(native, pointer.Bundle, "DSH Computer Use.app")
	f.x.local = mac
	post := func(action string, version uint64) []byte {
		raw, _ := json.Marshal(map[string]any{"action": action, "caller": map[string]string{"kind": "human", "id": f.c.owner.OwnerID}, "service_epoch": f.c.service.ServiceEpoch, "installation_id": f.c.owner.InstallationID, "expected_version": version})
		w := httptest.NewRecorder()
		serveComputer(w, httptest.NewRequest(http.MethodPost, "/v1/computer/local", bytes.NewReader(raw)), f.c)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: HTTP %d", action, w.Code)
		}
		return w.Body.Bytes()
	}
	var state macPermissions
	d := json.NewDecoder(bytes.NewReader(post("permissions", 0)))
	d.DisallowUnknownFields() // Never expose helper paths, icons or process metadata.
	if err := d.Decode(&state); err != nil {
		t.Fatal(err)
	}
	t.Logf("accessibility=%t screenRecording=%t", state.Accessibility, state.ScreenRecording)
	if !state.Accessibility || !state.ScreenRecording {
		t.Skip("missing system permission")
	}
	post("enable", 0)
	a, err := mac.access()
	if err != nil || !a.Enabled {
		t.Fatal(a, err)
	}
	post("disable", a.Version)
}

func TestComputerMacCombinedRequiresDesktopGrant(t *testing.T) {
	f, _ := localComputerFixture(t)
	mac := &macComputer{members: f.x, path: filepath.Join(t.TempDir(), "mac-access.json"), root: t.TempDir(), control: "/usr/bin/false"}
	f.x.local = mac
	if err := f.c.writer.Save(mac.path, macAuthorization{Owner: f.c.owner, Enabled: true, BrowserOnly: true, Version: 1}, 4096); err != nil {
		t.Fatal(err)
	}
	if _, err := mac.Grant(f.c.owner, f.opts.MemberIdentity, "full"); !computer.Is(err, computer.Disabled) || !strings.Contains(err.Error(), "Desktop access disabled") {
		t.Fatal("browser-only authorization expanded to desktop", err)
	}
	version := uint64(1)
	_, err := f.x.request(memberComputerInput{MemberIdentity: f.opts.MemberIdentity, Caller: Caller{Author: Author{Kind: "human", ID: f.c.owner.OwnerID}}, ServiceEpoch: f.c.service.ServiceEpoch, ExpectedVersion: 1, ExpectedGrant: &version, OperationID: newComputerID(), Target: "local", DeviceID: "mac", Access: "full"}, f.c.owner.OwnerID)
	if !computer.Is(err, computer.Disabled) {
		t.Fatal("direct member setting expanded browser-only authorization", err)
	}
	pref, err := f.x.preference(f.opts.MemberIdentity, f.h.store.dir)
	if err != nil || pref.ComputerAccess != "" || pref.ComputerSettingsVersion != 1 {
		t.Fatal("blocked request changed C7 preference", pref, err)
	}
	if view := mac.view(f.opts.MemberIdentity); view == nil || !view.Combined {
		t.Fatal("combined option unavailable", view)
	}
}

func TestComputerMacBrowserDuration(t *testing.T) {
	f, _ := localComputerFixture(t)
	mac := &macComputer{members: f.x, path: filepath.Join(t.TempDir(), "mac-access.json")}
	old := macAuthorization{Owner: f.c.owner, Enabled: true, Version: f.capability.AuthorizationVersion}
	if err := f.c.writer.Save(mac.path, old, 4096); err != nil {
		t.Fatal(err)
	}
	if old.minutes() != 30 {
		t.Fatal("wrong initial selection")
	}
	for _, option := range []struct {
		value   string
		minutes int
	}{{"120", 120}, {"turn", 0}, {"30", 30}} {
		if err := mac.change(t.Context(), "browser_duration_"+option.value, old.Version); err != nil {
			t.Fatal(err)
		}
		got, err := mac.access()
		if err != nil || got.minutes() != option.minutes || got.Version != old.Version || !got.Enabled {
			t.Fatal(got, err)
		}
	}
	if err := mac.change(t.Context(), "browser_duration_forever", old.Version); err == nil {
		t.Fatal("unbounded grant")
	}
}
