//go:build collaboration_real && (darwin || linux)

package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Opt-in isolated demo task, real selected source, DSH, input, cancellation,
// task branch and independent verification. No merge or service deployment.
func TestCollaborationRecoveryRealCoding(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_CODING_RECOVERY") != "1" {
		t.Skip("set TEAMX_SCION_TEST_CODING_RECOVERY=1: isolated coding recovery Hub/model write opt-in required")
	}
	origin, repo, subject := collaborationRealInputs(t)
	output := collaborationRealOutput(t)
	report := map[string]any{"status": "failed", "scope": "One isolated real coding task with pause/continue and retirement"}
	defer collaborationRealReport(t, output, report)
	cfg, e := readStartupConfig(os.Getenv("TEAMX_SCION_CONFIG"), true, false)
	if e != nil || cfg.Runtime == nil {
		t.Fatal("runtime config unavailable", e)
	}
	models, e := loadModelExecution(cfg)
	if e != nil {
		t.Fatal(e)
	}
	profiles, e := modelExecutionProfiles(cfg)
	if e != nil {
		t.Fatal(e)
	}
	if e = models.prepareRuntimes(t.Context(), profiles, cfg.execution, cfg.executionBinding, inspectSelectedRuntime); e != nil {
		t.Fatal(e)
	}
	runtime := *cfg.Runtime
	runtime.ManagedModels = true
	root := filepath.Join(output, "rooms")
	m, e := newTeamRoomManager(root, "../../.teamx/teams", 24, &runtime)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := m.close(); e != nil {
			t.Error(e)
		}
	}()
	server := httptest.NewUnstartedServer(m)
	access, _, _ := accessFixture(t)
	server.Config.Handler = access.wrap(m)
	server.Start()
	access.internal, access.public = server.URL, server.URL
	defer server.Close()
	binary := filepath.Join(output, "teamx")
	if e = exec.Command("go", "build", "-o", binary, "../../cmd/teamx").Run(); e != nil {
		t.Fatal(e)
	}
	binaryBytes, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	report["cli_sha256"] = fmt.Sprintf("%x", sha256.Sum256(binaryBytes))
	report["dsh"] = runtime.DSH
	m.config = serviceConfig{models: models, access: access, endpoint: server.URL, cliPath: binary, environment: os.Environ(), maxTurns: 24, dshTurnTimeout: 8 * time.Minute, persistentScheduling: true}
	source := managerHTTP(m, "/v1/rooms/create", roomCreateRequest{ServiceEpoch: m.epoch, Caller: humanCaller, roomSelection: roomSelection{CreateID: "coding-recovery-source", TeamID: "software-development"}})
	var sourceRoom roomSummary
	if source.Code != 200 || json.Unmarshal(source.Body.Bytes(), &sourceRoom) != nil {
		t.Fatal(source.Code, source.Body.String())
	}
	sourceService := openRoomOK(t, m, sourceRoom, "source-open")
	sourceState, err := sourceService.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range sourceState.Members {
		if _, err = sourceService.control(t.Context(), apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
			t.Fatal(err)
		}
	}
	sourceMsg, e := sourceService.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: sourceRoom.RoomIdentity, Caller: humanCaller, ClientMessageID: "coding-recovery-authority", Text: "Run one isolated coding recovery acceptance in the demo task branch; preserve the default branch."})
	if e != nil {
		t.Fatal(e)
	}
	credentials, e := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_CREDENTIALS"))
	if e != nil {
		t.Fatal("credentials unavailable")
	}
	profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), Executable: os.Getenv("TEAMX_SCION_BIN"), CLIVersion: scion.CLIVersion}
	private := filepath.Join(root, "scion-profiles", profile.Profile)
	if e = os.MkdirAll(private, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(private, "credentials.json"), credentials, 0600); e != nil {
		t.Fatal(e)
	}
	account := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("d", 32), Provider: "scion", Name: "Isolated coding recovery acceptance", URL: origin, CLIProfile: profile})
	account = verifyScion(t, m, account)
	if account.Validation.Account.ID.Value != subject {
		t.Fatal("account subject mismatch")
	}
	execute := func(args ...string) []byte {
		t.Helper()
		var data []byte
		_, err := m.readQueryAccount(t.Context(), "scion", platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: sourceRoom.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller}, PlatformID: account.ID, PlatformVersion: account.Version}, false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
			var e error
			data, e = a.Execute(ctx, args...)
			return e
		})
		if err != nil {
			t.Fatal("native operation failed", args, err)
		}
		return data
	}
	marker := filepath.Base(output)
	branch := "task/" + marker
	var branches struct {
		Branches []struct{ Name, Changeset string }
	}
	if json.Unmarshal(execute("--json", "--repo", repo, "branch", "ls"), &branches) != nil {
		t.Fatal("branch baseline unavailable")
	}
	var baseline string
	for _, b := range branches.Branches {
		if b.Name == "main" {
			baseline = b.Changeset
		}
	}
	if baseline == "" {
		t.Fatal("default baseline missing")
	}
	execute("--json", "--repo", repo, "branch", "create", branch, baseline)
	report["branch"] = branch
	report["baseline"] = baseline
	folder := "coding_recovery_" + strings.ReplaceAll(marker, "-", "_")
	body := fmt.Sprintf(`Implement a small isolated Python module in %s: slugify.py with slugify(value) using strip, lower and whitespace split joined by hyphens, and test_slugify.py covering blank, mixed case and repeated whitespace. Change only these two files. Use the already prepared native workspace and branch %s. Read the formal task input through Inbox. First checkpoint stage plan. Run python3 -m unittest discover -s %s -v. Commit ONLY these files with author TeamX Acceptance <acceptance@teamx.local>, then publish this branch using scn land --fast-forward-only with a unique request ID through the granted Scion tool. Do not change main, issues, Reviews, credentials or other files. Send collaboration delivery with exact initial baseline, published branch/commit, these two changed paths, actual test command/result references and no unverified items. Task completion is handled by the operator. Use $TEAMX_CLI collaboration with your Assignment ID; never issue native task claim/close.`, folder, branch, folder)
	var created []int64
	var owned RoomIdentity
	defer func() {
		if owned.RoomID != "" {
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(owned)
			m.mu.Unlock()
			if svc != nil && svc.collaborationRun != nil {
				ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
				if err := svc.collaborationRun.Stop(ctx); err != nil {
					t.Error("cleanup keeps uncertain assignment", err)
				}
				cancel()
			}
		}
		clean := true
		for i := len(created) - 1; i >= 0; i-- {
			n := created[i]
			var current scion.TaskIssue
			if json.Unmarshal(execute("--json", "--repo", repo, "issue", "show", strconv.FormatInt(n, 10)), &current) != nil || current.Claim != nil || current.Submission != nil {
				t.Error("isolated issue cleanup requires inspection")
				clean = false
				continue
			}
			if current.State == "open" {
				execute("--json", "--repo", repo, "issue", "close", strconv.FormatInt(n, 10), "--not-planned")
			}
		}
		report["issues_cleaned"] = clean
	}()
	createTask := func(name, kind string, parent int64) int64 {
		args := []string{"--json", "--repo", repo, "issue", "create", "Coding recovery " + marker + " " + name, "--kind", kind, "--body", body, "--idempotency-key", marker + "-" + name}
		if parent > 0 {
			args = append(args, "--parent", strconv.FormatInt(parent, 10))
		}
		var v scion.TaskIssue
		if json.Unmarshal(execute(args...), &v) != nil || v.Number <= 0 {
			t.Fatal("new issue response unknown")
		}
		report[name] = v.Number
		created = append(created, v.Number)
		return v.Number
	}
	epic := createTask("epic", "epic", 0)
	leaf := createTask("coding", "task", epic)
	taskRoot := taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: repo, NativeID: strconv.FormatInt(epic, 10)}
	task := taskRoot
	task.NativeID = strconv.FormatInt(leaf, 10)
	room := createCollaborationRoom(t, m, collaborationCreateRequest{ServiceEpoch: m.epoch, Caller: humanCaller, CreateID: "coding-recovery-real-create", collaborationSelection: collaborationSelection{Source: sourceRoom.RoomIdentity, SourceSeq: sourceMsg.Seq, TeamID: "software-development", LeadRole: "reviewer", WorkerRoles: []string{"developer"}, Name: "Isolated coding recovery", Root: taskRoot, Integration: task, PlatformID: account.ID, PlatformVersion: account.Version, BranchScope: []string{branch}, OperationScope: []string{"publish-task-branch"}}})
	report["room"] = room.RoomIdentity
	owned = room.RoomIdentity
	workspace := scionWorkspaceRequest(m, room, account)
	workspace.Target.Repository.URL = origin + "/" + repo
	workspace.Target.Binding.Project = repo
	workspace.Target.Repository.Branch = branch
	applyWorkspace(t, m, workspace)
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op.Status, op.ErrorCode)
	}
	prepare := collaborationMemberTestRequest(m, room, "prepare-real")
	prepare.ExpectedRevision = 1
	prepare.Task = task
	prepare.Preset = "developer"
	prepared := collaborationMemberOperation(t, m, "prepare", prepare)
	a := prepared.Assignments[0]
	bindCLITool(t, m, room.RoomIdentity, MemberState{AgentID: a.Worker.AgentID, MembershipID: a.Worker.MembershipID}, account, "scion", 0)
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller, AssignmentID: a.ID, OperationID: "start-real", ExpectedRevision: prepared.Revision}
	started := collaborationExecutionOperation(t, m, "start", req)
	report["assignment"] = a
	report["handoff_seq"] = started.HandoffSeq
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	// Wait for formal consumption, then cancel at the original owner boundary.
	deadline := time.Now().Add(3 * time.Minute)
	for {
		state, e := svc.store.LoadRoom()
		if e != nil {
			t.Fatal(e)
		}
		read := false
		for _, member := range state.Members {
			if member.MembershipID == a.Worker.MembershipID && member.ReadThrough >= started.HandoffSeq {
				read = true
			}
		}
		if read {
			break
		}
		worker, err := svc.store.LoadAgent(a.Worker)
		if err == nil && worker.Turn != nil && worker.Turn.Status == "failed" {
			t.Fatal("real backend failed before formal task read", worker.Turn.Error)
		}
		if time.Now().After(deadline) {
			t.Fatal("formal task input was not consumed")
		}
		time.Sleep(300 * time.Millisecond)
	}
	current := collaborationExecutionOperation(t, m, "status", req)
	req.OperationID = "pause-real"
	req.ExpectedRevision = current.ControlRevision
	control := func(action string, request collaborationExecutionRequest) collaboration.ExecutionView {
		t.Helper()
		deadline := time.Now().Add(45 * time.Second)
		for {
			w := managerHTTP(m, "/v1/collaboration/"+action, request)
			var v collaboration.ExecutionView
			if w.Code == 200 && json.Unmarshal(w.Body.Bytes(), &v) == nil {
				return v
			}
			var failure struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &failure)
			if failure.Code != "task_source_unavailable" || time.Now().After(deadline) {
				t.Fatal(action, w.Code, w.Body.String())
			}
			// Retry only the accepted local control intent, with identical ID/content.
			// The service inspects uncertain native writes and retains its own receipt.
			report["control_retry_same_intent"] = true
			time.Sleep(2 * time.Second)
		}
	}
	paused := control("pause", req)
	report["paused"] = paused
	req.OperationID = "continue-real"
	req.ExpectedRevision = paused.ControlRevision
	control("continue", req)
	deadline = time.Now().Add(10 * time.Minute)
	var delivered collaboration.ExecutionView
	for {
		delivered = collaborationExecutionOperation(t, m, "status", req)
		if delivered.Phase == "delivery_ready" {
			break
		}
		if time.Now().After(deadline) || delivered.Phase == "blocked" {
			t.Fatal("real coding did not deliver", delivered)
		}
		time.Sleep(time.Second)
	}
	report["delivery"] = delivered
	// A fresh native clone checks the published branch, independently of the model.
	check := filepath.Join(output, "published-check")
	execute("clone", origin+"/"+repo, check, "--ref", branch)
	sourceDefinition, ok := m.platformCatalog.TaskSource(task.Provider)
	if !ok || sourceDefinition.WorkspaceVersion == nil {
		t.Fatal("version capability unavailable")
	}
	publishedVersion, err := sourceDefinition.WorkspaceVersion(task, check)
	if err != nil || delivered.Delivery == nil || publishedVersion != delivered.Delivery.Commit {
		t.Fatal("independent clone is not the exact delivered version", err)
	}
	cmd := exec.Command("python3", "-m", "unittest", "discover", "-s", folder, "-v")
	cmd.Dir = check
	testOutput, e := cmd.CombinedOutput()
	_ = os.WriteFile(filepath.Join(output, "independent-test.txt"), testOutput, 0600)
	if e != nil {
		t.Fatal("independent published-code verification failed", e)
	}
	req.OperationID = "accept-real"
	req.Action = taskapi.CloseCompleted
	req = collaborationTestAccept(t, m, req)
	finished := collaborationExecutionOperation(t, m, "finish", req)
	if finished.Phase != "completed" {
		t.Fatal(finished)
	}
	report["finished"] = finished
	read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
	retire := collaborationMemberTestRequest(m, room, "retire-real")
	retire.ExpectedRevision = read.Revision
	retire.AssignmentID = a.ID
	retired := collaborationMemberOperation(t, m, "retire", retire)
	report["retired"] = retired
	branches = struct {
		Branches []struct{ Name, Changeset string }
	}{}
	_ = json.Unmarshal(execute("--json", "--repo", repo, "branch", "ls"), &branches)
	for _, b := range branches.Branches {
		if b.Name == "main" && b.Changeset != baseline {
			t.Fatal("default branch changed")
		}
	}
	report["status"] = "passed"
}

func collaborationRealInputs(t *testing.T) (string, string, string) {
	t.Helper()
	origin, repo, subject := os.Getenv("TEAMX_SCION_ORIGIN"), os.Getenv("TEAMX_SCION_REPO"), os.Getenv("TEAMX_SCION_SUBJECT")
	normalized, e := scion.NormalizeRepository(origin, repo)
	if e != nil || normalized != repo || !strings.HasPrefix(origin, "https://") || subject == "" {
		t.Fatal("explicit canonical HTTPS origin/repository/subject required")
	}
	return origin, repo, subject
}
func collaborationRealOutput(t *testing.T) string {
	t.Helper()
	out := os.Getenv("TEAMX_DSH_OUTPUT")
	if !filepath.IsAbs(out) {
		t.Fatal("new absolute TEAMX_DSH_OUTPUT required")
	}
	if e := os.Mkdir(out, 0700); e != nil {
		t.Fatal(e)
	}
	return out
}
func collaborationRealReport(t *testing.T, out string, v map[string]any) {
	t.Helper()
	if t.Failed() {
		v["status"] = "failed"
	}
	b, e := json.MarshalIndent(v, "", "  ")
	if e == nil {
		e = os.WriteFile(filepath.Join(out, "report.json"), b, 0600)
	}
	if e != nil {
		t.Error(e)
	}
	t.Log("private report:", filepath.Join(out, "report.json"))
}

// Explicit cleanup of one previously inspected acceptance directory. It never
// starts a model, acquires a claim or recreates a native object.
func TestCollaborationRecoveryRealCleanupExisting(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_CODING_CLEANUP") != "1" {
		t.Skip("explicit existing coding acceptance cleanup opt-in required")
	}
	output := os.Getenv("TEAMX_DSH_OUTPUT")
	if !filepath.IsAbs(output) {
		t.Fatal("absolute existing output required")
	}
	var previous struct {
		Room         RoomIdentity
		Assignment   collaboration.Assignment
		Epic, Coding int64
	}
	b, e := os.ReadFile(filepath.Join(output, "report.json"))
	if e != nil || json.Unmarshal(b, &previous) != nil || previous.Assignment.ID == "" {
		t.Fatal("existing receipt required", e)
	}
	cfg, e := readStartupConfig(os.Getenv("TEAMX_SCION_CONFIG"), true, false)
	if e != nil {
		t.Fatal(e)
	}
	models, e := loadModelExecution(cfg)
	if e != nil {
		t.Fatal(e)
	}
	runtime := *cfg.Runtime
	runtime.ManagedModels = true
	m, e := newTeamRoomManager(filepath.Join(output, "rooms"), "../../.teamx/teams", 24, &runtime)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := m.close(); e != nil {
			t.Error(e)
		}
	}()
	access, _, _ := accessFixture(t)
	server := httptest.NewUnstartedServer(m)
	server.Config.Handler = access.wrap(m)
	server.Start()
	defer server.Close()
	access.internal, access.public = server.URL, server.URL
	m.config = serviceConfig{models: models, access: access, endpoint: server.URL, cliPath: filepath.Join(output, "teamx"), environment: os.Environ(), persistentScheduling: true, maxTurns: 24}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: previous.Room, ServiceEpoch: m.epoch}, Caller: humanCaller, AssignmentID: previous.Assignment.ID, OperationID: "cleanup-existing"}
	if e = m.restoreCollaborationExecution(req); e != nil {
		t.Fatal(e)
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(previous.Room)
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if e = svc.collaborationRun.Stop(ctx, req.OperationID); e != nil {
		t.Fatal("existing native responsibility remains blocked", e)
	}
	entry, e := m.workspaceRoom(previous.Room)
	if e != nil {
		t.Fatal(e)
	}
	c, e := m.readWorkspaceRoomConfig(entry)
	if e != nil {
		t.Fatal(e)
	}
	d := c.Collaboration.Definition
	execute := func(args ...string) []byte {
		t.Helper()
		var data []byte
		_, e := m.readQueryAccount(ctx, "scion", platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: req.ServiceInfo, Caller: humanCaller}, PlatformID: d.PlatformID, PlatformVersion: d.PlatformVersion}, false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
			var e error
			data, e = a.Execute(ctx, args...)
			return e
		})
		if e != nil {
			t.Fatal("cleanup query failed", e)
		}
		return data
	}
	for _, number := range []int64{previous.Coding, previous.Epic} {
		var issue scion.TaskIssue
		if json.Unmarshal(execute("--json", "--repo", d.Root.Scope, "issue", "show", strconv.FormatInt(number, 10)), &issue) != nil || issue.Claim != nil || issue.Submission != nil {
			t.Fatal("cleanup occupancy not clear")
		}
		if issue.State == "open" {
			execute("--json", "--repo", d.Root.Scope, "issue", "close", strconv.FormatInt(number, 10), "--not-planned")
		}
	}
	result := map[string]any{"status": "cleaned", "room": previous.Room, "execution": svc.collaborationRun.Snapshot().View(), "coding": previous.Coding, "epic": previous.Epic}
	data, _ := json.MarshalIndent(result, "", "  ")
	if e = os.WriteFile(filepath.Join(output, "cleanup.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
}
