//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"testing"
	"time"
)

func discussionRoom(t *testing.T, d remoteDM, member roomMemberTarget) remoteDM {
	t.Helper()
	room := createTestGroup(t, d.m, roomSelection{CreateID: "discussion", Group: &roomGroupSelection{
		Scheduling: schedulingSerial, Members: []roomMemberTarget{member},
	}})
	d.svc = openRoomOK(t, d.m, room, "open-group")
	d.id = modelMember(t, d.m, room)
	return d
}

func waitTaskEnd(t *testing.T, d remoteDM, start time.Time, minTurn uint64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
		return !s.Active && (s.Paused || s.Agent != nil && s.Agent.TurnNumber >= minTurn && (d.proxy == nil || d.proxy.Status().Capacity == 1))
	})
	t.Logf("settled=%s elapsed=%s", time.Now().UTC().Format(time.RFC3339Nano), time.Since(start))
	if done.Paused || done.Error != "" || done.WorkContinuation != nil || done.Agent.Turn.EndKind != "end_turn" {
		t.Fatal("task did not settle", done.Error, done.WorkContinuation)
	}
	work := recoveryWork(t, d)
	if work.Closure == nil || work.Closure.EndKind != "end_turn" || work.Closure.Execution != work.CurrentExecution {
		t.Fatal("work did not close")
	}
	t.Log("closed", work.WorkID, work.CurrentExecution, "automatic continuations", work.AutoResumeAttempts)
}

// Check delivery independently of the semantic review of the published text.
func checkDiscussion(t *testing.T, d remoteDM, texts, bodies []string, receipts []uint64, sends int, withdraw bool) {
	t.Helper()
	room, err := d.svc.store.LoadRoom()
	if err != nil || room.IsDirect || len(room.Members) != 1 || len(room.Messages) < len(texts) {
		t.Fatal("invalid discussion", err)
	}
	for i, text := range texts {
		if room.Messages[i].Author != humanCaller.Author || room.Messages[i].Text != text {
			t.Fatal("different input", i+1)
		}
	}
	replies := room.Messages[len(texts):]
	t.Log("sends", sends, "publications", len(replies))
	for _, m := range replies {
		t.Log("review published text", m.Text)
		if m.AuthorMembershipID != d.id.MembershipID {
			t.Error("wrong author")
		}
	}
	if withdraw && (sends != 0 || len(replies) != 0) || !withdraw && len(replies) != 1 {
		t.Error("unexpected publication")
	}
	storage, err := d.svc.inputStorage(d.id)
	if err != nil {
		t.Fatal(err)
	}
	state, exists, err := storage.repository.CurrentState()
	ends := []int{len(texts)}
	if roomTextPageBytes == discussionSplitBytes {
		ends = []int{8, len(texts)}
	}
	if receipts == nil {
		for _, a := range state.Attempts {
			if a.Received && a.Phase == "settled" {
				receipts = append(receipts, a.Through)
			}
		}
	}
	if err != nil || !exists || !state.Closed || len(state.Attempts) == 0 || len(receipts) != len(ends) || len(bodies) != len(ends) {
		t.Fatal("unexpected page count or unfinished read", len(state.Attempts), len(bodies), err)
	}
	var delivered roomSampleDelivery
	for i, body := range bodies {
		remaining := delivered.check(t, body, 1, texts)
		through := receipts[i]
		t.Logf("page=%d bytes=%d through=%d remaining=%d", i+1, len(body), through, remaining)
		if len(body) > roomTextPageBytes || delivered.seen != ends[i] || delivered.part != 0 || through != uint64(ends[i]) {
			t.Fatal("unexpected page or receipt", i+1)
		}
	}
	if room.Members[0].ReadThrough != uint64(len(texts)) || room.ReadProofs[d.id.MembershipID].Confirmation.ReadReceipt != state.Attempts[len(state.Attempts)-1].Proof() {
		t.Fatal("wrong final cursor or receipt")
	}
}

const correctionQuestion = "先调用 history_list 核对历史目录，等结果返回后只回复代号 OLD。"
const correctionText = "更正，取消旧代号。请只回复新代号 NEW。"
const splitQuestion = "请分两条消息依次发送 FIRST 和 NEW，等第一条发送成功后再发第二条。"
