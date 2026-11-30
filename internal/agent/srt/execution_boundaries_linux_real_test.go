//go:build e2e && linux

package srt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

// These counters observe the existing contract; they never substitute a
// protocol terminal response for the production physical settlement barrier.
type boundaryExecution struct {
	agent.ExecutionFactory
	mu       sync.Mutex
	handle   agent.Execution
	barriers int
}
type boundaryHandle struct {
	agent.Execution
	owner *boundaryExecution
}

func (f *boundaryExecution) Start(ctx context.Context, r agent.ExecutionRequest, failed func(error)) (agent.Execution, error) {
	p, err := f.ExecutionFactory.Start(ctx, r, failed)
	if p == nil {
		return nil, err
	}
	f.mu.Lock()
	f.handle = p
	f.mu.Unlock()
	return &boundaryHandle{p, f}, err
}
func (p *boundaryHandle) WaitToolsStopped(ctx context.Context) error {
	p.owner.mu.Lock()
	p.owner.barriers++
	p.owner.mu.Unlock()
	return p.Execution.WaitToolsStopped(ctx)
}

// Explicit opt-in, pinned packages, synthetic model only, ordinary UID. The
// caller provides a new disposable runtime copied from a verified installation.
func TestLinuxExecutionBoundaries(t *testing.T) {
	base := os.Getenv("TEAMX_EXECUTION_RUNTIME_ROOT")
	if os.Getenv("TEAMX_EXECUTION_BOUNDARIES") != "1" {
		t.Skip("explicit isolated execution boundary acceptance required")
	}
	if os.Geteuid() == 0 || !strings.HasPrefix(base, "/root/luop/teamx/agent-runtime-") {
		t.Fatal("ordinary UID and dedicated runtime required")
	}
	root, rootErr := os.MkdirTemp(os.Getenv("TMPDIR"), "execution-boundaries-")
	if rootErr != nil {
		t.Fatal(rootErr)
	}
	defer func() {
		if !t.Failed() {
			_ = os.RemoveAll(root)
		}
	}()
	report := map[string]any{"status": "failed", "uid": os.Geteuid(), "real_dsh": true, "real_model": false, "root": root}
	defer func() {
		if !t.Failed() {
			report["status"] = "passed"
		}
		b, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(os.Getenv("TEAMX_EXECUTION_REPORT"), b, 0600); err != nil {
			t.Error(err)
		}
	}()
	results := map[string]any{}
	report["cases"] = results
	for _, route := range []string{"native", "srt"} {
		for _, scenario := range []string{"foreground", "background", "reparented", "fork-cancel", "subagent-complete", "subagent-cancel", "subagent-close", "close-fault"} {
			t.Run(route+"/"+scenario, func(t *testing.T) {
				caseRoot := filepath.Join(root, route, scenario)
				workspace := filepath.Join(caseRoot, "workspace")
				if err := os.MkdirAll(workspace, 0700); err != nil {
					t.Fatal(err)
				}
				row := map[string]any{"status": "failed", "containment": "fallback", "normal_turn_barriers": 0}
				results[route+"/"+scenario] = row
				var mu sync.Mutex
				issued := map[string]bool{}
				var tools []string
				var modelResults []string
				defer func() {
					mu.Lock()
					row["model_results"] = append([]string(nil), modelResults...)
					row["issued"] = issued
					mu.Unlock()
				}()
				// Reparent only after the observer has had several opportunities to
				// see the separate group. This does not claim sub-tick discovery.
				program := `import os,time
with open('pids','a') as f: f.write(str(os.getpid())+'\n')
open('ready','w').write('ready')
time.sleep(12)
open('late','w').write('late')
`
				if scenario == "subagent-complete" {
					program = "import os,time\nopen('pids','w').write(str(os.getpid()))\nopen('ready','w').write('ready')\ntime.sleep(.2)\nopen('completed','w').write('child')\n"
				}
				if scenario == "reparented" {
					program = `import os,time
if os.fork()==0:
 if os.fork()==0:
  os.setsid()
  previous=os.getppid()
  with open('pids','a') as f: f.write(str(os.getpid())+'\n')
  time.sleep(1)
  while os.getppid()==previous: time.sleep(.02)
  open('ready','w').write('reparented')
  time.sleep(12)
  open('late','w').write('late')
  os._exit(0)
 time.sleep(.6)
 os._exit(0)
os.wait()
time.sleep(30)
`
				}
				if scenario == "fork-cancel" {
					program = `import os,time,signal
signal.signal(signal.SIGTERM,signal.SIG_IGN)
with open('pids','a') as f: f.write(str(os.getpid())+'\n')
open('ready','w').write('forking')
end=time.monotonic()+12
while time.monotonic()<end:
 pid=os.fork()
 if pid==0:
  os.setsid()
  with open('pids','a') as f: f.write(str(os.getpid())+'\n')
  time.sleep(12)
  open('late','w').write('late')
  os._exit(0)
 time.sleep(.15)
open('late','w').write('late')
`
				}
				if err := os.WriteFile(filepath.Join(workspace, "work.py"), []byte(program), 0600); err != nil {
					t.Fatal(err)
				}
				model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Authorization") != "Bearer boundary-key" {
						w.WriteHeader(403)
						return
					}
					var req struct {
						Messages []struct {
							Role    string
							Content json.RawMessage
						}
						Tools []struct{ Function struct{ Name string } }
					}
					if json.NewDecoder(r.Body).Decode(&req) != nil {
						w.WriteHeader(400)
						return
					}
					last := ""
					for _, m := range req.Messages {
						if m.Role == "user" {
							last += string(m.Content)
						}
					}
					child := strings.Contains(last, "CHILD_BOUNDARY")
					who := "parent"
					if child {
						who = "child"
					}
					mu.Lock()
					for _, m := range req.Messages {
						if m.Role == "tool" {
							modelResults = append(modelResults, string(m.Content))
						}
					}
					for _, v := range req.Tools {
						tools = append(tools, v.Function.Name)
					}
					first := !issued[who] && !strings.Contains(last, "AFTER_BOUNDARY")
					issued[who] = true
					mu.Unlock()
					name := "bash"
					args := map[string]any{"command": "systemctl --user show-environment > containment.txt 2>&1; python3 work.py", "description": "Synthetic boundary tool"}
					if scenario == "background" || scenario == "reparented" {
						args["run_in_background"] = true
					}
					if strings.HasPrefix(scenario, "subagent-") && !child {
						name = "subagent"
						args = map[string]any{"description": "Boundary child task", "prompt": "CHILD_BOUNDARY: run the configured synthetic tool."}
						// Hold the parent model request until cancellation. The child
						// runs the real Bash tool, confirmed by its on-disk ready gate.
						if !first && scenario != "subagent-complete" && !strings.Contains(last, "AFTER_BOUNDARY") {
							<-r.Context().Done()
							return
						}
					}
					delta := map[string]any{"role": "assistant", "content": "BOUNDARY_DONE"}
					finish := "stop"
					if first {
						found := false
						for _, v := range req.Tools {
							found = found || v.Function.Name == name
						}
						if !found {
							t.Errorf("missing actual tool %s; available %v", name, req.Tools)
							w.WriteHeader(400)
							return
						}
						b, _ := json.Marshal(args)
						delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "boundary-" + who, "type": "function", "function": map[string]any{"name": name, "arguments": string(b)}}}}
						finish = "tool_calls"
					}
					w.Header().Set("Content-Type", "text/event-stream")
					for _, c := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
						b, _ := json.Marshal(map[string]any{"id": "boundary", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{c}})
						fmt.Fprintf(w, "data: %s\n\n", b)
					}
					fmt.Fprint(w, "data: [DONE]\n\n")
				}))
				defer model.Close()
				pin := func(path string) Artifact {
					hash, err := DigestPath(path)
					if err != nil {
						t.Fatal(err)
					}
					return Artifact{Path: path, SHA256: hash}
				}
				var execution agent.ExecutionFactory = dsh.NativeExecution()
				if route == "srt" {
					f := New(Config{Node: pin(base + "/node/bin/node"), Bwrap: pin(base + "/tools/usr/bin/bwrap"), Socat: pin(base + "/tools/usr/bin/socat"), Ripgrep: pin(base + "/tools/usr/bin/rg"), Runtime: pin(base + "/srt"), ReadOnly: []Artifact{pin(base + "/dsh")}, Endpoints: []string{model.URL}, PrivateRoots: []string{caseRoot}})
					if err := f.Check(t.Context()); err != nil {
						t.Fatal(err)
					}
					execution = f.ForSpace("boundary-user", "boundary-space")
				}
				trace := &boundaryExecution{ExecutionFactory: execution}
				// Preserve endpoint routing when wrapping the SRT factory.
				baseURL := model.URL + "/v1"
				if r, ok := execution.(agent.EndpointRouter); ok {
					var err error
					baseURL, err = r.RouteEndpoint(baseURL)
					if err != nil {
						t.Fatal(err)
					}
				}
				opts := dsh.Options{Execution: trace, ExecutionBinding: agent.ExecutionBinding{UserID: "boundary-user", SpaceID: "boundary-space", Generation: "state", MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "A", MembershipID: "member"}}, BinaryPath: base + "/node/bin/node", BinaryArgs: []string{base + "/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js"}, Artifact: dsh.Artifact{Source: "npm:@deepseek-ai/dsh", Version: "0.2.2-rc.1"}, Workspace: workspace, StateDir: caseRoot + "/state", Instructions: "Execute only the synthetic boundary test.", Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: baseURL, ModelID: "fixture", APIKeyEnv: "OPENAI_API_KEY"}, Credential: &dsh.Credential{Value: "boundary-key"}, Environment: []string{"PATH=" + base + "/node/bin:" + base + "/tools/usr/bin:/usr/bin:/bin", "HOME=" + caseRoot, "TMPDIR=" + workspace}, Permission: func(_ context.Context, r dsh.PermissionRequest) (string, error) {
					for _, o := range r.Options {
						if o.Kind == "allow_once" {
							return o.OptionID, nil
						}
					}
					return "", errors.New("allow_once required")
				}, Limits: dsh.Limits{HandshakeTimeout: 45 * time.Second, TurnTimeout: 45 * time.Second}}
				ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
				defer cancel()
				s, err := dsh.Open(ctx, opts)
				if err != nil {
					t.Fatal("open", err)
				}
				defer func() {
					closeCtx, stop := context.WithTimeout(context.Background(), 25*time.Second)
					defer stop()
					e := s.Close(closeCtx)
					row["final_close_error"] = fmt.Sprint(e)
					if !dsh.CleanupSettled(e) || dsh.CheckReset(opts.StateDir) != nil {
						t.Error("final close not physically settled", e)
					}
				}()
				turnCtx, stopTurn := context.WithCancel(ctx)
				defer stopTurn()
				type outcome struct {
					result dsh.TurnResult
					err    error
				}
				done := make(chan outcome, 1)
				go func() { v, e := s.Run(turnCtx, "START_BOUNDARY"); done <- outcome{v, e} }()
				deadline := time.Now().Add(30 * time.Second)
				for {
					if _, e := os.Stat(workspace + "/ready"); e == nil {
						break
					}
					if time.Now().After(deadline) {
						mu.Lock()
						row["tools"] = tools
						detail := fmt.Sprintf("results %v; issued %v", modelResults, issued)
						mu.Unlock()
						t.Fatal("real tool ready gate missing; " + detail)
					}
					time.Sleep(20 * time.Millisecond)
				}
				row["tool_started"] = true
				containment, e := os.ReadFile(workspace + "/containment.txt")
				if e != nil || !strings.Contains(string(containment), "Failed to connect to bus") {
					t.Fatal("fallback containment probe", string(containment), e)
				}
				row["user_manager_probe"] = strings.TrimSpace(string(containment))
				identities := map[string]string{}
				hostEntries, _ := os.ReadDir("/proc")
				for _, entry := range hostEntries {
					cwd, _ := os.Readlink("/proc/" + entry.Name() + "/cwd")
					if cwd != workspace {
						continue
					}
					stat, e := os.ReadFile("/proc/" + entry.Name() + "/stat")
					if e != nil {
						continue
					}
					_, rest, _ := strings.Cut(string(stat), ") ")
					fields := strings.Fields(rest)
					if len(fields) > 19 {
						identities[entry.Name()] = fields[19]
					}
				}
				if len(identities) == 0 {
					t.Fatal("no independent host process identity")
				}
				row["host_process_identities"] = identities
				if scenario == "background" || scenario == "reparented" || scenario == "subagent-complete" {
					select {
					case out := <-done:
						if out.err != nil || out.result.StopReason != "end_turn" {
							t.Fatal("normal background turn", out)
						}
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
					trace.mu.Lock()
					row["normal_turn_barriers"] = trace.barriers
					n := trace.barriers
					trace.mu.Unlock()
					if n != 0 {
						t.Fatal("normal end_turn unexpectedly requires empty tool set")
					}
					if _, e := os.Stat(workspace + "/late"); !os.IsNotExist(e) {
						t.Fatal("background job completed before close")
					}
					if scenario == "subagent-complete" {
						if _, e := os.Stat(workspace + "/completed"); e != nil {
							t.Fatal("child not complete", e)
						}
						row["child_completed"] = true
					} else {
						row["background_survived_end_turn"] = true
					}
				}
				start := time.Now()
				var closeErr error
				if scenario == "background" || scenario == "reparented" || scenario == "subagent-close" || scenario == "subagent-complete" || scenario == "close-fault" {
					if scenario == "close-fault" {
						stopFixtureProcess(t, base, opts.StateDir, "dsh")
					}
					closeErr = s.Close(ctx)
				} else {
					stopTurn()
				}
				if scenario != "background" && scenario != "reparented" && scenario != "subagent-complete" {
					select {
					case out := <-done:
						row["turn_error"] = fmt.Sprint(out.err)
						row["stop_reason"] = out.result.StopReason
					case <-ctx.Done():
						t.Fatal("turn did not settle")
					}
				}
				row["cancel_or_close_ms"] = time.Since(start).Milliseconds()
				if scenario == "foreground" {
					if _, e := s.Run(ctx, "AFTER_BOUNDARY"); e != nil {
						t.Fatal("foreground cancel cannot reuse", e)
					}
					row["same_session_reused"] = true
				}
				closeErr = errors.Join(closeErr, s.Close(ctx))
				row["close_error"] = fmt.Sprint(closeErr)
				if !dsh.CleanupSettled(closeErr) || dsh.CheckReset(opts.StateDir) != nil {
					t.Fatal("cleanup proof missing", closeErr)
				}
				row["reset_allowed"] = true
				row["resume_allowed"] = dsh.CheckResume(opts.StateDir) == nil
				// Wait beyond the delayed-write deadline, then independently check
				// the workload PIDs and all cwd/exe identities under this case root.
				time.Sleep(time.Until(start.Add(13 * time.Second)))
				if _, e := os.Stat(workspace + "/late"); !os.IsNotExist(e) {
					t.Fatal("late tool write after settlement")
				}
				pids, e := os.ReadFile(workspace + "/pids")
				if e != nil {
					t.Fatal(e)
				}
				row["namespace_pids"] = strings.Fields(string(pids))
				if scenario == "fork-cancel" && len(strings.Fields(string(pids))) < 2 {
					t.Error("cancellation did not overlap a forked child")
				}
				for pid, started := range identities {
					stat, e := os.ReadFile("/proc/" + pid + "/stat")
					if e != nil {
						continue
					}
					_, rest, _ := strings.Cut(string(stat), ") ")
					fields := strings.Fields(rest)
					if len(fields) > 19 && fields[19] == started && fields[0] != "Z" {
						t.Error("verified host process survived", pid)
					}
				}
				entries, _ := os.ReadDir("/proc")
				for _, entry := range entries {
					if _, e := strconv.Atoi(entry.Name()); e != nil {
						continue
					}
					for _, key := range []string{"exe", "cwd"} {
						v, e := os.Readlink("/proc/" + entry.Name() + "/" + key)
						if e == nil && strings.HasPrefix(v, caseRoot+"/") {
							t.Error("owned process survived", entry.Name(), key)
						}
					}
				}
				row["no_late_write"] = true
				row["physical_exit"] = !t.Failed()
				if !t.Failed() {
					row["status"] = "passed"
				}
			})
		}
	}
}
