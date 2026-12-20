//go:build e2e

package room

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"os"
	"os/exec"
	"testing"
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
	openRoomOK(t, m, source, "open")
	server := browserTestServer(t, m)
	cmd := exec.CommandContext(t.Context(), "node", "testdata/task_sets_browser.cjs", server.URL, source.RoomInstance)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}
