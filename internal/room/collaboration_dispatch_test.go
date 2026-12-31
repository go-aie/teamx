package room

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/workspace"
)

type dispatchTestSource struct {
	beforeAcquire func(context.Context, taskapi.TaskRef)
	scopeReads    atomic.Int32
	readyCalls    atomic.Int32
	mu            sync.Mutex
	root          taskapi.TaskRef
	tasks         []taskapi.Task
	claims        map[taskapi.TaskRef]bool
	conflict      map[taskapi.TaskRef]bool
	acquired      []taskapi.TaskRef
}

func (f *dispatchTestSource) ReadScope(_ context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	f.scopeReads.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	out := taskapi.Observation{Root: f.root, ObservedAt: time.Now()}
	for _, t := range f.tasks {
		t.Claimed = f.claims[t.Ref]
		t.Relations = append([]taskapi.Relation(nil), t.Relations...)
		for i, r := range t.Relations {
			for _, dep := range f.tasks {
				if r.Target != nil && dep.Ref == *r.Target {
					t.Relations[i].State = dep.State
				}
			}
		}
		out.Tasks = append(out.Tasks, t)
	}
	return out, nil
}
func (f *dispatchTestSource) Ready(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	f.readyCalls.Add(1)
	out, err := f.ReadScope(ctx, q)
	tasks := out.Tasks
	out.Tasks = nil
	for _, t := range tasks {
		if t.Kind == "epic" || t.State != taskapi.Open || t.Claimed {
			continue
		}
		ready := true
		for _, r := range t.Relations {
			if r.Kind == "blocked_by" && r.State != taskapi.Completed {
				ready = false
			}
		}
		if ready {
			out.Tasks = append(out.Tasks, t)
		}
	}
	return out, err
}
func (f *dispatchTestSource) result(t taskapi.TaskRef, ownership taskapi.Ownership) taskapi.ClaimResult {
	out := taskapi.ClaimResult{Task: t, Ownership: ownership, ClaimRef: taskapi.ClaimRef(t.NativeID), ObservedAt: time.Now(), ExpiresAt: time.Now().Add(5 * time.Minute)}
	for _, fact := range f.tasks {
		if fact.Ref == t {
			fact.Claimed = f.claims[t]
			out.Fact = &fact
		}
	}
	return out
}
func (f *dispatchTestSource) Acquire(ctx context.Context, q taskapi.AcquireRequest) (taskapi.ClaimResult, error) {
	if f.beforeAcquire != nil {
		f.beforeAcquire(ctx, q.Task)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acquired = append(f.acquired, q.Task)
	if f.claims[q.Task] || f.conflict[q.Task] {
		return taskapi.ClaimResult{}, taskapi.ErrConflict
	}
	f.claims[q.Task] = true
	return f.result(q.Task, taskapi.Owned), nil
}
func (f *dispatchTestSource) Inspect(_ context.Context, q taskapi.InspectRequest) (taskapi.ClaimResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ownership := taskapi.Released
	if f.claims[q.Task] {
		ownership = taskapi.Owned
	}
	return f.result(q.Task, ownership), nil
}
func (f *dispatchTestSource) Renew(ctx context.Context, q taskapi.RenewRequest) (taskapi.ClaimResult, error) {
	return f.Inspect(ctx, taskapi.InspectRequest{Task: q.Task})
}
func (f *dispatchTestSource) Transition(_ context.Context, q taskapi.TransitionRequest) (taskapi.ClaimResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claims[q.Task] = false
	if q.Action == taskapi.CloseCompleted {
		for i, t := range f.tasks {
			if t.Ref == q.Task {
				f.tasks[i].State = taskapi.Completed
			}
		}
	}
	return f.result(q.Task, taskapi.Released), nil
}
func (*dispatchTestSource) VerifyVersion(context.Context, taskapi.TaskRef, string) error { return nil }
func (*dispatchTestSource) VerifyDelivery(_ context.Context, _ taskapi.TaskRef, d taskapi.Delivery) (taskapi.DeliveryVerification, error) {
	return taskapi.DeliveryVerification{Base: d.Base, Commit: d.Commit, ObservedAt: time.Now()}, nil
}

func assignmentTaskSource(root, task taskapi.TaskRef) *dispatchTestSource {
	return &dispatchTestSource{root: root, claims: map[taskapi.TaskRef]bool{}, tasks: []taskapi.Task{
		{Ref: root, Kind: "epic", State: taskapi.Open},
		{Ref: task, Parent: &root, State: taskapi.Open},
	}}
}

func useDispatchSource(t *testing.T, m *roomManager, f *dispatchTestSource) {
	t.Helper()
	factories := []platforms.Factory{}
	for _, def := range m.platformCatalog.Definitions() {
		if def.Type.Provider == f.root.Provider {
			source := *def.Collaboration
			source.Facts = func(platforms.SelectionAccess, taskapi.TaskRef) (taskapi.TaskFacts, error) { return f, nil }
			source.Claims = func(platforms.SelectionAccess, taskapi.TaskRef, taskapi.PrivateClaims) (taskapi.TaskClaims, error) {
				return f, nil
			}
			source.Deliveries = func(platforms.SelectionAccess, taskapi.TaskRef) (taskapi.TaskDeliveries, error) { return f, nil }
			base := collaborationTestDelivery().Base
			source.WorkspaceVersion = func(taskapi.TaskRef, string) (string, error) { return base, nil }
			w := *def.Workspace
			w.Verify = func(context.Context, platforms.WorkspaceHost, platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
				return platforms.WorkspaceVerification{Branch: "main", Changeset: base}, nil
			}
			w.Repository = func(platform.Execute, workspace.Source, *platform.ProjectBinding) workspace.Repository {
				return &workspaceTestRepository{t: t}
			}
			w.Prepare = func(context.Context, platforms.WorkspaceHost, platforms.WorkspaceRequest) (workspace.Access, error) {
				return workspace.Access{}, nil
			}
			def.Workspace = &w
			def.Collaboration = &source
		}
		factories = append(factories, func() platforms.Definition { return def })
	}
	catalog, err := platforms.NewCatalog(factories...)
	m.platformCatalog = catalog
	if err != nil {
		t.Fatal(err)
	}
}

func dispatchFixture(t *testing.T, run func(*service, MemberIdentity, context.Context) error) (*roomManager, collaborationExecutionRequest, *dispatchTestSource, []taskapi.TaskRef) {
	t.Helper()
	// Workers can still run native read commands while a peer starts.
	// Substitute task scheduling and checkout only.
	m, create, _ := collaborationMembersFixture(t)
	f := assignmentTaskSource(create.Root, create.Integration)
	create.MaxParallelWorkers = 2
	root := create.Root
	b := create.Integration
	cc := root
	cc.NativeID = "3"
	d := root
	d.NativeID = "4"
	f.conflict = map[taskapi.TaskRef]bool{}
	f.tasks = append(f.tasks,
		taskapi.Task{Ref: cc, Parent: &root, State: taskapi.Open},
		taskapi.Task{Ref: d, Parent: &root, State: taskapi.Open, Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &b, State: taskapi.Open}}},
	)
	useDispatchSource(t, m, f)
	room := createCollaborationRoom(t, m, create)
	applyWorkspace(t, m, workspaceApplyRequest{ServiceEpoch: m.epoch, Caller: humanCaller, RoomIdentity: room.RoomIdentity, OperationID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ExpectedVersion: 1, PlatformVersion: create.PlatformVersion, Target: workspaceConfig{Root: "workspaces", Repository: &workspaceRepository{Kind: "scion", URL: root.Instance + "/" + root.Scope}, Binding: &workspaceBinding{Provider: root.Provider, URL: root.Instance, Project: root.Scope, PlatformID: create.PlatformID}}})
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op)
	}
	access, _, _ := accessFixture(t)
	m.config.access = access
	m.factory = func(dir, id string, c serviceConfig) (*service, error) {
		var svc *service
		var err error
		factory := controlledActivationFactory(func(id MemberIdentity, ctx context.Context) error {
			// Concurrent handoffs can overlap Room commits. Replay the same
			// local read and receipt instead of failing the synthetic model turn.
			for {
				err := consumeDispatchHandoff(svc, id, ctx)
				if err == nil {
					break
				}
				if !errors.Is(err, ErrBusy) {
					return err
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(10 * time.Millisecond):
				}
			}
			return run(svc, id, ctx)
		}, nil)
		svc, err = factory(dir, id, c)
		return svc, err
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller}
	return m, req, f, []taskapi.TaskRef{b, cc, d}
}
func dispatchControl(t *testing.T, m *roomManager, req collaborationExecutionRequest, action, id string, limit int) collaborationControl {
	t.Helper()
	m.mu.Lock()
	c, err := m.loadCollaborationControl(req.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	req.OperationID = id
	req.Action = taskapi.Action(action)
	req.ExpectedRevision = c.Revision
	req.AssignmentID = ""
	req.MaxParallelWorkers = limit
	if action == "dispatch" && req.Preset == "" {
		req.Preset = "developer"
	}
	v, err := m.controlCollaboration(req)
	if err != nil {
		t.Fatal(action, err)
	}
	return v
}
func waitDispatch(t *testing.T, m *roomManager, req collaborationExecutionRequest, check func(collaborationJournal) bool) collaborationJournal {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		j, err := m.loadCollaborationJournal(req.RoomIdentity)
		m.mu.Unlock()
		if err == nil && j.Pending == nil && check(j) {
			return j
		}
		time.Sleep(20 * time.Millisecond)
	}
	m.mu.Lock()
	j, _ := m.loadCollaborationJournal(req.RoomIdentity)
	d := m.collaborationDispatchers[req.RoomIdentity]
	m.mu.Unlock()
	t.Fatalf("dispatch timeout: %+v; loop=%+v", j, d)
	return j
}

// Drive the ready-state transition directly. These assertions concern slot
// ownership, not the timing of the background dispatcher's ten-second tick.
func dispatchReadyNow(t *testing.T, m *roomManager, req collaborationExecutionRequest) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	for {
		err := m.dispatchCollaboration(ctx, req.RoomIdentity)
		if !errors.Is(err, ErrBusy) {
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestCollaborationDispatchOverlapAndSuccessor(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 8)
	m, req, f, tasks := dispatchFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	dispatchControl(t, m, req, "dispatch", "enable-ready", 0)
	workers := []MemberIdentity{}
	for range 2 {
		select {
		case id := <-started:
			workers = append(workers, id)
		case <-time.After(12 * time.Second):
			m.mu.Lock()
			j, _ := m.loadCollaborationJournal(req.RoomIdentity)
			loop := m.collaborationDispatchers[req.RoomIdentity]
			var errorText string
			if loop != nil {
				errorText = loop.Error
			}
			m.mu.Unlock()
			t.Fatalf("two assignments did not overlap: %+v; error=%s", j, errorText)
		}
	}
	if workers[0] == workers[1] {
		t.Fatal("worker identity reused")
	}
	m.mu.Lock()
	bindings, bindingErr := m.readToolBindingsLocked(req.RoomIdentity)
	m.mu.Unlock()
	if bindingErr != nil {
		t.Fatal(bindingErr)
	}
	for _, worker := range workers {
		found := false
		for _, binding := range bindings.Bindings {
			if binding.AgentID == worker.AgentID && binding.MembershipID == worker.MembershipID && binding.Tool == "scion" {
				found = true
			}
		}
		if !found {
			t.Fatal("automatically started worker has no selected repository tool", worker)
		}
	}
	j := waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 2 })
	// Both workers are occupied and the only successor is blocked.
	m.mu.Lock()
	dispatcher := m.collaborationDispatchers[req.RoomIdentity]
	m.mu.Unlock()
	var before int32
	for deadline := time.Now().Add(12 * time.Second); ; {
		dispatcher.iteration.Lock()
		before = f.readyCalls.Load()
		dispatcher.iteration.Unlock()
		err := m.dispatchCollaboration(t.Context(), req.RoomIdentity)
		if err == nil {
			break
		}
		if !errorsIsBusy(err) || time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	m.mu.Lock()
	readyAt, decisions := dispatcher.readyAt, len(dispatcher.decisions)
	m.mu.Unlock()
	if f.readyCalls.Load() != before || !readyAt.IsZero() || decisions != 0 {
		t.Fatal("unnecessary ready read or stale decision", before, f.readyCalls.Load(), readyAt, decisions)
	}
	var b collaborationMemberRecord
	for _, a := range j.Assignments {
		if a.Task == tasks[0] {
			b = a
		}
	}
	// Lower below the active count. Neither existing worker is cancelled.
	dispatchControl(t, m, req, "pause_dispatch", "hold-dispatch", 0)
	dispatchControl(t, m, req, "set_parallel", "lower-one", 1)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	for _, a := range j.Assignments {
		if !svc.collaborationExecution(a.ID).Admitted() {
			t.Fatal("lowering stopped active worker")
		}
	}
	finish := req
	finish.AssignmentID = b.ID
	finish.OperationID = "delivery-b"
	delivery := collaborationTestDelivery()
	finish.Delivery = &delivery
	collaborationExecutionOperation(t, m, "delivery", finish)
	finish.OperationID = "accept-b"
	finish.Action = taskapi.CloseCompleted
	finish = collaborationTestAccept(t, m, finish)
	collaborationExecutionOperation(t, m, "finish", finish)
	dispatchControl(t, m, req, "continue_dispatch", "resume-one", 0)
	// Refresh synchronously as well to make the absence assertion independent of ticker timing.
	if err := m.dispatchCollaboration(context.Background(), req.RoomIdentity); err != nil && !errorsIsBusy(err) {
		t.Fatal(err)
	}
	select {
	case id := <-started:
		t.Fatal("lowered limit admitted successor", id)
	case <-time.After(150 * time.Millisecond):
	}
	dispatchControl(t, m, req, "pause_dispatch", "hold-again", 0)
	dispatchControl(t, m, req, "set_parallel", "raise-two", 2)
	dispatchControl(t, m, req, "continue_dispatch", "resume-two", 0)
	dispatchReadyNow(t, m, req)
	select {
	case id := <-started:
		if id == workers[0] || id == workers[1] {
			t.Fatal("successor reused identity")
		}
	case <-time.After(12 * time.Second):
		m.mu.Lock()
		loop := m.collaborationDispatchers[req.RoomIdentity]
		reason := loop.Error
		j, _ := m.loadCollaborationJournal(req.RoomIdentity)
		m.mu.Unlock()
		for _, a := range j.Assignments {
			e, err := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
			t.Logf("task %s execution=%+v error=%v", a.Task.NativeID, e, err)
		}
		t.Fatalf("successor waited for unrelated worker: %s; %+v", reason, j)
	}
	j = waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 3 })
	for _, a := range j.Assignments {
		if a.Task == tasks[2] {
			e, err := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
			if err != nil || len(e.Dependencies) != 1 || e.Dependencies[0].Task != tasks[0] || e.Dependencies[0].Commit != delivery.Commit {
				t.Fatal(e.View(), err)
			}
		}
	}
	f.mu.Lock()
	count := len(f.acquired)
	f.mu.Unlock()
	if count != 3 {
		t.Fatal(count)
	}
}
func errorsIsBusy(err error) bool { return err == ErrBusy }

func TestCollaborationDispatchConflictDoesNotHotRetry(t *testing.T) {
	started := make(chan MemberIdentity, 8)
	m, req, f, tasks := dispatchFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	f.mu.Lock()
	f.conflict[tasks[0]] = true
	f.mu.Unlock()
	dispatchControl(t, m, req, "dispatch", "conflict-dispatch", 0)
	select {
	case <-started:
	case <-time.After(12 * time.Second):
		t.Fatal("independent native candidate did not run")
	}
	// Wait for the initial iteration, then exercise unchanged native ready again.
	m.mu.Lock()
	loop := m.collaborationDispatchers[req.RoomIdentity]
	m.mu.Unlock()
	loop.iteration.Lock()
	loop.iteration.Unlock()
	if err := m.dispatchCollaboration(context.Background(), req.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, task := range f.acquired {
		if task == tasks[0] {
			count++
		}
	}
	if count != 1 {
		t.Fatal("unchanged ready repeatedly competed for rejected claim", count)
	}
}

func TestCollaborationDispatchStopWaitsAndKeepsTaskIntent(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 8)
	cancelled := make(chan struct{}, 1)
	settle := make(chan struct{})
	var settleOnce sync.Once
	defer settleOnce.Do(func() { close(settle) })
	var stoppedMember string
	var marker sync.Mutex
	m, req, f, tasks := dispatchFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		marker.Lock()
		hold := id.MembershipID == stoppedMember
		marker.Unlock()
		if hold {
			cancelled <- struct{}{}
			<-settle
		}
		return ctx.Err()
	})
	// All three leaves are natively ready, so a freed slot has an observable use.
	f.mu.Lock()
	f.tasks[3].Relations = nil
	f.mu.Unlock()
	dispatchControl(t, m, req, "dispatch", "stop-test-enable", 0)
	for range 2 {
		select {
		case <-started:
		case <-time.After(12 * time.Second):
			t.Fatal("initial overlap missing")
		}
	}
	j := waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 2 })
	var target collaborationMemberRecord
	for _, a := range j.Assignments {
		if a.Task == tasks[0] {
			target = a
		}
	}
	marker.Lock()
	stoppedMember = target.Worker.MembershipID
	marker.Unlock()
	m.mu.Lock()
	control, _ := m.loadCollaborationControl(req.RoomIdentity)
	m.mu.Unlock()
	stop := req
	stop.Action = "stop_task"
	stop.OperationID = "stop-one"
	stop.AssignmentID = target.ID
	stop.ExpectedRevision = control.Revision
	done := make(chan error, 1)
	go func() { _, err := m.controlCollaboration(stop); done <- err }()
	select {
	case <-cancelled:
	case <-time.After(8 * time.Second):
		t.Fatal("stop did not reach original worker")
	}
	select {
	case <-started:
		t.Fatal("slot released before original execution settled")
	case err := <-done:
		t.Fatal("stop returned before settlement", err)
	case <-time.After(120 * time.Millisecond):
	}
	settleOnce.Do(func() { close(settle) })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	dispatchReadyNow(t, m, req)
	select {
	case id := <-started:
		if id == target.Worker {
			t.Fatal("stopped identity resumed")
		}
	case <-time.After(12 * time.Second):
		t.Fatal("independent ready successor did not run")
	}
	dispatchControl(t, m, req, "pause_dispatch", "stop-hold", 0)
	dispatchControl(t, m, req, "continue", "global-continue", 0)
	m.mu.Lock()
	saved, _ := m.loadCollaborationControl(req.RoomIdentity)
	m.mu.Unlock()
	found := false
	for _, task := range saved.Stopped {
		found = found || task == tasks[0]
	}
	if !found {
		t.Fatal("global continue erased task stop")
	}
	f.mu.Lock()
	count := 0
	for _, task := range f.acquired {
		if task == tasks[0] {
			count++
		}
	}
	f.mu.Unlock()
	if count != 1 {
		t.Fatal("ready redispatched stopped task", count)
	}
}

func TestCollaborationDispatchRestartKeepsBothAssignmentsFenced(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 8)
	m, req, f, _ := dispatchFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	dispatchControl(t, m, req, "dispatch", "restart-enable", 0)
	for range 2 {
		select {
		case <-started:
		case <-time.After(12 * time.Second):
			t.Fatal("initial overlap missing")
		}
	}
	j := waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 2 })
	dispatchControl(t, m, req, "pause", "pause-before-reopen", 0)
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory = m.factory
	restored.config = m.config
	restored.platformHTTP = m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	req.ServiceEpoch = restored.epoch
	opened := openRoomOK(t, restored, roomSummary{RoomIdentity: req.RoomIdentity}, "reopen-both")
	for _, a := range j.Assignments {
		run := opened.collaborationExecution(a.ID)
		if run == nil || run.Admitted() {
			t.Fatal("lost or replayed recovered assignment", a.ID)
		}
		e := run.Snapshot()
		if !e.Paused || e.Assignment != a.Assignment || e.HandoffSeq == 0 {
			t.Fatal(e.View())
		}
	}
	select {
	case <-started:
		t.Fatal("recovery started model before explicit continue")
	default:
	}
	restoredControl := dispatchControl(t, restored, req, "pause_dispatch", "hold-recovered", 0)
	if !restoredControl.Paused || !restoredControl.DispatchEnabled {
		t.Fatal(restoredControl)
	}
	f.mu.Lock()
	count := len(f.acquired)
	f.mu.Unlock()
	if count != 2 {
		t.Fatal("restart reacquired a claim", count)
	}
	dispatchControl(t, restored, req, "continue", "continue-both", 0)
	for range 2 {
		select {
		case <-started:
		case <-time.After(12 * time.Second):
			for _, a := range j.Assignments {
				state, _ := opened.store.LoadAgent(a.Worker)
				status, _ := opened.target(a.Worker.MembershipID).Call[MemberStatus](context.Background(), InspectMember{a.Worker})
				t.Logf("worker %s: execution=%+v turn=%+v member=%+v admitted=%v", a.ID, opened.collaborationExecution(a.ID).Snapshot().View(), state.Turn, status, opened.collaborationAdmitted(a.Worker))
			}
			t.Fatal("global continue did not restore both workers")
		}
	}
	f.mu.Lock()
	count = len(f.acquired)
	f.mu.Unlock()
	if count != 2 {
		t.Fatal("continue reacquired a claim", count)
	}
}

func consumeDispatchHandoff(s *service, id MemberIdentity, ctx context.Context) error {
	a, err := s.store.LoadAgent(id)
	if err != nil {
		return err
	}
	state, err := s.store.LoadRoom()
	if err != nil {
		return err
	}
	run := s.collaborationWorker(id)
	if run == nil {
		return ErrIdentity
	}
	seq := run.Snapshot().HandoffSeq
	for _, member := range state.Members {
		if member.MembershipID == id.MembershipID && member.ReadThrough >= seq {
			return nil
		}
	}
	p, err := s.inputStorage(id)
	if err != nil {
		return err
	}
	execution := workExecution(a.Turn)
	input, err := newInputSession(ctx, s, p, execution.Generation, execution.Turn, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		return err
	}
	data, _ := json.Marshal(map[string]any{"stream_ref": roomStreamRef(id)})
	_, flush, release, err := input.readStream(ctx, "dispatch-formal-read", data)
	if release != nil {
		defer release()
	}
	if err != nil {
		return err
	}
	if err = flush(ctx); err != nil {
		return err
	}
	release()
	return input.receiveCall(ctx, "dispatch-formal-read")
}

func TestCollaborationDispatchLiveWorkerBeforeFirstTurn(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 4)
	m, req, f, tasks := dispatchFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	f.mu.Lock()
	// Keep the second task unavailable until the Room is live. Tasks
	// ready in the same batch now share the initial service activation.
	f.claims[tasks[1]] = true
	f.mu.Unlock()
	dispatchControl(t, m, req, "dispatch", "live-worker-conflict", 0)
	select {
	case <-started:
	case <-time.After(12 * time.Second):
		t.Fatal("first worker did not start")
	}
	// Drive exactly one further iteration so retirement cannot race the
	// inspection of the rejected worker's initial checkpoint.
	m.mu.Lock()
	loop := m.collaborationDispatchers[req.RoomIdentity]
	m.mu.Unlock()
	loop.cancel()
	<-loop.done
	f.mu.Lock()
	delete(f.claims, tasks[1])
	f.conflict[tasks[1]] = true
	f.mu.Unlock()
	if err := m.dispatchCollaboration(t.Context(), req.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	j := waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 2 })
	m.mu.Lock()
	svc, rt := m.runtimeServiceLocked(req.RoomIdentity)
	ready := rt != nil && rt.status == "ready"
	m.mu.Unlock()
	if !ready || svc == nil || j.Assignments[1].Task != tasks[1] {
		t.Fatal("second assignment blocked the live room")
	}
	id := j.Assignments[1].Worker
	agent, err := svc.store.LoadAgent(id)
	if err != nil || agent.Turn != nil || agent.TurnNumber != 0 {
		t.Fatalf("expected initial checkpoint before first turn: %v", err)
	}
	if err := svc.closeCollaborationWork(t.Context(), id, humanCaller, false); err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationDispatchParallelAcquisition(t *testing.T) {
	started := make(chan MemberIdentity, 2)
	m, req, source, tasks := dispatchFixture(t, func(_ *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	first := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	source.beforeAcquire = func(ctx context.Context, task taskapi.TaskRef) {
		if task == tasks[0] {
			close(first)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	}
	dispatchControl(t, m, req, "dispatch", "enable-ready", 0)
	select {
	case <-first:
	case <-time.After(10 * time.Second):
		t.Fatal("first acquisition never started")
	}
	select {
	case worker := <-started:
		m.mu.Lock()
		j, err := m.loadCollaborationJournal(req.RoomIdentity)
		m.mu.Unlock()
		if err != nil || len(j.Assignments) != 2 || j.Assignments[1].Task != tasks[1] || j.Assignments[1].Worker != worker {
			t.Fatal("expected independent second worker", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second worker blocked on first acquisition")
	}
}
