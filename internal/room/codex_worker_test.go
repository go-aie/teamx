package room

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
)

func TestCodexFormalPage(t *testing.T) {
	h, s := newUnifiedReaderFixture(t, historyRoom(2, "重复🙂\n"), 10*time.Second)
	abandoned := s.workerPage()
	if abandoned.Confirm(h.ctx, abandoned.Call, "") == nil || s.confirmationError() != nil || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("startup without native input left a pending receipt or consumed input")
	}
	p := s.workerPage()
	content, err := p.Read(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(content.Body, "重复") != 2 || content.More {
		t.Fatal("incomplete page")
	}
	for _, bad := range [][2]string{{"another", content.Body}, {p.Call, content.Body[:len(content.Body)-1]}} {
		if p.Confirm(h.ctx, bad[0], bad[1]) == nil || s.confirmationError() == nil || h.list(t).Members[0].ReadThrough != 0 {
			t.Fatal("invalid receipt advanced cursor")
		}
	}
	for range 2 {
		if err = p.Confirm(h.ctx, p.Call, content.Body); err != nil || s.confirmationError() != nil || h.list(t).Members[0].ReadThrough != 2 {
			t.Fatal("receipt did not settle", err)
		}
	}
}

func TestWorkerRejectsEmptyPageBeforeHandoff(t *testing.T) {
	h, s := unifiedReaderFixture(t, 0)
	if _, err := s.workerPage().Read(h.ctx); err == nil || s.confirmationError() != nil {
		t.Fatal("empty page left a pending receipt", err, s.confirmationError())
	}
}

func TestCodexBoundCLI(t *testing.T) {
	dir := t.TempDir()
	m, svc, req, _ := submissionRoomFixture(t, 5, dir)
	run := svc.collaborationExecution(req.AssignmentID)
	for _, kind := range []string{"dsh", "codex"} {
		b := svc.memberBackend(RunnerConfig{Kind: kind, Profile: "worker"})
		b.bindAssignment(run.Worker())
		if b.managedAssignment != req.AssignmentID || b.platformGuidance != nil || b.platformIdentities != nil {
			t.Fatal("managed worker lost role restrictions", kind)
		}
		if r := b.runtimeBinding(); r.backend != kind || r.device != "" || r.tools != toolsCollaboration || (r.input == inputRoomPage) != (kind == "codex") {
			t.Fatal("wrong managed worker binding", r)
		}
		input := UnreadChanged{MemberIdentity: run.Worker(), LatestSeq: run.Snapshot().HandoffSeq}
		if err := b.checkTurnInput(t.Context(), input); err != nil {
			t.Fatal("formal handoff rejected", kind, err)
		}
		input.LatestSeq--
		if err := b.checkTurnInput(t.Context(), input); err == nil {
			t.Fatal("worker admitted before handoff", kind)
		}
	}
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	env["TEAMX_ASSIGNMENT_ID"] = req.AssignmentID
	cli := workerCLI(agent.Launch{Workspace: dir, ToolEnv: env, ExecutionToken: env["TEAMX_EXECUTION_TOKEN"]})
	called := 0
	check := func(args []string) (string, int, error) { called++; return "PASS", 0, nil }
	for _, args := range [][]string{{"send"}, {"tools", "list"}, {"merge"}, {"status", "-endpoint=http://invalid"}, {"status", "--assignment", "another"}, {"message", "-input", "file"}} {
		if _, err := cli(t.Context(), args, "", check); err == nil {
			t.Fatal("override allowed", args)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "one.txt"), []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	text, err := cli(t.Context(), []string{"status", "--check", "--", "./verify"}, "", check)
	if err != nil || called != 1 || !strings.Contains(text, "checked_digest=") {
		t.Fatal(text, err, called)
	}
}

func TestCodexWorkerSessionTools(t *testing.T) {
	store := &Store{dir: t.TempDir()}
	id := MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "worker", MembershipID: "membership"}
	runner := RunnerConfig{Kind: "codex", Profile: "worker"}
	access := &serverAccess{}
	for _, remote := range []*remoteFactory{nil, {access: access, device: "device", repo: "repo"}} {
		svc := service{store: store, unifiedInputs: true, access: access, environment: []string{"DSH_SECRET=private"},
			dshProfiles: map[string]dshProfile{runner.Profile: {Instructions: codexWorkerInstructions, remote: remote}}}
		b := svc.memberBackend(runner)
		if b.checkRoomPageSession(id) == nil {
			t.Fatal("worker factory admitted an ordinary member")
		}
		b.managedAssignment = "assigned"
		if err := b.checkRoomPageSession(id); err != nil {
			t.Fatal("assigned worker rejected", err)
		}
		opts, err := b.componentOptions(adapterOptions(store, id), sessionReference{Directory: "session.json.dsh"})
		if err != nil {
			t.Fatal(err)
		}
		if opts.ToolEnv["TEAMX_ASSIGNMENT_ID"] != "assigned" || !opts.DisableSubagents || !strings.Contains(opts.Instructions, codexGuide) ||
			strings.Contains(opts.Instructions, "Input transport:") || opts.Environment != nil || opts.InputBridge || len(opts.MCPServers) != 0 {
			t.Fatal("worker lost assignment or gained ordinary tools")
		}
	}
}

func codexStartupFixture(t *testing.T) (*roomManager, collaborationStartupRequest) {
	t.Helper()
	t.Setenv("TEAMX_INTERNAL_WORKER", "codex")
	m, in, card := startupPolicyFixture(t, enableWorkerStartupFixture)
	if card.CodexModel == "" || card.WorkerBackend != "" {
		t.Fatal("missing opt-in choice", card.CodexModel)
	}
	return m, collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: "main", Integration: card.Selection.Integration, MaxParallelWorkers: 1, WorkerBackend: "codex"}
}

func TestCodexStartupAdmission(t *testing.T) {
	m, q := codexStartupFixture(t)
	t.Setenv("TEAMX_CODEX_BINARY", filepath.Join(t.TempDir(), "missing"))
	before := len(m.index.Rooms)
	for _, tc := range []struct {
		backend  string
		parallel int
		hint     string
	}{
		{"unknown", 1, "未知执行后端"}, {"codex", 2, "并发设为 1"}, {"codex", 1, "TEAMX_CODEX_BINARY"},
	} {
		q.WorkerBackend, q.MaxParallelWorkers = tc.backend, tc.parallel
		_, err := m.controlCollaborationStartup(t.Context(), q, "startup-confirm")
		if err == nil || !strings.Contains(err.Error(), "worker_backend") {
			t.Fatal("backend admitted", err)
		}
		if !strings.Contains(err.Error(), tc.hint) {
			t.Fatal("missing repair guidance", err)
		}
	}
	saved, err := m.readCollaborationStartupLocked(q.OperationID)
	if err != nil || saved.Version != q.Version || saved.Status != "waiting" || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("failed preflight changed intent or launched", err)
	}
	q.WorkerBackend = ""
	q.MaxParallelWorkers = 1
	checkStartupPreset(t, m, q, false)
}

func checkStartupPreset(t *testing.T, m *roomManager, q collaborationStartupRequest, wantCodex bool) {
	t.Helper()
	v, err := m.controlCollaborationStartup(t.Context(), q, "startup-confirm")
	if err != nil {
		t.Fatal(err)
	}
	card := v.(collaborationStartup)
	m.mu.Lock()
	_, config, found, err := m.readCollaborationCreate(q.OperationID)
	m.mu.Unlock()
	if err != nil || !found || codexPreset(config.Collaboration) != wantCodex || (card.WorkerBackend == "codex") != wantCodex {
		t.Fatal("wrong frozen preset", card.Status, card.Blocker, card.Launch, err)
	}
	if card.Launch == nil || card.Launch.Room == nil || card.Status != "completed" || card.Launch.Status != "dispatch_enabled" {
		t.Fatal("expected dispatch", card.Status, card.Launch)
	}
	t.Log("launch receipt", card.Status, card.Launch.Status, card.Launch.FailedStage)
	// Exercise the original reservation without committing a second assignment.
	m.mu.Lock()
	j, err := m.loadCollaborationJournal(config.RoomIdentity)
	if err == nil && len(j.Assignments) == 0 {
		err = m.reserveCollaborationMember(collaborationMemberRequest{OperationID: "reserve-probe", Task: q.Integration, Preset: collaborationWorkerID}, "prepare", config, &j)
	}
	m.mu.Unlock()
	if err != nil || len(j.Assignments) != 1 {
		t.Fatal("member reservation", err)
	}
	worker := j.Assignments[0].Member
	if worker.Runner.Kind != card.WorkerBackend || config.Members[0].Runner.Kind != "dsh" || wantCodex && worker.ModelSelection != nil {
		t.Fatal("worker or Lead lost backend", worker.Runner.Kind, config.Members[0].Runner.Kind)
	}
	q.Version = card.Version
	q.WorkerBackend = map[bool]string{true: "dsh", false: "codex"}[wantCodex]
	if _, err := m.controlCollaborationStartup(t.Context(), q, "startup-confirm"); err == nil {
		t.Fatal("retry changed backend")
	}
}

func consumeWorkerPage(ctx context.Context, s *service, id MemberIdentity) (string, error) {
	a, err := s.store.LoadAgent(id)
	if err != nil {
		return "", err
	}
	storage, err := s.inputStorage(id)
	if err != nil {
		return "", err
	}
	execution := workExecution(a.Turn)
	input, err := newInputSession(ctx, s, storage, execution.Generation, execution.Turn, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		return "", err
	}
	page := input.workerPage()
	content, err := page.Read(ctx)
	if err != nil {
		return "", err
	}
	return content.Body, page.Confirm(ctx, page.Call, content.Body)
}
