//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Real UI, HTTP controls, scheduler, persistence and input owner; component
// model makes limits deterministic without remote platform or model calls.
func TestWorkContinuationBrowser(t *testing.T) {
	if os.Getenv("TEAMX_WORK_BROWSER") != "1" {
		t.Skip("opt-in Chromium W4 controls")
	}
	t.Setenv("USER", humanCaller.ID)
	out := imageRealOutput(t)
	m := testManager(t, filepath.Join(out, "rooms"), managerTestProfiles(t))
	m.config.unifiedInputs = true
	m.config.endpoint, m.config.cliPath = "http://127.0.0.1:1", os.Args[0]
	var clock atomic.Int64
	clock.Store(time.Now().UnixNano())
	var selected MemberIdentity
	m.factory = func(dir, roomID string, config serviceConfig) (*service, error) {
		config.unifiedInputs, config.persistentScheduling = true, true
		config.inboxMode = "cli" // Component model has no MCP client; real transports are covered separately.
		return startService(dir, roomID, config, func(s *service, state RoomSnapshot) error {
			if err := s.loadMembers(state); err != nil {
				return err
			}
			first := state.Members[0]
			selected = MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: first.AgentID, MembershipID: first.MembershipID}
			s.memberFactory = func(id MemberIdentity, runner RunnerConfig, restored *AgentSnapshot) actorx.Actor {
				member := s.newMember(id, runner, restored).(*MemberAgent)
				member.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
				b := member.Backend.(dshBackend)
				// Open uses the real per-generation credential setup. The component
				// calls the input owner directly and has no external transport.
				b.access, _, _ = accessFixture(t)
				b.open = func(context.Context, dsh.Options) (dshComponent, error) {
					return &adapterComponent{runPrompt: func(ctx context.Context, _ []dsh.ContentBlock) (dsh.TurnResult, error) {
						active, ok := s.store.activeSessions.Load(id)
						if !ok {
							return dsh.TurnResult{}, ErrIdentity
						}
						readInputStream(t, active.(*dshSession).input, "request", roomStreamRef(id), 20, true)
						return dsh.TurnResult{}, &dsh.StopError{Reason: "max_tokens"}
					}}, nil
				}
				member.Backend = b
				return member
			}
			return s.attachMembers(state)
		})
	}
	room := managerCreateWithMembers(t, m, "work-controls", 1)
	svc := openRoomOK(t, m, room, "open-work-controls")
	if response := managerHTTP(m, "/v1/send", apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: "original", Text: "Handle this isolated request."}); response.Code != http.StatusOK {
		t.Fatal(response.Code, response.Body.String())
	}
	if _, err := svc.control(t.Context(), apiRequest{AgentID: selected.AgentID, MembershipID: selected.MembershipID}, "run"); err != nil {
		t.Fatal(err)
	}
	target := svc.target(selected.MembershipID)
	first := waitMember(t, t.Context(), target, selected, func(s MemberStatus) bool { return !s.Active && s.WorkContinuation != nil })
	server := browserTestServer(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__work_state" {
			status, err := target.Call[MemberStatus](r.Context(), InspectMember{selected})
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			_ = json.NewEncoder(w).Encode(status)
			return
		}
		if r.URL.Path == "/__work_clock" {
			var q struct{ Seconds int64 }
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&q) != nil {
				http.Error(w, "bad clock", 400)
				return
			}
			clock.Add(int64(time.Duration(q.Seconds) * time.Second))
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		m.ServeHTTP(w, r)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/work_continuation_browser.cjs", server.URL, out, selected.MembershipID, selected.AgentID)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v\n%s", err, b)
	} else {
		t.Log(string(b))
	}
	final := inspectMember(t, t.Context(), target, selected)
	if final.WorkContinuation != nil || final.Active {
		t.Fatal("idle work was not stopped", final)
	}
	saved, err := svc.store.loadScheduling(selected)
	if err != nil || saved.UserStop == nil || saved.UserStop.WorkID != first.WorkContinuation.WorkID || saved.UserStop.Outcome != userStopConfirmed {
		t.Fatal(saved, err)
	}
}
