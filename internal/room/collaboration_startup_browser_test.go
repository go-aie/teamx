package room

import (
	"encoding/json"
	"os"
	"os/exec"
	"testing"
)

func TestCollaborationStartupCardBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional Chromium startup-card acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m, in, _ := collaborationMembersFixture(t)
	server := browserTestServer(t, m)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.DeliveryMode = ""
	in.ConfirmStart = true
	value, err := m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &in.collaborationSelection}, "startup")
	if err != nil {
		t.Fatal(err)
	}
	card := value.(collaborationStartup)
	fixture, _ := json.Marshal(map[string]any{"room": in.Source, "operation_id": card.ID, "task_url": in.Root.Instance + "/" + in.Root.Scope + "/issues/" + in.Root.NativeID})
	cmd := exec.CommandContext(t.Context(), "node", "testdata/collaboration_startup_browser.cjs", server.URL, string(fixture))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
