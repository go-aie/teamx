package room

import (
	"context"
	"sync"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
)

// inputSession is composed by the new-format Room runtime. Legacy
// Rooms keep their prior entry until the separately authorized upgrade.
// CLI and MCP share this member service and the same durable coordinator.
type inputSession struct {
	credentials       agent.CredentialProvider
	private           *privateInboxAccess
	privateReplyTo    uint64 // New human input supersedes the old reply target during mixed recovery.
	roomDirectory     *inputstream.Directory
	roomAttachments   bool   // Unread in the original Room snapshot.
	roomThrough       uint64 // Frozen upper bound for successive native pages.
	resumeRoomThrough uint64 // Unfinished observation from a prior execution of this work.
	roomHistoryOnly   bool
	executionContext  context.Context // Original turn cancellation, independent of HTTP request lifetime.
	startSeq          uint64          // Immutable Room admission bound of this execution, not a read cursor.

	receiptMu    sync.Mutex
	receiptErr   error // Latest receipt result; diagnostics only, never consumption authority.
	roomReadStop error // A tool budget stopped this execution before handoff.
	readErr      error // Safe preparation diagnostic while a formal page remains pending.
	knownMu      sync.Mutex
	known        map[string]bool
	owner        *mcpInboxSession
	unified      bool
	service      *service
	storage      *platformInputStorage
	execution    inputstream.Execution
	workMu       sync.RWMutex
	workID       string // Bound by the persisted running checkpoint, never tool arguments.
	images       bool
	validate     func(context.Context) error // Original lifecycle/access/Session gate.
}

func (p *platformInputStorage) executionLocked(turn uint64) (inputstream.Execution, error) {
	if _, err := p.store.runningTurnLocked(p.id, turn); err != nil {
		return inputstream.Execution{}, err
	}
	if p.generation == "" {
		return inputstream.Execution{}, ErrIdentity
	}
	return inputstream.Execution{Generation: p.generation, Turn: turn}, nil
}
func newInputSession(ctx context.Context, svc *service, p *platformInputStorage, generation string, turn uint64, images bool, validate func(context.Context) error) (*inputSession, error) {
	if p != nil && !p.owns(ctx) {
		return inputOwnerValue(ctx, p, "begin_execution", func(ctx context.Context) (*inputSession, error) {
			return newInputSession(ctx, svc, p, generation, turn, images, validate)
		})
	}

	if svc == nil || p == nil || svc.store != p.store || svc.info.RoomIdentity != p.id.RoomIdentity || generation == "" || validate == nil {
		return nil, ErrIdentity
	}
	s := &inputSession{service: svc, storage: p, execution: inputstream.Execution{Generation: generation, Turn: turn}, images: images, validate: validate, unified: svc.unifiedInputs}
	if _, err := svc.store.sharedInputs(false); err != nil {
		return nil, err
	}
	if err := validate(ctx); err != nil {
		return nil, err
	}
	if err := svc.store.initReferenceFollowups(p.id); err != nil {
		return nil, err
	}
	if _, err := p.owner.Call[struct{}](ctx, beginInputExecution{p.id}); err != nil {
		return nil, err
	}
	p.catalogs = nil
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if err := p.checkLocked(); err != nil {
		return nil, err
	}
	agent, err := p.store.runningTurnLocked(p.id, turn)
	if err != nil {
		return nil, err
	}
	s.startSeq = agent.Turn.SnapshotSeq
	if agent.Turn.WorkID != "" {
		work, err := p.loadContinuationLocked()
		if err != nil {
			return nil, err
		}
		if work.WorkID != agent.Turn.WorkID || work.CurrentExecution != s.execution || workExecution(agent.Turn) != s.execution || work.Closure != nil {
			return nil, ErrIdentity
		}
		s.workID = work.WorkID
		for i := len(work.Pages) - 1; i >= 0; i-- {
			page := work.Pages[i]
			if page.Kind == "room" && page.Evidence != nil && page.Evidence.Received {
				if page.Segment.Partial() || page.Through < page.Snapshot.Through {
					s.resumeRoomThrough = page.Snapshot.Through
				}
				break
			}
		}
	}
	if p.generation != "" && p.generation != generation {
		old, err := p.engine().Execution.State(inputstream.Execution{Generation: p.generation, Turn: turn})
		if err == nil && old.Execution.Turn == turn {
			return nil, ErrIdentity
		}
	}
	if err := p.result(p.engine().Execution.Begin(s.execution)); err != nil {
		return nil, err
	}
	state, e := p.engine().Execution.State(s.execution)
	if e != nil {
		return nil, e
	}
	for _, a := range state.Attempts {
		if a.Kind != "room" || a.Phase != "awaiting_confirmation" {
			continue
		}
		room, e := p.store.loadRoom()
		if e != nil {
			return nil, e
		}
		proof, ok := room.ReadProofs[p.id.MembershipID]
		if ok && proof.Confirmation.ReadReceipt == a.Proof() {
			if e := p.engine().Execution.SettleOwned(s.execution, a.ID, a.Proof()); e != nil {
				return nil, p.result(e)
			}
		}
	}
	p.generation = generation
	// A single stable reference, no copied quota or cursor in agent.json. Results
	// and attempts can exceed agent.json's bounded private-state encoding limit.
	agent.InputStateRef = "input-state.json"
	path, _, err := p.store.memberPath(p.id, "agent.json", true)
	if err != nil {
		return nil, err
	}
	if err := p.store.save(path, agent, maxPrivateFileBytes); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *inputSession) check(ctx context.Context) error {
	if s.executionContext != nil && s.executionContext.Err() != nil {
		return ErrClosing
	}

	if !s.storage.owns(ctx) {
		return s.storage.run(ctx, "check_execution", s.check)
	}

	if err := s.checkLifecycle(ctx); err != nil {
		return err
	}
	p := s.storage
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if err := p.checkLocked(); err != nil {
		return err
	}
	e, err := p.executionLocked(s.execution.Turn)
	if err != nil {
		return err
	}
	if e != s.execution {
		return ErrIdentity
	}
	_, err = p.engine().Execution.State(e)
	return p.result(err)
}

func (s *inputSession) checkLifecycle(ctx context.Context) error {
	if s.executionContext != nil && s.executionContext.Err() != nil || s.service.closing.Load() || s.service.restarting.Load() {
		return ErrClosing
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.validate(ctx)
}

// Reminder queries never join the durable input owner's uncancellable queue.
// They share the original lifecycle, native running-turn and generation gates,
// but need no repository/receipt state and may be cancelled independently.
func (s *inputSession) checkUpdates(ctx context.Context) error {
	if err := s.checkLifecycle(ctx); err != nil {
		return err
	}
	p := s.storage
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if err := p.checkLocked(); err != nil {
		return err
	}
	e, err := p.executionLocked(s.execution.Turn)
	if err != nil {
		return err
	}
	if e != s.execution {
		return ErrIdentity
	}
	return ctx.Err()
}
func (s *inputSession) acquire(ctx context.Context) (func(), error) {
	p := s.storage
	readRelease, err := p.acquireRead(ctx)
	if err != nil {
		return nil, err
	}
	ownerRelease := func() {}
	if s.owner != nil {
		s.owner.gate.Lock()
		if s.owner.closed {
			s.owner.gate.Unlock()
			readRelease()
			return nil, ErrClosing
		}
		s.owner.active.Add(1)
		s.owner.gate.Unlock()
		ownerRelease = s.owner.active.Done
	}
	release, err := p.store.beginMCPRead(p.id, s.execution.Turn)
	if err == nil {
		err = s.check(ctx)
	}
	if err != nil {
		if release != nil {
			release()
		}
		ownerRelease()
		readRelease()
		return nil, err
	}
	return sync.OnceFunc(func() { release(); ownerRelease(); readRelease() }), nil
}
func (s *inputSession) mutate(fn func(*inputstream.Repository) error) error {
	return s.mutateInput(context.Background(), fn)
}
func (s *inputSession) mutateInput(ctx context.Context, fn func(*inputstream.Repository) error) error {
	if !s.storage.owns(ctx) {
		return s.storage.run(ctx, "coordinate_read", func(ctx context.Context) error { return s.mutateInput(ctx, fn) })
	}
	p := s.storage
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if err := p.checkLocked(); err != nil {
		return err
	}
	return p.result(fn(p.repository))
}

// Late Calendar/input association is published by the input owner while other
// admitted tools may still inspect the same execution.
func (s *inputSession) inputWorkID() string {
	if s == nil {
		return ""
	}
	s.workMu.RLock()
	defer s.workMu.RUnlock()
	return s.workID
}
func (s *inputSession) setInputWorkID(id string) {
	s.workMu.Lock()
	s.workID = id
	s.workMu.Unlock()
}
