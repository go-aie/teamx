package room

import (
	"encoding/json"
	"errors"
	"github.com/go-aie/actorx"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
)

// Collaboration starts with an already verified account. Bind the fixture
// identity to this profile through the registry. Subsequent account Calls
// still read the credentials and run the selected adapter normally.
func collaborationAccount(t *testing.T, m *roomManager) (managedPlatform, string) {
	t.Helper()
	c, dir := saveScionWorkspaceAccount(t, m)
	m.mu.Lock()
	defer m.mu.Unlock()
	ticket, err := m.platforms.BeginVerification(c.ID, c.Version)
	if err != nil {
		t.Fatal(err)
	}
	c.Platform, err = m.platforms.CompleteVerification(ticket, platform.Validation{
		Status: "valid", CheckedAt: time.Now().UTC(), Username: "alice",
		Account: platform.AccountIdentity{
			IdentityScope: platform.IdentityScope{Provider: c.Provider, Instance: c.URL},
			ID:            platform.ExternalID{Namespace: "scion:subject", Value: "alice"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, dir
}

// The source supplies the persisted human request and member identity. Only
// the collaboration Room needs running Lead and Worker actors.
func collaborationSource(t *testing.T) (*roomManager, collaborationCreateRequest, string) {
	t.Helper()
	m := activationTestManager(t)
	m.config.environment = os.Environ()
	source := managerCreateWithMembers(t, m, "scion-workspace", 1)
	svc := eventLiveService(t, &eventHarness{m: m, room: source})
	c, dir := collaborationAccount(t, m)
	managedPost(t, m, svc, "start-scoped-work")
	state, err := readPublishedRoom(m.roomDir(source.RoomID), source.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	return m, assignmentCreateRequest(m, source.RoomIdentity, state.LatestSeq, c), dir
}

// The selected Scion adapter, account Call and native subprocess are real. Only
// its remote JSON is deterministic; this never contacts a Hub or runs a model.
func collaborationMembersFixture(t *testing.T) (*roomManager, collaborationCreateRequest, string) {
	t.Helper()
	m, create, dir := collaborationSource(t)
	m.factory = controlledActivationFactory(nil, nil)
	fixture := strings.Replace(scionWorkspaceFixture, "mode=open(root+'/mode').read()", `if args[:4]==['--json','--repo','fixture/repo','issue']:
 open(root+'/queries','a').write(json.dumps(args)+'\n')
 assert args[4] in ['show','ls']
 print(open(root+('/show.json' if args[4]=='show' else '/ls.json')).read());sys.exit()
mode=open(root+'/mode').read()`, 1)
	fixture = strings.Replace(fixture, "mode=open(root+'/mode').read()", `if args[:3]==['--json','repo','ls']:
 print(json.dumps(dict(schema='scion.cli.repos/v1',repos=[dict(schema='scion.cli.repo/v1',name='fixture/repo',created_at_ms=100,description='test repository')],truncated=False)));sys.exit()
mode=open(root+'/mode').read()`, 1)
	fixture = strings.Replace(fixture, "if args==['--version']:", `if args in (['--help'], ['status','--help'], ['status'], ['--json','status'], ['rev-parse','HEAD'], ['--json','rev-parse','HEAD']):
 print("worker-read");sys.exit()
if args==['--version']:`, 1)
	fixture = strings.ReplaceAll(fixture, "demo/teamx-demo", "fixture/repo")
	if err := os.WriteFile(filepath.Join(dir, "scn"), []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	for name, fixture := range map[string]string{"show": "rest-show", "ls": "rest-list"} {
		data, err := os.ReadFile("../platform/scion/testdata/tasks/" + fixture + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Host != "scion.invalid" || r.Header.Get("Authorization") != "Bearer alice" {
			return nil, errors.New("unexpected task account request")
		}
		name := "ls"
		if strings.HasSuffix(r.URL.Path, "/1") {
			name = "show"
		}
		data, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil {
			return nil, err
		}
		f, err := os.OpenFile(filepath.Join(dir, "queries"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
		if err != nil {
			return nil, err
		}
		_, err = f.WriteString(r.Method + " " + r.URL.RequestURI() + "\n")
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data))), Header: http.Header{}}, nil
	})
	return m, create, dir
}

func assignmentCreateRequest(m *roomManager, source RoomIdentity, seq uint64, c managedPlatform) collaborationCreateRequest {
	root := taskapi.TaskRef{Provider: "scion", Instance: c.URL, Scope: "fixture/repo", NativeID: "1"}
	integration := root
	integration.NativeID = "2"
	return collaborationCreateRequest{ServiceEpoch: m.epoch, Caller: humanCaller, CreateID: "collaboration-create", collaborationSelection: collaborationSelection{DeliveryMode: "task_branch", Source: source, SourceSeq: seq, TeamID: "software-development", LeadRole: "reviewer", WorkerRoles: []string{"developer"}, Name: "Scoped work", Root: root, Integration: integration, PlatformID: c.ID, PlatformVersion: c.Version, BranchScope: []string{"task/*"}, OperationScope: []string{"publish-task-branch"}}}
}
func createCollaborationRoom(t *testing.T, m *roomManager, req collaborationCreateRequest) roomSummary {
	t.Helper()
	w := managerHTTP(m, "/v1/collaboration/create", req)
	var result roomSummary
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	return result
}
func collaborationMemberOperation(t *testing.T, m *roomManager, action string, req collaborationMemberRequest) collaborationView {
	t.Helper()
	w := managerHTTP(m, "/v1/collaboration/"+action, req)
	var result collaborationView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	return result
}
func collaborationMemberTestRequest(m *roomManager, r roomSummary, id string) collaborationMemberRequest {
	return collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: humanCaller, RoomIdentity: r.RoomIdentity, OperationID: id}
}
func TestCollaborationMembersCreatePrepareRetireAndNewIdentity(t *testing.T) {
	parallelFixtureTest(t)
	m, req, dir := collaborationMembersFixture(t)
	before, err := readPublishedRoom(m.roomDir(req.Source.RoomID), req.Source)
	if err != nil {
		t.Fatal(err)
	}
	r := createCollaborationRoom(t, m, req)
	c, state := readManagedRoom(t, m, r)
	if c.Version != collaborationConfigVersion || state.Version != collaborationRoomVersion || len(c.Members) != 1 || c.Members[0].Participation != ParticipationLead || c.Collaboration.Definition.MaxParallelWorkers != 3 {
		t.Fatal(c)
	}
	source, _ := readPublishedRoom(m.roomDir(req.Source.RoomID), req.Source)
	if !reflect.DeepEqual(source, before) {
		t.Fatal("source conversation changed")
	}
	read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, r, ""))
	if read.Scope == nil || read.Scope.Root != req.Root || read.Scope.Lead != c.Collaboration.Definition.Lead {
		t.Fatal("read lost fixed scope", read)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "queries"))
	delete(m.teams, "software-development")
	again := createCollaborationRoom(t, m, req)
	more, _ := os.ReadFile(filepath.Join(dir, "queries"))
	if again.RoomIdentity != r.RoomIdentity || string(calls) != string(more) {
		t.Fatal("create replay lost frozen receipt")
	}
	conflict := req
	conflict.Name = "different"
	if w := managerHTTP(m, "/v1/collaboration/create", conflict); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	prepare := collaborationMemberTestRequest(m, r, "prepare-one")
	prepare.ExpectedRevision = 1
	prepare.Task = req.Integration
	prepare.Preset = "developer"
	v := collaborationMemberOperation(t, m, "prepare", prepare)
	if len(v.Assignments) != 1 || v.Assignments[0].Phase != "prepared" {
		t.Fatal(v)
	}
	if retry := collaborationMemberOperation(t, m, "prepare", prepare); !reflect.DeepEqual(v, retry) {
		t.Fatal("prepare replay changed identity")
	}
	c, state = readManagedRoom(t, m, r)
	member := c.Members[1]
	if len(state.Members) != 2 || member.Participation != ParticipationWorker || member.AgentID == "developer" || member.Runner != managedRunner(c, member.AgentID) || member.Instructions != "private-role-developer" || member.Workspace == c.Members[0].Workspace {
		t.Fatal(member)
	}
	if err := os.WriteFile(filepath.Join(m.roomDir(r.RoomID), member.Workspace, "work.txt"), []byte("retained"), 0600); err != nil {
		t.Fatal(err)
	}
	bindings, err := m.readToolBindingsLocked(r.RoomIdentity)
	if err != nil || len(bindings.Bindings) != 0 {
		t.Fatal("worker inherited tools", bindings, err)
	}
	if _, err := m.activationConfig(r.RoomIdentity); !errors.Is(err, collaboration.ErrPrepared) {
		t.Fatal("prepared execution admitted", err)
	}
	retire := collaborationMemberTestRequest(m, r, "retire-one")
	retire.AssignmentID = v.Assignments[0].ID
	retire.ExpectedRevision = v.Revision
	archived := collaborationMemberOperation(t, m, "retire", retire)
	if archived.Assignments[0].Phase != "archived" {
		t.Fatal(archived)
	}
	if retry := collaborationMemberOperation(t, m, "retire", retire); !reflect.DeepEqual(archived, retry) {
		t.Fatal("retire replay changed receipt")
	}
	c, state = readManagedRoom(t, m, r)
	if len(c.Members) != 1 || len(state.Members) != 1 {
		t.Fatal("archived member still active")
	}
	if data, err := os.ReadFile(filepath.Join(m.roomDir(r.RoomID), member.Workspace, "work.txt")); err != nil || string(data) != "retained" {
		t.Fatal("archive lost workspace", err)
	}
	prepare.OperationID = "prepare-next"
	prepare.ExpectedRevision = archived.Revision
	next := collaborationMemberOperation(t, m, "prepare", prepare)
	if next.Assignments[1].Worker == v.Assignments[0].Worker {
		t.Fatal("new assignment reused identity")
	}
	if err := m.validateIndex(); err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationMembersMissingSourceAndAdmission(t *testing.T) {
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), emptyPlatformCatalog())
	// Task lookup requires a published human message, but no running Room.
	source := managerCreateWithMembers(t, m, "source", 1)
	_, state := readManagedRoom(t, m, source)
	state.LatestSeq, state.Revision = 1, 1
	state.Messages = []RoomMessage{{Seq: 1, ClientMessageID: "start", Author: humanCaller.Author, Text: "start", CreatedAt: source.CreatedAt}}
	store, err := OpenStore(m.roomDir(source.RoomID), source.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(store.SaveRoom(state), store.Close()); err != nil {
		t.Fatal(err)
	}

	req := collaborationCreateRequest{ServiceEpoch: m.epoch, Caller: humanCaller, CreateID: "unsupported"}
	req.Source = source.RoomIdentity
	req.Root = taskapi.TaskRef{Provider: "scion", Instance: "https://scion.invalid", Scope: "fixture/repo", NativeID: "1"}
	check := func(status int, code string) {
		t.Helper()
		w := managerHTTP(m, "/v1/collaboration/create", req)
		var failure apiError
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
		if len(m.index.Rooms) != 1 || m.index.Rooms[0].RoomIdentity != source.RoomIdentity || len(m.runtimes) != 0 {
			t.Fatal("rejected request changed the room catalog or started a runtime")
		}
	}
	check(403, "identity")
	req.SourceSeq = state.LatestSeq
	check(409, "task_source_unsupported")
	req.Caller = agentCaller("worker", "generation")
	check(403, "identity")
	req.Caller = humanCaller
	req.MaxParallelWorkers = 32
	check(400, "request")
}

func TestCollaborationMembersSingleSlotAndFailedPreparation(t *testing.T) {
	parallelFixtureTest(t)
	m, req, _ := assignmentRoomSource(t)
	req.MaxParallelWorkers = 1
	r := createCollaborationRoom(t, m, req)
	prepare := collaborationMemberTestRequest(m, r, "prepare-one")
	prepare.Task = req.Integration
	prepare.Preset = "developer"
	prepare.ExpectedRevision = 1
	// A failure after the durable identity reservation keeps the original slot.
	m.workspaceRun = nil
	c, _ := readManagedRoom(t, m, r)
	blocked := filepath.Join(m.roomDir(r.RoomID), c.Workspace.Root)
	if err := os.RemoveAll(blocked); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("obstructed"), 0600); err != nil {
		t.Fatal(err)
	}
	if w := managerHTTP(m, "/v1/collaboration/prepare", prepare); w.Code == 200 {
		t.Fatal("preparation obstruction ignored")
	}
	j, err := m.loadCollaborationJournal(r.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Assignments) != 1 || j.Pending == nil || j.Assignments[0].Phase != "preparing" {
		t.Fatal(j)
	}
	original := j.Assignments[0].Worker
	other := prepare
	other.OperationID = "other"
	other.Task = req.Root
	other.ExpectedRevision = j.Revision
	if w := managerHTTP(m, "/v1/collaboration/prepare", other); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	v := collaborationMemberOperation(t, m, "prepare", prepare)
	if v.Assignments[0].Worker != original || v.Assignments[0].Phase != "prepared" {
		t.Fatal("retry replaced reserved worker")
	}
	other.ExpectedRevision = v.Revision
	if w := managerHTTP(m, "/v1/collaboration/prepare", other); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestCollaborationMembersTransactionRecovery(t *testing.T) {
	parallelFixtureTest(t)
	for _, action := range []string{"prepare", "retire"} {
		for _, window := range []string{"config", "receipt", "unknown-config"} {
			t.Run(action+"/"+window, func(t *testing.T) {
				m, req, _ := assignmentRoomSource(t)
				r := createCollaborationRoom(t, m, req)
				q := collaborationMemberTestRequest(m, r, "prepare-one")
				q.Task = req.Integration
				q.Preset = "developer"
				q.ExpectedRevision = 1
				if action == "retire" {
					v := collaborationMemberOperation(t, m, "prepare", q)
					q = collaborationMemberTestRequest(m, r, "retire-one")
					q.AssignmentID = v.Assignments[0].ID
					q.ExpectedRevision = v.Revision
				}
				ops := m.store.ops
				failed := false
				if window == "unknown-config" {
					m.store.ops.syncDir = func(path string) error {
						// Root writer syncs the Room directory only for room-config.json here.
						if !failed && path == m.roomDir(r.RoomID) {
							failed = true
							return errors.New("injected uncertain directory sync")
						}
						return ops.syncDir(path)
					}
				} else {
					m.store.ops.rename = func(from, to string) error {
						fail := window == "config" && filepath.Base(to) == "room-config.json"
						if window == "receipt" && filepath.Base(to) == "members.json" {
							var j collaborationJournal
							if err := readSnapshot(from, &j, maxCollaborationJournalBytes); err == nil {
								fail = j.Pending == nil
							}
						}
						if fail && !failed {
							failed = true
							return errors.New("injected commit window")
						}
						return ops.rename(from, to)
					}
				}
				w := managerHTTP(m, "/v1/collaboration/"+action, q)
				if w.Code == 200 || !failed {
					t.Fatal("fault did not reach transaction", w.Code, w.Body.String())
				}
				m.store.ops = ops
				journal, err := m.loadCollaborationJournal(r.RoomIdentity)
				if err != nil {
					t.Fatal(err)
				}
				original := journal.Assignments[0].Worker
				root, catalog := m.store.dir, m.platformCatalog
				if err := m.close(); err != nil {
					t.Fatal(err)
				}
				restored := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
				q.ServiceEpoch = restored.epoch
				v := collaborationMemberOperation(t, restored, action, q)
				want := "prepared"
				if action == "retire" {
					want = "archived"
				}
				if len(v.Assignments) != 1 || v.Assignments[0].Worker != original || v.Assignments[0].Phase != want {
					t.Fatal(v)
				}
				if err := restored.validateIndex(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestCollaborationMembersRemovedContributionBlocksActivation(t *testing.T) {
	parallelFixtureTest(t)
	m, req, _ := assignmentRoomSource(t)
	r := createCollaborationRoom(t, m, req)
	defs := m.platformCatalog.Definitions()
	factories := []platforms.Factory{}
	for _, d := range defs {
		d.Collaboration = nil
		factories = append(factories, func() platforms.Definition { return d })
	}
	catalog, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	// Composition is immutable while services run. Reopen with the removed
	// contribution instead of racing an active service's catalog readers.
	dir := m.store.dir
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m = testManagerWithCatalog(t, dir, managerTestProfiles(t), catalog)
	if _, err := m.activationConfig(r.RoomIdentity); !errors.Is(err, taskapi.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestCollaborationMembersCreationRecoveryKeepsReservation(t *testing.T) {
	parallelFixtureTest(t)
	for _, window := range []string{"journal", "ready-receipt"} {
		t.Run(window, func(t *testing.T) {
			m, req, dir := collaborationMembersFixture(t)
			ops := m.store.ops
			failed := false
			m.store.ops.rename = func(from, to string) error {
				fail := window == "config" && filepath.Base(to) == "room-config.json" || window == "journal" && filepath.Base(to) == "members.json"
				if window == "ready-receipt" && filepath.Base(to) == "rooms.json" {
					var index roomsIndex
					if err := readSnapshot(from, &index, maxRoomsFileBytes); err == nil {
						for _, e := range index.Rooms {
							if e.CreateID == req.CreateID && e.Status == "ready" {
								fail = true
							}
						}
					}
				}
				if fail && !failed {
					failed = true
					return errors.New("injected create window")
				}
				return ops.rename(from, to)
			}
			w := managerHTTP(m, "/v1/collaboration/create", req)
			if w.Code == 200 || !failed {
				t.Fatal(w.Code, w.Body.String())
			}
			m.store.ops = ops
			var reserved RoomIdentity
			for _, e := range m.index.Rooms {
				if e.CreateID == req.CreateID {
					reserved = e.RoomIdentity
				}
			}
			calls, _ := os.ReadFile(filepath.Join(dir, "queries"))
			root, catalog := m.store.dir, m.platformCatalog
			if err := m.close(); err != nil {
				t.Fatal(err)
			}
			restored := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
			restored.teams = nil // recovery uses only the original frozen config and identities
			req.ServiceEpoch = restored.epoch
			r := createCollaborationRoom(t, restored, req)
			after, _ := os.ReadFile(filepath.Join(dir, "queries"))
			if r.RoomIdentity != reserved || string(calls) != string(after) {
				t.Fatal("recovery replaced original reservation or queried again")
			}
		})
	}
}

func TestCollaborationMembersArchiveRetainsNativeHistoryAndProof(t *testing.T) {
	parallelFixtureTest(t)
	m, req, _ := assignmentRoomSource(t)
	r := createCollaborationRoom(t, m, req)
	prepare := collaborationMemberTestRequest(m, r, "prepare-proof")
	prepare.Task = req.Integration
	prepare.Preset = "developer"
	prepare.ExpectedRevision = 1
	v := collaborationMemberOperation(t, m, "prepare", prepare)
	worker := v.Assignments[0].Worker
	store, err := openStoreWithCatalog(m.roomDir(r.RoomID), r.RoomID, nil, m.platformCatalog)
	if err != nil {
		t.Fatal(err)
	}
	native, err := NewRoom(store)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := actorx.NewRuntime(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	addr, err := rt.Spawn(native)
	if err != nil {
		t.Fatal(err)
	}
	_, err = addr.Call[PostReceipt](t.Context(), AppendDirectedMessage{RoomIdentity: r.RoomIdentity, Caller: humanCaller, ClientMessageID: "local-update", Text: "Retain this original body", Directed: RoomDirected{Category: "human_update", Targets: []string{worker.MembershipID}, SourceRef: "assignment/" + v.Assignments[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := addr.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: r.RoomIdentity, Caller: agentCaller(worker.AgentID, worker.MembershipID), Mode: ReadUnread})
	if err != nil || page.ReadReceipt == "" {
		t.Fatal(page, err)
	}
	confirmed, err := addr.Call[ReadConfirmation](t.Context(), ConfirmRead{MemberIdentity: worker, ReadReceipt: page.ReadReceipt})
	if err != nil {
		t.Fatal(err)
	}
	// Generic roster mutation stays closed even with native actor access.
	if _, err = addr.Call[MemberInfo](t.Context(), RemoveMember{MemberIdentity: worker}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	before, err := store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	proof := before.ReadProofs[worker.MembershipID]
	if confirmed.ReadThrough != before.LatestSeq {
		t.Fatal(confirmed)
	}
	if err := rt.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	retire := collaborationMemberTestRequest(m, r, "retire-proof")
	retire.AssignmentID = v.Assignments[0].ID
	retire.ExpectedRevision = v.Revision
	collaborationMemberOperation(t, m, "retire", retire)
	after, err := readPublishedRoom(m.roomDir(r.RoomID), r.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	j, err := m.loadCollaborationJournal(r.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.Messages, after.Messages) || !reflect.DeepEqual(before.InputLog, after.InputLog) || !reflect.DeepEqual(before.DirectedReceipts, after.DirectedReceipts) ||
		j.Assignments[0].ReadProof == nil || !reflect.DeepEqual(proof, *j.Assignments[0].ReadProof) || j.Assignments[0].RetiredMember.ReadThrough != confirmed.ReadThrough {
		t.Fatal("archive lost or rewrote native history/proof")
	}
	if _, ok := after.ReadProofs[worker.MembershipID]; ok {
		t.Fatal("retired member remains in active proof table")
	}
	root, catalog := m.store.dir, m.platformCatalog
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
	j, err = restored.loadCollaborationJournal(r.RoomIdentity)
	if err != nil || j.Assignments[0].Phase != "archived" || j.Assignments[0].ReadProof == nil {
		t.Fatal(j, err)
	}
}

func TestCollaborationMembersNativeWorkspaceAndHistoricalRoster(t *testing.T) {
	parallelFixtureTest(t)
	m, req, dir := collaborationMembersFixture(t)
	r := createCollaborationRoom(t, m, req)
	apply := workspaceApplyRequest{ServiceEpoch: m.epoch, Caller: humanCaller, RoomIdentity: r.RoomIdentity, OperationID: strings.Repeat("a", 32), ExpectedVersion: 1, PlatformVersion: req.PlatformVersion,
		Target: workspaceConfig{Root: "workspaces", Repository: &workspaceRepository{Kind: "scion", URL: req.Root.Instance + "/" + req.Root.Scope}, Binding: &workspaceBinding{Provider: req.Root.Provider, URL: req.Root.Instance, Project: req.Root.Scope, PlatformID: req.PlatformID}}}
	applyWorkspace(t, m, apply)
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op.Status, op.Phase, op.ErrorCode)
	}
	leadConfig, _ := readManagedRoom(t, m, r)
	sentinel := filepath.Join(m.roomDir(r.RoomID), leadConfig.Members[0].Workspace) + ".clone-pending"
	if err := os.WriteFile(sentinel, []byte("existing member must not be prepared again"), 0600); err != nil {
		t.Fatal(err)
	}
	prepare := collaborationMemberTestRequest(m, r, "prepare-native")
	prepare.Task = req.Integration
	prepare.Preset = "developer"
	prepare.ExpectedRevision = 1
	v := collaborationMemberOperation(t, m, "prepare", prepare)
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatal("existing member preparation marker changed", err)
	}
	if err := os.Remove(sentinel); err != nil {
		t.Fatal(err)
	}
	c, _ := readManagedRoom(t, m, r)
	if !strings.Contains(c.Members[1].Instructions, "原生 Scion 工作副本") {
		t.Fatal("worker omitted workspace guidance")
	}
	for _, member := range c.Members {
		state := filepath.Join(m.roomDir(r.RoomID), member.Workspace, ".scion", "state.json")
		if _, err := os.Stat(state); err != nil {
			t.Fatal("independent native working copy missing", err)
		}
	}
	if count, _ := os.ReadFile(filepath.Join(dir, "clones")); string(count) != "2" {
		t.Fatal("unexpected clone count", string(count))
	}
	if err := m.validateIndex(); err != nil {
		t.Fatal("completed Workspace receipt invalidated by worker add", err)
	}
	// The original Workspace owner cannot change a worker's frozen working copy.
	apply.OperationID = strings.Repeat("b", 32)
	apply.ExpectedVersion = c.WorkspaceVersion
	apply.Target.Root = "changed"
	if w := managerHTTP(m, "/v1/workspace/apply", apply); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	retire := collaborationMemberTestRequest(m, r, "retire-native")
	retire.AssignmentID = v.Assignments[0].ID
	retire.ExpectedRevision = v.Revision
	collaborationMemberOperation(t, m, "retire", retire)
	if err := m.validateIndex(); err != nil {
		t.Fatal("historical Workspace receipt invalidated by retirement", err)
	}
	root, catalog := m.store.dir, m.platformCatalog
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
	if _, err := restored.activationConfig(r.RoomIdentity); !errors.Is(err, collaboration.ErrPrepared) {
		t.Fatal("prepared collaboration Workspace enabled execution", err)
	}
}

func TestCollaborationMembersConcurrentReservationAndUnsettledRetirement(t *testing.T) {
	parallelFixtureTest(t)
	m, req, _ := assignmentRoomSource(t)
	req.MaxParallelWorkers = 1
	r := createCollaborationRoom(t, m, req)
	q := collaborationMemberTestRequest(m, r, "racing-one")
	q.Task = req.Integration
	q.Preset = "developer"
	q.ExpectedRevision = 1
	other := q
	other.OperationID = "racing-two"
	results := make(chan error, 2)
	go func() { _, err := m.changeCollaborationMember(q, "prepare"); results <- err }()
	go func() { _, err := m.changeCollaborationMember(other, "prepare"); results <- err }()
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal("reservation did not have exactly one winner", first, second)
	}
	j, err := m.loadCollaborationJournal(r.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Assignments) != 1 || j.Assignments[0].Phase != "prepared" {
		t.Fatal(j)
	}
	worker := j.Assignments[0].Worker
	store, err := openStoreWithCatalog(m.roomDir(r.RoomID), r.RoomID, nil, m.platformCatalog)
	if err != nil {
		t.Fatal(err)
	}
	// A recorded execution with no backend settlement cannot be discarded merely
	// because no service is currently open. This is synthetic failure evidence.
	if err := store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: worker, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "interrupted", Error: "unverified old execution"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	retire := collaborationMemberTestRequest(m, r, "unsettled-retirement")
	retire.AssignmentID = j.Assignments[0].ID
	retire.ExpectedRevision = j.Revision
	if _, err := m.changeCollaborationMember(retire, "retire"); err == nil {
		t.Fatal("unsettled member was archived")
	}
	j, err = m.loadCollaborationJournal(r.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if j.Pending == nil || j.Assignments[0].Phase != "retiring" {
		t.Fatal("retirement lost cleanup ownership")
	}
	q.OperationID = "replacement"
	q.Task = req.Root
	q.ExpectedRevision = j.Revision
	if _, err := m.changeCollaborationMember(q, "prepare"); !errors.Is(err, ErrBusy) {
		t.Fatal("unsettled assignment released its slot", err)
	}
	c, state := readManagedRoom(t, m, r)
	if len(c.Members) != 2 || len(state.Members) != 2 {
		t.Fatal("unsettled identity disappeared")
	}
}

func TestCollaborationMembersRejectsIncompleteScope(t *testing.T) {
	parallelFixtureTest(t)
	m, req, dir := collaborationMembersFixture(t)
	path := filepath.Join(dir, "ls.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body = []byte(strings.Replace(string(body), `"totalCount": "1"`, `"totalCount": "999"`, 1))
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	w := managerHTTP(m, "/v1/collaboration/create", req)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "capacity") {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(m.index.Rooms) != 1 {
		t.Fatal("incomplete task scope created a Room")
	}
}
