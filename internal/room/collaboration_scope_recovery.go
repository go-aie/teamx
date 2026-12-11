package room

import (
	"context"
	"sync"
)

// The original live pause owner retains a one-use actor pause revision. It is
// deliberately not restored across process restarts or inferred from disk.
type collaborationWorkerPause struct {
	service  func() *service
	id       MemberIdentity
	mu       sync.Mutex
	revision *uint64
}

func (p *collaborationWorkerPause) pause(ctx context.Context) error {
	svc := p.service()
	if svc == nil {
		return ErrBusy
	}
	p.mu.Lock()
	p.revision = nil
	p.mu.Unlock()
	before, err := svc.target(p.id.MembershipID).Call[MemberStatus](ctx, InspectMember{p.id})
	if err := svc.pauseCollaborationWorker(ctx, p.id); err != nil {
		return err
	}
	if err == nil && !before.Paused && before.PauseRevision != ^uint64(0) {
		revision := before.PauseRevision + 1
		p.mu.Lock()
		p.revision = &revision
		p.mu.Unlock()
	}
	return nil
}

func (p *collaborationWorkerPause) resume(ctx context.Context) error {
	svc := p.service()
	if svc == nil {
		return ErrBusy
	}
	p.mu.Lock()
	revision := p.revision
	p.revision = nil
	p.mu.Unlock()
	if revision == nil {
		return ErrConflict
	}
	if err := svc.checkSessionRecovery(p.id); err != nil {
		return err
	}
	// run + Retry grants continuation of the original interrupted input. It
	// neither rotates a blocked backend nor replenishes a turn budget. The
	// actor atomically checks that no later human pause changed its revision.
	v, err := svc.control(ctx, apiRequest{AgentID: p.id.AgentID, MembershipID: p.id.MembershipID, Retry: true, expectedPause: revision}, "run")
	if err == nil && (v.Paused || v.PauseRevision != *revision) {
		return ErrConflict
	}
	return err
}
