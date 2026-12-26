//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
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
	"github.com/go-aie/teamx/internal/agent/srt"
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
	for _, mode := range []string{"mcp-internal-retry", "mcp", "cli-restart", "instructions-upgrade"} {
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
				var lastTool json.RawMessage
				for _, m := range q.Messages {
					if strings.Contains(string(m.Content), "Input work continuation:") {
						continuation = true
						// Original-session resume retains earlier tool results.
						// Script only the remaining work in the current wake.
						tools = 0
					}
					if m.Role == "tool" {
						tools++
						lastTool = m.Content
					}
				}
				mu.Lock()
				traces = append(traces, map[string]any{"continuation": continuation, "tool_results": tools})
				mu.Unlock()
				if !independent && !continuation && tools >= 2 && mode != "instructions-upgrade" && (mode != "mcp-internal-retry" || failures.Load() < 2) {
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
				if mode == "instructions-upgrade" && !independent && !continuation && tools >= 2 {
					finish = "length"
				}
				if tools < 2 {
					name := "bash"
					args := map[string]any{"command": "printf committed >> effect.txt", "description": "Commit local acceptance effect once"}
					if continuation {
						command := "cat effect.txt"
						if tools == 1 {
							if !bytes.Contains(lastTool, []byte("committed")) {
								t.Errorf("original effect not verified by the continuation: %s", lastTool)
								http.Error(w, "unverified effect", http.StatusBadRequest)
								return
							}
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
							stream := roomStreamRef(MemberIdentity{RoomIdentity: id.RoomIdentity, AgentID: "B", MembershipID: "generation-B"})
							if mode == "cli-restart" {
								args = map[string]any{"command": `"$TEAMX_CLI" inbox read --stream ` + stream, "description": "Read independent member input"}
								name = "bash"
							} else {
								name = ""
								for _, tool := range q.Tools {
									if strings.HasSuffix(tool.Function.Name, "inbox_read") {
										name = tool.Function.Name
									}
								}
								args = map[string]any{"stream_ref": stream}
							}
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
				if err := execution.Check(t.Context()); err != nil {
					t.Fatal(err)
				}
				routed, err := execution.RouteEndpoint(endpoint)
				if err != nil {
					t.Fatal(err)
				}
				access.disabled, access.executionRequiresAuth, access.executionOrigin = false, true, routed
				report["srt"] = true
			}
			profile := dshProfile{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: workspace, Instructions: "Execute only the controlled local acceptance tools. Never send messages or use external platforms.", Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: upstream.URL + "/v1", ModelID: "fixture", APIKeyEnv: "TEAMX_WORK_FIXTURE_KEY"}}
			independentProfile := profile
			independentProfile.Model.ModelID = "independent"
			independentProfile.Workspace = filepath.Join(dir, "independent")
			if err := os.Mkdir(independentProfile.Workspace, 0700); err != nil {
				t.Fatal(err)
			}
			resources := newExecutionResources(executionResourceLimits{Sessions: 2})
			checkReleased := func() {
				t.Helper()
				resources.mu.Lock()
				defer resources.mu.Unlock()
				if resources.sessions != 0 || len(resources.users) != 0 || len(resources.spaces) != 0 {
					t.Error("Session capacity not returned after shutdown", resources.sessions)
				}
			}
			defer checkReleased()
			var opens atomic.Int32
			var oldDir string
			start := func() {
				var err error
				inboxMode := "mcp"
				if mode == "cli-restart" {
					inboxMode = "cli"
				}
				config := serviceConfig{unifiedInputs: true, persistentScheduling: true, access: access, endpoint: endpoint, cliPath: runningInputCLI(t), maxTurns: 16, inboxMode: inboxMode, dshTurnTimeout: 4 * time.Minute, dshProfiles: map[string]dshProfile{state.Members[0].Runner.Profile: profile, "independent": independentProfile}}
				config.executionResources = resources
				if execution != nil {
					config.execution = execution.ForSpace(access.space.OwnerUserID, access.space.SpaceID)
				}
				svc, err = startService(filepath.Join(dir, "room"), id.RoomID, config, func(s *service, state RoomSnapshot) error {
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
							open := dsh.Open
							if b.recover {
								open = dsh.Resume
							}
							session, err := open(ctx, opts)
							if err != nil {
								return nil, err
							}
							return session, nil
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
			if first.Agent.Turn.Status != "failed" || first.WorkContinuation == nil || first.WorkContinuation.AutoResumeAttempts != 0 || mode != "instructions-upgrade" && failures.Load() < 2 {
				t.Fatal("missing final upstream failure", first, failures.Load())
			}
			root := first.WorkContinuation.WorkID
			room, err := svc.store.LoadRoom()
			if err != nil || room.Members[0].ReadThrough != 1 {
				t.Fatal("failure preceded formal confirmation", room, err)
			}
			var oldEvidence, oldGuide []byte
			if mode == "cli-restart" || mode == "instructions-upgrade" {
				closeCtx, closeCancel := context.WithTimeout(context.Background(), 30*time.Second)
				err := svc.close(closeCtx)
				closeCancel()
				svc = nil
				if !backendCleanupSettled(err) {
					t.Fatal("restart before shutdown settled", err)
				}
				checkReleased()
				if mode == "cli-restart" {
					// Retain the independent exit receipt and the original workspace,
					// but make the native Session unavailable before reopening Room.
					for _, name := range []string{"backend.json", "home"} {
						if err := os.Rename(filepath.Join(oldDir, name), filepath.Join(dir, "original-"+name)); err != nil {
							t.Fatal(err)
						}
					}
					if dsh.CheckResume(oldDir) == nil || dsh.CheckReset(oldDir) != nil {
						t.Fatal("expected an unavailable Session with a settled process")
					}
				}
				if mode == "instructions-upgrade" {
					oldEvidence, err = os.ReadFile(filepath.Join(oldDir, "backend.json"))
					if err != nil {
						t.Fatal(err)
					}
					oldGuide, err = os.ReadFile(filepath.Join(oldDir, "home", "AGENTS.md"))
					if err != nil {
						t.Fatal(err)
					}
					guide := dshAgentGuide
					dshAgentGuide += "\nPublic instructions updated during isolated upgrade acceptance."
					defer func() { dshAgentGuide = guide }()
				}
				start()
				if mode == "instructions-upgrade" && (!svc.recovered[0].backendResume || svc.recovered[0].blocked != "") {
					t.Fatal("guide-only update did not preserve original Session admission", svc.recovered[0])
				}
				if err := svc.resumeMembers(ctx); err != nil {
					t.Fatal(err)
				}
			}
			done := waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 2 })
			wantRotation := mode != "instructions-upgrade"
			if done.Agent.Turn.Status != "completed" || done.Agent.Turn.WorkID != root || done.WorkContinuation != nil || (done.CurrentGeneration != first.CurrentGeneration) != wantRotation || opens.Load() != 2 {
				t.Fatal("real continuation failed", done, opens.Load())
			}
			if mode == "instructions-upgrade" {
				after, err := os.ReadFile(filepath.Join(oldDir, "backend.json"))
				// Successful original-session resume consumes the stopped marker;
				// the same live generation may update its runtime observations.
				// Its native identity/configuration and frozen guide stay intact.
				var beforeRef, afterRef struct {
					SessionID    string `json:"sessionId"`
					ConfigSHA256 string `json:"configSHA256"`
					BinarySHA256 string `json:"binarySHA256"`
					Workspace    string `json:"workspace"`
				}
				if err != nil || json.Unmarshal(oldEvidence, &beforeRef) != nil || json.Unmarshal(after, &afterRef) != nil || beforeRef != afterRef || beforeRef.SessionID == "" {
					t.Fatal("guide update replaced original Session or configuration", err)
				}
				guide, err := os.ReadFile(filepath.Join(oldDir, "home", "AGENTS.md"))
				if err != nil || !bytes.Equal(oldGuide, guide) {
					t.Fatal("guide update rewrote frozen instructions", err)
				}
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
			if err := readSnapshot(filepath.Join(svc.store.dir, "agents", id.MembershipID, "continuation.json"), &receipt, workContinuationBytes); err != nil || receipt.WorkID != root || receipt.AutoResumeAttempts != 1 || receipt.Closure == nil ||
				receipt.Origin.Execution.Generation != first.CurrentGeneration || receipt.CurrentExecution.Generation != done.CurrentGeneration ||
				receipt.Closure.Execution != receipt.CurrentExecution || receipt.Closure.EndKind != "end_turn" {
				t.Fatal(receipt, err)
			}
			room, err = svc.store.LoadRoom()
			if err != nil || room.Members[0].ReadThrough != 1 || room.LatestSeq != 1 {
				t.Fatal("changed consumption or unexpected publication", err)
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
