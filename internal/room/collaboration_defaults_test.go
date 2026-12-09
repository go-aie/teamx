package room

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCollaborationGenericWithoutTeamsFreezesAndRetires(t *testing.T) {
	m, req, _ := collaborationMembersFixture(t)
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.teams = map[string]teamDefinition{}
	req.TeamID, req.LeadRole, req.WorkerRoles, req.Name = "", "", nil, ""
	req.BranchScope, req.OperationScope = nil, nil
	r := createCollaborationRoom(t, m, req)
	c, _ := readManagedRoom(t, m, r)
	if c.TeamID != "" || r.TeamID != "" || len(c.Members) != 1 || len(c.Collaboration.WorkerPresets) != 1 {
		t.Fatalf("generic creation depends on a team: %+v", c)
	}
	lead, worker := c.Members[0], c.Collaboration.WorkerPresets[0]
	if lead.AgentID != collaborationLeadID || !strings.Contains(lead.Instructions, "start-scoped-work") || worker.AgentID != collaborationWorkerID || worker.Instructions != collaborationWorkerInstructions || len(worker.ToolEnv) != 0 {
		t.Fatalf("generic configuration or source context missing: %+v %+v", lead, worker)
	}
	if r.Name == "协作开发" || r.Name == "" || c.Runtime == nil || lead.Runner.Profile != "collaboration/"+collaborationLeadID {
		t.Fatal("name/runtime not resolved", r, lead)
	}
	// Retry is based on the frozen request even if runtime/templates disappear.
	m.defaultRuntime = nil
	if again := createCollaborationRoom(t, m, req); again.RoomIdentity != r.RoomIdentity {
		t.Fatal("generic create allocated a replacement")
	}
	prepare := collaborationMemberTestRequest(m, r, "generic-prepare")
	prepare.Task, prepare.Preset, prepare.ExpectedRevision = req.Integration, collaborationWorkerID, 1
	v := collaborationMemberOperation(t, m, "prepare", prepare)
	c, _ = readManagedRoom(t, m, r)
	first := c.Members[1]
	if first.Participation != ParticipationWorker || first.Instructions != worker.Instructions || first.Workspace == lead.Workspace || first.MembershipID == lead.MembershipID {
		t.Fatal("generic worker isolation lost", first)
	}
	if err := os.WriteFile(filepath.Join(m.roomDir(r.RoomID), first.Workspace, "retained.txt"), []byte("retained"), 0600); err != nil {
		t.Fatal(err)
	}
	retire := collaborationMemberTestRequest(m, r, "generic-retire")
	retire.AssignmentID, retire.ExpectedRevision = v.Assignments[0].ID, v.Revision
	v = collaborationMemberOperation(t, m, "retire", retire)
	prepare.OperationID, prepare.ExpectedRevision = "generic-next", v.Revision
	v = collaborationMemberOperation(t, m, "prepare", prepare)
	if v.Assignments[1].Worker == v.Assignments[0].Worker {
		t.Fatal("generic worker identity reused across tasks")
	}
	if data, err := os.ReadFile(filepath.Join(m.roomDir(r.RoomID), first.Workspace, "retained.txt")); err != nil || string(data) != "retained" {
		t.Fatal("retirement lost original workspace", err)
	}
	if err := m.validateIndex(); err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationPreviewLinkUsesSelectedAccount(t *testing.T) {
	m, req, dir := collaborationMembersFixture(t)
	q := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.Source, ServiceEpoch: m.epoch, Caller: humanCaller}, PlatformID: req.PlatformID, PlatformVersion: req.PlatformVersion, TaskURL: req.Root.Instance + "/fixture/repo/issues/1"}
	w := managerHTTP(m, "/v1/collaboration/preview", q)
	var body map[string]json.RawMessage
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	expected, _ := json.Marshal(req.Root)
	if !reflect.DeepEqual(body["root"], json.RawMessage(expected)) {
		t.Fatal("link did not resolve exact task identity", string(body["root"]))
	}
	before, _ := os.ReadFile(filepath.Join(dir, "queries"))
	q.TaskURL = "https://other.invalid/fixture/repo/issues/1"
	if w = managerHTTP(m, "/v1/collaboration/preview", q); w.Code != 400 {
		t.Fatal("cross-instance link accepted", w.Code, w.Body.String())
	}
	after, _ := os.ReadFile(filepath.Join(dir, "queries"))
	if string(before) != string(after) {
		t.Fatal("invalid link reached the remote task source")
	}
}

func TestCollaborationGenericFromDirectConversation(t *testing.T) {
	m, req, _ := collaborationMembersFixture(t)
	m.mu.Lock()
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.teams = map[string]teamDefinition{}
	source, err := m.create(roomSelection{CreateID: "direct-collaboration-source", IsDirect: true, AgentRoleID: assistantRoleID})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	svc := openRoomOK(t, m, source, "direct-collaboration-open")
	managedPost(t, m, svc, "start-scoped-direct")
	before, err := readPublishedRoom(m.roomDir(source.RoomID), source.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	req.Source, req.SourceSeq = source.RoomIdentity, before.LatestSeq
	req.TeamID, req.LeadRole, req.WorkerRoles = "", "", nil
	r := createCollaborationRoom(t, m, req)
	c, _ := readManagedRoom(t, m, r)
	after, err := readPublishedRoom(m.roomDir(source.RoomID), source.RoomIdentity)
	if err != nil || !reflect.DeepEqual(before, after) || !after.IsDirect || len(after.Members) != 1 || c.Collaboration.Definition.Lead.MembershipID == after.Members[0].MembershipID || c.IsDirect {
		t.Fatal("linked collaboration changed the original private conversation", err)
	}
}
