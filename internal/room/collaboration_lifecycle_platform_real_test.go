//go:build e2e && collaboration_real

package room

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// The Room/Runner and Scion claim are real. The worker only waits for stop;
// intent recognition is independently exercised by the real DSH test.
func TestCollaborationLifecycleRealPlatform(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_LIFECYCLE_PLATFORM") != "1" {
		t.Skip("explicit isolated Epic/Task/branch writes and credentials required")
	}
	t.Setenv("USER", humanCaller.ID)
	origin, repo, subject := collaborationRealInputs(t)
	output := collaborationRealOutput(t)
	report := map[string]any{"status": "failed", "real_platform": true, "real_model": false}
	defer collaborationRealReport(t, output, report)
	m := testManager(t, filepath.Join(output, "data"), managerTestProfiles(t))
	m.factory = controlledActivationFactory(nil, nil)
	m.config.environment = os.Environ()
	m.config.cliPath = productionFixtureCLI(t)
	server := browserTestServer(t, m)
	m.config.endpoint = server.URL
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.mu.Lock()
	sourceRoom, err := m.create(roomSelection{CreateID: "lifecycle-platform-source", IsDirect: true, AgentRoleID: assistantRoleID})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	source := openRoomOK(t, m, sourceRoom, "open-real-platform-source")
	managedPost(t, m, source, "Start an isolated lifecycle acceptance collaboration; stop and delete it when explicitly requested.")
	snapshot, err := source.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), Executable: os.Getenv("TEAMX_SCION_BIN"), CLIVersion: scion.CLIVersion}
	private := filepath.Join(m.store.dir, "scion-profiles", profile.Profile)
	credentials, err := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_CREDENTIALS"))
	if err != nil {
		t.Fatal("credential unavailable")
	}
	if err := os.MkdirAll(private, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(private, "credentials.json"), credentials, 0600); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(private)
	account := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("d", 32), Provider: "scion", Name: "Isolated lifecycle acceptance", URL: origin, CLIProfile: profile})
	account = verifyScion(t, m, account)
	if account.Validation.Account.ID.Value != subject {
		t.Fatal("subject mismatch")
	}
	execute := func(args ...string) []byte {
		t.Helper()
		var data []byte
		_, err := m.readQueryAccount(t.Context(), "scion", platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: sourceRoom.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller}, PlatformID: account.ID, PlatformVersion: account.Version}, false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
			var err error
			data, err = a.Execute(ctx, args...)
			return err
		})
		if err != nil {
			t.Fatal("native operation failed", args, err)
		}
		return data
	}
	marker := filepath.Base(output)
	var branches struct {
		Branches []struct{ Name, Changeset string }
	}
	if json.Unmarshal(execute("--json", "--repo", repo, "branch", "ls"), &branches) != nil {
		t.Fatal("branch baseline unavailable")
	}
	baseline := ""
	for _, branch := range branches.Branches {
		if branch.Name == "main" {
			baseline = branch.Changeset
		}
	}
	if baseline == "" {
		t.Fatal("main baseline missing")
	}
	branch := "task/" + marker
	execute("--json", "--repo", repo, "branch", "create", branch, baseline)
	report["branch"], report["baseline"] = branch, baseline
	created := []int64{}
	defer func() {
		// Cleanup inspects native state; never erase an uncertain claim.
		for i := len(created) - 1; i >= 0; i-- {
			var issue scion.TaskIssue
			n := strconv.FormatInt(created[i], 10)
			if json.Unmarshal(execute("--json", "--repo", repo, "issue", "show", n), &issue) != nil || issue.Claim != nil || issue.Submission != nil {
				t.Error("isolated task still owns responsibility; inspect report")
				continue
			}
			if issue.State == "open" {
				execute("--json", "--repo", repo, "issue", "close", n, "--not-planned")
			}
		}
	}()
	createTask := func(name, kind string, parent int64) int64 {
		args := []string{"--json", "--repo", repo, "issue", "create", marker + " " + name, "--kind", kind, "--body", "Isolated lifecycle stop/release acceptance; no code changes, Review or merge.", "--idempotency-key", marker + "-" + name}
		if parent != 0 {
			args = append(args, "--parent", strconv.FormatInt(parent, 10))
		}
		var issue scion.TaskIssue
		if json.Unmarshal(execute(args...), &issue) != nil || issue.Number <= 0 {
			t.Fatal("task creation unverified")
		}
		created = append(created, issue.Number)
		return issue.Number
	}
	epic, leaf := createTask("epic", "epic", 0), int64(0)
	leaf = createTask("worker", "task", epic)
	root := taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: repo, NativeID: strconv.FormatInt(epic, 10)}
	task := root
	task.NativeID = strconv.FormatInt(leaf, 10)
	report["epic"], report["task"] = epic, leaf
	room := createCollaborationRoom(t, m, collaborationCreateRequest{ServiceEpoch: m.epoch, Caller: humanCaller, CreateID: "real-lifecycle-launch", collaborationSelection: collaborationSelection{Source: sourceRoom.RoomIdentity, SourceSeq: snapshot.LatestSeq, Root: root, Integration: task, PlatformID: account.ID, PlatformVersion: account.Version, BranchScope: []string{branch}}})
	workspace := scionWorkspaceRequest(m, room, account)
	workspace.Target.Repository.URL, workspace.Target.Binding.Project, workspace.Target.Repository.Branch = origin+"/"+repo, repo, branch
	applyWorkspace(t, m, workspace)
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op)
	}
	prepare := collaborationMemberTestRequest(m, room, "prepare-real-lifecycle")
	prepare.ExpectedRevision, prepare.Task, prepare.Preset = 1, task, collaborationWorkerID
	prepared := collaborationMemberOperation(t, m, "prepare", prepare)
	assignment := prepared.Assignments[0]
	entered := make(chan struct{}, 1)
	m.factory = controlledActivationFactory(func(member MemberIdentity, ctx context.Context) error {
		if member == assignment.Worker {
			entered <- struct{}{}
		}
		<-ctx.Done()
		return ctx.Err()
	}, nil)
	start := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller, AssignmentID: assignment.ID, OperationID: "start-real-lifecycle", ExpectedRevision: prepared.Revision}
	collaborationExecutionOperation(t, m, "start", start)
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not open")
	}
	var before scion.TaskIssue
	if json.Unmarshal(execute("--json", "--repo", repo, "issue", "show", task.NativeID), &before) != nil || before.Claim == nil {
		t.Fatal("real claim missing")
	}
	// Pausing retains responsibility; explicit source deletion must release it.
	pause := start
	pause.OperationID, pause.Action, pause.ExpectedRevision = "pause-real-lifecycle", "pause", 1
	if _, err := m.controlCollaboration(pause); err != nil {
		t.Fatal(err)
	}
	var paused scion.TaskIssue
	if json.Unmarshal(execute("--json", "--repo", repo, "issue", "show", task.NativeID), &paused) != nil || paused.Claim == nil {
		t.Fatal("pause lost responsibility")
	}
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "delete-real-lifecycle")
	if _, err := m.deleteCollaborationFromSource(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
	var after scion.TaskIssue
	if json.Unmarshal(execute("--json", "--repo", repo, "issue", "show", task.NativeID), &after) != nil || after.Claim != nil || after.Submission != nil || after.State != "open" {
		t.Fatal("native responsibility was not released, or task was completed")
	}
	if time.Now().UnixMilli() >= paused.Claim.Expires {
		t.Fatal("release was observed only after lease expiry")
	}
	value, err := m.collaborationLaunchStatus(t.Context(), collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.LaunchID})
	if err != nil || value.(collaborationLaunchView).Status != "deleted" {
		t.Fatal(value, err)
	}
	report["native_before"], report["native_paused"], report["native_after"] = before, paused, after
	report["release_observed_before_lease_expiry"] = true
	report["deleted"] = value
	report["status"] = "passed"
}
