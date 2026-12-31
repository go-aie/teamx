package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCollaborationRecoveryPauseContinueKeepsIdentityAndHandoff(t *testing.T) {
	parallelFixtureTest(t)
	var turns atomic.Int32
	entered := make(chan struct{}, 2)
	m, _, req, dir := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error {
		turns.Add(1)
		entered <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}, nil)
	start := collaborationExecutionOperation(t, m, "start", req)
	<-entered
	req.OperationID = "pause-recovery"
	req.ExpectedRevision = collaborationExecutionOperation(t, m, "status", req).ControlRevision
	paused := collaborationExecutionOperation(t, m, "pause", req)
	if !paused.Paused || turns.Load() != 1 {
		t.Fatal(paused, turns.Load())
	}
	// Exact receipt replay ignores a later record revision.
	collaborationExecutionOperation(t, m, "pause", req)
	req.OperationID = "continue-recovery"
	req.ExpectedRevision = paused.ControlRevision
	resumed := collaborationExecutionOperation(t, m, "continue", req)
	select {
	case <-entered:
	case <-time.After(8 * time.Second):
		t.Fatal("continuation did not execute", resumed)
	}
	if resumed.Assignment != start.Assignment || resumed.HandoffSeq != start.HandoffSeq {
		t.Fatal("identity or input replaced", resumed)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	if strings.Count(string(calls), `"claim", "2"`) != 1 {
		t.Fatal("claim replayed", string(calls))
	}
	req.OperationID = "stop-recovery"
	stopped := collaborationExecutionOperation(t, m, "stop", req)
	if stopped.Phase != "released" || !stopped.LocalSettled {
		t.Fatal(stopped)
	}
}

func TestCollaborationRecoveryRetiresExecutedMemberAndUsesNewIdentity(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req := collaborationWorkerFixture(t, nil)
	first := collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	req.OperationID = "stop-before-retire"
	collaborationExecutionOperation(t, m, "stop", req)
	read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
	retire := collaborationMemberTestRequest(m, room, "retire-recovery")
	retire.ExpectedRevision = read.Revision
	retire.AssignmentID = req.AssignmentID
	archived := collaborationMemberOperation(t, m, "retire", retire)
	if archived.Assignments[0].Phase != "archived" {
		t.Fatal(archived)
	}
	prepare := collaborationMemberTestRequest(m, room, "new-recovery")
	prepare.ExpectedRevision = archived.Revision
	prepare.Task = first.Assignment.Task
	prepare.Preset = "developer"
	next := collaborationMemberOperation(t, m, "prepare", prepare)
	if next.Assignments[1].Worker == first.Assignment.Worker {
		t.Fatal("reused worker identity")
	}
	req.AssignmentID = next.Assignments[1].ID
	req.OperationID = "blocked-by-stop"
	req.ExpectedRevision = next.Revision
	if w := managerHTTP(m, "/v1/collaboration/start", req); w.Code == 200 {
		t.Fatal("stopped task was restarted")
	}
}

func TestCollaborationRecoveryGlobalPauseIsDurableAndDoesNotRelease(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req, dir := collaborationExecutionFixture(t, nil, nil)
	collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	control := req
	control.OperationID = "global-pause"
	control.Action = "pause"
	control.ExpectedRevision = 1
	w := managerHTTP(m, "/v1/collaboration/control", control)
	var v collaborationControl
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || !v.Paused || !v.DispatchPaused {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := managerHTTP(m, "/v1/collaboration/control", control); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	persisted, e := m.loadCollaborationControl(room.RoomIdentity)
	if e != nil || !persisted.Paused {
		t.Fatal(persisted, e)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	if strings.Contains(string(calls), `"release"`) {
		t.Fatal("pause released native claim")
	}
	status := collaborationExecutionOperation(t, m, "status", req)
	req.OperationID = "blocked-continue"
	req.ExpectedRevision = status.ControlRevision
	if w := managerHTTP(m, "/v1/collaboration/continue", req); w.Code == 200 {
		t.Fatal("assignment bypassed global pause")
	}
}

func TestCollaborationRecoveryRestartReconcilesPausedClaimWithoutModelReplay(t *testing.T) {
	parallelFixtureTest(t)
	var turns atomic.Int32
	m, room, req, dir := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, _ context.Context) error { turns.Add(1); return nil }, nil)
	collaborationExecutionOperation(t, m, "start", req)
	before := waitCollaborationExecution(t, m, req, "needs_attention")
	req.OperationID = "pause-before-restart"
	req.ExpectedRevision = before.ControlRevision
	collaborationExecutionOperation(t, m, "pause", req)
	if e := m.close(); e != nil {
		t.Fatal(e)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory = m.factory
	restored.config = m.config
	restored.platformHTTP = m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	req.ServiceEpoch = restored.epoch
	opened := openRoomOK(t, restored, room, "restore-recovery")
	after := collaborationExecutionOperation(t, restored, "status", req)
	if !after.Paused || opened.collaborationRun.Admitted() || after.HandoffSeq != before.HandoffSeq || after.Assignment != before.Assignment || turns.Load() != 1 {
		t.Fatal(after, turns.Load())
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	if strings.Count(string(calls), `"claim", "2"`) != 1 || strings.Contains(string(calls), `"release"`) {
		t.Fatal("restart replayed native mutation", string(calls))
	}
	req.OperationID = "continue-after-restart"
	req.ExpectedRevision = after.ControlRevision
	collaborationExecutionOperation(t, restored, "continue", req)
	req.OperationID = "stop-restored"
	collaborationExecutionOperation(t, restored, "stop", req)
}

func TestCollaborationRecoveryFormallyReadWorkContinuesWithoutNewInput(t *testing.T) {
	parallelFixtureTest(t)
	var turns atomic.Int32
	var rootWork atomic.Value
	firstRead := make(chan struct{})
	m, room, req := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		a, e := s.store.LoadAgent(id)
		if e != nil {
			return e
		}
		if turns.Add(1) > 1 {
			if a.Turn.WorkID != rootWork.Load().(string) {
				return fmt.Errorf("continuation root changed")
			}
			return nil
		}
		rootWork.Store(a.Turn.WorkID)
		p, e := s.inputStorage(id)
		if e != nil {
			return e
		}
		execution := workExecution(a.Turn)
		input, e := newInputSession(ctx, s, p, execution.Generation, execution.Turn, false, func(ctx context.Context) error { return ctx.Err() })
		if e != nil {
			return e
		}
		data, _ := json.Marshal(map[string]any{"stream_ref": roomStreamRef(id)})
		_, flush, release, e := input.readStream(ctx, "read-before-interrupt", data)
		if release != nil {
			defer release()
		}
		if e != nil {
			return e
		}
		if e = flush(ctx); e != nil {
			return e
		}
		release()
		if e = input.receiveCall(ctx, "read-before-interrupt"); e != nil {
			return e
		}
		close(firstRead)
		<-ctx.Done()
		return ctx.Err()
	})
	start := collaborationExecutionOperation(t, m, "start", req)
	<-firstRead
	before, e := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	if e != nil {
		t.Fatal(e)
	}
	req.OperationID = "pause-read-work"
	req.ExpectedRevision = collaborationExecutionOperation(t, m, "status", req).ControlRevision
	paused := collaborationExecutionOperation(t, m, "pause", req)
	req.OperationID = "continue-read-work"
	req.ExpectedRevision = paused.ControlRevision
	collaborationExecutionOperation(t, m, "continue", req)
	completed := waitCollaborationExecution(t, m, req, "needs_attention")
	after, e := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	if e != nil {
		t.Fatal(e)
	}
	if completed.WorkID != rootWork.Load().(string) || completed.Turn != 2 || completed.HandoffSeq != start.HandoffSeq {
		t.Fatal(completed)
	}
	if len(after.Messages) != len(before.Messages)+1 { // one attention event, no second assignment body
		count := 0
		for _, msg := range after.Messages {
			if msg.Directed != nil && msg.Directed.Category == "assignment_ready" {
				count++
			}
		}
		if count != 1 {
			t.Fatal("recovery manufactured another task input", count)
		}
	}
	for _, member := range after.Members {
		if member.MembershipID == start.Assignment.Worker.MembershipID && member.ReadThrough != start.HandoffSeq {
			t.Fatal("recovery rewrote readthrough", member)
		}
	}
	req.OperationID = "stop-read-work"
	collaborationExecutionOperation(t, m, "stop", req)
}

func TestCollaborationRecoveryControlStopArchivesAndExplicitTaskContinue(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req := collaborationWorkerFixture(t, nil)
	first := collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	control := req
	control.OperationID = "control-stop-task"
	control.ExpectedRevision = 1
	control.Action = "stop_task"
	w := managerHTTP(m, "/v1/collaboration/control", control)
	var stopped collaborationControl
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &stopped) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := managerHTTP(m, "/v1/collaboration/control", control); w.Code != 200 {
		t.Fatal("stop receipt replay", w.Code, w.Body.String())
	}
	state := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
	if state.Assignments[0].Phase != "archived" {
		t.Fatal(state)
	}
	control.OperationID = "clear-task-stop"
	control.ExpectedRevision = stopped.Revision
	control.AssignmentID = ""
	control.Task = first.Assignment.Task
	control.Action = "continue_task"
	var resumed collaborationControl
	if w := managerHTTP(m, "/v1/collaboration/control", control); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &resumed) != nil || len(resumed.Stopped) != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := managerHTTP(m, "/v1/collaboration/control", control); w.Code != 200 {
		t.Fatal("continue receipt replay", w.Code, w.Body.String())
	}
	duplicate := control
	duplicate.OperationID = "second-continue"
	duplicate.ExpectedRevision = resumed.Revision
	if w := managerHTTP(m, "/v1/collaboration/control", duplicate); w.Code != 409 || !strings.Contains(w.Body.String(), "task_not_stopped") {
		t.Fatal("repeat continue", w.Code, w.Body.String())
	}
	prepare := collaborationMemberTestRequest(m, room, "prepare-after-continue")
	prepare.ExpectedRevision = state.Revision
	prepare.Task = first.Assignment.Task
	prepare.Preset = "developer"
	next := collaborationMemberOperation(t, m, "prepare", prepare)
	if next.Assignments[1].Worker == first.Assignment.Worker {
		t.Fatal("new task inherited old membership")
	}
}

func TestCollaborationRecoveryOpensArchivedWorkersWithoutRevivingThem(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req, dir := collaborationExecutionFixture(t, nil, nil)
	started := collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	req.OperationID = "stop-for-archived-open"
	stopped := collaborationExecutionOperation(t, m, "stop", req)
	if !stopped.LocalSettled || stopped.Phase != "released" {
		t.Fatal(stopped)
	}
	read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
	retire := collaborationMemberTestRequest(m, room, "retire-for-archived-open")
	retire.AssignmentID = req.AssignmentID
	retire.ExpectedRevision = read.Revision
	collaborationMemberOperation(t, m, "retire", retire)
	catalog, config, factory := m.platformCatalog, m.config, m.factory
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	// Both reopen paths start from the same settled archive. Copy only after
	// shutdown so each manager owns its own index, execution and open receipt.
	for _, unsettled := range []bool{false, true} {
		t.Run(fmt.Sprintf("unsettled=%t", unsettled), func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "archive")
			copyPrivateStore(t, m.store.dir, root)
			restored := testManagerWithCatalog(t, root, nil, catalog)
			restored.config, restored.factory = config, factory
			restored.platformHTTP = m.platformHTTP
			restored.config.access, _, _ = accessFixture(t)
			if unsettled {
				record, err := restored.loadCollaborationExecution(room.RoomIdentity, req.AssignmentID)
				if err != nil {
					t.Fatal(err)
				}
				record.LocalSettled = false
				if err := restored.saveCollaborationExecution(room.RoomIdentity, record); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(restored.collaborationExecutionPath(room.RoomIdentity, req.AssignmentID))
			if err != nil {
				t.Fatal(err)
			}
			calls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
			beginManagedOpen(t, restored, room, "reopen-archived")
			opened := awaitLatestOpen(t, restored)
			if unsettled {
				if opened.Status != "failed" {
					t.Fatal("unsettled archived execution admitted", opened)
				}
				return
			}
			if opened.Status != "completed" {
				t.Fatal(opened)
			}
			restored.mu.Lock()
			svc, _ := restored.runtimeServiceLocked(room.RoomIdentity)
			restored.mu.Unlock()
			run := svc.collaborationExecution(req.AssignmentID)
			if run == nil || run.Admitted() || run.Snapshot().Assignment != started.Assignment || !svc.target(started.Assignment.Worker.MembershipID).IsZero() {
				t.Fatal("archived worker was revived")
			}
			state, err := svc.store.LoadRoom()
			if err != nil || len(state.Members) != 1 {
				t.Fatal("archived member rejoined roster", err, state.Members)
			}
			after, err := os.ReadFile(restored.collaborationExecutionPath(room.RoomIdentity, req.AssignmentID))
			if err != nil || string(before) != string(after) {
				t.Fatal("settled execution was rewritten", err)
			}
			afterCalls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
			if string(calls) != string(afterCalls) {
				t.Fatal("archived restore replayed a native mutation")
			}
		})
	}
}
