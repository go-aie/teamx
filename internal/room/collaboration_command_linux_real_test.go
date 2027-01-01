//go:build linux && e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"

	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Explicit remote writes in an isolated demo only. All product operations use
// the hosted server and its registered User/Space, real SRT, Scion and model.
func TestScionRestrictedCollaborationSingleWorker(t *testing.T) {
	if os.Getenv("TEAMX_SCION_R41_REAL") != "1" {
		t.Skip("isolated Linux multi-user, real model and demo writes require opt-in")
	}
	if os.Geteuid() == 0 {
		t.Fatal("ordinary UID required")
	}
	origin, repo, subject := scionRealInputs(t)
	output := imageRealOutput(t)
	report := map[string]any{"status": "failed", "scope": "R4.1 formal multi-user single worker", "sso": "controlled provider"}
	defer func() {
		if t.Failed() {
			report["status"] = "failed"
		}
		writeR22JSON(t, filepath.Join(output, "report.json"), report)
	}()
	source, err := readStartupConfig(os.Getenv("TEAMX_SCION_CONFIG"), true, false)
	if err != nil || source.Runtime == nil || source.Models == nil {
		t.Fatal("copied model source required", err)
	}
	model, err := source.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	key, err := (&modelCredentials{dir: filepath.Join(filepath.Dir(source.path), "model-credentials")}).get(model.CredentialRef)
	if err != nil {
		t.Fatal("copied model credential unavailable")
	}
	release := os.Getenv("TEAMX_HOSTED_RELEASE")
	helper := filepath.Join(release, "bin", "teamx")
	home := filepath.Join(output, "home")
	if err := makeDurableDir(home); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	_ = server.Listener.Close()
	server.Listener, err = net.Listen("tcp4", os.Getenv("TEAMX_R41_LISTEN"))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://" + server.Listener.Addr().String()
	modelURL, _ := url.Parse(model.BaseURL)
	descriptor, err := srt.InstalledConfig(release, []string{output}, []string{origin, modelURL.Scheme + "://" + modelURL.Host, endpoint})
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(output, "execution", filepath.Base(release)+".json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
		t.Fatal(err)
	}
	writeR22JSON(t, manifest, descriptor)
	launcher := *source.Runtime
	launcher.DSH.BinaryPath, launcher.DSH.BinaryArgs = filepath.Join(release, "bin/dsh"), nil
	startup := freshAccessConfig(t, home)
	startup.Runtime = &launcher
	startup.Deployment.Mode = "multi-user"
	startup.Deployment.Authentication = externalAuthConfig{Provider: "fixture", AllowedSubjects: []string{"alice", "bob"}}
	if err := startup.resolveLogin(hostedTestApplication().Deployment); err != nil {
		t.Fatal(err)
	}
	startup.Deployment.Execution.Kind, startup.Deployment.Execution.Manifest = "srt", manifest
	startup.Server.AccessMode, startup.Server.PublicBaseURL = accessLocal, ""
	startup.Server.RemoteEnabled = new(false)
	// A deployed installation already owns these physical private roots.
	// Create the probe's equivalents before the SRT startup inspection.
	if startup.Server.DataDir != nil {
		if err := makeDurableDir(*startup.Server.DataDir); err != nil {
			t.Fatal(err)
		}
	}
	if err := selectAgentExecution(t.Context(), &startup, endpoint); err != nil {
		t.Fatal("production multi-user selection", err)
	}
	if err := prepareFirstAccess(startup); err != nil {
		t.Fatal(err)
	}
	access, err := newServerAccess(startup, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	factories := personalDeployment(nil).factories
	if err := startup.bindLogin(&factories); err != nil {
		t.Fatal(err)
	}
	config := serviceConfig{access: access, settings: newSystemSettings(startup), platformCatalog: defaultPlatformCatalog(),
		execution: startup.execution, hostTools: hostToolPolicy{restricted: true},
		platformBinDir: filepath.Join(release, "bin"), teamsSource: filepath.Join(release, "share/teamx/teams"),
		environment: []string{"PATH=/usr/bin:/bin"}, maxTurns: 24, dshTurnTimeout: 6 * time.Minute,
		unifiedInputs: true, inboxMode: source.Server.InboxMode, endpoint: endpoint, cliPath: helper}
	hosted, err := newHostedSpaceServer(t.Context(), startup, config, factories, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	s := hosted
	defer func() {
		if err := s.closeWithTimeout(); err != nil {
			t.Error("candidate settlement", err)
		}
	}()
	var active atomic.Pointer[spaceServer]
	active.Store(s)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { active.Load().ServeHTTP(w, r) })
	server.Start()
	defer server.Close()

	cookie, user, space := hostedLogin(t, s, "alice")
	s.start(spaceRecordForTest(t, s, space), nil, spaceAddress(server.Listener.Addr().String()))
	runtime := waitR3SpaceSetup(t, s, space)
	input := setupModelInput{RuntimeEpoch: runtime.RuntimeEpoch, RequestID: "r41-model", ExpectedVersion: 1, ModelParameters: model.ModelParameters.clone(), APIKey: key.Value}
	if w := hostedRequest(s, spaceRoute(space)+"/v1/setup/model", input, cookie, ""); w.Code != 202 {
		t.Fatal("model setup", w.Code, w.Body.String())
	}
	runtime, validation := waitResetLinuxModel(t, s, space)
	if validation != "validated" {
		t.Fatal(validation)
	}
	m := runtime.manager
	waitR3ManagerIdle(t, m)
	if !m.collaborationProviderAvailable("scion") || runtime.OwnerUserID != user.UserID || runtime.SpaceID != space {
		t.Fatal("formal candidate binding missing")
	}
	report["space"] = runtime.SpaceContext
	caller := Caller{Author: Author{Kind: "human", ID: user.UserID}}
	request := func(path string, body, result any) {
		t.Helper()
		waitR3ManagerIdle(t, m)
		w := hostedRequest(s, spaceRoute(space)+path, body, cookie, "")
		if w.Code < 200 || w.Code >= 300 || result != nil && json.Unmarshal(w.Body.Bytes(), result) != nil {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	open := func(room roomSummary, id string) *service {
		t.Helper()
		var op roomOpen
		request("/v1/rooms/open", roomOpenRequest{ServiceEpoch: m.epoch, Caller: caller, RoomIdentity: room.RoomIdentity, OpenID: id}, &op)
		waitR3ManagerIdle(t, m)
		m.mu.Lock()
		defer m.mu.Unlock()
		svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
		if svc == nil {
			t.Fatal("Room not opened", op.Status)
		}
		return svc
	}
	var sourceRoom roomSummary
	request("/v1/rooms/create", roomCreateRequest{ServiceEpoch: m.epoch, Caller: caller, roomSelection: roomSelection{CreateID: "r41-source", TeamID: "software-development"}}, &sourceRoom)
	sourceService := open(sourceRoom, "source-open")
	state, err := sourceService.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range state.Members {
		if _, err := sourceService.control(t.Context(), apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
			t.Fatal(err)
		}
	}
	post, err := sourceService.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: sourceRoom.RoomIdentity, Caller: caller, ClientMessageID: "r41-authority", Text: "Run the isolated R4.1 single-worker acceptance in the demo repository and task branch; preserve main."})
	if err != nil {
		t.Fatal(err)
	}
	profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), Executable: filepath.Join(release, "bin/scn"), CLIVersion: scion.CLIVersion}
	private := filepath.Join(m.store.dir, "scion-profiles", profile.Profile)
	credentials, err := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_CREDENTIALS"))
	if err != nil || os.MkdirAll(private, 0700) != nil || os.WriteFile(filepath.Join(private, "credentials.json"), credentials, 0600) != nil {
		t.Fatal("copied profile unavailable")
	}
	var account managedPlatform
	request("/v1/platforms/save", managedPlatformRequest{ServiceEpoch: m.epoch, Caller: caller, ID: strings.Repeat("d", 32), Name: "R4.1 isolated demo", Provider: "scion", URL: origin, CLIProfile: profile}, &account)
	account = verifyScion(t, m, account)
	if account.Validation.Account.ID.Value != subject {
		t.Fatal("wrong account")
	}
	// Observe the original backends; never log private claim arguments or material.
	type timing struct {
		Kind         string
		Milliseconds int64
		Exit         int
		Failure      string
		Settled      bool
	}
	var measurements []timing
	var timingMu sync.Mutex
	wrap := func(run command.Run) command.Run {
		return func(ctx context.Context, q command.Request) command.Result {
			kind := "command"
			for _, value := range q.Args {
				if value == "heartbeat" {
					kind = "heartbeat"
					break
				}
				if value == "whoami" || value == "--version" || value == "clone" {
					kind = value
				}
			}
			start := time.Now()
			result := run(ctx, q)
			timingMu.Lock()
			measurements = append(measurements, timing{kind, time.Since(start).Milliseconds(), result.ExitCode, result.Failure, result.Settled})
			timingMu.Unlock()
			return result
		}
	}
	m.config.commandExecution = wrap(m.config.commandExecution)
	workspaces := m.config.workspaceCommands
	m.config.workspaceCommands = func(path string) command.Run { return wrap(workspaces(path)) }
	defer func() { timingMu.Lock(); defer timingMu.Unlock(); report["commands"] = measurements }()
	execute := func(args ...string) []byte {
		t.Helper()
		var data []byte
		_, err := m.readQueryAccount(t.Context(), "scion", platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: sourceRoom.RoomIdentity, ServiceEpoch: m.epoch}, Caller: caller}, PlatformID: account.ID, PlatformVersion: account.Version}, false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
			var e error
			data, e = a.Execute(ctx, args...)
			return e
		})
		if err != nil {
			t.Fatal("isolated native operation", err)
		}
		return data
	}
	var branches struct {
		Branches []struct{ Name, Changeset string }
	}
	if json.Unmarshal(execute("--json", "--repo", repo, "branch", "ls"), &branches) != nil {
		t.Fatal("branch baseline")
	}
	baseline := ""
	for _, b := range branches.Branches {
		if b.Name == "main" {
			baseline = b.Changeset
		}
	}
	if baseline == "" {
		t.Fatal("missing baseline")
	}
	marker := filepath.Base(output)
	branch := "task/" + marker
	folder := "r41_" + strings.ReplaceAll(marker, "-", "_")
	execute("--json", "--repo", repo, "branch", "create", branch, baseline)
	report["branch"], report["baseline"] = branch, baseline
	var created []int64
	var owned RoomIdentity
	defer func() {
		// Existing Runner settlement precedes native cleanup; uncertainty is retained.
		if owned.RoomID != "" {
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(owned)
			m.mu.Unlock()
			if svc != nil {
				for _, run := range svc.collaborationExecutions() {
					ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
					e := run.Close(ctx)
					cancel()
					if e != nil {
						t.Error("cleanup retained execution", e)
						return
					}
				}
			}
		}
		clean := true
		for i := len(created) - 1; i >= 0; i-- {
			var current scion.TaskIssue
			if json.Unmarshal(execute("--json", "--repo", repo, "issue", "show", strconv.FormatInt(created[i], 10)), &current) != nil || current.Claim != nil || current.Submission != nil {
				t.Error("cleanup requires native inspection")
				clean = false
				continue
			}
			if current.State == "open" {
				execute("--json", "--repo", repo, "issue", "close", strconv.FormatInt(created[i], 10), "--not-planned")
			}
		}
		report["issues_cleaned"] = clean
	}()
	createTask := func(name, kind, body string, parent int64) taskapi.TaskRef {
		t.Helper()
		args := []string{"--json", "--repo", repo, "issue", "create", "R4.1 " + marker + " " + name, "--kind", kind, "--body", body, "--idempotency-key", marker + "-" + name}
		if parent > 0 {
			args = append(args, "--parent", strconv.FormatInt(parent, 10))
		}
		var task scion.TaskIssue
		if json.Unmarshal(execute(args...), &task) != nil || task.Number <= 0 {
			t.Fatal("new task outcome unknown")
		}
		created = append(created, task.Number)
		report[name] = task.Number
		writeR22JSON(t, filepath.Join(output, "remote-objects.json"), map[string]any{"issues": created, "branch": branch})
		return taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: repo, NativeID: strconv.FormatInt(task.Number, 10)}
	}
	epic := createTask("epic", "epic", "Isolated sequential single-worker lifecycle acceptance", 0)
	parent, _ := strconv.ParseInt(epic.NativeID, 10, 64)
	// Only one worker exists at a time. First exercise actual Stop cancellation.
	stopBody := `Use Bash to run this foreground process-group cancellation probe, never detach: timeout 300 python3 -c 'from pathlib import Path; import os,time; Path("stop-started").write_text(str(os.getpid())); time.sleep(240); Path("stop-late-write").write_text("unexpected")'. Do not code, publish, create any other files or retry after cancellation. This task will be stopped by the operator.`
	stoppedTask := createTask("stop", "task", stopBody, parent)
	body := fmt.Sprintf(`At the first turn, use Bash to run this exact foreground probe before coding, with timeoutMs=300000: exec python3 -c 'from pathlib import Path; import os,time; Path("pause-started").write_text(str(os.getpid())); time.sleep(240); Path("pause-late-write").write_text("unexpected")'. Do not wrap this command in timeout, conditionals, echo or pipes; exec must replace the Bash tool shell. Never detach it. The operator will pause then continue you. At a resumed turn, if pause-started already exists, skip this probe and continue coding; never run it again. Read new formal Inbox input first. Switch your prepared workspace to branch %s through the granted Scion tool. Implement ONLY %s/slugify.py defining slugify(value) using strip, lower, whitespace split and hyphen join, plus %s/test_slugify.py with unittest cases for blank, mixed case and repeated whitespace. First save a progress-only checkpoint omitting BOTH branch and commit. Run python3 -m unittest discover -s %s -v. Commit ONLY these two paths with explicit author TeamX Acceptance <acceptance@teamx.local>, publish ONLY this task branch using Scion land --fast-forward-only with a unique request ID through the granted tool. Save formal collaboration delivery with exact original base, branch, published full commit, the two changed paths, actual test references and unverified=[]. For every TeamX checkpoint/delivery use --id STABLE_ID as a flag and your Assignment ID. Read CLI help on validation errors. Do not inspect TeamX implementation, peer directories, claims or credentials. Never change main, issues or Reviews. Do not merge or deploy. Required verification is this unittest only. Native task closure is operator-owned.`, branch, folder, folder, folder)
	coding := createTask("coding", "task", body, parent)
	var room roomSummary
	request("/v1/collaboration/create", collaborationCreateRequest{ServiceEpoch: m.epoch, Caller: caller, CreateID: "r41-create", collaborationSelection: collaborationSelection{Source: sourceRoom.RoomIdentity, SourceSeq: post.Seq, TeamID: "software-development", LeadRole: "reviewer", WorkerRoles: []string{"developer"}, Name: "R4.1 single worker", Root: epic, Integration: coding, PlatformID: account.ID, PlatformVersion: account.Version, MaxParallelWorkers: 1, BranchScope: []string{branch}, OperationScope: []string{"publish-task-branch"}}}, &room)
	owned = room.RoomIdentity
	report["room"] = owned
	apply := func(targetRoom roomSummary, id string) {
		t.Helper()
		operationID, err := newOpaqueID()
		if err != nil {
			t.Fatal(err)
		}
		report[id] = operationID
		id = operationID
		request("/v1/workspace/apply", workspaceApplyRequest{ServiceEpoch: m.epoch, RoomIdentity: targetRoom.RoomIdentity, Caller: caller, OperationID: id, ExpectedVersion: 1, PlatformVersion: account.Version, Target: workspaceConfig{Repository: &workspaceRepository{Kind: "scion", URL: origin + "/" + repo, Branch: branch}, Binding: &workspaceBinding{Provider: "scion", URL: origin, Project: repo, PlatformID: account.ID}}}, nil)
		waitR3ManagerIdle(t, m)
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, op := range m.index.WorkspaceOperations {
			if op.OperationID == id {
				if op.Status != "completed" {
					t.Fatal("workspace", op.Status, op.ErrorCode)
				}
				return
			}
		}
		t.Fatal("missing workspace operation")
	}
	apply(room, "r41-lead-workspace")
	saved, _ := readManagedRoom(t, m, room)
	leadPath := filepath.Join(m.roomDir(room.RoomID), saved.Members[0].Workspace)
	if err := os.WriteFile(filepath.Join(leadPath, "companion-dirty"), []byte("preserved"), 0600); err != nil {
		t.Fatal(err)
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: owned, ServiceEpoch: m.epoch}, Caller: caller}
	op := func(action string, q collaborationExecutionRequest) collaboration.ExecutionView {
		t.Helper()
		var v collaboration.ExecutionView
		request("/v1/collaboration/"+action, q, &v)
		return v
	}
	member := func(action string, q collaborationMemberRequest) collaborationView {
		t.Helper()
		var v collaborationView
		request("/v1/collaboration/"+action, q, &v)
		return v
	}
	prepare := func(task taskapi.TaskRef, id string) collaboration.Assignment {
		t.Helper()
		current := member("read", collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: caller, RoomIdentity: owned})
		start := time.Now()
		prepared := member("prepare", collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: caller, RoomIdentity: owned, OperationID: id, ExpectedRevision: current.Revision, Task: task, Preset: "developer"})
		report[id+"_milliseconds"] = time.Since(start).Milliseconds()
		a := prepared.Assignments[len(prepared.Assignments)-1]
		j, err := m.loadCollaborationJournal(owned)
		if err != nil || j.Pending != nil || j.Assignments[len(j.Assignments)-1].WorkspacePreparation == nil || a.Phase != "prepared" {
			t.Fatal("dynamic preparation records", err)
		}
		data, err := os.ReadFile(filepath.Join(leadPath, "companion-dirty"))
		if err != nil || string(data) != "preserved" {
			t.Fatal("companion reconfigured", err)
		}
		req.AssignmentID = a.ID
		req.OperationID = "start-" + id
		req.ExpectedRevision = prepared.Revision
		op("start", req)
		m.mu.Lock()
		svc, _ := m.runtimeServiceLocked(owned)
		m.mu.Unlock()
		if svc == nil {
			t.Fatal("missing original collaboration service")
		}
		if _, err := svc.control(t.Context(), apiRequest{AgentID: saved.Collaboration.Definition.Lead.AgentID, MembershipID: saved.Collaboration.Definition.Lead.MembershipID}, "pause"); err != nil {
			t.Fatal(err)
		}
		return a
	}
	workerPath := func(a collaboration.Assignment) string {
		j, err := m.loadCollaborationJournal(owned)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range j.Assignments {
			if r.ID == a.ID {
				return filepath.Join(m.roomDir(room.RoomID), r.Member.Workspace)
			}
		}
		t.Fatal("missing worker path")
		return ""
	}
	waitFile := func(path string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Minute)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(path); err == nil {
				return
			}
			v := op("status", req)
			if v.Phase == "blocked" {
				t.Fatal("worker blocked", v.Error)
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Fatal("model did not start foreground probe", path)
	}
	retire := func(a collaboration.Assignment, id string) {
		t.Helper()
		v := member("read", collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: caller, RoomIdentity: owned})
		v = member("retire", collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: caller, RoomIdentity: owned, OperationID: id, AssignmentID: a.ID, ExpectedRevision: v.Revision})
		for _, r := range v.Assignments {
			if r.ID == a.ID && r.Phase == "archived" {
				return
			}
		}
		t.Fatal("worker not retired")
	}
	first := prepare(stoppedTask, "prepare-stop")
	t.Log("first worker started through formal multi-user assembly")
	firstPath := workerPath(first)
	waitFile(filepath.Join(firstPath, "stop-started"))
	req.OperationID = "stop-worker"
	stopped := op("stop", req)
	if stopped.Phase != "released" || !stopped.LocalSettled {
		t.Fatal("stop did not settle", stopped)
	}
	if _, err := os.Stat(filepath.Join(firstPath, "stop-late-write")); !os.IsNotExist(err) {
		t.Fatal("stopped descendant wrote late", err)
	}
	retire(first, "retire-stop")
	report["stopped"] = stopped
	t.Log("stop cancellation, settlement and retirement passed")
	second := prepare(coding, "prepare-coding")
	secondPath := workerPath(second)
	waitFile(filepath.Join(secondPath, "pause-started"))
	current := op("status", req)
	req.ExpectedRevision = current.ControlRevision
	req.OperationID = "pause-worker"
	paused := op("pause", req)
	if !paused.Paused || !paused.LocalSettled {
		t.Fatal("pause did not settle", paused)
	}
	if _, err := os.Stat(filepath.Join(secondPath, "pause-late-write")); !os.IsNotExist(err) {
		t.Fatal("paused descendant wrote late", err)
	}
	report["paused"] = paused
	t.Log("coding worker paused and descendants settled; waiting for original lease maintenance")
	// Wait for the original maintenance ticker, without forcing a renewal or
	// changing its lease. This includes the native wrapper/version/whoami cost.
	renewalDeadline := time.Now().Add(7 * time.Minute)
	for {
		timingMu.Lock()
		renewed := false
		for _, v := range measurements {
			renewed = renewed || v.Kind == "heartbeat" && v.Exit == 0 && v.Failure == "" && v.Settled
		}
		timingMu.Unlock()
		if renewed {
			break
		}
		if time.Now().After(renewalDeadline) {
			t.Fatal("no real successful maintenance heartbeat")
		}
		time.Sleep(time.Second)
	}
	req.ExpectedRevision = paused.ControlRevision
	t.Log("real heartbeat passed; continuing coding")
	req.OperationID = "continue-worker"
	op("continue", req)
	deadline := time.Now().Add(8 * time.Minute)
	var delivered collaboration.ExecutionView
	for {
		delivered = op("status", req)
		if delivered.Phase == "delivery_ready" {
			break
		}
		if delivered.Phase == "blocked" || time.Now().After(deadline) {
			t.Fatal("coding delivery", delivered)
		}
		time.Sleep(time.Second)
	}
	if delivered.Delivery == nil || delivered.Delivery.Base != baseline || delivered.Delivery.Branch != branch {
		t.Fatal("inaccurate delivery", delivered)
	}
	report["delivery"] = delivered
	t.Log("real coding delivered exact published version", delivered.Delivery.Commit)
	// Recovery in the same formal deployment: close/reopen the original Room;
	// the delivery must survive without starting another model turn.
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(owned)
	m.mu.Unlock()
	req.OperationID = "pause-delivery"
	req.ExpectedRevision = delivered.ControlRevision
	pausedDelivery := op("pause", req)
	before, err := svc.store.LoadAgent(second.Worker)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal("hosted shutdown", err)
	}
	access, err = newServerAccess(startup, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	config.access, config.settings = access, newSystemSettings(startup)
	s, err = newHostedSpaceServer(t.Context(), startup, config, factories, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	active.Store(s)
	var reopenedSpace string
	cookie, user, reopenedSpace = hostedLogin(t, s, "alice")
	if reopenedSpace != space {
		t.Fatal("restart replaced Space")
	}
	_ = user
	s.start(spaceRecordForTest(t, s, space), nil, spaceAddress(server.Listener.Addr().String()))
	runtime, validation = waitResetLinuxModel(t, s, space)
	if validation != "validated" {
		t.Fatal(validation)
	}
	m = runtime.manager
	req.ServiceEpoch = m.epoch
	svc = open(room, "r41-reopen-delivery")
	req.OperationID = "continue-delivery"
	req.ExpectedRevision = pausedDelivery.ControlRevision
	restored := op("continue", req)
	after, err := svc.store.LoadAgent(second.Worker)
	if err != nil || restored.Phase != "delivery_ready" || restored.DeliveryID != delivered.DeliveryID || restored.Delivery.Commit != delivered.Delivery.Commit || !reflect.DeepEqual(before.Turn, after.Turn) {
		t.Fatal("delivery recovery reopened model or changed exact delivery", err, restored)
	}
	report["restored"] = restored
	t.Log("hosted restart preserved delivery without another model turn")
	// Fresh product-managed clone independently checks the published commit.
	var verificationRoom roomSummary
	request("/v1/rooms/create", roomCreateRequest{ServiceEpoch: m.epoch, Caller: caller, roomSelection: roomSelection{CreateID: "r41-independent", TeamID: "software-development"}}, &verificationRoom)
	verificationService := open(verificationRoom, "r41-open-independent")
	verificationState, err := verificationService.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range verificationState.Members {
		if _, err := verificationService.control(t.Context(), apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
			t.Fatal(err)
		}
	}
	apply(verificationRoom, "r41-independent-workspace")
	verified, _ := readManagedRoom(t, m, verificationRoom)
	check := filepath.Join(m.roomDir(verificationRoom.RoomID), verified.Members[0].Workspace)
	taskSource, _ := m.platformCatalog.TaskSource("scion")
	version, err := taskSource.WorkspaceVersion(coding, check)
	if err != nil || version != delivered.Delivery.Commit {
		t.Fatal("independent exact version mismatch", err)
	}
	testCommand := "python3 -m unittest discover -s " + folder + " -v"
	cmd := exec.Command("python3", "-m", "unittest", "discover", "-s", folder, "-v")
	cmd.Dir = check
	testOutput, err := cmd.CombinedOutput()
	if os.WriteFile(filepath.Join(output, "independent-test.txt"), testOutput, 0600) != nil {
		t.Fatal("save test result")
	}
	if err != nil || !bytes.Contains(testOutput, []byte("OK")) || bytes.Contains(testOutput, []byte("Ran 0 tests")) {
		t.Fatal("independent tests", err, string(testOutput))
	}
	req.OperationID = "accept-exact-delivery"
	req.Acceptance = &collaboration.AcceptanceInput{DeliveryID: restored.DeliveryID, DeliveryDigest: restored.DeliveryDigest, Decision: "accepted", Summary: "Fresh isolated clone matches exact published commit and passes independent unittest", Checks: []collaboration.AcceptanceCheck{{Commit: version, Description: testCommand, Result: "passed", Source: "manual", Executor: caller.ID, Evidence: []string{"independent-test.txt"}, Required: true}}}
	accepted := false
	for attempt := 0; attempt < 3; attempt++ {
		current := op("status", req)
		if current.DeliveryID != restored.DeliveryID || current.DeliveryDigest != restored.DeliveryDigest {
			t.Fatal("independently reviewed delivery changed")
		}
		req.ExpectedRevision = current.Revision
		w := hostedRequest(s, spaceRoute(space)+"/v1/collaboration/acceptance", req, cookie, "")
		if w.Code == http.StatusOK {
			accepted = true
			break
		}
		var rejected apiError
		if json.Unmarshal(w.Body.Bytes(), &rejected) != nil || rejected.Reason != collaboration.ReasonRevisionConflict || rejected.Outcome != "not_applied" {
			t.Fatal("acceptance requires inspection", w.Code, w.Body.String())
		}
	}
	if !accepted {
		t.Fatal("acceptance revision continued changing")
	}
	req.AcceptanceID = req.OperationID
	req.DeliveryID = restored.DeliveryID
	req.OperationID = "finish-coding"
	req.Action = taskapi.CloseCompleted
	finished := op("finish", req)
	if finished.Phase != "completed" || !finished.LocalSettled {
		t.Fatal("completion did not settle", finished)
	}
	retire(second, "retire-coding")
	report["finished"] = finished
	if json.Unmarshal(execute("--json", "--repo", repo, "branch", "ls"), &branches) != nil {
		t.Fatal("final branch facts")
	}
	for _, b := range branches.Branches {
		if b.Name == "main" && b.Changeset != baseline {
			t.Fatal("main changed")
		}
	}
	report["status"] = "passed"
}
