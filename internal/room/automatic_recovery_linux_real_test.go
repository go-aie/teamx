//go:build e2e && linux

package room

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
)

// This seam injects observation loss into the selected execution's existing
// failure callback. All launches, cancellation, tools and Stop remain real.
// The second launch runs the pinned DSH with an invalid CLI option, producing
// a real pre-handshake process exit and EOF through the real SRT transport.
type recoveryFaultExecution struct {
	*srt.Factory
	mu            sync.Mutex
	starts, stops int
	fail          func(error)
	violations    []string
}

func (f *recoveryFaultExecution) Start(ctx context.Context, r agent.ExecutionRequest, failed func(error)) (agent.Execution, error) {
	if r.Binding.AgentID != "A" {
		return f.Factory.Start(ctx, r, failed)
	}
	f.mu.Lock()
	f.starts++
	n := f.starts
	if f.stops != n-1 {
		f.violations = append(f.violations, "launch overlapped unsettled generation")
	}
	if n == 1 {
		f.fail = failed
	}
	f.mu.Unlock()
	if n == 2 {
		r.Args = append(append([]string(nil), r.Args...), "--teamx-recovery-probe-invalid-option")
	}
	p, err := f.Factory.Start(ctx, r, failed)
	if p == nil {
		return nil, err
	}
	return &recoveryFaultHandle{Execution: p, stopped: sync.OnceFunc(func() { f.mu.Lock(); f.stops++; f.mu.Unlock() })}, err
}

type recoveryFaultHandle struct {
	agent.Execution
	stopped func()
}

func (p *recoveryFaultHandle) Stop(grace time.Duration) { p.Execution.Stop(grace); p.stopped() }

func TestLinuxSRTAutomaticRecoveryAfterFreshOpenEOF(t *testing.T) {
	base := os.Getenv("TEAMX_EXECUTION_RUNTIME_ROOT")
	if base == "" {
		t.Skip("explicit disposable runtime root required")
	}
	if os.Geteuid() == 0 || !strings.HasPrefix(base, "/root/luop/teamx/agent-runtime-") {
		t.Fatal("ordinary UID and dedicated runtime required")
	}
	state := historyRoom(0, "")
	state.Members = append(state.Members, MemberState{AgentID: "B", MembershipID: "generation-B", Runner: state.Members[0].Runner})
	h := newRoomHarnessWithTimeout(t, state, nil, 4*time.Minute)
	report := map[string]any{"status": "failed", "real_dsh": true, "real_srt": true, "real_model": false, "uid": os.Geteuid(), "root": h.store.dir, "fault_injection": "execution observation callback; real DSH invalid option on second open"}
	defer func() {
		if !t.Failed() {
			report["status"] = "passed"
		}
		b, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(os.Getenv("TEAMX_EXECUTION_REPORT"), b, 0600); err != nil {
			t.Error(err)
		}
	}()
	var interrupted atomic.Bool
	var modelMu sync.Mutex
	requests := map[string]int{}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer synthetic-")
		if r.URL.Path != "/v1/chat/completions" || key != "A" && key != "B" {
			w.WriteHeader(403)
			return
		}
		var req struct{ Messages []struct{ Role string } }
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			w.WriteHeader(400)
			return
		}
		modelMu.Lock()
		requests[key]++
		n := requests[key]
		modelMu.Unlock()
		finish := "stop"
		delta := map[string]any{"role": "assistant", "content": "RECOVERY_DONE"}
		lastUser, lastTool := -1, -1
		for i, m := range req.Messages {
			if m.Role == "user" {
				lastUser = i
			}
			if m.Role == "tool" {
				lastTool = i
			}
		}
		if lastTool < lastUser {
			command := "printf B >> independent.txt"
			if key == "A" {
				command = "printf committed >> business.txt"
				if !interrupted.Load() {
					command = "systemctl --user show-environment > containment.txt 2>&1; printf ready > interrupted.ready; sleep 30; printf late > interrupted.late"
				}
			}
			args, _ := json.Marshal(map[string]string{"command": command, "description": "Synthetic recovery acceptance"})
			delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("probe-%s-%d", key, n), "type": "function", "function": map[string]any{"name": "bash", "arguments": string(args)}}}}
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
			b, _ := json.Marshal(map[string]any{"id": "probe", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{c}})
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)
	pin := func(path string) srt.Artifact {
		t.Helper()
		hash, err := srt.DigestPath(path)
		if err != nil {
			t.Fatal(err)
		}
		return srt.Artifact{Path: path, SHA256: hash}
	}
	f := &recoveryFaultExecution{Factory: srt.New(srt.Config{Node: pin(base + "/node/bin/node"), Bwrap: pin(base + "/tools/usr/bin/bwrap"), Socat: pin(base + "/tools/usr/bin/socat"), Ripgrep: pin(base + "/tools/usr/bin/rg"), Runtime: pin(base + "/srt"), ReadOnly: []srt.Artifact{pin(base + "/dsh"), pin(base + "/teamx")}, Endpoints: []string{model.URL}, PrivateRoots: []string{h.store.dir}})}
	if err := f.Check(h.ctx); err != nil {
		t.Fatal("isolated SRT startup verification", err)
	}
	f.Factory = f.Factory.ForSpace("synthetic-user", "synthetic-space").(*srt.Factory)
	access := &serverAccess{
		space:      SpaceContext{SpaceID: "synthetic-space", OwnerUserID: "synthetic-user", RuntimeEpoch: "acceptance-epoch"},
		identity:   &personalRegistration{User: User{ID: "synthetic-user", Status: "active", AuthVersion: 1}, Space: SpaceRecord{ID: "synthetic-space", OwnerUserID: "synthetic-user", Status: "active"}},
		executions: map[[32]byte]executionBinding{},
	}
	svc := &service{ctx: h.ctx, store: h.store, room: h.addr, info: ServiceInfo{RoomIdentity: h.id}, targets: map[string]actorx.Addr{}, dshProfiles: map[string]dshProfile{"fixture-ignore": {}}}
	addresses := map[string]actorx.Addr{}
	ids := map[string]MemberIdentity{}
	for _, key := range []string{"A", "B"} {
		id := h.memberID(key, "generation-"+key)
		ids[key] = id
		workspace := filepath.Join(h.store.dir, "workspace-"+key)
		if err := os.Mkdir(workspace, 0700); err != nil {
			t.Fatal(err)
		}
		opts := adapterOptions(h.store, id)
		opts.CLIPath = base + "/teamx"
		opts.CLIEnv[0] = "TEAMX_ENDPOINT=" + model.URL
		b := newSessionBackend(h.store)
		b.execution = f
		b.access, b.ownerUserID = access, "synthetic-user"
		b.profile = dshProfile{BinaryPath: base + "/node/bin/node", BinaryArgs: []string{base + "/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js"}, Artifact: dsh.Artifact{Source: "npm:@deepseek-ai/dsh", Version: "0.2.2-rc.1"}, Workspace: workspace, Instructions: "Execute only the synthetic acceptance tools.", Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: model.URL + "/v1", ModelID: "fixture", APIKeyEnv: "TEAMX_FIXTURE_KEY"}}
		b.environment = []string{"TEAMX_FIXTURE_KEY=synthetic-" + key, "PATH=" + base + "/node/bin:" + base + "/tools/usr/bin:/usr/bin:/bin"}
		addr, err := h.spawn(&MemberAgent{Options: opts, Store: h.store, Room: h.addr, Backend: b, SessionMaxTurns: 16, RequestRecovery: svc.requestMemberRecovery})
		if err != nil {
			t.Fatal(err)
		}
		addresses[key] = addr
		svc.setTarget(id.MembershipID, addr)
	}
	// Run B first, then verify its exact Session survives A's whole failure chain.
	controlMember(t, h, addresses["B"], ids["B"], "run", UnreadChanged{MemberIdentity: ids["B"]}, false, false)
	automaticPost(t, h, addresses["B"], ids["B"], 1)
	bBefore := waitMember(t, h.ctx, addresses["B"], ids["B"], func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 1 })
	if bBefore.Error != "" {
		t.Fatal("independent member failed", bBefore)
	}
	t.Log("independent member completed its first real tool turn")
	input := UnreadChanged{MemberIdentity: ids["A"], Revision: 1, LatestSeq: 1, NewestUnreadSeq: 1, UnreadCount: 1}
	controlMember(t, h, addresses["A"], ids["A"], "run", input, false, false)
	// The same unread input remains available; no business action is replayed.
	deadline := time.Now().Add(45 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(h.store.dir, "workspace-A/interrupted.ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("real foreground tool did not start", inspectMember(t, h.ctx, addresses["A"], ids["A"]))
		}
		time.Sleep(50 * time.Millisecond)
	}
	interrupted.Store(true)
	containment, err := os.ReadFile(filepath.Join(h.store.dir, "workspace-A/containment.txt"))
	if err != nil || !strings.Contains(string(containment), "Failed to connect to bus") {
		t.Fatal("expected fallback containment without a sandbox user manager", string(containment), err)
	}
	report["containment_mode"], report["user_manager_probe"] = "fallback", strings.TrimSpace(string(containment))
	t.Log("foreground tool started; injecting continuous observation failure")
	f.mu.Lock()
	fail := f.fail
	f.mu.Unlock()
	if fail == nil {
		t.Fatal("missing execution owner")
	}
	fail(fmt.Errorf("%w: cannot inspect owned DSH processes: continuous synthetic timeout", dsh.ErrUnavailable))
	var second MemberStatus
	deadline = time.Now().Add(90 * time.Second)
	for {
		second = inspectMember(t, h.ctx, addresses["A"], ids["A"])
		if !second.Active && second.Agent.TurnNumber == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fresh-open failure missing", second)
		}
		time.Sleep(50 * time.Millisecond)
	}
	report["fresh_open_failure"] = second
	t.Log("new generation failed to open; checking its recovery deadline")
	if second.Status != "recovering" || second.SessionRecovery == nil || second.SessionRecovery.Attempts != 1 || !strings.Contains(second.SessionRecovery.Error, "ACP transport EOF") || !second.SessionRecovery.NextAt.After(time.Now()) {
		t.Fatal("real fresh-open EOF did not schedule recovery", second)
	}
	last := waitMember(t, h.ctx, addresses["A"], ids["A"], func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 3 })
	if last.Error != "" || last.SessionRecovery != nil || last.Agent.Turn.Status != "completed" || last.SessionTurns.Total != 3 {
		t.Fatal("real recovery did not complete", last)
	}
	t.Log("automatic recovery completed after the real fresh-open EOF")
	// Deliver new input to B's original Session after A recovered.
	automaticPost(t, h, addresses["B"], ids["B"], 2)
	bAfter := waitMember(t, h.ctx, addresses["B"], ids["B"], func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 2 })
	if bAfter.Error != "" || bAfter.SessionGeneration != bBefore.SessionGeneration || bAfter.Rotation != nil {
		t.Fatal("A recovery disrupted B", bAfter)
	}
	// Wait beyond the interrupted tool's delayed-write deadline.
	time.Sleep(31 * time.Second)
	if data, err := os.ReadFile(filepath.Join(h.store.dir, "workspace-A/business.txt")); err != nil || string(data) != "committed" {
		t.Fatal("missing or duplicate business write", string(data), err)
	}
	if _, err := os.Stat(filepath.Join(h.store.dir, "workspace-A/interrupted.late")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("interrupted execution wrote late", err)
	}
	if data, err := os.ReadFile(filepath.Join(h.store.dir, "workspace-B/independent.txt")); err != nil || string(data) != "BB" {
		t.Fatal("independent member stopped", string(data), err)
	}
	f.mu.Lock()
	report["starts"], report["settled_before_final_close"], report["overlap_violations"] = f.starts, f.stops, f.violations
	safe := f.starts == 3 && f.stops == 2 && len(f.violations) == 0
	f.mu.Unlock()
	if !safe {
		t.Fatal("generation settlement mismatch", report)
	}
	for _, key := range []string{"A", "B"} {
		if err := addresses[key].Stop(nil); err != nil {
			t.Fatal(err)
		}
		exit, err := addresses[key].Wait(h.ctx)
		if err != nil || !backendCleanupSettled(exit.Reason) {
			t.Fatal("final execution did not settle", exit, err)
		}
	}
	report["no_late_write"], report["single_business_commit"], report["independent_member_survived"], report["final_settlement"] = true, true, true, true
	report["final_status"] = last
}
