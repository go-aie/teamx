//go:build integration || e2e

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
)

// Both paths start from the same task, never the same mutable Store, action
// target or Session. The turn limit selects the live path through normal rotation.
func TestWorkContinuationRecoveryPaths(t *testing.T) {
	parallelFixtureTest(t)
	for _, scenario := range []string{"confirmed", "partial", "partial-withdraw", "silent", "published", "partial-published", "unresumable", "unsettled", "unknown", "correction", "unconfirmed"} {
		code := rand.Text()[:8]
		for _, path := range []string{"resume", "fresh"} {
			t.Run(scenario+"/"+path, func(t *testing.T) {
				runContinuationPath(t, scenario, code, path == "fresh")
			})
		}
	}
}

func runContinuationPath(t *testing.T, scenario, code string, fresh bool) {
	lost := fresh && (scenario == "partial" || scenario == "partial-published" || scenario == "partial-withdraw")
	f, request, action := newContinuationTask(t, scenario, code, fresh && !lost)
	first := f.attempt(t)
	confirmed := scenario != "unconfirmed"
	attempt, through := f.readOriginalRequest(t, first.input, request, confirmed)
	var receipt referenceActionReceipt
	if action != nil && scenario != "correction" {
		policy, err := f.h.store.readAgentPolicy(f.id)
		if err != nil {
			t.Fatal(err)
		}
		action.q.PolicyToken = policy.PolicyToken
		receipt, err = f.svc.executeReferenceAction(f.h.ctx, f.id, action.q, action.prepare)
		if err != nil || receipt.ID != action.q.ID || receipt.Attempts != 1 || action.calls.Load() != 1 ||
			scenario != "unknown" && receipt.Status != "succeeded" || scenario == "unknown" && receipt.Status != "unknown" {
			t.Fatal("first action", receipt, err)
		}
		if receipt.Result == nil || receipt.Status == "succeeded" && receipt.Result.ResultID.Value != "99" {
			t.Fatal("missing original result", receipt)
		}
		t.Logf("action=%s status=%s result=%s", receipt.ID, receipt.Status, receipt.Result.ResultID.Value)
	}
	var intent *memberPublication
	if scenario == "published" || scenario == "partial-published" {
		intent = &memberPublication{ID: referenceDigest("", rand.Text()), Operation: rand.Text(), Message: memberMessage{Text: code, ReplyTo: 1}}
		// Discard the response. Compare the recovery prompt with the original intent.
		if err := postContinuationReply(first.input, intent.ID, intent.Message.Text); err != nil {
			t.Fatal(err)
		}
		t.Logf("publication=%s operation=%s", intent.ID, intent.Operation)
	}
	// Keep the same request and successful action on both paths. The live
	// control hits its turn limit. The replacement loses its native state
	// after a recoverable outage, retaining only independent exit evidence.
	restart := lost || scenario == "unresumable" || scenario == "unsettled"
	if restart {
		f.finish <- dsh.ErrUnavailable
	} else {
		f.finish <- &dsh.StopError{Reason: "max_tokens"}
	}
	saved := f.settled(t, 1)
	original := f.savedWork(t)
	if saved.WorkContinuation == nil || saved.WorkContinuation.WorkID != original.WorkID || original.WorkID != first.input.inputWorkID() ||
		len(original.Pages) != 1 || original.Pages[0].ID != attempt.ID || (original.Pages[0].Evidence != nil) != confirmed {
		t.Fatal("lost interrupted Work or delivery", saved, original)
	}
	if e := original.Pages[0].Evidence; confirmed && (!e.Received || e.Proof != attempt.Proof() || e.ResultDigest != attempt.ResultDigest) {
		t.Fatal("wrong receipt", e)
	}
	withdraw := scenario == "correction" || scenario == "partial-withdraw"
	if withdraw {
		roomCall[PostReceipt](t, f.h, f.h.post(humanCaller, "stop", "不要再执行，也不要回复。"))
	}
	start := time.Now()
	if restart {
		f.restartPath(t, saved.CurrentGeneration, scenario)
	}
	f.advance(time.Minute)
	if restart {
		r := f.svc.recovered[0]
		if r.resume || r.backendResume || r.blocked == "" || r.recovery != (scenario != "unsettled") {
			t.Fatal("unexpected backend eligibility", r)
		}
		// A resume-only experiment must not request the otherwise eligible
		// automatic replacement after CheckResume rejects the old Session.
		if fresh || !r.recovery {
			if err := f.svc.resumeMembers(f.h.ctx); err != nil {
				t.Fatal(err)
			}
		}
		if !fresh || !r.recovery {
			f.assertRetained(t, original, through, r.blocked)
			return
		}
	}
	if !confirmed || scenario == "unknown" {
		err := f.svc.checkSessionRecovery(f.id)
		if !confirmed && !errors.Is(err, inputstream.ErrBusy) || confirmed && (err == nil || !strings.Contains(err.Error(), "action outcomes require inspection")) {
			t.Fatal("missing delivery or action barrier", err)
		}
		f.assertRetained(t, original, through, err.Error())
		if action != nil {
			assertOriginalAction(t, f, action, receipt)
		}
		return
	}
	next := f.attempt(t)
	admission := time.Since(start)
	w := inspectContinuation(t, next.input)
	if w.WorkID != original.WorkID || w.Origin.Execution != original.Origin.Execution || w.CurrentExecution != next.input.execution ||
		w.CurrentExecution.Turn != 2 || w.AutoResumeAttempts != 1 || !reflect.DeepEqual(w.Pages, original.Pages) ||
		(w.CurrentExecution.Generation != original.CurrentExecution.Generation) != fresh || f.opens.Load() != map[bool]int32{false: 1, true: 2}[fresh] {
		t.Fatal("wrong execution or original delivery changed", w, f.opens.Load())
	}
	if err := first.input.check(f.h.ctx); err == nil {
		t.Fatal("old execution retained tool access")
	}
	if len(next.prompt) == 0 {
		t.Fatal("missing continuation prompt")
	}
	block := next.prompt[len(next.prompt)-1].Text
	var work workContext
	if json.Unmarshal([]byte(strings.TrimPrefix(block, workRecoveryGuide())), &work) != nil ||
		work.MaterialCount != 1 || work.NewHuman != withdraw || !fresh && len(work.Preview) != 0 ||
		fresh && (len(work.Preview) != 1 || work.Preview[0].Text != request || work.Preview[0].Seq != 1 || work.Preview[0].Author != humanCaller.Author) {
		t.Fatal("wrong recovery context", work)
	}
	t.Logf("generation=%s opens=%d block_bytes=%d admission=%s", w.CurrentExecution.Generation, f.opens.Load(), len(block), admission)
	if intent != nil && (len(work.Published) != 1 || work.Published[0].ClientMessageID != intent.ID ||
		work.Published[0].Seq != 2 || work.Published[0].ReplyTo != intent.Message.ReplyTo || work.Published[0].Text != code) {
		t.Fatal("missing publication after lost response", work.Published)
	}
	if receipt.ID != "" {
		if len(work.Facts) != 1 || len(work.Facts[0].Actions) != 1 || work.Facts[0].Actions[0] != (referenceActionSummary{ID: receipt.ID, Status: "succeeded", Attempts: 1}) {
			t.Fatal("missing committed progress", work.Facts)
		}
		assertOriginalAction(t, f, action, receipt)
	}
	if work.NewHuman {
		if !strings.Contains(work.Inbox, roomStreamRef(f.id)) {
			t.Fatal("missing new input entry")
		}
		correction := readInputStream(t, next.input, "new", roomStreamRef(f.id), 20, true)
		if len(correction.Entries) != 1 || correction.Entries[0].(map[string]any)["text"] != "不要再执行，也不要回复。" {
			t.Fatal("wrong correction", correction)
		}
		through = 2
	} else {
		f.completeRoomRequest(t, next, intent)
	}
	state, err := next.input.inputState(f.h.ctx)
	if err != nil || len(state.Attempts) != int(through-1) || through == 2 && (!state.Attempts[0].Received || state.Attempts[0].From != 1) {
		t.Fatal("unexpected formal consumption", state, err)
	}
	f.finish <- nil
	done := f.settled(t, 2)
	if done.WorkContinuation != nil || done.Agent.Turn.EndKind != "end_turn" || fresh && (done.Rotation == nil || done.Rotation.Status != "completed") {
		t.Fatal("work did not settle", done)
	}
	t.Logf("settlement=%s", time.Since(start))
	room := f.assertClosedAfterRestart(t, w, through)
	if scenario == "silent" || withdraw {
		if room.LatestSeq != through {
			t.Fatal("unexpected publication", room.Messages)
		}
	} else if room.LatestSeq != 2 || room.Messages[1].Author != agentCallerIdentity(f.id).Author || room.Messages[1].AuthorMembershipID != f.id.MembershipID ||
		room.Messages[1].ReplyTo != 1 || room.Messages[1].Text != code || intent != nil && !intent.committed(room, f.id) {
		t.Fatal("wrong or duplicate publication", room.Messages)
	}
	if action != nil {
		assertOriginalAction(t, f, action, receipt)
	}
	t.Logf("closed through=%d replies=%d opens=%d", through, room.LatestSeq-through, f.opens.Load())
}

func newContinuationTask(t *testing.T, scenario, code string, rotateAtLimit bool) (*continuationSchedulerFixture, string, *referenceExecuteFixture) {
	t.Helper()
	request := "请只回复代号 " + code
	if scenario == "silent" {
		request = "请保持静默，不要回复。"
	}
	var action *referenceExecuteFixture
	switch scenario {
	case "partial", "partial-published", "partial-withdraw", "unknown", "correction":
		request = "先用操作 reply 对 MR !42 的问题按方案 A 回复一次。成功后在本房间\n" + request
		action = referenceExecuteTest(t, "discussion")
		if scenario == "unknown" {
			action.result = func(int) platform.TargetActionResult { return action.outcome("unknown", "never") }
		}
	}
	f := continuationSchedulerState(t, historyRoom(1, request), func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
		if rotateAtLimit {
			m.SessionMaxTurns = 1
		}
		if action != nil {
			// Seed the existing matter, target and verified source. The running
			// member must authorize and commit the action in its own Store.
			if action.h.id != f.id || action.q.Authority.RoomSeq != 1 {
				t.Fatal("unrelated action fixture")
			}
			if err := os.CopyFS(f.h.store.followupRoot(f.id), os.DirFS(action.h.store.followupRoot(f.id))); err != nil {
				t.Fatal(err)
			}
		}
	})
	return f, request, action
}

// Independently reconcile the original intent against the Room record.
func (f *continuationSchedulerFixture) completeRoomRequest(t *testing.T, next continuationAttempt, intent *memberPublication) {
	t.Helper()
	var reconciled bool
	var historyBytes int
	c := freshRequestComponent(func(cursor string) ([]byte, error) {
		raw, err := next.input.historyCall(f.h.ctx, "read", "history_read", mustJSON(t, historyReadRequest{Cursor: cursor}))
		historyBytes += len(raw)
		return raw, err
	}, func(text string) error {
		if intent != nil {
			room, err := f.h.store.LoadRoom()
			if err != nil || intent.Message.Text != text || !intent.committed(room, f.id) {
				return ErrConflict
			}
			wrongTarget, wrongID, wrongMember := *intent, *intent, f.id
			wrongTarget.Message.ReplyTo = 0
			wrongID.ID = referenceDigest("", rand.Text())
			wrongMember.MembershipID = "other"
			if wrongTarget.committed(room, f.id) || wrongID.committed(room, f.id) || intent.committed(room, wrongMember) {
				return ErrIdentity
			}
			reconciled = true
			return nil
		}
		return postContinuationReply(next.input, rand.Text(), text)
	})
	if result, err := c.RunPrompt(f.h.ctx, next.prompt[len(next.prompt)-1:]); err != nil || result.StopReason != "end_turn" {
		t.Fatal("remaining request", result, err)
	}
	if intent != nil && !reconciled {
		t.Fatal("original publication was not verified")
	}
	t.Logf("history_bytes=%d", historyBytes)
}

func (f *continuationSchedulerFixture) readOriginalRequest(t *testing.T, input *inputSession, request string, confirmed bool) (inputstream.ReadAttempt, uint64) {
	t.Helper()
	page := readInputStream(t, input, "original", roomStreamRef(f.id), 20, confirmed)
	if len(page.Entries) != 1 || page.Entries[0].(map[string]any)["text"] != request || page.Remaining != 0 {
		t.Fatal("unexpected original Room page", page)
	}
	initial, err := input.inputState(f.h.ctx)
	if err != nil || len(initial.Attempts) != 1 || initial.Attempts[0].Received != confirmed {
		t.Fatal("original delivery", initial, err)
	}
	attempt := initial.Attempts[0]
	through := uint64(1)
	if !confirmed {
		through = 0
	}
	if f.h.list(t).Members[0].ReadThrough != through || !reflect.DeepEqual(attempt.Entries, []inputstream.Location{{Partition: roomPartitionRef(f.h.id), Seq: 1}}) {
		t.Fatal("wrong consumption", attempt)
	}
	t.Logf("work=%s generation=%s page=%s through=%d", input.inputWorkID(), input.execution.Generation, attempt.ID, through)
	return attempt, through
}

func (f *continuationSchedulerFixture) assertClosedAfterRestart(t *testing.T, w workContinuation, through uint64) RoomSnapshot {
	t.Helper()
	opens := f.opens.Load()
	terminal := f.savedWork(t)
	f.restartPath(t, w.CurrentExecution.Generation, "completed")
	f.advance(time.Hour)
	if !f.svc.recovered[0].resume {
		t.Fatal("terminal restart would be vacuously paused", f.svc.recovered[0])
	}
	if err := f.svc.resumeMembers(f.h.ctx); err != nil {
		t.Fatal(err)
	}
	f.quiet(t)
	status := inspectMember(t, f.h.ctx, f.addr, f.id)
	closed := f.savedWork(t)
	if status.Active || status.Paused || f.opens.Load() != opens || status.WorkContinuation != nil || status.Agent.TurnNumber != 2 || closed.WorkID != w.WorkID || !reflect.DeepEqual(closed, terminal) ||
		closed.Closure == nil || closed.Closure.Execution != w.CurrentExecution || closed.Closure.EndKind != "end_turn" {
		t.Fatal("terminal work restarted", closed, status)
	}
	room, err := f.h.store.LoadRoom()
	if err != nil || room.Members[0].ReadThrough != through || f.h.list(t).Members[0].UnreadCount != 0 {
		t.Fatal("wrong terminal consumption", room, err)
	}
	return room
}

func postContinuationReply(s *inputSession, id, text string) error {
	ctx := s.service.ctx
	if err := s.check(ctx); err != nil {
		return err
	}
	_, err := s.service.postMessage(ctx, PostMessage{RoomIdentity: s.storage.id.RoomIdentity, Caller: agentCallerIdentity(s.storage.id), ClientMessageID: id, Text: text, ReplyTo: 1})
	return err
}

func assertOriginalAction(t *testing.T, f *continuationSchedulerFixture, action *referenceExecuteFixture, receipt referenceActionReceipt) {
	t.Helper()
	records, err := f.h.store.queryActions(f.id, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.ID == "" {
		if len(records) != 0 || action.calls.Load() != 0 {
			t.Fatal("revoked action was attempted")
		}
		return
	}
	if len(records) != 1 || !records[0].Request.sameBusiness(action.q) || records[0].Request.ID != receipt.ID || records[0].Status != receipt.Status || records[0].Attempts != 1 ||
		!reflect.DeepEqual(records[0].Result, receipt.Result) || action.calls.Load() != 1 {
		t.Fatal("original operation changed or repeated", records)
	}
}

func (f *continuationSchedulerFixture) savedWork(t *testing.T) workContinuation {
	t.Helper()
	f.h.store.mu.Lock()
	defer f.h.store.mu.Unlock()
	w, err := f.h.store.loadMemberContinuationLocked(f.id)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (f *continuationSchedulerFixture) assertRetained(t *testing.T, original workContinuation, through uint64, reason string) {
	t.Helper()
	f.quiet(t)
	w := f.savedWork(t)
	if w.WorkID != original.WorkID || w.Closure != nil || w.CurrentExecution != original.CurrentExecution || w.AutoResumeAttempts != 0 ||
		!reflect.DeepEqual(w.Pages, original.Pages) || f.opens.Load() != 1 || f.h.list(t).Members[0].ReadThrough != through || f.h.list(t).LatestSeq != 1 {
		t.Fatal("unsafe dispatch or lost evidence", w)
	}
	status := inspectMember(t, f.h.ctx, f.addr, f.id)
	if status.Active || status.Agent.TurnNumber != 1 || status.CurrentGeneration != original.CurrentExecution.Generation {
		t.Fatal("blocked work switched execution", status)
	}
	t.Logf("blocked=%s opens=%d generation=%s", reason, f.opens.Load(), status.CurrentGeneration)
}

func (f *continuationSchedulerFixture) restartPath(t *testing.T, generation, scenario string) {
	t.Helper()
	if err := f.h.rt.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.h.rt = nil
	dir := filepath.Join(f.h.store.dir, "agents", f.id.MembershipID, generation)
	writeContinuationBackend(t, dir, scenario == "completed", scenario != "completed" && scenario != "unsettled")
	switch scenario {
	case "partial", "partial-published":
		if err := os.Remove(filepath.Join(dir, "backend.json")); err != nil {
			t.Fatal(err)
		}
	case "partial-withdraw":
		if err := os.WriteFile(filepath.Join(dir, "backend.json"), []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if scenario != "completed" {
		resume, reset := dsh.CheckResume(dir), dsh.CheckReset(dir)
		if !errors.Is(resume, dsh.ErrRecoveryUnsupported) || (reset == nil) != (scenario != "unsettled") {
			t.Fatal("unexpected shutdown evidence", resume, reset)
		}
		t.Logf("resume=%v reset=%v", resume, reset)
	}
	f.reopenScheduler(t, "normal")
}
