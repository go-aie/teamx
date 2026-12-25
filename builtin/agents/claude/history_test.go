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

	"github.com/go-aie/teamx/internal/membertools"
)

func TestNativeEvidence(t *testing.T) {
	s := session{checkpoint: checkpoint{Thread: "thread", Workspace: "dir", Pages: []page{{"p1", "first", digest("one")}, {"p2", "last", digest("two")}}}}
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
	const call = `[{"type":"tool_use","name":"mcp__teamx__send","id":"native","input":{"text":"hello"}}]`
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
	s := session{home: t.TempDir(), checkpoint: checkpoint{Thread: uuid(), Version: Version, Model: Model, History: digest("native"), Pages: []page{{uuid(), "first", digest("one")}}}}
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
	s.Released = false
	if err := os.WriteFile(filepath.Join(dir, s.Thread+".jsonl"), []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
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
