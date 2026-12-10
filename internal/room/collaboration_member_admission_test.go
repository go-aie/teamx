package room

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationExistingWorkerProgressDuringMemberPreparation(t *testing.T) {
	m, room, req, _ := collaborationExecutionFixture(t, nil, nil)
	collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	// Give this fixture a second task in its frozen scope for its later membership transaction.
	entry, err := m.workspaceRoom(room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	config, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		t.Fatal(err)
	}
	task := config.Collaboration.Definition.Tasks[0]
	task.NativeID = "3"
	config.Collaboration.Definition.Tasks = append(config.Collaboration.Definition.Tasks, task)
	if err := m.store.save(filepath.Join(m.roomDir(room.RoomID), "room-config.json"), config, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	entry, err = m.workspaceRoom(room.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	config, err = m.readWorkspaceRoomConfig(entry)
	original, readErr := m.loadCollaborationJournal(room.RoomIdentity)
	if err != nil || readErr != nil {
		m.mu.Unlock()
		t.Fatal(err, readErr)
	}
	j := original
	prepare := collaborationMemberRequest{RoomIdentity: room.RoomIdentity, OperationID: "pending-peer", Task: task, Preset: "developer"}
	if err := m.reserveCollaborationMember(prepare, "prepare", config, &j); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	if err := m.saveCollaborationJournal(j); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	rt := m.reserveRuntimeLocked(room.RoomIdentity)
	rt.collaborationMemberOperation = j.Pending.OperationID
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if err := m.saveCollaborationJournal(original); err != nil {
			t.Error(err)
		}
		m.finishRuntimeLocked(rt, nil)
	}()
	worker := req
	worker.ServiceInfo = svc.info
	worker.Caller = agentCaller(v.Assignment.Worker.AgentID, v.Assignment.Worker.MembershipID)
	worker.OperationID = "checkpoint-with-peer-preparing"
	worker.Checkpoint = taskapi.Checkpoint{Stage: "plan", Progress: "Original worker retains its admitted work"}
	if _, err := m.collaborationExecutionOperation(context.Background(), worker, "status"); err != nil {
		t.Fatal("peer preparation blocked status", err)
	}
	if _, err := m.collaborationExecutionOperation(context.Background(), worker, "checkpoint"); err != nil {
		t.Fatal("peer preparation blocked checkpoint", err)
	}
	if _, err := m.collaborationExecutionOperation(context.Background(), req, "status"); !errors.Is(err, ErrBusy) {
		t.Fatal("human management crossed membership gate", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := j.Assignments[len(j.Assignments)-1].Worker
	if m.unchangedCollaborationMemberLocked(rt, pending) {
		t.Fatal("uncommitted new member admitted")
	}
	oldOwner := rt.collaborationMemberOperation
	rt.collaborationMemberOperation = "different-runtime-owner"
	if err := m.checkToolMemberLocked(context.Background(), toolsRequest{ServiceInfo: worker.ServiceInfo, Caller: worker.Caller}); !errors.Is(err, ErrBusy) {
		t.Fatal("stale membership journal bypassed another operation", err)
	}
	rt.collaborationMemberOperation = oldOwner
	m.busy = true
	err = m.checkToolMemberLocked(context.Background(), toolsRequest{ServiceInfo: worker.ServiceInfo, Caller: worker.Caller})
	m.busy = false
	if !errors.Is(err, ErrBusy) {
		t.Fatal("membership bypassed manager gate", err)
	}
	m.platformMemberChanges = map[MemberIdentity]bool{v.Assignment.Worker: true}
	err = m.checkToolMemberLocked(context.Background(), toolsRequest{ServiceInfo: worker.ServiceInfo, Caller: worker.Caller})
	delete(m.platformMemberChanges, v.Assignment.Worker)
	if !errors.Is(err, ErrBusy) {
		t.Fatal("membership bypassed platform replacement", err)
	}
}
