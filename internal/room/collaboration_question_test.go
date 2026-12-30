package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestCollaborationQuestionReferenceUnpublishedAndConcurrentPublish(t *testing.T) {
	parallelFixtureTest(t)
	m, room, start, legacy := collaborationUnpublishedQuestionFixture(t)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	c, err := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	lead := c.Collaboration.Definition.Lead
	compact := legacy
	compact.ObjectRef, compact.UnitRef = "", ""
	compact.ServiceInfo, compact.Caller = svc.info, agentCallerIdentity(lead)
	before, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	view := collaborationUIRequest{collaborationMemberRequest: collaborationMemberTestRequest(m, room, "")}
	projection, err := m.collaborationProjection(view)
	if err != nil || len(projection.Questions) != 0 {
		t.Fatal("unpublished question leaked into public projection", projection.Questions, err)
	}
	value, err := m.coordinateCollaboration(t.Context(), compact, "question_read")
	if err != nil || value.(followupQuestion).Ref != legacy.QuestionRef || value.(followupQuestion).Seq != 0 {
		t.Fatal("unpublished original not resolved", value, err)
	}
	q := value.(followupQuestion)
	// A valid reference from a different Assignment must not cause a search
	// elsewhere or initialize this missing candidate unit.
	run := collaborationExecutionOperation(t, m, "status", start)
	foreign := run.Assignment
	foreign.ID = "other-assignment"
	obj := referenceDigest("ref_", foreign.Worker, "assignment", foreign.ID)
	missingPath := svc.store.unitPath(foreign.Worker, obj, referenceDigest("unit_", obj))
	if _, _, e := svc.store.resolveCollaborationQuestion(foreign, lead, q.Ref); !errors.Is(e, ErrIdentity) {
		t.Fatal("question escaped its original Assignment", e)
	}
	if _, e := os.Stat(missingPath); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("question lookup created a missing unit", e)
	}
	after, _ := svc.store.LoadRoom()
	if !reflect.DeepEqual(before, after) {
		t.Fatal("question read mutated Room")
	}
	// Both input shapes converge on the original notice ID, even with distinct
	// publish operation IDs and a publication/link race.
	type result struct {
		value any
		err   error
	}
	results := make(chan result, 2)
	for i, req := range []collaborationCoordinationRequest{compact, legacy} {
		req.OperationID = []string{"compact-publish", "complete-publish"}[i]
		go func() {
			v, e := m.coordinateCollaboration(t.Context(), req, "publish_question")
			results <- result{v, e}
		}()
	}
	var receipt PostReceipt
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		got := r.value.(PostReceipt)
		if receipt.Seq != 0 && got != receipt {
			t.Fatal("different public receipts", receipt, got)
		}
		receipt = got
	}
	state, _ := svc.store.LoadRoom()
	count := 0
	for _, msg := range state.Messages {
		if msg.ClientMessageID == q.ClientMessageID {
			count++
			if msg.AuthorMembershipID == lead.MembershipID || msg.Text != q.Text || msg.AuthorMembershipID == "" {
				t.Fatal("original worker author/body replaced", msg)
			}
		}
	}
	if count != 1 || len(state.FollowupNoticeReceipts) != 1 {
		t.Fatal("duplicate original notice", count, state.FollowupNoticeReceipts)
	}
	// Saved question retries recover by original content before interpreting
	// an old Session turn as a request to create another question.
	retry := compact
	retry.Caller = agentCallerIdentity(run.Assignment.Worker)
	retry.OperationID, retry.Text, retry.TurnNumber = "original-question", q.Text, 999
	value, err = m.coordinateCollaboration(t.Context(), retry, "question")
	if err != nil || len(value.(followupUnit).Questions) != 1 || value.(followupUnit).Questions[0].Ref != q.Ref {
		t.Fatal("saved question retry required a new turn", value, err)
	}
	retry.Text = "A new question cannot borrow an old turn."
	if _, err = m.coordinateCollaboration(t.Context(), retry, "question"); err == nil {
		t.Fatal("new question accepted without its actual turn")
	}
	// Compact worker read is allowed, publication remains Lead/operator only.
	retry = compact
	retry.Caller = agentCallerIdentity(run.Assignment.Worker)
	if _, err = m.coordinateCollaboration(t.Context(), retry, "question_read"); err != nil {
		t.Fatal(err)
	}
	if _, err = m.coordinateCollaboration(t.Context(), retry, "publish_question"); !errors.Is(err, ErrIdentity) {
		t.Fatal("worker published", err)
	}
	paused := dispatchControl(t, m, start, "pause", "pause-compact-question", 0)
	_ = paused
	if v, e := m.coordinateCollaboration(t.Context(), compact, "publish_question"); e != nil || v.(PostReceipt) != receipt {
		t.Fatal("paused receipt recovery", v, e)
	}
	answer, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "compact-question-answer", Text: "Keep compatibility.", ReplyTo: receipt.Seq})
	if err != nil {
		t.Fatal(err)
	}
	legacy.SourceSeq = answer.Seq
	if _, err = m.coordinateCollaboration(t.Context(), legacy, "reply"); err != nil {
		t.Fatal(err)
	}
	value, err = m.coordinateCollaboration(t.Context(), compact, "question_read")
	if err != nil || len(value.(followupQuestion).Answers) != 1 || value.(followupQuestion).Answers[0].Message.Author != humanCaller.Author {
		t.Fatal("human answer lost from original owner", value, err)
	}
}

func TestCollaborationQuestionReferenceAuthenticatedCLIAndRejections(t *testing.T) {
	parallelFixtureTest(t)
	m, room, start, legacy := collaborationUnpublishedQuestionFixture(t)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	c, err := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	caller := agentCallerIdentity(c.Collaboration.Definition.Lead)
	token, revoke, err := svc.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	handler := svc.access.wrap(selectedAccessHandler{catalog: m.platformCatalog, Handler: fixtureHTTPHandler(m)})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "127.0.0.1:8088"; handler.ServeHTTP(w, r) }))
	defer server.Close()
	values := map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": caller.ID, "TEAMX_MEMBERSHIP_ID": caller.MembershipID, "TEAMX_EXECUTION_TOKEN": token}
	var out bytes.Buffer
	body, _ := json.Marshal(map[string]string{"question_ref": legacy.QuestionRef})
	for _, action := range []string{"question_read", "publish_question"} {
		out.Reset()
		if err = runCollaborationCLI(t.Context(), []string{action, "--assignment", start.AssignmentID, "--id", "cli-original-question"}, bytes.NewReader(body), &out, io.Discard, func(k string) string { return values[k] }); err != nil {
			t.Fatal(action, err, out.String())
		}
	}
	var first PostReceipt
	if json.Unmarshal(out.Bytes(), &first) != nil || first.Seq == 0 {
		t.Fatal(out.String())
	}
	legacy.ServiceInfo, legacy.Caller = svc.info, caller
	if v, e := m.coordinateCollaboration(t.Context(), legacy, "publish_question"); e != nil || v.(PostReceipt) != first {
		t.Fatal("CLI/complete receipt equivalence", v, e)
	}
	for _, suffix := range []string{`,"object_ref":""}`, `,"unit_ref":null}`, `,"question_owner":null}`, `,"QUESTION_OWNER":{}}`} {
		raw := strings.TrimSuffix(string(body), "}") + suffix
		if err := runCollaborationCLI(t.Context(), []string{"question_read", "--assignment", start.AssignmentID}, strings.NewReader(raw), io.Discard, io.Discard, func(k string) string { return values[k] }); !errors.Is(err, ErrRequest) {
			t.Fatal("partial CLI shape accepted", raw, err)
		}
		request := legacy
		request.ObjectRef, request.UnitRef, request.QuestionOwner = "", "", nil
		data, _ := json.Marshal(request)
		raw = strings.TrimSuffix(string(data), "}") + suffix
		w := accessRequest(handler, "POST", "/v1/collaboration/question_read", token, "", raw, nil)
		var failure apiError
		if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != 400 || failure.Field != "question_ref" || failure.Outcome != "not_applied" {
			t.Fatal("partial HTTP diagnostic", w.Code, w.Body.String())
		}
	}
	before, _ := svc.store.LoadRoom()
	for _, mutate := range []func(*collaborationCoordinationRequest){
		func(r *collaborationCoordinationRequest) { r.QuestionRef = "" },
		func(r *collaborationCoordinationRequest) { r.QuestionRef = "guess" },
		func(r *collaborationCoordinationRequest) { r.QuestionRef = referenceDigest("question_", "foreign") },
		func(r *collaborationCoordinationRequest) { r.AssignmentID = "foreign-assignment" },
		func(r *collaborationCoordinationRequest) { r.RoomInstance = "foreign-instance" },
		func(r *collaborationCoordinationRequest) { r.Caller.MembershipID = "foreign-member" },
		func(r *collaborationCoordinationRequest) { r.ServiceEpoch = "stale-epoch" },
	} {
		req := legacy
		req.ObjectRef, req.UnitRef = "", ""
		mutate(&req)
		if _, e := m.coordinateCollaboration(t.Context(), req, "publish_question"); e == nil {
			t.Fatal("foreign/stale question accepted", req)
		}
	}
	after, _ := svc.store.LoadRoom()
	if !reflect.DeepEqual(before, after) {
		t.Fatal("invalid refs mutated Room")
	}
}
