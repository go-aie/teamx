package room

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Browser presentation acceptance over the existing authenticated Room/UI.
// Code states are supplied as public response fixtures to bound presentation
// checks; real entry/native writes are exercised separately, without a model.
func TestCollaborationCodeUIBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional Chromium presentation acceptance")
	}
	m, room, req, _ := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	collaborationExecutionOperation(t, m, "start", req)
	server := browserTestServer(t, m)
	fixture, _ := json.Marshal(map[string]any{"room": room.RoomIdentity, "assignment": req.AssignmentID})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_code_browser.cjs", server.URL, string(fixture))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
