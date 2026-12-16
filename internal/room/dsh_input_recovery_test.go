package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/klauspost/compress/zstd"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestInputReceiptRecoveryFromSettledHistory(t *testing.T) {
	h, s := unifiedReaderFixture(t, 0)
	id := s.storage.id
	ref := receiveHistoryItem(t, s, storedGitLab(id, "receipt", "events", "7", "42", "saved result"))
	s.execution.Generation = "session.json.dsh"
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
	page := state.Attempts[0]
	agent, err := h.store.LoadAgent(id)
	if err != nil {
		t.Fatal(err)
	}
	agent.Turn.Status, agent.Turn.StopIntent = "failed", stopIntentNone
	agent.Turn.Error = fmt.Sprintf("input read failed (stage=result, page=%s, reason=canceled)\ninput result receipt confirmation failed: context canceled", page.ID)
	if err := h.store.SaveAgent(agent); err != nil {
		t.Fatal(err)
	}
	if err := h.store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: id, Enabled: true, Used: agent.TurnNumber}); err != nil {
		t.Fatal(err)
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
	tool := dsh.ToolUpdate{ID: "tool-call", Status: "completed", Title: "mcp__teamx__inbox_read", Input: string(args), Output: text}
	if err := saveDSHDiagnostic(filepath.Join(dir, "dsh-turn.json"), backendDiagnostic{Result: dsh.TurnResult{Tools: []dsh.ToolUpdate{tool}}, Error: agent.Turn.Error}); err != nil {
		t.Fatal(err)
	}
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	saveHistory := func(turn uint64, output string) {
		policy, _ := json.Marshal(policyContext{MemberIdentity: id, CurrentTurn: turn})
		data := fmt.Sprintf(`{"type":"session","id":"original","cwd":"workspace","version":4}
{"seq":0,"type":"turn/start","data":{"turn":1}}
{"seq":1,"type":"user/message","data":{"role":"user","content":[{"type":"text","text":%q}]}}
{"seq":2,"type":"tool/call","data":{"turn":1,"step":1,"callId":"tool-call","name":"mcp__teamx__inbox_read","arguments":%q}}
{"seq":3,"type":"tool/result","data":{"turn":1,"step":1,"message":{"role":"tool","toolCallId":"tool-call","isError":false,"content":[{"type":"text","text":%q}]}}}
{"seq":4,"type":"turn/end","data":{"turn":1}}
`, "Member policy context (JSON):\n"+string(policy)+"\n", string(args), output)
		write(history, encoder.EncodeAll([]byte(data), nil))
	}
	blocked := func() {
		t.Helper()
		err := s.service.checkSessionRecovery(id)
		if !errors.Is(err, inputstream.ErrBusy) {
			t.Fatalf("unverified page admitted: %v", err)
		}
		if n := executionNotice(MemberStatus{Status: "work_blocked", Error: err.Error()}); n == nil || n.Code != "input_delivery_unconfirmed" {
			t.Fatal(n)
		}
		if pending, err := s.storage.repository.PendingLocations(nil); err != nil || len(pending) != 1 {
			t.Fatal("unverified page consumed", err)
		}
	}
	saveHistory(agent.TurnNumber, text)
	blocked()
	write(filepath.Join(generation, "settled.json"), []byte(`{"version":1}`))
	saveHistory(agent.TurnNumber-1, text)
	blocked()
	saveHistory(agent.TurnNumber, "{}")
	blocked()
	saveHistory(agent.TurnNumber, text)
	for range 2 {
		if err := s.service.checkSessionRecovery(id); err != nil {
			t.Fatal(err)
		}
	}
	state, err = s.inputState(h.ctx)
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
