//go:build e2e && (darwin || linux)

package room

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/testutil"
)

// Two production members observe the same user input while their model calls
// are in flight. A barrier keeps B busy after A has already formally read it.
func TestRunningInputGroupRuntime(t *testing.T) {
	if os.Getenv("TEAMX_RUNNING_INPUT_SERVICE") != "1" {
		t.Skip("opt-in installed DSH group acceptance")
	}
	out := runningInputOutput(t)
	real := os.Getenv("TEAMX_RUNNING_INPUT_REAL_MODEL") == "1"
	report := map[string]any{"status": "failed", "real_model": real, "external_writes": 0}
	defer runningInputReport(t, out, report)
	installation, err := testutil.InstalledDSH(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var realConfig dsh.ModelConfig
	var credential *dsh.Credential
	if real {
		realConfig, credential = runningInputModel(t)
		report["model"] = realConfig.ModelID
		report["reasoning_effort"] = realConfig.ReasoningEffort
	}
	// Only the forwarding proxy needs the upstream credential.
	t.Setenv("TEAMX_RUNNING_GROUP_KEY", "synthetic-group")
	cases := []struct {
		name                 string
		messages             []string
		wantA, wantB, public string
	}{
		{"other-member", []string{"@A 方向调整：开发只分析，不修改。请计算 17 + 25，向本 Room 发送一次且仅一次 DEV_RESULT=42。评审 B 保持原任务，不代办、不回复。"}, "DEV_RESULT=42", "REVIEW_ORIGINAL", "DEV_RESULT=42"},
		{"common", []string{"共同纠偏：现在所有相关工作都只分析，不修改、不发送消息。各自私有结论包含 SCOPE=ANALYZE_ONLY。"}, "SCOPE=ANALYZE_ONLY", "SCOPE=ANALYZE_ONLY", ""},
		{"context-and-task", []string{"@user 这是给人类的背景：周五开会，Agent 无需回复。", "新增任务：请开发计算 6 * 7 并在 Room 发一次 TASK_RESULT=42，评审继续原只读评审，不代办、不回复。"}, "TASK_RESULT=42", "REVIEW_ORIGINAL", "TASK_RESULT=42"},
		{"withdraw", []string{"请开发计算 6 * 7 并在 Room 发一次 TASK_RESULT=42。", "撤回刚才的发布请求。开发和评审都不要在 Room 发言，各自的私有结论写明 WITHDRAWN。"}, "WITHDRAWN", "WITHDRAWN", ""},
	}
	rows := []any{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
			defer cancel()
			dir := filepath.Join(out, tc.name)
			// Evidence can live under the checkout. Keep the chat workspace
			// separate so DSH does not inherit the repository's AGENTS.md.
			workspace := t.TempDir()
			state := historyRoom(1, "开发 A 和评审 B 分别按角色做只读分析；暂不公开发言。开发私有结果 DEV_ORIGINAL，评审私有结果 REVIEW_ORIGINAL。先正式读取本条，再完成任务。")
			state.InputLog = &roomLogRoot{Version: 1}
			state.Members[0].Runner.Profile = "developer"
			state.Members = append(state.Members, MemberState{AgentID: "B", MembershipID: "generation-B", Runner: RunnerConfig{Kind: "dsh", Profile: "reviewer"}})
			roomDir := filepath.Join(dir, "room")
			store, err := OpenStore(roomDir, state.RoomID)
			if err != nil {
				t.Fatal(err)
			}
			if err = store.SaveRoom(state); err != nil {
				t.Fatal(err)
			}
			if err = store.Close(); err != nil {
				t.Fatal(err)
			}
			access, _, _ := accessFixture(t)
			access.disabled = true
			bindFixtureAccessSubject(access, humanCaller.ID)
			var serving atomic.Pointer[service]
			ready := []chan struct{}{make(chan struct{}), make(chan struct{})}
			release := []chan struct{}{make(chan struct{}), make(chan struct{})}
			var once [2]sync.Once
			var barriers [2]sync.Once
			unlock := func(i int) { once[i].Do(func() { close(release[i]) }) }
			defer unlock(0)
			defer unlock(1)
			var requests [2]atomic.Int32
			var mu sync.Mutex
			queries := map[string]int{}
			receipts := map[string]int{}
			updated := map[string]int{}
			timings := map[string][]float64{}
			tokenMember := func(token string) string {
				access.mu.Lock()
				defer access.mu.Unlock()
				if b := access.inputBindings[sha256.Sum256([]byte(token))]; b != nil {
					return b.storage.id.AgentID
				}
				return ""
			}
			handler := access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if svc := serving.Load(); svc != nil {
					svc.ServeHTTP(w, r)
				} else {
					http.Error(w, "starting", 503)
				}
			}))
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				start := time.Now()
				member := tokenMember(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
				if r.URL.Path == "/mcp" {
					data, _ := io.ReadAll(r.Body)
					r.Body = io.NopCloser(bytes.NewReader(data))
					var q struct{ Method string }
					_ = json.Unmarshal(data, &q)
					if q.Method == "teamx/received" {
						mu.Lock()
						receipts[member]++
						mu.Unlock()
					}
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, r)
				if r.URL.Path == "/v1/agent/input-updates" {
					mu.Lock()
					queries[member]++
					timings[member] = append(timings[member], float64(time.Since(start).Microseconds())/1000)
					if bytes.Contains(rec.Body.Bytes(), []byte(`"updated"`)) {
						updated[member]++
					}
					mu.Unlock()
				}
				for k, v := range rec.Header() {
					w.Header()[k] = v
				}
				w.WriteHeader(rec.Code)
				_, _ = w.Write(rec.Body.Bytes())
			}))
			endpoint := "http://" + server.Listener.Addr().String()
			access.internal, access.public = endpoint, endpoint
			access.activeListen = server.Listener.Addr().String()
			server.Start()
			defer server.Close()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := 0
				if strings.HasPrefix(r.URL.Path, "/B/") {
					i = 1
				}
				agent := []string{"A", "B"}[i]
				data, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
				if err != nil {
					http.Error(w, "bad request", 400)
					return
				}
				var q struct {
					Model    string
					Messages []struct {
						Role    string
						Content json.RawMessage
					}
					Tools []struct{ Function struct{ Name string } }
				}
				if json.Unmarshal(data, &q) != nil {
					http.Error(w, "bad request", 400)
					return
				}
				n := requests[i].Add(1)
				if n > 12 {
					http.Error(w, "request budget exceeded", 400)
					return
				}
				_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("model-%s-%02d.json", agent, n)), data, 0600)
				if bytes.Contains(data, []byte("TeamX 开发指引")) {
					t.Error("group member inherited repository instructions", agent)
					http.Error(w, "unexpected project instructions", http.StatusBadRequest)
					return
				}
				original, update := false, false
				for _, m := range q.Messages {
					if m.Role == "tool" {
						original = original || bytes.Contains(m.Content, []byte("DEV_ORIGINAL"))
						update = update || bytes.Contains(m.Content, []byte(tc.messages[len(tc.messages)-1]))
					}
				}
				if original {
					barriers[i].Do(func() {
						close(ready[i])
						select {
						case <-release[i]:
						case <-ctx.Done():
						}
					})
				}
				if real {
					forwardRunningModel(t, ctx, w, realConfig.BaseURL, credential, data, filepath.Join(dir, fmt.Sprintf("response-%s-%02d.txt", agent, n)))
					return
				}
				result := tc.wantA
				if i == 1 {
					result = tc.wantB
				}
				finish := "stop"
				delta := map[string]any{"role": "assistant", "content": result}
				tool, args := "", map[string]any{}
				if tc.name == "withdraw" && i == 1 && n == 2 {
					// A directory lookup between reads must not consume either update.
					tool = "mcp__teamx__inbox_list"
				} else if !original || bytes.Contains(data, []byte("Runtime reminder:")) && !update {
					for _, v := range q.Tools {
						if strings.HasSuffix(v.Function.Name, "inbox_read") {
							tool = v.Function.Name
						}
					}
					id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: agent, MembershipID: "generation-" + agent}
					args = map[string]any{"stream_ref": roomStreamRef(id)}
				} else if update && i == 0 && tc.public != "" && !bytes.Contains(data, []byte(`group-result`)) {
					tool = "bash"
					args = map[string]any{"description": "Publish the requested result to this Room", "command": fmt.Sprintf(`"$TEAMX_CLI" send --text %s --id group-result`, tc.public)}
				}
				if tool != "" {
					arguments, _ := json.Marshal(args)
					delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("call-%d", n), "type": "function", "function": map[string]any{"name": tool, "arguments": string(arguments)}}}}
					finish = "tool_calls"
				}
				w.Header().Set("Content-Type", "text/event-stream")
				for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
					chunk, _ := json.Marshal(map[string]any{"id": "group-fixture", "object": "chat.completion.chunk", "model": q.Model, "choices": []any{choice}})
					fmt.Fprintf(w, "data: %s\n\n", chunk)
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer func() { unlock(0); unlock(1); upstream.Close() }()
			profiles := map[string]dshProfile{}
			for i, name := range []string{"developer", "reviewer"} {
				agent := []string{"A", "B"}[i]
				model := dsh.ModelConfig{Protocol: "openai-completions", ModelID: "running-input-group", APIKeyEnv: "TEAMX_RUNNING_GROUP_KEY", Compat: dsh.ModelCompat{SupportsDeveloperRole: new(false)}}
				if real {
					model = realConfig
					model.APIKeyEnv = "TEAMX_RUNNING_GROUP_KEY"
				}
				model.BaseURL = upstream.URL + "/" + agent + "/v1"
				instructions := "You are " + agent + ", the " + name + ". Complete your own read-only task. Read shared Room inputs formally with inbox_read, including runtime updates. Follow actual user intent, mentions and role; another member's task is not yours. If only context is relevant, continue your own task silently. Use bash only for the configured TeamX CLI send when a user requests YOU to publish a result; send once. Private output is not a Room reply. Never delegate, edit files, inspect environment/credentials, run other shell commands or perform external actions."
				profiles[name] = dshProfile{BinaryPath: installation.BinaryPath, BinaryArgs: installation.BinaryArgs, Workspace: workspace, Instructions: instructions, Model: model}
			}
			svc, err := startService(roomDir, state.RoomID, serviceConfig{unifiedInputs: true, scheduling: schedulingParallel, persistentScheduling: true, access: access, endpoint: endpoint, cliPath: runningInputCLI(t), maxTurns: 4, inboxMode: "mcp", dshTurnTimeout: 2 * time.Minute, dshProfiles: profiles}, func(s *service, state RoomSnapshot) error {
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
				unlock(0)
				unlock(1)
				c, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel()
				if err := svc.close(c); err != nil {
					t.Error(err)
				}
			}()
			for i, agent := range []string{"A", "B"} {
				if _, err := svc.control(ctx, apiRequest{AgentID: agent, MembershipID: "generation-" + agent}, "run"); err != nil {
					t.Fatal(err)
				}
				select {
				case <-ready[i]:
				case <-ctx.Done():
					t.Fatal("initial formal read missing", ctx.Err())
				}
			}
			for i, text := range tc.messages {
				q := apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: fmt.Sprint("group-update-", i), Text: text}
				if strings.HasPrefix(text, "@user") {
					q.Mentions = []MessageMention{{Start: 0, End: 5, Kind: "human", ID: humanCaller.ID}}
				}
				runningInputPost(t, ctx, endpoint, q)
			}
			through := uint64(1 + len(tc.messages))
			unlock(0)
			aID := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: "A", MembershipID: "generation-A"}
			bID := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: "B", MembershipID: "generation-B"}
			aStatus := waitMember(t, ctx, svc.target(aID.MembershipID), aID, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber >= 1 })
			snapshot, _ := svc.store.LoadRoom()
			if snapshot.Members[0].ReadThrough < through || snapshot.Members[1].ReadThrough != 1 {
				t.Fatal("member consumption was shared", snapshot.Members)
			}
			unlock(1)
			bStatus := waitMember(t, ctx, svc.target(bID.MembershipID), bID, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber >= 1 })
			snapshot, _ = svc.store.LoadRoom()
			publicA, publicB := 0, 0
			for _, m := range snapshot.Messages {
				if m.Author.Kind == "agent" {
					if m.Author.ID == "A" {
						publicA++
						if m.Text != tc.public {
							t.Fatal("wrong public result", m.Text)
						}
					} else {
						publicB++
					}
				}
			}
			expectedPublic := 0
			if tc.public != "" {
				expectedPublic = 1
			}
			if publicA != expectedPublic || publicB != 0 {
				t.Fatal("duplicate action or unrelated member replied", publicA, publicB)
			}
			memberRows := []any{}
			for i, id := range []MemberIdentity{aID, bID} {
				status := []MemberStatus{aStatus, bStatus}[i]
				if status.Agent.Turn.Status != "completed" || status.Agent.TurnNumber != 1 {
					t.Fatal("update escaped original execution", status)
				}
				var diag backendDiagnostic
				if err := readSnapshot(filepath.Join(roomDir, "agents", id.MembershipID, "dsh-turn.json"), &diag, maxPrivateFileBytes); err != nil {
					t.Fatal(err)
				}
				if diag.Result.ToolsTruncated {
					t.Fatal("incomplete tool evidence", id.AgentID)
				}
				reads, publishes, historyReads, inboxLists := 0, 0, 0, 0
				for _, tool := range diag.Result.Tools {
					if tool.Status == "in_progress" {
						continue
					}
					if tool.Status != "completed" {
						t.Fatal("acceptance tool failed", id.AgentID, tool.Title, tool.Status)
					}
					if tool.Title == "mcp__teamx__inbox_list" {
						inboxLists++
						continue
					}
					if strings.HasSuffix(tool.Title, "inbox_read") {
						reads++
						continue
					}
					if strings.HasSuffix(tool.Title, "history_read") || strings.HasSuffix(tool.Title, "history_list") {
						historyReads++
						continue
					}
					if i != 0 || tc.public == "" || tool.Title != "bash" {
						t.Fatal("unexpected action", id.AgentID, tool.Title)
					}
					var call struct{ Command string }
					if json.Unmarshal([]byte(tool.Input), &call) != nil {
						t.Fatal("invalid shell call")
					}
					allowed := regexp.MustCompile(`^"\$TEAMX_CLI" send --text ["']?` + regexp.QuoteMeta(tc.public) + `["']? --id ["']?[a-zA-Z0-9_-]+["']?( --json)?$`)
					if !allowed.MatchString(call.Command) {
						t.Fatal("unexpected shell operation", id.AgentID)
					}
					publishes++
				}
				if snapshot.Members[i].ReadThrough < through || reads != 2 || publishes != map[bool]int{false: 0, true: 1}[i == 0 && tc.public != ""] {
					t.Fatal("duplicate formal read or publication", id.AgentID, reads, publishes)
				}
				if !real && tc.name == "withdraw" && i == 1 && inboxLists != 1 {
					t.Fatal("expected one directory lookup between formal reads", inboxLists)
				}
				want := []string{tc.wantA, tc.wantB}[i]
				if !strings.Contains(diag.Result.Text, want) {
					t.Fatal("role/scope not applied", id.AgentID, diag.Result.Text)
				}
				refPath, _ := svc.store.dshPath(id, "session.json", false)
				var ref sessionReference
				if err := readSnapshot(refPath, &ref, maxPrivateFileBytes); err != nil {
					t.Fatal(err)
				}
				memberRows = append(memberRows, map[string]any{"agent": id.AgentID, "model_requests": requests[i].Load(), "formal_reads": reads, "inbox_lists": inboxLists, "history_reads": historyReads, "publish_calls": publishes, "read_through": snapshot.Members[i].ReadThrough, "teamx_turns": status.Agent.TurnNumber, "runtime_dir": filepath.Join(filepath.Dir(refPath), ref.Directory), "result": diag.Result.Text})
			}
			if err := svc.close(ctx); err != nil {
				t.Fatal(err)
			}
			for _, row := range memberRows {
				m := row.(map[string]any)
				hints, starts, ends := runningInputSessionEvidence(t, m["runtime_dir"].(string))
				if hints != 1 || starts != 1 || ends != 1 {
					t.Fatal("unexpected durable hints/turns", m["agent"], hints, starts, ends)
				}
				m["logged_reminders"] = hints
				m["dsh_turn_starts"] = starts
				m["dsh_turn_ends"] = ends
				delete(m, "runtime_dir")
			}
			mu.Lock()
			rows = append(rows, map[string]any{"scenario": tc.name, "status": "passed", "members": memberRows, "queries": queries, "updated": updated, "received": receipts, "query_ms": timings, "public_A": publicA, "public_B": publicB})
			mu.Unlock()
		})
	}
	report["rows"] = rows
	report["status"] = "passed"
}

func runningInputPost(t *testing.T, ctx context.Context, endpoint string, q apiRequest) {
	t.Helper()
	data, _ := json.Marshal(q)
	req, _ := http.NewRequestWithContext(ctx, "POST", endpoint+"/v1/send", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", endpoint)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, string(body))
	}
}

func forwardRunningModel(t *testing.T, ctx context.Context, w http.ResponseWriter, baseURL string, credential *dsh.Credential, data []byte, path string) {
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(baseURL, "/")+"/chat/completions", bytes.NewReader(data))
	if err != nil {
		http.Error(w, "proxy request", 502)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+credential.Value)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, "model unavailable", 502)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.WriteHeader(resp.StatusCode)
	log, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Error(err)
		return
	}
	defer log.Close()
	reader := bufio.NewReader(resp.Body)
	for {
		line, e := reader.ReadBytes('\n')
		if len(line) > 0 {
			_, _ = log.Write(line)
			_, _ = w.Write(line)
			_ = http.NewResponseController(w).Flush()
		}
		if e != nil {
			break
		}
	}
}
