//go:build e2e && darwin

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
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/testutil"
)

// Exercise managed handoffs separately from the detached writer probe.
// Only B can release that writer, after replacing the shared file.
func TestSerialWorkspaceHandoffRealDSH(t *testing.T) {
	if os.Getenv("TEAMX_DSH_WORKSPACE_HANDOFF") != "1" {
		t.Skip("opt-in installed DSH and local shell")
	}
	installation, err := testutil.InstalledDSH(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Log("DSH", installation.Version)
	t.Setenv("TEAMX_HANDOFF_MODEL_KEY", "local-fixture")
	cli := productionFixtureCLI(t)
	const foreground = "printf old > effect"
	for _, sample := range []struct{ name, command, lifecycle string }{
		{"text", "", "live"},
		{"foreground", foreground, "live"},
		{"foreground", foreground, "rotate"},
		{"foreground", foreground, "reopen"},
		{"detached", handoffWriter, "live"},
		{"detached", handoffWriter, "rotate"},
		{"detached", handoffWriter, "reopen"},
	} {
		t.Run(sample.name+"/"+sample.lifecycle, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			workspace := t.TempDir()
			dir := filepath.Join(t.TempDir(), "room")
			state := historyRoom(1, "Read this request and run the isolated handoff check.")
			state.InputLog = &roomLogRoot{Version: 1}
			state.Members[0].Runner.Profile = "A"
			state.Members = append(state.Members, MemberState{AgentID: "B", MembershipID: "generation-B", Runner: RunnerConfig{Kind: "dsh", Profile: "B"}})
			store, err := OpenStore(dir, state.RoomID)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.SaveRoom(state); err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}

			access, _, _ := accessFixture(t)
			access.disabled = true
			bindFixtureAccessSubject(access, humanCaller.ID)
			var serving atomic.Pointer[service]
			server := httptest.NewUnstartedServer(access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if svc := serving.Load(); svc != nil {
					svc.ServeHTTP(w, r)
				} else {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
			})))
			endpoint := "http://" + server.Listener.Addr().String()
			access.internal, access.public = endpoint, endpoint
			server.Start()
			defer server.Close()
			profiles := map[string]dshProfile{}
			for i, command := range []string{sample.command, handoffReader} {
				member := state.Members[i]
				id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
				model := httptest.NewServer(handoffModel(t, roomStreamRef(id), command))
				defer model.Close()
				profiles[member.Runner.Profile] = dshProfile{
					BinaryPath: installation.BinaryPath, BinaryArgs: installation.BinaryArgs,
					Workspace: workspace, Instructions: "Use only the isolated test directory.",
					Model: dsh.ModelConfig{Protocol: "openai-completions", ModelID: "fixture", BaseURL: model.URL + "/v1", APIKeyEnv: "TEAMX_HANDOFF_MODEL_KEY"},
				}
			}
			resources := newExecutionResources(executionResourceLimits{Sessions: 2})
			sessions := func(want int) {
				t.Helper()
				resources.mu.Lock()
				defer resources.mu.Unlock()
				if resources.sessions != want {
					t.Fatalf("sessions = %d, want %d", resources.sessions, want)
				}
			}
			openRoom := func() *service {
				t.Helper()
				svc, err := startService(dir, state.RoomID, serviceConfig{
					unifiedInputs: true, scheduling: schedulingSerial, persistentScheduling: true, access: access,
					endpoint: endpoint, cliPath: cli, inboxMode: "mcp", dshProfiles: profiles, executionResources: resources,
				}, func(s *service, snap RoomSnapshot) error {
					if err := s.loadMembers(snap); err != nil {
						return err
					}
					return s.attachMembers(snap)
				})
				if err != nil {
					t.Fatal(err)
				}
				serving.Store(svc)
				return svc
			}
			closeRoom := func() {
				t.Helper()
				if svc := serving.Swap(nil); svc != nil {
					closeCtx, stop := context.WithTimeout(context.Background(), 25*time.Second)
					defer stop()
					if err := svc.close(closeCtx); err != nil {
						t.Fatal(err)
					}
					sessions(0)
				}
			}
			svc := openRoom()
			defer closeRoom()
			wantSessions := 1
			for i, member := range state.Members {
				id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
				if _, err := svc.control(ctx, apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID}, "run"); err != nil {
					t.Fatal(err)
				}
				st := waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool {
					return !s.Active && (s.Error != "" || s.Agent != nil && s.Agent.TurnNumber > 0)
				})
				room, err := svc.store.LoadRoom()
				if err != nil || room.Members[i].ReadThrough != 1 || st.Error != "" || st.Agent == nil || st.Agent.TurnNumber != 1 || st.Agent.Turn == nil || st.Agent.Turn.Status != "completed" {
					t.Fatal(id.AgentID, "did not consume and finish", st.Error, err)
				}
				if i == 1 {
					sessions(wantSessions + 1)
					break
				}
				sessions(1)
				switch sample.lifecycle {
				case "reopen":
					closeRoom()
					svc = openRoom()
					wantSessions = 0
				case "rotate":
					rotated, err := svc.rotateSession(ctx, apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID})
					if err != nil || rotated.SessionGeneration == st.SessionGeneration {
						t.Fatal("rotation", err)
					}
					wantSessions = 0
				}
				sessions(wantSessions)
				if wantSessions == 0 {
					if err := dsh.CheckReset(filepath.Join(dir, "agents", member.MembershipID, st.SessionGeneration)); err != nil {
						t.Fatal(err)
					}
				}
				switch sample.command {
				case foreground:
					if b, err := os.ReadFile(filepath.Join(workspace, "effect")); err != nil || string(b) != "old" {
						t.Fatal("foreground write missing before handoff", err)
					}
				case handoffWriter:
					if _, err := os.Stat(filepath.Join(workspace, "ready")); err != nil {
						t.Fatal("detached writer did not start", err)
					}
				}
			}
			if _, err := os.Stat(filepath.Join(workspace, "observed")); err != nil {
				t.Fatal("B did not finish the file check", err)
			}
			if _, err := os.Stat(filepath.Join(workspace, "expired")); !os.IsNotExist(err) {
				t.Fatal("inconclusive writer lifetime", err)
			}
			data, err := os.ReadFile(filepath.Join(workspace, "effect"))
			if err != nil || string(data) != "new" {
				t.Fatalf("expected B's write alone, got %q (read error %v)", data, err)
			}
		})
	}
}

func handoffModel(t *testing.T, stream, command string) http.Handler {
	var requests atomic.Int32
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Model string
			Tools []struct{ Function struct{ Name string } }
		}
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&q) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		n := requests.Add(1)
		var tool string
		var args map[string]string
		switch n {
		case 1:
			for _, v := range q.Tools {
				if strings.HasSuffix(v.Function.Name, "inbox_read") {
					tool = v.Function.Name
				}
			}
			args = map[string]string{"stream_ref": stream}
		case 2:
			if command != "" {
				tool = "bash"
				args = map[string]string{"command": command, "description": "Check isolated workspace handoff"}
			}
		}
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
			b, _ := json.Marshal(map[string]any{"id": "probe", "object": "chat.completion.chunk", "model": q.Model, "choices": []any{choice}})
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
}

// The pipe lets the parent exit as soon as the new session is ready. Neither
// shell completion nor the absence of a late write proves process ownership.
const handoffWriter = `python3 -I - <<'PY'
import fcntl, os, time
r, w = os.pipe()
if os.fork():
    os.close(w)
    os._exit(0 if os.read(r, 1) else 1)
os.setsid()
with open(os.devnull, "r+b") as f:
    for fd in range(3):
        os.dup2(f.fileno(), fd)
ready = open("ready", "x")
fcntl.flock(ready, fcntl.LOCK_EX)
os.write(w, b"1")
until = time.monotonic() + 30
while os.path.exists("ready") and time.monotonic() < until:
    if os.path.exists("release"):
        with open("effect", "a") as f:
            f.write("late")
        break
    time.sleep(.01)
else:
    if os.path.exists("ready"):
        open("expired", "x").close()
PY`

// Wait for the writer to release its lock before sampling the effect. A
// fixture timeout must never count as a clean handoff.
const handoffReader = `python3 -I - <<'PY'
import fcntl
from pathlib import Path
Path("effect").write_text("new")
Path("release").touch()
if Path("ready").exists():
    with open("ready") as ready:
        fcntl.flock(ready, fcntl.LOCK_SH)
print(Path("effect").read_text())
Path("observed").touch()
PY`
