package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func collaborationConsumeInput(ctx context.Context, s *service, id MemberIdentity) error {
	a, err := s.store.LoadAgent(id)
	if err != nil {
		return err
	}
	storage, err := s.inputStorage(id)
	if err != nil {
		return err
	}
	exec := workExecution(a.Turn)
	input, err := newInputSession(ctx, s, storage, exec.Generation, exec.Turn, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		return err
	}
	data, _ := json.Marshal(map[string]any{"stream_ref": roomStreamRef(id)})
	_, flush, release, err := input.readStream(ctx, "lifecycle-formal-read", data)
	if release != nil {
		defer release()
	}
	if err != nil {
		return err
	}
	if err = flush(ctx); err != nil {
		return err
	}
	release()
	return input.receiveCall(ctx, "lifecycle-formal-read")
}

func TestCollaborationLifecycleDeliveryWakesLeadAndPublishesAcceptance(t *testing.T) {
	parallelFixtureTest(t)
	var manager *roomManager
	var assignment string
	var workerTurns atomic.Int32
	handedOff, accepted := make(chan struct{}), make(chan error, 1)
	m, room, req, dir := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		if id == s.collaborationRun.Lead() {
			select {
			case <-handedOff:
			case <-ctx.Done():
				return ctx.Err()
			}
			if err := collaborationConsumeInput(ctx, s, id); err != nil {
				accepted <- err
				return err
			}
			finish := collaborationTestAccept(t, manager, collaborationExecutionRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(id), AssignmentID: assignment, OperationID: "lead-finish-delivery", Action: taskapi.CloseCompleted})
			_, err := manager.collaborationExecutionOperation(ctx, finish, "finish")
			if err == nil {
				_, err = callRoomWrite[PostReceipt](ctx, s.room, PostMessage{RoomIdentity: id.RoomIdentity, Caller: agentCallerIdentity(id), ClientMessageID: "lead-public-acceptance", Text: "已核验保存的交付，任务已完成。"})
			}
			accepted <- err
			return err
		}
		workerTurns.Add(1)
		if err := collaborationConsumeInput(ctx, s, id); err != nil {
			return err
		}
		delivery := collaborationTestDelivery()
		if _, err := manager.collaborationExecutionOperation(ctx, collaborationExecutionRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(id), AssignmentID: assignment, OperationID: "worker-saved-delivery", Delivery: &delivery}, "delivery"); err != nil {
			return err
		}
		_, err := manager.coordinateCollaboration(ctx, collaborationCoordinationRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(id), AssignmentID: assignment, OperationID: "worker-handoff-after-delivery", TargetMembershipID: s.collaborationRun.Lead().MembershipID, Text: "请核验已保存的准确交付版本。"}, "message")
		if err != nil {
			return err
		}
		close(handedOff)
		return nil
	}, nil, true)
	manager, assignment = m, req.AssignmentID
	collaborationExecutionOperation(t, m, "start", req)
	select {
	case err := <-accepted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("delivery/handoff did not reach the automatically started lead")
	}
	v := collaborationExecutionOperation(t, m, "status", req)
	if v.Phase != "completed" || !v.LocalSettled || v.Assignment.ID != assignment || workerTurns.Load() != 1 || !strings.HasPrefix(v.AcceptedBy, "agent:") {
		t.Fatal(v, workerTurns.Load())
	}
	state, err := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if msg, ok := state.lastPublicMessage(); !ok || msg.ClientMessageID != "lead-public-acceptance" {
		t.Fatal("no public progress after acceptance", msg)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	if strings.Count(string(calls), `"claim", "2"`) != 1 {
		t.Fatal("native claim was replayed", string(calls))
	}
}

func TestCollaborationLifecycleReportingPreservesExecutionAndTargetGates(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req := collaborationWorkerFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	collaborationExecutionOperation(t, m, "start", req)
	m.mu.Lock()
	s, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	run := s.collaborationRun
	delivery := req
	d := collaborationTestDelivery()
	delivery.Delivery, delivery.OperationID = &d, "saved-delivery-for-report"
	collaborationExecutionOperation(t, m, "delivery", delivery)
	msg := collaborationCoordinationRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(run.Worker()), AssignmentID: req.AssignmentID, OperationID: "report-after-delivery", TargetMembershipID: run.Lead().MembershipID, Text: "Saved delivery needs acceptance."}
	first, err := m.coordinateCollaboration(t.Context(), msg, "message")
	if err != nil {
		t.Fatal(err)
	}
	if run.Admitted() || !run.CanReport() {
		t.Fatal("reporting enabled task execution")
	}
	compact := msg
	compact.TargetMembershipID = ""
	compact.MessageTarget = &collaborationMessageTarget{Kind: "lead"}
	if replay, err := m.coordinateCollaboration(t.Context(), compact, "message"); err != nil || replay != first {
		t.Fatal("compact delivery-ready report", replay, err)
	}
	compact.OperationID = "compact-report-to-self"
	compact.MessageTarget = &collaborationMessageTarget{Kind: "assignment", ID: req.AssignmentID}
	if _, err := m.coordinateCollaboration(t.Context(), compact, "message"); !errors.Is(err, ErrBusy) {
		t.Fatal("compact target bypassed execution gate", err)
	}
	msg.OperationID = "report-to-self"
	msg.TargetAssignmentID, msg.TargetMembershipID = req.AssignmentID, run.Worker().MembershipID
	if _, err = m.coordinateCollaboration(t.Context(), msg, "message"); !errors.Is(err, ErrBusy) {
		t.Fatal("delivery bypassed peer execution gate", err)
	}
	msg.OperationID = "report-forged-target"
	msg.TargetAssignmentID, msg.TargetMembershipID = "", "other-member"
	if _, err = m.coordinateCollaboration(t.Context(), msg, "message"); err == nil {
		t.Fatal("forged target accepted")
	}
	run.Freeze(true)
	compact.OperationID = "compact-report-after-pause"
	compact.MessageTarget = &collaborationMessageTarget{Kind: "lead"}
	if _, err := m.coordinateCollaboration(t.Context(), compact, "message"); !errors.Is(err, ErrBusy) {
		t.Fatal("compact target bypassed global pause", err)
	}
	msg.OperationID = "report-after-global-pause"
	msg.TargetMembershipID = run.Lead().MembershipID
	if _, err = m.coordinateCollaboration(t.Context(), msg, "message"); !errors.Is(err, ErrBusy) {
		t.Fatal("global pause bypassed", err)
	}
	msg.OperationID = "report-after-delivery"
	if replay, err := m.coordinateCollaboration(t.Context(), msg, "message"); err != nil || replay.(PostReceipt).Seq != first.(PostReceipt).Seq {
		t.Fatal("saved receipt changed", replay, err)
	}
}

func TestCollaborationLifecycleLeadHonorsGlobalAndMemberPause(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req := collaborationWorkerFixture(t, nil, true)
	collaborationExecutionOperation(t, m, "start", req)
	m.mu.Lock()
	s, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	lead := s.collaborationRun.Lead()
	if v, err := s.target(lead.MembershipID).Call[MemberStatus](t.Context(), InspectMember{lead}); err != nil || v.Paused {
		t.Fatal("lead was not restored", v, err)
	}
	control := req
	control.OperationID, control.Action, control.ExpectedRevision = "pause-entire-collaboration", "pause", 1
	paused, err := m.controlCollaboration(control)
	if err != nil {
		t.Fatal(err)
	}
	if s.collaborationAdmitted(lead) {
		t.Fatal("globally paused lead still admitted")
	}
	saved, err := s.store.loadScheduling(lead)
	if err != nil || !saved.Enabled {
		t.Fatal("global pause erased independent lead intent", saved, err)
	}
	// A separate member-level pause must survive global continue.
	if _, err = s.control(t.Context(), apiRequest{AgentID: lead.AgentID, MembershipID: lead.MembershipID}, "pause"); err != nil {
		t.Fatal(err)
	}
	control.OperationID, control.Action, control.ExpectedRevision = "continue-entire-collaboration", "continue", paused.Revision
	if _, err = m.controlCollaboration(control); err != nil {
		t.Fatal(err)
	}
	if v, err := s.target(lead.MembershipID).Call[MemberStatus](t.Context(), InspectMember{lead}); err != nil || !v.Paused {
		t.Fatal("continue overrode lead's own pause", v, err)
	}
}

func TestCollaborationLifecycleRestartPreservesGlobalPauseAndLeadIntent(t *testing.T) {
	parallelFixtureTest(t)
	var leadTurns, workerTurns atomic.Int32
	m, room, req := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		if id == s.collaborationRun.Lead() {
			leadTurns.Add(1)
		} else {
			workerTurns.Add(1)
		}
		return collaborationConsumeInput(ctx, s, id)
	}, true)
	collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	lead := svc.collaborationRun.Lead()
	deadline := time.Now().Add(8 * time.Second)
	for {
		v, err := svc.target(lead.MembershipID).Call[MemberStatus](t.Context(), InspectMember{lead})
		if err != nil {
			t.Fatal(err)
		}
		if v.Agent.TurnNumber > 0 && !v.Active && v.Agent.Turn != nil && v.Agent.Turn.Status == "completed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lead did not settle", v)
		}
		time.Sleep(10 * time.Millisecond)
	}
	control := req
	control.OperationID, control.Action, control.ExpectedRevision = "global-pause-before-restart", "pause", 1
	paused, err := m.controlCollaboration(control)
	if err != nil {
		t.Fatal(err)
	}
	beforeLead, beforeWorker := leadTurns.Load(), workerTurns.Load()
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	opened := openRoomOK(t, restored, room, "reopen-globally-paused")
	if opened.collaborationAdmitted(lead) {
		t.Fatal("restart ignored global pause")
	}
	if v, err := opened.target(lead.MembershipID).Call[MemberStatus](t.Context(), InspectMember{lead}); err != nil || !v.Paused {
		t.Fatal(v, err)
	}
	control.ServiceEpoch = restored.epoch
	control.OperationID, control.Action, control.ExpectedRevision = "continue-after-global-restart", "continue", paused.Revision
	if _, err = restored.controlCollaboration(control); err != nil {
		t.Fatal(err)
	}
	if v, err := opened.target(lead.MembershipID).Call[MemberStatus](t.Context(), InspectMember{lead}); err != nil || v.Paused {
		t.Fatal("saved lead intent was not restored", v, err)
	}
	if leadTurns.Load() != beforeLead || workerTurns.Load() != beforeWorker {
		t.Fatal("restart replayed a settled model turn", leadTurns.Load(), workerTurns.Load())
	}
}
