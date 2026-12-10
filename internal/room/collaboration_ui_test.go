package room

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestCollaborationUIProjectionAndSupplement(t *testing.T) {
	m, r, req, _ := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	collaborationExecutionOperation(t, m, "start", req)
	q := collaborationUIRequest{collaborationMemberRequest: collaborationMemberTestRequest(m, r, "supplement-ui"), Text: "Only this assignment", Target: "wrong"}
	q.AssignmentID = req.AssignmentID
	if w := managerHTTP(m, "/v1/collaboration/message", collaborationCoordinationRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, AssignmentID: req.AssignmentID, OperationID: q.OperationID, Text: q.Text, Target: q.Target}); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	v, err := m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	q.Target = v.Assignments[0].Worker.MembershipID
	// The coordination endpoint has its own strict schema.
	msg := collaborationCoordinationRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, AssignmentID: req.AssignmentID, OperationID: q.OperationID, Text: q.Text, Target: q.Target}
	w := managerHTTP(m, "/v1/collaboration/message", msg)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var receipt PostReceipt
	if err = json.Unmarshal(w.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	again := managerHTTP(m, "/v1/collaboration/message", msg)
	if again.Body.String() != w.Body.String() {
		t.Fatal("message receipt changed")
	}
	msg.Text = "changed"
	if w := managerHTTP(m, "/v1/collaboration/message", msg); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	v, err = m.collaborationProjection(q)
	if err != nil || len(v.Messages) != 2 || v.Messages[1].Seq != receipt.Seq || v.Messages[1].Read {
		t.Fatal(v.Messages, err)
	}
	raw, _ := json.Marshal(v)
	for _, secret := range []string{"fixture-run-private", "fencing_token", "claim_ref", "instructions", "cli_profile"} {
		if contains := string(raw); len(contains) > 0 && strings.Contains(contains, secret) {
			t.Fatal("private material exposed", secret)
		}
	}
	// Source observation is bounded, and links are contributed by the adapter.
	q.Root = v.Scope.Root
	q.PlatformID = v.Scope.PlatformID
	q.PlatformVersion = v.Scope.PlatformVersion
	if _, err = m.collaborationPreview(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	control := collaborationExecutionRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller, AssignmentID: req.AssignmentID, OperationID: "ui-stop", Action: "stop_task", ExpectedRevision: 1}
	if _, err = m.controlCollaboration(control); err != nil {
		t.Fatal(err)
	}
	msg.Text = q.Text
	if replay := managerHTTP(m, "/v1/collaboration/message", msg); replay.Code != 200 || replay.Body.String() != again.Body.String() {
		t.Fatal("archived exact receipt was not retained", replay.Code, replay.Body.String())
	}
	msg.OperationID = "stale-target-after-archive"
	if stale := managerHTTP(m, "/v1/collaboration/message", msg); stale.Code != 409 {
		t.Fatal("stale target was accepted", stale.Code, stale.Body.String())
	}
	q.Caller = agentCaller("worker", "fake")
	if _, err = m.collaborationProjection(q); err == nil {
		t.Fatal("agent read human projection")
	}
}

func TestCollaborationUIBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional actual Chromium acceptance")
	}
	m, existing, _, _ := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	// The controlled source Agent launches through the original conversation
	// owner; the browser navigates the real association and task panel.
	var source RoomIdentity
	for _, e := range m.index.Rooms {
		if !e.Selection.Collaboration {
			source = e.RoomIdentity
		}
	}
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.teams = map[string]teamDefinition{}
	m.publishRoomsCatalogLocked()
	server := browserTestServer(t, m)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	fixture, _ := json.Marshal(collaborationBrowserLaunchFixture(t, m, source, existing.RoomIdentity, "C4a 单任务浏览器", "c4a-conversation-launch"))
	cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_ui_browser.cjs", server.URL, string(fixture))
	if out, err := cmd.CombinedOutput(); err != nil {

		t.Fatalf("Chromium: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}

func TestCollaborationUIUpdatesStayInRoom(t *testing.T) {
	h := newUIUpdateHub()
	defer h.close()
	owner := ServiceInfo{RoomIdentity: RoomIdentity{RoomID: "one", RoomInstance: "original"}, ServiceEpoch: "runtime"}
	foreign := ServiceInfo{RoomIdentity: RoomIdentity{RoomID: "two", RoomInstance: "other"}, ServiceEpoch: "runtime"}
	a, err := h.subscribe(uiUpdateSession{}, "", owner)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	b, err := h.subscribe(uiUpdateSession{}, "", foreign)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	h.markRoomIdentity("collaboration", owner.RoomIdentity)
	if update, resync, ok := a.next(); !ok || resync || update.Topic != "collaboration" || update.RoomInstance != owner.RoomInstance {
		t.Fatal(update, resync, ok)
	}
	if _, _, ok := b.next(); ok {
		t.Fatal("unrelated Room received invalidation")
	}
}
