package room

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

type continuationAttempt struct {
	input  *inputSession
	prompt []dsh.ContentBlock
}
type continuationSchedulerFixture struct {
	h          *roomHarness
	svc        *service
	addr       actorx.Addr
	id         MemberIdentity
	entered    chan continuationAttempt
	finish     chan error
	opens      atomic.Int32
	clock      atomic.Int64
	blocked    atomic.Bool
	cancelHard atomic.Bool
}

func newContinuationSchedulerFixture(t *testing.T) *continuationSchedulerFixture {
	return continuationSchedulerWith(t, nil)
}

func continuationSchedulerWith(t *testing.T, configure func(*continuationSchedulerFixture, *MemberAgent, *dshBackend)) *continuationSchedulerFixture {
	return continuationSchedulerState(t, historyRoom(1, "read the request and continue"), configure)
}
func continuationSchedulerState(t *testing.T, state RoomSnapshot, configure func(*continuationSchedulerFixture, *MemberAgent, *dshBackend)) *continuationSchedulerFixture {
	t.Helper()
	state.InputLog = &roomLogRoot{Version: 1}
	h := newRoomHarness(t, state, nil)
	id := h.memberID("A", "generation-A")
	p, err := h.store.openPlatformInputStorage(id, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	svc := &service{ctx: h.ctx, targets: map[string]actorx.Addr{}, dshProfiles: map[string]dshProfile{state.Members[0].Runner.Profile: {}}, unifiedInputs: true, inputAdapters: storageAdapters(), store: h.store, info: ServiceInfo{RoomIdentity: h.id, ServiceEpoch: "current-service"}, room: h.addr}
	f := &continuationSchedulerFixture{h: h, svc: svc, id: id, entered: make(chan continuationAttempt, 8), finish: make(chan error, 8)}
	f.clock.Store(time.Now().UnixNano())
	access, _, _ := accessFixture(t)
	backend := dshBackend{store: h.store, access: access, inputService: svc, open: f.openComponent}
	m := &MemberAgent{Options: adapterOptions(h.store, id), Store: h.store, Room: h.addr, Backend: backend, MaxTurns: 16,
		now: func() time.Time { return time.Unix(0, f.clock.Load()) },
		Inputs: func(ctx context.Context) (unifiedInputStatus, error) {
			v, err := p.owner.Call[unifiedInputStatus](ctx, inspectMemberInputs{id})
			if f.blocked.Load() {
				v.Blocked = "unknown_action"
				v.Ready = false
			}
			return v, err
		}, CheckContinuation: func(context.Context) error {
			if f.blocked.Load() {
				return ErrBusy
			}
			return nil
		},
	}
	if configure != nil {
		configure(f, m, &backend)
		m.Backend = backend
	}
	f.addr, err = h.spawn(m)
	if err != nil {
		t.Fatal(err)
	}
	svc.setTarget(id.MembershipID, f.addr)
	roomCall[MemberInfo](t, h, AttachMember{MemberIdentity: id, Target: f.addr})
	list := h.list(t)
	n := UnreadChanged{MemberIdentity: id, Revision: list.Revision, LatestSeq: list.LatestSeq, NewestUnreadSeq: list.Members[0].NewestUnreadSeq, UnreadCount: list.Members[0].UnreadCount}
	controlMember(t, h, f.addr, id, "enable", n, false, false)
	return f
}

func (f *continuationSchedulerFixture) openComponent(context.Context, dsh.Options) (dshComponent, error) {
	f.opens.Add(1)
	return &adapterComponent{runPrompt: func(ctx context.Context, prompt []dsh.ContentBlock) (dsh.TurnResult, error) {
		active, ok := f.h.store.activeSessions.Load(f.id)
		if !ok {
			return dsh.TurnResult{}, ErrIdentity
		}
		f.entered <- continuationAttempt{input: active.(*dshSession).input, prompt: prompt}
		select {
		case err := <-f.finish:
			return dsh.TurnResult{StopReason: "end_turn"}, err
		case <-ctx.Done():
			if f.cancelHard.Load() {
				return dsh.TurnResult{}, errors.Join(ctx.Err(), ErrInvalid)
			}
			return dsh.TurnResult{}, ctx.Err()
		}
	}}, nil
}

func (f *continuationSchedulerFixture) attempt(t *testing.T) continuationAttempt {
	t.Helper()
	// An asynchronous lifecycle admission can legitimately return Busy and set
	// a 100ms deadline after advance(). Let that short retry elapse, bounded far
	// below the 15s work backoff; quiet() still leaves the fake clock frozen.
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var elapsed time.Duration
	for {
		select {
		case a := <-f.entered:
			return a
		case <-tick.C:
			if elapsed < time.Second {
				f.advance(20 * time.Millisecond)
				elapsed += 20 * time.Millisecond
			}
		case <-f.h.ctx.Done():
			status := inspectMember(t, context.Background(), f.addr, f.id)
			t.Logf("recovery=%+v continuation=%+v now=%s", status.SessionRecovery, status.WorkContinuation, time.Unix(0, f.clock.Load()).UTC())
			t.Fatalf("no admitted continuation: status=%+v turn=%+v opens=%d", status, status.Agent.Turn, f.opens.Load())
			return continuationAttempt{}
		}
	}
}
func (f *continuationSchedulerFixture) settled(t *testing.T, number uint64) MemberStatus {
	return waitMember(t, f.h.ctx, f.addr, f.id, func(v MemberStatus) bool { return !v.Active && v.Agent.TurnNumber == number })
}
func (f *continuationSchedulerFixture) advance(d time.Duration) { f.clock.Add(int64(d)) }
func (f *continuationSchedulerFixture) quiet(t *testing.T) {
	t.Helper()
	select {
	case a := <-f.entered:
		t.Fatal("unexpected execution", a.input.execution)
	case <-time.After(350 * time.Millisecond):
	}
}

type failedInputPreparation struct{ *Store }

func (failedInputPreparation) prepareInputWork(context.Context, MemberIdentity, inputstream.Execution, *workContinuationView) (workContinuation, error) {
	return workContinuation{}, errors.New("input preparation failed")
}

func TestSessionReservationReleasedBeforeOpen(t *testing.T) {
	resources := newExecutionResources(executionResourceLimits{Sessions: 1})
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		b.ownerUserID = b.access.space.OwnerUserID
		b.executionResources = resources
		m.Store = failedInputPreparation{f.h.store}
	})
	waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool { return s.Status == "checkpoint_failed" })
	release, err := resources.acquireSession("next", "space")
	if err != nil || f.opens.Load() != 0 {
		t.Fatal("reservation retained after preparation failure", err)
	}
	release()
}

func TestMemberSessionCapacityWait(t *testing.T) {
	resources := newExecutionResources(executionResourceLimits{SessionsPerSpace: 1})
	var release func()
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		b.ownerUserID = b.access.space.OwnerUserID
		b.executionResources = resources
		var err error
		release, err = b.reserveSession()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
	})
	waiting := waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool { return s.Notice != nil && s.Notice.Code == "session_capacity" })
	state, err := f.h.store.loadScheduling(f.id)
	if err != nil || state.Used != 0 || waiting.Status != "waiting" || waiting.Active || waiting.Paused || waiting.Agent.Turn != nil ||
		waiting.WorkContinuation != nil || waiting.Agent.LastOfferedUnreadSeq != 0 || f.opens.Load() != 0 || f.h.list(t).Members[0].UnreadCount != 1 ||
		!strings.Contains(waiting.Notice.Message, "1/1") {
		t.Fatal("capacity wait changed admission", waiting, state, err)
	}
	if state := schedulerState(t, f.h, f.h.scheduler); len(state.Holders)+len(state.Queue) != 0 {
		t.Fatal("Session wait retained Room permission", state)
	}
	roomCall[PostReceipt](t, f.h, f.h.post(humanCaller, "revision", "use this newer request"))
	f.h.idle(t)
	release()
	first := f.attempt(t)
	page := readInputStream(t, first.input, "request", roomStreamRef(f.id), 20, true)
	if len(page.Entries) != 2 || f.h.list(t).Members[0].UnreadCount != 0 {
		t.Fatal("admission did not refresh the unread snapshot", page)
	}
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	f.settled(t, 1)
	// A retained Session at the limit needs no second lease.
	f.advance(16 * time.Second)
	f.attempt(t)
	f.finish <- nil
	done := f.settled(t, 2)
	if done.WorkContinuation != nil || done.Notice != nil || f.opens.Load() != 1 || done.TurnBudget.Used != 2 {
		t.Fatal("resumption did not reuse the original Session", done)
	}
}

func TestWorkContinuationSchedulerEmptyInboxAndSuccess(t *testing.T) {
	parallelFixtureTest(t)
	f := newContinuationSchedulerFixture(t)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	root := inspectContinuation(t, a.input).WorkID
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	first := f.settled(t, 1)
	if first.Paused || first.Agent.Turn.EndKind != "max_tokens" || first.WorkContinuation == nil || first.WorkContinuation.NextAt.IsZero() {
		t.Fatal(first)
	}
	if f.h.list(t).Members[0].UnreadCount != 0 {
		t.Fatal("input not consumed")
	}
	f.quiet(t)
	f.advance(16 * time.Second)
	next := f.attempt(t)
	v := inspectContinuation(t, next.input)
	if v.WorkID != root || v.AutoResumeAttempts != 1 || next.input.execution.Generation != a.input.execution.Generation || f.opens.Load() != 1 {
		t.Fatal(v, f.opens.Load())
	}
	if !strings.Contains(next.prompt[len(next.prompt)-1].Text, "Input work continuation") || strings.Contains(next.prompt[len(next.prompt)-1].Text, `"saved_request_preview"`) {
		t.Fatal(next.prompt)
	}
	f.finish <- nil
	done := f.settled(t, 2)
	if done.WorkContinuation != nil || done.Agent.Turn.EndKind != "end_turn" {
		t.Fatal(done)
	}
	f.advance(24 * time.Hour)
	f.quiet(t)
}

func TestWorkContinuationSlowInputPollDoesNotWithdrawCheckedTurn(t *testing.T) {
	parallelFixtureTest(t)
	var slow atomic.Bool
	f := continuationSchedulerWith(t, func(_ *continuationSchedulerFixture, m *MemberAgent, _ *dshBackend) {
		m.now = time.Now
		inputs := m.Inputs
		m.Inputs = func(ctx context.Context) (unifiedInputStatus, error) {
			if slow.Load() {
				select {
				case <-time.After(350 * time.Millisecond):
				case <-ctx.Done():
					return unifiedInputStatus{}, ctx.Err()
				}
			}
			return inputs(ctx)
		}
		m.CheckContinuation = func(ctx context.Context) error {
			select {
			case <-time.After(350 * time.Millisecond):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	})
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	root := inspectContinuation(t, a.input).WorkID
	slow.Store(true)
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	status := f.settled(t, 1)
	controlMember(t, f.h, f.addr, f.id, "enable", *status.Notification, false, false)
	select {
	case next := <-f.entered:
		if got := inspectContinuation(t, next.input); got.WorkID != root || got.AutoResumeAttempts != 1 {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("input polling repeatedly withdrew the continuation admission")
	}
	f.finish <- nil
	if done := f.settled(t, 2); done.WorkContinuation != nil {
		t.Fatal(done)
	}
}

func TestWorkContinuationSchedulerBudgetNewInputAndExplicitRetry(t *testing.T) {
	parallelFixtureTest(t)
	f := newContinuationSchedulerFixture(t)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	root := inspectContinuation(t, a.input).WorkID
	for i := 0; i <= 3; i++ {
		f.finish <- &dsh.StopError{Reason: "max_turn_requests"}
		s := f.settled(t, uint64(i+1))
		if s.WorkContinuation.AutoResumeAttempts != i {
			t.Fatal(s)
		}
		if i == 3 {
			break
		}
		f.advance([]time.Duration{16 * time.Second, 61 * time.Second, 301 * time.Second}[i])
		a = f.attempt(t)
	}
	appendMemberInput(t, f.h, 2, 2)
	f.advance(24 * time.Hour)
	f.quiet(t)
	s := inspectMember(t, f.h.ctx, f.addr, f.id)
	if s.WorkContinuation.Reason != "work_resume_exhausted" || s.WorkContinuation.WorkID != root || f.opens.Load() != 1 {
		t.Fatal(s)
	}
	n := *s.Notification
	controlMember(t, f.h, f.addr, f.id, "enable", n, false, false)
	a = f.attempt(t)
	v := inspectContinuation(t, a.input)
	if v.WorkID != root || v.AutoResumeAttempts != 1 || v.RetryGrants != 1 || v.LastRetryAt.IsZero() {
		t.Fatal(v)
	}
	context, err := a.input.continuationContext(f.h.ctx, false)
	if err != nil || !context.NewHuman || context.Inbox == "" {
		t.Fatal(context, err)
	}
	readInputStream(t, a.input, "new-instructions", roomStreamRef(f.id), 20, true)
	f.finish <- nil
	f.settled(t, 5)
}
func TestWorkContinuationSchedulerPauseAndStops(t *testing.T) {
	parallelFixtureTest(t)
	for _, active := range []bool{false, true} {
		t.Run(map[bool]string{false: "idle", true: "active"}[active], func(t *testing.T) {
			f := newContinuationSchedulerFixture(t)
			a := f.attempt(t)
			readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
			f.finish <- &dsh.StopError{Reason: "max_tokens"}
			s := f.settled(t, 1)
			controlMember(t, f.h, f.addr, f.id, "pause", *s.Notification, false, false)
			f.advance(time.Hour)
			f.quiet(t)
			controlMember(t, f.h, f.addr, f.id, "run", *s.Notification, false, false)
			a = f.attempt(t)
			// Resume admission needs the advanced clock, but the next work
			// backoff is persisted with wall time. Align before ending this
			// turn so a fast host cannot admit an extra retry before cancel.
			f.clock.Store(time.Now().UnixNano())
			if active {
				s = inspectMember(t, f.h.ctx, f.addr, f.id)
				_, err := f.addr.Call[MemberStatus](f.h.ctx, ControlMember{MemberIdentity: f.id, Action: "cancel", ExecutionID: s.ExecutionID, stopActor: humanCaller.Author})
				if err != nil {
					t.Fatal(err)
				}
				s = f.settled(t, 2)
			} else {
				f.finish <- &dsh.StopError{Reason: "max_tokens"}
				s = f.settled(t, 2)
				work := s.WorkContinuation
				req := ControlMember{MemberIdentity: f.id, Action: "cancel", WorkID: work.WorkID, ExpectedRevision: work.Revision, stopActor: humanCaller.Author}
				if _, err := f.addr.Call[MemberStatus](f.h.ctx, req); err != nil {
					t.Fatal(err)
				}
				if _, err := f.addr.Call[MemberStatus](f.h.ctx, req); err != nil {
					t.Fatal("repeat stop", err)
				}
			}
			f.advance(24 * time.Hour)
			f.quiet(t)
			if v := inspectContinuation(t, a.input); v.Closure == nil || v.Closure.EndKind != "user_stop" {
				t.Fatal(v)
			}
		})
	}
}
func TestWorkContinuationSchedulerRefusalAndHardFailure(t *testing.T) {
	parallelFixtureTest(t)
	for name, err := range map[string]error{"refusal": &dsh.StopError{Reason: "refusal"}, "joined": errors.Join(&dsh.StopError{Reason: "max_tokens"}, ErrInvalid), "plain": errors.New("max_tokens"), "disabled": errors.Join(&dsh.StopError{Reason: "max_tokens"}, errBackendDisabled)} {
		t.Run(name, func(t *testing.T) {
			f := newContinuationSchedulerFixture(t)
			a := f.attempt(t)
			readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
			f.finish <- err
			s := f.settled(t, 1)
			if name == "refusal" {
				if s.WorkContinuation != nil || s.Agent.Turn.EndKind != "refusal" {
					t.Fatal(s)
				}
			} else if s.WorkContinuation == nil || s.Agent.Turn.EndKind != "" {
				t.Fatal(s)
			}
			appendMemberInput(t, f.h, 2, 2)
			f.advance(time.Hour)
			f.quiet(t)
		})
	}
}
func TestWorkContinuationSchedulerPauseCancelsAndGate(t *testing.T) {
	parallelFixtureTest(t)
	f := newContinuationSchedulerFixture(t)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	s := inspectMember(t, f.h.ctx, f.addr, f.id)
	controlMember(t, f.h, f.addr, f.id, "pause", *s.Notification, false, true)
	s = f.settled(t, 1)
	if s.WorkContinuation == nil || !s.Paused {
		t.Fatal(s)
	}
	f.advance(time.Hour)
	f.blocked.Store(true)
	f.quiet(t)
	controlMember(t, f.h, f.addr, f.id, "run", *s.Notification, false, false)
	f.quiet(t)
	f.blocked.Store(false)
	f.advance(time.Second)
	a = f.attempt(t)
	if v := inspectContinuation(t, a.input); v.AutoResumeAttempts != 1 {
		t.Fatal(v)
	}
	f.finish <- nil
	f.settled(t, 2)
}

func TestWorkContinuationSchedulerReservationFailureNeverPrompts(t *testing.T) {
	parallelFixtureTest(t)
	f := newContinuationSchedulerFixture(t)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	f.settled(t, 1)
	f.h.store.mu.Lock()
	rename := f.h.store.ops.rename
	f.h.store.ops.rename = func(from, to string) error {
		if filepath.Base(to) == "continuation.json" {
			var v workContinuation
			if err := readSnapshot(from, &v, workContinuationBytes); err != nil {
				return err
			}
			if v.AutoResumeAttempts == 1 {
				return errors.New("injected reservation commit failure")
			}
		}
		return rename(from, to)
	}
	f.h.store.mu.Unlock()
	f.advance(time.Hour)
	s := waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool { return s.Status == "checkpoint_failed" })
	if s.Active || s.Agent.TurnNumber != 2 || !strings.Contains(s.Error, "injected reservation commit failure") {
		t.Fatal(s)
	}
	f.quiet(t)
	if f.opens.Load() != 1 {
		t.Fatal("reservation failure opened a replacement")
	}
}

func TestWorkContinuationPreparedOpenFailureRetainsZeroPromptBudget(t *testing.T) {
	parallelFixtureTest(t)
	// Prepare the production record before Open, then fail Open without ever
	// creating an input execution. A terminal checkpoint must still be durable.
	state := historyRoom(1, "request")
	state.InputLog = &roomLogRoot{Version: 1}
	h := newRoomHarness(t, state, nil)
	id := h.memberID("A", "generation-A")
	p, err := h.store.openPlatformInputStorage(id, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	backend := dshBackend{store: h.store, open: func(context.Context, dsh.Options) (dshComponent, error) {
		return nil, errors.New("configured open failure")
	}}
	addr, err := h.spawn(&MemberAgent{Options: adapterOptions(h.store, id), Store: h.store, Room: h.addr, Backend: backend,
		Inputs: func(ctx context.Context) (unifiedInputStatus, error) {
			return p.owner.Call[unifiedInputStatus](ctx, inspectMemberInputs{id})
		}})
	if err != nil {
		t.Fatal(err)
	}
	n := UnreadChanged{MemberIdentity: id, Revision: 1, LatestSeq: 1, NewestUnreadSeq: 1, UnreadCount: 1}
	controlMember(t, h, addr, id, "enable", n, false, false)
	s := waitMember(t, h.ctx, addr, id, func(v MemberStatus) bool { return !v.Active && v.Agent.TurnNumber == 1 })
	if s.Status == "checkpoint_failed" || s.WorkContinuation == nil || s.WorkContinuation.AutoResumeAttempts != 0 || s.Agent.Turn.Status != "failed" {
		t.Fatal(s)
	}
	a, err := h.store.LoadAgent(id)
	if err != nil || a.Turn.WorkID != s.WorkContinuation.WorkID {
		t.Fatal(a, err)
	}
	var w workContinuation
	if err := readSnapshot(filepath.Join(h.store.dir, "agents", id.MembershipID, "continuation.json"), &w, workContinuationBytes); err != nil {
		t.Fatal(err)
	}
	if w.AutoResumeAttempts != 0 || w.NextAt.IsZero() || w.Closure != nil || w.validate(id) != nil {
		t.Fatal(w)
	}
	if _, exists, err := p.repository.CurrentState(); err != nil || exists {
		t.Fatal("failed Open invented input execution", exists, err)
	}
}

func TestWorkContinuationSchedulerCancelledHardErrorRemainsBlocked(t *testing.T) {
	parallelFixtureTest(t)
	f := newContinuationSchedulerFixture(t)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	f.cancelHard.Store(true)
	s := inspectMember(t, f.h.ctx, f.addr, f.id)
	controlMember(t, f.h, f.addr, f.id, "pause", *s.Notification, false, true)
	s = f.settled(t, 1)
	if s.Agent.Turn.Status != "interrupted" || s.Agent.Turn.EndKind != "" || !strings.Contains(s.Agent.Turn.Error, ErrInvalid.Error()) {
		t.Fatal(s)
	}
	f.advance(time.Hour)
	controlMember(t, f.h, f.addr, f.id, "run", *s.Notification, false, false)
	f.quiet(t)
	s = inspectMember(t, f.h.ctx, f.addr, f.id)
	if s.WorkContinuation.State != "blocked" || s.WorkContinuation.AutoResumeAttempts != 0 {
		t.Fatal(s)
	}
}

func TestWorkContinuationSchedulerBeforeFirstRead(t *testing.T) {
	parallelFixtureTest(t)
	f := newContinuationSchedulerFixture(t)
	a := f.attempt(t)
	root := inspectContinuation(t, a.input).WorkID
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	f.settled(t, 1)
	f.advance(time.Minute)
	a = f.attempt(t)
	v := inspectContinuation(t, a.input)
	context, err := a.input.continuationContext(f.h.ctx, false)
	if err != nil || context.MaterialCount != 0 || !context.NewHuman || v.WorkID != root || v.AutoResumeAttempts != 1 {
		t.Fatal(context, v, err)
	}
	readInputStream(t, a.input, "original-unread", roomStreamRef(f.id), 20, true)
	f.finish <- nil
	f.settled(t, 2)
}
