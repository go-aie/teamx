package room

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

func queryRunningInput(t *testing.T, access *serverAccess, token, after string) inputUpdate {
	t.Helper()
	w := accessRequest(access.wrap(nil), "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"`+after+`"}`, nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var v inputUpdate
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestInputUpdatesGroupIndependentPagesAndBurst(t *testing.T) {
	h, a := unifiedReaderFixture(t, 3)
	id := h.memberID("B", "generation-B")
	if err := h.store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: id, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: 3}}); err != nil {
		t.Fatal(err)
	}
	p, err := h.store.openPlatformInputStorage(id, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	b, err := newInputSession(h.ctx, a.service, p, "fixture-B", 1, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	access, _, _ := accessFixture(t)
	ta, ra, err := access.issueInputBinding(a)
	if err != nil {
		t.Fatal(err)
	}
	defer ra()
	tb, rb, err := access.issueInputBinding(b)
	if err != nil {
		t.Fatal(err)
	}
	defer rb()
	// Both already own different fixed pages when a burst arrives.
	readInputStream(t, a, "A-old", roomStreamRef(a.storage.id), 1, true)
	readInputStream(t, b, "B-old", roomStreamRef(id), 2, true)
	for i, text := range []string{"@A only you handle this", "共同纠偏：只分析，不修改", "@user 人类上下文", "无 @ 的新任务", "@B 评审继续"} {
		q := h.post(humanCaller, fmt.Sprint("burst-", i), text)
		if i == 0 {
			q.Mentions = []MessageMention{{Start: 0, End: 2, Kind: "agent", ID: "A", MembershipID: a.storage.id.MembershipID}}
		}
		if i == 2 {
			q.Mentions = []MessageMention{{Start: 0, End: 5, Kind: "human", ID: humanCaller.ID}}
		}
		roomCall[PostReceipt](t, h, q)
	}
	for _, token := range []string{ta, tb} {
		if v := queryRunningInput(t, access, token, "0"); v.Through != "8" {
			t.Fatal(v)
		}
	}
	if v := queryRunningInput(t, access, ta, "8"); v.Status != "unchanged" {
		t.Fatal(v)
	}
	if v := queryRunningInput(t, access, tb, "0"); v.Through != "8" {
		t.Fatal("A notification suppressed B", v)
	}
	// Finishing the old fixed range must precede the new burst.
	old := readInputStream(t, a, "A-rest", roomStreamRef(a.storage.id), 100, true)
	if len(old.Entries) != 2 || h.list(t).Members[0].ReadThrough != 3 {
		t.Fatal(old)
	}
	readInputStream(t, a, "A-new", roomStreamRef(a.storage.id), 100, true)
	if v := queryRunningInput(t, access, ta, "0"); v.Status != "unchanged" {
		t.Fatal(v)
	}
	state, _ := h.store.LoadRoom()
	if state.Members[1].ReadThrough != 2 {
		t.Fatal("A consumed B's page", state.Members)
	}
	if v := queryRunningInput(t, access, tb, "0"); v.Through != "8" {
		t.Fatal(v)
	}
	readInputStream(t, b, "B-rest", roomStreamRef(id), 100, true)
	readInputStream(t, b, "B-new", roomStreamRef(id), 100, true)
	if v := queryRunningInput(t, access, tb, "0"); v.Status != "unchanged" {
		t.Fatal(v)
	}
}

func TestInputUpdatesRecheckAfterProjection(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	roomCall[PostReceipt](t, h, h.post(humanCaller, "new", "correction"))
	access, _, handler := accessFixture(t)
	token, revoke, err := access.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	checks := 0
	s.validate = func(context.Context) error {
		checks++
		if checks == 3 {
			return ErrIdentity
		}
		return nil
	}
	w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"0"}`, nil)
	if w.Code != 403 || checks != 3 {
		t.Fatal("late identity change returned an update", checks, w.Code, w.Body.String())
	}
}

func TestInputUpdatesContinuationCorrectionKeepsWorkEvidence(t *testing.T) {
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
	})
	first := f.attempt(t)
	readInputStream(t, first.input, "original", roomStreamRef(f.id), 100, true)
	original := inspectContinuation(t, first.input)
	f.finish <- dsh.ErrUnavailable
	f.settled(t, 1)
	f.advance(16 * time.Second)
	next := f.attempt(t)
	access, _, _ := accessFixture(t)
	token, revoke, err := access.issueInputBinding(next.input)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	appendMemberInput(t, f.h, 2, 2)
	before := inspectContinuation(t, next.input)
	if v := queryRunningInput(t, access, token, "0"); v.Through != "2" {
		t.Fatal(v)
	}
	if after := inspectContinuation(t, next.input); !reflect.DeepEqual(before, after) {
		t.Fatal("reminder changed work")
	}
	readInputStream(t, next.input, "correction", roomStreamRef(f.id), 100, true)
	after := inspectContinuation(t, next.input)
	if after.WorkID != original.WorkID || after.AutoResumeAttempts != 1 || len(after.Pages) <= len(original.Pages) || !reflect.DeepEqual(after.Pages[0], before.Pages[0]) {
		t.Fatal("correction replaced original work/evidence", after)
	}
	f.finish <- nil
	done := f.settled(t, 2)
	if done.WorkContinuation != nil || done.Agent.Turn.WorkID != original.WorkID {
		t.Fatal(done)
	}
}

func TestInputUpdatesCalendarOnlyBecomesMixedOnFormalRead(t *testing.T) {
	state := historyRoom(1, "already consumed")
	state.Members[0].ReadThrough = 1
	var due atomic.Bool
	due.Store(true)
	f := continuationSchedulerState(t, state, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
		m.AdditionalWorkReady = func() bool { return due.Load() }
	})
	turn := f.attempt(t)
	due.Store(false)
	access, _, _ := accessFixture(t)
	token, revoke, err := access.issueInputBinding(turn.input)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	appendMemberInput(t, f.h, 2, 2)
	if v := queryRunningInput(t, access, token, "0"); v.Through != "2" {
		t.Fatal(v)
	}
	agent, _ := f.h.store.LoadAgent(f.id)
	if agent.Turn.WorkID != "" {
		t.Fatal("query created mixed work", agent)
	}
	readInputStream(t, turn.input, "mixed", roomStreamRef(f.id), 100, true)
	agent, _ = f.h.store.LoadAgent(f.id)
	root := inspectContinuation(t, turn.input)
	if root.WorkID == "" || agent.Turn.WorkID != root.WorkID || root.CurrentExecution != turn.input.execution {
		t.Fatal("formal read did not establish mixed association", agent, root)
	}
	f.finish <- nil
	f.settled(t, 1)
}

func TestInputUpdatesMembershipReplacementAndNewExecution(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	access, _, handler := accessFixture(t)
	token, revoke, err := access.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	roomCall[MemberInfo](t, h, RemoveMember{s.storage.id})
	roomCall[MemberInfo](t, h, AddMember{MemberIdentity: h.memberID("A", "replacement-A"), Runner: RunnerConfig{Kind: "dsh", Profile: "fixture-ignore"}, Target: h.target})
	if w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"0"}`, nil); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	state, _ := h.store.LoadRoom()
	for _, m := range state.Members {
		if m.MembershipID == "replacement-A" && m.ReadThrough != state.LatestSeq {
			t.Fatal("rejoin inherited old unread", m)
		}
	}

	id := h.memberID("A", "replacement-A")
	if err := h.store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: id, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: state.LatestSeq}}); err != nil {
		t.Fatal(err)
	}
	p, err := h.store.openPlatformInputStorage(id, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	next, err := newInputSession(h.ctx, s.service, p, "replacement-session", 1, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	fresh, release, err := access.issueInputBinding(next)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	roomCall[PostReceipt](t, h, h.post(humanCaller, "after-rejoin", "new membership input"))
	if v := queryRunningInput(t, access, fresh, "0"); v.Through != "2" {
		t.Fatal("new membership missed user update", v)
	}
}

// Keep the formal page/attachment contract in its original tests; notifications
// must not acquire that lease, reserve a page or increase its image allowance.
func TestInputUpdatesDoesNotChangeFormalBudget(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	access, _, _ := accessFixture(t)
	token, revoke, err := access.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	readInputStream(t, s, "old", roomStreamRef(s.storage.id), 100, true)
	roomCall[PostReceipt](t, h, h.post(humanCaller, "new", "new user input"))
	before, _ := s.inputState(h.ctx)
	for range 5 {
		queryRunningInput(t, access, token, "0")
	}
	after, _ := s.inputState(h.ctx)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("query refreshed formal quota or receipt state")
	}
	deliverRoom(t, s, inputstream.ReadRequest{Turn: 1, Stream: roomStreamRef(s.storage.id), ID: "new"})
}

func TestInputUpdatesGenerationReplacementKeepsFreshBindingIndependent(t *testing.T) {
	h, old := unifiedReaderFixture(t, 1)
	access, _, handler := accessFixture(t)
	token, revoke, err := access.issueInputBinding(old)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	roomCall[PostReceipt](t, h, h.post(humanCaller, "old-execution", "old update"))
	if v := queryRunningInput(t, access, token, "0"); v.Through != "2" {
		t.Fatal(v)
	}
	agent, err := h.store.LoadAgent(old.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	agent.TurnNumber = 2
	agent.Turn = &TurnRecord{Number: 2, Status: "running", SnapshotSeq: 2}
	if err := h.store.SaveAgent(agent); err != nil {
		t.Fatal(err)
	}
	next, err := newInputSession(h.ctx, old.service, old.storage, "replacement-generation", 2, false, old.validate)
	if err != nil {
		t.Fatal(err)
	}
	fresh, release, err := access.issueInputBinding(next)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if w := accessRequest(handler, "POST", "/v1/agent/input-updates", token, "", `{"after_seq":"0"}`, nil); w.Code != 403 {
		t.Fatal("old execution crossed generation", w.Code)
	}
	if v := queryRunningInput(t, access, fresh, "0"); v.Status != "unchanged" {
		t.Fatal("old update escaped new admission", v)
	}
	roomCall[PostReceipt](t, h, h.post(humanCaller, "fresh-execution", "new generation update"))
	if v := queryRunningInput(t, access, fresh, "0"); v.Through != "3" {
		t.Fatal(v)
	}
	if h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("replacement consumed old or new input")
	}
}
