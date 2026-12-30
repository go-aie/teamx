package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCollaborationConversationLaunchBoundSourceAndReplay(t *testing.T) {
	parallelFixtureTest(t)
	m, old, _, _ := dispatchFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	m.mu.Lock()
	e, _ := m.workspaceRoom(old.RoomIdentity)
	c, _ := m.readWorkspaceRoomConfig(e)
	in := c.Collaboration.Request
	source, _ := m.runtimeServiceLocked(in.Source)
	snapshot, _ := source.store.LoadRoom()
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.teams = map[string]teamDefinition{}
	m.mu.Unlock()
	// This is a new explicit request, separate from dispatchFixture's launch.
	managedPost(t, m, source, "start another collaboration immediately")
	latest, err := source.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	in.SourceSeq = latest.LatestSeq
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.Source, in.Name = RoomIdentity{}, "Conversation launch"
	caller := agentCallerIdentity(MemberIdentity{RoomIdentity: source.info.RoomIdentity, AgentID: snapshot.Members[0].AgentID, MembershipID: snapshot.Members[0].MembershipID})
	access := m.config.access
	credential, release, err := access.issueExecution(executionBinding{ServiceInfo: source.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	handler := access.wrap(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "127.0.0.1:8088"; handler.ServeHTTP(w, r) }))
	defer server.Close()
	values := map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": source.info.RoomID, "TEAMX_ROOM_INSTANCE": source.info.RoomInstance, "TEAMX_SERVICE_EPOCH": source.info.ServiceEpoch, "TEAMX_AGENT_ID": caller.ID, "TEAMX_MEMBERSHIP_ID": caller.MembershipID, "TEAMX_EXECUTION_TOKEN": credential}
	env := func(k string) string { return values[k] }
	plan, _ := json.Marshal(map[string]any{"source_seq": in.SourceSeq})
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(plan), &out, io.Discard, env); err != nil || !strings.Contains(out.String(), "accounts") {
		t.Fatal("authenticated plan", err, out.String())
	}
	// A forged source Room and a nonexistent human source never create work.
	bad := collaborationConversationRequest{ServiceInfo: source.info, Caller: caller, OperationID: "conversation-forged", Input: in}
	bad.Input.Source = old.RoomIdentity
	if _, err := m.collaborationConversation(t.Context(), bad, "launch"); err == nil {
		t.Fatal("cross-Room launch accepted")
	}
	bad.Input.Source, bad.Input.SourceSeq = RoomIdentity{}, 99999
	if _, err := m.collaborationConversation(t.Context(), bad, "launch"); err == nil {
		t.Fatal("invented human source accepted")
	}
	body := launchImmediateSelection(t, in)
	var result struct {
		Room   roomSummary `json:"room"`
		Status string      `json:"status"`
	}
	for i := 0; i < 100; i++ {
		out.Reset()
		if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "conversation-launch"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
			_, diagnostic := m.collaborationConversation(t.Context(), collaborationConversationRequest{ServiceInfo: source.info, Caller: caller, OperationID: "conversation-launch", Input: in}, "launch")
			t.Fatal(err, diagnostic, i, out.String())
		}
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Status == "dispatch_enabled" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if result.Status != "dispatch_enabled" {
		t.Fatal("launch never continued original Workspace", result)
	}
	launched := result.Room.RoomIdentity
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "conversation-launch"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal("launch replay", err)
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Room.RoomIdentity != launched {
		t.Fatal("replay replaced the linked Room", err, out.String())
	}
	m.mu.Lock()
	count, operations := 0, 0
	for _, e := range m.index.Rooms {
		if e.CreateID == "conversation-launch" {
			count++
		}
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == launched {
			operations++
		}
	}
	m.mu.Unlock()
	if count != 1 || operations != 1 {
		t.Fatal("launch duplicated durable operations", count, operations)
	}
	// A replay after a human pause must not undo the saved pause intent.
	v, err := m.controlCollaboration(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: launched, ServiceEpoch: m.epoch}, Caller: humanCaller, Action: "status"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.controlCollaboration(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: launched, ServiceEpoch: m.epoch}, Caller: humanCaller, Action: "pause_dispatch", ExpectedRevision: v.Revision, OperationID: "human-hold"})
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "conversation-launch"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Status != "dispatch_paused" {
		t.Fatal("launch replay hid human pause", err, out.String())
	}
	m.mu.Lock()
	control, _ := m.loadCollaborationControl(launched)
	m.mu.Unlock()
	if !control.DispatchPaused {
		t.Fatal("launch replay resumed human pause")
	}
}

func TestCollaborationConversationOverviewOnlyLead(t *testing.T) {
	parallelFixtureTest(t)
	m, room, start := collaborationWorkerFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	collaborationExecutionOperation(t, m, "start", start)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	e, _ := m.workspaceRoom(room.RoomIdentity)
	c, _ := m.readWorkspaceRoomConfig(e)
	m.mu.Unlock()
	q := collaborationConversationRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(c.Collaboration.Definition.Lead)}
	value, err := m.collaborationConversation(t.Context(), q, "overview")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(value)
	if !strings.Contains(string(raw), start.AssignmentID) || !strings.Contains(string(raw), `"scope"`) || strings.Contains(string(raw), "claim_ref") || strings.Contains(string(raw), "instructions") {
		t.Fatal("overview lost execution facts or exposed private configuration", string(raw))
	}
	run := svc.collaborationExecution(start.AssignmentID)
	q.Caller = agentCallerIdentity(run.Snapshot().Assignment.Worker)
	for _, action := range []string{"overview", "plan", "launch"} {
		if _, err := m.collaborationConversation(t.Context(), q, action); err == nil {
			t.Fatal("worker obtained lead/source capabilities", action)
		}
	}
	if _, err := m.collaborationLaunchStatus(t.Context(), collaborationLaunchStatusRequest{ServiceInfo: q.ServiceInfo, Caller: q.Caller, OperationID: "original-launch"}); !errors.Is(err, ErrIdentity) {
		t.Fatal("worker obtained launch result access", err)
	}

}
