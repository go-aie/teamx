package room

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Controlled backend/native service; launch still uses the original source,
// human request, Workspace, lead preparation and dispatch owners.
func TestCollaborationUISidebarBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional actual Chromium P3 acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m, old, _, _ := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	m.mu.Lock()
	entry, _ := m.workspaceRoom(old.RoomIdentity)
	config, err := m.readWorkspaceRoomConfig(entry)
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	server := browserTestServer(t, m)
	direct := createDirectConversation(t, m, directSelection("p3-private-source"))
	svc := openRoomOK(t, m, direct, "p3-open-source")
	managedPost(t, m, svc, "请启动任务协作，按原任务范围执行，只发布任务分支，直接开始。")
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	input := config.Collaboration.Request
	input.Source = direct.RoomIdentity
	input.SourceSeq = snapshot.LatestSeq
	input.Name = "P3 私信发起协作"
	input.TeamID = ""
	input.LeadRole = ""
	input.WorkerRoles = nil
	sourceCaller := agentCallerIdentity(MemberIdentity{RoomIdentity: direct.RoomIdentity, AgentID: snapshot.Members[0].AgentID, MembershipID: snapshot.Members[0].MembershipID})
	request := collaborationConversationRequest{ServiceInfo: svc.info, Caller: sourceCaller, OperationID: "p3-private-launch", Input: input, StartImmediately: true}
	if _, err = m.collaborationConversation(t.Context(), request, "plan"); err != nil {
		t.Fatal(err)
	}
	result, err := m.collaborationConversation(t.Context(), request, "launch")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result)
	var launched collaborationLaunchView
	if err = json.Unmarshal(raw, &launched); err != nil || launched.Room == nil {
		t.Fatal(string(raw), err)
	}
	// Lost response replay keeps the exact existing Room and original operation.
	again, err := m.collaborationConversation(t.Context(), request, "launch")
	if err != nil {
		t.Fatal(err)
	}
	replay, _ := json.Marshal(again)
	var replayed collaborationLaunchView
	_ = json.Unmarshal(replay, &replayed)
	if replayed.Room == nil || replayed.Room.RoomIdentity != launched.Room.RoomIdentity {
		t.Fatal("launch replaced source association")
	}
	activateBrowserWorker(t, m, launched.Room.RoomIdentity, input)
	// Populate the task snapshot after controlled activation stopped automatic reads.
	if _, err := m.refreshCollaborationProjection(t.Context(), collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: launched.Room.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller}}); err != nil {
		t.Fatal(err)
	}
	fixture, _ := json.Marshal(map[string]any{"source": direct.RoomIdentity, "collaboration": launched.Room.RoomIdentity, "collaboration_name": launched.Room.Name})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "node", "testdata/collaboration_ui_sidebar_browser.cjs", server.URL, string(fixture))
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("P3 Chromium: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
