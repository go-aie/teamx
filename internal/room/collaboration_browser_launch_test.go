package room

import (
	"encoding/json"
	"testing"
)

// The controlled source Agent uses the production plan/launch owner under the
// original human message. Browsers only navigate its real source association.
func collaborationBrowserLaunchFixture(t *testing.T, m *roomManager, source, existing RoomIdentity, name, operationID string, integration ...string) map[string]any {
	t.Helper()
	request := collaborationBrowserLaunchRequest(t, m, source, existing, name, operationID, integration...)
	return collaborationBrowserLaunched(t, m, request)
}

func collaborationBrowserLaunchRequest(t *testing.T, m *roomManager, source, existing RoomIdentity, name, operationID string, integration ...string) collaborationConversationRequest {
	t.Helper()
	m.mu.Lock()
	entry, err := m.workspaceRoom(existing)
	var config managedRoomConfig
	if err == nil {
		config, err = m.readWorkspaceRoomConfig(entry)
	}
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	room := roomSummary{RoomIdentity: source}
	svc := openRoomOK(t, m, room, operationID+"-source")
	posted := managerHTTP(m, "/v1/send", apiRequest{ServiceInfo: svc.info, Caller: Caller{Author: Author{Kind: "human", ID: humanOperator()}}, ClientMessageID: operationID + "-request", Text: "请启动任务协作，按 Epic 范围执行，只发布任务分支，直接开始。"})
	if posted.Code != 200 {
		t.Fatal(posted.Code, posted.Body.String())
	}
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	input := config.Collaboration.Request
	input.Source, input.SourceSeq, input.Name = source, snapshot.LatestSeq, name
	input.TeamID, input.LeadRole, input.WorkerRoles = "", "", nil
	if len(integration) != 0 {
		input.Integration.NativeID = integration[0]
	}
	caller := agentCallerIdentity(MemberIdentity{RoomIdentity: source, AgentID: snapshot.Members[0].AgentID, MembershipID: snapshot.Members[0].MembershipID})
	return collaborationConversationRequest{ServiceInfo: svc.info, Caller: caller, OperationID: operationID, Input: input, StartImmediately: true}
}

func collaborationBrowserLaunched(t *testing.T, m *roomManager, request collaborationConversationRequest) map[string]any {
	t.Helper()
	plan, err := m.collaborationConversation(t.Context(), request, "plan")
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	before := len(m.index.Rooms)
	m.mu.Unlock()
	result, err := m.collaborationConversation(t.Context(), request, "launch")
	if err != nil {
		t.Fatal(err)
	}
	decode := func(value any) collaborationLaunchView {
		raw, _ := json.Marshal(value)
		var view collaborationLaunchView
		if err := json.Unmarshal(raw, &view); err != nil || view.Room == nil {
			t.Fatal(string(raw), err)
		}
		return view
	}
	first := decode(result)
	// Simulate a discarded successful response using the exact original intent.
	again, err := m.collaborationConversation(t.Context(), request, "launch")
	if err != nil {
		t.Fatal(err)
	}
	replay := decode(again)
	m.mu.Lock()
	after := len(m.index.Rooms)
	m.mu.Unlock()
	if replay.Room.RoomIdentity != first.Room.RoomIdentity || after != before+1 {
		t.Fatal("launch replay replaced or duplicated Room")
	}
	return map[string]any{"source": request.RoomIdentity, "launched": replay, "plan": plan}
}
