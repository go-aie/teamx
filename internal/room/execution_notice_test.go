package room

import (
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

func TestExecutionNoticeSeparatesRecoveryAndOperatorDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		status MemberStatus
		code   string
	}{
		{MemberStatus{Status: "status_delayed"}, "status_delayed"},
		{MemberStatus{Status: "closing", Error: "internal failure"}, "session_cleanup"},
		{MemberStatus{Status: "recovering", Rotation: &SessionRotation{Status: "closing"}}, "session_cleanup"},
		{MemberStatus{Status: "recovering", Error: "internal failure"}, "session_recovering"},
		{MemberStatus{Status: "backend_blocked", SessionResetRequired: true, Error: "internal failure"}, "session_unavailable"},
		{MemberStatus{Rotation: &SessionRotation{Status: "failed", FailedStep: "session_reference", Error: "internal failure"}}, "session_rotation_failed"},
		{MemberStatus{Status: "checkpoint_failed", Error: "internal failure"}, "state_unavailable"},
		{MemberStatus{Status: "work_blocked"}, "work_blocked"},
		{MemberStatus{Error: "automatic Session recovery blocked: 1 action outcomes require inspection"}, "action_outcome_unknown"},
		{MemberStatus{Error: dsh.ErrQuotaExceeded.Error()}, "model_quota_exhausted"},
		{MemberStatus{Error: dsh.ErrAuthentication.Error()}, "model_authentication"},
		{MemberStatus{Error: dsh.ErrRateLimited.Error()}, "model_rate_limited"},
		{MemberStatus{Error: dsh.ErrModelNotFound.Error()}, "model_not_found"},
		{MemberStatus{Error: dsh.ErrContextWindowExceeded.Error()}, "model_context_window_exceeded"},
		{MemberStatus{Error: "ACP request failed (code -32603)"}, "execution_failed"},
		{MemberStatus{Error: "internal failure"}, "execution_failed"},
	} {
		notice := executionNotice(tc.status, dshBackend{})
		if notice == nil || notice.Code != tc.code || strings.Contains(notice.Message, "internal failure") || strings.Contains(notice.Message, "DSH") {
			t.Fatal("unsafe or missing presentation", tc.status, notice)
		}
	}
	if executionNotice(MemberStatus{Status: "idle"}, nil) != nil {
		t.Fatal("healthy execution retained a failure notice")
	}
}

func TestMemberNoticeUsesSelectedClassifier(t *testing.T) {
	m := MemberAgent{turnLimit: 1, lastError: dsh.ErrContextWindowExceeded.Error()}
	for _, factory := range []agent.Factory{classifiedFactory{}, struct{ agent.Factory }{defaultBackendFactory}} {
		m.Backend = dshBackend{factory: factory}
		if notice := m.status().Notice; notice == nil || notice.Code != "execution_failed" {
			t.Fatal("unselected DSH classifier supplied a notice", notice)
		}
	}
	m.Backend = dshBackend{factory: classifiedFactory{}}
	m.lastError = "fixture context exhausted"
	if notice := m.status().Notice; notice == nil || notice.Code != "model_context_window_exceeded" || strings.Contains(notice.Message, m.lastError) {
		t.Fatal("missing or unsafe selected backend notice", notice)
	}
}

func TestContextOverflowReportsOnlyThisAttemptsCommittedReply(t *testing.T) {
	backend := dshBackend{factory: classifiedFactory{}}
	id := MemberIdentity{AgentID: "assistant", MembershipID: "current"}
	self := agentCallerIdentity(id)
	turn := TurnRecord{Number: 2, Status: "failed", SnapshotSeq: 1, WorkID: "work", WorkGeneration: "session", Error: "fixture context exhausted"}
	state := AgentSnapshot{MemberIdentity: id, TurnNumber: 2, Turn: &turn}
	status := MemberStatus{Agent: &state, Status: "backend_blocked", SessionResetRequired: true, Error: turn.Error, CurrentGeneration: "session"}
	room := RoomSnapshot{Messages: []RoomMessage{
		{Seq: 1, Author: self.Author, AuthorMembershipID: self.MembershipID},
		{Seq: 2, Author: self.Author, AuthorMembershipID: "earlier"},
		{Seq: 3, Author: self.Author, AuthorMembershipID: self.MembershipID, ClientMessageID: "scheduled"},
		{Seq: 4, Author: self.Author, AuthorMembershipID: self.MembershipID, Type: "directed"},
	}, LatestSeq: 4, FollowupNoticeReceipts: map[string]followupNoticeReceipt{"scheduled": {Seq: 3}}}
	store := &Store{}
	check := func(latest uint64, sent bool) {
		t.Helper()
		store.indexRoomHistory(room)
		status.Notice = executionNotice(status, backend)
		status.describeContextOverflow(store, id, latest)
		if status.Notice == nil || !strings.Contains(status.Notice.Message, "上下文窗口") ||
			strings.Contains(status.Notice.Message, "已发送") != sent || sent && !strings.Contains(status.Notice.Message, "#5") {
			t.Fatal(status.Notice)
		}
	}
	check(4, false)
	room.Messages = append(room.Messages, RoomMessage{Seq: 5, Author: self.Author, AuthorMembershipID: self.MembershipID})
	room.LatestSeq = 5
	check(4, false)
	check(5, true)
	status.CurrentGeneration = "rotated"
	check(5, false)
	status.CurrentGeneration = turn.WorkGeneration
	status.Error = "resume blocked"
	status.WorkContinuation = &workContinuationView{WorkID: turn.WorkID, Execution: workExecution(&turn), State: "blocked", Reason: turn.Error}
	check(5, true)
	status.WorkContinuation.Execution.Turn++
	status.Notice = executionNotice(status, backend)
	status.describeContextOverflow(store, id, 5)
	if status.Notice.Code != "session_unavailable" {
		t.Fatal("a different execution inherited the previous failure", status.Notice)
	}
}
