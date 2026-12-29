package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/klauspost/compress/zstd"
	"github.com/mark3labs/mcp-go/mcp"
)

func pendingPrivateReceipt(t *testing.T) (*roomHarness, *inputSession, inputstream.ReadAttempt, string) {
	t.Helper()
	h, s := unifiedReaderFixture(t, 0)
	id := s.storage.id
	ref := receiveHistoryItem(t, s, storedGitLab(id, "receipt", "events", "7", "42", "saved result"))
	s.execution.Generation = initialSessionGeneration(adapterOptions(h.store, id))
	s = admitContinuationTest(t, h, nextHistoryTurn(t, h, s), false)
	args, _ := json.Marshal(inputstream.StreamReadRequest{Stream: ref})
	result, _, release, err := s.readStream(h.ctx, "bridge-call", args)
	if err != nil {
		t.Fatal(err)
	}
	release()
	text := result.Content[0].(mcp.TextContent).Text
	state, err := s.inputState(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return h, s, state.Attempts[0], text
}

func failReceiptTurn(t *testing.T, h *roomHarness, id MemberIdentity, failure string) AgentSnapshot {
	t.Helper()
	agent, err := h.store.LoadAgent(id)
	if err != nil {
		t.Fatal(err)
	}
	agent.Turn.Status, agent.Turn.StopIntent = "failed", stopIntentNone
	agent.Turn.Error = failure
	if err := h.store.SaveAgent(agent); err != nil {
		t.Fatal(err)
	}
	if err := h.store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: id, Enabled: true, Used: agent.TurnNumber}); err != nil {
		t.Fatal(err)
	}
	return agent
}

func TestInputReceiptRecoveryFromSettledHistory(t *testing.T) {
	h, s, page, text := pendingPrivateReceipt(t)
	id := s.storage.id
	args, _ := json.Marshal(inputstream.StreamReadRequest{Stream: page.Stream})
	agent := failReceiptTurn(t, h, id, fmt.Sprintf("input read failed (stage=result, page=%s, reason=canceled)\ninput result receipt confirmation failed: context canceled", page.ID))
	if !(dshBackend{}).recoverableHistory(agent) {
		t.Fatal("original cancellation cannot reach receipt reconciliation")
	}
	dir := filepath.Join(h.store.dir, "agents", id.MembershipID)
	generation := filepath.Join(dir, s.execution.Generation)
	history := filepath.Join(generation, "home", "sessions", "workspace", "original", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(history), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(generation, "backend.json"), []byte(`{"version":1,"workspace":"workspace","sessionId":"original","configSHA256":"digest"}`))
	toolName := "mcp__teamx__inbox_read"
	arguments, output := string(args), text
	saveDiagnostic := func(call, failure string, turn uint64) {
		t.Helper()
		tool := dsh.ToolUpdate{ID: call, Status: "completed", Title: toolName, Input: arguments, Output: output}
		if err := saveDSHDiagnostic(filepath.Join(dir, "dsh-turn.json"), backendDiagnostic{TurnNumber: turn, Result: dsh.TurnResult{Tools: []dsh.ToolUpdate{tool}}, Error: failure}); err != nil {
			t.Fatal(err)
		}
	}
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	saveHistory := func(turn uint64) {
		policy, _ := json.Marshal(policyContext{MemberIdentity: id, CurrentTurn: turn})
		data := fmt.Sprintf(`{"type":"session","id":"original","cwd":"workspace","version":4}
{"seq":0,"type":"turn/start","data":{"turn":1}}
{"seq":1,"type":"user/message","data":{"role":"user","content":[{"type":"text","text":%q}]}}
{"seq":2,"type":"tool/call","data":{"turn":1,"step":1,"callId":"tool-call","name":%q,"arguments":%q}}
{"seq":3,"type":"tool/result","data":{"turn":1,"step":1,"message":{"role":"tool","toolCallId":"tool-call","isError":false,"content":[{"type":"text","text":%q}]}}}
{"seq":4,"type":"turn/end","data":{"turn":1}}
`, "Member policy context (JSON):\n"+string(policy)+"\n", toolName, arguments, output)
		write(history, encoder.EncodeAll([]byte(data), nil))
	}
	blocked := func() {
		t.Helper()
		err := s.service.checkSessionRecovery(id)
		if !errors.Is(err, inputstream.ErrBusy) {
			t.Fatalf("unverified page admitted: %v", err)
		}
		if n := executionNotice(MemberStatus{Status: "work_blocked", Error: err.Error()}, nil); n == nil || n.Code != "input_delivery_unconfirmed" {
			t.Fatal(n)
		}
		if pending, err := s.storage.repository.PendingLocations(nil); err != nil || len(pending) != 1 {
			t.Fatal("unverified page consumed", err)
		}
	}
	saveHistory(agent.TurnNumber)
	saveDiagnostic("tool-call", agent.Turn.Error, agent.TurnNumber)
	blocked()
	write(filepath.Join(generation, "settled.json"), []byte(`{"version":1}`))
	if err := os.Remove(filepath.Join(dir, "dsh-turn.json")); err != nil {
		t.Fatal(err)
	}
	blocked() // No diagnostic.
	saveDiagnostic("tool-call", fmt.Sprintf("input read failed (stage=result, page=%s, reason=canceled)", page.ID+"x"), agent.TurnNumber)
	blocked()
	saveDiagnostic("tool-call", agent.Turn.Error, agent.TurnNumber-1)
	blocked()
	saveDiagnostic("tool-call", agent.Turn.Error, agent.TurnNumber)
	saveHistory(agent.TurnNumber - 1)
	blocked()
	// Even matching history and diagnostics must describe this exact MCP page.
	mismatch := func() {
		t.Helper()
		saveHistory(agent.TurnNumber)
		saveDiagnostic("tool-call", agent.Turn.Error, agent.TurnNumber)
		blocked()
	}
	output = "{}"
	mismatch()
	output = text
	arguments = fmt.Sprintf(`{"stream_ref":%q,"limit":2}`, page.Stream)
	mismatch()
	arguments = string(args)
	toolName = "bash"
	mismatch()
	toolName = "mcp__teamx__inbox_read"
	saveHistory(agent.TurnNumber)
	// Identical arguments and output from another native call cannot
	// corroborate the result in the settled Session.
	saveDiagnostic("other-call", agent.Turn.Error, agent.TurnNumber)
	blocked()
	output = "  " + text // Original JSON digest ignores insignificant whitespace.
	saveHistory(agent.TurnNumber)
	saveDiagnostic("tool-call", agent.Turn.Error, 0) // Legacy diagnostic without a turn number.
	for range 2 {
		if err := s.service.checkSessionRecovery(id); err != nil {
			t.Fatal(err)
		}
	}
	state, err := s.inputState(h.ctx)
	if err != nil || !state.Attempts[0].Received || state.Attempts[0].Phase != "settled" {
		t.Fatal("missing receipt", err)
	}
	member := MemberAgent{Options: SessionOptions{MemberIdentity: id}, Store: h.store, state: agent, now: time.Now, enabled: true, turnLimit: 10,
		currentGeneration: "new", rotationRecord: &rotationRecord{Phase: "completed", From: s.execution.Generation, To: "new"}}
	if status := member.status(); status.Status != "recovering" || status.Error != "" || status.Notice == nil || status.Notice.Code != "session_recovering" {
		t.Fatal("old failure surfaced during recovery", status)
	}
	next := admitContinuationTest(t, h, s, true)
	if next.inputWorkID() != agent.Turn.WorkID || inspectContinuation(t, next).Pages[0].Evidence == nil {
		t.Fatal("original work lost its evidence")
	}
}

func TestInputReceiptRecoveryScope(t *testing.T) {
	e := inputstream.Execution{Generation: initialSessionGeneration(SessionOptions{StatePath: "session.json"}), Turn: 1}
	q := inputstream.ReadRequest{ID: "call", Stream: "stream", Turn: e.Turn}
	state := inputstream.CoordinatorState{Execution: e, Calls: map[string]inputstream.CallBinding{q.ID: {Request: q, Stream: q.Stream}}}
	state.Attempts = []inputstream.ReadAttempt{{
		Execution: e, Request: q, Stream: q.Stream, ID: inputstream.Ref("page_", state.Owner, e, q.ID),
		Phase: "awaiting_confirmation", ReceiptRequired: true, Entries: []inputstream.Location{{Partition: "private", Seq: 1}},
	}}
	if _, ok := pendingPrivateCall(state); !ok {
		t.Fatal("private call not recognized")
	}
	for _, kind := range []string{"room", "shared"} {
		state.Attempts[0].Kind = kind
		if _, ok := pendingPrivateCall(state); ok {
			t.Fatal("accepted", kind)
		}
	}
	state.Attempts[0].Kind = ""
	state.Calls["replay"] = state.Calls[q.ID]
	if _, ok := pendingPrivateCall(state); ok {
		t.Fatal("ambiguous replay admitted")
	}
	if _, ok := savedTextDigest([]byte(`{"body":{"entries":[]},"image_data":[{"Data":"image"}]}`)); ok {
		t.Fatal("image reduced to text")
	}
}

type receiptCheckFactory struct {
	agent.Factory
	check func(agent.FailedTurn, agent.InputReceiptCheck) bool
}

func (receiptCheckFactory) CheckReset(string) error { return nil }
func (f receiptCheckFactory) CheckInputReceipt(turn agent.FailedTurn, page agent.InputReceiptCheck, _ func() (agent.ToolDiagnostic, bool)) bool {
	return f.check(turn, page)
}

func TestInputReceiptRecoveryRechecksAdmission(t *testing.T) {
	h, s, page, text := pendingPrivateReceipt(t)
	id := s.storage.id
	failed := failReceiptTurn(t, h, id, "unverified receipt")
	control, err := h.store.loadScheduling(id)
	if err != nil {
		t.Fatal(err)
	}
	work := inspectContinuation(t, s)
	wantTurn := agent.FailedTurn{MemberIdentity: id, StateDir: filepath.Join(h.store.dir, "agents", id.MembershipID, s.execution.Generation), Turn: s.execution.Turn, Failure: failed.Turn.Error}
	digest, err := inputBodyDigest([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	wantPage := agent.InputReceiptCheck{Page: page.ID, Stream: page.Stream, Limit: page.Request.Limit, BodySHA256: digest}
	original := defaultBackendFactory
	defer func() { defaultBackendFactory = original }()
	blocked := func(reason error) {
		t.Helper()
		if err := s.service.checkSessionRecovery(id); !errors.Is(err, reason) {
			t.Fatalf("expected %v, got %v", reason, err)
		}
		if pending, err := s.storage.repository.PendingLocations(nil); err != nil || len(pending) != 1 {
			t.Fatal("consumed pending input", err)
		}
	}
	// Even a matching model rejection cannot substitute for a receipt.
	defaultBackendFactory = modelCheckFactory{original, wantTurn}
	blocked(inputstream.ErrBusy)
	var duringCheck func() error
	checks := 0
	defaultBackendFactory = receiptCheckFactory{original, func(turn agent.FailedTurn, call agent.InputReceiptCheck) bool {
		checks++
		if turn != wantTurn || call != wantPage {
			t.Error("wrong saved execution or input", turn, call)
			return false
		}
		if duringCheck != nil {
			if err := duringCheck(); err != nil {
				t.Error(err)
				return false
			}
		}
		return true
	}}
	// Mutations here must be possible outside the Store lock and observed
	// before the same input owner commits the original Call.
	duringCheck = func() error {
		stopped := control
		stopped.UserStop = &userStop{WorkID: work.WorkID, ExpectedRevision: work.Revision, ExecutionID: control.Used, Turn: failed.TurnNumber, Generation: s.execution.Generation, Actor: Author{Kind: "human", ID: "operator"}, CreatedAt: time.Now()}
		return h.store.saveScheduling(stopped)
	}
	blocked(inputstream.ErrBusy)
	if err := h.store.saveScheduling(control); err != nil {
		t.Fatal(err)
	}
	duringCheck = func() error {
		h.store.mu.Lock()
		defer h.store.mu.Unlock()
		return s.storage.saveContinuationLocked(work)
	}
	blocked(ErrConflict)
	revoked := false
	s.service.authorizeReceipt = func(member MemberIdentity, entries []InboxEntry) (func(), error) {
		if member != id || len(entries) != 1 || entries[0].Item.DeliveryID != "receipt" {
			t.Error("wrong authorization target")
		}
		if revoked {
			return nil, ErrIdentity
		}
		return func() {}, nil
	}
	duringCheck = func() error { revoked = true; return nil }
	blocked(ErrIdentity)
	duringCheck, revoked = nil, false
	for range 2 {
		if err := s.service.checkSessionRecovery(id); err != nil {
			t.Fatal(err)
		}
	}
	state, err := s.inputState(h.ctx)
	if err != nil || checks != 4 || !state.Attempts[0].Received || state.Attempts[0].ID != page.ID || len(state.Calls) != 1 {
		t.Fatal("receipt not settled exactly once", checks, err)
	}
}
