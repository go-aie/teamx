//go:build e2e

package room

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestScionNotificationWorkspaceBrowser(t *testing.T) {
	if os.Getenv("TEAMX_SELECTION_BROWSER") != "1" {
		t.Skip("optional local Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m, room, _, c, _, dir := scionNotificationHarness(t)
	enableScionNotificationWorkspaceFixture(t, m, dir)
	server := browserTestServer(t, m)
	defer server.Close()
	input, _ := json.Marshal(map[string]any{"room_id": room.RoomID, "room_instance": room.RoomInstance, "platform_id": c.ID})
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/scion_notification_workspace_browser.cjs", server.URL, string(input), os.Getenv("TEAMX_SCION_WORKSPACE_OUTPUT"))
	if out, err := cmd.CombinedOutput(); err != nil {
		m.mu.Lock()
		views, _ := m.notificationViewsLocked(room.RoomIdentity)
		for _, v := range views {
			t.Logf("subscription=%s workspace=%+v", v.SubscriptionID, v.Workspace)
		}
		for _, op := range m.index.WorkspaceOperations {
			t.Logf("operation=%s status=%s", op.OperationID, op.Status)
		}
		m.mu.Unlock()
		t.Fatal(err, string(out))
	} else {
		t.Log(string(out))
	}
	saved, _ := readManagedRoom(t, m, room)
	if saved.Workspace.Repository == nil || saved.Workspace.Repository.Kind != "scion" || saved.Workspace.Binding.PlatformID != c.ID {
		t.Fatal(saved.Workspace)
	}
}
