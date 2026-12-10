//go:build collaboration_real && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Opt-in isolated demo task, real selected source, DSH, input, cancellation,
// task branch and independent verification. No merge or service deployment.
func TestCollaborationEpicRealCoding(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_EPIC_CODING") != "1" {
		t.Skip("set TEAMX_SCION_TEST_EPIC_CODING=1: isolated Epic coding Hub/model write opt-in required")
	}
	if _, err := exec.LookPath("zstd"); err != nil {
		t.Fatal("zstd is required to verify actual DSH model input logs before remote writes", err)
	}
	autonomous := os.Getenv("TEAMX_SCION_TEST_EPIC_LEAD") == "1"
	automatic := autonomous || os.Getenv("TEAMX_SCION_TEST_EPIC_DISPATCH") == "1"
	loss := os.Getenv("TEAMX_SCION_TEST_EPIC_CLAIM_LOSS") == "1"
	if autonomous && loss {
		t.Fatal("autonomous acceptance and claim-loss are separate scenarios")
	}
	origin, repo, subject := collaborationRealInputs(t)
	output := collaborationRealOutput(t)
	report := map[string]any{"status": "failed", "scope": "Isolated parallel Epic with exact dependency integration", "autonomous_lead": autonomous}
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
	// One identity and route owner serves browser, CLI and model tools.
	var currentManager atomic.Pointer[roomManager]
	currentManager.Store(m)
	server := browserTestServer(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { currentManager.Load().ServeHTTP(w, r) }))
	access := m.config.access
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
	for label, path := range map[string]string{"dsh_executable": runtime.DSH.BinaryPath, "scion_executable": os.Getenv("TEAMX_SCION_BIN")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		report[label+"_sha256"] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	model, err := cfg.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	report["model"] = model.ModelID
	files, err := exec.Command("git", "-C", "../..", "ls-files", "--cached", "--others", "--exclude-standard", "-z").Output()
	if err != nil {
		t.Fatal(err)
	}
	inputs := map[string]string{}
	for _, file := range bytes.Split(files, []byte{0}) {
		path := string(file)
		if !(strings.HasSuffix(path, ".go") || strings.HasSuffix(path, ".mjs") || strings.HasSuffix(path, ".json") || strings.HasSuffix(path, ".mod") || strings.HasSuffix(path, ".sum") || strings.HasSuffix(path, ".md")) {
			continue
		}
		data, err := os.ReadFile(filepath.Join("../..", path))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		inputs[path] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	data, _ := json.MarshalIndent(inputs, "", "  ")
	if err := os.WriteFile(filepath.Join(output, "source-inputs.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	m.config = serviceConfig{models: models, access: access, endpoint: server.URL, cliPath: binary, environment: os.Environ(), maxTurns: 24, dshTurnTimeout: 8 * time.Minute, persistentScheduling: true}
	source := managerHTTP(m, "/v1/rooms/create", roomCreateRequest{ServiceEpoch: m.epoch, Caller: humanCaller, roomSelection: roomSelection{CreateID: "epic-coding-source", TeamID: "software-development"}})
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
	sourceMsg, e := sourceService.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: sourceRoom.RoomIdentity, Caller: humanCaller, ClientMessageID: "epic-coding-authority", Text: "Run one isolated Epic coding acceptance in the demo task branch; preserve the default branch."})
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
	account := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("d", 32), Provider: "scion", Name: "Isolated Epic coding acceptance", URL: origin, CLIProfile: profile})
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
			t.Fatal("native operation failed", err)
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
	var created []int64
	var owned RoomIdentity
	defer func() {
		if owned.RoomID != "" {
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(owned)
			m.mu.Unlock()
			if svc != nil {
				ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
				for _, run := range svc.collaborationExecutions() {
					if record := run.Snapshot(); record.Terminal() && record.LocalSettled {
						continue
					}
					if err := run.Stop(ctx); err != nil {
						t.Error("cleanup keeps uncertain assignment", err)
					}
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
	branchesByTask := []string{branch + "-a", branch + "-b", branch}
	for _, b := range branchesByTask[:2] {
		execute("--json", "--repo", repo, "branch", "create", b, baseline)
	}
	folder := "epic_" + strings.ReplaceAll(marker, "-", "_")
	bodies := []string{}
	for i, name := range []string{"alpha", "beta"} {
		question := ""
		if i == 1 {
			question = `Before coding, ask a tracked collaboration question: 'Should beta return BETA or beta?' Wait for the actual human reply through Inbox; do not infer an answer. End the current turn with a waiting checkpoint if necessary.`
		}
		bodies = append(bodies, fmt.Sprintf(`%s Implement %s/%s.py defining value() returning %q, plus %s/test_%s.py using unittest. Only change these two files. First checkpoint a concrete plan. Run python3 -m unittest discover -s %s -p test_%s.py -v. Switch the prepared workspace to branch %s using the Scion tool before editing. Commit only these two paths with author TeamX Acceptance <acceptance@teamx.local>, publish using scn land --fast-forward-only with unique request ID via granted Scion tool. Save collaboration delivery with exact base, branch, published commit, changed paths and actual test references. Required verification is the stated unittest only. Set unverified to [] when it passes; no Review, target-branch merge, deployment or update to another task branch is required. Never list excluded operations as unverified. For EVERY TeamX checkpoint/delivery, pass --id with a stable Assignment-specific operation ID as a CLI flag; never put id in JSON. Use Assignment-specific temporary filenames, never shared /tmp/delivery.json. For a progress-only checkpoint omit BOTH branch and commit; otherwise supply BOTH exact values. Work inside the assigned workspace; do not inspect the TeamX implementation or unrelated directories. Never modify main, issues, Reviews or credentials; native task completion is operator-owned.`, question, folder, name, strings.ToUpper(name), folder, name, folder, name, branchesByTask[i]))
	}
	bodies = append(bodies, fmt.Sprintf(`Integrate the TWO EXACT dependency commits in the formal handoff using scn cherry-pick, never peer workspaces or HEAD. Switch the prepared workspace to branch %s using the Scion tool before editing. Preserve both modules/tests under %s. Add %s/test_integration.py checking alpha.value() == 'ALPHA' and beta.value() == 'BETA'. Run python3 -m unittest discover -s %s -v. Commit with author TeamX Acceptance <acceptance@teamx.local>, publish only this task branch via granted Scion tool using land --fast-forward-only and unique request ID. Save exact collaboration delivery with actual test references and no unverified items. Do not close tasks, merge main, create Reviews or change unrelated files.`, branch, folder, folder, folder))
	createTask := func(name, kind, body string, parent int64) int64 {
		if loss && name == "alpha" {
			body = `Use Bash to run exactly this foreground cancellation probe before any coding: python3 -c 'from pathlib import Path; import time, os; Path("claim-loss-started").write_text(str(os.getpid())); time.sleep(180); Path("claim-loss-late-write").write_text("must not happen")'. Never detach, background, create other files or publish anything. Wait for this command; it will be cancelled by the operator. After cancellation do not retry.`
		}
		body += " Checkpoint branch and commit must be both omitted or both exact; for a plan omit both. Every TeamX write requires --id STABLE_ID as a flag. Read CLI help on validation errors; do not inspect TeamX source or unrelated directories. Use Assignment-specific temporary files. At EVERY resumed turn read new formal Inbox input first and inspect saved question answers before ending; an old waiting checkpoint does not imply there is no answer. Never re-ask the original question."
		args := []string{"--json", "--repo", repo, "issue", "create", "Epic acceptance " + marker + " " + name, "--kind", kind, "--body", body, "--idempotency-key", marker + "-" + name}
		if parent > 0 {
			args = append(args, "--parent", strconv.FormatInt(parent, 10))
		}
		var v scion.TaskIssue
		if json.Unmarshal(execute(args...), &v) != nil || v.Number <= 0 {
			t.Fatal("new task response unknown")
		}
		created = append(created, v.Number)
		report[name] = v.Number
		return v.Number
	}
	epic := createTask("epic", "epic", "Isolated parallel development and exact-version integration acceptance", 0)
	refs := []taskapi.TaskRef{}
	for i, name := range []string{"alpha", "beta", "integration"} {
		n := createTask(name, "task", bodies[i], epic)
		refs = append(refs, taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: repo, NativeID: strconv.FormatInt(n, 10)})
	}
	for _, r := range refs[:2] {
		execute("--json", "--repo", repo, "issue", "dep", "add", refs[2].NativeID, "--blocked-by", r.NativeID)
	}
	taskRoot := refs[0]
	taskRoot.NativeID = strconv.FormatInt(epic, 10)
	teamID, leadRole, workerRole := "software-development", "reviewer", "developer"
	if autonomous {
		teamID, leadRole, workerRole = "", collaborationLeadID, collaborationWorkerID
	}
	room := createCollaborationRoom(t, m, collaborationCreateRequest{ServiceEpoch: m.epoch, Caller: humanCaller, CreateID: "epic-real-create", collaborationSelection: collaborationSelection{Source: sourceRoom.RoomIdentity, SourceSeq: sourceMsg.Seq, TeamID: teamID, LeadRole: leadRole, WorkerRoles: []string{workerRole}, Name: "Isolated parallel Epic", Root: taskRoot, Integration: refs[2], PlatformID: account.ID, PlatformVersion: account.Version, MaxParallelWorkers: 2, BranchScope: branchesByTask, OperationScope: []string{"publish-task-branch"}}})
	owned = room.RoomIdentity
	report["room"] = owned
	workspace := scionWorkspaceRequest(m, room, account)
	workspace.Target.Repository.URL = origin + "/" + repo
	workspace.Target.Binding.Project = repo
	workspace.Target.Repository.Branch = branch
	applyWorkspace(t, m, workspace)
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op.Status, op.ErrorCode)
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: owned, ServiceEpoch: m.epoch}, Caller: humanCaller, Preset: workerRole}
	// Read-only status may overlap the original Room input commit. Do not
	// abort live dispatch/cleanup because a transient read reports busy.
	executionStatus := func(req collaborationExecutionRequest) collaboration.ExecutionView {
		t.Helper()
		for until := time.Now().Add(30 * time.Second); ; {
			v, err := m.collaborationExecutionOperation(t.Context(), req, "status")
			if err == nil {
				return v
			}
			if !errors.Is(err, ErrBusy) || time.Now().After(until) {
				t.Fatal("status", err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	prepare := func(i int) collaboration.Assignment {
		read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
		p := collaborationMemberTestRequest(m, room, fmt.Sprintf("prepare-%d", i))
		p.ExpectedRevision = read.Revision
		p.Task = refs[i]
		p.Preset = "developer"
		v := collaborationMemberOperation(t, m, "prepare", p)
		a := v.Assignments[len(v.Assignments)-1]
		bindCLITool(t, m, owned, MemberState{AgentID: a.Worker.AgentID, MembershipID: a.Worker.MembershipID}, account, "scion", 0)
		return a
	}
	assignments := []collaboration.Assignment{}
	starts := []collaboration.ExecutionView{}
	if automatic {
		dispatchControl(t, m, req, "dispatch", "real-ready-dispatch", 0)
		j := collaborationRealWaitDispatch(t, m, req, func(j collaborationJournal) bool {
			if len(j.Assignments) != 2 {
				return false
			}
			for _, a := range j.Assignments {
				m.mu.Lock()
				e, err := m.loadCollaborationExecution(owned, a.ID)
				m.mu.Unlock()
				if err != nil || e.HandoffSeq == 0 {
					return false
				}
			}
			return true
		})
		for _, ref := range refs[:2] {
			for _, a := range j.Assignments {
				if a.Task == ref {
					assignments = append(assignments, a.Assignment)
					m.mu.Lock()
					e, err := m.loadCollaborationExecution(owned, a.ID)
					m.mu.Unlock()
					if err != nil {
						t.Fatal(err)
					}
					starts = append(starts, e.View())
				}
			}
		}
		report["automatic_ready_dispatch"] = true
	} else {
		assignments = []collaboration.Assignment{prepare(0), prepare(1)}
		for _, a := range assignments {
			req.AssignmentID = a.ID
			req.OperationID = "start-" + a.ID
			read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
			req.ExpectedRevision = read.Revision
			starts = append(starts, collaborationExecutionOperation(t, m, "start", req))
		}
	}
	report["starts"] = starts
	report["assignments"] = assignments
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(owned)
	m.mu.Unlock()
	leadView, err := m.collaborationProjection(collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: owned, ServiceEpoch: m.epoch, Caller: humanCaller}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.control(t.Context(), apiRequest{AgentID: leadView.Scope.Lead.AgentID, MembershipID: leadView.Scope.Lead.MembershipID}, "pause"); err != nil {
		t.Fatal(err)
	}

	overlapDeadline := time.Now().Add(time.Minute)
	for {
		x, ex := svc.store.LoadAgent(assignments[0].Worker)
		y, ey := svc.store.LoadAgent(assignments[1].Worker)
		if ex == nil && ey == nil && x.Turn != nil && y.Turn != nil && x.Turn.Status == "running" && y.Turn.Status == "running" {
			report["overlap"] = map[string]any{"sampled_at": time.Now().UTC(), "alpha": x.Turn, "beta": y.Turn}
			break
		}
		if time.Now().After(overlapDeadline) {
			t.Fatal("no overlapping real backend turns")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if loss {
		collaborationRealClaimLoss(t, m, svc, req, assignments[0], execute, report)
		return
	}
	privateMarker := "ALPHA_ONLY_SUPPLEMENT_" + marker
	supplement := collaborationCoordinationRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller, AssignmentID: assignments[0].ID, OperationID: "alpha-only-supplement", TargetAssignmentID: assignments[0].ID, TargetMembershipID: assignments[0].Worker.MembershipID, Text: privateMarker + ": Keep alpha uppercase; no change to beta or scope."}
	if _, err := m.coordinateCollaboration(t.Context(), supplement, "message"); err != nil {
		t.Fatal(err)
	}
	// Real model-created question, original publication and actual human author.
	var question collaborationQuestionView
	deadline := time.Now().Add(5 * time.Minute)
	for {
		worker := assignments[1].Worker
		ref := referenceDigest("ref_", worker, "assignment", assignments[1].ID)
		svc.store.mu.Lock()
		unit, err := svc.store.loadUnitLocked(worker, ref, referenceDigest("unit_", ref))
		svc.store.mu.Unlock()
		if err == nil && len(unit.Questions) > 0 {
			question = collaborationQuestionView{AssignmentID: assignments[1].ID, Worker: worker, ObjectRef: unit.ObjectRef, UnitRef: unit.Ref, Question: unit.Questions[0]}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("real worker did not ask tracked question")
		}
		time.Sleep(time.Second)
	}
	q := collaborationCoordinationRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller, AssignmentID: question.AssignmentID, ObjectRef: question.ObjectRef, UnitRef: question.UnitRef, QuestionRef: question.Question.Ref}
	value, e := m.coordinateCollaboration(t.Context(), q, "publish_question")
	if e != nil {
		t.Fatal(e)
	}
	q.SourceSeq = value.(PostReceipt).Seq
	browserServer := server
	browser := func(phase string) {
		raw, _ := json.Marshal(owned)
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_epic_real_browser.cjs", browserServer.URL, string(raw), output, phase, question.Question.Text)
		out, err := cmd.CombinedOutput()
		os.WriteFile(filepath.Join(output, phase+"-browser.log"), out, 0600)
		if err != nil {
			t.Fatal("real browser", err, string(out))
		}
	}
	browser("question")
	report["question"] = question
	report["human_reply"] = q
	// Cancel and resume the original alpha execution, preserving input identity.
	req.AssignmentID = assignments[0].ID
	current := executionStatus(req)
	req.ExpectedRevision = current.ControlRevision
	req.OperationID = "pause-alpha"
	paused := collaborationExecutionOperation(t, m, "pause", req)
	report["paused"] = paused
	dispatchControl(t, m, req, "pause", "pause-before-service-restart", 0)
	previousConfig := m.config
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m, e = newTeamRoomManager(root, "../../.teamx/teams", 24, &runtime)
	if e != nil {
		t.Fatal(e)
	}
	m.config = previousConfig
	currentManager.Store(m)
	req.ServiceEpoch = m.epoch
	svc = openRoomOK(t, m, room, "reopen-real-epic")
	for _, a := range assignments {
		run := svc.collaborationExecution(a.ID)
		if run == nil || run.Admitted() || !run.Snapshot().Paused || run.Snapshot().Assignment != a {
			t.Fatal("restart lost or admitted original assignment", a.ID)
		}
	}
	report["restart_reconciled_at"] = time.Now().UTC()
	dispatchControl(t, m, req, "continue", "continue-after-service-restart", 0)
	results := []collaboration.ExecutionView{}
	for i := 0; i < 3; i++ {
		if i == 2 && automatic {
			j := collaborationRealWaitDispatch(t, m, req, func(j collaborationJournal) bool {
				for _, a := range j.Assignments {
					if a.Task == refs[2] {
						m.mu.Lock()
						e, err := m.loadCollaborationExecution(owned, a.ID)
						m.mu.Unlock()
						return err == nil && e.HandoffSeq > 0
					}
				}
				return false
			})
			for _, a := range j.Assignments {
				if a.Task == refs[2] {
					assignments = append(assignments, a.Assignment)
				}
			}
		}
		if i == 2 && !automatic {
			assignments = append(assignments, prepare(2))
			req.AssignmentID = assignments[2].ID
			req.OperationID = "start-integration"
			req.Action = ""
			req.Dependencies = nil
			for k := 0; k < 2; k++ {
				req.Dependencies = append(req.Dependencies, taskapi.DependencyVersion{Task: refs[k], Commit: results[k].Delivery.Commit})
			}
			read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
			req.ExpectedRevision = read.Revision
			collaborationExecutionOperation(t, m, "start", req)
		}
		req.AssignmentID = assignments[i].ID
		deadline = time.Now().Add(10 * time.Minute)
		var delivered collaboration.ExecutionView
		recoverySent := false
		for {
			delivered = executionStatus(req)
			if delivered.Phase == "delivery_ready" || autonomous && delivered.Phase == "completed" {
				break
			}
			if delivered.Delivery != nil && delivered.Phase == "running" {
				t.Fatal("pending delivery was replaced by running", delivered)
			}
			if autonomous && !recoverySent && delivered.Phase == "needs_attention" && delivered.Delivery == nil && !delivered.Paused {
				// One explicit operator recovery input, never an acceptance or
				// permission change. Keep its original directed publication receipt.
				recovery := collaborationCoordinationRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller, AssignmentID: assignments[i].ID, OperationID: "p5-resume-incomplete-" + assignments[i].ID, TargetAssignmentID: assignments[i].ID, TargetMembershipID: assignments[i].Worker.MembershipID, Text: "The resumed turn ended without a delivery. Read current status and formal input, then perform the original implementation, actual tests, publish only the assigned branch and save formal delivery. Do not stop after announcing continuation. No scope or permission change."}
				receipt, err := m.coordinateCollaboration(t.Context(), recovery, "message")
				if err != nil {
					t.Fatal(err)
				}
				report["operator_recovery_"+assignments[i].ID] = receipt
				recoverySent = true
			}
			if delivered.Phase == "blocked" || time.Now().After(deadline) {
				t.Fatal("real delivery failed", delivered)
			}
			time.Sleep(time.Second)
		}
		check := filepath.Join(output, fmt.Sprintf("published-%d", i))
		execute("clone", origin+"/"+repo, check, "--ref", branchesByTask[i])
		definition, _ := m.platformCatalog.TaskSource("scion")
		version, e := definition.WorkspaceVersion(refs[i], check)
		if e != nil || delivered.Delivery == nil || version != delivered.Delivery.Commit {
			t.Fatal("published exact version mismatch", e)
		}
		cmd := exec.Command("python3", "-m", "unittest", "discover", "-s", folder, "-v")
		cmd.Dir = check
		out, e := cmd.CombinedOutput()
		os.WriteFile(filepath.Join(output, fmt.Sprintf("independent-%d.txt", i)), out, 0600)
		if e != nil || !bytes.Contains(out, []byte("OK")) || bytes.Contains(out, []byte("Ran 0 tests")) {
			t.Fatal("independent verification", e, string(out))
		}
		if i == 2 {
			for k, name := range []string{"alpha", "beta"} {
				want, err := os.ReadFile(filepath.Join(output, fmt.Sprintf("published-%d", k), folder, name+".py"))
				if err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(filepath.Join(check, folder, name+".py"))
				if err != nil || !bytes.Equal(want, got) {
					t.Fatal("integration changed dependency module", name, err)
				}
			}
		}
		if i == 2 && len(delivered.Dependencies) != 2 {
			t.Fatal("missing exact dependency handoff", delivered.Dependencies)
		}
		var finished collaboration.ExecutionView
		if autonomous {
			lead := leadView.Scope.Lead
			if i == 0 {
				// Explicit operator repair of this pre-existing room, through the
				// original binding owner; projection and restart cannot grant it.
				bindCLITool(t, m, owned, MemberState{AgentID: lead.AgentID, MembershipID: lead.MembershipID}, account, "scion", 0)
			}
			prompt := fmt.Sprintf("Verify Assignment %s using your own Scion tool and independent workspace. Read overview, status and collaboration finish --help. Clone the saved task branch into a unique subdirectory of your workspace, check its exact full commit and run python3 -m unittest discover -s %s -v there. Preserve the frozen scope and main. Author your own commit-bound acceptance with independent_execution evidence from your actual command results. Prepare its JSON first, then in ONE shell/tool call read current status, check the delivery ID/digest and submit using that freshly parsed revision (never paste a revision from a previous tool result). Do not delegate or create subagents. Then finish through collaboration with the returned acceptance ID. Do not ask generic permission. Never use the operator's test output, inspect peer or harness directories, merge, deploy or mutate native issues directly. Native completion through collaboration finish is authorized. Report only meaningful changes; final overall summary will be requested separately.", req.AssignmentID, folder)
			if _, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: owned, Caller: humanCaller, ClientMessageID: "lead-verify-" + req.AssignmentID, Text: prompt}); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				if _, err := svc.control(t.Context(), apiRequest{AgentID: lead.AgentID, MembershipID: lead.MembershipID}, "enable"); err != nil {
					t.Fatal(err)
				}
			}
			deadline = time.Now().Add(5 * time.Minute)
			for {
				finished = executionStatus(req)
				if finished.Phase == "completed" && finished.LocalSettled {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("lead did not complete authorized acceptance", finished)
				}
				time.Sleep(time.Second)
			}
			if len(finished.Acceptances) == 0 {
				t.Fatal("no saved lead acceptance")
			}
			for _, a := range finished.Acceptances {
				if a.Reviewer != "agent:"+lead.AgentID+"/"+lead.MembershipID {
					t.Fatal("acceptance not authored by exact lead", a.Reviewer)
				}
				if a.Decision != "accepted" {
					t.Fatal("unexpected lead decision", a.Decision)
				}
				independent := false
				for _, check := range a.Checks {
					independent = independent || check.Source == "independent_execution" && check.Commit == finished.Delivery.Commit && check.Result == "passed"
				}
				if !independent {
					t.Fatal("missing exact independent lead check")
				}
			}
		} else {
			req.ExpectedRevision = delivered.ControlRevision
			req.OperationID = "accept-" + req.AssignmentID
			req.Action = taskapi.CloseCompleted
			req = collaborationTestAccept(t, m, req)
			finished = collaborationExecutionOperation(t, m, "finish", req)
		}
		if finished.Phase != "completed" {
			t.Fatal(finished)
		}
		results = append(results, finished)
		report["results"] = results
		read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
		retire := collaborationMemberTestRequest(m, room, "retire-"+req.AssignmentID)
		retire.ExpectedRevision = read.Revision
		retire.AssignmentID = req.AssignmentID
		if automatic {
			collaborationRealWaitDispatch(t, m, req, func(j collaborationJournal) bool {
				for _, a := range j.Assignments {
					if a.ID == req.AssignmentID {
						return a.Phase == "archived"
					}
				}
				return false
			})
		} else {
			collaborationMemberOperation(t, m, "retire", retire)
		}
	}
	inputEvidence := map[string]any{}
	for i, a := range assignments[:2] {
		files, err := filepath.Glob(filepath.Join(m.roomDir(owned.RoomID), "agents", a.Worker.MembershipID, "input-results", "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		raw, sessions, results := collaborationModelInboxEvidence(t, m.roomDir(owned.RoomID), a.Worker.MembershipID)
		if results == 0 {
			t.Fatal("no actual model inbox tool results", a.ID)
		}
		if i == 0 && (!bytes.Contains(raw, []byte(privateMarker)) || bytes.Contains(raw, []byte(question.Question.Ref))) {
			t.Fatal("alpha formal input isolation or supplement consumption missing")
		}
		if i == 1 && (bytes.Contains(raw, []byte(privateMarker)) || !bytes.Contains(raw, []byte("Return BETA in uppercase."))) {
			t.Fatal("beta formal input isolation or real human answer missing")
		}
		inputEvidence[a.ID] = map[string]any{"saved_pages": len(files), "compressed_sessions": sessions, "model_inbox_results": results, "sha256": fmt.Sprintf("%x", sha256.Sum256(raw))}
	}
	report["formal_input_evidence"] = inputEvidence
	lead := leadView.Scope.Lead
	finalText := fmt.Sprintf("The operator independently verified all three published versions and completed the native leaf tasks. Read the original collaboration delivery facts, then publish exactly one final public summary citing integration task #%s, commit %s, and independent unittest results. Quote the FULL commit string without abbreviation. State no target branch merge or deployment occurred. Do not call native issue mutations.", refs[2].NativeID, results[2].Delivery.Commit)
	if autonomous {
		finalText = fmt.Sprintf("Read overview and your own saved acceptance receipts. Publish exactly one final public summary beginning P5_FINAL, citing integration task #%s, FULL commit %s, actual independent tests and completion. State no target branch merge or deployment occurred. Do not repeat this final summary on routine updates.", refs[2].NativeID, results[2].Delivery.Commit)
	}
	finalMessage := PostMessage{RoomIdentity: owned, Caller: humanCaller, ClientMessageID: "request-final-summary", Text: finalText}
	for until := time.Now().Add(30 * time.Second); ; {
		_, err := callRoomWrite[PostReceipt](t.Context(), svc.room, finalMessage)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrBusy) || time.Now().After(until) {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !autonomous {
		if _, err := svc.control(t.Context(), apiRequest{AgentID: lead.AgentID, MembershipID: lead.MembershipID}, "enable"); err != nil {
			t.Fatal(err)
		}
	}
	deadline = time.Now().Add(3 * time.Minute)
	for {
		state, err := svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, msg := range state.Messages {
			if msg.Author.ID == lead.AgentID && strings.Contains(msg.Text, results[2].Delivery.Commit) && (!autonomous || strings.Contains(msg.Text, "P5_FINAL")) {
				count++
			}
		}
		if count == 1 {
			report["lead_summary_count"] = count
			break
		}
		if count > 1 || time.Now().After(deadline) {
			t.Fatal("real lead final summary missing or duplicated", count)
		}
		time.Sleep(time.Second)
	}
	browser("delivery")
	report["results"] = results
	report["assignments"] = assignments
	state, e := svc.store.LoadRoom()
	if e != nil {
		t.Fatal(e)
	}
	report["messages"] = state.Messages
	branches.Branches = nil
	json.Unmarshal(execute("--json", "--repo", repo, "branch", "ls"), &branches)
	for _, b := range branches.Branches {
		if b.Name == "main" && b.Changeset != baseline {
			t.Fatal("default branch changed")
		}
	}
	report["status"] = "passed"
}

func TestCollaborationEpicRealCleanupExisting(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_EPIC_CLEANUP") != "1" {
		t.Skip("explicit existing coding acceptance cleanup opt-in required")
	}
	output := os.Getenv("TEAMX_DSH_OUTPUT")
	if !filepath.IsAbs(output) {
		t.Fatal("absolute existing output required")
	}
	var previous struct {
		Room                           RoomIdentity
		Assignment                     collaboration.Assignment
		Epic, Alpha, Beta, Integration int64
		Starts                         []collaboration.ExecutionView
	}
	b, e := os.ReadFile(filepath.Join(output, "report.json"))
	if e != nil || json.Unmarshal(b, &previous) != nil {
		t.Fatal("existing receipt required", e)
	}
	if len(previous.Starts) == 0 {
		t.Fatal("existing starts required")
	}
	previous.Assignment = previous.Starts[0].Assignment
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
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	m.mu.Lock()
	journal, err := m.loadCollaborationJournal(previous.Room)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var svc *service
	for _, a := range journal.Assignments {
		if a.Phase != "prepared" {
			continue
		}
		m.mu.Lock()
		record, err := m.loadCollaborationExecution(previous.Room, a.ID)
		m.mu.Unlock()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if record.Terminal() && record.LocalSettled {
			continue
		}
		req.AssignmentID = a.ID
		if e = m.restoreCollaborationExecution(req); e != nil {
			t.Fatal(e)
		}
		m.mu.Lock()
		svc, _ = m.runtimeServiceLocked(previous.Room)
		m.mu.Unlock()
		if e = svc.collaborationExecution(req.AssignmentID).Stop(ctx, req.OperationID); e != nil {
			t.Fatal(e)
		}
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
	for _, number := range []int64{previous.Integration, previous.Beta, previous.Alpha, previous.Epic} {
		var issue scion.TaskIssue
		if json.Unmarshal(execute("--json", "--repo", d.Root.Scope, "issue", "show", strconv.FormatInt(number, 10)), &issue) != nil || issue.Claim != nil || issue.Submission != nil {
			t.Fatal("cleanup occupancy not clear")
		}
		if issue.State == "open" {
			execute("--json", "--repo", d.Root.Scope, "issue", "close", strconv.FormatInt(number, 10), "--not-planned")
		}
	}
	result := map[string]any{"status": "cleaned", "room": previous.Room, "executions_settled": true, "alpha": previous.Alpha, "epic": previous.Epic}
	data, _ := json.MarshalIndent(result, "", "  ")
	if e = os.WriteFile(filepath.Join(output, "cleanup.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
}

// Saved input pages may be pruned after their original proofs are consumed.
// The pinned DSH session log records what the actual model read, across restart.
func collaborationModelInboxEvidence(t *testing.T, roomDir, membership string) ([]byte, int, int) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(roomDir, "agents", membership, "session.json.dsh*", "home", "sessions", "*", "*", "session.v4.jsonl.zstd"))
	if err != nil {
		t.Fatal(err)
	}
	var evidence []byte
	results := 0
	for _, path := range paths {
		raw, err := exec.CommandContext(t.Context(), "zstd", "-dc", path).Output()
		if err != nil {
			t.Fatal("read pinned DSH session evidence", err)
		}
		calls := map[string]bool{}
		for _, line := range bytes.Split(raw, []byte{'\n'}) {
			var row struct {
				Type string `json:"type"`
				Data struct {
					Name      string `json:"name"`
					CallID    string `json:"callId"`
					Arguments string `json:"arguments"`
					Message   struct {
						ToolCallID string `json:"toolCallId"`
					} `json:"message"`
				} `json:"data"`
			}
			if len(line) == 0 {
				continue
			}
			if err := json.Unmarshal(line, &row); err != nil {
				t.Fatal("invalid pinned DSH log", err)
			}
			if row.Type == "tool/call" {
				calls[row.Data.CallID] = strings.Contains(row.Data.Name, "inbox_read") || row.Data.Name == "bash" && strings.Contains(row.Data.Arguments, " inbox read")
			}
			if row.Type == "tool/result" && calls[row.Data.Message.ToolCallID] {
				evidence = append(evidence, line...)
				results++
			}
		}
	}
	return evidence, len(paths), results
}

// Read-only re-audit of a retained real run; no Hub requests or model starts.
func TestCollaborationModelInboxEvidenceExisting(t *testing.T) {
	output := os.Getenv("TEAMX_COLLABORATION_EVIDENCE_DIR")
	if output == "" {
		t.Skip("explicit existing evidence directory required")
	}
	if !filepath.IsAbs(output) {
		t.Fatal("absolute evidence directory required")
	}
	var report struct {
		Room        RoomIdentity
		Assignments []collaboration.Assignment
		Question    collaborationQuestionView
	}
	raw, err := os.ReadFile(filepath.Join(output, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &report); err != nil || len(report.Assignments) < 2 {
		t.Fatal("retained assignment evidence required", err)
	}
	marker := "ALPHA_ONLY_SUPPLEMENT_" + filepath.Base(output)
	result := map[string]any{"status": "passed", "room": report.Room}
	for i, a := range report.Assignments[:2] {
		body, sessions, reads := collaborationModelInboxEvidence(t, filepath.Join(output, "rooms", "rooms", report.Room.RoomID), a.Worker.MembershipID)
		if reads == 0 {
			t.Fatal("no actual model inbox reads")
		}
		if i == 0 && (!bytes.Contains(body, []byte(marker)) || bytes.Contains(body, []byte(report.Question.Question.Ref))) {
			t.Fatal("alpha isolation evidence missing")
		}
		if i == 1 && (bytes.Contains(body, []byte(marker)) || !bytes.Contains(body, []byte("Return BETA in uppercase."))) {
			t.Fatal("beta answer/isolation evidence missing")
		}
		result[a.ID] = map[string]any{"sessions": sessions, "model_inbox_results": reads, "sha256": fmt.Sprintf("%x", sha256.Sum256(body))}
	}
	data, _ := json.MarshalIndent(result, "", "  ")
	if err = os.WriteFile(filepath.Join(output, "model-input-evidence.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func collaborationRealWaitDispatch(t *testing.T, m *roomManager, req collaborationExecutionRequest, check func(collaborationJournal) bool) collaborationJournal {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		j, err := m.loadCollaborationJournal(req.RoomIdentity)
		m.mu.Unlock()
		if err == nil && j.Pending == nil && check(j) {
			return j
		}
		time.Sleep(100 * time.Millisecond)
	}
	m.mu.Lock()
	d := m.collaborationDispatchers[req.RoomIdentity]
	detail := ""
	if d != nil {
		detail = d.Error
	}
	m.mu.Unlock()
	t.Fatal("real automatic dispatch did not reach expected original identities", detail)
	return collaborationJournal{}
}
