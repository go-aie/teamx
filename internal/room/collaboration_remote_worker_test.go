package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/persistence"
)

func (m *roomManager) remoteAvailable(id string, limit int) int {
	used := m.remoteUsage()
	if used == nil {
		return 0
	}
	return max(0, limit-used[id])
}
func enableWorkerStartupFixture(t *testing.T, m *roomManager) {
	t.Helper()
	enableCodeStartupFixture(t, m, &codeInputBackend{base: "original-target-head"})
}

func TestRemoteStartupAndReservation(t *testing.T) {
	t.Setenv("TEAMX_INTERNAL_WORKER", "")
	m, in, card := startupPolicyFixture(t, enableWorkerStartupFixture)
	p := controlledRemote(t, card, 1)
	ctx := t.Context()
	device := p.Status().Device
	var err error
	m.mu.Lock()
	m.workers = &spaceWorkers{devices: map[string]*remoteWorker{p.Status().Device: p}}
	access := workerTestAccess(t.TempDir(), p.Status().Scope)
	r, _ := newWorkerRouter(nil)
	m.config.access = access
	m.workers.access, m.workers.router = access, r
	r.live[access.space.SpaceID] = m.workers
	card.Devices = m.offeredDevices(card.Selection.Root)
	other := card.Selection.Root
	other.Scope = "fixture/another"
	candidates := m.offeredDevices(other)
	err = m.saveCollaborationStartupLocked(card)
	m.mu.Unlock()
	if len(candidates) != 1 || candidates[0].ID != device || !candidates[0].Online {
		t.Fatal("paired device unavailable for another repository")
	}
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
	q.DeviceChoices = map[string]remoteChoice{device: {Model: codex.Model, Effort: "high"}}
	if _, err = m.controlCollaborationStartup(ctx, q, "startup-confirm"); !errors.Is(err, ErrConflict) {
		t.Fatal("stale device confirmation", err)
	}
	q.DeviceChoices = nil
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
		if err = m.reserveCollaborationMember(collaborationMemberRequest{Caller: in.Caller, OperationID: "reserve-probe", Task: q.Integration, Preset: collaborationWorkerID}, "prepare", config, &j); err != nil {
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
	if info, e := m.remoteFactoryFor(config.Collaboration, device).InspectRuntime(ctx, agent.Launch{}); e != nil || info.Version != "0.179.0" {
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
	original := remoteSession{Device: device, Assignment: a.ID, Operation: op, Binding: agent.ExecutionBinding{UserID: access.space.OwnerUserID, SpaceID: access.space.SpaceID, MemberIdentity: a.Worker, Generation: gen}}
	for _, change := range []func(*remoteSession){
		func(v *remoteSession) { v.Device = rand.Text() },
		func(v *remoteSession) { v.Operation = rand.Text() },
		func(v *remoteSession) { v.Assignment = rand.Text() },
		func(v *remoteSession) { v.Binding.MembershipID = rand.Text() },
		func(v *remoteSession) { v.Binding.SpaceID = rand.Text() },
		func(v *remoteSession) { v.Binding.UserID = rand.Text() },
		nil,
	} {
		v := original
		if change != nil {
			change(&v)
		}
		if err = m.store.save(filepath.Join(dir, "remote.json"), v, 128<<10); err != nil {
			t.Fatal(err)
		}
		if err = m.reconcileClosedWorker(opts, gen, RunnerConfig{}); (err == nil) != (change == nil) {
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

func TestRemoteWorkspaceAcrossSessionRotation(t *testing.T) {
	q := codeapi.PrepareRequest{RequestID: "prepare", Required: []codeapi.VersionRef{{ID: "merged"}}}
	j := link.Job{Assignment: "assignment", SourceDigest: link.Fingerprint("source")}
	j.Binding.Generation = "session.json.dsh"
	j.Binding.MembershipID = "author"
	// Existing devices may have unsubmitted edits from before the upgrade.
	original := link.Digest([]any{"repo", q.RequestID, q.Base, q.Required, "head", j.Assignment, j.Binding, j.SourceDigest})
	j.Binding.Generation = sessionGenerationForOperation("replacement")
	if remoteWorkspaceParent("repo", q, "head", j) != original {
		t.Fatal("session rotation invalidated the original workspace")
	}
	other := j
	other.Runtime = "peer"
	if remoteWorkspaceParent("repo", q, "head", other) == original {
		t.Fatal("workspace crossed instances")
	}
	other = j
	other.Binding.MembershipID = "peer"
	if remoteWorkspaceParent("repo", q, "head", other) == original || remoteWorkspaceParent("repo", q, "new-head", j) == original {
		t.Fatal("reused another author or commit's workspace")
	}
	q.Required[0].ID = "different"
	if remoteWorkspaceParent("repo", q, "head", j) == original {
		t.Fatal("changed dependency accepted with identical source files")
	}
}

func TestRemoteTransferBoundSubmission(t *testing.T) {
	parallelFixtureTest(t)
	dir := t.TempDir()
	m, svc, req, b := submissionRoomFixture(t, 5, dir)
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	env["TEAMX_ASSIGNMENT_ID"] = req.AssignmentID
	run := svc.collaborationExecution(req.AssignmentID)
	base, err := link.Scan(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	turn := remoteTurn{remoteComponent: &remoteComponent{writer: persistence.NewWriter(persistence.DefaultOperations()), l: agent.Launch{StateDir: t.TempDir(), Workspace: dir, ToolEnv: env, ExecutionToken: env["TEAMX_EXECUTION_TOKEN"]}, run: run}, base: base, parent: b.base, manifest: "bound"}
	ctx := t.Context()
	if _, err := turn.handle(ctx, link.Event{Kind: "cli", Args: []string{"status"}}); err == nil {
		t.Fatal("unconfirmed page allowed tools")
	}
	activity := link.Event{Kind: "activity", Result: agent.TurnResult{Events: []agent.ActivityEvent{{Seq: 1, Kind: "tool", Tool: &agent.ToolUpdate{Title: "go test", Status: "in_progress", Input: "private", ElapsedMS: 3200}}}}}
	if _, err := turn.handle(ctx, activity); err == nil {
		t.Fatal("unconfirmed activity accepted")
	}
	turn.confirmed = true
	var updates int
	turn.l.ObserveActivity = func() { updates++ }
	for _, status := range []string{"in_progress", "completed", "in_progress"} {
		activity.Result.Events[0].Tool.Status = status
		if _, err := turn.handle(ctx, activity); err != nil {
			t.Fatal(err)
		}
	}
	if r, ok := turn.Activity(); !ok || !r.ActivitySummary || len(r.Events) != 1 || r.Events[0].Tool.Status != "completed" || r.Events[0].Tool.ElapsedMS != 3200 || r.Events[0].Tool.Input != "" || updates == 0 {
		t.Fatal(r)
	}

	target := link.Tree{"one.txt": {Data: []byte("one")}}
	device := t.TempDir()
	if err := target.Materialize(device); err != nil {
		t.Fatal(err)
	}
	tree, err := link.Scan(device, false)
	if err != nil {
		t.Fatal(err)
	}
	delta, err := turn.base.Files.Diff(tree)
	if err != nil {
		t.Fatal(err)
	}
	rev := run.Snapshot().Revision
	run.Freeze(true)
	if _, err := turn.handle(ctx, link.Event{Kind: "observe", Checked: delta.Target}); err == nil || turn.firstDenial != err.Error() || turn.observed != "" {
		t.Fatal("paused check admitted or refusal lost", err)
	}
	run.Freeze(false)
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

func enableParallelWorkerFixture(t *testing.T, m *roomManager) {
	t.Helper()
	enableWorkerStartupFixture(t, m)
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
}

func launchRemotePair(t *testing.T, m *roomManager, in collaborationCreateRequest, card collaborationStartup, p *server.Proxy, extra ...*server.Proxy) managedRoomConfig {
	t.Helper()
	m.mu.Lock()
	if m.workers == nil {
		m.config.access = workerTestAccess(t.TempDir(), p.Status().Scope)
		m.workers = &spaceWorkers{access: m.config.access, devices: map[string]*remoteWorker{}}
	}
	ids := []string{}
	for _, w := range append([]*server.Proxy{p}, extra...) {
		id := w.Status().Device
		if m.workers.devices[id] == nil {
			m.workers.devices[id] = w
		}
		if list := w.Status().Runtimes; list != nil {
			for _, name := range slices.Sorted(maps.Keys(list)) {
				ids = append(ids, targetKey(id, name))
			}
		} else {
			ids = append(ids, id)
		}
	}
	card.Devices = m.offeredDevices(card.Selection.Root)
	m.mu.Unlock()
	if len(card.Devices) < len(ids) || !anyReadyRemote(p.Status()) || len(ids) == 1 && card.Devices[0].Available != 2 {
		t.Fatal("device", card.Devices)
	}
	q := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: "main", Integration: card.Selection.Integration, MaxParallelWorkers: 2, WorkerBackend: "remote", Devices: ids, DeviceChoices: deviceChoices(card.Devices), SubtaskMergeMode: collaboration.SubtaskMergeLeadReview}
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
	return controlledRemoteScope(t, card, limit, false)
}
func controlledRemoteScope(t *testing.T, card collaborationStartup, limit int, members bool, names ...string) *server.Proxy {
	t.Helper()
	scope := link.Scope{Execution: true, Account: card.SourceAuthor.ID, Space: "space", PerCollaboration: true, Members: members}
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
	if names == nil {
		connectControlled(t, ts, p, key, scope, limit)
	} else {
		t.Cleanup(connectNamed(t, ts, p, key, scope, limit, nil, names...))
	}
	return p
}
func connectControlled(t *testing.T, ts *httptest.Server, p *server.Proxy, key string, scope link.Scope, limit int) func() {
	t.Helper()
	return connectControlledExecutor(t, ts, p, key, rand.Text(), scope, limit, func(context.Context, link.Job, link.Send) (agent.TurnResult, error) { return agent.TurnResult{}, nil })
}

func codexTextReport() link.Report {
	return link.Report{
		Agent: "codex", Version: "0.179.0", Model: codex.Model,
		Capabilities: link.MemberCapabilities{PageRecovery: true, RunningInput: true, PrivateNotifications: true},
	}
}

func codexMaterialReport() link.Report {
	r := codexTextReport()
	r.Version, r.Effort = "0.180.0", codex.DefaultEffort
	r.Capabilities.Materials, r.Capabilities.UnifiedDM, r.Images = true, true, true
	return r
}

func connectControlledExecutor(t *testing.T, ts *httptest.Server, p *server.Proxy, key, session string, scope link.Scope, limit int, execute link.Executor) func() {
	t.Helper()
	return connectReportedExecutor(t, ts, p, key, session, scope, limit, execute, codexTextReport())
}
func connectNamed(t *testing.T, ts *httptest.Server, p *server.Proxy, key string, scope link.Scope, limit int, execute link.Executor, names ...string) func() {
	t.Helper()
	report := codexTextReport()
	report.Effort = codex.DefaultEffort
	return connectReportedExecutor(t, ts, p, key, rand.Text(), scope, limit, execute, report, names...)
}
func connectReportedExecutor(t *testing.T, ts *httptest.Server, p *server.Proxy, key, session string, scope link.Scope, limit int, execute link.Executor, report link.Report, names ...string) func() {
	t.Helper()
	if !scope.Members && !scope.PerCollaboration {
		report.Capabilities = link.MemberCapabilities{}
	}
	var reports map[string]link.Report
	if names != nil {
		reports = make(map[string]link.Report, len(names))
		for _, name := range names {
			reports[name] = report
		}
	}
	return connectInventoryExecutor(t, ts, p, key, session, scope, limit, execute, report, reports)
}
func connectInventoryExecutor(t *testing.T, ts *httptest.Server, p *server.Proxy, key, session string, scope link.Scope, limit int, execute link.Executor, report link.Report, reports map[string]link.Report) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	c := link.Connector{Client: ts.Client(), Origin: ts.URL, Key: key, Session: session, Hello: link.Hello{Protocol: link.Protocol, MaxWorkers: limit, Scope: scope, OS: "darwin", Arch: "arm64", Capability: link.Execute, Adapter: "codex/v1", Host: "owner@mac"}, Probe: func(context.Context, link.State) link.Report { return report }}
	if scope.Members || scope.PerCollaboration {
		c.Hello.MemberTools = link.MemberTools
		c.Materials = true
		c.WorkRecovery, c.ManagedCodex, c.Isolation = true, true, true
		c.MemberInbox, c.MemberSelection, c.SelectionRecovery = true, true, true
		// Production offers all supported protocols on the connection.
		c.RunningInput, c.CodexRecovery = true, true
		c.ClaudeSend, c.NotificationSend = true, true
		c.MemberSend, c.MemberRead, c.MemberRecovery, c.MemberResume = true, true, true, true
	}
	c.Execute = execute
	if reports != nil {
		c.Runtimes = map[string]link.Runtime{}
		for name, report := range reports {
			c.Runtimes[name] = link.Runtime{Backend: report.Agent, Probe: func(context.Context, link.State) link.Report { return report }, Execute: execute}
		}
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = c.Run(ctx) }()
	deadline := time.Now().Add(4 * time.Second)
	for {
		s := p.Status()
		if reports != nil && maps.Equal(s.Runtimes, reports) {
			break
		}
		if reports == nil && s.Capacity > 0 && s.Report != nil && *s.Report == report {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("device offline")
		}
		time.Sleep(time.Millisecond)
	}
	return func() { cancel(); <-done }
}

func TestRemoteLastSlotAcrossRooms(t *testing.T) {
	parallelFixtureTest(t)
	m, in, card := startupPolicyFixture(t, enableParallelWorkerFixture)
	p := controlledRemoteScope(t, card, 2, true, "author", "personal")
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
		if e = m.reserveCollaborationMember(collaborationMemberRequest{Caller: in.Caller, Task: task, OperationID: rand.Text(), Preset: collaborationWorkerID}, "prepare", c, &j); e != nil {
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
	member := MemberIdentity{RoomIdentity: in.Source, AgentID: "assistant", MembershipID: rand.Text()}
	if devices := m.approvedDevices(config.Collaboration); len(devices) != 2 || remoteLimit(devices) != 2 || devices[0].Available != 1 || devices[1].Available != 1 {
		t.Fatal("duplicated device capacity", devices)
	}
	runner := memberRunner(device, p.Status().Hello.Host).withRuntime("personal")
	backend := dshBackend{isDirect: true, runner: runner, profile: dshProfile{remote: m.remoteMemberFactory(runner, member, reportedChoice(p.Status().ForRuntime(runner.Runtime)))}}
	release, err := backend.reserveTurn(member)
	if err != nil {
		t.Fatal("last slot", err)
	}
	if err = reserve(other, "5"); !errors.Is(err, errRemoteFull) {
		t.Fatal("assignment displaced reserved member", err)
	}
	release()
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
	if _, err = backend.reserveTurn(member); !errors.Is(err, errRemoteFull) {
		t.Fatal("member displaced assignment", err)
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
	if last.Device != device || last.Runtime != "personal" || !m.remoteFactoryFor(config.Collaboration, last.targetKey()).ready() {
		t.Fatal("assignment lost runtime")
	}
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

func TestRemoteWaitSummary(t *testing.T) {
	offline := remoteDevice{Reason: "设备离线"}
	full := remoteDevice{Reason: "名额已满"}
	for _, tt := range []struct {
		devices []remoteDevice
		want    string
	}{
		{nil, "等待发起人核对设备授权"},
		{[]remoteDevice{offline, offline}, "Worker 设备离线，等待重新连接"},
		{[]remoteDevice{full}, "等待空闲 Worker"},
		{[]remoteDevice{offline, full}, "等待 Worker 就绪"},
		{[]remoteDevice{{Reason: "预检未通过"}}, "等待 Worker 就绪"},
	} {
		if got := remoteWaitSummary(tt.devices); got != tt.want {
			t.Errorf("%v: got %q, want %q", tt.devices, got, tt.want)
		}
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
	parallelFixtureTest(t)
	m, in, card := startupPolicyFixture(t, enableParallelWorkerFixture)
	scope := link.Scope{Execution: true, Account: card.SourceAuthor.ID, Space: "space", Repository: remoteRepo(card.Selection.Root)}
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
		ts := httptest.NewTLSServer(http.HandlerFunc(router.serveDevice))
		t.Cleanup(ts.Close)
		m.mu.Lock()
		m.config.access = access
		m.workers = workers
		m.mu.Unlock()
		return workers.devices, ts
	}
	workers, ts := open(strings.Join(ids, ","))
	stopA := connectControlled(t, ts, workers[a], keys[a], scope, 1)
	stopB := connectControlled(t, ts, workers[b], keys[b], scope, 2)
	stopC := connectControlled(t, ts, workers[unselected], keys[unselected], scope, 4)
	dm := roomManager{config: serviceConfig{access: m.config.access, unifiedInputs: true}, workers: m.workers, defaultRuntime: m.defaultRuntime}
	if _, _, err := dm.selectMemberDevice(b, "", roomSelection{}); err == nil || !strings.Contains(err.Error(), "仅限指定仓库") {
		t.Fatal("expected repository restriction on private conversation", err)
	}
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
		runner := r.Member.Runner
		profile := active.dshProfiles[runner.Profile]
		backend := dshBackend{runner: runner, profile: profile, managedAssignment: r.ID}
		binding := backend.runtimeBinding()
		if runner.Device != "" || binding.device != r.Device || binding.host != config.Collaboration.deviceHosts()[r.Device] ||
			binding.backend != "codex" || binding.model != codex.Model || binding.tools != toolsCollaboration || binding.input != inputRoomPage {
			t.Fatal("assignment lost its frozen target or tools", binding)
		}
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

// Both Spaces use the same repository and HTTPS listener. Keep both sessions
// live so a wrong-device request is tested with valid credentials.
func TestPrivateRemoteCollaboration(t *testing.T) {
	t.Setenv("TEAMX_INTERNAL_WORKER", "codex")
	router, _ := newWorkerRouter(nil)
	ts := httptest.NewTLSServer(http.HandlerFunc(router.serveDevice))
	t.Cleanup(ts.Close)
	type participant struct {
		m                *roomManager
		in               collaborationCreateRequest
		card             collaborationStartup
		key, session, id string
		jobs             chan link.Job
	}
	var users [2]participant
	for i, name := range []string{"alice", "bob"} {
		m, in, _ := collaborationMembersFixture(t)
		m.defaultRuntime = m.teams["software-development"].Runtime
		m.teams = map[string]teamDefinition{}
		in.Caller.ID = name
		in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
		in.DeliveryMode, in.ConfirmStart = "code", true
		m.mu.Lock()
		svc, _ := m.runtimeServiceLocked(in.Source)
		m.mu.Unlock()
		res := managerHTTP(m, "/v1/send", apiRequest{ServiceInfo: svc.info, Caller: in.Caller, ClientMessageID: name, Text: "private " + name})
		if res.Code != 200 {
			t.Fatal(res.Body.String())
		}
		state, err := svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		in.SourceSeq = state.LatestSeq
		enableParallelWorkerFixture(t, m)
		scope := link.Scope{Account: name, Space: name + "-space", Repository: remoteRepo(in.Root), Execution: true}
		access := workerTestAccess(t.TempDir(), scope)
		access.login = &externalLogin{}
		w, err := router.attach(access, access.identity.Space.Roots.Data)
		if err != nil {
			t.Fatal(err)
		}
		m.mu.Lock()
		m.config.access, m.workers = access, w
		m.mu.Unlock()
		v, err := m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &in.collaborationSelection}, "startup")
		if err != nil {
			t.Fatal(err)
		}
		u := &users[i]
		*u = participant{m: m, in: in, card: v.(collaborationStartup), key: rand.Text(), session: rand.Text(), jobs: make(chan link.Job, 1)}
		u.id = link.Fingerprint(u.key)
		if err = w.grant(access.subject(), u.id, scope); err != nil {
			t.Fatal(err)
		}
		connectControlledExecutor(t, ts, w.get(u.id), u.key, u.session, scope, 2, func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
			u.jobs <- j
			if j.Call == "before-input" {
				return agent.TurnResult{}, link.ErrSnapshotDownload
			}
			peer := users[1-i]
			for _, kind := range []string{"claim", "source", "page", "activity"} {
				body, _ := json.Marshal(link.Event{Kind: kind, ID: rand.Text(), Operation: j.ID})
				req, _ := http.NewRequestWithContext(ctx, "POST", ts.URL+link.Prefix+"operation", bytes.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+peer.key)
				req.Header.Set("X-Worker-Session", peer.session)
				res, err := ts.Client().Do(req)
				if err != nil {
					return agent.TurnResult{}, err
				}
				res.Body.Close()
				if res.StatusCode != 409 {
					t.Errorf("foreign %s: %d", kind, res.StatusCode)
				}
			}
			stage := t.TempDir()
			_, err := send(ctx, link.Event{Kind: "source", Receive: func(r io.Reader) error {
				_, err := link.ReceiveArchive(r, stage, j.SourceDigest)
				return err
			}})
			data, _ := os.ReadFile(filepath.Join(stage, "private"))
			if err != nil || j.Instructions != "task "+name || string(data) != name {
				t.Errorf("wrong task/source for %s: %v", name, err)
			}
			if err == nil && j.Call != "" {
				early, e := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: "task"})
				if e == nil && early.Failure == "" {
					t.Error("accepted proof before page request")
				}
				v, e := send(ctx, link.Event{Kind: "page", Call: j.Call})
				if e != nil || v.Page == nil || v.Page.Body != "task" {
					return agent.TurnResult{}, ErrIdentity
				}
				duplicate, e := send(ctx, link.Event{Kind: "page", Call: j.Call})
				if e == nil && duplicate.Failure == "" {
					t.Error("second event read original page again")
				}
				if j.Call == "no-proof" {
					return agent.TurnResult{}, link.ErrSnapshotDownload
				}
				_, err = send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: v.Page.Body})
			}
			if err != nil {
				return agent.TurnResult{}, err
			}
			if !j.ToolTiming {
				t.Error("missing timing negotiation")
			}
			summary := agent.TurnResult{Events: []agent.ActivityEvent{{Seq: 1, Kind: "tool", Tool: &agent.ToolUpdate{Title: "go test", Status: "in_progress"}}}}
			if _, err = send(ctx, link.Event{Kind: "activity", Result: summary}); err != nil {
				return agent.TurnResult{}, err
			}
			summary.Events[0].Tool.Status = "completed"
			summary.Text = "finished"
			return summary, nil
		})
	}
	for i, u := range users {
		m, in, card := u.m, u.in, u.card
		peer := users[1-i]
		q := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", WorkerBackend: "remote", Device: peer.id, SubtaskMergeMode: collaboration.SubtaskMergeLeadReview}
		if _, err := m.controlCollaborationStartup(t.Context(), q, "startup-confirm"); !errors.Is(err, ErrIdentity) {
			t.Fatal("foreign selection", err)
		}
		q.Caller = peer.in.Caller
		q.Device = u.id
		if _, err := m.controlCollaborationStartup(t.Context(), q, "startup-confirm"); !errors.Is(err, ErrIdentity) {
			t.Fatal("foreign caller", err)
		}
		c := launchRemotePair(t, m, in, card, m.workers.get(u.id))
		x := c.Collaboration
		if x.Definition.CodePolicy.Authorization.HumanID != in.Caller.ID || x.Definition.CodePolicy.Bindings.Repository.Access.SpaceID != m.config.access.space.SpaceID || peer.m.remoteFactoryFor(x, u.id) != nil || m.offersCodex() {
			t.Fatal("wrong execution authority")
		}
		wrong := *x
		policy := *x.Definition.CodePolicy
		wrong.Definition.CodePolicy = &policy
		policy.Bindings.Repository.Access.SpaceID = peer.m.config.access.space.SpaceID
		if m.remoteFactoryFor(&wrong, u.id) != nil {
			t.Fatal("different Space restored")
		}
		policy.Bindings.Repository.Access.SpaceID = ""
		if m.remoteFactoryFor(&wrong, u.id) != nil {
			t.Fatal("unbound hosted recovery")
		}
		j, err := m.loadCollaborationJournal(c.RoomIdentity)
		if err != nil {
			t.Fatal(err)
		}
		member := collaborationMemberRequest{RoomIdentity: c.RoomIdentity, Caller: in.Caller, ServiceEpoch: m.epoch, OperationID: rand.Text(), ExpectedRevision: j.Revision, Task: x.Definition.Integration, Preset: collaborationWorkerID}
		member.Task.NativeID = "3"
		if _, err = m.changeCollaborationMember(member, "prepare"); err != nil {
			t.Fatal(err)
		}
		j, err = m.loadCollaborationJournal(c.RoomIdentity)
		if err != nil || len(j.Assignments) != 1 {
			t.Fatal(err)
		}
		a := j.Assignments[0]
		view, err := m.collaborationHumanProjection(collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: c.RoomIdentity, ServiceEpoch: m.epoch, Caller: peer.in.Caller}}, collaborationView{}, nil)
		if err != nil || len(view.AssignmentDevices) > 0 || strings.Contains(view.CodexHost, "@") {
			t.Fatal("shared device disclosure", err)
		}
		dir := t.TempDir()
		if err = os.WriteFile(filepath.Join(dir, "private"), []byte(in.Caller.ID), 0600); err != nil {
			t.Fatal(err)
		}
		facts := &dispatchTestSource{root: x.Definition.Root}
		facts.setCodeTasks(x.Definition)
		runner, _ := submissionRunner(t, m, x.Definition, a.Assignment, facts, x.Definition.InitialExecutionVersion(), dir)
		t.Cleanup(func() { _ = runner.Close(context.Background()) })
		if err = runner.Begin(t.Context()); err != nil {
			t.Fatal("begin", err)
		}
		active, err := m.workspaceActivationConfig(c.RoomIdentity, "", runner)
		if err != nil {
			t.Fatal(err)
		}
		f := active.dshProfiles[a.Member.Runner.Profile].remote
		if a.Device != u.id || f == nil || !f.ready() {
			t.Fatal("wrong restored assignment")
		}
		f.worker = func(id MemberIdentity) *collaboration.Runner {
			if id != a.Worker {
				return nil
			}
			return runner
		}
		binding := agent.ExecutionBinding{UserID: in.Caller.ID, SpaceID: x.Definition.CodePolicy.Bindings.Repository.Access.SpaceID, MemberIdentity: a.Worker, Generation: rand.Text()}
		launch := agent.Launch{ExecutionBinding: binding, TurnTimeout: 15 * time.Minute, StateDir: filepath.Join(t.TempDir(), binding.Generation), Workspace: dir, Instructions: "task " + in.Caller.ID, ExecutionToken: rand.Text(), ToolEnv: map[string]string{"TEAMX_ASSIGNMENT_ID": a.ID}}
		var job link.Job
		for _, resume := range []bool{false, true} {
			var reader agent.ActivityReader
			var observed atomic.Bool
			launch.ObserveActivity = func() {
				if r, ok := reader.Activity(); ok && r.ActivitySummary && len(r.Events) == 1 && r.Events[0].Tool.Status == "in_progress" {
					observed.Store(true)
				}
			}
			component, err := f.Open(t.Context(), launch, resume)
			if err != nil {
				t.Fatal("open", err)
			}
			reader = component.(agent.ActivityReader)
			// Both fresh input and the next unread message require a proven Room page.
			backend := component.(agent.PageComponent)
			page := &agent.RoomPage{
				Call: rand.Text(),
				Read: func(context.Context) (agent.PageContent, error) {
					return agent.PageContent{Body: "task"}, nil
				},
			}
			page.Confirm = func(ctx context.Context, call, body string) error {
				if call != page.Call || body != "task" || call == "no-proof" {
					t.Error("unexpected input proof")
					return ErrIdentity
				}
				deadline, ok := ctx.Deadline()
				if left := time.Until(deadline); !ok || left < time.Hour || left > time.Hour+time.Minute {
					t.Errorf("remote deadline must cover one hour plus settlement, got %v", left)
				}
				return nil
			}
			if resume {
				failed := &agent.RoomPage{Call: "before-input", Read: func(context.Context) (agent.PageContent, error) {
					t.Error("snapshot failure read the Room page")
					return agent.PageContent{}, ErrIdentity
				}}
				_, err = backend.RunPage(t.Context(), nil, failed)
				previous := <-u.jobs
				if (dshBackend{}).workEndKind(dshFailure(err)) != "input_not_sent" || !f.proxy.Status().Completed(previous.ID, a.ID) {
					t.Fatal("unsettled or unsafe retry", err)
				}
				if i == 0 {
					// Identical device diagnostics cannot turn a missing proof into non-delivery.
					page.Call = "no-proof"
				}
				_, err = backend.RunPage(t.Context(), nil, page)
				if i == 0 {
					if err == nil || (dshBackend{}).workEndKind(dshFailure(err)) != "" {
						t.Fatal("missing proof admitted continuation", err)
					}
					err = nil
				}
			} else {
				var result agent.TurnResult
				result, err = backend.RunPage(t.Context(), nil, page)
				if _, live := reader.Activity(); err != nil || live || !observed.Load() || !result.ActivitySummary || result.Text != "finished" || len(result.Events) != 1 || result.Events[0].Tool.Status != "completed" {
					t.Fatal("remote activity", err, result)
				}
			}
			if err != nil {
				t.Fatal("turn", err)
			}
			job = <-u.jobs
			if job.Binding != binding || job.Assignment != a.ID || !f.proxy.Status().Completed(job.ID, a.ID) {
				t.Fatal("completion")
			}
			if err = component.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		launch.ExecutionBinding.SpaceID = peer.m.config.access.space.SpaceID
		if _, err = f.Open(t.Context(), launch, true); !errors.Is(err, ErrIdentity) {
			t.Fatal("foreign resume", err)
		}
		if err = runner.Stop(t.Context(), rand.Text()); err != nil {
			t.Fatal("stop", err)
		}
		retire := collaborationMemberRequest{RoomIdentity: c.RoomIdentity, Caller: in.Caller, ServiceEpoch: m.epoch, OperationID: rand.Text(), ExpectedRevision: j.Revision, AssignmentID: a.ID}
		if _, err = m.changeCollaborationMember(retire, "retire"); err != nil || m.remoteAvailable(u.id, 2) != 2 || f.proxy.Status().Completed(job.ID, a.ID) {
			t.Fatal("archive", err)
		}
	}
}

func TestRemoteSettledPauseSharesSlotAcrossRooms(t *testing.T) {
	m := activationTestManager(t)
	var card collaborationStartup
	card.SourceAuthor.ID = "owner"
	p := controlledRemoteScope(t, card, 1, false, "work", "personal")
	device := p.Status().Device
	m.workers = &spaceWorkers{devices: map[string]*remoteWorker{device: p}}
	prepare := func(n string) collaboration.Execution {
		id := RoomIdentity{RoomID: rand.Text(), RoomInstance: rand.Text()}
		a := collaboration.Assignment{ID: rand.Text(), Worker: MemberIdentity{RoomIdentity: id, AgentID: rand.Text(), MembershipID: rand.Text()}, Task: taskapi.TaskRef{NativeID: n}, Phase: "prepared"}
		m.index.Rooms = append(m.index.Rooms, roomIndexEntry{roomSummary: roomSummary{RoomIdentity: id, Status: "ready"}, Selection: roomSelection{Collaboration: true}})
		if err := m.saveCollaborationJournal(collaborationJournal{RoomIdentity: id, ID: rand.Text(), Version: collaborationJournalVersion, Revision: 1, Assignments: []collaborationMemberRecord{{Assignment: a, Device: device, Runtime: "work"}}}); err != nil {
			t.Fatal(err)
		}
		return collaboration.Execution{Assignment: a, Version: 1, Revision: 1, StartID: rand.Text(), Initiator: "owner", Phase: "paused", Paused: true}
	}
	save := func(e collaboration.Execution) {
		if err := m.saveCollaborationExecution(e.Assignment.Worker.RoomIdentity, e); err != nil {
			t.Fatal(err)
		}
	}
	a := prepare("300")
	save(a)
	if m.remoteAvailable(device, 1) != 0 {
		t.Fatal("unsettled pause released slot")
	}
	a.LocalSettled = true
	save(a)
	tasks := map[string][]string{}
	used := m.remoteOccupancy(tasks)
	if used == nil || used[device] != 0 || len(tasks[device]) != 1 || !strings.Contains(tasks[device][0], a.Assignment.ID) {
		t.Fatal("settled pause must release capacity but retain revocation impact", used, tasks)
	}
	b := prepare("301")
	resume := func(e collaboration.Execution, assignment string) (func(), error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.reserveRemoteResumeLocked(e.Assignment.Worker.RoomIdentity, assignment, nil)
	}
	if _, err := resume(a, a.Assignment.ID); !errors.Is(err, errRemoteFull) {
		t.Fatal("resume displaced peer reservation", err)
	}
	id := a.Assignment.Worker.RoomIdentity
	if err := m.saveCollaborationControl(collaborationControl{RoomIdentity: id, Version: 1, Revision: 1, Paused: true, DispatchPaused: true}); err != nil {
		t.Fatal(err)
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: id, ServiceEpoch: m.epoch}, Caller: humanCaller, Action: "continue", OperationID: rand.Text(), ExpectedRevision: 1}
	checkRejected := func(want error) {
		t.Helper()
		if _, err := m.controlCollaboration(req); !errors.Is(err, want) {
			t.Errorf("global continue: got %v, want %v", err, want)
		}
		if v, err := m.loadCollaborationControl(id); err != nil || !v.Paused || !v.DispatchPaused || v.Pending != "" || v.Revision != 1 || len(v.Receipts) != 0 {
			t.Fatal("failed admission changed the pause", v, err)
		}
	}
	checkRejected(errRemoteFull)
	workers := m.workers
	m.workers = nil
	checkRejected(errRemoteOffline)
	m.workers = workers
	b.LocalSettled = true
	save(b)
	// A single worker would now fit. Continuing two on this device must
	// leave both paused, without even a partial transient reservation.
	j, err := m.loadCollaborationJournal(id)
	if err != nil {
		t.Fatal(err)
	}
	peer := a
	peer.Assignment.ID, peer.Assignment.Task.NativeID = rand.Text(), "302"
	peer.Assignment.Worker.AgentID, peer.Assignment.Worker.MembershipID = rand.Text(), rand.Text()
	j.Assignments = append(j.Assignments, collaborationMemberRecord{Assignment: peer.Assignment, Device: device, Runtime: "personal"})
	j.Revision++
	if err := m.saveCollaborationJournal(j); err != nil {
		t.Fatal(err)
	}
	save(peer)
	checkRejected(errRemoteFull)
	j.Assignments[1].Runtime = "removed"
	j.Revision++
	if err := m.saveCollaborationJournal(j); err != nil {
		t.Fatal(err)
	}
	checkRejected(errRemoteOffline)
	if len(m.remoteResuming) != 0 {
		t.Fatal("partial batch after losing a runtime")
	}
	if m.remoteAvailable(device, 1) != 1 {
		t.Fatal("batch retained partial reservation")
	}
	release, err := resume(a, a.Assignment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resume(b, ""); !errors.Is(err, errRemoteFull) || m.remoteAvailable(device, 1) != 0 {
		t.Fatal("concurrent resume overbooked device", err)
	}
	release() // Failed before the execution changed.
	release, err = resume(b, "")
	if err != nil {
		t.Fatal(err)
	}
	b.Paused, b.LocalSettled, b.Phase = false, false, "running"
	save(b)
	release()
	if got := m.remoteUsage()[device]; got != 1 {
		t.Fatal("running assignment lost its slot", got)
	}
}
