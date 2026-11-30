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
	"syscall"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Two simultaneous real Sessions, fixed windows and no external model/load.
// The launcher traces execve to count ps calls in these timestamped windows.
func TestLinuxExecutionObservationLoad(t *testing.T) {
	base := os.Getenv("TEAMX_EXECUTION_RUNTIME_ROOT")
	if os.Getenv("TEAMX_EXECUTION_LOAD") != "1" {
		t.Skip("explicit observation load acceptance required")
	}
	if os.Geteuid() == 0 || !strings.HasPrefix(base, "/root/luop/teamx/agent-runtime-") {
		t.Fatal("ordinary UID and disposable runtime required")
	}
	root := t.TempDir()
	report := map[string]any{"status": "failed", "root": root, "sessions": 2, "window_ms": 2000}
	defer func() {
		if !t.Failed() {
			report["status"] = "passed"
		}
		b, _ := json.MarshalIndent(report, "", "  ")
		if e := os.WriteFile(os.Getenv("TEAMX_EXECUTION_REPORT"), b, 0600); e != nil {
			t.Error(e)
		}
	}()
	metrics := func() map[string]int64 {
		var own, children syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &own)
		_ = syscall.Getrusage(syscall.RUSAGE_CHILDREN, &children)
		m := map[string]int64{"at_ns": time.Now().UnixNano(), "self_cpu_us": own.Utime.Nano()/1000 + own.Stime.Nano()/1000, "reaped_children_cpu_us": children.Utime.Nano()/1000 + children.Stime.Nano()/1000, "in_blocks": own.Inblock + children.Inblock, "out_blocks": own.Oublock + children.Oublock}
		data, _ := os.ReadFile("/proc/self/io")
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 2 {
				n, _ := strconv.ParseInt(fields[1], 10, 64)
				m[strings.TrimSuffix(fields[0], ":")] = n
			}
		}
		return m
	}
	for _, route := range []string{"native", "srt"} {
		var mu sync.Mutex
		issued := map[string]bool{}
		model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Messages []struct {
					Role    string
					Content json.RawMessage
				}
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil {
				w.WriteHeader(400)
				return
			}
			key := r.Header.Get("Authorization")
			mu.Lock()
			first := !issued[key]
			issued[key] = true
			mu.Unlock()
			delta := map[string]any{"role": "assistant", "content": "LOAD_DONE"}
			finish := "stop"
			if first {
				b, _ := json.Marshal(map[string]any{"command": "printf ready > ready; sleep 30; printf late > late", "description": "Synthetic scan load"})
				delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "load", "type": "function", "function": map[string]any{"name": "bash", "arguments": string(b)}}}}
				finish = "tool_calls"
			}
			w.Header().Set("Content-Type", "text/event-stream")
			for _, c := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
				b, _ := json.Marshal(map[string]any{"id": "load", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{c}})
				fmt.Fprintf(w, "data: %s\n\n", b)
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		func() {
			defer model.Close()
			pin := func(path string) Artifact {
				hash, e := DigestPath(path)
				if e != nil {
					t.Fatal(e)
				}
				return Artifact{Path: path, SHA256: hash}
			}
			var f agent.ExecutionFactory = dsh.NativeExecution()
			if route == "srt" {
				factory := New(Config{Node: pin(base + "/node/bin/node"), Bwrap: pin(base + "/tools/usr/bin/bwrap"), Socat: pin(base + "/tools/usr/bin/socat"), Ripgrep: pin(base + "/tools/usr/bin/rg"), Runtime: pin(base + "/srt"), ReadOnly: []Artifact{pin(base + "/dsh")}, Endpoints: []string{model.URL}, PrivateRoots: []string{root}})
				if e := factory.Check(t.Context()); e != nil {
					t.Fatal(e)
				}
				f = factory.ForSpace("load-user", "load-space")
			}
			var sessions []*dsh.Session
			var options []dsh.Options
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			defer func() {
				for _, s := range sessions {
					if e := s.Close(context.Background()); !dsh.CleanupSettled(e) {
						t.Error(e)
					}
				}
			}()
			for n := range 2 {
				work := filepath.Join(root, route, strconv.Itoa(n), "workspace")
				if e := os.MkdirAll(work, 0700); e != nil {
					t.Fatal(e)
				}
				opts := dsh.Options{Execution: f, ExecutionBinding: agent.ExecutionBinding{UserID: "load-user", SpaceID: "load-space", Generation: "state", MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: strconv.Itoa(n), MembershipID: "member"}}, BinaryPath: base + "/node/bin/node", BinaryArgs: []string{base + "/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js"}, Workspace: work, StateDir: filepath.Dir(work) + "/state", Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: model.URL + "/v1", ModelID: "fixture", APIKeyEnv: "OPENAI_API_KEY"}, Credential: &dsh.Credential{Value: "load-" + strconv.Itoa(n)}, Environment: []string{"PATH=" + base + "/node/bin:" + base + "/tools/usr/bin:/usr/bin:/bin", "HOME=" + filepath.Dir(work), "TMPDIR=" + work}, Permission: func(_ context.Context, r dsh.PermissionRequest) (string, error) {
					for _, o := range r.Options {
						if o.Kind == "allow_once" {
							return o.OptionID, nil
						}
					}
					return "", errors.New("allow_once required")
				}, Limits: dsh.Limits{HandshakeTimeout: 45 * time.Second}}
				s, e := dsh.Open(ctx, opts)
				if e != nil {
					t.Fatal(e)
				}
				sessions = append(sessions, s)
				options = append(options, opts)
			}
			windows := map[string]any{}
			report[route] = windows
			measure := func(name string, fn func()) {
				before := metrics()
				fn()
				after := metrics()
				delta := map[string]int64{}
				for k, v := range after {
					delta[k] = v - before[k]
				}
				windows[name] = map[string]any{"start_ns": before["at_ns"], "end_ns": after["at_ns"], "delta": delta}
			}
			measure("idle", func() { time.Sleep(2 * time.Second) })
			var stops []context.CancelFunc
			done := make(chan error, 2)
			for _, s := range sessions {
				turn, stop := context.WithCancel(ctx)
				stops = append(stops, stop)
				go func() { _, e := s.Run(turn, "LOAD"); done <- e }()
			}
			defer func() {
				for _, stop := range stops {
					stop()
				}
			}()
			for _, opts := range options {
				deadline := time.Now().Add(25 * time.Second)
				for {
					if _, e := os.Stat(opts.Workspace + "/ready"); e == nil {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("tool did not start")
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			measure("tools", func() { time.Sleep(2 * time.Second) })
			measure("cancel_cleanup", func() {
				for _, stop := range stops {
					stop()
				}
				for range sessions {
					select {
					case e := <-done:
						if !errors.Is(e, context.Canceled) {
							t.Error("cancel", e)
						}
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
				}
				for _, s := range sessions {
					if e := s.Close(ctx); !dsh.CleanupSettled(e) {
						t.Error(e)
					}
				}
			})
			for _, opts := range options {
				if dsh.CheckReset(opts.StateDir) != nil {
					t.Error("missing reset proof")
				}
				if _, e := os.Stat(opts.Workspace + "/late"); !os.IsNotExist(e) {
					t.Error("late write")
				}
			}
		}()
	}
}
