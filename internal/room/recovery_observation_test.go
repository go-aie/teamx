package room

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

func TestRecoveryPollingObservesProjectionWithoutBusinessScan(t *testing.T) {
	h, p, svc, link := inputSourceFixture(t)
	svc.unifiedInputs, svc.inputAdapters = true, storageAdapters()
	m := svc.newMember(link.MemberIdentity, h.list(t).Members[0].Runner, nil).(*MemberAgent)
	// An open work root during an ordinary active turn is not recovery admission.
	p.continuation.Store(&workContinuationView{WorkID: "running-work"})
	expected, err := svc.inputStatus(h.ctx, link.MemberIdentity)
	if err != nil {
		t.Fatal(err)
	}
	before, err := m.Inputs(h.ctx)
	if err != nil || before.Blocked != expected.Blocked || before.Ready != expected.Ready {
		t.Fatal("running work triggered recovery inspection", expected, before, err)
	}
	path := h.store.inputEventPath(InboxEntry{MemberIdentity: link.MemberIdentity, Location: link.Location, sourceRef: link.SourceRef})
	if err := os.WriteFile(path, []byte("damaged saved association"), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := m.Inputs(h.ctx)
	if err != nil || after.Blocked != before.Blocked || after.Ready != before.Ready {
		t.Fatal("poll rebuilt business state", before, after, err)
	}
	p.continuation.Store(nil)
	// Execution admission remains authoritative, including facts not used by a
	// status observation. A projection can never bypass this gate.
	if err := m.CheckContinuation(h.ctx); err == nil {
		t.Fatal("recovery admitted damaged association")
	}
}

func TestRecoveryStalledInputChecksBeforeClaimAndCheckpoint(t *testing.T) {
	b := newControlledBackend()
	var claims atomic.Int32
	now := time.Now()
	failure := errors.New("saved action outcome requires inspection")
	h, addr, id := memberHarness(t, b, nil, func(m *MemberAgent) {
		m.now = func() time.Time { return now }
		m.Inputs = func(context.Context) (unifiedInputStatus, error) {
			return unifiedInputStatus{Pending: 1, Ready: true, Recovery: &inputstream.InputStall{}}, nil
		}
		m.CheckContinuation = func(context.Context) error { return failure }
		m.ClaimInputRecovery = func(context.Context) error { claims.Add(1); return failure }
	})
	waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return s.InputRecovery != nil })
	controlMember(t, h, addr, id, "run", UnreadChanged{MemberIdentity: id, Revision: 1, LatestSeq: 1, NewestUnreadSeq: 1, UnreadCount: 1}, false, false)
	s := waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return !s.Active && s.Error == failure.Error() })
	if b.opens.Load() != 0 || claims.Load() != 0 || s.Agent.TurnNumber != 0 {
		t.Fatal("denied recovery changed the turn or claimed input", s, claims.Load(), b.opens.Load())
	}
}

func TestRecoveryAdmissionFailureBacksOffAndRechecks(t *testing.T) {
	var checks atomic.Int32
	var allow atomic.Bool
	f := continuationSchedulerWith(t, func(_ *continuationSchedulerFixture, m *MemberAgent, _ *dshBackend) {
		m.CheckContinuation = func(context.Context) error {
			checks.Add(1)
			if !allow.Load() {
				return errors.New("saved outcome requires inspection")
			}
			return nil
		}
	})
	a := f.attempt(t)
	readInputStream(t, a.input, "formal", roomStreamRef(f.id), 20, true)
	f.finish <- &dsh.StopError{Reason: "max_tokens"}
	f.settled(t, 1)
	f.advance(16 * time.Second)
	waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool { return checks.Load() == 1 && !s.Active && s.Error != "" })
	f.quiet(t)
	if checks.Load() != 1 {
		t.Fatal("failed admission rescanned on status polls", checks.Load())
	}
	allow.Store(true)
	f.advance(16 * time.Second)
	f.attempt(t)
	if checks.Load() != 2 {
		t.Fatal("replacement bypassed fresh admission", checks.Load())
	}
	f.finish <- nil
	f.settled(t, 2)
}
