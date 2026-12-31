package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationExistingWorkerProgressDuringMemberPreparation(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req := collaborationWorkerFixture(t, nil)
	collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	// Give this fixture a second task in its frozen scope for its later membership transaction.
	entry, err := m.workspaceRoom(room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	config, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		t.Fatal(err)
	}
	task := config.Collaboration.Definition.Tasks[0]
	task.NativeID = "3"
	config.Collaboration.Definition.Tasks = append(config.Collaboration.Definition.Tasks, task)
	if err := m.store.save(filepath.Join(m.roomDir(room.RoomID), "room-config.json"), config, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	entry, err = m.workspaceRoom(room.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	config, err = m.readWorkspaceRoomConfig(entry)
	original, readErr := m.loadCollaborationJournal(room.RoomIdentity)
	if err != nil || readErr != nil {
		m.mu.Unlock()
		t.Fatal(err, readErr)
	}
	j := original
	prepare := collaborationMemberRequest{RoomIdentity: room.RoomIdentity, OperationID: "pending-peer", Task: task, Preset: "developer"}
	if err := m.reserveCollaborationMember(prepare, "prepare", config, &j); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	if err := m.saveCollaborationJournal(j); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	rt := m.reserveRuntimeLocked(room.RoomIdentity)
	rt.collaborationMemberOperation = j.Pending.OperationID
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if err := m.saveCollaborationJournal(original); err != nil {
			t.Error(err)
		}
		m.finishRuntimeLocked(rt, nil)
	}()
	worker := req
	worker.ServiceInfo = svc.info
	worker.Caller = agentCaller(v.Assignment.Worker.AgentID, v.Assignment.Worker.MembershipID)
	worker.OperationID = "checkpoint-with-peer-preparing"
	worker.Checkpoint = taskapi.Checkpoint{Stage: "plan", Progress: "Original worker retains its admitted work"}
	if _, err := m.collaborationExecutionOperation(context.Background(), worker, "status"); err != nil {
		t.Fatal("peer preparation blocked status", err)
	}
	if _, err := m.collaborationExecutionOperation(context.Background(), worker, "checkpoint"); err != nil {
		t.Fatal("peer preparation blocked checkpoint", err)
	}
	if _, err := m.collaborationExecutionOperation(context.Background(), req, "status"); !errors.Is(err, ErrBusy) {
		t.Fatal("human management crossed membership gate", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := j.Assignments[len(j.Assignments)-1].Worker
	if m.unchangedCollaborationMemberLocked(rt, pending) {
		t.Fatal("uncommitted new member admitted")
	}
	oldOwner := rt.collaborationMemberOperation
	rt.collaborationMemberOperation = "different-runtime-owner"
	if err := m.checkToolMemberLocked(context.Background(), toolsRequest{ServiceInfo: worker.ServiceInfo, Caller: worker.Caller}); !errors.Is(err, ErrBusy) {
		t.Fatal("stale membership journal bypassed another operation", err)
	}
	rt.collaborationMemberOperation = oldOwner
	m.busy = true
	err = m.checkToolMemberLocked(context.Background(), toolsRequest{ServiceInfo: worker.ServiceInfo, Caller: worker.Caller})
	m.busy = false
	if !errors.Is(err, ErrBusy) {
		t.Fatal("membership bypassed manager gate", err)
	}
	m.platformMemberChanges = map[MemberIdentity]bool{v.Assignment.Worker: true}
	err = m.checkToolMemberLocked(context.Background(), toolsRequest{ServiceInfo: worker.ServiceInfo, Caller: worker.Caller})
	delete(m.platformMemberChanges, v.Assignment.Worker)
	if !errors.Is(err, ErrBusy) {
		t.Fatal("membership bypassed platform replacement", err)
	}
}

func TestCollaborationWorkerReadsDuringPeerStart(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 8)
	m, req, source, tasks := dispatchFixture(t, func(_ *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	acquiring, release := make(chan struct{}), make(chan struct{})
	var peer MemberIdentity
	defer func() {
		close(release)
		deadline := time.After(12 * time.Second)
		for peer.MembershipID != "" {
			select {
			case id := <-started:
				if id == peer {
					return
				}
			case <-deadline:
				t.Error("peer startup failed to settle")
				return
			}
		}
	}()
	source.beforeAcquire = func(ctx context.Context, task taskapi.TaskRef) {
		if task == tasks[1] {
			close(acquiring)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	}
	dispatchControl(t, m, req, "dispatch", "enable-ready", 0)
	select {
	case <-acquiring:
	case <-time.After(12 * time.Second):
		t.Fatal("second assignment never reached acquisition")
	}
	m.mu.Lock()
	svc, rt := m.runtimeServiceLocked(req.RoomIdentity)
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	m.mu.Unlock()
	if err != nil || len(j.Assignments) != 2 || j.Assignments[0].Task != tasks[0] {
		t.Fatal("missing overlapping assignments", err)
	}
	worker := j.Assignments[0].Worker
	// Acquisition order is independent of reservation order.
	select {
	case id := <-started:
		if id != worker {
			t.Fatal("unexpected worker", id)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("first worker did not start")
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		m.mu.Lock()
		pending := rt.startingWorkers[worker]
		m.mu.Unlock()
		if !pending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first start did not finish")
		}
		time.Sleep(time.Millisecond)
	}
	req.AssignmentID = j.Assignments[0].ID
	caller := agentCaller(worker.AgentID, worker.MembershipID)
	tools := toolsRequest{ServiceInfo: svc.info, Caller: caller}
	status := collaborationExecutionRequest{ServiceInfo: svc.info, Caller: caller, AssignmentID: req.AssignmentID}
	list := managerHTTP(m, "/v1/tools/list", tools)
	var entries []agentToolEntry
	if list.Code != 200 || json.Unmarshal(list.Body.Bytes(), &entries) != nil || len(entries) != 1 || entries[0].Name == "" {
		t.Fatal("existing worker could not discover its tool", list.Code, list.Body.String())
	}
	skill := tools
	skill.Tool, skill.Topic = entries[0].Name, "managed-code"
	for path, body := range map[string]any{
		"/v1/tools/skill":          skill,
		"/v1/skills/usage":         usageSkillRequest{ServiceInfo: svc.info, Caller: caller},
		"/v1/collaboration/status": status,
	} {
		if w := managerHTTP(m, path, body); w.Code != 200 {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	run := func(req toolsRequest, args ...string) *httptest.ResponseRecorder {
		req.Args = args
		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		m.serveTools(w, httptest.NewRequest(http.MethodPost, "/v1/tools/run", bytes.NewReader(append(data, '\n'))))
		return w
	}
	tools.Tool = entries[0].Name
	for _, args := range [][]string{
		{"status", "--help"}, {"status"}, {"rev-parse", "HEAD"}, {"--help"},
		{"--json", "status"}, {"--json", "rev-parse", "HEAD"},
	} {
		w := run(tools, args...)
		frames := json.NewDecoder(bytes.NewReader(w.Body.Bytes()))
		var out, exit toolFrame
		if w.Code != 200 || frames.Decode(&out) != nil || out.Stream != "stdout" || string(out.Data) != "worker-read\n" ||
			frames.Decode(&exit) != nil || exit.Stream != "exit" || exit.Code != 0 {
			t.Errorf("worker read %v: %d %s", args, w.Code, w.Body.String())
		}
	}
	for _, args := range [][]string{
		{"commit", "-m", "write"}, {"status", "--repo", "other"}, {"switch", "main"},
		{"rev-parse", "HEAD", "--help"}, {"--help", "commit"}, {"commit", "-m", "write", "--help"},
		{"status", "--help", "--repo", "other"}, {"commit", "file", "--help"},
	} {
		if w := run(tools, args...); w.Code != 409 {
			t.Errorf("unexpected peer admission %v: %d", args, w.Code)
		}
	}
	unbound := tools
	unbound.Tool = "unbound"
	if w := run(unbound, "status"); w.Code == 200 {
		t.Error("unbound tool admitted")
	}
	m.mu.Lock()
	m.platformMemberChanges = map[MemberIdentity]bool{worker: true}
	m.mu.Unlock()
	if w := run(tools, "status"); w.Code != 409 {
		t.Errorf("worker read while replacing platform member: %d", w.Code)
	}
	m.mu.Lock()
	delete(m.platformMemberChanges, worker)
	m.mu.Unlock()
	starting := tools
	starting.Caller = agentCaller(j.Assignments[1].Worker.AgentID, j.Assignments[1].Worker.MembershipID)
	if w := run(starting, "status"); w.Code != 409 {
		t.Errorf("starting worker ran its own tool: %d", w.Code)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkToolMemberLocked(t.Context(), tools); !errors.Is(err, ErrBusy) {
		t.Fatal("peer start admitted tool execution", err)
	}
	peer = j.Assignments[1].Worker
	if !rt.startingWorkers[peer] {
		t.Fatal("wrong reservation owner")
	}
	tools.Caller = agentCaller(peer.AgentID, peer.MembershipID)
	if err := m.checkToolMemberAdmissionLocked(t.Context(), tools, toolDiscoveryRead); !errors.Is(err, ErrBusy) {
		t.Fatal("starting worker crossed its own gate", err)
	}
}
