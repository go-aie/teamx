package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/app/agents"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

func continuationRecoveryConfig(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
	m.SessionMaxTurns = 16
	m.RequestRotation, m.RequestRecovery = f.svc.requestMemberRotation, f.svc.requestMemberRecovery
	m.CheckContinuation = func(context.Context) error { return f.svc.checkSessionRecovery(f.id) }
}

func TestWorkContinuationBlockedStatusPreservesSchedulingAndDiagnostics(t *testing.T) {
	parallelFixtureTest(t)
	f := continuationSchedulerWith(t, continuationRecoveryConfig)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	f.finish <- errors.New("runtime inspection failed")
	f.settled(t, 1)
	// Acknowledging the scheduling pause clears the current error, while the
	// unresolved work still owns admission and retains the original failure.
	list := f.h.list(t)
	n := UnreadChanged{MemberIdentity: f.id, Revision: list.Revision, LatestSeq: list.LatestSeq,
		NewestUnreadSeq: list.Members[0].NewestUnreadSeq, UnreadCount: list.Members[0].UnreadCount}
	s := controlMember(t, f.h, f.addr, f.id, "run", n, false, false)
	if s.Active || s.Paused || s.Status != "work_blocked" || s.WorkContinuation == nil || s.WorkContinuation.State != "blocked" ||
		s.Error != "" || s.Notice == nil || s.Notice.Code != "work_blocked" || !strings.Contains(s.WorkContinuation.Reason, "runtime inspection failed") {
		t.Fatal("blocked retained work was presented as idle", s)
	}
	f.advance(time.Hour)
	f.quiet(t)
	paused, err := f.addr.Call[MemberStatus](f.h.ctx, ControlMember{MemberIdentity: f.id, Action: "pause"})
	if err != nil || paused.Status != "paused" || !paused.Paused {
		t.Fatal("explicit pause must retain priority", paused, err)
	}
}

func TestWorkContinuationBeforeRoomInput(t *testing.T) {
	parallelFixtureTest(t)
	f := continuationSchedulerWith(t, continuationRecoveryConfig)
	first := f.attempt(t)
	original := inspectContinuation(t, first.input)
	_ = first.input.workerPage()
	failure := &inputNotSent{errors.New("worker_snapshot_download")}
	f.finish <- failure
	f.settled(t, 1)
	// Let the first input-owner projection reach the member, still well
	// inside the original 15-second backoff.
	f.advance(time.Second)
	saved := waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool {
		return s.WorkContinuation != nil && s.WorkContinuation.Reason != "input_owner_loading" && s.WorkContinuation.Reason != "input_projection_refresh"
	})
	if !saved.Agent.Turn.inputRetryPending(saved.WorkContinuation) || saved.Paused || f.h.list(t).Members[0].ReadThrough != 0 {
		t.Fatalf("status=%s error=%s turn=%+v continuation=%+v", saved.Status, saved.Error, saved.Agent.Turn, saved.WorkContinuation)
	}
	f.advance(16 * time.Second)
	next := f.attempt(t)
	v := inspectContinuation(t, next.input)
	if v.WorkID != original.WorkID || v.AutoResumeAttempts != 1 || len(v.Pages) != 0 || f.opens.Load() != 1 {
		t.Fatal(v)
	}
	page := next.input.workerPage()
	content, err := page.Read(f.h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = page.Confirm(f.h.ctx, page.Call, content.Body); err != nil {
		t.Fatal(err)
	}
	f.finish <- nil
	done := f.settled(t, 2)
	if done.WorkContinuation != nil || f.h.list(t).Members[0].UnreadCount != 0 {
		t.Fatal(done)
	}
	for _, err := range []error{failure.error, errors.Join(failure, inputstream.ErrBusy), errors.Join(failure, ErrCommitUnknown)} {
		if kind := (dshBackend{}).workEndKind(dshFailure(err)); kind != "" {
			t.Fatal("unproven or mixed outcome", kind)
		}
	}
}

func TestWorkContinuationRecoveryEmptyInboxAndThreshold(t *testing.T) {
	parallelFixtureTest(t)
	for _, threshold := range []bool{false, true} {
		t.Run(map[bool]string{false: "failure", true: "threshold"}[threshold], func(t *testing.T) {
			f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
				continuationRecoveryConfig(f, m, b)
				if threshold {
					m.SessionMaxTurns = 1
				}
			})
			a := f.attempt(t)
			readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
			root := inspectContinuation(t, a.input).WorkID
			if threshold {
				f.finish <- &dsh.StopError{Reason: "max_tokens"}
			} else {
				f.finish <- dsh.ErrUnavailable
			}
			first := f.settled(t, 1)
			if first.WorkContinuation == nil || f.h.list(t).Members[0].UnreadCount != 0 {
				t.Fatal(first)
			}
			f.quiet(t)
			f.advance(16 * time.Second)
			next := f.attempt(t)
			v := inspectContinuation(t, next.input)
			if v.WorkID != root || v.AutoResumeAttempts != 1 || next.input.execution.Generation == a.input.execution.Generation || f.opens.Load() != 2 {
				t.Fatal(v, f.opens.Load())
			}
			if !strings.Contains(next.prompt[len(next.prompt)-1].Text, "saved_request_preview") {
				t.Fatal(next.prompt)
			}
			f.finish <- nil
			done := f.settled(t, 2)
			if done.WorkContinuation != nil || done.Rotation == nil || done.Rotation.Status != "completed" {
				t.Fatal(done)
			}
			f.advance(24 * time.Hour)
			f.quiet(t)
		})
	}
}

// Backoff starts at the terminal checkpoint, not at fixture setup. A
// failure before the next Prompt cannot rely on attempt() ticking the clock.
func (f *continuationSchedulerFixture) advanceToWorkRetry(t *testing.T, status MemberStatus) {
	t.Helper()
	if status.WorkContinuation == nil || status.WorkContinuation.NextAt.IsZero() {
		t.Fatal("missing recovery deadline", status)
	}
	f.clock.Store(status.WorkContinuation.NextAt.UnixNano())
}

func TestWorkContinuationRecoveryFreshOpenFailure(t *testing.T) {
	// Four-slot execution exposed an intermittent recovery-settlement timeout.
	// Keep the original timing contract serial until that path is isolated.
	for _, mode := range []string{"settled", "unsettled", "authentication"} {
		t.Run(mode, func(t *testing.T) {
			var opens atomic.Int32
			f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
				continuationRecoveryConfig(f, m, b)
				open := b.open
				b.open = func(ctx context.Context, opts dsh.Options) (dshComponent, error) {
					if opens.Add(1) == 2 {
						if mode != "unsettled" {
							if err := os.MkdirAll(opts.StateDir, 0700); err != nil {
								return nil, err
							}
							if err := os.WriteFile(filepath.Join(opts.StateDir, "settled.json"), []byte(`{"version":1}`), 0600); err != nil {
								return nil, err
							}
						}
						err := errors.Join(dsh.ErrTransportClosed, io.EOF)
						if mode == "authentication" {
							err = errors.Join(err, dsh.ErrAuthentication)
						}
						return nil, err
					}
					return open(ctx, opts)
				}
			})
			a := f.attempt(t)
			readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
			root := inspectContinuation(t, a.input).WorkID
			f.finish <- dsh.ErrUnavailable
			f.advanceToWorkRetry(t, f.settled(t, 1))
			second := f.settled(t, 2)
			if second.WorkContinuation == nil || second.WorkContinuation.WorkID != root || second.WorkContinuation.AutoResumeAttempts != 0 {
				t.Fatal(second)
			}
			if mode != "settled" {
				f.advance(24 * time.Hour)
				f.quiet(t)
				if opens.Load() != 2 || second.SessionRecovery == nil || !second.SessionRecovery.Blocked {
					t.Fatal(second, opens.Load())
				}
				return
			}
			f.advance(16 * time.Second)
			next := f.attempt(t)
			v := inspectContinuation(t, next.input)
			if v.WorkID != root || v.AutoResumeAttempts != 1 || opens.Load() != 3 {
				t.Fatal(v, opens.Load())
			}
			f.finish <- nil
			f.settled(t, 3)
		})
	}
}

func TestWorkContinuationRecoveryContinuesOriginalRotation(t *testing.T) {
	parallelFixtureTest(t)
	var calls atomic.Int32
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
		f.svc.beginPlatformMemberChange = func(context.Context, MemberIdentity) (func(), error) {
			if calls.Add(1) == 1 {
				return nil, context.DeadlineExceeded
			}
			return func() {}, nil
		}
	})
	a := f.attempt(t)
	readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
	root := inspectContinuation(t, a.input).WorkID
	f.finish <- dsh.ErrUnavailable
	f.advanceToWorkRetry(t, f.settled(t, 1))
	failed := waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool { return s.Rotation != nil && s.Rotation.Status == "failed" })
	f.advance(time.Hour)
	next := f.attempt(t)
	s := inspectMember(t, f.h.ctx, f.addr, f.id)
	if s.Rotation.OperationID != failed.Rotation.OperationID || inspectContinuation(t, next.input).WorkID != root {
		t.Fatal(s, failed)
	}
	f.finish <- nil
	f.settled(t, 2)
}

func TestWorkContinuationRecoveryExhaustionDoesNotPrepareBackend(t *testing.T) {
	parallelFixtureTest(t)
	f := continuationSchedulerWith(t, continuationRecoveryConfig)
	a := f.attempt(t)
	readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
	for i := 0; i <= 3; i++ {
		f.finish <- dsh.ErrUnavailable
		s := f.settled(t, uint64(i+1))
		if s.WorkContinuation.AutoResumeAttempts != i {
			t.Fatal(s)
		}
		f.advance(24 * time.Hour)
		if i < 3 {
			f.attempt(t)
		}
	}
	f.quiet(t)
	s := inspectMember(t, f.h.ctx, f.addr, f.id)
	if f.opens.Load() != 4 || s.WorkContinuation.Reason != "work_resume_exhausted" {
		t.Fatal(s, f.opens.Load())
	}
}

func settledStartupTurn(t *testing.T, mode string) (*continuationSchedulerFixture, MemberStatus) {
	t.Helper()
	f := newContinuationSchedulerFixture(t)
	a := f.attempt(t)
	if mode == "before-input" {
		f.finish <- &inputNotSent{errors.New("worker_snapshot_download")}
	} else {
		readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
		reason := "max_tokens"
		if mode == "configuration-request-limit-upgrade" {
			reason = "max_turn_requests"
		}
		f.finish <- &dsh.StopError{Reason: reason}
	}
	s := f.settled(t, 1)
	if mode == "paused" {
		controlMember(t, f.h, f.addr, f.id, "pause", *s.Notification, false, false)
	}
	if err := f.h.rt.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.h.rt = nil
	if f.opens.Load() != 1 || s.WorkContinuation == nil {
		t.Fatal("expected one backend and pending work", s)
	}
	return f, s
}

func legacyCapacityTurn(t *testing.T) (*continuationSchedulerFixture, MemberStatus) {
	t.Helper()
	state := historyRoom(1, "still unread")
	state.InputLog = &roomLogRoot{Version: 1}
	h := openRoomHarness(t, filepath.Join(t.TempDir(), "rooms", state.RoomID), state.RoomIdentity, 10*time.Second)
	if err := h.store.SaveRoom(state); err != nil {
		t.Fatal(err)
	}
	id := h.memberID("A", "generation-A")
	if _, err := h.store.openPlatformInputStorage(id, storageAdapters()); err != nil {
		t.Fatal(err)
	}
	exec := inputstream.Execution{Generation: "session.json.dsh", Turn: 1}
	if err := h.store.saveScheduling(memberScheduling{Version: schedulingVersion, MemberIdentity: id, Enabled: true, Used: 1, SessionGeneration: exec.Generation}); err != nil {
		t.Fatal(err)
	}
	work, err := h.store.prepareInputWork(h.ctx, id, exec, nil)
	if err != nil {
		t.Fatal(err)
	}
	failed := AgentSnapshot{Version: formatVersion, MemberIdentity: id, InputStateRef: "input-state.json", TurnNumber: 1, LastOfferedUnreadSeq: 1,
		Turn: &TurnRecord{Number: 1, Status: "failed", StopIntent: stopIntentNone, WorkID: work.WorkID, WorkGeneration: exec.Generation, SnapshotSeq: 1, OfferedUnreadSeq: 1,
			Error: "room commit or unread page already pending: deployment Session capacity exhausted; close an idle Session or increase administrator limits"}}
	if err := h.store.SaveAgent(failed); err != nil {
		t.Fatal(err)
	}
	f := &continuationSchedulerFixture{h: h, id: id, entered: make(chan continuationAttempt, 1), finish: make(chan error, 1)}
	f.clock.Store(time.Now().UnixNano())
	return f, MemberStatus{CurrentGeneration: exec.Generation, WorkContinuation: h.store.continuationStatus(id)}
}

func TestLegacyCapacityRequiresUnopenedSession(t *testing.T) {
	f, _ := legacyCapacityTurn(t)
	opts := adapterOptions(f.h.store, f.id)
	a, err := f.h.store.LoadAgent(f.id)
	if err != nil || !legacySessionAdmissionFailure(opts, a) {
		t.Fatal("expected unopened Session", err)
	}
	original := *a.Turn
	for _, change := range []func(*TurnRecord){
		func(turn *TurnRecord) { turn.Error += "\ncleanup pending" },
		func(turn *TurnRecord) { turn.StopIntent = stopIntentUser },
		func(turn *TurnRecord) { turn.WorkID = "other" },
	} {
		turn := original
		change(&turn)
		a.Turn = &turn
		if legacySessionAdmissionFailure(opts, a) {
			t.Fatal("unsafe recovery", turn)
		}
	}
	if err := f.h.store.Close(); err != nil {
		t.Fatal(err)
	}
	manager := roomManager{store: &Store{dir: filepath.Dir(filepath.Dir(f.h.store.dir))}, platformCatalog: defaultPlatformCatalog()}
	entry := roomIndexEntry{RoomIdentity: f.id.RoomIdentity}
	if err := manager.checkClosedWorkspaceSettledLocked(entry); err != nil {
		t.Fatal("unopened Lead blocked worker retirement", err)
	}
	if err := os.Mkdir(dshStateDir(opts.StatePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := manager.checkClosedWorkspaceSettledLocked(entry); err == nil {
		t.Fatal("backend artifacts require settlement")
	}
}

// Reopen the actual directory and original production startup reconciliation.
// Only the component and its independently stored settlement evidence are controlled.
func TestWorkContinuationRecoveryStartup(t *testing.T) {
	parallelFixtureTest(t)
	// Copy only after all writers have settled. Pause, request limits and
	// preparing the next turn still exercise the original live input owner.
	seed, settled := settledStartupTurn(t, "normal")
	if err := seed.h.store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"normal", "capacity", "before-input", "interrupted", "interrupted-reset", "configuration-upgrade", "configuration-limit-upgrade", "configuration-request-limit-upgrade", "prepared", "paused", "stop-intent", "unsettled", "hard-cancel", "hard-cancel-window", "workspace"} {
		t.Run(mode, func(t *testing.T) {
			var f *continuationSchedulerFixture
			s := settled
			switch mode {
			case "capacity":
				f, s = legacyCapacityTurn(t)
			case "before-input", "paused", "configuration-request-limit-upgrade", "prepared":
				f, s = settledStartupTurn(t, mode)
			default:
				path := t.TempDir()
				if err := os.CopyFS(path, os.DirFS(seed.h.store.dir)); err != nil {
					t.Fatal(err)
				}
				h := openRoomHarness(t, path, seed.id.RoomIdentity, 10*time.Second)
				if _, err := h.store.openPlatformInputStorage(seed.id, storageAdapters()); err != nil {
					t.Fatal(err)
				}
				f = &continuationSchedulerFixture{h: h, id: seed.id, entered: make(chan continuationAttempt, 8), finish: make(chan error, 8)}
				f.clock.Store(seed.clock.Load())
			}
			opens := f.opens.Load()
			root := s.WorkContinuation.WorkID
			snapshot, err := f.h.store.LoadAgent(f.id)
			if err != nil {
				t.Fatal(err)
			}
			saveTurn := func(status, end, message string) {
				t.Helper()
				snapshot.Turn.Status, snapshot.Turn.EndKind, snapshot.Turn.Error = status, end, message
				if err := f.h.store.SaveAgent(snapshot); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "interrupted", "interrupted-reset":
				saveTurn("running", "", "")
			case "configuration-upgrade":
				saveTurn("interrupted", "cancelled", "context canceled")
			case "hard-cancel", "hard-cancel-window":
				saveTurn("interrupted", "", "context canceled and snapshot invalid")
			}
			scheduling, err := f.h.store.loadScheduling(f.id)
			if err != nil {
				t.Fatal(err)
			}
			saveScheduling := func() {
				t.Helper()
				if err := f.h.store.saveScheduling(scheduling); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "stop-intent":
				scheduling.UserStop = &userStop{WorkID: root, ExpectedRevision: s.WorkContinuation.Revision, Turn: 1, Generation: s.WorkContinuation.Execution.Generation, ExecutionID: 1, Actor: humanCaller.Author, CreatedAt: time.Now().UTC()}
				saveScheduling()
			case "prepared":
				if _, err := f.h.store.prepareInputWork(f.h.ctx, f.id, inputstream.Execution{Generation: s.CurrentGeneration, Turn: 2}, s.WorkContinuation); err != nil {
					t.Fatal(err)
				}
				scheduling.Used++
				saveScheduling()
			case "workspace":
				target := sessionGenerationForOperation(strings.Repeat("d", 32))
				if err := f.h.store.save(adapterOptions(f.h.store, f.id).StatePath, sessionReference{Version: formatVersion, MemberIdentity: f.id, Directory: target, Pending: true}, maxPrivateFileBytes); err != nil {
					t.Fatal(err)
				}
				scheduling.SessionGeneration, scheduling.SessionStartUsed = target, scheduling.Used
				saveScheduling()
			case "hard-cancel":
				scheduling.SessionRecovery = &sessionRecovery{Stage: "backend", Blocked: true, Error: snapshot.Turn.Error}
				saveScheduling()
			}
			dir := filepath.Join(f.h.store.dir, "agents", f.id.MembershipID, s.CurrentGeneration)
			var data []byte
			if mode != "capacity" {
				data = writeContinuationBackend(t, dir, mode != "unsettled" && mode != "interrupted-reset", mode == "interrupted-reset")
			}
			f.reopenScheduler(t, mode)
			f.advance(time.Hour)
			if err := f.svc.resumeMembers(f.h.ctx); err != nil {
				t.Fatal(err)
			}
			if mode == "paused" || mode == "stop-intent" || mode == "unsettled" || mode == "hard-cancel" || mode == "hard-cancel-window" || mode == "workspace" {
				f.quiet(t)
				current := inspectMember(t, f.h.ctx, f.addr, f.id)
				if f.opens.Load() != opens {
					t.Fatal("blocked startup opened a backend", current)
				}
				if mode == "workspace" && (current.WorkContinuation == nil || current.WorkContinuation.AutoResumeAttempts != 0 || current.WorkContinuation.RetryGrants != 0 || current.WorkContinuation.Reason != "work_generation_requires_reconciliation") {
					t.Fatal("workspace change silently resumed/reset pending work", current)
				}
				if mode == "stop-intent" && current.WorkContinuation != nil {
					t.Fatal("durable stop did not close", current)
				}
				return
			}
			next := f.attempt(t)
			work := inspectContinuation(t, next.input)
			rotated := mode == "interrupted-reset" || strings.HasPrefix(mode, "configuration-")
			if work.WorkID != root || work.AutoResumeAttempts != 1 || (next.input.execution.Generation == s.CurrentGeneration) == rotated {
				t.Fatal(work)
			}
			if mode == "before-input" || mode == "capacity" {
				if len(work.Pages) != 0 || f.h.list(t).Members[0].ReadThrough != 0 {
					t.Fatal("startup invented delivery")
				}
				readInputStream(t, next.input, "original", roomStreamRef(f.id), 20, true)
			}
			if strings.HasPrefix(mode, "configuration-") {
				after, err := os.ReadFile(filepath.Join(dir, "backend.json"))
				if err != nil || string(after) != string(data) {
					t.Fatal("upgrade rewrote old backend evidence", err)
				}
			}
			f.finish <- nil
			number := uint64(2)
			if mode == "prepared" {
				number = 3
			}
			done := f.settled(t, number)
			if done.WorkContinuation != nil || f.h.list(t).Members[0].UnreadCount != 0 {
				t.Fatal(done)
			}
		})
	}
}

// Stopping normally permits resume. Separate settlement evidence can permit
// replacement even when no resumable native session survives.
func writeContinuationBackend(t *testing.T, dir string, stopped, settled bool) []byte {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if settled {
		if err := os.WriteFile(filepath.Join(dir, "settled.json"), []byte(`{"version":1}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ref := map[string]any{"version": 1, "sessionId": "old-controlled-session", "configSHA256": "test", "stopped": stopped}
	data, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backend.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	return data
}

// Rebuild the actual Room, input owner and member from a stopped fixture.
// Only the backend component and clock remain controlled.
func (f *continuationSchedulerFixture) reopenScheduler(t *testing.T, mode string) {
	t.Helper()
	opens := f.opens.Load()
	path := f.h.store.dir
	if err := f.h.store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(path, f.id.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	f.h.store = reopened
	room, err := NewRoom(f.h.store)
	if err != nil {
		t.Fatal(err)
	}
	f.h.rt, err = actorx.NewRuntime(f.h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.h.addr, err = f.h.rt.Spawn(room)
	if err != nil {
		t.Fatal(err)
	}
	f.h.scheduler, err = f.h.rt.Spawn(agents.NewTurnScheduler(f.h.id, agents.SchedulingSerial, nil))
	if err != nil {
		t.Fatal(err)
	}
	state, err := f.h.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	svc := &service{ctx: f.h.ctx, store: f.h.store, room: f.h.addr, info: ServiceInfo{RoomIdentity: f.h.id, ServiceEpoch: "reopened-service"}, unifiedInputs: true, inputAdapters: storageAdapters(), targets: map[string]actorx.Addr{}, dshProfiles: map[string]dshProfile{state.Members[0].Runner.Profile: {}}, cliPath: os.Args[0], endpoint: "http://127.0.0.1:1", maxTurns: 16}
	if strings.HasPrefix(mode, "configuration-") {
		svc.dshProfiles[state.Members[0].Runner.Profile] = dshProfile{BinaryPath: os.Args[0], Workspace: t.TempDir(), Instructions: "updated public instructions"}
	}
	if mode == "workspace" {
		svc.workspaceOperationID = strings.Repeat("d", 32)
	}
	if _, err := svc.inputStorage(f.id); err != nil {
		t.Fatal(err)
	}
	if err := svc.loadMembers(state); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(mode, "configuration-") && (!svc.recovered[0].recovery || svc.recovered[0].backendResume || !strings.Contains(svc.recovered[0].blocked, "requires settled Session rotation")) {
		t.Fatal("configuration mismatch did not require safe recovery", svc.recovered[0])
	}
	m := svc.newMember(f.id, state.Members[0].Runner, svc.recovered[0].state).(*MemberAgent)
	access, _, _ := accessFixture(t)
	backend := m.Backend.(dshBackend)
	backend.access, backend.inputService = access, svc
	backend.open = f.openComponent
	m.Backend = backend
	m.now = func() time.Time { return time.Unix(0, f.clock.Load()) }
	f.addr, err = f.h.spawn(m)
	if err != nil {
		t.Fatal(err)
	}
	svc.setTarget(f.id.MembershipID, f.addr)
	roomCall[MemberInfo](t, f.h, AttachMember{MemberIdentity: f.id, Target: f.addr})
	f.svc = svc
	if f.opens.Load() != opens {
		t.Fatal("startup ran before readiness")
	}
}

func TestWorkContinuationRecoveryCalendarOnlyAndLateInput(t *testing.T) {
	parallelFixtureTest(t)
	for _, mixed := range []bool{false, true} {
		t.Run(map[bool]string{false: "calendar-only", true: "mixed"}[mixed], func(t *testing.T) {
			state := historyRoom(1, "previously consumed")
			state.Members[0].ReadThrough = 1
			var due atomic.Bool
			due.Store(true)
			f := continuationSchedulerState(t, state, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
				continuationRecoveryConfig(f, m, b)
				m.AdditionalWorkReady = due.Load
			})
			a := f.attempt(t)
			due.Store(false)
			snapshot, err := f.h.store.LoadAgent(f.id)
			if err != nil || snapshot.Turn.WorkID != "" {
				t.Fatal("calendar-only prebuilt input work", snapshot, err)
			}
			// An empty formal read is still Calendar-only.
			readInputStream(t, a.input, "empty", roomStreamRef(f.id), 20, true)
			snapshot, err = f.h.store.LoadAgent(f.id)
			if err != nil || snapshot.Turn.WorkID != "" {
				t.Fatal(snapshot, err)
			}
			if !mixed {
				f.finish <- nil
				done := f.settled(t, 1)
				if done.WorkContinuation != nil || done.Agent.Turn.WorkID != "" {
					t.Fatal(done)
				}
				return
			}
			appendMemberInput(t, f.h, 2, 2)
			readInputStream(t, a.input, "late", roomStreamRef(f.id), 20, true)
			root := inspectContinuation(t, a.input).WorkID
			snapshot, err = f.h.store.LoadAgent(f.id)
			if err != nil || snapshot.Turn.WorkID != root {
				t.Fatal(snapshot, err)
			}
			f.finish <- dsh.ErrUnavailable
			first := f.settled(t, 1)
			if first.Agent.Turn.WorkID != root {
				t.Fatal("worker lost late input association", first)
			}
			f.advanceToWorkRetry(t, first)
			next := f.attempt(t)
			if inspectContinuation(t, next.input).WorkID != root {
				t.Fatal("mixed continuation changed root")
			}
			f.finish <- nil
			done := f.settled(t, 2)
			if done.WorkContinuation != nil || done.Agent.Turn.EndKind != "end_turn" {
				t.Fatal(done)
			}
		})
	}
}

func TestWorkContinuationRecoveryWaitsForOwnedCleanupAndPause(t *testing.T) {
	parallelFixtureTest(t)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
		open := b.open
		b.open = func(ctx context.Context, opts dsh.Options) (dshComponent, error) {
			component, err := open(ctx, opts)
			component.(*adapterComponent).close = func(context.Context) error { entered <- struct{}{}; <-release; return nil }
			return component, err
		}
	})
	a := f.attempt(t)
	readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
	f.finish <- dsh.ErrUnavailable
	select {
	case <-entered:
	case <-f.h.ctx.Done():
		t.Fatal("cleanup never entered")
	}
	f.advance(time.Hour)
	f.quiet(t)
	active := inspectMember(t, f.h.ctx, f.addr, f.id)
	if !active.Active || f.opens.Load() != 1 {
		t.Fatal("old process not joined before replacement", active)
	}
	controlMember(t, f.h, f.addr, f.id, "pause", *active.Notification, false, false)
	close(release)
	f.settled(t, 1)
	f.advance(time.Hour)
	f.quiet(t)
	if f.opens.Load() != 1 {
		t.Fatal("pause overwritten by cleanup callback")
	}
}

func TestWorkContinuationRecoveryActionOutcomes(t *testing.T) {
	parallelFixtureTest(t)
	for _, outcome := range []string{"succeeded", "unknown"} {
		t.Run(outcome, func(t *testing.T) {
			action := referenceExecuteTest(t, "discussion")
			action.result = func(int) platform.TargetActionResult { return action.outcome(outcome, "never") }
			if _, err := action.run(); err != nil {
				t.Fatal(err)
			}
			action.h.store.mu.Lock()
			records, err := action.h.store.loadActionsLocked(action.h.id)
			action.h.store.mu.Unlock()
			if err != nil || len(records) != 1 {
				t.Fatal(records, err)
			}
			f := continuationSchedulerWith(t, continuationRecoveryConfig)
			a := f.attempt(t)
			readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
			// This combination uses the ledger's supported context-free shape.
			records[0].Request.UnitRef, records[0].Request.ObjectRef = "", ""
			f.h.store.mu.Lock()
			err = f.h.store.saveActionLocked(f.id, records[0])
			f.h.store.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			path := f.h.store.actionPath(f.id, action.q.ID)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			f.finish <- dsh.ErrUnavailable
			f.settled(t, 1)
			f.advance(time.Hour)
			if outcome == "unknown" {
				f.quiet(t)
				if f.opens.Load() != 1 {
					t.Fatal("unknown action allowed a replacement")
				}
				if err := f.svc.checkSessionRecovery(f.id); err == nil {
					t.Fatal("unknown ledger gate lost")
				}
			} else {
				next := f.attempt(t)
				q := action.q
				q.UnitRef, q.ObjectRef = "", ""
				q.TurnNumber = next.input.execution.Turn
				receipt, err := f.h.store.existingReferenceAction(f.id, q)
				if err != nil || receipt == nil || receipt.Status != "succeeded" {
					t.Fatal(receipt, err)
				}
				f.finish <- nil
				f.settled(t, 2)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) || action.calls.Load() != 1 {
				t.Fatal("recovery changed/reissued original action", err)
			}
		})
	}
}

func TestWorkContinuationRecoverySharedDeliveryBarrier(t *testing.T) {
	parallelFixtureTest(t)
	for _, confirmed := range []bool{false, true} {
		t.Run(map[bool]string{false: "unconfirmed", true: "confirmed"}[confirmed], func(t *testing.T) {
			f := continuationSchedulerWith(t, continuationRecoveryConfig)
			a := f.attempt(t)
			readInputStream(t, a.input, "room", roomStreamRef(f.id), 20, true)
			if _, err := f.svc.configureSharedMembers(f.h.ctx, 0, []MemberIdentity{f.id}); err != nil {
				t.Fatal(err)
			}
			receiveSharedFixture(t, a.input, "shared", "42")
			readInputStream(t, a.input, "shared", sharedRef(t, a.input), 20, confirmed)
			original := inspectContinuation(t, a.input)
			f.finish <- dsh.ErrUnavailable
			f.settled(t, 1)
			f.advance(time.Hour)
			if !confirmed {
				f.quiet(t)
				if f.opens.Load() != 1 || f.svc.checkSessionRecovery(f.id) == nil {
					t.Fatal("shared barrier allowed replacement")
				}
				return
			}
			next := f.attempt(t)
			v := inspectContinuation(t, next.input)
			if v.WorkID != original.WorkID || len(v.Pages) != 2 || v.Pages[1].Evidence == nil || v.Pages[1].Shared == nil || v.Pages[1].Shared.Request.Grant != original.Pages[1].Shared.Request.Grant {
				t.Fatal(v)
			}
			f.finish <- nil
			f.settled(t, 2)
		})
	}
}

func TestWorkContinuationRecoveryExplicitRetryAfterFaultExhaustion(t *testing.T) {
	parallelFixtureTest(t)
	f := continuationSchedulerWith(t, continuationRecoveryConfig)
	a := f.attempt(t)
	readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
	root := inspectContinuation(t, a.input).WorkID
	for i := 0; i <= 3; i++ {
		f.finish <- dsh.ErrUnavailable
		f.settled(t, uint64(i+1))
		f.advance(time.Hour)
		if i < 3 {
			f.attempt(t)
		}
	}
	f.quiet(t)
	if _, err := f.svc.control(f.h.ctx, apiRequest{AgentID: f.id.AgentID, MembershipID: f.id.MembershipID}, "enable"); err != nil {
		t.Fatal(err)
	}
	next := f.attempt(t)
	w := inspectContinuation(t, next.input)
	if w.WorkID != root || w.RetryGrants != 1 || w.AutoResumeAttempts != 1 {
		t.Fatal(w)
	}
	f.finish <- nil
	f.settled(t, 5)
}

func TestWorkContinuationRecoveryDiscussionRestartPreservesPending(t *testing.T) {
	parallelFixtureTest(t)
	f := continuationSchedulerWith(t, continuationRecoveryConfig)
	a := f.attempt(t)
	readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	s := f.settled(t, 1)
	if _, err := f.svc.startDiscussionRestart(apiRequest{Caller: humanCaller, RestartID: strings.Repeat("a", 32)}); err != nil {
		t.Fatal(err)
	}
	result := awaitDiscussion(t, f.svc)
	now := inspectMember(t, f.h.ctx, f.addr, f.id)
	if result.Status != "failed" || now.WorkContinuation == nil || now.WorkContinuation.WorkID != s.WorkContinuation.WorkID || !now.Paused || now.WorkContinuation.AutoResumeAttempts != 0 {
		t.Fatal(result, now)
	}
	f.advance(time.Hour)
	f.quiet(t)
	room, err := f.h.store.LoadRoom()
	if err != nil || room.ClearedThrough != 0 {
		t.Fatal("discussion restart discarded protected inputs", room, err)
	}
}

func TestWorkContinuationRecoveryRemovalDoesNotTransferRoot(t *testing.T) {
	parallelFixtureTest(t)
	f := continuationSchedulerWith(t, continuationRecoveryConfig)
	a := f.attempt(t)
	readInputStream(t, a.input, "read", roomStreamRef(f.id), 20, true)
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	f.settled(t, 1)
	if _, err := f.svc.remove(apiRequest{AgentID: f.id.AgentID, MembershipID: f.id.MembershipID}); err != nil {
		t.Fatal(err)
	}
	fresh := f.id
	fresh.MembershipID = "replacement-membership"
	roomCall[MemberInfo](t, f.h, AddMember{MemberIdentity: fresh, Runner: RunnerConfig{Kind: "dsh", Profile: "fixture-ignore"}, Target: f.h.target})
	if _, err := f.svc.inputStorage(fresh); err != nil {
		t.Fatal(err)
	}
	if f.h.store.continuationStatus(fresh) != nil {
		t.Fatal("old work transferred to a new membership")
	}
	if _, err := f.h.store.LoadAgent(f.id); !errors.Is(err, ErrIdentity) {
		t.Fatal("removed membership retained admission", err)
	}
	f.advance(time.Hour)
	f.quiet(t)
}

func TestWorkContinuationRecoveryPrivateInputWithoutRoomUnread(t *testing.T) {
	parallelFixtureTest(t)
	f := continuationSchedulerState(t, historyRoom(0, ""), func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
		p := f.h.store.continuationInputHandle(f.id)
		receivePlatform(t, p, storedGitLab(f.id, "private", "events", "7", "42", "saved private request"))
	})
	a := f.attempt(t)
	readInputStream(t, a.input, "private", streamFor(t, a.input, "saved private request"), 20, true)
	root := inspectContinuation(t, a.input)
	f.finish <- dsh.ErrUnavailable
	f.settled(t, 1)
	f.advance(16 * time.Second)
	next := f.attempt(t)
	work := inspectContinuation(t, next.input)
	context, err := next.input.continuationContext(f.h.ctx, true)
	if err != nil || work.WorkID != root.WorkID || len(work.Pages) != 1 || work.Pages[0].Kind != "" || work.Pages[0].Evidence == nil || len(context.Streams) != 1 || context.MaterialCount != 1 {
		t.Fatal(work, context, err)
	}
	f.finish <- nil
	f.settled(t, 2)
}
