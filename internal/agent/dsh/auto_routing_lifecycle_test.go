//go:build e2e

package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAutoRoutingLifecycle(t *testing.T) {
	launcher := routingLauncher(t)
	t.Run("running-input", func(t *testing.T) { routingInput(t, launcher) })
	t.Run("native-sessions", func(t *testing.T) { routingSessions(t, launcher) })
	for _, mode := range []string{"cancel", "deadline"} {
		for _, streaming := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/streaming=%t", mode, streaming), func(t *testing.T) { routingInterrupt(t, launcher, mode, streaming) })
		}
	}
}

func openRouting(t *testing.T, ctx context.Context, opts Options) *Session {
	t.Helper()
	s, err := Open(ctx, opts)
	if s != nil {
		t.Cleanup(func() {
			if err := s.Close(context.Background()); err != nil {
				t.Error(err)
				return
			}
			if err := CheckReset(opts.StateDir); err != nil {
				t.Error(err)
				return
			}
			t.Log("ACP cleanup settled")
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func routingSessions(t *testing.T, launcher Options) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var root, peer, other, web atomic.Int32
	rootReady, peerReady, otherDone, peerDone := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	wait := func(ch chan struct{}) {
		select {
		case <-ch:
		case <-ctx.Done():
			t.Error("request barrier missed")
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		key := r.Header.Get("Authorization")
		if r.URL.Path == "/v1/tools/search" || r.URL.Path == "/v1/tools/fetch" {
			if key != "Bearer first" && key != "Bearer second" {
				t.Error("wrong web credential")
			}
			web.Add(1)
			checkRoutingHeaders(t, r, r.URL.Path, "", routingIDs{})
			fmt.Fprint(w, `{"results":[],"content":"fixture"}`)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || r.Method != "POST" || !strings.Contains(string(body), `"model":"auto"`) {
			t.Error("unexpected request")
			w.WriteHeader(400)
			return
		}
		// Hold the first requests from all three sessions. Complete the
		// second process first, then the peer's tool turn, then the owner.
		var steps []routingStep
		var label, profile string
		var n int32
		purpose := r.Header.Get("X-Test-Peer")
		switch {
		case key == "Bearer second" && purpose == "" && strings.Contains(string(body), "second prompt"):
			label, profile, n = "second", "economy", other.Add(1)
			steps = []routingStep{
				{routingIDs{}, 200, routingIDs{3, 3}},
				{routingIDs{3, 3}, 200, routingIDs{3, 4}},
				{routingIDs{3, 0}, 200, routingIDs{3, 5}},
			}
			if n == 1 {
				wait(rootReady)
				wait(peerReady)
			}
			if n == 3 {
				close(otherDone)
			}
		case key == "Bearer first" && purpose != "":
			label, profile, n = "peer", "quality", peer.Add(1)
			steps = []routingStep{
				{routingIDs{}, 200, routingIDs{2, 2}},
				{routingIDs{2, 2}, 200, routingIDs{2, 3}},
				{routingIDs{}, 200, routingIDs{4, 4}},
				{routingIDs{}, 200, routingIDs{5, 5}},
				{routingIDs{2, 0}, 200, routingIDs{2, 4}},
			}
			if n > 5 || purpose != []string{"main", "main", "compaction", "title", "main"}[n-1] {
				t.Error("wrong peer purpose")
			}
			if n == 1 {
				close(peerReady)
				wait(otherDone)
			}
			if n == 2 {
				close(peerDone)
			}
		case key == "Bearer first" && purpose == "" && strings.Contains(string(body), "first prompt"):
			label, profile, n = "root", "quality", root.Add(1)
			steps = []routingStep{
				{routingIDs{}, 200, routingIDs{1, 1}},
				{routingIDs{1, 0}, 200, routingIDs{1, 2}},
			}
			if n == 1 {
				close(rootReady)
				wait(peerDone)
			}
		default:
			t.Error("wrong session or credential")
			w.WriteHeader(400)
			return
		}
		if int(n) > len(steps) {
			t.Error("extra request")
			w.WriteHeader(400)
			return
		}
		step := steps[n-1]
		checkRoutingHeaders(t, r, fmt.Sprintf("%s %d", label, n), profile, step.want)
		if n == 2 && label != "root" && !strings.Contains(string(body), routingReceipt) {
			t.Error("missing tool receipt")
		}
		step.reply.set(w)
		routingReply(w, n == 1 && label != "root", "auto")
	}))
	t.Cleanup(server.Close)
	opts := routingOptions(t, launcher, server.URL, "quality", "first")
	runtime := opts.Execution.(*routingRuntime)
	runtime.peer = true
	a := openRouting(t, ctx, opts)
	b := openRouting(t, ctx, routingOptions(t, launcher, server.URL, "economy", "second"))
	run := func(s *Session, label string) error {
		for range 2 {
			result, err := s.Run(ctx, label+" prompt")
			if err != nil || result.Text != "ROUTING_OK" {
				return fmt.Errorf("%s turn failed: %v", label, err)
			}
		}
		return nil
	}
	done := make(chan error, 1)
	go func() {
		err := run(a, "first")
		if err != nil {
			cancel()
		}
		done <- err
	}()
	if err := run(b, "second"); err != nil {
		cancel()
		t.Error(err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
	data, _ := os.ReadFile(runtime.trace)
	t.Logf("events %v", strings.Fields(string(data)))
	if root.Load() != 2 || peer.Load() != 5 || other.Load() != 3 || web.Load() != 4 || !strings.Contains(string(data), "disposed") {
		t.Errorf("root=%d peer=%d second=%d web=%d peer disposed=%t", root.Load(), peer.Load(), other.Load(), web.Load(), strings.Contains(string(data), "disposed"))
	}
}

func routingInterrupt(t *testing.T, launcher Options, mode string, streaming bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var count atomic.Int32
	held, release, returned := make(chan struct{}), make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer local" {
			t.Error("unexpected target or credential")
			w.WriteHeader(400)
			return
		}
		n := count.Add(1)
		if n > 4 {
			t.Error("unexpected retry")
			w.WriteHeader(400)
			return
		}
		next := 1
		if streaming {
			next = 2
		}
		want := []routingIDs{{}, {1, 0}, {next, 0}, {3, 0}}[n-1]
		checkRoutingHeaders(t, r, fmt.Sprintf("send %d", n), "balanced", want)
		switch n {
		case 1:
			routingIDs{1, 1}.set(w)
		case 2:
			if streaming {
				routingIDs{2, 2}.set(w)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, ": held\n\n")
				w.(http.Flusher).Flush()
			}
			close(held)
			select {
			case <-release:
			case <-ctx.Done():
				return
			}
			defer close(returned)
			if !streaming {
				routingIDs{2, 2}.set(w)
			}
		case 3:
			routingIDs{3, 3}.set(w)
		}
		routingReply(w, false, "auto")
	}))
	t.Cleanup(server.Close)
	opts := routingOptions(t, launcher, server.URL, "balanced", "local")
	s := openRouting(t, ctx, opts)
	success := func() {
		t.Helper()
		if result, err := s.Run(ctx, "next"); err != nil || result.Text != "ROUTING_OK" {
			t.Fatalf("next turn failed: %v", err)
		}
	}
	success()
	var turn context.Context
	var stop context.CancelFunc
	if mode == "deadline" {
		turn, stop = context.WithTimeout(ctx, time.Second)
	} else {
		turn, stop = context.WithCancel(ctx)
	}
	defer stop()
	done := make(chan error, 1)
	go func() { _, err := s.Run(turn, "hold"); done <- err }()
	select {
	case <-held:
	case err := <-done:
		t.Fatalf("no held request: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if streaming {
		// Gateway flush alone does not prove fetch has received the headers.
		trace := opts.Execution.(*routingRuntime).trace
		for {
			data, _ := os.ReadFile(trace)
			if strings.Count(string(data), "200\n") == 2 {
				break
			}
			select {
			case <-turn.Done():
				t.Fatal("headers never observed")
			case <-time.After(time.Millisecond * 5):
			}
		}
	}
	if mode == "cancel" {
		stop()
	}
	err := <-done
	if !errors.Is(err, ErrCancelled) || !errors.Is(err, turn.Err()) || errors.Is(err, ErrUncertain) {
		t.Fatalf("native cancellation did not settle: %v", err)
	}
	success()
	close(release)
	select {
	case <-returned:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	success()
	if count.Load() != 4 {
		t.Error("unexpected send count")
	}
}

// Exercise a stopping-time reminder, a real MCP read and the durable receipt
// while both routing IDs are live. The following ACP turn must drop only Turn.
func routingInput(t *testing.T, launcher Options) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	var requests, checks, reads, receipts atomic.Int32
	var call atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			checkRoutingHeaders(t, r, r.URL.Path, "", routingIDs{})
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mcp":
			if r.Method != "POST" {
				w.WriteHeader(405)
				return
			}
			var rpc struct {
				Method  string
				ID      json.RawMessage
				Params  struct{ Name string }
				Digests []string `json:"received_digests"`
			}
			if json.NewDecoder(r.Body).Decode(&rpc) != nil {
				t.Error("bad MCP request")
				w.WriteHeader(400)
				return
			}
			var reply any
			switch rpc.Method {
			case "server/discover":
				// This fixture serves the same legacy MCP handshake as TeamX.
				w.WriteHeader(http.StatusBadRequest)
				return
			case "initialize":
				reply = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "local", "version": "1"}}
			case "notifications/initialized":
				w.WriteHeader(202)
				return
			case "tools/list":
				reply = json.RawMessage(`{"tools":[{"name":"inbox_read","description":"Read one page","inputSchema":{"type":"object","properties":{}},"annotations":{"readOnlyHint":true}}]}`)
			case "tools/call":
				if rpc.Params.Name != "inbox_read" || r.Header.Get("Authorization") != "Bearer binding" || r.Header.Get("X-Teamx-Call") == "" {
					t.Error("unbound MCP read")
				}
				call.Store(r.Header.Get("X-Teamx-Call"))
				reads.Add(1)
				reply = json.RawMessage(`{"content":[{"type":"text","text":"{\"entries\":[\"fixture page\"],\"remaining_entries\":0}"}]}`)
			case "teamx/received":
				if len(rpc.Digests) != 1 || r.Header.Get("Authorization") != "Bearer binding" || call.Load() != r.Header.Get("X-Teamx-Call") {
					t.Error("unbound receipt")
				}
				receipts.Add(1)
				fmt.Fprint(w, "{}")
				return
			default:
				t.Errorf("unexpected MCP operation %q", rpc.Method)
				w.WriteHeader(400)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": reply})
		case "/v1/agent/input-updates":
			if r.Header.Get("Authorization") != "Bearer binding" {
				t.Error("wrong input credential")
			}
			checks.Add(1)
			var update struct {
				After string `json:"after_seq"`
			}
			if json.NewDecoder(r.Body).Decode(&update) != nil {
				t.Error("bad update request")
			}
			if requests.Load() == 1 && update.After == "1" {
				fmt.Fprint(w, `{"status":"updated","through_seq":"2","stream_ref":"stream_local"}`)
			} else {
				fmt.Fprint(w, `{"status":"unchanged"}`)
			}
		case "/v1/chat/completions":
			var request struct {
				Model    string
				Messages json.RawMessage
				Tools    []struct{ Function struct{ Name string } }
			}
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.Model != "auto" || r.Header.Get("Authorization") != "Bearer local" {
				t.Error("wrong model or credential")
				w.WriteHeader(400)
				return
			}
			n := requests.Add(1)
			if n > 4 {
				t.Error("extra request")
				w.WriteHeader(400)
				return
			}
			want := []routingIDs{{}, {1, 1}, {1, 2}, {1, 0}}[n-1]
			checkRoutingHeaders(t, r, fmt.Sprintf("input %d", n), "balanced", want)
			routingIDs{1, int(n)}.set(w)
			tool := ""
			if n == 2 {
				if !strings.Contains(string(request.Messages), "stream_local") {
					t.Error("missing reminder")
				}
				for _, item := range request.Tools {
					if strings.HasSuffix(item.Function.Name, "inbox_read") {
						tool = item.Function.Name
					}
				}
				if tool == "" {
					t.Error("missing MCP tool")
				}
			}
			if n == 3 && (!strings.Contains(string(request.Messages), "fixture page") || receipts.Load() != 1) {
				t.Error("missing page or receipt before continuation")
			}
			routingCompletion(w, tool, "auto")
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(400)
		}
	}))
	t.Cleanup(server.Close)
	opts := routingOptions(t, launcher, server.URL, "balanced", "local")
	opts.InputBridge, opts.ExecutionBinding.Probe, opts.probe = true, false, nil
	opts.Execution.(*routingRuntime).inputBridge = true
	opts.MCPServers = []MCPHTTPServer{{Type: "http", Name: "teamx", URL: server.URL + "/mcp", Headers: []MCPHeader{}}}
	opts.Permission = func(_ context.Context, p PermissionRequest) (string, error) {
		for _, option := range p.Options {
			if option.Kind == "allow_once" {
				return option.OptionID, nil
			}
		}
		return "", errors.New("missing one-time permission")
	}
	s := openRouting(t, ctx, opts)
	for _, seq := range []string{"1", "2"} {
		binding := map[string]any{"endpoint": server.URL, "token": "binding", "live_input": map[string]any{"version": 1, "start_seq": seq, "inbox_mode": "mcp", "check_timeout_ms": 1000}}
		if err := atomicJSON(opts.StateDir, "input-execution.json", binding); err != nil {
			t.Fatal(err)
		}
		result, err := s.Run(ctx, "input")
		if err != nil || !strings.Contains(result.Text, "ROUTING_OK") {
			t.Fatalf("input turn failed: %v", err)
		}
	}
	if requests.Load() != 4 || reads.Load() != 1 || receipts.Load() != 1 || checks.Load() < 4 {
		t.Errorf("inference=%d checks=%d reads=%d receipts=%d", requests.Load(), checks.Load(), reads.Load(), receipts.Load())
	}
}
