//go:build integration || e2e

package room

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

// The second member needs both the serial Room turn and the only Session.
// Keep the first executor blocked through shutdown, so no exit can help.
func TestRemoteGroupDeviceRevocation(t *testing.T) {
	for _, window := range []string{"before_send", "published"} {
		t.Run(window, func(t *testing.T) { testRemoteGroupDeviceRevocation(t, window == "published") })
	}
}

func testRemoteGroupDeviceRevocation(t *testing.T, published bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ready := make(chan link.Job, 1)
	execute := func(use context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		var zero agent.TurnResult
		page, err := send(use, link.Event{Kind: "inbox_read", Call: j.Call, Input: fmt.Sprintf(`{"stream_ref":%q}`, roomStreamRef(j.Binding.MemberIdentity))})
		if err != nil || page.Page == nil {
			t.Error("page", err, page.Failure)
			return zero, ErrIdentity
		}
		if r, err := send(use, link.Event{Kind: "proof", Call: j.Call, Body: page.Page.Body}); err != nil || r.Failure != "" {
			t.Error("proof", err, r.Failure)
			return zero, ErrIdentity
		}
		first := j.Binding.AgentID == "Alice"
		if !first || published {
			r, err := send(use, link.Event{Kind: "cli", Call: "answer", Args: []string{"send"}, Input: fmt.Sprintf(`{"text":%q}`, j.Binding.AgentID)})
			if err != nil || r.Failure != "" {
				t.Error("send", err, r.Failure)
				return zero, ErrIdentity
			}
		}
		if first {
			ready <- j
			<-ctx.Done()
			return zero, ctx.Err()
		}
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	scope := link.Scope{Account: humanCaller.ID, Space: "private", Execution: true, PerCollaboration: true}
	m := directTestManager(t, t.TempDir(), nil)
	a := workerTestAccess(t.TempDir(), scope)
	a.executions = make(map[[32]byte]executionBinding)
	m.config.access, m.config.unifiedInputs = a, true
	m.config.executionResources = newExecutionResources(executionResourceLimits{Sessions: 1})
	m.workers = &spaceWorkers{access: a, devices: map[string]*remoteWorker{}}
	group := &roomGroupSelection{Scheduling: schedulingSerial}
	for _, name := range []string{"Alice", "Bob"} {
		p, err := server.Open(filepath.Join(t.TempDir(), "grant.json"), scope)
		if err != nil {
			t.Fatal(err)
		}
		key := rand.Text()
		device := link.Fingerprint(key)
		if err := p.Allow(device); err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		t.Cleanup(connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, execute))
		m.workers.devices[device] = p
		group.Members = append(group.Members, roomMemberTarget{AgentID: name, Device: device})
	}
	room := createTestGroup(t, m, roomSelection{CreateID: "revocation", Group: group})
	cfg, _ := readManagedRoom(t, m, room)
	svc := openRoomOK(t, m, room, "open")
	member := func(i int) remoteDM {
		v := cfg.Members[i]
		return remoteDM{m, svc, m.workers.get(v.Runner.Device), MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: v.AgentID, MembershipID: v.MembershipID}}
	}
	first, peer := member(0), member(1)
	control := func(d remoteDM, action string) {
		if _, err := svc.control(ctx, apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}, action); err != nil {
			t.Fatal(err)
		}
	}
	control(first, "pause")
	control(peer, "pause")
	first.post(t, "answer with your name")
	control(first, "run")
	var j link.Job
	select {
	case j = <-ready:
	case <-ctx.Done():
		t.Fatal("no claim", inspectMember(t, t.Context(), svc.target(first.id.MembershipID), first.id))
	}
	// Group input binds work through its confirmed page. Only direct
	// conversations send the recovery Work ID on the wire.
	before := recoveryWork(t, first)
	if before.WorkID == "" || len(before.Pages) != 1 {
		t.Fatal("missing original page", before)
	}
	if err := first.proxy.Revoke(); err != nil {
		t.Fatal(err)
	}
	waitMember(t, ctx, svc.target(first.id.MembershipID), first.id, func(s MemberStatus) bool { return !s.Active })
	control(peer, "run")
	done := waitMember(t, ctx, svc.target(peer.id.MembershipID), peer.id, func(s MemberStatus) bool { return !s.Active && s.Agent != nil && s.Agent.TurnNumber > 0 })
	if done.Agent.Turn.Status != "completed" {
		t.Fatal(done.Error)
	}
	check := func() {
		t.Helper()
		st := inspectMember(t, ctx, first.svc.target(first.id.MembershipID), first.id)
		if st.Active || !st.Paused || st.Agent == nil || st.Agent.TurnNumber != 1 || st.Agent.Turn.Status != "interrupted" ||
			st.WorkContinuation == nil || st.WorkContinuation.State != "blocked" {
			t.Fatal("unexpected retry", st)
		}
		w := recoveryWork(t, first)
		if w.WorkID != before.WorkID || w.WorkID != st.Agent.Turn.WorkID || w.Closure != nil || w.AutoResumeAttempts != 0 ||
			len(w.Pages) != 1 || w.Pages[0].ID != before.Pages[0].ID || w.Pages[0].Evidence == nil || !w.Pages[0].Evidence.Received {
			t.Fatal("lost original work", w)
		}
		dir := filepath.Join(first.svc.store.dir, "agents", first.id.MembershipID, j.Binding.Generation)
		saved, err := readRemote(dir)
		if err != nil || saved.Operation != j.ID || saved.Request != link.Digest(j) ||
			saved.Page == nil || !saved.Page.Confirmed || saved.Page.Work != w.WorkID || !saved.interrupted(first.proxy.Status()) {
			t.Fatal("lost original request", err, saved)
		}
		f := first.svc.memberBackend(cfg.Members[0].Runner).profile.remote
		if f.CheckResume(dir) != errMemberDeviceRevoked || f.CheckReset(dir) != nil {
			t.Fatal("interruption should allow cleanup only")
		}
		v, err := first.svc.store.LoadRoom()
		want := 2
		if published {
			want++
		}
		if err != nil || len(v.Messages) != want || v.Members[0].ReadThrough != 1 ||
			v.Messages[want-1].AuthorMembershipID != peer.id.MembershipID || v.Messages[want-1].Text != "Bob" ||
			published && (v.Messages[1].AuthorMembershipID != first.id.MembershipID || v.Messages[1].ClientMessageID != link.Digest([]string{j.ID, "answer"}) || v.Messages[1].Text != "Alice") {
			t.Fatal("wrong publication", err, v.Messages)
		}
	}
	check()
	first.reopenRecovery(t)
	check()
}
