package room

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationAcceptanceTechnicalRequestRunsOriginalMember(t *testing.T) {
	parallelFixtureTest(t)
	technicalRequestJourney(t, collaborationConsumeInput)
}

func technicalRequestJourney(t *testing.T, consume func(context.Context, *service, MemberIdentity) error) {
	t.Helper()
	var turns atomic.Int32
	m, room, req := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		if err := consume(ctx, s, id); err != nil {
			return err
		}
		turns.Add(1)
		return nil
	})
	initial := collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	d := collaborationTestDelivery()
	delivery := req
	delivery.OperationID = "original-delivery"
	delivery.Delivery = &d
	ready := collaborationExecutionOperation(t, m, "delivery", delivery)
	accepted := req
	accepted.OperationID = "original-finish"
	accepted.Action = taskapi.CloseCompleted
	accepted = collaborationTestAccept(t, m, accepted)
	// Normal directed messages preserve delivery_ready's closed business admission.
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	_, err := m.coordinateCollaboration(t.Context(), collaborationCoordinationRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller, AssignmentID: req.AssignmentID, OperationID: "ordinary-message", TargetAssignmentID: req.AssignmentID, TargetMembershipID: initial.Assignment.Worker.MembershipID, Text: "Please inspect the saved evidence"}, "message")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	run := svc.collaborationExecution(req.AssignmentID)
	if turns.Load() != 1 || run.Admitted() {
		t.Fatal("ordinary message resumed delivered worker", turns.Load())
	}
	q := req
	q.OperationID = "supplement-tests"
	q.ExpectedRevision = run.Snapshot().Revision
	q.Technical = &collaboration.TechnicalInput{DeliveryID: ready.DeliveryID, AcceptanceID: accepted.AcceptanceID, Kind: "verification", Summary: "Supplement exact-version tests; do not change task scope"}
	admitted := collaborationExecutionOperation(t, m, "request_changes", q)
	if admitted.Assignment.Worker != initial.Assignment.Worker || admitted.HandoffSeq != initial.HandoffSeq || len(admitted.TechnicalRequests) != 1 || admitted.TechnicalRequests[0].Seq == 0 {
		t.Fatal(admitted)
	}
	waitCollaborationExecution(t, m, req, "needs_attention")
	replay := collaborationExecutionOperation(t, m, "request_changes", q)
	if len(replay.TechnicalRequests) != 1 || turns.Load() != 2 {
		t.Fatal("request replay duplicated work", replay, turns.Load())
	}
	if w := managerHTTP(m, "/v1/collaboration/finish", accepted); w.Code < 400 {
		t.Fatal("old acceptance completed technical work", w.Body.String())
	}
	revised := req
	revised.OperationID = "verified-delivery"
	revised.SupersedesDeliveryID = ready.DeliveryID
	revised.ExpectedRevision = run.Snapshot().Revision
	revised.Delivery = &d
	current := collaborationExecutionOperation(t, m, "delivery", revised)
	// The original delivery receipt neither emits a new event nor changes current.
	old := collaborationExecutionOperation(t, m, "delivery", delivery)
	if old.DeliveryID != current.DeliveryID || len(old.DeliveryVersions) != 2 {
		t.Fatal(old)
	}
	finish := req
	finish.OperationID = "complete-verified"
	finish.Action = taskapi.CloseCompleted
	finish = collaborationTestAccept(t, m, finish)
	done := collaborationExecutionOperation(t, m, "finish", finish)
	if done.Phase != "completed" || !done.LocalSettled || turns.Load() != 2 {
		t.Fatal(done, turns.Load())
	}
	state, err := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, msg := range state.Messages {
		if msg.ClientMessageID == collaborationDerivedID("technical", q.OperationID, req.AssignmentID) {
			count++
			if msg.Author != humanCaller.Author || msg.Directed.Targets[0] != initial.Assignment.Worker.MembershipID {
				t.Fatal(msg)
			}
		}
	}
	if count != 1 {
		t.Fatal("lost or duplicate technical input", count)
	}
	b, _ := json.Marshal(done)
	if strings.Contains(string(b), "fixture-run-private") || strings.Contains(string(b), "ClaimRef") {
		t.Fatal("private claim leaked")
	}
}

func TestCollaborationAcceptancePrewriteFailureReusesSettledMember(t *testing.T) {
	parallelFixtureTest(t)
	var turns atomic.Int32
	m, _, req, dir := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		if err := collaborationConsumeInput(ctx, s, id); err != nil {
			return err
		}
		turns.Add(1)
		return nil
	}, nil)
	initial := collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	d := collaborationTestDelivery()
	delivery := req
	delivery.OperationID = "prewrite-delivery"
	delivery.Delivery = &d
	collaborationExecutionOperation(t, m, "delivery", delivery)
	finish := req
	finish.OperationID = "prewrite-finish"
	finish.Action = taskapi.CloseCompleted
	finish = collaborationTestAccept(t, m, finish)
	program := filepath.Join(dir, "scn")
	original, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	wrong := strings.Replace(string(original), "dict(name='task/one',changeset='c1'+'b'*64)", "dict(name='task/one',changeset='c1'+'c'*64)", 1)
	if wrong == string(original) {
		t.Fatal("missing fixture branch")
	}
	if err = os.WriteFile(program, []byte(wrong), 0700); err != nil {
		t.Fatal(err)
	}
	failed, err := m.collaborationExecutionOperation(t.Context(), finish, "finish")
	if err == nil || !failed.LocalSettled || failed.Phase != "finalizing" || failed.FinishReceipts[finish.OperationID].NativeStarted || failed.FinishReceipts[finish.OperationID].FailureStage != "version_verification" {
		t.Fatal(err, failed)
	}
	if err = os.WriteFile(program, original, 0700); err != nil {
		t.Fatal(err)
	}
	q := req
	q.OperationID = "prewrite-supplement"
	q.ExpectedRevision = failed.Revision
	q.Technical = &collaboration.TechnicalInput{DeliveryID: failed.DeliveryID, AcceptanceID: finish.AcceptanceID, Kind: "verification", Summary: "Check restored exact task branch and supplement evidence"}
	admitted, err := m.collaborationExecutionOperation(t.Context(), q, "request_changes")
	if err != nil {
		m.mu.Lock()
		svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
		m.mu.Unlock()
		agent, _ := svc.store.LoadAgent(initial.Assignment.Worker)
		m.mu.Lock()
		journal, _ := m.loadCollaborationJournal(req.RoomIdentity)
		m.mu.Unlock()
		backend, check := svc.inspectBackendRecovery(SessionOptions{MemberIdentity: initial.Assignment.Worker, StatePath: filepath.Join(svc.store.dir, "agents", initial.Assignment.Worker.MembershipID, "session.json")}, journal.Assignments[0].Member.Runner, agent, true)
		t.Fatalf("technical request: %v; backend resume=%v blocked=%s check=%v", err, backend.resume, backend.blocked, check)
	}
	if admitted.Assignment.Worker != initial.Assignment.Worker || !admitted.FinishReceipts[finish.OperationID].Superseded {
		t.Fatal(admitted)
	}
	current := waitCollaborationExecution(t, m, req, "needs_attention")
	if turns.Load() != 2 {
		t.Fatal("original member did not continue", turns.Load())
	}
	if w := managerHTTP(m, "/v1/collaboration/finish", finish); w.Code != 409 || !strings.Contains(w.Body.String(), "collaboration_finish_superseded") {
		t.Fatal(w.Code, w.Body.String())
	}
	revised := req
	revised.OperationID = "prewrite-revised"
	revised.Delivery = &d
	revised.SupersedesDeliveryID = current.DeliveryID
	revised.ExpectedRevision = current.Revision
	collaborationExecutionOperation(t, m, "delivery", revised)
	next := req
	next.OperationID = "new-finish"
	next.Action = taskapi.CloseCompleted
	next = collaborationTestAccept(t, m, next)
	if done := collaborationExecutionOperation(t, m, "finish", next); done.Phase != "completed" || len(done.FinishReceipts) != 2 {
		t.Fatal(done)
	}
}
