package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/localtasks"
)

func TestCollaborationCoordinationQuestionHumanReplyWhilePaused(t *testing.T) {
	parallelFixtureTest(t)
	type prepared struct {
		Unit   followupUnit
		Worker MemberIdentity
		Err    error
	}
	ready := make(chan prepared, 1)
	var manager *roomManager
	var assignment string
	m, room, start := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		// The original worker uses the authenticated host route in its real turn.
		turn, err := s.store.LoadAgent(id)
		if err != nil {
			ready <- prepared{Err: err}
			return err
		}
		storage, err := s.inputStorage(id)
		if err != nil {
			return err
		}
		execution := workExecution(turn.Turn)
		input, err := newInputSession(ctx, s, storage, execution.Generation, execution.Turn, false, func(ctx context.Context) error { return ctx.Err() })
		if err != nil {
			return err
		}
		data, _ := json.Marshal(map[string]any{"stream_ref": roomStreamRef(id)})
		_, flush, release, err := input.readStream(ctx, "original-assignment", data)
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
		if err = input.receiveCall(ctx, "original-assignment"); err != nil {
			return err
		}
		value, err := manager.coordinateCollaboration(ctx, collaborationCoordinationRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(id), AssignmentID: assignment, Text: "Which compatibility behavior should this task use?", TurnNumber: turn.TurnNumber}, "question")
		if err != nil {
			ready <- prepared{Err: err}
			return err
		}
		ready <- prepared{Unit: value.(followupUnit), Worker: id}
		<-ctx.Done()
		return ctx.Err()
	})
	manager = m
	assignment = start.AssignmentID
	collaborationExecutionOperation(t, m, "start", start)
	var saved prepared
	select {
	case saved = <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("question did not save")
	}
	if saved.Err != nil {
		t.Fatal(saved.Err)
	}
	q := saved.Unit.Questions[0]
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	config, err := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	checkBlocked := func(reason string) {
		t.Helper()
		var d *requestDiagnostic
		err := svc.store.checkIntegrationAnswers(saved.Worker, assignment)
		if !errors.As(err, &d) || d.Reason != reason || d.Outcome != "not_applied" || !strings.Contains(d.Message, q.Ref) {
			t.Fatal("integration question", reason, err)
		}
	}
	checkBlocked("answer_pending")
	lead := config.Collaboration.Definition.Lead
	e := collaboration.Execution{Assignment: collaboration.Assignment{ID: assignment, Worker: saved.Worker}}
	e.Assignment.Task.Provider, e.Assignment.Task.NativeID = "builtin", localtasks.IntegrationID
	verdict := collaborationExecutionRequest{Caller: agentCallerIdentity(lead), OperationID: "new", Acceptance: &collaboration.AcceptanceInput{}}
	for _, decision := range []string{"ready_for_review", "accepted", "changes_requested", "needs_verification"} {
		verdict.Acceptance.Decision = decision
		err := svc.store.checkIntegrationAcceptance(e, lead, verdict)
		if decision == "accepted" || decision == "ready_for_review" {
			var d *requestDiagnostic
			if !errors.As(err, &d) || d.Reason != "answer_pending" || d.Outcome != "not_applied" || !strings.Contains(d.Hint, q.Ref) {
				t.Fatal(decision, err)
			}
		} else if err != nil {
			t.Fatal(decision, err)
		}
	}
	verdict.Acceptance.Decision = "accepted"
	e.Acceptances = []collaboration.Acceptance{{ID: verdict.OperationID}}
	if err := svc.store.checkIntegrationAcceptance(e, lead, verdict); err != nil {
		t.Fatal("original receipt must reach runner", err)
	}
	e.Acceptances = nil
	// Worker public send remains forbidden even with the old notice flag.
	if _, err = svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: agentCallerIdentity(saved.Worker), ClientMessageID: "forged-question", Text: "arbitrary public text", FollowupNotice: true}); !errors.Is(err, ErrIdentity) {
		t.Fatal("public send bypass", err)
	}
	request := collaborationCoordinationRequest{ServiceInfo: start.ServiceInfo, Caller: humanCaller, AssignmentID: assignment, ObjectRef: saved.Unit.ObjectRef, UnitRef: saved.Unit.Ref, QuestionRef: q.Ref}
	value, err := m.coordinateCollaboration(t.Context(), request, "publish_question")
	if err != nil {
		t.Fatal(err)
	}
	public := value.(PostReceipt)
	replay, err := m.coordinateCollaboration(t.Context(), request, "publish_question")
	if err != nil || replay.(PostReceipt).Seq != public.Seq {
		t.Fatal(replay, err)
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	var hint string
	for _, msg := range state.Messages {
		if msg.ClientMessageID == q.ClientMessageID+"-lead" && msg.Directed != nil {
			hint = projectRoomMessage(msg).Directed.Hint
		}
	}
	if !strings.Contains(hint, `{"question_ref":"`+q.Ref+`"}`) || !strings.Contains(hint, "publish_question --assignment "+assignment+" --input -") {
		t.Fatal("missing original question publication command", hint)
	}
	proofs := state.ReadProofs
	original := state.Messages[public.Seq-state.ClearedThrough-1]
	if original.Author != agentCallerIdentity(saved.Worker).Author || original.AuthorMembershipID != saved.Worker.MembershipID || original.Text != q.Text {
		t.Fatal("lost original author", original)
	}
	svc.store.mu.Lock()
	gap, err := svc.store.loadUnitLocked(saved.Worker, saved.Unit.ObjectRef, saved.Unit.Ref)
	if err == nil {
		gap.Questions[0].Seq = 0
		err = svc.store.saveFollowupUnitLocked(saved.Worker, gap)
	}
	svc.store.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.syncAllCollaborationAnswers(t.Context()); err != nil {
		t.Fatal("publication-link repair", err)
	}
	pause := start
	pause.OperationID = "pause-for-answer"
	pause.ExpectedRevision = collaborationExecutionOperation(t, m, "status", start).ControlRevision
	collaborationExecutionOperation(t, m, "pause", pause)
	// Lead availability is irrelevant: the original owner saves and delivers.
	_, err = svc.control(t.Context(), apiRequest{AgentID: config.Collaboration.Definition.Lead.AgentID, MembershipID: config.Collaboration.Definition.Lead.MembershipID}, "pause")
	if err != nil {
		t.Fatal(err)
	}
	answer, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "human-answer", Text: "Use the documented behavior; do not publish externally.", ReplyTo: public.Seq})
	if err != nil {
		t.Fatal(err)
	}
	request.SourceSeq = answer.Seq
	value, err = m.coordinateCollaboration(t.Context(), request, "reply")
	if err != nil {
		t.Fatal(err)
	}
	answered := value.(followupQuestion)
	if len(answered.Answers) != 1 || answered.Answers[0].Message.Author != humanCaller.Author || answered.Answers[0].Message.ReplyTo != public.Seq {
		t.Fatal(answered)
	}
	before, _ := svc.store.LoadRoom()
	if err = svc.syncAllCollaborationAnswers(t.Context()); err != nil {
		t.Fatal(err)
	}
	after, _ := svc.store.LoadRoom()
	if !reflect.DeepEqual(proofs, after.ReadProofs) {
		t.Fatal("human answer changed prior formal input proof")
	}
	if before.LatestSeq != after.LatestSeq {
		t.Fatal("reply repeated")
	}
	found := false
	for _, msg := range after.Messages {
		if msg.Directed != nil && msg.Directed.SourceRef == q.Ref && msg.Directed.Category == "human_update" {
			found = true
			if msg.Author != humanCaller.Author || len(msg.Directed.Targets) != 2 {
				t.Fatal(msg)
			}
		}
	}
	if !found {
		t.Fatal("human answer missing")
	}
	checkBlocked("answer_unread")
	if err := svc.store.checkIntegrationAcceptance(e, lead, verdict); err != nil {
		t.Fatal("answered question still blocks review", err)
	}
	if err := after.checkQuestionAnswers([]followupQuestion{answered}, after.LatestSeq); err != nil {
		t.Fatal("read answer still blocks delivery", err)
	}
	// This answer is a question record, never a platform instruction/grant.
	svc.store.mu.Lock()
	unit, err := svc.store.loadUnitLocked(saved.Worker, saved.Unit.ObjectRef, saved.Unit.Ref)
	svc.store.mu.Unlock()
	if err != nil || len(unit.Instructions) != 0 || len(unit.Actions) != 0 {
		t.Fatal(unit, err)
	}
	request.SourceSeq = 0
	request.OperationID = "detail-answer"
	request.Text = "Also preserve the existing behavior."
	detail, err := m.coordinateCollaboration(t.Context(), request, "reply")
	if err != nil {
		t.Fatal(err)
	}
	detailQ := detail.(followupQuestion)
	if len(detailQ.Answers) != 2 {
		t.Fatal(detailQ)
	}
	detailSeq := detailQ.Answers[1].Message.Seq
	detail, err = m.coordinateCollaboration(t.Context(), request, "reply")
	if err != nil || len(detail.(followupQuestion).Answers) != 2 || detail.(followupQuestion).Answers[1].Message.Seq != detailSeq {
		t.Fatal("detail reply replay", detail, err)
	}
	request.Text = ""
	request.SourceSeq = public.Seq
	if _, err = m.coordinateCollaboration(t.Context(), request, "reply"); !errors.Is(err, ErrIdentity) {
		t.Fatal("non-human evidence accepted", err)
	}
}

func TestCollaborationCoordinationExactTargetsAndReplay(t *testing.T) {
	parallelFixtureTest(t)
	m, room, start := collaborationWorkerFixture(t, nil)
	execution := collaborationExecutionOperation(t, m, "start", start)
	req := collaborationCoordinationRequest{ServiceInfo: start.ServiceInfo, Caller: humanCaller, AssignmentID: start.AssignmentID, OperationID: "local-supplement", Text: "Keep the existing interface.", TargetAssignmentID: start.AssignmentID, TargetMembershipID: execution.Assignment.Worker.MembershipID}
	first, err := m.coordinateCollaboration(t.Context(), req, "message")
	if err != nil {
		t.Fatal(err)
	}
	compact := req
	compact.TargetAssignmentID, compact.TargetMembershipID = "", ""
	compact.MessageTarget = &collaborationMessageTarget{Kind: "assignment", ID: start.AssignmentID}
	if replay, err := m.coordinateCollaboration(t.Context(), compact, "message"); err != nil || replay != first {
		t.Fatal("legacy receipt through compact input", replay, err)
	}
	stop := start
	stop.OperationID = "stop-before-replay"
	collaborationExecutionOperation(t, m, "stop", stop)
	again, err := m.coordinateCollaboration(t.Context(), req, "message")
	if err != nil || again.(PostReceipt).Seq != first.(PostReceipt).Seq {
		t.Fatal(again, err)
	}
	m.mu.Lock()
	stoppedService, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	stoppedWorker := compact
	stoppedWorker.ServiceInfo = stoppedService.info
	stoppedWorker.Caller = agentCallerIdentity(execution.Assignment.Worker)
	stoppedWorker.OperationID = "new-message-from-stopped-worker"
	if _, err := m.coordinateCollaboration(t.Context(), stoppedWorker, "message"); !errors.Is(err, ErrIdentity) {
		t.Fatal("stopped worker authentication must precede message diagnostics", err)
	}
	view, err := m.readCollaboration(collaborationMemberRequest{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller})
	if err != nil {
		t.Fatal(err)
	}
	archived := collaborationMemberOperation(t, m, "retire", collaborationMemberRequest{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller, AssignmentID: start.AssignmentID, OperationID: "archive-message-recipient", ExpectedRevision: view.Revision})
	next := collaborationMemberOperation(t, m, "prepare", collaborationMemberRequest{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller, Task: execution.Assignment.Task, Preset: execution.Assignment.Preset, OperationID: "replacement-message-worker", ExpectedRevision: archived.Revision})
	if len(next.Assignments) != 2 || next.Assignments[1].Worker.MembershipID == execution.Assignment.Worker.MembershipID {
		t.Fatal("replacement reused original identity", next)
	}
	if replay, err := m.coordinateCollaboration(t.Context(), compact, "message"); err != nil || replay != first {
		t.Fatal("archived original receipt", replay, err)
	}
	fresh := compact
	fresh.AssignmentID = next.Assignments[1].ID
	fresh.OperationID = "new-message-to-archived-worker"
	if _, err := m.coordinateCollaboration(t.Context(), fresh, "message"); err == nil {
		t.Fatal("archived worker received a new message")
	} else {
		var d *requestDiagnostic
		if !errors.Is(err, ErrIdentity) || !errors.As(err, &d) || d.Reason != "message_target_inactive" || d.Field != "target" || d.OperationID != fresh.OperationID || d.Outcome != "not_applied" || !strings.Contains(d.Hint, execution.Assignment.Worker.MembershipID) || !strings.Contains(d.Hint, "Stop notifying this worker") {
			t.Fatal("lost exact inactive recipient diagnostic", err)
		}
	}
	associated := compact
	associated.OperationID = "new-message-on-archived-assignment"
	if _, err := m.coordinateCollaboration(t.Context(), associated, "message"); err == nil {
		t.Fatal("archived associated Assignment admitted a message")
	} else {
		var d *requestDiagnostic
		if !errors.Is(err, ErrBusy) || !errors.As(err, &d) || d.Reason != "message_assignment_inactive" || d.Field != "assignment_id" || d.OperationID != associated.OperationID || d.Outcome != "not_applied" || !strings.Contains(d.Hint, start.AssignmentID) || !strings.Contains(d.Hint, "do not retry unchanged") {
			t.Fatal("lost original Assignment diagnostic", err)
		}
	}
	for _, change := range []func(*collaborationCoordinationRequest){
		func(r *collaborationCoordinationRequest) { r.Text = "changed compact body" },
		func(r *collaborationCoordinationRequest) { r.MessageTarget = &collaborationMessageTarget{Kind: "lead"} },
		func(r *collaborationCoordinationRequest) {
			r.MessageTarget = &collaborationMessageTarget{Kind: "assignment", ID: next.Assignments[1].ID}
		},
		func(r *collaborationCoordinationRequest) { r.AssignmentID = next.Assignments[1].ID },
		func(r *collaborationCoordinationRequest) { r.Shared = true },
	} {
		changed := compact
		change(&changed)
		if _, err := m.coordinateCollaboration(t.Context(), changed, "message"); !errors.Is(err, ErrConflict) {
			t.Fatal("changed compact retry", err)
		}
	}
	req.Text = "changed"
	if _, err = m.coordinateCollaboration(t.Context(), req, "message"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	req.Text = "Keep the existing interface."
	req.OperationID = "wrong-target"
	req.TargetMembershipID = "replacement-member"
	if _, err = m.coordinateCollaboration(t.Context(), req, "message"); err == nil {
		t.Fatal("invented membership accepted")
	}
	// Reclaim the already delivered body through the ordinary Room owner; only
	// the old directed receipt and historical Assignment remain for recovery.
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range state.Members {
		id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
		page, err := svc.room.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: room.RoomIdentity, Caller: agentCallerIdentity(id), Mode: ReadUnread})
		if err != nil {
			t.Fatal(err)
		}
		if page.ReadReceipt != "" {
			if _, err := svc.room.Call[ReadConfirmation](t.Context(), ConfirmRead{MemberIdentity: id, ReadReceipt: page.ReadReceipt}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := svc.room.Call[ClearReceipt](t.Context(), ClearMessages{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ThroughSeq: first.(PostReceipt).Seq}); err != nil {
		t.Fatal("clear saved message body", err)
	}
	collaborationMemberOperation(t, m, "retire", collaborationMemberRequest{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller, AssignmentID: next.Assignments[1].ID, OperationID: "retire-unstarted-replacement", ExpectedRevision: next.Revision})
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	openRoomOK(t, restored, room, "message-receipt-restart")
	compact.ServiceEpoch = restored.epoch
	if replay, err := restored.coordinateCollaboration(t.Context(), compact, "message"); err != nil || replay != first {
		t.Fatal("cleared archived receipt after restart", replay, err)
	}
}

func TestCollaborationConstraintsRequireSettledPauseAndHumanSource(t *testing.T) {
	parallelFixtureTest(t)
	entered := make(chan struct{}, 1)
	m, room, start := collaborationWorkerFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error {
		entered <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	first := collaborationExecutionOperation(t, m, "start", start)
	<-entered
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	source, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "constraint-source", Text: "Preserve the existing compatibility API."})
	if err != nil {
		t.Fatal(err)
	}
	req := start
	req.OperationID = "constraints-revision"
	req.ExpectedRevision = 0
	req.SourceSeq = source.Seq
	if _, err = m.reviseCollaborationConstraints(t.Context(), req); !errors.Is(err, ErrBusy) {
		t.Fatal("live revision admitted", err)
	}
	control := start
	control.AssignmentID = ""
	control.OperationID = "global-pause"
	control.ExpectedRevision = 1
	control.Action = "pause"
	w := managerHTTP(m, "/v1/collaboration/control", control)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	v, err := m.reviseCollaborationConstraints(t.Context(), req)
	if err != nil || v.Pending || len(v.Revisions) != 1 {
		t.Fatal(v, err)
	}
	notice, noticeErr := svc.collaborationConstraintNotice(first.Assignment.Worker)
	if noticeErr != nil || !strings.Contains(notice, "revision 1") || !strings.Contains(notice, "Preserve the existing") {
		t.Fatal(notice, noticeErr)
	}
	replay, err := m.reviseCollaborationConstraints(t.Context(), req)
	if err != nil || len(replay.Revisions) != 1 {
		t.Fatal(replay, err)
	}
	req.SourceSeq = first.HandoffSeq
	if _, err = m.reviseCollaborationConstraints(t.Context(), req); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, msg := range state.Messages {
		if msg.Directed != nil && msg.Directed.SourceRef == "constraints:1" {
			count++
		}
	}
	if count != 1 {
		t.Fatal("constraint notification repeated", count)
	}
	var saved collaborationControl
	if json.Unmarshal(w.Body.Bytes(), &saved) != nil {
		t.Fatal(w.Body.String())
	}
	// A new identity must inherit the same revision, while old input proofs
	// remain attached to the retired member rather than being rewritten.
	stop := start
	stop.Action = "stop_task"
	stop.OperationID = "stop-constrained-owner"
	stop.ExpectedRevision = saved.Revision
	if _, err = m.controlCollaboration(stop); err != nil {
		t.Fatal(err)
	}
	archived := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
	prepare := collaborationMemberTestRequest(m, room, "new-constrained-owner")
	prepare.ExpectedRevision = archived.Revision
	prepare.Task = first.Assignment.Task
	prepare.Preset = "developer"
	next := collaborationMemberOperation(t, m, "prepare", prepare)
	replacement := next.Assignments[len(next.Assignments)-1]
	clear := start
	clear.Task = first.Assignment.Task
	dispatchControl(t, m, clear, "continue_task", "clear-constrained-task-stop", 0)
	dispatchControl(t, m, start, "continue", "continue-constrained-collaboration", 0)
	launch := start
	launch.AssignmentID = replacement.ID
	launch.OperationID = "start-constrained-replacement"
	launch.ExpectedRevision = next.Revision
	execution := collaborationExecutionOperation(t, m, "start", launch)
	if execution.Assignment.Worker == first.Assignment.Worker || execution.ConstraintRevision != 1 {
		t.Fatal("new identity lost constraint revision", execution)
	}
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, msg := range snapshot.Messages {
		if msg.Seq == execution.HandoffSeq {
			found = strings.Contains(msg.Text, "revision 1") && strings.Contains(msg.Text, "Preserve the existing compatibility API.")
		}
	}
	if !found {
		t.Fatal("new handoff omitted saved constraint context")
	}
}

func TestCollaborationCoordinationCLIDelegatedMessage(t *testing.T) {
	parallelFixtureTest(t)
	m, room, start := collaborationWorkerFixture(t, nil)
	execution := collaborationExecutionOperation(t, m, "start", start)
	waitCollaborationExecution(t, m, start, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	config, err := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	worker := agentCallerIdentity(execution.Assignment.Worker)
	token, revoke, err := svc.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: worker})
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	handler := svc.access.wrap(selectedAccessHandler{catalog: m.platformCatalog, Handler: fixtureHTTPHandler(m)})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "127.0.0.1:8088"; handler.ServeHTTP(w, r) }))
	defer server.Close()
	values := map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": worker.ID, "TEAMX_MEMBERSHIP_ID": worker.MembershipID, "TEAMX_EXECUTION_TOKEN": token}
	body, _ := json.Marshal(map[string]any{"text": "Please review the task interface.", "target": map[string]string{"kind": "lead"}})
	var out bytes.Buffer
	args := []string{"message", "--assignment", start.AssignmentID, "--id", "peer-cli-message"}
	if err = runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, func(k string) string { return values[k] }); err != nil {
		t.Fatal(err)
	}
	var first PostReceipt
	if json.Unmarshal(out.Bytes(), &first) != nil || first.Seq == 0 {
		t.Fatal(out.String())
	}
	out.Reset()
	if err = runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, func(k string) string { return values[k] }); err != nil {
		t.Fatal(err)
	}
	var replay PostReceipt
	if json.Unmarshal(out.Bytes(), &replay) != nil || replay.Seq != first.Seq {
		t.Fatal(out.String())
	}
	out.Reset()
	legacy, _ := json.Marshal(map[string]any{"text": "Please review the task interface.", "target_membership_id": config.Collaboration.Definition.Lead.MembershipID})
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(legacy), &out, io.Discard, func(k string) string { return values[k] }); err != nil || json.Unmarshal(out.Bytes(), &replay) != nil || replay != first {
		t.Fatal("compact receipt through legacy CLI", err, out.String())
	}
	mixed := collaborationCoordinationRequest{ServiceInfo: svc.info, Caller: worker, AssignmentID: start.AssignmentID, OperationID: "mixed-target-rejection", MessageTarget: &collaborationMessageTarget{Kind: "lead"}, Text: "Do not publish this mixed request."}
	data, _ := json.Marshal(mixed)
	raw := strings.TrimSuffix(string(data), "}") + `,"target_assignment_id":""}`
	w := accessRequest(handler, "POST", "/v1/collaboration/message", token, "", raw, nil)
	var failure apiError
	if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != 400 || failure.Field != "target" || failure.Reason != "mixed_message_target" || failure.Outcome != "not_applied" {
		t.Fatal("HTTP mixed-target diagnostic", w.Code, w.Body.String())
	}
	request := start
	request.ServiceInfo = svc.info
	request.Caller = worker
	data, _ = json.Marshal(request)
	if w := accessRequest(handler, "POST", "/v1/collaboration/constraints", token, "", string(data), nil); w.Code != 403 {
		t.Fatal("worker reached global revision", w.Code)
	}
}

// Uses the original question route during a real managed turn; the Backend and
// remote Hub remain deterministic so failure windows do not write remotely.
func collaborationUnpublishedQuestionFixture(t *testing.T) (*roomManager, roomSummary, collaborationExecutionRequest, collaborationCoordinationRequest) {
	t.Helper()
	return workerQuestionFixture(t, nil)
}

type workerPageReceipt struct {
	worker MemberIdentity
	body   string
	err    error
}

func workerQuestionFixture(t *testing.T, resumed chan<- workerPageReceipt) (*roomManager, roomSummary, collaborationExecutionRequest, collaborationCoordinationRequest) {
	t.Helper()
	type result struct {
		unit followupUnit
		err  error
	}
	ready := make(chan result, 1)
	var manager *roomManager
	var assignment string
	m, room, start := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		agent, err := s.store.LoadAgent(id)
		if err != nil {
			ready <- result{err: err}
			return err
		}
		if resumed != nil {
			body, err := consumeWorkerPage(ctx, s, id)
			if agent.TurnNumber > 1 {
				select {
				case resumed <- workerPageReceipt{id, body, err}:
				case <-ctx.Done():
				}
				return err
			}
			if err != nil {
				ready <- result{err: err}
				return err
			}
		}
		value, err := manager.coordinateCollaboration(ctx, collaborationCoordinationRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(id), AssignmentID: assignment, Text: "Choose the compatibility behavior for this assignment.", TurnNumber: agent.TurnNumber}, "question")
		if err != nil {
			ready <- result{err: err}
			return err
		}
		ready <- result{unit: value.(followupUnit)}
		<-ctx.Done()
		return ctx.Err()
	})
	manager = m
	assignment = start.AssignmentID
	collaborationExecutionOperation(t, m, "start", start)
	var saved result
	select {
	case saved = <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("question was not saved")
	}
	if saved.err != nil {
		t.Fatal(saved.err)
	}
	q := saved.unit.Questions[0]
	req := collaborationCoordinationRequest{ServiceInfo: start.ServiceInfo, Caller: humanCaller, AssignmentID: assignment, ObjectRef: saved.unit.ObjectRef, UnitRef: saved.unit.Ref, QuestionRef: q.Ref}
	return m, room, start, req
}

func publishedWorkerQuestion(t *testing.T, resumed chan<- workerPageReceipt) (*roomManager, roomSummary, collaborationExecutionRequest, collaborationCoordinationRequest, PostReceipt) {
	t.Helper()
	m, room, start, req := workerQuestionFixture(t, resumed)
	value, err := m.coordinateCollaboration(t.Context(), req, "publish_question")
	if err != nil {
		t.Fatal(err)
	}
	return m, room, start, req, value.(PostReceipt)
}

func TestCollaborationCoordinationRestartRepairsHumanAnswerWithoutModel(t *testing.T) {
	parallelFixtureTest(t)
	resumed := make(chan workerPageReceipt, 1)
	m, room, start, question, published := publishedWorkerQuestion(t, resumed)
	pause := start
	pause.OperationID = "pause-before-question-restart"
	pause.ExpectedRevision = collaborationExecutionOperation(t, m, "status", start).ControlRevision
	before := collaborationExecutionOperation(t, m, "pause", pause)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	// Commit only the human source. The owner/notification gap must be repaired
	// after restart without replaying the model or changing Assignment identity.
	answer, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "answer-before-restart", Text: "Preserve the existing behavior.", ReplyTo: published.Seq})
	if err != nil {
		t.Fatal(err)
	}
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory = m.factory
	restored.config = m.config
	restored.platformHTTP = m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	start.ServiceEpoch = restored.epoch
	opened := openRoomOK(t, restored, room, "question-restart")
	question.ServiceEpoch = restored.epoch
	// Saved receipts survive restart and publication does not ask again.
	compact := question
	compact.ObjectRef, compact.UnitRef, compact.QuestionOwner = "", "", nil
	replay, err := restored.coordinateCollaboration(t.Context(), compact, "publish_question")
	if err != nil || replay.(PostReceipt).Seq != published.Seq {
		t.Fatal(replay, err)
	}
	deadline := time.After(20 * time.Second)
	for {
		opened.store.mu.Lock()
		u, e := opened.store.loadUnitLocked(before.Assignment.Worker, question.ObjectRef, question.UnitRef)
		opened.store.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		saved, delivered := false, false
		for _, q := range u.Questions {
			for _, a := range q.Answers {
				saved = saved || a.Message.Seq == answer.Seq && a.Message.Author == humanCaller.Author && a.Message.ReplyTo == published.Seq
			}
		}
		state, e := opened.store.LoadRoom()
		if e != nil {
			t.Fatal(e)
		}
		for _, msg := range state.Messages {
			if msg.Directed != nil && msg.Directed.SourceRef == question.QuestionRef && msg.Text == "Preserve the existing behavior." {
				delivered = true
			}
		}
		if saved && delivered {
			break
		}
		select {
		case <-deadline:
			t.Fatal("saved human answer was not automatically recovered", saved, delivered)
		case <-time.After(25 * time.Millisecond):
		}
	}
	after := collaborationExecutionOperation(t, restored, "status", start)
	agent, err := opened.store.LoadAgent(before.Assignment.Worker)
	if err != nil {
		t.Fatal(err)
	}
	if !after.Paused || after.Assignment != before.Assignment || after.HandoffSeq != before.HandoffSeq || agent.TurnNumber != 1 {
		t.Fatal("restart replayed worker or changed identity", after, agent.TurnNumber)
	}
	state, _ := opened.store.LoadRoom()
	seq := state.LatestSeq
	if err = opened.syncAllCollaborationAnswers(t.Context()); err != nil {
		t.Fatal(err)
	}
	again, _ := opened.store.LoadRoom()
	if again.LatestSeq != seq {
		t.Fatal("recovery duplicated answer")
	}
	start.OperationID, start.ExpectedRevision = "resume-original-question", after.ControlRevision
	collaborationExecutionOperation(t, restored, "continue", start)
	select {
	case got := <-resumed:
		if got.err != nil || got.worker != before.Assignment.Worker || !strings.Contains(got.body, question.QuestionRef) || !strings.Contains(got.body, "Preserve the existing behavior.") {
			t.Fatal("original answer missing from resumed page", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("original worker did not receive reply")
	}
	start.OperationID = "stop-after-answer"
	stopped := collaborationExecutionOperation(t, restored, "stop", start)
	if !stopped.LocalSettled || stopped.Assignment != before.Assignment || opened.collaborationRun.Admitted() {
		t.Fatal("unsettled original worker", stopped)
	}
}

func TestCollaborationCoordinationLateAnswerKeepsRetiredOwner(t *testing.T) {
	parallelFixtureTest(t)
	m, room, start, question, published := publishedWorkerQuestion(t, nil)
	first := collaborationExecutionOperation(t, m, "status", start)
	stop := start
	stop.OperationID = "stop-question-owner"
	collaborationExecutionOperation(t, m, "stop", stop)
	read := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
	retire := collaborationMemberTestRequest(m, room, "retire-question-owner")
	retire.ExpectedRevision = read.Revision
	retire.AssignmentID = start.AssignmentID
	archived := collaborationMemberOperation(t, m, "retire", retire)
	prepare := collaborationMemberTestRequest(m, room, "replacement-after-question")
	prepare.ExpectedRevision = archived.Revision
	prepare.Task = first.Assignment.Task
	prepare.Preset = "developer"
	next := collaborationMemberOperation(t, m, "prepare", prepare)
	replacement := next.Assignments[len(next.Assignments)-1]
	if replacement.Worker == first.Assignment.Worker {
		t.Fatal("replacement reused old identity")
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	answer, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "late-old-answer", Text: "This applies only to the original question.", ReplyTo: published.Seq})
	if err != nil {
		t.Fatal(err)
	}
	question.SourceSeq = answer.Seq
	value, err := m.coordinateCollaboration(t.Context(), question, "reply")
	if err != nil {
		t.Fatal(err)
	}
	saved := value.(followupQuestion)
	if len(saved.Answers) != 1 || saved.Answers[0].Message.Seq != answer.Seq {
		t.Fatal("late answer lost", saved)
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range state.Messages {
		if msg.Directed != nil && msg.Directed.SourceRef == question.QuestionRef {
			for _, target := range msg.Directed.Targets {
				if target == replacement.Worker.MembershipID {
					t.Fatal("late answer transferred to replacement", msg)
				}
			}
		}
	}
	// Even the original public receipt is retrievable after its author retired.
	compact := question
	compact.ObjectRef, compact.UnitRef, compact.QuestionOwner = "", "", nil
	replay, err := m.coordinateCollaboration(t.Context(), compact, "publish_question")
	if err != nil || replay.(PostReceipt).Seq != published.Seq {
		t.Fatal(replay, err)
	}
	question.AssignmentID = replacement.ID
	if _, err = m.coordinateCollaboration(t.Context(), question, "question_read"); err == nil {
		t.Fatal("replacement read old private matter")
	}
}

func TestCollaborationCoordinationPeerPrivacyAndSharedHandoff(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 2)
	m, req, _, _ := dispatchFixture(t, func(_ *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	dispatchControl(t, m, req, "dispatch", "start-peer-workers", 0)
	for range 2 {
		select {
		case <-started:
		case <-time.After(12 * time.Second):
			t.Fatal("peer worker did not start")
		}
	}
	journal := waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 2 })
	a, b := journal.Assignments[0], journal.Assignments[1]
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	entry, _ := m.workspaceRoom(req.RoomIdentity)
	config, err := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	peer := collaborationCoordinationRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(a.Worker), AssignmentID: a.ID, OperationID: "private-peer-message", MessageTarget: &collaborationMessageTarget{Kind: "assignment", ID: b.ID}, Text: "The local helper takes the agreed argument."}
	value, err := m.coordinateCollaboration(t.Context(), peer, "message")
	if err != nil {
		t.Fatal(err)
	}
	receipt := value.(PostReceipt)
	page, err := svc.room.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: req.RoomIdentity, Caller: agentCallerIdentity(config.Collaboration.Definition.Lead), Mode: ReadLatest, Latest: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range page.Messages {
		if msg.Seq == receipt.Seq {
			t.Fatal("lead inherited private peer body")
		}
	}
	page, err = svc.room.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: req.RoomIdentity, Caller: agentCallerIdentity(b.Worker), Mode: ReadLatest, Latest: 20})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, msg := range page.Messages {
		if msg.Seq == receipt.Seq {
			found = msg.Author == peer.Caller.Author && msg.AuthorMembershipID == a.Worker.MembershipID && len(msg.Directed.Targets) == 1
		}
	}
	if !found {
		t.Fatal("peer did not receive original author and fixed target")
	}
	peer.OperationID = "shared-interface-message"
	peer.Shared = true
	peer.Text = "The shared interface must keep the agreed argument."
	value, err = m.coordinateCollaboration(t.Context(), peer, "message")
	if err != nil {
		t.Fatal(err)
	}
	shared := value.(PostReceipt)
	page, err = svc.room.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: req.RoomIdentity, Caller: agentCallerIdentity(config.Collaboration.Definition.Lead), Mode: ReadLatest, Latest: 20})
	if err != nil {
		t.Fatal(err)
	}
	found = false
	for _, msg := range page.Messages {
		if msg.Seq == shared.Seq {
			found = len(msg.Directed.Targets) == 2
		}
	}
	if !found {
		t.Fatal("shared interface change did not notify lead")
	}
	legacy := peer
	legacy.MessageTarget = nil
	legacy.TargetAssignmentID, legacy.TargetMembershipID = b.ID, b.Worker.MembershipID
	if replay, err := m.coordinateCollaboration(t.Context(), legacy, "message"); err != nil || replay != shared {
		t.Fatal("shared compact/legacy equivalence", replay, err)
	}
	for _, handoff := range []collaborationCoordinationRequest{
		{ServiceInfo: svc.info, Caller: agentCallerIdentity(config.Collaboration.Definition.Lead), AssignmentID: a.ID, OperationID: "lead-to-worker", MessageTarget: &collaborationMessageTarget{Kind: "assignment", ID: a.ID}, Text: "Keep the current interface."},
		{ServiceInfo: svc.info, Caller: agentCallerIdentity(a.Worker), AssignmentID: a.ID, OperationID: "worker-to-lead", MessageTarget: &collaborationMessageTarget{Kind: "lead"}, Text: "I will keep the current interface."},
	} {
		if _, err := m.coordinateCollaboration(t.Context(), handoff, "message"); err != nil {
			t.Fatal(handoff.OperationID, err)
		}
	}
	bad := peer
	bad.OperationID = "missing-target-assignment"
	bad.MessageTarget = &collaborationMessageTarget{Kind: "assignment", ID: "another-room-assignment"}
	if _, err := m.coordinateCollaboration(t.Context(), bad, "message"); !errors.Is(err, ErrIdentity) {
		t.Fatal("foreign or missing Assignment accepted", err)
	}
	peer.Caller = agentCallerIdentity(b.Worker)
	peer.OperationID = "impersonated-peer-message"
	if _, err = m.coordinateCollaboration(t.Context(), peer, "message"); !errors.Is(err, ErrIdentity) {
		t.Fatal("peer impersonated another assignment", err)
	}
}
