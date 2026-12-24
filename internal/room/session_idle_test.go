package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

func TestIdleSessionSelection(t *testing.T) {
	r := newExecutionResources(executionResourceLimits{Sessions: 1})
	release, err := r.acquireSession("u", "s")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	now := time.Now()
	oldest := &idleSession{user: "u", space: "s", since: now}
	newer := &idleSession{user: "u", space: "s", since: now.Add(time.Second)}
	r.idle = map[*idleSession]struct{}{oldest: {}, newer: {}, {user: "u", space: "other"}: {}, {user: "other", space: "s"}: {}}
	var wg sync.WaitGroup
	for range 8 {
		_, err = r.acquireSession("u", "s")
		var w *sessionCapacityError
		if !errors.As(err, &w) {
			t.Fatal(err)
		}
		wg.Go(func() { w.requestIdle(now) })
	}
	wg.Wait()
	for o := range r.idle {
		if (o.request.Load() != nil) != (o == oldest) {
			t.Fatal("must nominate only the oldest eligible session")
		}
	}
	waiter := &MemberAgent{capacityWait: oldest.request.Load()}
	waiter.cancelCapacityWait()
	if oldest.request.Load().live() {
		t.Fatal("cancelled wait remained live")
	}
	oldest.request.Store(nil)
	_, err = r.acquireSession("u", "s")
	var next *sessionCapacityError
	if !errors.As(err, &next) {
		t.Fatal(err)
	}
	next.requestIdle(now)
	release()
	if oldest.request.Load().live() {
		t.Fatal("natural release must invalidate pending reclamation")
	}
}

func TestIdleSessionHandoff(t *testing.T) {
	r := newExecutionResources(executionResourceLimits{SessionsPerSpace: 1})
	access, _, _ := accessFixture(t)
	configure := func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		b.access = access
		b.executionResources = r
		b.ownerUserID = access.space.OwnerUserID
		open := b.open
		b.open = func(ctx context.Context, o dsh.Options) (dshComponent, error) {
			c, err := open(ctx, o)
			if err != nil {
				return nil, err
			}
			c.(*adapterComponent).close = func(context.Context) error {
				return writeIdleFixture(o)
			}
			return c, nil
		}
	}
	a := continuationSchedulerWith(t, configure)
	first := a.attempt(t)
	readInputStream(t, first.input, "first", roomStreamRef(a.id), 20, true)
	b := continuationSchedulerWith(t, configure)
	waitMember(t, b.h.ctx, b.addr, b.id, func(s MemberStatus) bool { return s.Notice != nil && s.Notice.Code == "session_capacity" })
	a.finish <- nil
	last := a.settled(t, 1)
	a.advance(time.Second)
	second := b.attempt(t)
	// Exercise startup policy against the actual checkpoint of the evicted
	// member. Even a settled backend with incompatible configuration must pause.
	for _, valid := range []bool{true, false} {
		recovered := recoveredMember{id: a.id, automatic: true, backendResume: valid, recovery: !valid}
		if err := a.svc.restoreScheduling(&recovered, *last.Agent); err != nil || recovered.resume != valid || recovered.recovery || recovered.used != 1 || (!valid && recovered.blocked == "") {
			t.Fatal("idle restart", recovered, err)
		}
	}
	readInputStream(t, second.input, "second", roomStreamRef(b.id), 20, true)
	b.finish <- nil
	b.settled(t, 1)
	b.advance(time.Second)
	appendMemberInput(t, a.h, 2, 2)
	a.advance(time.Second)
	third := a.attempt(t)
	readInputStream(t, third.input, "third", roomStreamRef(a.id), 20, true)
	a.finish <- nil
	done := a.settled(t, 2)
	if st, err := a.h.store.loadScheduling(a.id); err != nil || st.Reclaimed {
		t.Fatal("resume did not clear checkpoint", err)
	}
	if a.opens.Load() != 2 || b.opens.Load() != 1 || done.TurnBudget.Used != 2 || done.Agent.Turn.Status != "completed" || done.Notice != nil {
		t.Fatal(done)
	}
}

// A message arriving after Close starts must remain unread when the backend
// cannot prove a normal stop. Freeing a slot cannot authorize a fresh session.
func TestIdleSessionInputDuringClose(t *testing.T) {
	t.Run("verified", func(t *testing.T) { idleSessionInputDuringClose(t, true) })
	t.Run("unverified", func(t *testing.T) { idleSessionInputDuringClose(t, false) })
}
func idleSessionInputDuringClose(t *testing.T, verified bool) {
	r := newExecutionResources(executionResourceLimits{SessionsPerSpace: 1})
	started, finish := make(chan struct{}), make(chan struct{})
	var backend dshBackend
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		b.executionResources = r
		b.ownerUserID = b.access.space.OwnerUserID
		backend = *b
		open := b.open
		b.open = func(ctx context.Context, o dsh.Options) (dshComponent, error) {
			c, err := open(ctx, o)
			if err != nil {
				return nil, err
			}
			if f.opens.Load() > 1 {
				return c, nil
			}
			c.(*adapterComponent).close = func(context.Context) error {
				close(started)
				select {
				case <-finish:
				case <-f.h.ctx.Done():
				}
				if verified {
					return writeIdleFixture(o)
				}
				return nil
			}
			return c, nil
		}
	})
	first := f.attempt(t)
	readInputStream(t, first.input, "first", roomStreamRef(f.id), 20, true)
	f.finish <- nil
	f.settled(t, 1)
	f.advance(time.Second)
	_, err := backend.reserveSession()
	var w *sessionCapacityError
	if !errors.As(err, &w) {
		t.Fatal("expected capacity pressure", err)
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-started:
			if !verified {
				status := inspectMember(t, f.h.ctx, f.addr, f.id)
				controlMember(t, f.h, f.addr, f.id, "pause", *status.Notification, false, false)
				r.mu.Lock()
				claimed := len(r.idle)
				r.mu.Unlock()
				if claimed != 1 {
					t.Fatal("pause abandoned an in-flight capacity claim")
				}
			}
			appendMemberInput(t, f.h, 2, 2)
			select {
			case <-w.released:
				t.Fatal("released before close")
			default:
			}
			close(finish)
			if verified {
				f.advance(time.Second)
				next := f.attempt(t)
				readInputStream(t, next.input, "arrived", roomStreamRef(f.id), 20, true)
				f.finish <- nil
				done := f.settled(t, 2)
				if done.Agent.Turn.Status != "completed" || f.h.list(t).Members[0].UnreadCount != 0 || f.opens.Load() != 2 {
					t.Fatal(done)
				}
				return
			}
			s := waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool { return s.SessionResetRequired })
			if !s.Paused || s.Agent.TurnNumber != 1 || f.opens.Load() != 1 || f.h.list(t).Members[0].UnreadCount != 1 {
				t.Fatal(s)
			}
			select {
			case <-w.released:
			default:
				t.Fatal("settled close retained quota")
			}
			return
		case now := <-ticker.C:
			w.requestIdle(now)
		case <-f.h.ctx.Done():
			t.Fatal("no idle close")
		}
	}
}

func TestIdleSessionInputDuringCheck(t *testing.T) {
	r := newExecutionResources(executionResourceLimits{SessionsPerSpace: 1})
	checking, finish := make(chan struct{}), make(chan struct{})
	var b dshBackend
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, backend *dshBackend) {
		backend.ownerUserID = backend.access.space.OwnerUserID
		backend.executionResources = r
		b = *backend
		m.CheckContinuation = func(ctx context.Context) error {
			select {
			case checking <- struct{}{}:
			case <-ctx.Done():
				return ctx.Err()
			}
			select {
			case <-finish:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	})
	first := f.attempt(t)
	readInputStream(t, first.input, "first", roomStreamRef(f.id), 20, true)
	f.finish <- nil
	f.settled(t, 1)
	f.advance(time.Second)
	_, err := b.reserveSession()
	var w *sessionCapacityError
	if !errors.As(err, &w) {
		t.Fatal(err)
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-checking:
			appendMemberInput(t, f.h, 2, 2)
			f.advance(time.Second)
			next := f.attempt(t)
			close(finish)
			w.cancelled.Store(true)
			readInputStream(t, next.input, "during-check", roomStreamRef(f.id), 20, true)
			f.finish <- nil
			done := f.settled(t, 2)
			if f.opens.Load() != 1 || done.Agent.Turn.Status != "completed" {
				t.Fatal(done)
			}
			select {
			case <-w.released:
				t.Fatal("active session reclaimed")
			default:
			}
			return
		case now := <-ticker.C:
			w.requestIdle(now)
		case <-f.h.ctx.Done():
			t.Fatal("no preflight")
		}
	}
}

func TestIdleSessionExclusions(t *testing.T) {
	s := &dshSession{backend: dshBackend{access: &serverAccess{}, inputService: &service{}, executionResources: &executionResources{}}}
	m := &MemberAgent{session: &ownedSession{Session: s}, now: time.Now, latest: &UnreadChanged{}, state: AgentSnapshot{Turn: &TurnRecord{Status: "completed"}},
		Inputs:      func(context.Context) (unifiedInputStatus, error) { return unifiedInputStatus{}, nil },
		inputStatus: &unifiedInputStatus{}, CheckContinuation: func(context.Context) error { return nil }}
	if m.idleDSH() != s {
		t.Fatal("ordinary idle DSH excluded")
	}
	for name, change := range map[string]func(*MemberAgent, *dshSession){
		"active":   func(m *MemberAgent, _ *dshSession) { m.active = true },
		"unread":   func(m *MemberAgent, _ *dshSession) { m.latest = &UnreadChanged{UnreadCount: 1} },
		"pending":  func(m *MemberAgent, _ *dshSession) { m.inputStatus = &unifiedInputStatus{Pending: 1} },
		"action":   func(m *MemberAgent, _ *dshSession) { m.inputStatus = &unifiedInputStatus{Blocked: "unknown_action"} },
		"lead":     func(_ *MemberAgent, s *dshSession) { s.backend.collaborationLead.AgentID = "lead" },
		"worker":   func(_ *MemberAgent, s *dshSession) { s.backend.managedAssignment = "work" },
		"codex":    func(_ *MemberAgent, s *dshSession) { s.backend.runner.Kind = "codex" },
		"computer": func(_ *MemberAgent, s *dshSession) { s.computerCapability.Enabled = true },
	} {
		candidate := &dshSession{backend: s.backend}
		member := *m
		member.session = &ownedSession{Session: candidate}
		change(&member, candidate)
		if member.idleDSH() != nil {
			t.Errorf("eligible despite %s", name)
		}
	}
}

func writeIdleFixture(o dsh.Options) error {
	if err := os.MkdirAll(o.StateDir, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(o.StateDir, "backend.json"), []byte(`{"version":1,"sessionId":"fixture","configSHA256":"test","stopped":true}`), 0600)
}
