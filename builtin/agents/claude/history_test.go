package claude

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
)

func TestNativeEvidence(t *testing.T) {
	s := session{checkpoint: checkpoint{Thread: "thread", Workspace: "dir", Pages: []page{{UUID: "p1", Call: "first", Body: digest("one")}, {UUID: "p2", Call: "last", Body: digest("two")}}}}
	line := func(id, parent, role, content string) string {
		r := record{Type: role, SessionID: s.Thread, Cwd: s.Workspace, Version: Version, UUID: id, ParentUUID: parent}
		r.Message.Role, r.Message.Model, r.Message.Content = role, Model, json.RawMessage(content)
		data, _ := json.Marshal(r)
		return string(data) + "\n"
	}
	data := line("p1", "", "user", `"one"`) + line("p2", "p1", "user", `"two"`)
	rows, err := s.parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if bodies, err := s.proof(rows); err != nil || strings.Join(bodies, " ") != "one two" {
		t.Fatal(bodies, err)
	}
	for _, bad := range []string{strings.Replace(data, "thread", "other", 1), strings.Replace(data, "p1", "wrong", 1), strings.Replace(data, "one", "on", 1), strings.Replace(data, "p2", "p1", 1), line("p2", "", "user", `"two"`) + line("p1", "p2", "user", `"one"`)} {
		rows, err := s.parse([]byte(bad))
		if err == nil {
			_, err = s.proof(rows)
		}
		if err == nil {
			t.Fatal("accepted invalid native evidence")
		}
	}
	t.Run("inbox", func(t *testing.T) {
		const use = `[{"type":"tool_use","name":"mcp__teamx__inbox_read","id":"native","input":{"stream_ref":"room"}}]`
		const result = `[{"type":"tool_result","tool_use_id":"native","content":[{"type":"text","text":"body"}]}]`
		receiver := session{home: t.TempDir(), checkpoint: checkpoint{Thread: s.Thread, Workspace: s.Workspace}}
		calls := 0
		input := &agent.RoomPage{Call: "page", Inbox: &agent.RoomInbox{Call: func(context.Context, string, string) (agent.PageContent, error) {
			calls++
			return agent.PageContent{Body: "body"}, nil
		}}}
		// MCP dispatch serializes a batch. Reject a speculative second
		// read locally without cancelling persistence of the first result.
		cli := receiver.inboxReceiver(input, "dir")
		if body, err := cli.Call(t.Context(), "native", "inbox_read", `{"stream_ref":"room"}`); err != nil || body != "body" {
			t.Fatal(body, err)
		}
		if body, err := cli.Call(t.Context(), "extra", "inbox_read", `{"stream_ref":"other"}`); err == nil || errors.Is(err, membertools.ErrChannel) || body != "" || calls != 1 {
			t.Fatal("extra read cancelled or replaced pending page", body, err, calls)
		}
		proof := func(log string) bool {
			rows, err := receiver.parse([]byte(log))
			if err != nil {
				return false
			}
			_, err = receiver.proof(rows)
			return err == nil
		}
		head := line("dir", "", "user", `"directory"`) + line("call", "dir", "assistant", use)
		log := head + line("out", "call", "user", result)
		request := `{"model":"` + Model + `","messages":[{"role":"assistant","content":` + use + `},{"role":"user","content":` + result + `}]}`
		if !receiver.validRequest([]byte(request), []string{"body"}) || proof(head) {
			t.Fatal("a complete gateway request cannot replace a missing native result")
		}
		if receiver.validRequest([]byte(strings.Replace(request, "body", "bod", 1)), []string{"body"}) {
			t.Fatal("accepted a truncated resumed request")
		}
		// One assistant message, one result per native parent. The
		// first is the bound read and the sibling is a local rejection.
		sibling := strings.Replace(use, "native", "extra", 1)
		batch := head + line("second", "call", "assistant", sibling)
		batch = strings.ReplaceAll(batch, `"ID":""`, `"ID":"batch"`)
		answers := line("out", "call", "user", result) + line("deny", "second", "user", `[{"type":"tool_result","tool_use_id":"extra","content":"`+extraRead+`","is_error":true}]`)
		if !proof(batch+answers) || proof(batch+line("out", "call", "user", result)) || proof(batch+strings.Replace(answers, "extra", "other", 1)) || proof(batch+strings.Replace(answers, "true", "false", 1)) {
			t.Fatal("invalid parallel read association")
		}
		if !proof(log) {
			t.Fatal("missing tool result")
		}
		for _, bad := range []string{
			log + line("again", "out", "user", result),
			head + line("out", "call", "user", `"body"`),
			strings.Replace(log, "body", "bod", 1),
			strings.Replace(log, "native", "wrong", 1),
			strings.Replace(log, "room", "wrong", 1),
			strings.Replace(log, "inbox_read", "history_read", 1),
			strings.Replace(log, `"content":[{"type":"text"`, `"is_error":true,"content":[{"type":"text"`, 1),
		} {
			if proof(bad) {
				t.Fatal("accepted unrelated or incomplete Inbox evidence")
			}
		}
	})
	const call = `[{"type":"tool_use","name":"mcp__teamx__send","id":"native","input":{"text":"hello"}}]`
	t.Run("parallel history", func(t *testing.T) {
		calls := line("list", "p2", "assistant", `[{"type":"tool_use","name":"mcp__teamx__history_list","id":"one"}]`) +
			line("read", "list", "assistant", `[{"type":"tool_use","name":"mcp__teamx__history_read","id":"two"}]`)
		calls = data + strings.ReplaceAll(calls, `"ID":""`, `"ID":"batch"`)
		first := line("a", "list", "user", `[{"type":"tool_result","tool_use_id":"one","content":"directory"}]`)
		second := line("b", "read", "user", `[{"type":"tool_result","tool_use_id":"two","content":"entry"}]`)
		log := calls + first + second
		if _, err := s.parse([]byte(log)); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []string{calls + first, strings.Replace(log, "history_read", "send", 1),
			strings.Replace(log, "batch", "foreign", 1), strings.ReplaceAll(log, `"two"`, `"one"`),
			calls + first + strings.Replace(second, "two", "one", 1), calls + first + strings.Replace(second, "read", "list", 1)} {
			if _, err := s.parse([]byte(invalid)); err == nil {
				t.Error("accepted mismatched history batch")
			}
		}
	})
	t.Run("interrupted send", func(t *testing.T) {
		resume := session{checkpoint: s.checkpoint}
		resume.Pages = append(resume.Pages, page{UUID: "resume", Call: "projection", Body: digest("remaining"), ResumeFrom: "send"})
		head := data + line("work", "p2", "user", `"start"`) +
			strings.Replace(line("send", "work", "assistant", call), `"ID":""`, `"ID":"message"`, 1)
		marker := strings.Replace(line("marker", "work", "assistant", `[{"type":"text","text":"No response requested."}]`), Model, "<synthetic>", 1)
		projection := line("resume", "marker", "user", `"remaining"`)
		log := head + marker + projection
		rows, err := resume.parse([]byte(log))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resume.proof(rows); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []string{head + marker, head + strings.Replace(marker, "work", "p2", 1) + projection,
			strings.Replace(log, "resume", "foreign", 1), strings.Replace(log, "No response requested.", "OK", 1),
			strings.Replace(log, "__send", "__inbox_read", 1), strings.ReplaceAll(log, `"UUID":"send"`, `"UUID":"other"`)} {
			if _, err := resume.parse([]byte(invalid)); err == nil {
				t.Error("accepted unrelated branch")
			}
		}
		if _, err := s.parse([]byte(log)); err == nil {
			t.Error("accepted an unbound recovery projection")
		}
	})
	data += line("work", "p2", "user", `"start"`) + line("a", "work", "assistant", call)
	rows, err = s.parse([]byte(data))
	args := []byte(`{"text":"hello"}`)
	if id, e := pendingCall(rows, "work", "send", args); err != nil || e != nil || id != "native" {
		t.Fatal(id, e, err)
	}
	if _, err = pendingCall(rows, "work", "send", []byte("{}")); err == nil {
		t.Fatal("wrong arguments")
	}
	for _, tail := range []string{
		line("b", "a", "assistant", call),
		line("b", "a", "assistant", strings.Replace(call, "native", "other", 1)),
		line("b", "a", "user", `[{"type":"tool_result","tool_use_id":"native"}]`),
	} {
		rows, err = s.parse([]byte(data + tail))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pendingCall(rows, "work", "send", args); err == nil {
			t.Fatal("ambiguous or completed call")
		}
	}
}

func TestMissingHistoryBeforeRelease(t *testing.T) {
	s := session{home: t.TempDir(), checkpoint: checkpoint{Thread: uuid(), Version: Version, Model: Model, History: digest("native"), Pages: []page{{UUID: uuid(), Call: "first", Body: digest("one")}}}}
	dir := filepath.Join(s.home, "config", "projects", "workspace")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	load := func() error {
		t.Helper()
		if err := s.save(); err != nil {
			t.Fatal(err)
		}
		return (&session{home: s.home}).load()
	}
	var missing *MissingHistory
	if !errors.As(load(), &missing) || missing.Call != "first" || missing.Body != digest("one") {
		t.Fatal("missing exact original page")
	}
	s.Released = true
	if !errors.Is(load(), errProof) {
		t.Fatal("released work cannot be transferred")
	}
	if err := s.loadCheckpoint(true); err != errHistoryMissing {
		t.Fatal("missing released thread", err)
	}
	if err := os.WriteFile(filepath.Join(dir, s.Thread+".jsonl"), []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(load(), errProof) || s.loadCheckpoint(true) != errProof {
		t.Fatal("corrupt released thread")
	}
	s.Released = false
	if !errors.Is(load(), errProof) {
		t.Fatal("corruption is not an absent thread")
	}
}

func TestGatewayRequiresCompleteInputAndCurrentGrant(t *testing.T) {
	revoked := errors.New("revoked")
	s := session{Factory: Factory{Tools: membertools.RoomTextV1(), Authorize: func(context.Context) error { return revoked }}}
	data := `{"model":"` + Model + `","tools":[{"name":"mcp__teamx__send"},{"name":"mcp__teamx__history_list"},{"name":"mcp__teamx__history_read"}],"messages":[{"role":"user","content":"one"},{"role":"user","content":[{"type":"text","text":"two"}]}]}`
	for _, body := range []string{data, strings.Replace(data, "two", "tw", 1), strings.Replace(data, "history_read", "shell", 1), strings.Replace(data, Model, "other", 1), strings.Replace(data, "user", "assistant", 1)} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(body))
		err := s.forward(t.Context(), httptest.NewRecorder(), req, []string{"one", "two"})
		if body == data && err != revoked || body != data && err != errProof {
			t.Fatal(err)
		}
	}
}
