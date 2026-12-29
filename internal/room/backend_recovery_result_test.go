package room

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

func TestSessionRecoveryRechecksFreshOpenResult(t *testing.T) {
	for _, mode := range []string{"recover", "permanent", "unsettled", "pause"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newRoomHarnessWithTimeout(t, historyRoom(0, ""), nil, 2*time.Minute)
				id := h.memberID("A", "generation-A")
				svc := &service{ctx: h.ctx, store: h.store, info: ServiceInfo{RoomIdentity: h.id}, room: h.addr, targets: map[string]actorx.Addr{}, dshProfiles: map[string]dshProfile{"fixture-ignore": {}}}
				var opens atomic.Int32
				backend := dshBackend{store: h.store, open: func(_ context.Context, opts dsh.Options) (dshComponent, error) {
					switch opens.Add(1) {
					case 1:
						return &adapterComponent{run: func(context.Context, string) (dsh.TurnResult, error) { return dsh.TurnResult{}, dsh.ErrUnavailable }}, nil
					case 2:
						if mode != "unsettled" {
							if err := os.MkdirAll(opts.StateDir, 0700); err != nil {
								return nil, err
							}
							if err := os.WriteFile(filepath.Join(opts.StateDir, "settled.json"), []byte(`{"version":1}`), 0600); err != nil {
								return nil, err
							}
						}
						failure := fmt.Errorf("%w: %w", dsh.ErrTransportClosed, io.EOF)
						if mode == "permanent" {
							failure = errors.Join(failure, dsh.ErrAuthentication)
						}
						return nil, failure
					default:
						return &adapterComponent{run: func(context.Context, string) (dsh.TurnResult, error) {
							return dsh.TurnResult{StopReason: "end_turn"}, nil
						}}, nil
					}
				}}
				addr, err := h.spawn(&MemberAgent{Options: adapterOptions(h.store, id), Store: h.store, Room: h.addr, Backend: hiddenLifecycleBackend{backend}, SessionMaxTurns: 16, RequestRecovery: svc.requestMemberRecovery})
				if err != nil {
					t.Fatal(err)
				}
				svc.setTarget(id.MembershipID, addr)
				controlMember(t, h, addr, id, "run", UnreadChanged{MemberIdentity: id}, false, false)
				automaticPost(t, h, addr, id, 1)
				first := waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 1 })
				second := waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 2 })
				if second.SessionRecovery == nil || second.SessionRecovery.Attempts != 1 || !strings.Contains(second.SessionRecovery.Error, "ACP transport EOF") {
					t.Fatal("new failure retained old recovery result", second)
				}
				if mode == "permanent" || mode == "unsettled" {
					if second.Status == "recovering" || !second.SessionRecovery.Blocked || !second.SessionRecovery.NextAt.IsZero() {
						t.Fatal("blocked result retained a future retry", second)
					}
					time.Sleep(time.Minute)
					synctest.Wait()
					if opens.Load() != 2 {
						t.Fatal("unsafe open was retried")
					}
				} else {
					if second.Status != "recovering" || !second.SessionRecovery.NextAt.After(first.SessionRecovery.NextAt) || second.SessionRecovery.NextAt.Sub(time.Now()) < 14*time.Second {
						t.Fatal("fresh EOF did not rearm backoff", second)
					}
					if mode == "pause" {
						controlMember(t, h, addr, id, "pause", UnreadChanged{MemberIdentity: id}, false, false)
					}
					time.Sleep(time.Until(second.SessionRecovery.NextAt))
					if mode == "pause" {
						synctest.Wait()
						if s := inspectMember(t, h.ctx, addr, id); !s.Paused || s.Status == "recovering" || opens.Load() != 2 {
							t.Fatal("retry overrode pause", s)
						}
					} else {
						last := waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 3 })
						if last.SessionRecovery != nil || last.Error != "" || last.SessionTurns.Total != 3 || last.Rotation.OperationID == second.Rotation.OperationID {
							t.Fatal("fresh open failed to recover in a new operation", last)
						}
					}
				}
				if saved, err := h.store.loadScheduling(id); err != nil || mode == "permanent" && (!saved.SessionRecovery.Blocked || !saved.SessionRecovery.NextAt.IsZero()) {
					t.Fatal("latest decision was not durable", saved, err)
				}
			})
		})
	}
}

func TestSessionRecoveryAfterPrelaunchFailure(t *testing.T) {
	t.Setenv("TEAMX_PRELAUNCH_TEST_KEY", "offline-only")
	for _, mode := range []string{"recover", "restart", "pause", "missing-directory"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newRoomHarness(t, historyRoom(0, ""), nil)
				id := h.memberID("A", "generation-A")
				opts := adapterOptions(h.store, id)
				svc := &service{ctx: h.ctx, store: h.store, info: ServiceInfo{RoomIdentity: h.id, ServiceEpoch: "current-service"}, room: h.addr, targets: map[string]actorx.Addr{}, dshProfiles: map[string]dshProfile{"fixture-ignore": {}}}
				var opens, runs atomic.Int32
				backend := dshBackend{store: h.store, profile: dshProfile{
					BinaryPath: os.Args[0], BinaryArgs: []string{"-test.run=^$"}, Workspace: t.TempDir(),
					Artifact: dsh.Artifact{Source: "offline-only", Version: "1"},
					Model:    dsh.ModelConfig{Protocol: "openai-completions", BaseURL: "http://127.0.0.1:1/v1", ModelID: "fixture", APIKeyEnv: "TEAMX_PRELAUNCH_TEST_KEY"},
				}, open: func(ctx context.Context, options dsh.Options) (dshComponent, error) {
					if opens.Add(1) == 1 {
						// Fail inside the real component before any execution. No
						// test-authored settlement substitutes for component cleanup.
						expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
						defer cancel()
						session, err := dsh.Open(expired, options)
						if session == nil {
							return nil, err
						}
						return session, err
					}
					return &adapterComponent{run: func(context.Context, string) (dsh.TurnResult, error) {
						runs.Add(1)
						return dsh.TurnResult{StopReason: "end_turn"}, nil
					}}, nil
				}}
				if mode == "missing-directory" {
					// Historical absence alone must never acquire settlement proof.
					ref := sessionReference{Version: formatVersion, MemberIdentity: id, Directory: "session.json.dsh"}
					if err := h.store.save(opts.StatePath, ref, maxPrivateFileBytes); err != nil {
						t.Fatal(err)
					}
					agent := AgentSnapshot{Turn: &TurnRecord{Status: "failed", Error: "cannot inspect owned DSH processes: context deadline exceeded"}}
					r, err := svc.inspectBackendRecovery(opts, RunnerConfig{Profile: "fixture-ignore"}, agent, true)
					if err != nil || r.recovery || r.blocked == "" || backend.checkRotationClosed(opts, ref.Directory, false) == nil {
						t.Fatal("missing history was accepted as unstarted", r, err)
					}
					if _, err := os.Lstat(dshStateDir(opts.StatePath)); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("recovery manufactured missing evidence", err)
					}
					return
				}
				addr, err := h.spawn(&MemberAgent{Options: opts, Store: h.store, Room: h.addr, Backend: hiddenLifecycleBackend{backend}, SessionMaxTurns: 16, PersistentScheduling: true, RequestRecovery: svc.requestMemberRecovery})
				if err != nil {
					t.Fatal(err)
				}
				svc.setTarget(id.MembershipID, addr)
				controlMember(t, h, addr, id, "run", UnreadChanged{MemberIdentity: id}, false, false)
				automaticPost(t, h, addr, id, 1)
				first := waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 1 })
				if first.Status != "recovering" || first.SessionRecovery == nil || runs.Load() != 0 {
					t.Fatal("prelaunch failure did not enter safe recovery", first)
				}
				// Startup must recognize the same component-authored settlement.
				r, err := svc.inspectBackendRecovery(opts, RunnerConfig{Profile: "fixture-ignore"}, *first.Agent, true)
				if err != nil || !r.recovery || r.resume {
					t.Fatal("restart lost prelaunch recovery eligibility", r, err)
				}
				if mode == "restart" {
					_ = addr.Stop(nil)
					if _, err := addr.Wait(h.ctx); err != nil {
						t.Fatal(err)
					}
					state, err := h.store.LoadRoom()
					if err != nil {
						t.Fatal(err)
					}
					svc.cliPath, svc.endpoint, svc.maxTurns = os.Args[0], "http://127.0.0.1:1", 16
					if err := svc.loadMembers(state); err != nil {
						t.Fatal(err)
					}
					member := svc.newMember(id, state.Members[0].Runner, svc.recovered[0].state).(*MemberAgent)
					member.Backend = hiddenLifecycleBackend{backend}
					addr, err = h.spawn(member)
					if err != nil {
						t.Fatal(err)
					}
					svc.setTarget(id.MembershipID, addr)
					if err := svc.resumeMembers(h.ctx); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "pause" {
					controlMember(t, h, addr, id, "pause", UnreadChanged{MemberIdentity: id}, false, false)
				}
				time.Sleep(time.Until(first.SessionRecovery.NextAt))
				if mode == "pause" {
					synctest.Wait()
					if s := inspectMember(t, h.ctx, addr, id); !s.Paused || opens.Load() != 1 {
						t.Fatal("prelaunch retry ignored user pause", s)
					}
					return
				}
				last := waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 2 })
				if last.Paused || last.Error != "" || last.SessionRecovery != nil || opens.Load() != 2 || runs.Load() != 1 || last.SessionGeneration == first.SessionGeneration {
					t.Fatal("prelaunch failure did not recover exactly once", last, opens.Load(), runs.Load())
				}
			})
		})
	}
}

type classifiedFactory struct {
	agent.Factory
	retry, limit error
}

func (f classifiedFactory) ClassifyFailure(err error) agent.FailureFacts {
	switch {
	case errors.Is(err, f.retry):
		return agent.FailureFacts{Retryable: true, SessionDisabled: true}
	case errors.Is(err, f.limit):
		return agent.FailureFacts{Stop: agent.StopTokenLimit}
	}
	return agent.FailureFacts{}
}

func (f classifiedFactory) ClassifyDiagnostic(text string) agent.FailureFacts {
	if text == "fixture context exhausted" {
		return agent.FailureFacts{Model: agent.ModelContextWindowExceeded}
	}
	return agent.FailureFacts{Retryable: f.retry != nil && strings.Contains(text, f.retry.Error())}
}

func TestSessionRecoverySelectedClassifier(t *testing.T) {
	f := classifiedFactory{defaultBackendFactory, errors.New("fixture offline"), errors.New("fixture limit")}
	b := dshBackend{factory: f}
	failure := b.failure(f.retry)
	a := AgentSnapshot{Turn: &TurnRecord{Status: "failed", Error: failure.Error()}}
	if !errors.Is(failure, errBackendDisabled) || !b.recoverableFailure(failure) || !b.recoverableHistory(a) {
		t.Fatal("lost selected factory failure", failure)
	}
	if got := workTurnEndKind(b, b.failure(f.limit)); got != "max_tokens" {
		t.Fatal("lost adapter limit", got)
	}
	a.Turn.StopIntent = stopIntentUser
	if b.recoverableHistory(a) {
		t.Fatal("adapter bypassed stop")
	}
	a.Turn.StopIntent = stopIntentNone
	for _, barrier := range []error{ErrIdentity, ErrVersion, ErrCommitUnknown, ErrStoreClosed} {
		mixed := errors.Join(failure, barrier)
		a.Turn.Error = mixed.Error()
		if b.recoverableFailure(mixed) || b.recoverableHistory(a) || workTurnEndKind(b, errors.Join(f.limit, barrier)) != "" {
			t.Fatal("adapter bypassed host barrier", barrier)
		}
	}
	b.factory = struct{ agent.Factory }{defaultBackendFactory}
	a.Turn.Error = failure.Error()
	if b.recoverableHistory(a) || b.recoverableFailure(failure) || workTurnEndKind(b, f.limit) != "" {
		t.Fatal("failure evidence leaked to another factory")
	}
}

type delayedMemberInspection struct{ release chan struct{} }

func (m delayedMemberInspection) Bindings() []actorx.Binding {
	return []actorx.Binding{actorx.Handle(m.Inspect)}
}
func (m delayedMemberInspection) Inspect(_ actorx.Context, _ InspectMember) (MemberStatus, error) {
	<-m.release
	return MemberStatus{Status: "idle"}, nil
}

func TestMemberListInspectionDelayIsNotExecutionFailure(t *testing.T) {
	h := newRoomHarness(t, historyRoom(0, ""), nil)
	release := make(chan struct{})
	addr, err := h.rt.Spawn(delayedMemberInspection{release: release})
	if err != nil {
		t.Fatal(err)
	}
	defer close(release)
	svc := &service{ctx: h.ctx, store: h.store, info: ServiceInfo{RoomIdentity: h.id}, room: h.addr, targets: map[string]actorx.Addr{"generation-A": addr}}
	members, err := svc.members(h.ctx)
	if err != nil || len(members.Members) != 1 {
		t.Fatal(members, err)
	}
	s := members.Members[0]
	if s.Status != "status_delayed" || s.Execution == nil || s.Execution.Error != "" || s.Execution.SessionResetRequired || s.Execution.Notice == nil || s.Execution.Notice.Code != "status_delayed" {
		t.Fatal("inspection timeout became an execution failure", s)
	}
}
