//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Real DSH/ACP, formal input/flush/confirmation, shell and owned process cleanup.
// Only the model upstream is scripted; all effects are inside a disposable workspace.
func TestWorkContinuationRealRuntimeFailure(t *testing.T) {
	if os.Getenv("TEAMX_WORK_RUNTIME_REAL") != "1" {
		t.Skip("opt-in real DSH with controlled local upstream")
	}
	cfg, err := loadStartupConfig(os.Getenv("TEAMX_INPUT_COMPARISON_CONFIG"), true)
	if err != nil || cfg.Runtime == nil {
		t.Fatal("configured DSH launcher required", err)
	}
	workAcceptanceLauncher(t, &cfg)
	out := imageRealOutput(t)
	report := map[string]any{"status": "failed", "real_dsh": true, "real_model": false, "external_platform_writes": 0}
	defer imageRealReport(t, out, report)
	t.Setenv("TEAMX_WORK_FIXTURE_KEY", "synthetic-work-continuation")
	rows := []map[string]any{}
	for _, mode := range []string{"mcp-internal-retry", "mcp", "cli-restart"} {
		t.Run(mode, func(t *testing.T) {
			dir := filepath.Join(out, mode)
			workspace := filepath.Join(dir, "workspace")
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			state := historyRoom(1, "Read this request, commit the local effect exactly once, then finish its remaining step.")
			state.InputLog = &roomLogRoot{Version: 1}
			state.Members = append(state.Members, MemberState{AgentID: "B", MembershipID: "generation-B", Runner: RunnerConfig{Kind: "dsh", Profile: "independent"}})
			id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: "A", MembershipID: "generation-A"}
			var mu sync.Mutex
			var traces []map[string]any
			var failures atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var q struct {
					Model    string
					Messages []struct {
						Role    string
						Content json.RawMessage
					}
					Tools []struct{ Function struct{ Name string } }
				}
				if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&q) != nil {
					http.Error(w, "unexpected upstream request", 400)
					return
				}
				independent := q.Model == "independent"
				continuation := false
				tools := 0
				for _, m := range q.Messages {
					if strings.Contains(string(m.Content), "Input work continuation:") {
						continuation = true
					}
					if m.Role == "tool" {
						tools++
					}
				}
				mu.Lock()
				traces = append(traces, map[string]any{"continuation": continuation, "tool_results": tools})
				mu.Unlock()
				if !independent && !continuation && tools >= 2 && (mode != "mcp-internal-retry" || failures.Load() < 2) {
					failures.Add(1)
					w.Header().Set("Content-Type", "application/json")
					if mode == "mcp-internal-retry" {
						w.WriteHeader(429)
					} else {
						w.WriteHeader(503)
					}
					fmt.Fprint(w, `{"error":{"message":"controlled upstream unavailable after confirmed input and local write","code":"service_unavailable"}}`)
					return
				}
				delta := map[string]any{"role": "assistant", "content": "WORK_CONTINUATION_DONE"}
				finish := "stop"
				if tools < 2 {
					name := "bash"
					args := map[string]any{"command": "printf committed >> effect.txt", "description": "Commit local acceptance effect once"}
					if continuation {
						command := "cat effect.txt"
						if tools == 1 {
							command = "printf finished >> subsequent.txt"
						}
						args = map[string]any{"command": command, "description": "Verify original effect and finish only the remaining step"}
					} else if tools == 0 {
						if mode != "cli-restart" {
							name = ""
							for _, tool := range q.Tools {
								if strings.HasSuffix(tool.Function.Name, "inbox_read") {
									name = tool.Function.Name
								}
							}
							if name == "" {
								http.Error(w, "missing formal inbox tool", 400)
								return
							}
							args = map[string]any{"stream_ref": roomStreamRef(id)}
						} else {
							args = map[string]any{"command": `"$TEAMX_CLI" inbox read --stream ` + roomStreamRef(id), "description": "Formally read the current human request"}
						}
					}
					if independent {
						if tools == 0 {
							args = map[string]any{"command": `"$TEAMX_CLI" inbox read --stream ` + roomStreamRef(MemberIdentity{RoomIdentity: id.RoomIdentity, AgentID: "B", MembershipID: "generation-B"}), "description": "Read independent member input"}
							name = "bash"
						} else {
							args = map[string]any{"command": "printf B >> independent.txt", "description": "Independent local effect"}
							name = "bash"
						}
					}
					encoded, _ := json.Marshal(args)
					delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("call-%v-%d", continuation, tools), "type": "function", "function": map[string]any{"name": name, "arguments": string(encoded)}}}}
					finish = "tool_calls"
				}
				w.Header().Set("Content-Type", "text/event-stream")
				for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
					data, _ := json.Marshal(map[string]any{"id": "controlled-work", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{choice}})
					fmt.Fprintf(w, "data: %s\n\n", data)
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer upstream.Close()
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
			access, _, _ := accessFixture(t)
			access.disabled = true
			bindFixtureAccessSubject(access, humanCaller.ID)
			var svc *service
			var serving atomic.Pointer[service]
			server := httptest.NewUnstartedServer(access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if current := serving.Load(); current != nil {
					current.ServeHTTP(w, r)
				} else {
					http.Error(w, "starting", 503)
				}
			})))
			endpoint := "http://" + server.Listener.Addr().String()
			access.internal, access.public = endpoint, endpoint
			server.Start()
			defer server.Close()
			profile := dshProfile{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: workspace, Instructions: "Execute only the controlled local acceptance tools. Never send messages or use external platforms.", Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: upstream.URL + "/v1", ModelID: "fixture", APIKeyEnv: "TEAMX_WORK_FIXTURE_KEY"}}
			independentProfile := profile
			independentProfile.Model.ModelID = "independent"
			independentProfile.Workspace = filepath.Join(dir, "independent")
			if err := os.Mkdir(independentProfile.Workspace, 0700); err != nil {
				t.Fatal(err)
			}
			var opens atomic.Int32
			var oldDir string
			start := func() {
				var err error
				inboxMode := "mcp"
				if mode == "cli-restart" {
					inboxMode = "cli"
				}
				svc, err = startService(filepath.Join(dir, "room"), id.RoomID, serviceConfig{unifiedInputs: true, persistentScheduling: true, access: access, endpoint: endpoint, cliPath: productionFixtureCLI(t), maxTurns: 16, inboxMode: inboxMode, dshTurnTimeout: 4 * time.Minute, dshProfiles: map[string]dshProfile{state.Members[0].Runner.Profile: profile, "independent": independentProfile}}, func(s *service, state RoomSnapshot) error {
					if err := s.loadMembers(state); err != nil {
						return err
					}
					s.memberFactory = func(id MemberIdentity, runner RunnerConfig, restored *AgentSnapshot) actorx.Actor {
						m := s.newMember(id, runner, restored).(*MemberAgent)
						if id.AgentID != "A" {
							return m
						}
						b := m.Backend.(dshBackend)
						b.open = func(ctx context.Context, opts dsh.Options) (dshComponent, error) {
							if opens.Add(1) > 1 {
								if err := dsh.CheckReset(oldDir); err != nil {
									return nil, fmt.Errorf("replacement before old execution settlement: %w", err)
								}
							} else {
								oldDir = opts.StateDir
							}
							return dsh.Open(ctx, opts)
						}
						m.Backend = b
						return m
					}
					return s.attachMembers(state)
				})
				if err != nil {
					t.Fatal(err)
				}
				serving.Store(svc)
			}
			defer func() {
				if svc != nil {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					if err := svc.close(ctx); err != nil {
						t.Error(err)
					}
				}
			}()
			start()
			if _, err := svc.control(t.Context(), apiRequest{AgentID: "B", MembershipID: "generation-B"}, "run"); err != nil {
				t.Fatal(err)
			}
			otherID := MemberIdentity{RoomIdentity: id.RoomIdentity, AgentID: "B", MembershipID: "generation-B"}
			independent := waitMember(t, t.Context(), svc.target(otherID.MembershipID), otherID, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 1 })
			if independent.Agent.Turn.Status != "completed" {
				t.Fatal(independent)
			}
			if _, err := svc.control(t.Context(), apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID}, "run"); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			first := waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 1 })
			if mode == "mcp-internal-retry" {
				if first.Agent.Turn.Status != "completed" || first.WorkContinuation != nil || failures.Load() != 2 || opens.Load() != 1 {
					t.Fatal("internal request retry escaped its original TeamX turn", first, failures.Load(), opens.Load())
				}
				room, err := svc.store.LoadRoom()
				if err != nil || room.Members[0].ReadThrough != 1 {
					t.Fatal("retry preceded confirmed delivery", room, err)
				}
				effect, err := os.ReadFile(filepath.Join(workspace, "effect.txt"))
				if err != nil || string(effect) != "committed" {
					t.Fatal("internal retry repeated the tool", string(effect), err)
				}
				var receipt workContinuation
				if err := readSnapshot(filepath.Join(svc.store.dir, "agents", id.MembershipID, "continuation.json"), &receipt, workContinuationBytes); err != nil || receipt.WorkID != first.Agent.Turn.WorkID || receipt.AutoResumeAttempts != 0 || receipt.Closure == nil || receipt.CurrentExecution != receipt.Origin.Execution {
					t.Fatal(receipt, err)
				}
				other := inspectMember(t, ctx, svc.target(otherID.MembershipID), otherID)
				if other.Agent.TurnNumber != 1 {
					t.Fatal("internal retry revived another member", other)
				}
				mu.Lock()
				trace := append([]map[string]any(nil), traces...)
				mu.Unlock()
				rows = append(rows, map[string]any{"case": mode, "status": "passed", "done": first, "upstream_failures": failures.Load(), "opens": opens.Load(), "closure": receipt, "model_requests": trace, "effect": string(effect), "same_root_turn_and_session": true, "independent_business_unchanged": true})
				report["cases"] = rows
				return
			}
			if first.Agent.Turn.Status != "failed" || first.WorkContinuation == nil || first.WorkContinuation.AutoResumeAttempts != 0 || failures.Load() < 2 {
				t.Fatal("missing final upstream failure", first, failures.Load())
			}
			root := first.WorkContinuation.WorkID
			room, err := svc.store.LoadRoom()
			if err != nil || room.Members[0].ReadThrough != 1 {
				t.Fatal("failure preceded formal confirmation", room, err)
			}
			if mode == "cli-restart" {
				closeCtx, closeCancel := context.WithTimeout(context.Background(), 30*time.Second)
				err := svc.close(closeCtx)
				closeCancel()
				svc = nil
				if !backendCleanupSettled(err) {
					t.Fatal("restart before shutdown settled", err)
				}
				start()
				if err := svc.resumeMembers(ctx); err != nil {
					t.Fatal(err)
				}
			}
			done := waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 2 })
			if done.Agent.Turn.Status != "completed" || done.Agent.Turn.WorkID != root || done.WorkContinuation != nil || done.CurrentGeneration == first.CurrentGeneration || opens.Load() != 2 {
				t.Fatal("real continuation failed", done, opens.Load())
			}
			effect, err := os.ReadFile(filepath.Join(workspace, "effect.txt"))
			if err != nil || string(effect) != "committed" {
				t.Fatal("missing or repeated original write", string(effect), err)
			}
			remaining, err := os.ReadFile(filepath.Join(workspace, "subsequent.txt"))
			if err != nil || string(remaining) != "finished" {
				t.Fatal("remaining step failed", string(remaining), err)
			}
			var receipt workContinuation
			if err := readSnapshot(filepath.Join(svc.store.dir, "agents", id.MembershipID, "continuation.json"), &receipt, workContinuationBytes); err != nil || receipt.WorkID != root || receipt.AutoResumeAttempts != 1 || receipt.Closure == nil {
				t.Fatal(receipt, err)
			}
			other := inspectMember(t, t.Context(), svc.target(otherID.MembershipID), otherID)
			independentEffect, err := os.ReadFile(filepath.Join(independentProfile.Workspace, "independent.txt"))
			if err != nil || string(independentEffect) != "B" || other.Agent.TurnNumber != 1 {
				t.Fatal("independent business revived", other, string(independentEffect), err)
			}
			mu.Lock()
			trace := append([]map[string]any(nil), traces...)
			mu.Unlock()
			rows = append(rows, map[string]any{"case": mode, "status": "passed", "first": first, "done": done, "upstream_failures": failures.Load(), "opens": opens.Load(), "closure": receipt, "model_requests": trace, "effect": string(effect), "subsequent": string(remaining), "old_process_settled_before_open": true, "independent_business_unchanged": true})
			report["cases"] = rows
		})
	}
	if !t.Failed() {
		report["status"] = "passed"
	}
}
