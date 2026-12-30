package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Both lead preparation and worker execution use the same account and
// native claim recorder, but only workers need a checkout and assignment.
func collaborationExecutionRoom(t *testing.T) (*roomManager, roomSummary, collaborationCreateRequest, string) {
	t.Helper()
	m, create, dir := collaborationMembersFixture(t)
	childData, e := os.ReadFile(filepath.Join(dir, "ls.json"))
	if e != nil {
		t.Fatal(e)
	}
	var page map[string]any
	_ = json.Unmarshal(childData, &page)
	child := page["issues"].([]any)[0].(map[string]any)
	child["relations"] = []any{}
	body, _ := json.Marshal(map[string]any{"issue": child})
	if e = os.WriteFile(filepath.Join(dir, "child.json"), body, 0600); e != nil {
		t.Fatal(e)
	}
	fixture, e := os.ReadFile(filepath.Join(dir, "scn"))
	if e != nil {
		t.Fatal(e)
	}
	begin := strings.Index(string(fixture), "if args[:4]==")
	end := strings.Index(string(fixture)[begin:], "mode=open(root+'/mode').read()") + begin
	command := `def save(v):
 p=root+'/child-'+str(os.getpid())+'.tmp';json.dump(v,open(p,'w'));os.replace(p,root+'/child.json')
if args[:3]==['--json','repo','ls']:
 print(json.dumps(dict(schema='scion.cli.repos/v1',repos=[dict(schema='scion.cli.repo/v1',name='fixture/repo',created_at_ms=100,description='test repository')],truncated=False)));sys.exit()
if args[:4]==['--json','--repo','fixture/repo','issue']:
 open(root+'/task-calls','a').write(json.dumps(args)+'\n')
 v=json.load(open(root+'/child.json'));i=v['issue'];now=int(time.time()*1000)
 cli=dict(i);cli.update(schema='scion.cli.issue/v1',number=2,state='open' if i['state']=='ISSUE_STATE_OPEN' else 'closed',created_at_ms=100,updated_at_ms=200,parent_number=1,relations=[])
 if args[4]=='claim':
  action=args[5]
  if action=='2':
   if open(root+'/mode').read()=='claim-conflict':
    print(json.dumps(dict(schema='scion.cli.error/v1',reason='ALREADY_CLAIMED',exit_code=1,message='private native diagnostic')));sys.exit(1)
   assert i.get('claim') is None
   claim=dict(schema='scion.cli.issue-claim/v1',repo='fixture/repo',number=2,run_id='fixture-run-private',fencing_token=7,lease_expires_at_ms=now+90000,claimed_at_ms=now,heartbeat_at_ms=now,stage='',last_progress='',last_branch='',last_commit='')
   i['claim']=dict(repo='fixture/repo',number='2',runId=claim['run_id'],fencingToken='7',leaseExpiresAtMs=str(claim['lease_expires_at_ms']),claimedAtMs=str(now),heartbeatAtMs=str(now))
   save(v);claim['issue']=cli;print(json.dumps(claim));sys.exit()
  assert '--run-id=fixture-run-private' in args and '--fencing-token=7' in args
  if action=='heartbeat':
   c=i['claim'];c['leaseExpiresAtMs']=str(now+300000);c['heartbeatAtMs']=str(now)
   claim=dict(schema='scion.cli.issue-claim/v1',repo='fixture/repo',number=2,run_id=c['runId'],fencing_token=7,lease_expires_at_ms=now+300000,claimed_at_ms=int(c['claimedAtMs']),heartbeat_at_ms=now,stage='',last_progress='',last_branch='',last_commit='')
   save(v);print(json.dumps(claim));sys.exit()
  if action=='release':
   i.pop('claim',None);save(v);cli.pop('claim',None);print(json.dumps(cli));sys.exit()
  if action=='submit':
   i.pop('claim',None)
   sub=dict(schema='scion.cli.issue-submission/v1',repo='fixture/repo',number=2,run_id='fixture-run-private',fencing_token=7,review=9,revision=1,head='c1'+'b'*64,phase='submitted',submitted_at_ms=now,deadline_at_ms=now+300000)
   i['submission']=dict(repo='fixture/repo',number='2',runId=sub['run_id'],fencingToken='7',review='9',revision='1',head=sub['head'],phase='submitted',submittedAtMs=str(now),deadlineAtMs=str(now+300000))
   save(v);cli.pop('claim',None);cli['submission']=dict(sub);sub['issue']=cli;print(json.dumps(sub));sys.exit()
  raise AssertionError(action)
 raise AssertionError(args)
if args[:4]==['--json','--repo','fixture/repo','rev-parse']:
 print(json.dumps(dict(schema='scion.cli.rev-parse/v1',id=args[4])));sys.exit()
if args[-2:]==['branch','ls']:
 print(json.dumps(dict(schema='scion.cli.branches/v1',repo='fixture/repo',branches=[dict(name='main',changeset='c1'+'a'*64),dict(name='task/one',changeset='c1'+'b'*64)])));sys.exit()
if args[:5]==['--json','--repo','fixture/repo','review','show']:
 print(json.dumps(dict(schema='scion.cli.review/v1',repo='fixture/repo',number=9,revision=1,head='c1'+'b'*64,state='open')));sys.exit()
`
	fixture = []byte(string(fixture[:begin]) + command + string(fixture[end:]))
	if e = os.WriteFile(filepath.Join(dir, "scn"), fixture, 0700); e != nil {
		t.Fatal(e)
	}
	if out, err := exec.Command(filepath.Join(dir, "scn"), "--version").CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	m.platformHTTP = workspaceHTTPFunc(func(req *http.Request) (*http.Response, error) {
		var e error
		if req.URL.Host != "scion.invalid" || req.Header.Get("Authorization") != "Bearer alice" {
			return nil, errors.New("wrong pinned account")
		}
		var data []byte
		if strings.HasSuffix(req.URL.Path, "/1") {
			data, e = os.ReadFile(filepath.Join(dir, "show.json"))
		} else {
			data, e = os.ReadFile(filepath.Join(dir, "child.json"))
			if e != nil {
				return nil, e
			}
			var state map[string]any
			_ = json.Unmarshal(data, &state)
			i := state["issue"].(map[string]any)
			if req.Method == "PATCH" {
				var b map[string]any
				if json.NewDecoder(req.Body).Decode(&b) != nil || b["runId"] != "fixture-run-private" || b["fencingToken"] != "7" {
					return nil, errors.New("missing fencing")
				}
				i["state"] = "ISSUE_STATE_CLOSED"
				i["closeReason"] = "completed"
				delete(i, "claim")
				data, _ = json.Marshal(state)
				e = os.WriteFile(filepath.Join(dir, "child.json"), data, 0600)
				if e == nil {
					e = os.WriteFile(filepath.Join(dir, "closed-remotely"), []byte("once"), 0600)
				}
			} else if !strings.HasSuffix(req.URL.Path, "/2") {
				items := []any{i}
				if req.URL.Query().Get("readyOnly") == "true" && (i["claim"] != nil || i["submission"] != nil || i["state"] != "ISSUE_STATE_OPEN") {
					items = []any{}
				}
				data, _ = json.Marshal(map[string]any{"issues": items, "totalCount": strconv.Itoa(len(items))})
			}
		}
		if e != nil {
			return nil, e
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data))), Header: http.Header{}}, nil
	})
	if err := os.WriteFile(filepath.Join(dir, "task-calls"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	room := createCollaborationRoom(t, m, create)
	return m, room, create, dir
}

// Real selected contribution, account Calls, native child process, HTTP facts,
// Store, Room, MemberAgent, Backend factory, Session and input owner. Only Hub
// responses and the model component are deterministic; no production writes.
func collaborationExecutionFixture(t *testing.T, run func(*service, MemberIdentity, context.Context) error, closed func(MemberIdentity), runLead ...bool) (*roomManager, roomSummary, collaborationExecutionRequest, string) {
	t.Helper()
	m, room, create, dir := collaborationExecutionRoom(t)
	req := prepareExecutionWorker(t, m, room, create, run, closed, runLead...)
	return m, room, req, dir
}

// The source only supplies a persisted human message. No source agents
// participate in these assignments.
func assignmentRoomSource(t *testing.T) (*roomManager, collaborationCreateRequest, *dispatchTestSource) {
	t.Helper()
	m := activationTestManager(t)
	m.config.environment = os.Environ()
	source := managerCreateWithMembers(t, m, "assignment-source", 1)
	c, _ := collaborationAccount(t, m)
	svc := eventLiveService(t, &eventHarness{m: m, room: source})
	managedPost(t, m, svc, "start-scoped-work")
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	create := assignmentCreateRequest(m, source.RoomIdentity, state.LatestSeq, c)
	f := assignmentTaskSource(create.Root, create.Integration)
	useDispatchSource(t, m, f)
	return m, create, f
}

// Keep real Worker activation, scheduling, input and settlement. Use local
// repository and task responses for tests unrelated to native Scion behavior.
func collaborationWorkerFixture(t *testing.T, run func(*service, MemberIdentity, context.Context) error, runLead ...bool) (*roomManager, roomSummary, collaborationExecutionRequest) {
	t.Helper()
	m, create, _ := assignmentRoomSource(t)
	room := createCollaborationRoom(t, m, create)
	req := prepareExecutionWorker(t, m, room, create, run, nil, runLead...)
	return m, room, req
}

func disableFixtureLead(t *testing.T, m *roomManager, c managedRoomConfig) {
	t.Helper()
	store, err := openStoreWithCatalog(m.roomDir(c.RoomID), c.RoomID, nil, m.platformCatalog)
	if err != nil {
		t.Fatal(err)
	}
	lead := c.Collaboration.Definition.Lead
	generation, err := storedSessionBackend(store).sessionGeneration(SessionOptions{MemberIdentity: lead, StatePath: filepath.Join(store.dir, "agents", lead.MembershipID, "session.json")})
	if err == nil {
		err = store.saveScheduling(memberScheduling{Version: schedulingVersion, MemberIdentity: lead, SessionGeneration: generation, Enabled: false})
	}
	closeErr := store.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

func prepareExecutionWorker(t *testing.T, m *roomManager, room roomSummary, create collaborationCreateRequest, run func(*service, MemberIdentity, context.Context) error, closed func(MemberIdentity), runLead ...bool) collaborationExecutionRequest {
	t.Helper()
	applyWorkspace(t, m, workspaceApplyRequest{ServiceEpoch: m.epoch, Caller: humanCaller, RoomIdentity: room.RoomIdentity, OperationID: strings.Repeat("a", 32), ExpectedVersion: 1, PlatformVersion: create.PlatformVersion, Target: collaborationWorkspace(create.Root, create.PlatformID)})
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op)
	}
	// Assignment fixtures isolate worker behavior. Lifecycle tests explicitly
	// opt into a running lead, including its input/settlement responsibilities.
	if len(runLead) == 0 || !runLead[0] {
		entry, err := m.workspaceRoom(room.RoomIdentity)
		if err != nil {
			t.Fatal(err)
		}
		config, err := m.readWorkspaceRoomConfig(entry)
		if err != nil {
			t.Fatal(err)
		}
		disableFixtureLead(t, m, config)
	}
	view := prepareFixtureAssignment(t, m, room, create)
	access, _, _ := accessFixture(t)
	m.config.access = access
	m.factory = func(dir, id string, c serviceConfig) (*service, error) {
		var s *service
		var e error
		factory := controlledActivationFactory(func(id MemberIdentity, ctx context.Context) error {
			// Most assignment tests model only a worker. Lead execution is enabled
			// normally, but its backend behavior is supplied by lifecycle tests.
			if s.collaborationRun != nil && id == s.collaborationRun.Lead() && run == nil {
				return collaborationConsumeInput(ctx, s, id)
			}
			if run != nil {
				return run(s, id, ctx)
			}
			return nil
		}, closed)
		s, e = factory(dir, id, c)
		return s, e
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller, AssignmentID: view.Assignments[0].ID, OperationID: "start-execution", ExpectedRevision: view.Revision}
	return req
}

func collaborationExecutionOperation(t *testing.T, m *roomManager, action string, req collaborationExecutionRequest) collaboration.ExecutionView {
	t.Helper()
	w := managerHTTP(m, "/v1/collaboration/"+action, req)
	var v collaboration.ExecutionView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		record, _ := m.loadCollaborationExecution(req.RoomIdentity, req.AssignmentID)
		t.Fatal(action, w.Code, w.Body.String(), record.View())
	}
	return v
}

// The test caller explicitly records its fixture review before requesting native completion.
func collaborationTestAccept(t *testing.T, m *roomManager, req collaborationExecutionRequest) collaborationExecutionRequest {
	t.Helper()
	v, err := m.collaborationExecutionOperation(context.Background(), req, "status")
	if err != nil {
		t.Fatal(err)
	}
	a := collaboration.AcceptanceInput{DeliveryID: v.DeliveryID, DeliveryDigest: v.DeliveryDigest, Decision: "accepted", Summary: "Reviewed exact fixture delivery", Checks: []collaboration.AcceptanceCheck{{Commit: v.Delivery.Commit, Description: "Review saved test evidence", Result: "passed", Source: "manual", Executor: req.Caller.ID, Evidence: v.Delivery.VerificationRefs, Required: true}}}
	accept := req
	accept.OperationID = "technical-" + req.OperationID
	accept.ExpectedRevision = v.Revision
	accept.Acceptance = &a
	for attempt := 0; attempt < 3; attempt++ {
		_, err = m.collaborationExecutionOperation(context.Background(), accept, "acceptance")
		if err == nil {
			break
		}
		var rejected *requestDiagnostic
		if !errors.As(err, &rejected) || rejected.Reason != collaboration.ReasonRevisionConflict || rejected.Outcome != "not_applied" {
			t.Fatal(err)
		}
		// Maintenance may advance Revision after the read. Reassess only a
		// confirmed local rejection, retaining the exact reviewed delivery.
		current, readErr := m.collaborationExecutionOperation(context.Background(), req, "status")
		if readErr != nil || current.DeliveryID != v.DeliveryID || current.DeliveryDigest != v.DeliveryDigest {
			t.Fatal("reviewed delivery changed", readErr)
		}
		accept.ExpectedRevision = current.Revision
	}
	if err != nil {
		t.Fatal(err)
	}
	req.DeliveryID = v.DeliveryID
	req.AcceptanceID = accept.OperationID
	return req
}

func waitCollaborationExecution(t *testing.T, m *roomManager, req collaborationExecutionRequest, phase string) collaboration.ExecutionView {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		v := collaborationExecutionOperation(t, m, "status", req)
		if v.Phase == phase {
			return v
		}
		select {
		case <-deadline:
			t.Fatal("assignment did not reach", phase, v)
		case <-time.After(10 * time.Millisecond):
		}
	}
}
func collaborationTestDelivery() taskapi.Delivery {
	return taskapi.Delivery{Base: "c1" + strings.Repeat("a", 64), Branch: "task/one", Commit: "c1" + strings.Repeat("b", 64), Changes: []string{"result.go"}, VerificationRefs: []string{"go test ./component: saved command and result"}}
}

func TestCollaborationExecutionTurnReadAndDelivery(t *testing.T) {
	parallelFixtureTest(t)
	var ran atomic.Int32
	m, room, req, dir := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		a, e := s.store.LoadAgent(id)
		if e != nil {
			return e
		}
		p, e := s.inputStorage(id)
		if e != nil {
			return e
		}
		execution := workExecution(a.Turn)
		input, e := newInputSession(ctx, s, p, execution.Generation, execution.Turn, false, func(ctx context.Context) error { return ctx.Err() })
		if e != nil {
			return e
		}
		data, _ := json.Marshal(map[string]any{"stream_ref": roomStreamRef(id)})
		_, flush, release, e := input.readStream(ctx, "assignment-formal-read", data)
		if release != nil {
			defer release()
		}
		if e != nil {
			return e
		}
		if e = flush(ctx); e != nil {
			return e
		}
		release()
		if e = input.receiveCall(ctx, "assignment-formal-read"); e != nil {
			return e
		}
		ran.Add(1)
		return nil
	}, nil)
	start := collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	if ran.Load() != 1 || v.HandoffSeq == 0 || v.WorkID == "" || v.Turn != 1 {
		m.mu.Lock()
		svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
		m.mu.Unlock()
		a, _ := svc.store.LoadAgent(v.Assignment.Worker)
		t.Fatal(v, ran.Load(), a.Turn)
	}
	if replay := collaborationExecutionOperation(t, m, "start", req); replay.Assignment != start.Assignment {
		t.Fatal("start changed identity")
	}
	state, e := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	if e != nil {
		t.Fatal(e)
	}
	directed := 0
	for _, msg := range state.Messages {
		if msg.Directed != nil {
			directed++
			if msg.Directed.Category != "assignment_ready" || len(msg.Directed.Targets) != 1 || msg.Directed.Targets[0] != v.Assignment.Worker.MembershipID {
				t.Fatal(msg)
			}
		}
	}
	if directed != 1 || state.Members[1].ReadThrough < v.HandoffSeq || len(state.ReadProofs) == 0 {
		t.Fatal("handoff not durably formally consumed", state.Members, directed)
	}
	if _, e = os.Stat(filepath.Join(dir, "closed-remotely")); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("normal turn closed task")
	}
	// The private native handle is neither model input nor public projection.
	public, _ := json.Marshal(struct {
		V collaboration.ExecutionView
		M []RoomMessage
	}{v, state.Messages})
	if strings.Contains(string(public), "fixture-run-private") || strings.Contains(string(public), "fencing_token") || strings.Contains(string(public), "ClaimRef") {
		t.Fatal("private handle leaked")
	}
	private := filepath.Join(m.roomDir(room.RoomID), "collaboration", "claims", req.AssignmentID, req.OperationID+".json")
	info, e := os.Stat(private)
	if e != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private handle not protected", e)
	}
	delivery := req
	delivery.OperationID = "deliver-one"
	d := collaborationTestDelivery()
	delivery.Delivery = &d
	v = collaborationExecutionOperation(t, m, "delivery", delivery)
	if v.Phase != "delivery_ready" || v.Verification != nil {
		t.Fatal(v)
	}
	collaborationExecutionOperation(t, m, "delivery", delivery)
	finish := req
	finish.OperationID = "accept-one"
	finish.Action = taskapi.CloseCompleted
	finish = collaborationTestAccept(t, m, finish)
	v = collaborationExecutionOperation(t, m, "finish", finish)
	if v.Phase != "completed" || v.AcceptedBy != humanCaller.ID || v.Verification == nil {
		t.Fatal(v)
	}
	collaborationExecutionOperation(t, m, "finish", finish)
	var child map[string]any
	data, _ := os.ReadFile(filepath.Join(dir, "child.json"))
	_ = json.Unmarshal(data, &child)
	if child["issue"].(map[string]any)["closeReason"] != "completed" {
		t.Fatal(child)
	}
	if _, e = m.activationConfig(room.RoomIdentity); !errors.Is(e, collaboration.ErrPrepared) {
		t.Fatal("ordinary restore bypassed collaboration recovery gate", e)
	}
}

func TestCollaborationExecutionStopWaitsForSessionAndRenews(t *testing.T) {
	parallelFixtureTest(t)
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	settle := make(chan struct{})
	var closed atomic.Bool
	m, _, req, dir := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		<-settle
		return ctx.Err()
	}, func(MemberIdentity) { closed.Store(true) })
	collaborationExecutionOperation(t, m, "start", req)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		m.mu.Lock()
		svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
		m.mu.Unlock()
		a, _ := svc.store.LoadAgent(svc.collaborationRun.Snapshot().Assignment.Worker)
		t.Fatal("worker did not run", a.Turn)
	}
	deadline := time.After(5 * time.Second)
	for {
		data, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
		if strings.Contains(string(data), "heartbeat") {
			break
		}
		select {
		case <-deadline:
			t.Fatal("lease was not maintained independently of worker")
		case <-time.After(20 * time.Millisecond):
		}
	}
	done := make(chan error, 1)
	stop := req
	stop.OperationID = "stop-one"
	go func() { _, e := m.collaborationExecutionOperation(context.Background(), stop, "stop"); done <- e }()
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("original turn not cancelled")
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	if strings.Contains(string(calls), "release") || closed.Load() {
		t.Fatal("release preceded physical settlement")
	}
	v := collaborationExecutionOperation(t, m, "status", req)
	if v.Phase != "stopping" {
		t.Fatal(v)
	}
	close(settle)
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup did not finish")
	}
	v = collaborationExecutionOperation(t, m, "status", req)
	if v.Phase != "released" || !closed.Load() {
		t.Fatal(v)
	}
	calls, _ = os.ReadFile(filepath.Join(dir, "task-calls"))
	if strings.Count(string(calls), `"release"`) != 1 {
		t.Fatal("release replayed", string(calls))
	}
	collaborationExecutionOperation(t, m, "stop", stop)
}

func TestCollaborationExecutionReviewAndWorkerAuthority(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req, _ := collaborationExecutionFixture(t, nil, nil)
	collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	worker := req
	worker.ServiceInfo = svc.info
	worker.Caller = agentCaller(v.Assignment.Worker.AgentID, v.Assignment.Worker.MembershipID)
	worker.OperationID = "deliver-review"
	credential, revoke, e := svc.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: worker.Caller})
	if e != nil {
		t.Fatal(e)
	}
	defer revoke()
	handler := svc.access.wrap(selectedAccessHandler{catalog: m.platformCatalog, Handler: fixtureHTTPHandler(m)})
	data, _ := json.Marshal(worker)
	if w := accessRequest(handler, "POST", "/v1/collaboration/status", credential, "", string(data), nil); w.Code != 200 {
		t.Fatal("delegated status unavailable", w.Code, w.Body.String())
	}
	for _, action := range []string{"start", "finish", "acceptance", "request_changes", "stop", "create", "prepare", "retire"} {
		if w := accessRequest(handler, "POST", "/v1/collaboration/"+action, credential, "", string(data), nil); w.Code != 403 {
			t.Fatal("delegated credential reached management", action, w.Code)
		}
	}
	// Exercise the actual CLI identity envelope and HTTP route with a bound
	// delegated token. No manager credential is inherited by this worker.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "127.0.0.1:8088"; handler.ServeHTTP(w, r) }))
	defer server.Close()
	values := map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": worker.Caller.ID, "TEAMX_MEMBERSHIP_ID": worker.Caller.MembershipID, "TEAMX_EXECUTION_TOKEN": credential}
	var out bytes.Buffer
	if e := runCollaborationCLI(t.Context(), []string{"status", "--assignment", req.AssignmentID}, nil, &out, io.Discard, func(k string) string { return values[k] }); e != nil {
		t.Fatal(e)
	}
	out.Reset()
	if e := runCollaborationCLI(t.Context(), []string{"checkpoint", "--assignment", req.AssignmentID, "--id", "checkpoint-cli"}, strings.NewReader(`{"checkpoint":{"stage":"review","progress":"delivery prepared"},"waiting":"technical acceptance"}`), &out, io.Discard, func(k string) string { return values[k] }); e != nil {
		t.Fatal(e)
	}
	var checkpoint collaboration.ExecutionView
	if json.Unmarshal(out.Bytes(), &checkpoint) != nil || checkpoint.Checkpoint.Progress != "delivery prepared" || checkpoint.Waiting != "technical acceptance" {
		t.Fatal(out.String())
	}
	m.mu.Lock()
	accounts, readErr := m.platforms.Load()
	m.mu.Unlock()
	if readErr != nil {
		t.Fatal(readErr)
	}
	account := managedPlatform{Platform: registry.Public(accounts, accounts.Platforms[0])}
	bindCLITool(t, m, req.RoomIdentity, MemberState{AgentID: worker.Caller.ID, MembershipID: worker.Caller.MembershipID}, account, "scion", 0)
	for _, args := range [][]string{{"issue", "claim", "2"}, {"--repo", "fixture/repo", "issue", "close", "2"}, {"issue", "claim", "complete", "2"}} {
		m.mu.Lock()
		_, _, _, err := m.prepareToolLocked(t.Context(), toolsRequest{ServiceInfo: svc.info, Caller: worker.Caller, Tool: account.ToolEntryID, Args: args})
		m.mu.Unlock()
		if !errors.Is(err, taskapi.ErrPermissionDenied) {
			t.Fatal("native tool bypassed managed claim", args, err)
		}
	}
	d := collaborationTestDelivery()
	d.ReviewID = "9"
	worker.Delivery = &d
	collaborationExecutionOperation(t, m, "delivery", worker)
	worker.Action = taskapi.Submit
	if w := managerHTTP(m, "/v1/collaboration/finish", worker); w.Code != 403 {
		t.Fatal("worker accepted own delivery", w.Code, w.Body.String())
	}
	finish := req
	finish.OperationID = "accept-review"
	finish.Action = taskapi.Submit
	var config managedRoomConfig
	if e := readSnapshot(filepath.Join(m.roomDir(req.RoomID), "room-config.json"), &config, maxPrivateFileBytes); e != nil {
		t.Fatal(e)
	}
	lead := config.Collaboration.Definition.Lead
	finish.ServiceInfo = svc.info
	finish.Caller = agentCaller(lead.AgentID, lead.MembershipID)
	leadToken, releaseLead, e := svc.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: finish.Caller})
	if e != nil {
		t.Fatal(e)
	}
	defer releaseLead()
	v, e = m.collaborationExecutionOperation(t.Context(), finish, "status")
	if e != nil {
		t.Fatal(e)
	}
	conclusion := collaboration.AcceptanceInput{DeliveryID: v.DeliveryID, DeliveryDigest: v.DeliveryDigest, Decision: "ready_for_review", Summary: "Ready for exact native review", Checks: []collaboration.AcceptanceCheck{{Commit: d.Commit, Description: "Fixture review preparation", Result: "passed", Source: "manual", Executor: lead.AgentID, Evidence: []string{"fixture://review"}, Required: true}}}
	accept := finish
	accept.OperationID = "ready-for-review"
	accept.ExpectedRevision = v.Revision
	accept.Acceptance = &conclusion
	acceptData, _ := json.Marshal(map[string]any{"acceptance": conclusion})
	leadValues := map[string]string{}
	for k, v := range values {
		leadValues[k] = v
	}
	leadValues["TEAMX_AGENT_ID"] = lead.AgentID
	leadValues["TEAMX_MEMBERSHIP_ID"] = lead.MembershipID
	leadValues["TEAMX_EXECUTION_TOKEN"] = leadToken
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"acceptance", "--assignment", req.AssignmentID, "--id", accept.OperationID, "--revision", strconv.FormatUint(v.Revision, 10)}, bytes.NewReader(acceptData), &out, io.Discard, func(k string) string { return leadValues[k] }); err != nil {
		t.Fatal(err)
	}
	finish.DeliveryID = v.DeliveryID
	finish.AcceptanceID = accept.OperationID
	data, _ = json.Marshal(finish)
	w := accessRequest(handler, "POST", "/v1/collaboration/finish", leadToken, "", string(data), nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatal("lead technical acceptance failed", w.Code, w.Body.String())
	}
	if v.Phase != "submitted" || v.Verification == nil || v.Verification.Review.Head != d.Commit {
		t.Fatal(v)
	}
	if v.AcceptedBy != "agent:"+lead.AgentID+"/"+lead.MembershipID {
		t.Fatal("technical acceptance impersonated operator", v.AcceptedBy)
	}
	if v.Phase == "completed" {
		t.Fatal("review counted as completed task")
	}
	run := svc.collaborationExecution(req.AssignmentID)
	submitted := run.Snapshot()
	if !submitted.CodingEnded() || submitted.BusinessCompleted() || submitted.CanArchive() || !submitted.LocalSettled || run.Admitted() || run.CanReport() {
		t.Fatal("submitted responsibility lost its lifecycle gates", submitted.View())
	}
	read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
	retire := collaborationMemberTestRequest(m, room, "retire-submitted")
	retire.ExpectedRevision, retire.AssignmentID = read.Revision, req.AssignmentID
	if _, err := m.changeCollaborationMember(retire, "retire"); !errors.Is(err, ErrBusy) {
		t.Fatal("submitted worker retired through management", err)
	}
	if err := svc.retireCollaborationRuntime(t.Context(), collaborationMemberRecord{Assignment: submitted.Assignment}); !errors.Is(err, ErrBusy) {
		t.Fatal("submitted worker retired through runtime", err)
	}
}

func TestCollaborationExecutionNativeClaimConflictDoesNotRunOrRetry(t *testing.T) {
	parallelFixtureTest(t)
	var started atomic.Bool
	m, _, req, dir := collaborationExecutionFixture(t, func(*service, MemberIdentity, context.Context) error { started.Store(true); return nil }, nil)
	if e := os.WriteFile(filepath.Join(dir, "mode"), []byte("claim-conflict"), 0600); e != nil {
		t.Fatal(e)
	}
	w := managerHTTP(m, "/v1/collaboration/start", req)
	if w.Code != 409 || strings.Contains(w.Body.String(), "private native diagnostic") {
		t.Fatal(w.Code, w.Body.String())
	}
	run, e := m.loadCollaborationExecution(req.RoomIdentity, req.AssignmentID)
	if e != nil || run.Phase != "rejected" || started.Load() {
		t.Fatal(run.View(), e)
	}
	m.mu.Lock()
	opened, err := m.startOpen(strings.Repeat("b", 32), req.RoomIdentity)
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	if err != nil || svc == nil || opened.Service == nil || opened.Status != "completed" {
		t.Fatalf("task rejection blocked room: %+v %v", opened, err)
	}
	if err := svc.checkSessionRecovery(run.Assignment.Worker); err != nil {
		t.Fatal(err)
	}
	collaborationExecutionOperation(t, m, "start", req)
	data, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	if strings.Count(string(data), `"claim"`) != 1 {
		t.Fatal("claim conflict was retried", string(data))
	}
}

func TestCollaborationExecutionManagerCloseSettlesAndReleases(t *testing.T) {
	parallelFixtureTest(t)
	entered := make(chan struct{})
	m, _, req, dir := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	}, nil)
	collaborationExecutionOperation(t, m, "start", req)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not enter")
	}
	if e := m.close(); e != nil {
		t.Fatal(e)
	}
	run, e := m.loadCollaborationExecution(req.RoomIdentity, req.AssignmentID)
	if e != nil || run.Phase != "released" {
		t.Fatal(run.View(), e)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	if strings.Count(string(calls), `"release"`) != 1 {
		t.Fatal("shutdown did not settle the native responsibility", string(calls))
	}
}

func TestCollaborationCLIRequiresStableWriteIDBeforeIO(t *testing.T) {
	for _, action := range []string{"prepare-lead", "launch", "checkpoint", "submit_delivery", "publish", "review", "merge", "delivery", "acceptance", "request_changes", "start", "finish", "stop", "pause", "continue", "reconcile", "constraints"} {
		t.Run(action, func(t *testing.T) {
			err := runCollaborationCLI(t.Context(), []string{action, "--assignment", "assignment"}, nil, io.Discard, io.Discard, func(k string) string {
				if k != "TEAMX_ENDPOINT" && k != "TEAMX_ROOM_ID" {
					t.Fatal("missing ID must fail before reading identity or credentials")
				}
				return ""
			})
			if action == "submit_delivery" && (err == nil || !strings.Contains(err.Error(), "new submission ID")) {
				t.Fatal(err)
			}
			if !errors.Is(err, ErrRequest) || !strings.Contains(err.Error(), "--id STABLE_ID") {
				t.Fatal(err)
			}
		})
	}
}

func TestCollaborationExecutionLeadRunsWithoutWorkerClaim(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 8)
	m, room, req, _ := collaborationExecutionFixture(t, func(_ *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	}, nil, true)
	collaborationExecutionOperation(t, m, "start", req)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	lead := svc.collaborationRun.Lead()
	outsider := lead
	outsider.MembershipID = "unknown-membership"
	if !svc.collaborationAdmitted(lead) || svc.collaborationAdmitted(outsider) {
		t.Fatal("lead/worker admission boundary")
	}
	if _, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "lead-public-input", Text: "Summarize the collaboration scope."}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(8 * time.Second)
	for {
		select {
		case id := <-started:
			if id == lead {
				return
			}
		case <-deadline:
			t.Fatal("lead did not execute its public input without a worker claim")
		}
	}
}

func TestCollaborationUnavailableBeforeAttachmentKeepsRoomOpen(t *testing.T) {
	parallelFixtureTest(t)
	m, c, a, _ := prepareAssignmentRoomFixture(t)
	id := c.RoomIdentity
	svc := eventLiveService(t, &eventHarness{m: m, room: roomSummary{RoomIdentity: id}})
	m.mu.Lock()
	rt := m.reserveRuntimeLocked(id)
	m.mu.Unlock()
	s := collaborationStart{record: collaboration.Execution{Version: 5, Assignment: a, StartID: "original-start", Phase: "reserved", Revision: 1, ControlRevision: 1}}
	pending := s
	pending.record.PendingID, pending.record.PendingAction = s.record.StartID, "acquire"
	if err := m.rejectUnavailableStart(rt, &pending, taskapi.ErrUnavailable); err == nil || pending.view.LocalSettled {
		t.Fatal("pending claim treated as an unused reservation")
	}
	err := m.rejectUnavailableStart(rt, &s, taskapi.ErrUnavailable)
	m.mu.Lock()
	m.finishRuntimeLocked(rt, err)
	op, openErr := m.startOpen(strings.Repeat("b", 32), id)
	m.mu.Unlock()
	if err != nil || openErr != nil || op.Service == nil || *op.Service != svc.info || op.Status != "completed" {
		t.Fatal("source failure blocked existing Room", err, openErr, op)
	}
	saved, err := m.loadCollaborationExecution(id, a.ID)
	if err != nil || !errors.Is(s.err, taskapi.ErrUnavailable) || s.view.Phase != "rejected" || !saved.CanArchive() || saved.StartID != s.record.StartID || saved.Error != taskapi.ErrUnavailable.Error() {
		t.Fatal("reservation left unresolved", err, s.err, saved.View())
	}
}
