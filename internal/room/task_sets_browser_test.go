//go:build e2e

package room

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestTaskSetsBrowser(t *testing.T) {
	if os.Getenv("TEAMX_TASK_SETS_BROWSER") != "1" {
		t.Skip("optional task set Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	catalog, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	m.config = serviceConfig{endpoint: "http://127.0.0.1:1", cliPath: os.Args[0], unifiedInputs: true}
	m.factory = controlledActivationFactory(nil, nil)
	source := managerCreateWithMembers(t, m, "draft", 1)
	// Mirror the package paths in the same conversation, with a distinct README.
	saved, _ := readManagedRoom(t, m, source)
	for _, path := range []string{"README.md", "tasks/003-verify.md", "assets/export-flow.png"} {
		data, err := os.ReadFile(filepath.Join("../../docs/examples/export", path))
		if err != nil {
			t.Fatal(err)
		}
		if path == "README.md" {
			data = bytes.Replace(data, []byte("导出筛选结果"), []byte("Workspace 版本"), 1)
		}
		writeFileFixture(t, filepath.Join(m.roomDir(source.RoomID), saved.Members[0].Workspace, path), data)
	}
	openRoomOK(t, m, source, "open")
	server := browserTestServer(t, m)
	cmd := exec.CommandContext(t.Context(), "node", "testdata/task_sets_browser.cjs", server.URL, source.RoomInstance)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

func TestBuiltinStartupBrowser(t *testing.T) {
	if os.Getenv("TEAMX_TASK_SETS_BROWSER") != "1" {
		t.Skip("optional task set Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m, in, _, _ := builtinRoomFixture(t)
	server := browserTestServer(t, m)
	cmd := exec.CommandContext(t.Context(), "node", "testdata/task_sets_browser.cjs", server.URL, in.Source.RoomInstance, in.Root.Instance+"/"+in.Root.Scope)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}

func TestTaskLinkBrowser(t *testing.T) {
	if os.Getenv("TEAMX_TASK_SETS_BROWSER") != "1" {
		t.Skip("optional task link Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m, req, _ := collaborationMembersFixture(t)
	server := browserTestServer(t, m)
	cmd := exec.CommandContext(t.Context(), "node", "testdata/task_link_browser.cjs", server.URL, req.Source.RoomInstance, req.Root.Instance+"/fixture/repo/issues/1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}
