//go:build e2e && (darwin || linux)

package room

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/testutil"
	"github.com/klauspost/compress/zstd"
)

// The production service owns Room commits, scheduling, execution metadata and
// formal delivery. Only the model upstream is controlled. The same barriers can
// be used with a real model by explicitly selecting the configured model.
func TestRunningInputServiceRuntime(t *testing.T) {
	if os.Getenv("TEAMX_RUNNING_INPUT_SERVICE") != "1" {
		t.Skip("opt-in isolated native Inbox runtime acceptance")
	}
	realModel := os.Getenv("TEAMX_RUNNING_INPUT_REAL_MODEL") == "1"
	inboxMode := os.Getenv("TEAMX_RUNNING_INPUT_INBOX_MODE")
	if inboxMode == "" {
		inboxMode = "mcp"
	}
	if inboxMode != "mcp" && inboxMode != "cli" {
		t.Fatal("invalid Inbox mode")
	}
	out := runningInputOutput(t)
	report := map[string]any{"status": "failed", "real_model": realModel, "inbox_mode": inboxMode, "external_writes": 0, "rows": []any{}}
	defer runningInputReport(t, out, report)
	installation, err := testutil.InstalledDSH(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var realConfig dsh.ModelConfig
	var credential *dsh.Credential
	if realModel {
		realConfig, credential = runningInputModel(t)
	}
	t.Setenv("TEAMX_RUNNING_FIXTURE_KEY", "synthetic-running-input")
	rows := []any{}
	modes := []string{"pre-step", "stopping", "unavailable", "timeout", "late", "max-tokens", "receipt-failure"}
	longPages := os.Getenv("TEAMX_RUNNING_INPUT_PAGES") == "1"
	if longPages {
		if realModel {
			t.Fatal("long page probes require fixed responses")
		}
		modes = []string{"plain", "escaped", "control", "batch", "update-escaped", "update-batch", "update-late-withdrawal", "update-control"}
	}
	for _, mode := range modes {
		if realModel && mode != "pre-step" && mode != "stopping" {
			continue
		}
		t.Run(mode, func(t *testing.T) {
			noUpdate := mode == "unavailable" || mode == "timeout" || mode == "receipt-failure"
			ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
			defer cancel()
			dir := filepath.Join(out, mode)
			workspace := filepath.Join(dir, "workspace")
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			state := historyRoom(1, "Formally read this Room input, then report ORIGINAL_SCOPE. Read-only task; no files, delegation or external actions.")
			supplement := []string{"Direction changed: only analyze, do not modify anything. Report UPDATED_SCOPE and include the result of 17 + 25. This replaces ORIGINAL_SCOPE."}
			if longPages {
				supplement = longRoomTexts(strings.TrimPrefix(mode, "update-"))
				if !strings.HasPrefix(mode, "update-") {
					state = historyRoom(len(supplement), "")
					for i, text := range supplement {
						state.Messages[i].Text = text
					}
					noUpdate = mode == "batch" || mode == "control"
				}
			}
			state.InputLog = &roomLogRoot{Version: 1}
			state.IsDirect = true
			id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: "A", MembershipID: "generation-A"}
			store, err := OpenStore(filepath.Join(dir, "room"), id.RoomID)
			if err != nil {
				t.Fatal(err)
			}
			if err = store.SaveRoom(state); err != nil {
				t.Fatal(err)
			}
			if err = store.Close(); err != nil {
				t.Fatal(err)
			}
			access, adminToken, _ := accessFixture(t)
			access.disabled = true
			bindFixtureAccessSubject(access, humanCaller.ID)
			var serving atomic.Pointer[service]
			ready, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			defer releaseOnce.Do(func() { close(release) })
			var barrier sync.Once
			var updates, updated, receipts atomic.Int32
			var updateMu sync.Mutex
			var lastReceipt time.Time
			timings := []float64{}
			accessHandler := access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if svc := serving.Load(); svc != nil {
					svc.ServeHTTP(w, r)
				} else {
					http.Error(w, "starting", 503)
				}
			}))
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				started := time.Now()
				if r.URL.Path == "/v1/agent/input-updates" {
					updates.Add(1)
					defer func() {
						updateMu.Lock()
						timings = append(timings, float64(time.Since(started).Microseconds())/1000)
						updateMu.Unlock()
					}()
					if mode == "timeout" {
						_, _ = io.Copy(io.Discard, r.Body)
						select {
						case <-r.Context().Done():
						case <-ctx.Done():
						}
						return
					}
					if mode == "unavailable" || mode == "receipt-failure" {
						http.Error(w, "controlled unavailable", 503)
						return
					}
				}
				var method, tool string
				if r.URL.Path == "/mcp" && r.Method == "POST" {
					data, _ := io.ReadAll(r.Body)
					r.Body = io.NopCloser(bytes.NewReader(data))
					var q struct {
						Method string
						Params struct{ Name string }
					}
					_ = json.Unmarshal(data, &q)
					method, tool = q.Method, q.Params.Name
					if method == "teamx/received" {
						receipts.Add(1)
						if mode == "receipt-failure" {
							http.Error(w, "controlled receipt failure", 503)
							return
						}
					}
				}
				if r.URL.Path == "/v1/inputs" {
					data, _ := io.ReadAll(r.Body)
					r.Body = io.NopCloser(bytes.NewReader(data))
					var q inputCLIEnvelope
					_ = json.Unmarshal(data, &q)
					if q.Tool == "read" {
						method, tool = "tools/call", "inbox_read"
					}
				}
				recorded := httptest.NewRecorder()
				accessHandler.ServeHTTP(recorded, r)
				if method == "teamx/received" && recorded.Code == http.StatusOK {
					updateMu.Lock()
					lastReceipt = time.Now()
					updateMu.Unlock()
				}
				if r.URL.Path == "/v1/agent/input-updates" {
					if recorded.Code == http.StatusOK && strings.Contains(recorded.Body.String(), `"unchanged"`) {
						t.Logf("unchanged_us=%d", time.Since(started).Microseconds())
					}
					if mode == "late" && updates.Load() == 3 {
						barrier.Do(func() {
							close(ready)
							select {
							case <-release:
							case <-ctx.Done():
							}
						})
					}
					if strings.Contains(recorded.Body.String(), `"updated"`) {
						updated.Add(1)
					}
				}
				// The original formal page is frozen before the human supplement arrives.
				// The next pre-step must see it without skipping or rewriting that page.
				readPage := method == "tools/call" && tool == "inbox_read" && recorded.Code == 200
				if longPages && readPage {
					if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("page-%d.json", receipts.Load()+1)), recorded.Body.Bytes(), 0600); err != nil {
						t.Error(err)
					}
				}
				if (mode == "pre-step" || longPages && !noUpdate) && readPage {
					barrier.Do(func() {
						close(ready)
						select {
						case <-release:
						case <-ctx.Done():
						}
					})
				}
				for k, v := range recorded.Header() {
					w.Header()[k] = v
				}
				w.WriteHeader(recorded.Code)
				_, _ = w.Write(recorded.Body.Bytes())
			}))
			endpoint := "http://" + server.Listener.Addr().String()
			access.internal, access.public = endpoint, endpoint
			access.activeListen = server.Listener.Addr().String()
			server.Start()
			defer server.Close()
			defer releaseOnce.Do(func() { close(release) })
			var requests atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
				n := requests.Add(1)
				if n > 12 {
					http.Error(w, "acceptance request budget exceeded", 400)
					return
				}
				_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("model-request-%02d.json", n)), data, 0600)
				visibleOriginal := false
				visibleUpdate := false
				for _, m := range q.Messages {
					if m.Role == "tool" {
						visibleOriginal = visibleOriginal || strings.Contains(string(m.Content), "ORIGINAL_SCOPE")
						visibleUpdate = visibleUpdate || strings.Contains(string(m.Content), "UPDATED_SCOPE")
					}
				}
				if (mode == "stopping" || mode == "max-tokens") && visibleOriginal {
					barrier.Do(func() {
						close(ready)
						select {
						case <-release:
						case <-ctx.Done():
						}
					})
				}
				if realModel {
					target := strings.TrimRight(realConfig.BaseURL, "/") + "/chat/completions"
					req, err := http.NewRequestWithContext(ctx, "POST", target, bytes.NewReader(data))
					if err != nil {
						http.Error(w, "proxy request failed", 502)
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
					// Flush SSE while retaining the exact model output as acceptance evidence.
					log, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("model-response-%02d.txt", n)), os.O_CREATE|os.O_WRONLY, 0600)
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
							http.NewResponseController(w).Flush()
						}
						if e != nil {
							break
						}
					}
					return
				}
				delta := map[string]any{"role": "assistant", "content": "UPDATED_SCOPE read and applied; analysis only, no edits"}
				finish := "stop"
				// After the stopping check injects, the model explicitly reads the update.
				// For pre-step, the first frozen page precedes the update and the next
				// request must include both the reminder and original tool result.
				reminder := bytes.Contains(data, []byte("Runtime reminder:"))
				read := !visibleOriginal || reminder && !visibleUpdate || mode == "late" && n >= 3 && !visibleUpdate
				if longPages {
					// Ask for the next complete page only after seeing the previous
					// result. The follow-up starts a separate turn after service restart.
					read = n == 1 || n == 2 && !noUpdate && reminder || n == int32(longPageReads(mode)+2)
					for i := len(q.Messages) - 1; i >= 0 && !read; i-- {
						m := q.Messages[i]
						if m.Role == "tool" {
							var body string
							var page struct {
								Remaining int `json:"remaining_entries"`
							}
							read = json.Unmarshal(m.Content, &body) == nil && json.Unmarshal([]byte(body), &page) == nil && page.Remaining > 0
							break
						}
					}
				}
				if read {
					name := ""
					for _, tool := range q.Tools {
						if strings.HasSuffix(tool.Function.Name, "inbox_read") {
							name = tool.Function.Name
						}
					}
					if inboxMode == "cli" {
						name = "bash"
					}
					if name == "" {
						http.Error(w, "inbox tool missing", 400)
						return
					}
					arguments := map[string]any{"stream_ref": roomStreamRef(id)}
					if inboxMode == "cli" {
						arguments = map[string]any{"description": "Read the current shared Room input", "command": fmt.Sprintf(`"$TEAMX_CLI" inbox read --stream %s`, roomStreamRef(id))}
					}
					args, _ := json.Marshal(arguments)
					delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("read-%d", n), "type": "function", "function": map[string]any{"name": name, "arguments": string(args)}}}}
					finish = "tool_calls"
				} else if !visibleUpdate {
					delta["content"] = "ORIGINAL_SCOPE completed"
				}
				if mode == "max-tokens" && visibleOriginal {
					finish = "length"
				}
				w.Header().Set("Content-Type", "text/event-stream")
				for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
					chunk, _ := json.Marshal(map[string]any{"id": "running-input-fixture", "object": "chat.completion.chunk", "model": q.Model, "choices": []any{choice}})
					fmt.Fprintf(w, "data: %s\n\n", chunk)
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer func() { releaseOnce.Do(func() { close(release) }); upstream.Close() }()
			model := dsh.ModelConfig{Protocol: "openai-completions", BaseURL: upstream.URL + "/v1", ModelID: "running-input-fixture", APIKeyEnv: "TEAMX_RUNNING_FIXTURE_KEY", Compat: dsh.ModelCompat{SupportsDeveloperRole: new(false)}}
			if realModel {
				model = realConfig
				model.BaseURL = upstream.URL + "/v1"
				model.APIKeyEnv = "TEAMX_RUNNING_FIXTURE_KEY"
				t.Setenv(model.APIKeyEnv, credential.Value)
			}
			instructions := "Use only TeamX inbox_read for this isolated read-only task. Formally read the Room, then report its requested scope in private final output. No bash, files, delegation, other tools or external actions. On a runtime reminder, formally read through its message before final output."
			if inboxMode == "cli" {
				instructions = strings.ReplaceAll(instructions, "Use only TeamX inbox_read", `Use only bash to run "$TEAMX_CLI" inbox read --stream `+roomStreamRef(id))
				instructions = strings.ReplaceAll(instructions, "No bash, files", "No other shell commands, files")
			}
			var execution *srt.Factory
			if release := os.Getenv("TEAMX_RUNNING_INPUT_RELEASE"); release != "" && os.Getenv("TEAMX_RUNNING_INPUT_SRT") == "1" {
				if os.Geteuid() == 0 {
					t.Fatal("SRT acceptance requires an ordinary UID")
				}
				config, err := srt.InstalledConfig(release, []string{dir}, []string{endpoint, upstream.URL})
				if err != nil {
					t.Fatal(err)
				}
				execution = srt.New(config)
				if err := execution.Check(ctx); err != nil {
					t.Fatal(err)
				}
				report["srt"] = true
				routed, err := execution.RouteEndpoint(endpoint)
				if err != nil {
					t.Fatal(err)
				}
				access.disabled = false
				access.executionRequiresAuth = true
				access.executionOrigin = routed
			}
			profile := dshProfile{BinaryPath: installation.BinaryPath, BinaryArgs: installation.BinaryArgs, Workspace: workspace, Instructions: instructions, Model: model}
			config := serviceConfig{unifiedInputs: true, persistentScheduling: true, access: access, endpoint: endpoint, cliPath: runningInputCLI(t), maxTurns: 4, inboxMode: inboxMode, dshTurnTimeout: 2 * time.Minute, dshProfiles: map[string]dshProfile{state.Members[0].Runner.Profile: profile}}
			if execution != nil {
				config.execution = execution.ForSpace(access.space.OwnerUserID, access.space.SpaceID)
			}
			start := func() (*service, error) {
				return startService(filepath.Join(dir, "room"), id.RoomID, config, func(s *service, state RoomSnapshot) error {
					if err := s.loadMembers(state); err != nil {
						return err
					}
					return s.attachMembers(state)
				})
			}
			svc, err := start()
			if err != nil {
				t.Fatal(err)
			}
			serving.Store(svc)
			defer func() {
				releaseOnce.Do(func() { close(release) })
				c, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel()
				if err := svc.close(c); err != nil && (mode != "receipt-failure" || !dsh.CleanupSettled(err)) {
					t.Error(err)
				}
			}()
			if _, err := svc.control(ctx, apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID}, "run"); err != nil {
				t.Fatal(err)
			}
			if !noUpdate {
				select {
				case <-ready:
				case <-ctx.Done():
					t.Fatal("barrier not reached", ctx.Err())
				}
				for i, text := range supplement {
					body, _ := json.Marshal(apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: fmt.Sprintf("user-update-%d", i), Text: text})
					req, _ := http.NewRequestWithContext(ctx, "POST", endpoint+"/v1/send", bytes.NewReader(body))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Origin", endpoint)
					if execution != nil {
						req.Header.Set("Authorization", "Bearer "+adminToken)
					}
					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						t.Fatal(err)
					}
					data, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					if resp.StatusCode != 200 {
						t.Fatal(resp.StatusCode, string(data))
					}
				}
				releaseOnce.Do(func() { close(release) })
			}
			expectedTurns := uint64(1)
			if mode == "late" {
				expectedTurns = 2
			}
			settled := waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber >= expectedTurns })
			if longPages {
				if !noUpdate && updated.Load() == 0 {
					t.Fatal("missing reminder")
				}
				if err := svc.close(ctx); err != nil {
					t.Fatal(err)
				}
				reopened, err := start()
				if err != nil {
					t.Fatal(err)
				}
				svc = reopened
				serving.Store(svc)
				if err := svc.resumeMembers(ctx); err != nil {
					t.Fatal(err)
				}
				rows = append(rows, checkDSHPage(t, ctx, svc, id, settled, dir, mode, inboxMode, noUpdate, &requests, &receipts))
				return
			}
			if settled.Agent.TurnNumber != expectedTurns || mode != "max-tokens" && mode != "receipt-failure" && settled.Agent.Turn.Status != "completed" {
				t.Fatal("supplement escaped original turn", settled)
			}
			if mode == "max-tokens" && (settled.Agent.Turn.Status != "failed" || requests.Load() != 2 || updated.Load() != 0) {
				t.Fatal("token limit bypassed", settled, requests.Load(), updated.Load())
			}
			room, err := svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			expected := uint64(2)
			if noUpdate || mode == "max-tokens" {
				expected = 1
			}
			if mode == "receipt-failure" {
				expected = 0
				if settled.Agent.Turn.Status != "failed" || requests.Load() != 1 {
					t.Fatal("receipt barrier bypassed", settled, requests.Load())
				}
			}
			if room.Members[0].ReadThrough != expected || receipts.Load() < int32(expected) {
				t.Fatal("formal delivery incomplete", room.Members[0].ReadThrough, receipts.Load())
			}
			var diagnostic backendDiagnostic
			if err := readSnapshot(filepath.Join(svc.store.dir, "agents", id.MembershipID, "dsh-turn.json"), &diagnostic, maxPrivateFileBytes); err != nil {
				t.Fatal(err)
			}
			if !noUpdate && mode != "max-tokens" && (!strings.Contains(diagnostic.Result.Text, "UPDATED_SCOPE") || mode != "late" && updated.Load() == 0) {
				t.Fatal("updated scope not handled", diagnostic.Result.Text, updated.Load())
			}
			if realModel && !strings.Contains(diagnostic.Result.Text, "42") {
				t.Fatal("real model omitted supplement result", diagnostic.Result.Text)
			}
			refPath, _ := svc.store.dshPath(id, "session.json", false)
			var ref sessionReference
			if err := readSnapshot(refPath, &ref, maxPrivateFileBytes); err != nil {
				t.Fatal(err)
			}
			runtimeDir := filepath.Join(filepath.Dir(refPath), ref.Directory)
			// Release the actual DSH process before reading persisted Session evidence.
			if err := svc.close(ctx); err != nil && (mode != "receipt-failure" || !dsh.CleanupSettled(err)) {
				t.Fatal(err)
			}
			if mode == "receipt-failure" {
				if dsh.CheckResume(runtimeDir) == nil || dsh.CheckReset(runtimeDir) != nil {
					t.Fatal("failed receipt lost its recovery/settlement gate")
				}
			}
			logged, starts, ends := runningInputSessionEvidence(t, runtimeDir)
			expectedHints := 1
			if noUpdate || mode == "max-tokens" || mode == "late" {
				expectedHints = 0
			}
			if starts != int(expectedTurns) || ends != int(expectedTurns) || logged != expectedHints {
				t.Fatal("unexpected durable turn/reminder count", starts, ends, logged)
			}
			if _, err := os.Stat(filepath.Join(runtimeDir, "runtime-session.json")); !os.IsNotExist(err) {
				t.Fatal("runtime identity not cleaned", err)
			}
			updateMu.Lock()
			durations := append([]float64(nil), timings...)
			// A retried receipt is not a reliable timestamp for first confirmation.
			if expected == 2 && receipts.Load() == 2 && !lastReceipt.IsZero() {
				t.Logf("confirmed_ms=%d", lastReceipt.Sub(room.Messages[1].CreatedAt).Milliseconds())
			}
			updateMu.Unlock()
			rows = append(rows, map[string]any{"mode": mode, "status": "passed", "model_requests": requests.Load(), "queries": updates.Load(), "updated_responses": updated.Load(), "received_calls": receipts.Load(), "read_through": room.Members[0].ReadThrough, "teamx_turns": settled.Agent.TurnNumber, "dsh_turn_starts": starts, "dsh_turn_ends": ends, "logged_reminders": logged, "query_ms": durations, "result": diagnostic.Result.Text})
		})
	}
	report["rows"] = rows
	report["status"] = "passed"
}

func runningInputSessionEvidence(t *testing.T, dir string) (reminders, starts, ends int) {
	t.Helper()
	return inspectRunningSession(t, dir, nil)
}

func inspectRunningSession(t *testing.T, dir string, tools map[string]string) (reminders, starts, ends int) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(dir, "home", "sessions"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".jsonl.zstd") {
			return nil
		}
		// DSH appends separate zstd frames. Some Node versions decode only
		// the header frame, hiding the turn and input-update events.
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		decoder, err := zstd.NewReader(file, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
		if err != nil {
			return err
		}
		defer decoder.Close()
		scanner := bufio.NewScanner(decoder)
		scanner.Buffer(make([]byte, 4096), 2<<20)
		for scanner.Scan() {
			var event struct {
				Type string
				Data json.RawMessage
			}
			if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
				return err
			}
			switch event.Type {
			case "tool/result":
				if tools != nil {
					var m struct {
						Message struct {
							ToolCallID string
							Content    []struct{ Text string }
						}
					}
					if json.Unmarshal(event.Data, &m) != nil || len(m.Message.Content) != 1 || tools[m.Message.ToolCallID] != "" {
						return fmt.Errorf("unexpected session result")
					}
					tools[m.Message.ToolCallID] = m.Message.Content[0].Text
				}
			case "turn/start":
				starts++
			case "turn/end":
				ends++
			case "user/message":
				var m struct{ Source struct{ Kind string } }
				_ = json.Unmarshal(event.Data, &m)
				if m.Source.Kind == "teamx-input-update" {
					reminders++
				}
			}
		}
		return scanner.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return
}

func runningInputOutput(t *testing.T) string {
	t.Helper()
	out := os.Getenv("TEAMX_DSH_OUTPUT")
	if !filepath.IsAbs(out) {
		t.Fatal("fresh absolute TEAMX_DSH_OUTPUT required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	return out
}
func runningInputReport(t *testing.T, out string, report map[string]any) {
	t.Helper()
	if t.Failed() {
		report["status"] = "failed"
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(out, "report.json"), append(data, '\n'), 0600)
	}
	if err != nil {
		t.Error(err)
	}
}
func runningInputModel(t *testing.T) (dsh.ModelConfig, *dsh.Credential) {
	t.Helper()
	path := os.Getenv("TEAMX_INPUT_COMPARISON_CONFIG")
	cfg, err := loadStartupConfig(path, true)
	if err != nil || cfg.Models == nil {
		t.Fatal("configured default model required", err)
	}
	entry, err := cfg.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := newModelCredentials(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	key, err := credentials.get(entry.CredentialRef)
	if err != nil {
		t.Fatal(err)
	}
	return entry.materialize(), key
}

// The delivery gate uses the extracted executable for formal CLI calls too.
func runningInputCLI(t *testing.T) string {
	t.Helper()
	if release := os.Getenv("TEAMX_RUNNING_INPUT_RELEASE"); release != "" {
		return filepath.Join(release, "bin/teamx")
	}
	return productionFixtureCLI(t)
}
