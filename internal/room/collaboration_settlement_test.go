package room

import (
	"context"
	"errors"
	"testing"

	"github.com/go-aie/actorx"
)

type collaborationCloseBackend struct {
	*controlledBackend
	failure error
}

func (b collaborationCloseBackend) OpenSession(ctx context.Context, opts SessionOptions) (Session, error) {
	s, err := b.controlledBackend.OpenSession(ctx, opts)
	return collaborationCloseSession{s, b.failure}, err
}

type collaborationCloseSession struct {
	Session
	failure error
}

func (s collaborationCloseSession) Close(ctx context.Context) error {
	return errors.Join(s.Session.Close(ctx), s.failure)
}

func TestCollaborationStopUsesPhysicalSettlementWithoutAuthorizingResume(t *testing.T) {
	diagnostic := errors.New("original Session cannot resume")
	for name, failure := range map[string]error{
		"normal":            nil,
		"settled unhealthy": &settledBackendClose{diagnostic},
		"pending":           &pendingBackendClose{diagnostic},
		"unknown":           diagnostic,
		"mixed":             errors.Join(&settledBackendClose{diagnostic}, context.Canceled),
	} {
		t.Run(name, func(t *testing.T) {
			backend := newControlledBackend()
			h, addr, id := memberHarness(t, collaborationCloseBackend{backend, failure}, nil)
			controlMember(t, h, addr, id, "run", UnreadChanged{MemberIdentity: id, Revision: 1, LatestSeq: 1, NewestUnreadSeq: 1, UnreadCount: 1}, false, false)
			awaitTurn(t, h, backend)
			toolsSettled := false
			s := &service{targets: map[string]actorx.Addr{id.MembershipID: addr}, settleCollaborationTools: func(context.Context, MemberIdentity) error { toolsSettled = true; return nil }}
			err := s.settleCollaborationWorker(h.ctx, id)
			settled := backendCleanupSettled(failure)
			if (err == nil) != settled || toolsSettled != settled || backend.closes.Load() < 1 {
				t.Fatal("physical settlement contract changed", err, toolsSettled, backend.closes.Load())
			}
			exit, waitErr := addr.Wait(h.ctx)
			if waitErr != nil || failure != nil && !errors.Is(exit.Reason, failure) {
				t.Fatal("original backend diagnostic was lost", exit.Reason, waitErr)
			}
		})
	}
}
