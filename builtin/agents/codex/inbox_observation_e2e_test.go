//go:build e2e && (darwin || linux)

package codex

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/persistence"
)

// Probe the selected CLI's actual model requests with a local Responses endpoint.
// No account, external model or business tool. In particular, a positive test
// for the long read reproduces a counterexample, not a successful delivery.
func TestCodexInboxObservation(t *testing.T) {
	binary, id := inboxProbeBinary(t)
	for _, mode := range []string{
		"short", "plain", "long", "multi", "long-small", "long-large", "long-compact", "multi-large", "inject",
		"before", "cancel", "turn-end", "nested", "adapter-short-write", "inject-cancel",
	} {
		t.Run(mode, func(t *testing.T) {
			observeInboxRequest(t, binary, id.Version, mode)
		})
	}
}

func inboxProbeBinary(t *testing.T) (string, runtimeID) {
	t.Helper()
	binary := os.Getenv("TEAMX_D2B_CODEX")
	if binary == "" {
		t.Skip("requires TEAMX_D2B_CODEX")
	}
	binary, err := filepath.EvalSymlinks(binary)
	if err != nil {
		t.Fatal(err)
	}
	id, err := inspect(t.Context(), binary)
	if err != nil {
		t.Fatal(err)
	}
	// Probe candidate CLIs before admitting them to the member protocol.
	t.Log("Codex", id.Version)
	return binary, id
}

type inboxProbeRequest struct {
	Model string
	Input []struct {
		Type, Role string
		Call       string `json:"call_id"`
		Output     json.RawMessage
		Content    []struct{ Text string }
	}
}

func (req inboxProbeRequest) page(call string, inject, nested bool) string {
	var actual string
	for _, item := range req.Input {
		if inject && actual == "" && item.Role == "user" && len(item.Content) == 1 && strings.HasPrefix(item.Content[0].Text, "{") {
			actual = item.Content[0].Text
		}
		if nested && item.Type == "custom_tool_call_output" && item.Call == call {
			actual = string(item.Output)
		}
		if item.Type == "function_call_output" && item.Call == call {
			if json.Unmarshal(item.Output, &actual) != nil {
				var parts []struct{ Text string }
				if json.Unmarshal(item.Output, &parts) == nil && len(parts) == 1 {
					actual = parts[0].Text
				}
			}
		}
	}
	return actual
}

func checkMiddleOmission(t *testing.T, actual, body, marker string, half int) {
	t.Helper()
	if len(actual) < 2*half || len(actual) >= len(body) || strings.Contains(actual, marker) ||
		!strings.HasPrefix(actual, body[:half]) || !strings.HasSuffix(actual, body[len(body)-half:]) {
		t.Fatal("did not reproduce the middle omission")
	}
	gap := actual[half : len(actual)-half]
	if !strings.HasSuffix(gap, " tokens truncated…") {
		t.Fatal("missing Codex truncation notice")
	}
	t.Logf("kept_each_end=%d gap=%q", half, gap)
}

func observeInboxRequest(t *testing.T, binary, version, mode string) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	inject := mode == "inject" || mode == "inject-cancel"
	const marker = "WITHDRAW_NO_REPLY"
	texts := []string{marker}
	switch mode {
	case "plain", "long", "long-small", "long-large", "long-compact":
		// Equal source bytes. Only the escaped version crosses the
		// observed default tool output budget.
		padding := strings.Repeat("<>", 3000)
		if mode == "plain" {
			padding = strings.Repeat("x", len(padding))
		}
		texts[0] = padding + marker + padding
	case "multi", "multi-large", "inject":
		// Same complete five-message page in both delivery modes.
		padding := strings.Repeat("x", 14000)
		texts = []string{padding, padding, marker, padding, padding}
	}
	var entries []object
	for i, text := range texts {
		entries = append(entries, object{
			"author": object{"id": "user", "kind": "human"}, "created_at": "2026-12-26T02:28:34.704577Z",
			"seq": i + 2, "text": text,
		})
	}
	var encoded strings.Builder
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(mode != "long-compact")
	if err := encoder.Encode(object{"context": "当前 Room", "entries": entries, "remaining_entries": 0}); err != nil {
		t.Fatal(err)
	}
	body := strings.TrimSuffix(encoded.String(), "\n")
	call := "call_" + rand.Text()
	var mu sync.Mutex
	var requests []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			w.WriteHeader(http.StatusUpgradeRequired)
			return
		}
		var req inboxProbeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if req.Model != Model {
			t.Error("unexpected model", req.Model)
		}
		actual := req.page(call, inject, mode == "nested")
		mu.Lock()
		defer mu.Unlock()
		requests = append(requests, actual)
		respondInboxProbe(w, req.Model, call, !inject && len(requests) == 1, mode == "nested")
	}))
	defer api.Close()

	root := t.TempDir()
	home := filepath.Join(root, "native")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	w := worker{writer: persistence.NewWriter(persistence.DefaultOperations()), dir: root, inbox: true, factory: factory{binary: binary}, v: state{Workspace: t.TempDir(), Version: version, Call: rand.Text()}}
	settings, _, err := w.appServerSettings(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "nested" {
		// Historical wrapper control. Keep ordinary reads direct-only.
		settings = strings.Replace(settings, `direct_only_tool_namespaces=["teamx_inbox"]`, "direct_only_tool_namespaces=[]", 1)
	}
	// Vary only the isolated CLI budget, never the saved page or live configuration.
	switch mode {
	case "long-small":
		settings = "tool_output_token_limit=5000\n" + settings
	case "long-large", "multi-large":
		settings = "tool_output_token_limit=16000\n" + settings
	}
	settings = "openai_base_url=\"" + api.URL + "/v1\"\n" + settings
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	var event string
	w.observeTurn = func(m packet, thread, turn string) {
		if m.Method != "item/completed" {
			return
		}
		var v struct {
			ThreadID, TurnID string
			Item             struct {
				Type, ID, Namespace, Tool, Status string
				Arguments                         json.RawMessage
				Success                           bool
				ContentItems                      []struct{ Type, Text string }
			}
		}
		if json.Unmarshal(m.Params, &v) != nil || v.Item.Type != "dynamicToolCall" {
			return
		}
		// Compare the actual Harness echo with the bound operation. A
		// callback, the outer exec ID or a generic success is insufficient.
		item, read := v.Item, w.v.Inbox
		args, err := inputstream.DecodeStreamRead(item.Arguments)
		if read == nil || event != "" || thread != w.v.Thread || v.ThreadID != thread ||
			v.TurnID != turn || turn != read.Turn || item.ID != read.NativeCall ||
			item.Namespace != inboxNamespace || item.Tool != "inbox_read" || err != nil || args != read.Args ||
			item.Status != "completed" || !item.Success || len(item.ContentItems) != 1 || item.ContentItems[0].Type != "inputText" {
			t.Error("unbound dynamic tool completion")
			return
		}
		event = item.ContentItems[0].Text
		if mode == "cancel" {
			cancel()
		}
	}
	env := []string{"HOME=" + root, "CODEX_HOME=" + home, "PATH=/usr/bin:/bin", "OPENAI_API_KEY=local-only"}
	err = w.serve(ctx, env, func(s *server, _ int) error {
		var opened struct{ Thread thread }
		params := object{"cwd": w.v.Workspace, "permissions": "receive", "approvalPolicy": "never", "dynamicTools": []object{inboxTools()}}
		if err := s.call("thread/start", params, &opened); err != nil {
			return err
		}
		w.v.Thread = opened.Thread.ID
		s.activity = &turnActivity{}
		page := agent.PageContent{Body: body}
		if inject {
			if err := w.injectPage(s, w.v.Call, page); err != nil {
				return err
			}
			if mode == "inject-cancel" {
				cancel()
				return ctx.Err()
			}
		} else {
			s.inbox = func(q toolRequest) (string, error) {
				args, err := inputstream.DecodeStreamRead(q.Arguments)
				nativeID := q.CallID == call
				if mode == "nested" {
					nativeID = strings.HasPrefix(q.CallID, "exec-") && q.CallID != call
				}
				if err != nil || q.Namespace != inboxNamespace || q.Tool != "inbox_read" || !nativeID || args.Stream != "room" || w.v.Inbox != nil {
					return "", errProof
				}
				read := &inboxReceipt{Turn: q.TurnID, NativeCall: q.CallID, Args: args}
				if err := w.bindPage(w.v.Call, page, read); err != nil {
					return "", err
				}
				switch mode {
				case "before":
					cancel()
					return "", ctx.Err()
				case "adapter-short-write":
					// Fault before the Harness receives the page. Independent
					// of Codex's own output budget, which acts after receipt.
					return body[:len(body)-1], nil
				}
				return body, nil
			}
			if _, _, err := s.run(ctx, w.v.Thread, "receive", w.v.Call, "Read room.", nil); err != nil {
				return err
			}
			s.inbox = nil
			if mode == "turn-end" {
				cancel()
				return ctx.Err()
			}
			if mode != "adapter-short-write" && hashText(event) != w.v.BodySHA256 {
				return errProof
			}
		}
		if err := s.unsubscribe(w.v.Thread); err != nil {
			return err
		}
		saved, err := w.rolloutBody(w.v.Call, false)
		if mode == "nested" {
			// The dynamic echo matches, but the outer exec suppresses the page.
			mu.Lock()
			defer mu.Unlock()
			if err == nil || len(requests) != 2 || !strings.Contains(requests[1], "discarded") || strings.Contains(requests[1], marker) {
				return errProof
			}
			t.Logf("inner_echo_bytes=%d outer_marker=false", len(event))
			return nil
		}
		if mode == "adapter-short-write" {
			if err != nil || saved != body[:len(body)-1] || event != saved || hashText(event) == w.v.BodySHA256 {
				return errProof
			}
			return nil
		}
		if err != nil || saved != body {
			return errProof
		}
		// Inspect the resumed projection privately, without granting any
		// work tools or submitting a TeamX consumption receipt.
		delete(params, "dynamicTools")
		params["threadId"] = w.v.Thread
		if err := s.call("thread/resume", params, &opened); err != nil {
			return err
		}
		if opened.Thread.ID != w.v.Thread {
			return errProof
		}
		_, _, err = s.run(ctx, w.v.Thread, "receive", rand.Text(), "Continue privately.", nil)
		return err
	})
	if mode == "before" || mode == "cancel" || mode == "turn-end" || mode == "inject-cancel" {
		var bound state
		if !errors.Is(err, context.Canceled) || errors.Is(err, ErrPending) ||
			persistence.ReadJSON(filepath.Join(root, "codex.json"), &bound, 128<<10) != nil ||
			!bound.AwaitingProof || bound.Call != w.v.Call || bound.Thread != w.v.Thread || bound.BodySHA256 != hashText(body) ||
			(!inject && (bound.Inbox == nil || w.v.Inbox == nil || *bound.Inbox != *w.v.Inbox)) {
			t.Fatal("did not interrupt and join with pending binding", err)
		}
		saved, proofErr := w.rolloutBody(bound.Call, false)
		t.Logf("event_bytes=%d native_proof=%t", len(event), proofErr == nil)
		wantEcho := mode == "cancel" || mode == "turn-end"
		if wantEcho && event != body || !wantEcho && event != "" ||
			proofErr == nil && (mode == "before" || mode == "cancel" || saved != body) {
			t.Fatal("unexpected receipt after interrupt")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if mode == "nested" {
		return
	}
	if mode == "adapter-short-write" {
		t.Logf("bound_bytes=%d successful_echo_bytes=%d", len(body), len(event))
		return
	}
	mu.Lock()
	defer mu.Unlock()
	want := 3
	if inject {
		want = 1
	}
	if len(requests) != want {
		t.Fatal("unexpected model request count", len(requests))
	}
	for i, actual := range requests {
		if i == 0 && !inject {
			if actual != "" {
				t.Fatal("input before read")
			}
			continue
		}
		t.Logf("request=%d native_bytes=%d event_bytes=%d upstream_bytes=%d exact=%t marker=%t", i+1, len(body), len(event), len(actual), actual == body, strings.Contains(actual, marker))
		if mode == "long" || mode == "multi" || mode == "long-small" {
			// Pin this negative observation to the inspected version.
			// Re-evaluate the boundary if a runtime preserves the marker.
			half := 24000
			if mode == "long-small" {
				half = 12000
			}
			checkMiddleOmission(t, actual, body, marker, half)
		} else if actual != body {
			t.Fatal("unexpected model input")
		}
	}
}

func respondInboxProbe(w http.ResponseWriter, model, call string, read, nested bool) {
	id := rand.Text()
	item := object{"type": "message", "id": "msg_" + id, "role": "assistant", "status": "completed", "content": []object{{"type": "output_text", "text": "OK", "annotations": []string{}}}}
	if read && nested {
		item = object{"type": "custom_tool_call", "name": "exec", "id": "ctc_" + id, "call_id": call, "status": "completed", "input": `await tools.teamx_inbox__inbox_read({stream_ref:"room"}); text("discarded");`}
	} else if read {
		item = object{"type": "function_call", "namespace": inboxNamespace, "name": "inbox_read", "id": "fc_" + id, "call_id": call, "status": "completed", "arguments": `{"stream_ref":"room"}`}
	}
	respondProbeItem(w, model, item)
}

func respondProbeItem(w http.ResponseWriter, model string, item object) {
	id := rand.Text()
	w.Header().Set("Content-Type", "text/event-stream")
	n := 0
	send := func(kind string, data object) {
		data["type"], data["sequence_number"] = kind, n
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
		n++
	}
	response := object{"id": "resp_" + id, "object": "response", "model": model, "created_at": time.Now().Unix(), "output": []object{}, "status": "in_progress"}
	send("response.created", object{"response": response})
	send("response.output_item.done", object{"output_index": 0, "item": item})
	response["status"], response["output"] = "completed", []object{item}
	send("response.completed", object{"response": response})
}
