package room

import (
	"encoding/json"
	"io"
	"net/http"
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
	if lead.AgentID != "lead" || lead.Name != "lead" || !strings.Contains(lead.Instructions, "start-scoped-work") || worker.AgentID != collaborationWorkerID || worker.Instructions != collaborationWorkerInstructions || len(worker.ToolEnv) != 0 {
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

func TestCollaborationGenericLegacyLeadInputUsesCurrentIdentity(t *testing.T) {
	m, req, _ := collaborationMembersFixture(t)
	m.defaultRuntime = m.teams["software-development"].Runtime
	req.TeamID, req.LeadRole, req.WorkerRoles = "", legacyCollaborationLeadID, nil
	room := createCollaborationRoom(t, m, req)
	saved, _ := readManagedRoom(t, m, room)
	if saved.Members[0].AgentID != "lead" || saved.Collaboration.Request.LeadRole != "lead" || saved.Collaboration.Definition.Lead.AgentID != "lead" {
		t.Fatal("new collaboration retained the obsolete default identity", saved)
	}
	if again := createCollaborationRoom(t, m, req); again.RoomIdentity != room.RoomIdentity {
		t.Fatal("legacy input retry created another collaboration")
	}
}

func TestCollaborationGenericLegacyReceiptKeepsFrozenLead(t *testing.T) {
	m, req, _ := collaborationMembersFixture(t)
	m.defaultRuntime = m.teams["software-development"].Runtime
	req.TeamID, req.LeadRole, req.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, req)
	saved, _ := readManagedRoom(t, m, room)
	// Model the accepted pre-upgrade configuration, including its original profile.
	saved.Members[0].AgentID = legacyCollaborationLeadID
	saved.Members[0].Runner.Profile = "collaboration/" + legacyCollaborationLeadID
	saved.Collaboration.Request.LeadRole = legacyCollaborationLeadID
	saved.Collaboration.Definition.Lead.AgentID = legacyCollaborationLeadID
	path := filepath.Join(m.roomDir(room.RoomID), "room-config.json")
	if err := m.store.save(path, saved, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m.defaultRuntime = nil
	if again := createCollaborationRoom(t, m, req); again.RoomIdentity != room.RoomIdentity {
		t.Fatal("upgrade replaced an accepted collaboration")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("replay rewrote the frozen legacy identity", err)
	}
}

func TestTaskLinkPreviewWithoutExecution(t *testing.T) {
	t.Setenv("USER", humanCaller.ID)
	m, req, dir := collaborationMembersFixture(t)
	scionConsumerIsolation(t, m, filepath.Join(dir, "scn"))
	m.config.access, _, _ = accessFixture(t)
	bindFixtureAccessSubject(m.config.access, humanCaller.ID)
	m.config.execution = nil
	svc, _ := m.runtimeServiceLocked(req.Source)
	q := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.Source, ServiceEpoch: svc.info.ServiceEpoch, Caller: humanCaller}}
	w := managerHTTP(m, "/v1/collaboration/task-link-options", q)
	var options taskLinkOptions
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &options) != nil || !options.Enabled || len(options.Accounts) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	a := options.Accounts[0]
	q.PlatformID, q.PlatformVersion, q.TaskURL = a.ID, a.Version, a.Instance+"/fixture/repo/issues/1"
	const path = "/v1/collaboration/task-link-preview"
	rooms := len(m.index.Rooms)
	for _, change := range []func(*collaborationUIRequest){
		func(x *collaborationUIRequest) { x.PlatformVersion++ },
		func(x *collaborationUIRequest) { x.Root = req.Integration },
		func(x *collaborationUIRequest) { x.TaskURL = "https://other.invalid/fixture/repo/issues/1" },
		func(x *collaborationUIRequest) { x.Caller = agentCaller("agent", "fake") },
	} {
		bad := q
		change(&bad)
		if w = managerHTTP(m, path, taskLinkRequest{collaborationUIRequest: bad, Binding: a.Binding}); w.Code < 400 || w.Code >= 500 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	check := func(count int) {
		t.Helper()
		data, _ := os.ReadFile(filepath.Join(dir, "queries"))
		if strings.Count(string(data), "GET ") != count || strings.Count(string(data), "\n") != count || len(m.index.Rooms) != rooms {
			t.Fatal(string(data), len(m.index.Rooms))
		}
	}
	check(0)
	read := func(count int) {
		t.Helper()
		w = managerHTTP(m, path, taskLinkRequest{collaborationUIRequest: q, Binding: a.Binding})
		var v taskScopePreview
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Root != req.Root || v.TaskURL != q.TaskURL || v.ObservedAt.IsZero() || len(v.Tasks) != count || v.Tasks[0].Ref != req.Root || strings.Contains(w.Body.String(), "repository_readiness") {
			t.Fatal(w.Code, w.Body.String())
		}
		if count == 2 && (v.Tasks[0].Kind != "epic" || len(v.Tasks[1].Relations) != 1 || v.Tasks[1].NativeState != "open") {
			t.Fatal(v)
		}
		if count == 1 && v.Tasks[0].Kind != "task" {
			t.Fatal(v)
		}
	}
	read(2)
	check(2)
	show, err := os.ReadFile(filepath.Join(dir, "show.json"))
	if err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string]string{"show.json": strings.Replace(string(show), `"epic"`, `"task"`, 1), "ls.json": `{"issues":[],"totalCount":"0"}`} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read(1)
	check(4)
	// An incomplete response must not expose even the successfully read root.
	if err := os.WriteFile(filepath.Join(dir, "ls.json"), []byte(`{"issues":[],"totalCount":"1"}`), 0600); err != nil {
		t.Fatal(err)
	}
	w = managerHTTP(m, path, taskLinkRequest{collaborationUIRequest: q, Binding: a.Binding})
	if w.Code != 409 || !strings.Contains(w.Body.String(), "更小的根任务") || strings.Contains(w.Body.String(), "Synthetic task body") {
		t.Fatal(w.Code, w.Body.String())
	}
	check(6)
	denied := 0
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
		denied++
		return &http.Response{StatusCode: 403, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	w = managerHTTP(m, path, taskLinkRequest{collaborationUIRequest: q, Binding: a.Binding})
	if w.Code != 403 || !strings.Contains(w.Body.String(), "所选账号") || denied != 1 {
		t.Fatal(w.Code, w.Body.String(), denied)
	}
}
