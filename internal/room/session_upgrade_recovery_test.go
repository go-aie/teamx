package room

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

func TestSessionRecoveryStartupRejectsInvalidConfiguration(t *testing.T) {
	h := newRoomHarness(t, historyRoom(1, "pending"), nil)
	id := h.memberID("A", "generation-A")
	opts := adapterOptions(h.store, id)
	ref := sessionReference{Version: formatVersion, MemberIdentity: id, Directory: "session.json.dsh"}
	if err := h.store.save(opts.StatePath, ref, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	dir := dshStateDir(opts.StatePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backend.json"), []byte(`{"version":1,"sessionId":"old","configSHA256":"test","stopped":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	// A malformed saved capability must not bypass current configuration checks,
	// even though the original backend has normal shutdown evidence.
	if err := os.WriteFile(computerSnapshotPath(opts, ref.Directory), []byte(`{"enabled":`), 0600); err != nil {
		t.Fatal(err)
	}
	state, _ := h.store.LoadRoom()
	svc := &service{store: h.store, info: ServiceInfo{RoomIdentity: h.id, ServiceEpoch: "new-service"},
		cliPath: os.Args[0], endpoint: "http://127.0.0.1:1", dshProfiles: map[string]dshProfile{state.Members[0].Runner.Profile: {}}}
	got, err := svc.inspectBackendRecovery(opts, state.Members[0].Runner, AgentSnapshot{MemberIdentity: id}, true)
	if err != nil || got.resume || got.recovery || !strings.Contains(got.blocked, "configuration") {
		t.Fatalf("invalid configuration accepted: result=%+v error=%v", got, err)
	}
}

func TestSessionRecoveryAdmissionKeepsCompletedInputInspection(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var requesting atomic.Bool
	var polls atomic.Int32
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
		inputs := m.Inputs
		m.Inputs = func(ctx context.Context) (unifiedInputStatus, error) {
			if requesting.Load() {
				polls.Add(1)
			}
			return inputs(ctx)
		}
		m.RequestRecovery = func(ctx context.Context, id MemberIdentity, from string) error {
			requesting.Store(true)
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
			defer requesting.Store(false)
			return f.svc.requestMemberRecovery(ctx, id, from)
		}
	})
	defer close(release)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	f.finish <- dsh.ErrUnavailable
	f.settled(t, 1)
	f.advance(16 * time.Second)
	select {
	case <-entered:
	case <-f.h.ctx.Done():
		t.Fatal("recovery admission did not start")
	}
	// Like ordinary turn admission, an in-flight recovery must finish against
	// the completed inspection. A fresh poll can otherwise invalidate admission
	// repeatedly; the lifecycle coordinator still rechecks actual settlement.
	f.quiet(t)
	if n := polls.Load(); n != 0 {
		t.Fatalf("input inspection restarted %d times during recovery admission", n)
	}
}

func TestSessionRecoveryAdmissionContentionBackoff(t *testing.T) {
	for _, mode := range []string{"busy", "conflict", "pause"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
				continuationRecoveryConfig(f, m, b)
				m.RequestRecovery = func(ctx context.Context, id MemberIdentity, from string) error {
					if calls.Add(1) <= 2 {
						if mode == "conflict" {
							return ErrConflict
						}
						return ErrBusy
					}
					return f.svc.requestMemberRecovery(ctx, id, from)
				}
			})
			a := f.attempt(t)
			readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
			root := inspectContinuation(t, a.input).WorkID
			f.finish <- dsh.ErrUnavailable
			f.settled(t, 1)
			f.advance(16 * time.Second)
			first := waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool {
				return s.SessionRecovery != nil && s.SessionRecovery.Stage == "admission"
			})
			if first.Notice == nil || !strings.Contains(first.Notice.Message, "下次检查") || !strings.Contains(first.Error, "admission") {
				t.Fatal("contention hidden", first)
			}
			f.advance(200 * time.Millisecond)
			second := waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool {
				return s.SessionRecovery != nil && s.SessionRecovery.Attempts > first.SessionRecovery.Attempts
			})
			if second.SessionRecovery.NextAt.Sub(time.Unix(0, f.clock.Load())) < time.Second {
				t.Fatal("persistent contention kept rapid retry", second.SessionRecovery)
			}
			// The same persisted retry is loaded after restart, without a new
			// allowance or a new target generation.
			m := &MemberAgent{Options: adapterOptions(f.h.store, f.id), Store: f.h.store,
				Backend: dshBackend{store: f.h.store}, SessionMaxTurns: 16, now: func() time.Time { return time.Unix(0, f.clock.Load()) }}
			if err := m.initializeScheduling(); err != nil || m.sessionRecovery == nil ||
				m.sessionRecovery.Stage != second.SessionRecovery.Stage ||
				m.sessionRecovery.Attempts != second.SessionRecovery.Attempts ||
				!m.sessionRecovery.NextAt.Equal(second.SessionRecovery.NextAt) ||
				m.sessionRecovery.Error != second.SessionRecovery.Error ||
				m.sessionRecovery.Blocked != second.SessionRecovery.Blocked {
				t.Fatal("retry changed on reload", m.sessionRecovery, err)
			}
			f.quiet(t)
			if n := calls.Load(); n != 2 {
				t.Fatal("retry ran before deadline", n)
			}
			if mode == "pause" {
				controlMember(t, f.h, f.addr, f.id, "pause", *second.Notification, false, false)
				f.advance(time.Hour)
				f.quiet(t)
				if calls.Load() != 2 {
					t.Fatal("recovery ignored pause")
				}
				return
			}
			f.advance(2 * time.Second)
			next := f.attempt(t)
			if work := inspectContinuation(t, next.input); work.WorkID != root || work.AutoResumeAttempts != 1 || next.input.execution.Generation == a.input.execution.Generation {
				t.Fatal("recovery lost original work", work)
			}
			f.finish <- nil
			done := f.settled(t, 2)
			if done.WorkContinuation != nil || done.SessionRecovery != nil || done.Error != "" {
				t.Fatal("completed recovery retained failure", done)
			}
		})
	}
}

func TestSessionRecoveryNoticeUsesActualWaitAndBlock(t *testing.T) {
	for _, mode := range []string{"startup", "environment", "admission", "threshold-admission", "input-blocked", "user-paused", "internal-paused"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now()
			m := &MemberAgent{Backend: dshBackend{}, SessionMaxTurns: 16, enabled: true, paused: true,
				RecoveryPending: true, recoveryArmed: true, BackendBlocked: "backend configuration changed", now: func() time.Time { return now }}
			want := ""
			switch mode {
			case "startup":
				m.recoveryArmed = false
				want = "服务就绪"
			case "environment":
				m.CapabilityReady = func() bool { return false }
				want = "运行环境"
			case "admission", "threshold-admission":
				m.sessionRecovery = &sessionRecovery{Stage: "admission", NextAt: now.Add(time.Minute)}
				if mode == "threshold-admission" {
					m.RecoveryPending, m.recoveryArmed = false, false
				}
				want = "下次检查"
			case "input-blocked":
				m.inputStatus = &unifiedInputStatus{Blocked: "action outcomes require inspection"}
				want = "恢复受阻"
			case "user-paused":
				m.enabled = false
			}
			s := m.status()
			if mode == "user-paused" {
				if s.Status == "recovering" {
					t.Fatal("user pause hidden", s)
				}
				return
			}
			if mode == "input-blocked" {
				if s.Status == "recovering" || !strings.Contains(s.Error, m.inputStatus.Blocked) {
					t.Fatal("blocked recovery shown as progressing", s)
				}
			} else if s.Status != "recovering" {
				t.Fatal("internal pause treated as user pause", s)
			}
			if s.Notice == nil || !strings.Contains(s.Notice.Message, want) || strings.Contains(s.Notice.Message, "backend configuration changed") {
				t.Fatal("missing or unsafe recovery notice", s.Notice)
			}
		})
	}
}

func TestSessionRecoveryLimitRequiresExactUnfinishedWork(t *testing.T) {
	f := newContinuationSchedulerFixture(t)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	original := f.settled(t, 1).Agent
	for _, mode := range []string{"limit", "request-limit", "stop", "refusal", "mixed-failure", "other-work", "other-generation", "other-turn", "completed"} {
		t.Run(mode, func(t *testing.T) {
			a := *original
			turn := *a.Turn
			a.Turn = &turn
			switch mode {
			case "request-limit":
				turn.EndKind = "max_turn_requests"
			case "stop":
				turn.StopIntent = stopIntentUser
			case "refusal":
				turn.EndKind = "refusal"
			case "mixed-failure":
				turn.EndKind = "" // workEndKind rejects joined hard failures.
			case "other-work":
				turn.WorkID = "other-work"
			case "other-generation":
				turn.WorkGeneration = "session.json.dsh-other"
			case "other-turn":
				turn.Number++
			case "completed":
				turn.Status = "completed"
			}
			if got, want := f.svc.limitedInputWork(a), mode == "limit" || mode == "request-limit"; got != want {
				t.Fatalf("limited work candidate=%v, want %v", got, want)
			}
		})
	}
}
