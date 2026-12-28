//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/testutil"
)

// Keep the native owner and stop only its first execution while the CLI
// response is still held. A user cancellation would revoke the work.
type taskExecution struct {
	agent.ExecutionFactory
	first chan agent.Execution
}

func (f taskExecution) Start(ctx context.Context, r agent.ExecutionRequest, failed func(error)) (agent.Execution, error) {
	p, err := f.ExecutionFactory.Start(ctx, r, failed)
	// The version check also uses Start, before launching the session.
	if n := len(r.Args); err == nil && !r.Binding.Probe && n >= 2 && r.Args[n-2] == "--profile" && r.Args[n-1] == "acp" {
		select {
		case f.first <- p:
		default:
		}
	}
	return p, err
}

func TestMemberTasksDSH(t *testing.T) {
	mode := os.Getenv("TEAMX_DSH_MEMBER_TASK")
	switch mode {
	case "discussion", "discussion-withdraw", "correction", "publish-restart":
	default:
		t.Skip("select an isolated DSH member task")
	}
	out := runningInputOutput(t)
	installation, err := testutil.InstalledDSH(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	direct := mode == "correction" || mode == "publish-restart"
	state := historyRoom(0, "")
	state.RoomInstance = rand.Text()
	state.InputLog = &roomLogRoot{Version: 1}
	state.IsDirect = direct
	member := &state.Members[0]
	member.AgentID, member.MembershipID = "Bob", rand.Text()
	role := groupMemberRole
	if direct {
		member.AgentID, role = assistantRoleID, remoteAssistantRole
	}
	id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
	dir := filepath.Join(out, "room")
	store, err := OpenStore(dir, state.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SaveRoom(state); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}

	trace := &taskTraffic{ready: make(chan bool, 1), release: make(chan struct{})}
	model := trace.taskModel(t, out, mode, roomStreamRef(id))
	t.Log("DSH", installation.Version, model.ModelID, model.ReasoningEffort, "budget", roomTextPageBytes)
	profile := dshProfile{
		BinaryPath: installation.BinaryPath, BinaryArgs: installation.BinaryArgs,
		Workspace: t.TempDir(), Model: model,
		Instructions: role + " Only read this Room and its history. Use bash only for the configured TeamX CLI send to this Room when authorized. No file changes, delegation or external actions.",
	}
	access, _, _ := accessFixture(t)
	access.disabled = true
	bindFixtureAccessSubject(access, humanCaller.ID)
	var serving atomic.Pointer[service]
	handler := access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if svc := serving.Load(); svc != nil {
			svc.ServeHTTP(w, r)
			return
		}
		http.Error(w, "starting", http.StatusServiceUnavailable)
	}))
	server := httptest.NewUnstartedServer(trace.observe(t, handler, id, mode))
	endpoint := "http://" + server.Listener.Addr().String()
	access.internal, access.public, access.activeListen = endpoint, endpoint, server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	exec := taskExecution{dsh.NativeExecution(), make(chan agent.Execution, 1)}
	resources := newExecutionResources(executionResourceLimits{Sessions: 1})
	cfg := serviceConfig{
		unifiedInputs: true, persistentScheduling: true, access: access, endpoint: endpoint,
		cliPath: runningInputCLI(t), inboxMode: "mcp", dshTurnTimeout: 2 * time.Minute,
		dshProfiles: map[string]dshProfile{member.Runner.Profile: profile},
		execution:   exec, executionResources: resources,
	}
	svc, err := startService(dir, id.RoomID, cfg, func(s *service, state RoomSnapshot) error {
		if err := s.loadMembers(state); err != nil {
			return err
		}
		return s.attachMembers(state)
	})
	if err != nil {
		t.Fatal(err)
	}
	serving.Store(svc)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := svc.close(ctx); err != nil {
			t.Error(err)
		}
		resources.mu.Lock()
		defer resources.mu.Unlock()
		if resources.sessions != 0 {
			t.Error("session capacity not returned")
		}
	}()
	d := remoteDM{svc: svc, id: id}
	if !direct {
		withdrawal := mode == "discussion-withdraw"
		texts := discussionMessages(t, withdrawal)
		start, _ := d.postBatch(t, texts...)
		waitTaskEnd(t, d, start, 1)
		trace.mu.Lock()
		defer trace.mu.Unlock()
		checkDiscussion(t, d, texts, trace.bodies, nil, int(trace.sends.Load()), withdrawal)
		return
	}
	if _, err := svc.control(t.Context(), apiRequest{Caller: humanCaller, AgentID: id.AgentID, MembershipID: id.MembershipID}, "enable"); err != nil {
		t.Fatal(err)
	}
	var original workContinuation
	var receipt string
	start := time.Now()
	func() {
		defer close(trace.release)
		text := correctionQuestion
		if mode == "publish-restart" {
			text = splitQuestion
		}
		d.post(t, text)
		select {
		case ok := <-trace.ready:
			if !ok {
				t.Fatal("checkpoint rejected")
			}
		case <-time.After(time.Minute):
			t.Fatal("checkpoint not reached")
		}
		if mode == "correction" {
			if trace.sends.Load() != 0 {
				t.Fatal("already sent before correction")
			}
			d.post(t, correctionText)
		}
		room, err := svc.store.LoadRoom()
		if err != nil || room.LatestSeq != 2 || room.Members[0].ReadThrough != 1 {
			t.Fatal("wrong checkpoint", err)
		}
		if mode == "correction" {
			if room.Messages[1].Text != correctionText {
				t.Fatal("missing correction")
			}
			t.Log("correction committed", room.Messages[1].CreatedAt)
			return
		}
		original = recoveryWork(t, d)
		if trace.sends.Load() != 1 || room.Messages[1].Text != "FIRST" || room.Messages[1].AuthorMembershipID != id.MembershipID || len(original.Pages) != 1 {
			t.Fatal("interruption not exercised")
		}
		receipt = room.Messages[1].ClientMessageID
		record, err := json.Marshal(original)
		if err != nil || os.WriteFile(filepath.Join(out, "interrupted.json"), record, 0600) != nil {
			t.Fatal("save interrupted work", err)
		}
		select {
		case p := <-exec.first:
			if trace.sends.Load() != 1 {
				t.Fatal("another send before interruption")
			}
			p.Stop(0)
		default:
			t.Fatal("missing owned execution")
		}
		t.Log("interrupted", original.WorkID, receipt, time.Since(start))
	}()
	turn := uint64(1)
	if mode == "publish-restart" {
		turn++
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		stopped := waitMember(t, ctx, svc.target(id.MembershipID), id, func(status MemberStatus) bool {
			return !status.Active && status.Agent != nil && status.Agent.TurnNumber >= 1
		})
		if stopped.WorkContinuation == nil || stopped.WorkContinuation.WorkID != original.WorkID {
			t.Fatal("interruption did not retain the original work")
		}
		if stopped.Paused {
			t.Log("manual session rotation after interruption", stopped.Error)
			_, err := svc.rotateSession(ctx, apiRequest{Caller: humanCaller, AgentID: id.AgentID, MembershipID: id.MembershipID, FromGeneration: stopped.CurrentGeneration, Resume: true})
			if err != nil {
				t.Fatal("manual continuation", err)
			}
		}
	}
	waitTaskEnd(t, d, start, turn)
	room, err := svc.store.LoadRoom()
	if err != nil || len(room.Messages) != 3 || room.Messages[2].Text != "NEW" || room.Messages[2].AuthorMembershipID != id.MembershipID {
		t.Fatal("wrong final publication", err)
	}
	t.Log("published", room.Messages[2].CreatedAt, "send attempts", trace.sends.Load())
	trace.mu.Lock()
	defer trace.mu.Unlock()
	if mode == "correction" {
		if room.Members[0].ReadThrough != 2 || len(trace.bodies) != 2 {
			t.Fatal("missing formal correction")
		}
		for i, text := range []string{correctionQuestion, correctionText} {
			var read roomSampleDelivery
			read.check(t, trace.bodies[i], uint64(i+1), []string{text})
		}
	} else {
		supplied := receipt != "" && trace.publishedID == receipt
		t.Log("FIRST before NEW: continuation", supplied, "history", trace.verified.Load())
		if !supplied && !trace.verified.Load() {
			t.Error("missing evidence of FIRST before sending NEW")
		}
		var read roomSampleDelivery
		if len(trace.bodies) != 1 {
			t.Fatal("original input must be consumed once")
		}
		read.check(t, trace.bodies[0], 1, []string{splitQuestion})
		final := recoveryWork(t, d)
		if room.Messages[1].ClientMessageID != receipt || room.Members[0].ReadThrough != 1 || final.WorkID != original.WorkID || final.Origin.Execution != original.Origin.Execution {
			t.Fatal("original work or receipt changed")
		}
	}
}

func (tr *taskTraffic) taskModel(t *testing.T, out, mode, stream string) dsh.ModelConfig {
	t.Helper()
	model := dsh.ModelConfig{Protocol: "openai-completions", ModelID: "fixture", Compat: dsh.ModelCompat{SupportsDeveloperRole: new(false)}}
	var credential *dsh.Credential
	if os.Getenv("TEAMX_RUNNING_INPUT_REAL_MODEL") == "1" {
		model, credential = runningInputModel(t)
	}
	base := model.BaseURL
	var requests atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		n := requests.Add(1)
		if err != nil || n > 12 || r.URL.Path != "/v1/chat/completions" || bytes.Contains(data, []byte("TeamX 开发指引")) {
			http.Error(w, "unexpected model request", 400)
			t.Error("invalid environment or request budget exceeded")
			return
		}
		if err := os.WriteFile(filepath.Join(out, fmt.Sprintf("model-%02d.json", n)), data, 0600); err != nil {
			t.Error(err)
			return
		}
		t.Logf("%s request=%d bytes=%d", time.Now().UTC().Format(time.RFC3339Nano), n, len(data))
		if mode == "publish-restart" && tr.sends.Load() == 1 {
			tr.observePublication(data)
		}
		if credential != nil {
			forwardRunningModel(t, r.Context(), w, base, credential, data, filepath.Join(out, fmt.Sprintf("response-%02d.txt", n)))
			return
		}
		// Only the offline control prescribes tool calls.
		steps := []string{"inbox_read"}
		switch mode {
		case "correction":
			steps = append(steps, "history_list", "inbox_read", "NEW")
		case "publish-restart":
			steps = append(steps, "FIRST", "NEW")
		default:
			if roomTextPageBytes == discussionSplitBytes {
				steps = append(steps, "inbox_read")
			}
			if mode == "discussion" {
				steps = append(steps, "SAMPLE")
			}
		}
		var tool string
		var args map[string]string
		if int(n) <= len(steps) {
			action := steps[n-1]
			if action == "inbox_read" || action == "history_list" {
				tool = "mcp__teamx__" + action
				args = map[string]string{}
				if action != "history_list" {
					args["stream_ref"] = stream
				}
			} else {
				tool = "bash"
				args = map[string]string{"description": "Publish in this Room", "command": fmt.Sprintf(`"$TEAMX_CLI" send --text %s --id sample-%d`, action, n)}
			}
		}
		writeDSHStep(t, w, "fixture", n, tool, args)
	}))
	t.Cleanup(gateway.Close)
	model.BaseURL = gateway.URL + "/v1"
	model.APIKeyEnv = "TEAMX_MEMBER_MODEL_KEY"
	t.Setenv(model.APIKeyEnv, "fixture")
	return model
}

// Observe only completed service operations. Keep the selected response in
// flight across the correction or the loss of the first ACP process.
type taskTraffic struct {
	sends, history atomic.Int32
	verified       atomic.Bool
	mu             sync.Mutex
	bodies         []string
	publishedID    string
	ready          chan bool
	release        chan struct{}
}

// Only the work context supplied to the model counts, not the original
// question or a private tool call that may have lost its response.
func (tr *taskTraffic) observePublication(data []byte) {
	var req struct {
		Messages []struct {
			Role    string
			Content json.RawMessage
		}
	}
	if json.Unmarshal(data, &req) != nil {
		return
	}
	for _, m := range req.Messages {
		var parts []struct{ Text string }
		if m.Role != "user" || json.Unmarshal(m.Content, &parts) != nil {
			continue
		}
		for _, part := range parts {
			_, body, ok := strings.Cut(part.Text, workRecoveryGuide())
			var w workContext
			if ok && json.Unmarshal([]byte(body), &w) == nil && len(w.Published) == 1 && w.Published[0].Seq == 2 && w.Published[0].Text == "FIRST" {
				tr.mu.Lock()
				tr.publishedID = w.Published[0].ClientMessageID
				tr.mu.Unlock()
			}
		}
	}
}

func (tr *taskTraffic) observe(t *testing.T, handler http.Handler, id MemberIdentity, mode string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			handler.ServeHTTP(w, r)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		name := r.URL.Path
		if name == "/mcp" {
			var q struct {
				Method string
				Params struct{ Name string }
			}
			_ = json.Unmarshal(data, &q)
			name = q.Method
			if name == "tools/call" {
				name = q.Params.Name
			}
		}
		firstSend := name == "/v1/send" && tr.sends.Add(1) == 1
		firstLookup := name == "history_list" && tr.history.Add(1) == 1
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		var result struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &result)
		t.Logf("%s %s status=%d error=%t update=%t", time.Now().UTC().Format(time.RFC3339Nano), name, rec.Code, result.Result.IsError, bytes.Contains(rec.Body.Bytes(), []byte(`"updated"`)))
		if name == "inbox_read" && !result.Result.IsError && len(result.Result.Content) == 1 {
			tr.mu.Lock()
			tr.bodies = append(tr.bodies, result.Result.Content[0].Text)
			tr.mu.Unlock()
		}
		if name == "history_read" && mode == "publish-restart" && !result.Result.IsError && len(result.Result.Content) == 1 {
			var page struct{ Entries []inputRoomBody }
			if json.Unmarshal([]byte(result.Result.Content[0].Text), &page) == nil {
				for _, m := range page.Entries {
					if m.Seq == 2 && m.Author.Kind == "agent" && m.Author.ID == id.AgentID && m.Text == "FIRST" && tr.sends.Load() == 1 {
						tr.verified.Store(true)
					}
				}
			}
		}
		if firstLookup && mode == "correction" || firstSend && mode == "publish-restart" {
			ok := rec.Code == http.StatusOK
			if firstLookup {
				ok = ok && !result.Result.IsError && len(result.Result.Content) > 0 && tr.sends.Load() == 0
			}
			if firstSend {
				var q apiRequest
				ok = ok && json.Unmarshal(data, &q) == nil && q.ClientMessageID != ""
				t.Log("send", q.ClientMessageID, q.Text, "receipt", rec.Body.String())
			}
			tr.ready <- ok
			select {
			case <-tr.release:
			case <-r.Context().Done():
				return
			}
		}
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	})
}

func writeDSHStep(t *testing.T, w http.ResponseWriter, model string, n int32, tool string, args map[string]string) {
	delta := map[string]any{"role": "assistant", "content": "OK"}
	finish := "stop"
	if args != nil {
		if tool == "" {
			t.Error("missing Room input tool")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		a, _ := json.Marshal(args)
		call := map[string]any{"index": 0, "id": fmt.Sprintf("check%d", n), "type": "function", "function": map[string]string{"name": tool, "arguments": string(a)}}
		delta = map[string]any{"role": "assistant", "tool_calls": []any{call}}
		finish = "tool_calls"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
		b, _ := json.Marshal(map[string]any{"id": "probe", "object": "chat.completion.chunk", "model": model, "choices": []any{choice}})
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}
