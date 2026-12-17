package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/persistence"
	link "github.com/go-aie/teamx/internal/workerlink"
	"github.com/go-aie/teamx/internal/workerlink/server"
)

func (m *roomManager) remoteAvailable(id string, limit int) int {
	used := m.remoteUsage()
	if used == nil {
		return 0
	}
	return max(0, limit-used[id])
}
func TestRemoteStartupAndReservation(t *testing.T) {
	t.Setenv("TEAMX_INTERNAL_WORKER", "")
	m, in, card := startupPolicyFixture(t)
	enableCodeStartupFixture(t, m, &codeInputBackend{base: "original-target-head"})
	p := controlledRemote(t, card, 1)
	ctx := t.Context()
	device := p.Status().Device
	var err error
	m.mu.Lock()
	m.workers = &spaceWorkers{devices: map[string]*remoteWorker{p.Status().Device: p}}
	access := workerTestAccess(t.TempDir(), p.Status().Scope)
	r, _ := newWorkerRouter(nil)
	m.privateWorkers = m.workers
	m.workers.access, m.workers.router = access, r
	r.live[access.space.SpaceID] = m.workers
	card.Devices = m.offeredDevices(card.Selection.Root)
	err = m.saveCollaborationStartupLocked(card)
	m.mu.Unlock()
	if err != nil || len(card.Devices) != 1 {
		t.Fatal(err)
	}
	q := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: "main", Integration: card.Selection.Integration, MaxParallelWorkers: 1, WorkerBackend: "remote", SubtaskMergeMode: collaboration.SubtaskMergeLeadReview}
	for _, wrong := range []string{"", rand.Text()} {
		q.Device = wrong
		if _, err = m.controlCollaborationStartup(ctx, q, "startup-confirm"); err == nil {
			t.Fatal("device substitution")
		}
	}
	q.Device = ""
	for _, invalid := range [][]string{{}, {device, device}, {device, rand.Text()}} {
		q.Devices = invalid
		if _, err = m.controlCollaborationStartup(ctx, q, "startup-confirm"); err == nil {
			t.Fatal("invalid device set accepted")
		}
	}
	q.Devices = nil
	q.Device = device
	q.MaxParallelWorkers = 2
	if _, err = m.controlCollaborationStartup(ctx, q, "startup-confirm"); err == nil {
		t.Fatal("single-instance capacity exceeded")
	}
	q.MaxParallelWorkers = 1
	q.SubtaskMergeMode = collaboration.SubtaskMergeAuto
	if _, err = m.controlCollaborationStartup(ctx, q, "startup-confirm"); err == nil {
		t.Fatal("automatic merge admitted")
	}
	q.SubtaskMergeMode = collaboration.SubtaskMergeLeadReview
	if p.Rename("Studio") != nil || p.SetPaused(true, "") != nil {
		t.Fatal("pause")
	}
	if _, err = m.controlCollaborationStartup(ctx, q, "startup-confirm"); err == nil {
		t.Fatal("paused device accepted via old card")
	}
	if err = p.SetPaused(false, p.Status().Revision); err != nil {
		t.Fatal(err)
	}
	v, err := m.controlCollaborationStartup(ctx, q, "startup-confirm")
	if err != nil || v.(collaborationStartup).Status != "completed" {
		t.Fatal("launch", err, v)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, config, ok, err := m.readCollaborationCreate(q.OperationID)
	if err != nil || !ok || !config.Collaboration.allowsDevice(device) || !codexPreset(config.Collaboration) {
		t.Fatal("lost frozen device", err)
	}
	j, err := m.loadCollaborationJournal(config.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Assignments) == 0 {
		if err = m.reserveCollaborationMember(collaborationMemberRequest{OperationID: "reserve-probe", Task: q.Integration, Preset: collaborationWorkerID}, "prepare", config, &j); err != nil {
			t.Fatal(err)
		}
		if err = m.saveCollaborationJournal(j); err != nil {
			t.Fatal(err)
		}
	}
	if j.Assignments[0].Device != device || m.remoteAvailable(device, 1) != 0 {
		t.Fatal("reservation not visible across Rooms")
	}
	if err = p.SetPaused(true, ""); err != nil {
		t.Fatal(err)
	}
	if devices := m.offeredDevices(card.Selection.Root); len(devices) != 1 || devices[0].Name != "Studio" || devices[0].Host != config.Collaboration.deviceHosts()[device] || !devices[0].Paused {
		t.Fatal("rename changed binding or pause missing", devices)
	}
	// Simulate a crash after dispatch, before the Session cleared its operation.
	a := j.Assignments[0]
	op := rand.Text()
	if !m.remoteFactoryFor(config.Collaboration, device).ready() {
		t.Fatal("pause blocked original assignment")
	}
	if _, err = p.Run(ctx, device, link.Job{ID: op, Assignment: a.ID}, nil); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	opts := SessionOptions{MemberIdentity: a.Worker, StatePath: filepath.Join(root, "session.json")}
	gen := "session.json.dsh"
	dir := filepath.Join(root, gen)
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	original := remoteSession{Device: device, Assignment: a.ID, Operation: op, Binding: agent.ExecutionBinding{MemberIdentity: a.Worker, Generation: gen}}
	for _, change := range []func(*remoteSession){
		func(v *remoteSession) { v.Device = rand.Text() },
		func(v *remoteSession) { v.Operation = rand.Text() },
		func(v *remoteSession) { v.Assignment = rand.Text() },
		func(v *remoteSession) { v.Binding.MembershipID = rand.Text() },
		nil,
	} {
		v := original
		if change != nil {
			change(&v)
		}
		if err = m.store.save(filepath.Join(dir, "remote.json"), v, 128<<10); err != nil {
			t.Fatal(err)
		}
		if err = m.reconcileClosedWorker(opts, gen); (err == nil) != (change == nil) {
			t.Fatal("settlement", err)
		}
		if change == nil {
			v.Operation = ""
		}
		if got, e := readRemote(dir); e != nil || got != v {
			t.Fatal("incorrect persisted settlement", e)
		}
	}
	revoke := workerRequest{Action: "revoke", Device: device, Impact: workerImpact(map[string]int{}, nil)}
	if m.manageWorkerLocked(access.subject(), revoke) == nil || !p.Status().Authorized {
		t.Fatal("stale confirmation revoked new assignment")
	}
	tasks := map[string][]string{}
	used := m.remoteOccupancy(tasks)
	if len(tasks[device]) != 1 || !strings.Contains(tasks[device][0], a.ID) {
		t.Fatal("missing affected assignment")
	}
	revoke.Impact = workerImpact(used, tasks[device])
	if err = m.manageWorkerLocked(access.subject(), revoke); err != nil {
		t.Fatal(err)
	}
	if m.checkWorker(ctx, config.Collaboration) == nil || m.remoteAvailable(device, 1) != 0 {
		t.Fatal("revocation released a pending reservation")
	}
}

func TestRemoteTransferBoundSubmission(t *testing.T) {
	dir := t.TempDir()
	m, svc, req, b := submissionRoomFixture(t, 5, dir)
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	env["TEAMX_ASSIGNMENT_ID"] = req.AssignmentID
	run := svc.collaborationExecution(req.AssignmentID)
	turn := remoteTurn{remoteComponent: &remoteComponent{writer: persistence.NewWriter(persistence.DefaultOperations()), l: agent.Launch{StateDir: t.TempDir(), Workspace: dir, ToolEnv: env, ExecutionToken: env["TEAMX_EXECUTION_TOKEN"]}, run: run}, base: link.Tree{}, parent: b.base, manifest: "bound"}
	ctx := t.Context()
	if _, err := turn.handle(ctx, link.Event{Kind: "cli", Args: []string{"status"}}); err == nil {
		t.Fatal("unconfirmed page allowed tools")
	}
	turn.confirmed = true
	target := link.Tree{"one.txt": {Data: []byte("one")}}
	delta := turn.base.Diff(target)
	rev := run.Snapshot().Revision
	if _, err := turn.handle(ctx, link.Event{Kind: "observe", Checked: delta.Target}); err != nil {
		t.Fatal(err)
	}
	if _, err := turn.handle(ctx, link.Event{Kind: "cli", Args: []string{"status", "--check", "--", "./verify"}, Checked: delta.Target, Revision: rev}); err != nil {
		t.Fatal(err)
	}
	if _, err := turn.handle(ctx, link.Event{Kind: "upload", Delta: &delta}); err != nil {
		t.Fatal(err)
	}
	input := collaboration.DeliverySubmissionInput{Message: "One", Paths: []string{"one.txt"}, Changes: []string{"Add one"}, CheckedDigest: "wrong", VerificationRefs: []string{"author check"}, AuthorChecks: []taskapi.AuthorCheck{{Description: "check one", Required: true, Result: "passed", Evidence: []string{"ok"}}}}
	input.Review.Title, input.Review.Body = "One", "Checked one"
	submit := func() error {
		body, _ := json.Marshal(input)
		_, err := turn.handle(ctx, link.Event{Kind: "cli", Args: []string{"submit_delivery", "--id", "submit", "--revision", fmt.Sprint(rev)}, Input: string(body)})
		return err
	}
	if submit() == nil {
		t.Fatal("stale check accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "one.txt")); !os.IsNotExist(err) {
		t.Fatal("upload modified workspace")
	}
	input.CheckedDigest = turn.checked
	if err := submit(); err != nil {
		t.Fatal(err)
	}
	if data, e := os.ReadFile(filepath.Join(dir, "one.txt")); e != nil || string(data) != "one" || len(run.Snapshot().DeliverySubmissions) != 1 {
		t.Fatal("submission not bound to bytes", e)
	}
}

func launchRemotePair(t *testing.T, m *roomManager, in collaborationCreateRequest, card collaborationStartup, p *server.Proxy, extra ...*server.Proxy) managedRoomConfig {
	t.Helper()
	m.mu.Lock()
	if m.workers == nil {
		m.workers = &spaceWorkers{devices: map[string]*remoteWorker{}}
	}
	ids := []string{}
	for _, w := range append([]*server.Proxy{p}, extra...) {
		id := w.Status().Device
		if m.workers.devices[id] == nil {
			m.workers.devices[id] = w
		}
		ids = append(ids, id)
	}
	card.Devices = m.offeredDevices(card.Selection.Root)
	err := m.saveCollaborationStartupLocked(card)
	m.mu.Unlock()
	if err != nil || len(card.Devices) < len(ids) || !readyRemote(p.Status()) || len(ids) == 1 && card.Devices[0].Available != 2 {
		t.Fatal("device", err)
	}
	file, err := m.platforms.Load()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(file.Platforms[0].CLIProfile.Executable), "ls.json")
	var page struct {
		Issues []map[string]any `json:"issues"`
		Total  string           `json:"totalCount"`
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &page) != nil {
		t.Fatal("scope", err)
	}
	var deps []any
	for _, n := range []string{"3", "4", "5"} {
		deps = append(deps, map[string]any{"kind": "blocked_by", "repo": "fixture/repo", "number": n, "state": "ISSUE_STATE_OPEN"})
		v := maps.Clone(page.Issues[0])
		v["number"] = n
		page.Issues = append(page.Issues, v)
	}
	page.Issues[0]["relations"] = deps
	page.Total = "4"
	data, _ = json.Marshal(page)
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	q := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: "main", Integration: card.Selection.Integration, MaxParallelWorkers: 2, WorkerBackend: "remote", Devices: ids, SubtaskMergeMode: collaboration.SubtaskMergeLeadReview}
	v, err := m.controlCollaborationStartup(t.Context(), q, "startup-confirm")
	if err != nil || v.(collaborationStartup).Status != "completed" {
		t.Fatal("launch", err, v)
	}
	m.mu.Lock()
	_, config, ok, err := m.readCollaborationCreate(card.ID)
	if !ok || err != nil || !config.Collaboration.RemoteParallel || config.Collaboration.Definition.MaxParallelWorkers != 2 {
		m.mu.Unlock()
		t.Fatal("parallel configuration", err)
	}
	d := m.collaborationDispatchers[config.RoomIdentity]
	d.cancel()
	m.mu.Unlock()
	<-d.done
	return config
}

func controlledRemote(t *testing.T, card collaborationStartup, limit int) *server.Proxy {
	t.Helper()
	scope := link.Scope{Execution: true, Account: "test", Space: "space", Repository: remoteRepo(card.Selection.Root)}
	p, err := server.Open(filepath.Join(t.TempDir(), "grant.json"), scope)
	if err != nil {
		t.Fatal(err)
	}
	key := rand.Text()
	device := link.Fingerprint(key)
	if err = p.Allow(device); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(p)
	t.Cleanup(ts.Close)
	connectControlled(t, ts, p, key, scope, limit)
	return p
}
func connectControlled(t *testing.T, ts *httptest.Server, p *server.Proxy, key string, scope link.Scope, limit int) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	c := link.Connector{Client: ts.Client(), Origin: ts.URL, Key: key, Session: rand.Text(), Hello: link.Hello{Protocol: link.Protocol, MaxWorkers: limit, Scope: scope, OS: "darwin", Arch: "arm64", Capability: link.Execute, Adapter: "codex/v1", Host: "owner@mac"}, Probe: func(context.Context) link.Report {
		return link.Report{Agent: "codex", Version: "0.178.0", Model: codex.Model}
	}}
	c.Execute = func(context.Context, link.Job, link.Send) (agent.TurnResult, error) { return agent.TurnResult{}, nil }
	done := make(chan struct{})
	go func() { defer close(done); _ = c.Run(ctx) }()
	deadline := time.Now().Add(4 * time.Second)
	for p.Status().Capacity == 0 {
		if time.Now().After(deadline) {
			t.Fatal("device offline")
		}
		time.Sleep(time.Millisecond)
	}
	return func() { cancel(); <-done }
}

func TestRemoteLastSlotAcrossRooms(t *testing.T) {
	m, in, card := startupPolicyFixture(t)
	enableCodeStartupFixture(t, m, &codeInputBackend{base: "original-target-head"})
	p := controlledRemote(t, card, 2)
	config := launchRemotePair(t, m, in, card, p)
	device := p.Status().Device
	ctl := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: config.RoomIdentity, ServiceEpoch: m.epoch}, Caller: in.Caller}
	dispatchControl(t, m, ctl, "pause_dispatch", "pause", 0)
	dispatchControl(t, m, ctl, "set_parallel", "lower", 1)
	dispatchControl(t, m, ctl, "set_parallel", "raise", 2)
	// Reuse the frozen scope with a distinct Room identity. Only the catalog
	// and durable member journals participate in this admission race.
	m.mu.Lock()
	peer, err := m.workspaceRoom(config.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	peer.RoomIdentity = RoomIdentity{RoomID: rand.Text(), RoomInstance: rand.Text()}
	other := config
	other.RoomIdentity = peer.RoomIdentity
	x := *config.Collaboration
	x.Definition.Lead.RoomIdentity = peer.RoomIdentity
	other.Collaboration = &x
	m.index.Rooms = append(m.index.Rooms, peer)
	err = m.initializeCollaborationJournal(other)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	reserve := func(c managedRoomConfig, n string) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		j, e := m.loadCollaborationJournal(c.RoomIdentity)
		if e != nil {
			return e
		}
		task := c.Collaboration.Definition.Integration
		task.NativeID = n
		if e = m.reserveCollaborationMember(collaborationMemberRequest{Task: task, OperationID: rand.Text(), Preset: collaborationWorkerID}, "prepare", c, &j); e != nil {
			return e
		}
		return m.saveCollaborationJournal(j)
	}
	task := config.Collaboration.Definition.Integration
	task.NativeID = "3"
	m.mu.Lock()
	j, err := m.loadCollaborationJournal(config.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	q := collaborationMemberRequest{RoomIdentity: config.RoomIdentity, ServiceEpoch: m.epoch, Caller: in.Caller, Task: task, Preset: collaborationWorkerID, OperationID: rand.Text(), ExpectedRevision: j.Revision}
	for range 2 {
		if _, err = m.changeCollaborationMember(q, "prepare"); err != nil {
			t.Fatal("prepare/replay", err)
		}
	}
	if m.remoteAvailable(device, 2) != 1 || m.remoteAvailable(device, 1) != 0 {
		t.Fatal("incorrect replay or lowered capacity")
	}
	m.mu.Lock()
	_, config, _, err = m.readCollaborationCreate(card.ID)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = p.SetPaused(true, ""); err != nil {
		t.Fatal(err)
	}
	if err = reserve(other, "5"); !errors.Is(err, errRemoteFull) {
		t.Fatal("pause admitted new work with a free slot", err)
	}
	if err = p.SetPaused(false, p.Status().Revision); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	a, b := make(chan error, 1), make(chan error, 1)
	go func() { <-gate; a <- reserve(config, "4") }()
	go func() { <-gate; b <- reserve(other, "5") }()
	close(gate)
	ea, eb := <-a, <-b
	winner, loser := config, other
	if eb == nil {
		ea, eb = eb, ea
		winner, loser = other, config
	}
	if ea != nil || !errors.Is(eb, errRemoteFull) {
		t.Fatal("race", ea, eb)
	}
	// Forget all in-flight request data and read the winning prepare back.
	m.mu.Lock()
	j, err = m.loadCollaborationJournal(winner.RoomIdentity)
	lost, readErr := m.loadCollaborationJournal(loser.RoomIdentity)
	m.mu.Unlock()
	if err != nil || readErr != nil || j.Pending == nil || lost.Pending != nil || m.remoteAvailable(device, 2) != 0 {
		t.Fatal("lost reservation", err, readErr)
	}
	last := j.Assignments[len(j.Assignments)-1]
	marker := filepath.Join(m.roomDir(j.RoomID), last.Member.Workspace) + ".clone-pending"
	if err = os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	func() {
		defer m.mu.Unlock()
		if err = m.releaseFailedRemotePreparation(&j); err != nil || j.Pending == nil || m.remoteAvailable(device, 2) != 0 {
			t.Fatal("incomplete clone released", err)
		}
		if err = os.Remove(marker); err != nil {
			t.Fatal(err)
		}
		d := &collaborationDispatcher{wake: make(chan struct{}, 1)}
		old := m.collaborationDispatchers[loser.RoomIdentity]
		m.collaborationDispatchers[loser.RoomIdentity] = d
		defer func() {
			if old == nil {
				delete(m.collaborationDispatchers, loser.RoomIdentity)
			} else {
				m.collaborationDispatchers[loser.RoomIdentity] = old
			}
		}()
		for range 2 {
			if err = m.releaseFailedRemotePreparation(&j); err != nil {
				t.Fatal(err)
			}
		}
		if len(d.wake) != 1 || m.remoteAvailable(device, 2) != 1 {
			t.Fatal("release or wake lost")
		}
	}()
	if err = reserve(loser, "5"); err != nil || m.remoteAvailable(device, 2) != 0 {
		t.Fatal("waiting Room did not resume", err)
	}
}

func TestRemoteAllocation(t *testing.T) {
	devices := []remoteDevice{
		{ID: "a", Online: true, MaxWorkers: 2, Available: 1, occupied: 1},
		{ID: "b", Online: true, MaxWorkers: 4, Available: 3, occupied: 1},
		{ID: "c", Online: true, MaxWorkers: 2},
	}
	for _, want := range []string{"b", "a", "b", "b", ""} {
		if got := chooseRemote(devices); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
		for i, d := range devices {
			if d.ID == want {
				devices[i].Available--
				devices[i].occupied++
			}
		}
	}
}

func TestRemoteMultiDeviceRecovery(t *testing.T) {
	m, in, card := startupPolicyFixture(t)
	enableCodeStartupFixture(t, m, &codeInputBackend{base: "original-target-head"})
	scope := link.Scope{Execution: true, Account: "test", Space: "space", Repository: remoteRepo(card.Selection.Root)}
	dir := t.TempDir()
	keys := map[string]string{}
	var ids []string
	for range 3 {
		key := rand.Text()
		id := link.Fingerprint(key)
		ids = append(ids, id)
		keys[id] = key
	}
	slices.Sort(ids)
	a, b, unselected := ids[0], ids[1], ids[2]
	open := func(allow string) (map[string]*remoteWorker, *httptest.Server) {
		access := workerTestAccess(dir, scope)
		router, err := newWorkerRouter([]SpaceRecord{access.identity.Space})
		if err != nil {
			t.Fatal(err)
		}
		router.legacySpace, router.allow, router.repo = scope.Space, allow, scope.Repository
		workers, err := router.attach(access, dir)
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewTLSServer(router)
		t.Cleanup(ts.Close)
		m.mu.Lock()
		m.workers = workers
		m.mu.Unlock()
		return workers.devices, ts
	}
	workers, ts := open(strings.Join(ids, ","))
	stopA := connectControlled(t, ts, workers[a], keys[a], scope, 1)
	stopB := connectControlled(t, ts, workers[b], keys[b], scope, 2)
	stopC := connectControlled(t, ts, workers[unselected], keys[unselected], scope, 4)
	config := launchRemotePair(t, m, in, card, workers[b], workers[a])
	if config.Collaboration.allowsDevice(unselected) {
		t.Fatal("unselected device authorized")
	}
	id := config.RoomIdentity
	journal := func() collaborationJournal {
		m.mu.Lock()
		defer m.mu.Unlock()
		j, err := m.loadCollaborationJournal(id)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	change := func(task, assignment string) collaborationMemberRecord {
		j := journal()
		q := collaborationMemberRequest{RoomIdentity: id, Caller: in.Caller, ServiceEpoch: m.epoch, OperationID: rand.Text(), ExpectedRevision: j.Revision, AssignmentID: assignment}
		action := "retire"
		if task != "" {
			action = "prepare"
			q.Task = config.Collaboration.Definition.Integration
			q.Task.NativeID = task
			q.Preset = collaborationWorkerID
		}
		for range 2 {
			if _, err := m.changeCollaborationMember(q, action); err != nil {
				t.Fatal(action, err)
			}
		}
		j = journal()
		return j.Assignments[len(j.Assignments)-1]
	}
	first := change("3", "")
	if first.Device != a {
		t.Fatal("unstable tie break")
	}
	op := rand.Text()
	f := m.remoteFactoryFor(config.Collaboration, first.Device)
	if _, err := f.proxy.Run(t.Context(), first.Device, link.Job{ID: op, Assignment: first.ID}, nil); err != nil {
		t.Fatal(err)
	}
	stopA()
	stopB()
	stopC()
	ts.Close()
	workers, ts = open(b + "," + unselected + "," + a)
	connectControlled(t, ts, workers[b], keys[b], scope, 2)
	if !workers[a].Status().Completed(op, first.ID) || workers[b].Status().Completed(op, first.ID) || workers[unselected].Status().Completed(op, first.ID) {
		t.Fatal("wrong device receipt after restart")
	}
	connectControlled(t, ts, workers[unselected], keys[unselected], scope, 4)
	check := func(r collaborationMemberRecord) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.checkCollaborationStart(id, r.Task, &r, "")
	}
	if err := check(first); !errors.Is(err, errRemoteOffline) {
		t.Fatal("offline worker admitted", err)
	}
	second := change("4", "")
	if second.Device != b || check(second) != nil || m.remoteAvailable(a, 1) != 0 {
		t.Fatal("offline reservation or second assignment lost")
	}
	// Activation must be possible while the original device is still offline.
	active, err := m.workspaceActivationConfig(id, "", &collaboration.Runner{})
	if err != nil {
		t.Fatal("restore roster", err)
	}
	for _, r := range []collaborationMemberRecord{first, second} {
		profile := active.dshProfiles[r.Member.Runner.Profile]
		if profile.BinaryPath != "" || profile.remote == nil || profile.remote.device != r.Device || profile.remote.proxy != workers[r.Device] || profile.remote.ready() != (r.Device == b) {
			t.Fatal("wrong execution binding", r.Device)
		}
	}
	view, err := m.collaborationHumanProjection(collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: id, ServiceEpoch: m.epoch, Caller: in.Caller}}, collaborationView{}, nil)
	if err != nil || !strings.Contains(view.AssignmentDevices[first.ID], "离线") || !strings.Contains(view.AssignmentDevices[second.ID], b[:10]) || strings.Contains(view.CodexHost, unselected[:10]) {
		t.Fatal("projection", view.AssignmentDevices, err)
	}
	connectControlled(t, ts, workers[a], keys[a], scope, 1)
	if err := check(first); err != nil {
		t.Fatal("original device not restored", err)
	}
	if err := workers[b].Revoke(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.reserveDevice(config.Collaboration); !errors.Is(err, errRemoteFull) {
		t.Fatal("expanded authorization", err)
	}
	if check(second) == nil || check(first) != nil {
		t.Fatal("cross-device revocation")
	}
	j := journal()
	if len(j.Assignments) != 2 || j.Assignments[0].Device != a || j.Assignments[0].PrepareID != first.PrepareID || j.Assignments[1].Device != b {
		t.Fatal("lost original bindings")
	}
	change("", second.ID)
	change("", first.ID)
	if workers[a].Status().Completed(op, first.ID) {
		t.Fatal("archived receipt retained")
	}
	if used := m.remoteUsage(); used == nil || len(used) != 0 {
		t.Fatal("leaked reservation", used)
	}
}
