//go:build e2e && darwin

package room

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCodexWorkerReviewedJourney(t *testing.T) {
	if os.Getenv("TEAMX_CODEX_ONLINE") != "1" {
		t.Skip("requires isolated online worker")
	}
	t.Setenv("TEAMX_INTERNAL_WORKER", "codex")
	reviewedWorkerJourney(t, journeyModel(t, true), func(m *roomManager, svc *service, req collaborationExecutionRequest, ws string) {
		for name, data := range map[string]string{"one.txt": "one\none\n", "verify": "#!/bin/sh\nprintf 'one\\n' | cmp - one.txt && echo PASS\n"} {
			if err := os.WriteFile(filepath.Join(ws, name), []byte(data), 0700); err != nil {
				t.Fatal(err)
			}
		}
		id := svc.collaborationExecution(req.AssignmentID).Worker()
		run := svc.collaborationExecution(req.AssignmentID)
		seq := run.Snapshot().HandoffSeq
		state := historyRoom(int(seq-1), "earlier")
		message := "Assignment" + req.AssignmentID + "，删除 one.txt 的重复行，只保留 one 和末尾换行。只允许修改 one.txt，必须通过 collaboration status --check -- ./verify 验证并记录真实输出。使用 submit_delivery 交付，操作 --id auto-room-delivery。"
		state.RoomIdentity = id.RoomIdentity
		state.Members[0].AgentID = id.AgentID
		state.Members[0].MembershipID = id.MembershipID
		state.Version = collaborationRoomVersion
		lead := run.Lead()
		state.Members = append(state.Members, MemberState{AgentID: lead.AgentID, MembershipID: lead.MembershipID, Participation: ParticipationLead, Runner: RunnerConfig{Kind: "dsh", Profile: "lead"}})
		state.InputLog = &roomLogRoot{Version: 1}
		state.Members[0].ReadThrough = seq - 1
		runner := RunnerConfig{Kind: "codex", Profile: "collaboration/" + id.AgentID}
		state.Members[0].Runner = runner
		state.Members[0].Participation = ParticipationWorker
		h := newRoomHarnessWithTimeout(t, state, nil, 5*time.Minute)
		roomCall[PostReceipt](t, h, directedRequest(h, agentCallerIdentity(lead), "assignment", message, id.MembershipID))
		a := AgentSnapshot{Version: formatVersion, MemberIdentity: id, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: seq, StartReadThrough: seq - 1}}
		if err := h.store.SaveAgent(a); err != nil {
			t.Fatal(err)
		}
		server, _ := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
		host := &service{ctx: h.ctx, info: svc.info, store: h.store, room: h.addr, access: m.config.access, unifiedInputs: true, inputAdapters: storageAdapters(), endpoint: server.URL, cliPath: productionFixtureCLI(t), dshProfiles: map[string]dshProfile{runner.Profile: codexProfile(ws, codexWorkerInstructions)}}
		host.addCollaborationExecution(run)
		opts := SessionOptions{MemberIdentity: id, CLIEnv: host.toolEnv(id), CLIPath: host.cliPath, StatePath: filepath.Join(h.store.dir, "agents", id.MembershipID, "session.json")}
		c, err := host.executionBackend(runner, false).OpenSession(h.ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Close(h.ctx); err != nil {
			t.Fatal(err)
		}
		recovery, err := host.inspectBackendRecovery(opts, runner, a, true)
		if err != nil || !recovery.resume {
			t.Fatal(err, recovery.blocked)
		}
		c, err = host.executionBackend(runner, true).OpenSession(h.ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		err = c.Run(h.ctx, UnreadChanged{MemberIdentity: id, LatestSeq: seq, NewestUnreadSeq: seq, UnreadCount: 1})
		if closeErr := c.Close(h.ctx); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
		data, err := os.ReadFile(filepath.Join(ws, "one.txt"))
		if err != nil || string(data) != "one\n" || h.list(t).Members[0].ReadThrough != seq {
			t.Fatal("worker evidence incomplete", err)
		}
	})
}

func TestCodexStartupOnline(t *testing.T) {
	if os.Getenv("TEAMX_CODEX_ONLINE") != "1" {
		t.Skip("requires local Codex login")
	}
	m, q := codexStartupFixture(t)
	checkStartupPreset(t, m, q, true)
}
