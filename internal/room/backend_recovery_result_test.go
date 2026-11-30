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

func TestSessionRecoveryTransportHistoryRecognizesOnlyKnownEnvelope(t *testing.T) {
	known := errors.Join(errBackendPaused, fmt.Errorf("DSH open during initialize (execution exit status 7): %w: %w", dsh.ErrTransportClosed, io.EOF), errors.New("DSH did not open a session")).Error()
	for _, tc := range []struct {
		text string
		want bool
	}{
		{known, true}, {"tool output mentions ACP transport EOF", false}, {known + "\nunknown operation", false}, {known + "\n" + dsh.ErrAuthentication.Error(), false},
	} {
		if got := recoverableDSHHistory(AgentSnapshot{Turn: &TurnRecord{Status: "failed", StopIntent: stopIntentNone, Error: tc.text}}); got != tc.want {
			t.Fatal(tc, got)
		}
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
