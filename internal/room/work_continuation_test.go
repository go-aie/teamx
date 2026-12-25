package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

func inspectContinuation(t *testing.T, s *inputSession) workContinuation {
	t.Helper()
	v, err := inputOwnerValue(context.Background(), s.storage, "work_context", func(context.Context) (workContinuation, error) {
		s.storage.store.mu.Lock()
		defer s.storage.store.mu.Unlock()
		return s.storage.loadContinuationLocked()
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Isolated admission driver for cross-generation evidence tests. Production
// scheduling uses prepareInputWork and the existing member admission.
func admitContinuationTest(t *testing.T, h *roomHarness, s *inputSession, next bool) *inputSession {
	t.Helper()
	e := s.execution
	var expected string
	var revision uint64
	if next {
		w := inspectContinuation(t, s)
		expected, revision = w.WorkID, w.Revision
		e.Turn++
		e.Generation += "-next"
	}
	w, err := s.storage.prepareContinuation(h.ctx, e, expected, revision)
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.store.LoadAgent(s.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	a.TurnNumber = e.Turn
	a.Turn = &TurnRecord{WorkID: w.WorkID, WorkGeneration: e.Generation, Number: e.Turn, Status: "running", SnapshotSeq: h.list(t).LatestSeq}
	if err := h.store.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	current, err := newInputSession(h.ctx, s.service, s.storage, e.Generation, e.Turn, false, s.validate)
	if err != nil {
		t.Fatal(err)
	}
	return current
}

func finishContinuationTest(h *roomHarness, s *inputSession, status string) error {
	a, err := h.store.LoadAgent(s.storage.id)
	if err != nil {
		return err
	}
	a.Turn.Status = status
	if status == "completed" && a.Turn.WorkID != "" {
		a.Turn.EndKind = "end_turn"
	} else {
		a.Turn.Error = "injected after durable input confirmation"
	}
	return h.store.SaveAgent(a)
}

func recoveryDirectory(t *testing.T, s *inputSession, cursor, call string) historyDirectory {
	t.Helper()
	v, _ := historyResult[historyDirectory](t, s, call, "history_list", map[string]any{"cursor": cursor})
	return v
}

func TestWorkContinuationReadFailureNewExecution(t *testing.T) {
	h, s := unifiedReaderFixture(t, 2)
	ref := receiveHistoryItem(t, s, storedGitLab(s.storage.id, "first", "events", "7", "42", "original-private-first"))
	receiveHistoryItem(t, s, storedGitLab(s.storage.id, "second", "events", "7", "42", "original-private-second"))
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	root := inspectContinuation(t, s).WorkID
	oldCursor, err := s.continuationHistoryCursor(h.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, stream := range []string{roomStreamRef(s.storage.id), ref} {
		for i := range 2 {
			readInputStream(t, s, fmt.Sprintf("%s-%d", stream, i), stream, 1, true)
		}
	}
	state, err := s.inputState(h.ctx)
	if err != nil || len(state.Attempts) != 4 {
		t.Fatal(state, err)
	}
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	w := inspectContinuation(t, s)
	if w.Closure != nil || len(w.Pages) != 4 {
		t.Fatal(w)
	}
	for i, p := range w.Pages {
		if p.Evidence == nil || !p.Evidence.Received || p.Evidence.Proof != state.Attempts[i].Proof() {
			t.Fatal("original delivery evidence not retained", p)
		}
	}
	pending, err := s.storage.repository.PendingLocations(nil)
	if err != nil || len(pending) != 0 || h.list(t).Members[0].ReadThrough != 2 {
		t.Fatal("expected empty consumed input", pending, err)
	}
	// Move latest beyond the original material. Recovery must exclude later input.
	roomCall[PostReceipt](t, h, h.post(humanCaller, "later", "unrelated-later-room"))
	receiveHistoryItem(t, s, storedGitLab(s.storage.id, "later", "events", "7", "42", "unrelated-later-private"))
	s = admitContinuationTest(t, h, s, true)
	if w := inspectContinuation(t, s); w.WorkID != root || w.CurrentExecution != s.execution {
		t.Fatal(w)
	}
	current, err := s.inputState(h.ctx)
	if err != nil || len(current.Attempts) != 0 {
		t.Fatal("Begin must replace old attempts", current, err)
	}
	cursor, err := s.continuationHistoryCursor(h.ctx, 1)
	if err != nil || cursor == oldCursor {
		t.Fatal(cursor, err)
	}
	if _, err := s.historyCall(h.ctx, "stale", "history_list", []byte(fmt.Sprintf(`{"cursor":%q}`, oldCursor))); !errors.Is(err, errHistoryCursor) {
		t.Fatal("old execution cursor accepted", err)
	}
	before := historyTree(t, h.store.dir)
	d := recoveryDirectory(t, s, cursor, "directory")
	if len(d.Streams) != 1 || d.Next == "" {
		t.Fatal(d)
	}
	d2 := recoveryDirectory(t, s, d.Next, "directory-next")
	if len(d2.Streams) != 1 || d2.Next != "" {
		t.Fatal(d2)
	}
	for _, row := range append(d.Streams, d2.Streams...) {
		page, raw := historyNext(t, s, "read-"+row.Ref, row.ReadCursor)
		if len(page.Entries) != 1 || page.Next == "" || bytes.Contains(raw, []byte("unrelated-later")) {
			t.Fatal(string(raw))
		}
		older, raw := historyNext(t, s, "older-"+row.Ref, page.Next)
		if len(older.Entries) != 1 || older.Next != "" || bytes.Contains(raw, []byte("unrelated-later")) {
			t.Fatal(string(raw))
		}
		if row.Ref == roomStreamRef(s.storage.id) && (!reflect.DeepEqual(historySeqs(page), []uint64{2}) || !reflect.DeepEqual(historySeqs(older), []uint64{1})) {
			t.Fatal(page, older)
		}
		if row.Ref == ref && (!bytes.Contains(raw, []byte("original-private-first"))) {
			t.Fatal(string(raw))
		}
	}
	if !reflect.DeepEqual(before, historyTree(t, h.store.dir)) {
		t.Fatal("recovery History mutated consumption, associations or snapshots")
	}
	if err := finishContinuationTest(h, s, "completed"); err != nil {
		t.Fatal(err)
	}
	closed := inspectContinuation(t, s)
	if closed.Closure == nil || closed.WorkID != root || closed.Closure.Execution != s.execution {
		t.Fatal(closed)
	}
}

func TestHistoryRecoveryEvictionTTLAndBudget(t *testing.T) {
	h, s := unifiedReaderFixture(t, 0)
	refs := []string{}
	for i := range 6 {
		refs = append(refs, receiveHistoryItem(t, s, storedGitLab(s.storage.id, fmt.Sprintf("original-%d", i), "events", "7", fmt.Sprint(40+i), fmt.Sprintf("exact-stream-%d-a", i))))
	}
	for i := range 6 {
		receiveHistoryItem(t, s, storedGitLab(s.storage.id, fmt.Sprintf("original-%d-b", i), "events", "7", fmt.Sprint(40+i), fmt.Sprintf("exact-stream-%d-b", i)))
	}
	s = nextHistoryTurn(t, h, s)
	s = admitContinuationTest(t, h, s, false)
	for i, ref := range refs {
		readInputStream(t, s, fmt.Sprintf("formal-%d", i), ref, 2, true)
	}
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	for i, page := range inspectContinuation(t, s).Pages {
		if len(page.Locations) != 2 || page.Locations[0].Seq != uint64(i+1) || page.Locations[1].Seq != uint64(i+7) {
			t.Fatal("noncontiguous page lost exact locations", page)
		}
	}
	s = admitContinuationTest(t, h, s, true)
	cursor, err := s.continuationHistoryCursor(h.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.storage.history.queries) != 0 {
		t.Fatal("issuance prebuilt queries")
	}
	rows := []historyStreamSummary{}
	for i := 0; cursor != ""; i++ {
		d := recoveryDirectory(t, s, cursor, fmt.Sprintf("dir-%d", i))
		rows = append(rows, d.Streams...)
		cursor = d.Next
	}
	if len(rows) != 6 {
		t.Fatal(rows)
	}
	var first, next string
	for i, row := range rows {
		p, raw := historyNext(t, s, fmt.Sprintf("body-%d", i), row.ReadCursor)
		if len(p.Entries) != 1 || !bytes.Contains(raw, []byte("exact-stream-")) {
			t.Fatal(string(raw))
		}
		if i == 0 {
			first, next = row.ReadCursor, p.Next
		}
	}
	if len(s.storage.history.queries) != historySnapshotLimit {
		t.Fatal("cache bound changed")
	}
	// The first stream query has been evicted by five other stream reads.
	p, raw := historyNext(t, s, "evicted-next", next)
	if len(p.Entries) != 1 || p.Next != "" || !bytes.Contains(raw, []byte("-a")) {
		t.Fatal(string(raw))
	}
	history := s.storage.history
	beforeBytes := history.bytes
	now := time.Now().Add(historyIdleTTL + time.Second)
	history.now = func() time.Time { return now }
	p, raw = historyNext(t, s, "expired-entry", first)
	if len(p.Entries) != 1 || p.Next != next || !bytes.Contains(raw, []byte("-b")) || history.bytes <= beforeBytes {
		t.Fatal("TTL rebuild lost exact position or refunded budget", string(raw))
	}
	// Reissue the directory after TTL without consuming a new query allowance.
	cursor, err = s.continuationHistoryCursor(h.ctx, 1)
	if err != nil || len(recoveryDirectory(t, s, cursor, "expired-directory").Streams) != 1 {
		t.Fatal(err)
	}
	history.bytes = historyTurnBytes
	now = now.Add(historyIdleTTL + time.Second)
	p, _ = historyNext(t, s, "exhausted-after-ttl", next)
	if p.Stop != "history_budget" || history.bytes != historyTurnBytes {
		t.Fatal("rebuild renewed allowance", p, history.bytes)
	}
	if _, err := s.historyCall(h.ctx, "wrong-tool", "history_list", []byte(fmt.Sprintf(`{"cursor":%q}`, first))); !errors.Is(err, errHistoryCursor) {
		t.Fatal("body cursor accepted as directory", err)
	}
	bad := first[:len(first)-2] + "AA"
	if _, err := s.historyCall(h.ctx, "tampered", "history_read", []byte(fmt.Sprintf(`{"cursor":%q}`, bad))); !errors.Is(err, errHistoryCursor) {
		t.Fatal("tampered cursor accepted", err)
	}
	s.storage.discardHistoryResults(s.execution.Turn)
	if _, err := s.historyCall(h.ctx, "revoked", "history_read", []byte(fmt.Sprintf(`{"cursor":%q}`, first))); !errors.Is(err, errHistoryCursor) {
		t.Fatal("revoked cursor rebuilt", err)
	}
}

func TestWorkContinuationSuccessCheckpointReconciliation(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "formal", roomStreamRef(s.storage.id), 1, true)
	rename := h.store.ops.rename
	h.store.ops.rename = func(from, to string) error {
		if filepath.Base(to) == "continuation.json" {
			b, err := os.ReadFile(from)
			if err != nil {
				return err
			}
			var w workContinuation
			if err := json.Unmarshal(b, &w); err != nil {
				return err
			}
			if w.Closure != nil {
				return errors.New("injected closure commit interruption")
			}
		}
		return rename(from, to)
	}
	if err := finishContinuationTest(h, s, "completed"); !errors.Is(err, ErrCommitUnknown) {
		t.Fatal(err)
	}
	var unclosed workContinuation
	if err := readSnapshot(filepath.Join(h.store.dir, "agents", s.storage.id.MembershipID, "continuation.json"), &unclosed, workContinuationBytes); err != nil || unclosed.Closure != nil {
		t.Fatal(unclosed, err)
	}
	// Reopen the actual files, removing the Store's uncertain-commit fence.
	h.reload(t, true)
	p, err := h.store.openPlatformInputStorage(s.storage.id, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.store.LoadAgent(p.id)
	if err != nil || a.Turn.Status != "completed" {
		t.Fatal(a, err)
	}
	if _, err := p.prepareContinuation(h.ctx, inputstream.Execution{Generation: "must-not-run", Turn: a.TurnNumber + 1}, unclosed.WorkID, unclosed.Revision); !errors.Is(err, ErrConflict) {
		t.Fatal("success window admitted a replay", err)
	}
	w, err := p.reconcileContinuation(h.ctx)
	if err != nil || w.Closure == nil || w.Closure.Execution != workExecution(a.Turn) {
		t.Fatal(w, err)
	}
	before := historyTree(t, h.store.dir)
	if _, err := p.reconcileContinuation(h.ctx); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, historyTree(t, h.store.dir)) {
		t.Fatal("closed receipt reconciliation wrote again")
	}
	if _, err := p.prepareContinuation(h.ctx, inputstream.Execution{Generation: "forbidden-replay", Turn: a.TurnNumber + 1}, w.WorkID, w.Revision); !errors.Is(err, ErrConflict) {
		t.Fatal("success admitted another attempt", err)
	}
	if h.list(t).Members[0].ReadThrough != 1 {
		t.Fatal("success replayed or rewound input")
	}
}

// This component receives no previous execution, expected answer or Inbox tool.
func TestWorkContinuationCandidateDoesNotProveDelivery(t *testing.T) {
	request := "请只回复代号 " + rand.Text()[:8]
	h, s := newUnifiedReaderFixture(t, historyRoom(1, request), 10*time.Second)
	s = admitContinuationTest(t, h, s, false)
	page := s.workerPage()
	content, err := page.Read(h.ctx)
	if err != nil || content.More || !strings.Contains(content.Body, request) {
		t.Fatal("missing original request", err)
	}
	if err := page.Confirm(h.ctx, rand.Text(), content.Body); !errors.Is(err, ErrIdentity) {
		t.Fatal("same body with a different call", err)
	}
	w := inspectContinuation(t, s)
	if len(w.Pages) != 1 || w.Pages[0].Evidence != nil || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("candidate was treated as consumed", w)
	}
	cursor, err := s.continuationHistoryCursor(h.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if d := recoveryDirectory(t, s, cursor, "pending"); len(d.Streams) != 0 || d.Next != "" {
		t.Fatal("candidate exposed as received history", d)
	}
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	s = reopenContinuation(t, h, s)
	reopened := inspectContinuation(t, s)
	if reopened.WorkID != w.WorkID || !reflect.DeepEqual(reopened.Pages, w.Pages) || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("failure or reopen changed unconfirmed input", reopened)
	}
	state, err := s.inputState(h.ctx)
	if err != nil || len(state.Attempts) != 1 || state.Attempts[0].ID != w.Pages[0].ID || state.Attempts[0].Phase != "awaiting_confirmation" || state.Attempts[0].Received {
		t.Fatal("lost pending receipt", state, err)
	}
	next := inputstream.Execution{Generation: "blocked", Turn: s.execution.Turn + 1}
	if _, err := s.storage.prepareContinuation(h.ctx, next, reopened.WorkID, reopened.Revision); !errors.Is(err, inputstream.ErrBusy) {
		t.Fatal("unconfirmed page did not block new execution", err)
	}
	if got := inspectContinuation(t, s); got.CurrentExecution != s.execution {
		t.Fatal("blocked admission changed binding", got)
	}
}

func TestWorkContinuationSaveFailurePreventsHandoff(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	rename := h.store.ops.rename
	h.store.ops.rename = func(from, to string) error {
		if filepath.Base(to) == "continuation.json" {
			return errors.New("injected page reference failure")
		}
		return rename(from, to)
	}
	data, _ := json.Marshal(map[string]any{"stream_ref": roomStreamRef(s.storage.id)})
	result, _, release, err := s.readStream(h.ctx, "no-handoff", data)
	if release != nil {
		release()
	}
	if !errors.Is(err, ErrCommitUnknown) || result != nil {
		t.Fatal("failed reference write produced output", result, err)
	}
	state, err := s.storage.repository.State(s.execution)
	if err != nil || len(state.Attempts) != 1 || state.Attempts[0].Phase != "reserved" || state.Attempts[0].ResultDigest != "" {
		t.Fatal("failed reference reached preparation/handoff", state, err)
	}
	var room RoomSnapshot
	if err := readSnapshot(filepath.Join(h.store.dir, "room.json"), &room, maxRoomFileBytes); err != nil || room.Members[0].ReadThrough != 0 {
		t.Fatal("failed reference consumed input", room.Members, err)
	}
}

func TestWorkContinuationPreparedExecutionRejectsOldSuccess(t *testing.T) {
	h, s := unifiedReaderFixture(t, 1)
	s = admitContinuationTest(t, h, s, false)
	readInputStream(t, s, "formal", roomStreamRef(s.storage.id), 1, true)
	if err := finishContinuationTest(h, s, "failed"); err != nil {
		t.Fatal(err)
	}
	w := inspectContinuation(t, s)
	next := inputstream.Execution{Generation: "prepared-only", Turn: s.execution.Turn + 1}
	w, err := s.storage.prepareContinuation(h.ctx, next, w.WorkID, w.Revision)
	if err != nil {
		t.Fatal(err)
	}
	// Fault fixture: retain an older successful checkpoint after the new binding
	// committed, before the next running checkpoint. It cannot close this work.
	a, err := h.store.LoadAgent(s.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	a.Turn.Status, a.Turn.EndKind = "completed", "end_turn"
	if err := s.storage.run(h.ctx, "work_context", func(context.Context) error {
		h.store.mu.Lock()
		defer h.store.mu.Unlock()
		return h.store.save(filepath.Join(h.store.dir, "agents", s.storage.id.MembershipID, "agent.json"), a, maxPrivateFileBytes)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.storage.reconcileContinuation(h.ctx); !errors.Is(err, ErrConflict) {
		t.Fatal("old success closed prepared work", err)
	}
	got := inspectContinuation(t, s)
	if got.Closure != nil || got.CurrentExecution != next || got.Revision != w.Revision {
		t.Fatal(got)
	}
}

// Compare early association with the late Calendar/input association. The W1a
// pre-continuation baseline remains documented in its implementation record.
// Count committed snapshots, rather than temporary files or directory fsyncs.
func TestWorkContinuationBaseline(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		tracked    bool
	}{
		{"room", "room", false}, {"private", "private", false},
		{"tracked-room", "room", true}, {"tracked-private", "private", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, s := unifiedReaderFixture(t, 2)
			ref := roomStreamRef(s.storage.id)
			if tc.kind == "private" {
				ref = receiveHistoryItem(t, s, storedGitLab(s.storage.id, "baseline", "events", "7", "42", "saved baseline"))
				s = nextHistoryTurn(t, h, s)
			}
			if tc.tracked {
				s = admitContinuationTest(t, h, s, false)
			}
			var mu sync.Mutex
			writes := map[string]int{}
			rename := h.store.ops.rename
			h.store.ops.rename = func(from, to string) error {
				err := rename(from, to)
				if err == nil {
					mu.Lock()
					writes[filepath.Base(to)]++
					mu.Unlock()
				}
				return err
			}
			before := s.storage.operations.Load()
			readInputStream(t, s, "baseline-read", ref, 1, true)
			operations := s.storage.operations.Load() - before
			state, err := s.inputState(h.ctx)
			if err != nil || len(state.Attempts) != 1 || state.Attempts[0].Phase != "settled" || !state.Attempts[0].Received {
				t.Fatal(state, err)
			}
			mu.Lock()
			keys := []string{}
			for name := range writes {
				keys = append(keys, name)
			}
			sort.Strings(keys)
			for _, name := range keys {
				t.Logf("snapshot %s: %d", name, writes[name])
			}
			wantOperations, wantWrites, wantContinuation := uint64(23), 8, 0
			if tc.kind == "private" {
				wantOperations, wantWrites = 25, 9
			}
			if tc.tracked {
				wantOperations += 2
				wantWrites++
				wantContinuation = 1
			} else {
				wantOperations += 2
				wantWrites += 3 // root, running association, exact page
				wantContinuation = 2
			}
			total := 0
			for _, n := range writes {
				total += n
			}
			if operations != wantOperations || total != wantWrites || writes["continuation.json"] != wantContinuation {
				t.Fatalf("cost changed: owner=%d writes=%v", operations, writes)
			}
			mu.Unlock()
			t.Logf("formal read owner operations: %d; proof=%s", operations, state.Attempts[0].Proof())
			if len(state.Attempts[0].Entries) != 1 || state.Attempts[0].Execution != (inputstream.Execution{Generation: s.execution.Generation, Turn: s.execution.Turn}) {
				t.Fatal(state)
			}
			mu.Lock()
			clear(writes)
			mu.Unlock()
			before = s.storage.operations.Load()
			if err := finishContinuationTest(h, s, "completed"); err != nil {
				t.Fatal(err)
			}
			operations = s.storage.operations.Load() - before
			mu.Lock()
			wantWrites = 4 // native Seal, terminal checkpoint, evidence, closure
			total = 0
			for _, n := range writes {
				total += n
			}
			if operations != 1 || total != wantWrites {
				t.Fatalf("terminal cost changed: owner=%d writes=%v", operations, writes)
			}
			t.Logf("terminal owner operations: %d; snapshots: %v", operations, writes)
			mu.Unlock()
		})
	}
}

// A short request fits the preview. Otherwise only the current History cursor
// can supply it.
func freshRequestComponent(read func(string) ([]byte, error), send func(string) error) *adapterComponent {
	return &adapterComponent{runPrompt: func(ctx context.Context, blocks []dsh.ContentBlock) (dsh.TurnResult, error) {
		var result dsh.TurnResult
		var w dshWorkContext
		if len(blocks) != 1 || json.Unmarshal([]byte(strings.TrimPrefix(blocks[0].Text, workRecoveryGuide())), &w) != nil ||
			w.NewHuman || w.MaterialCount != 1 || w.Request == "" {
			return result, ErrInvalid
		}
		messages := w.Preview
		if len(messages) == 0 {
			raw, err := read(w.Request)
			if err != nil {
				return result, err
			}
			var page struct {
				Entries []agentRoomMessage
				Next    string `json:"next_cursor"`
			}
			if json.Unmarshal(raw, &page) != nil || page.Next != "" {
				return result, ErrInvalid
			}
			messages = page.Entries
		}
		if len(messages) != 1 || messages[0].Author != humanCaller.Author {
			return result, ErrIdentity
		}
		text := messages[0].Text
		if _, instruction, ok := strings.Cut(text, "\n"); ok {
			text = instruction
		}
		if code, ok := strings.CutPrefix(text, "请只回复代号 "); ok {
			if err := send(code); err != nil {
				return result, err
			}
		} else if text != "请保持静默，不要回复。" {
			return result, ErrRequest
		}
		return dsh.TurnResult{StopReason: "end_turn"}, ctx.Err()
	}}
}

func TestWorkContinuationRecoveryWithoutNativeHistory(t *testing.T) {
	parallelFixtureTest(t)
	for _, mode := range []string{"reply", "silent"} {
		t.Run(mode, func(t *testing.T) {
			other := "请只回复代号 " + rand.Text()[:8]
			state := historyRoom(3, other)
			state.Members[0].ReadThrough = 1
			// Older human request and a more recent unrelated self message.
			state.Messages[2].Author = Author{Kind: "agent", ID: "A"}
			state.Messages[2].AuthorMembershipID = "generation-A"
			code := rand.Text()[:8]
			state.Messages[1].Text = strings.Repeat("参考材料。", 300) + "\n请只回复代号 " + code
			if mode == "silent" {
				state.Messages[1].Text = "请保持静默，不要回复。"
			}
			h, s := newUnifiedReaderFixture(t, state, 10*time.Second)
			s = admitContinuationTest(t, h, s, false)
			id, work := s.storage.id, s.inputWorkID()
			old, err := s.continuationHistoryCursor(h.ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			page := s.workerPage()
			content, err := page.Read(h.ctx)
			var delivered struct{ Entries []inputRoomBody }
			if err != nil || content.More || json.Unmarshal([]byte(content.Body), &delivered) != nil ||
				len(delivered.Entries) != 1 || delivered.Entries[0].Text != state.Messages[1].Text {
				t.Fatal("wrong formal page", err)
			}
			if err := page.Confirm(h.ctx, page.Call, content.Body); err != nil {
				t.Fatal(err)
			}
			input, err := s.inputState(h.ctx)
			if err != nil || len(input.Attempts) != 1 || !input.Attempts[0].Received {
				t.Fatal("missing receipt", err)
			}
			attempt := input.Attempts[0]
			if err := finishContinuationTest(h, s, "interrupted"); err != nil {
				t.Fatal(err)
			}
			s = reopenContinuation(t, h, s)
			w := inspectContinuation(t, s)
			if w.WorkID != work || w.Closure != nil || len(w.Pages) != 1 || w.Pages[0].ID != attempt.ID ||
				w.Pages[0].Evidence == nil || !w.Pages[0].Evidence.Received || w.Pages[0].Evidence.Proof != attempt.Proof() ||
				w.Pages[0].Evidence.ResultDigest != attempt.ResultDigest || !reflect.DeepEqual(w.Pages[0].Locations, []inputstream.Location{{Partition: roomPartitionRef(h.id), Seq: 2}}) {
				t.Fatal("reopen lost delivery evidence", w)
			}
			// Hold backend availability constant and advance past backoff.
			// Only the open Work should make this idle member ready.
			ready := func() bool {
				t.Helper()
				a, err := h.store.LoadAgent(id)
				if err != nil {
					t.Fatal(err)
				}
				m := s.service.newMember(id, state.Members[0].Runner, &a).(*MemberAgent)
				status, err := m.Inputs(h.ctx)
				if err != nil || status.Pending != 0 || h.list(t).Members[0].UnreadCount != 0 {
					t.Fatal("unexpected pending input", status, err)
				}
				m.enabled, m.ResumeContinuation = true, true
				m.state, m.inputStatus, m.currentGeneration = a, &status, s.execution.Generation
				m.now = func() time.Time { return w.NextAt.Add(time.Minute) }
				return m.workReady()
			}
			member := h.list(t).Members[0]
			if member.ReadThrough != 3 || !ready() {
				t.Fatal("open work did not wake the member", member)
			}
			if err := s.service.checkSessionRecovery(id); err != nil {
				t.Fatal(err)
			}
			s.validate = func(ctx context.Context) error { return ctx.Err() }
			s = admitContinuationTest(t, h, s, true)
			current, err := s.continuationContext(h.ctx, true)
			if err != nil || current == nil || current.Directory == old || s.inputWorkID() != work ||
				(len(current.Preview) == 0) != (mode == "reply") {
				t.Fatal("wrong fresh context", err)
			}
			if _, err := s.historyCall(h.ctx, "stale", "history_list", mustJSON(t, map[string]string{"cursor": old})); !errors.Is(err, errHistoryCursor) {
				t.Fatal("old cursor survived restart", err)
			}
			prompt, err := current.appendTo(nil)
			if err != nil || strings.Contains(prompt[0].Text, other) {
				t.Fatal("unrelated history in prompt", err)
			}
			c := freshRequestComponent(func(cursor string) ([]byte, error) {
				return s.historyCall(h.ctx, "read", "history_read", mustJSON(t, historyReadRequest{Cursor: cursor}))
			}, func(text string) error {
				if err := s.check(h.ctx); err != nil {
					return err
				}
				_, err := s.service.postMessage(h.ctx, PostMessage{RoomIdentity: h.id, Caller: agentCallerIdentity(id), ClientMessageID: rand.Text(), Text: text})
				return err
			})
			result, err := c.RunPrompt(h.ctx, prompt)
			if err != nil || result.StopReason != "end_turn" {
				t.Fatal(result, err)
			}
			if now, err := s.inputState(h.ctx); err != nil || len(now.Attempts) != 0 || h.list(t).Members[0].ReadThrough != member.ReadThrough {
				t.Fatal("fresh execution consumed again", err)
			}
			if err := finishContinuationTest(h, s, "completed"); err != nil {
				t.Fatal(err)
			}
			s = reopenContinuation(t, h, s)
			closed := inspectContinuation(t, s)
			if closed.WorkID != work || closed.Closure == nil || closed.Closure.Execution != s.execution || h.store.continuationStatus(id) != nil || ready() {
				t.Fatal("closed work still eligible", closed)
			}
			room, err := h.store.LoadRoom()
			if err != nil || mode == "silent" && room.LatestSeq != 3 || mode == "reply" && (room.LatestSeq != 4 || room.Messages[3].Text != code || room.Messages[3].AuthorMembershipID != id.MembershipID) {
				t.Fatal("unexpected publication", room.LatestSeq, err)
			}
		})
	}
}
