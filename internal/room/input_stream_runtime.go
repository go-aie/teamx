package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// Session generation and membership are already authenticated by mcpExecution.
// A cached service is per turn, while the durable repository is per member.
func (s *mcpInboxSession) inputFor(ctx context.Context, turn uint64, generation string) (*inputSession, error) {
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	if s.input != nil && s.input.execution.Turn == turn {
		return s.input, nil
	}
	p, err := s.service.inputStorage(s.id)
	if err != nil {
		return nil, err
	}
	input, err := newInputSession(ctx, s.service, p, generation, turn, s.images, func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.gate.Lock()
		closed := s.closed
		s.gate.Unlock()
		if closed {
			return ErrClosing
		}
		s.service.store.mu.Lock()
		defer s.service.store.mu.Unlock()
		path, _, err := s.service.store.memberPath(s.id, "session.json", false)
		if err != nil {
			return err
		}
		ref, exists, err := readSessionReference(path, s.id)
		if err != nil {
			return err
		}
		if !exists || ref.Pending || ref.Directory != generation {
			return ErrIdentity
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	input.owner = s
	s.input = input
	return input, nil
}

// CLI and MCP both use the generation's Inbox. Take only the session
// reference here so Room can check freshness after publication deduplication.
func (s *service) localReplyInput(c Caller) *inputSession {
	if !s.unifiedInputs || c.Kind != "agent" {
		return nil
	}
	id := MemberIdentity{RoomIdentity: s.info.RoomIdentity, AgentID: c.ID, MembershipID: c.MembershipID}
	ops := &s.store.mcpOperations
	ops.mu.Lock()
	inbox := ops.inboxes[id]
	ops.mu.Unlock()
	if inbox == nil || inbox.service != s {
		return nil
	}
	inbox.inputMu.Lock()
	defer inbox.inputMu.Unlock()
	return inbox.input
}

func inputSessionFrom(ctx context.Context) (*inputSession, error) {
	if s, ok := ctx.Value(inputSessionKey{}).(*inputSession); ok {
		return s, s.check(ctx)
	}
	return nil, ErrIdentity
}

func (s *service) inputStorage(id MemberIdentity) (*platformInputStorage, error) {
	if v, ok := s.store.inputHandles.Load(id.MembershipID); ok {
		p := v.(*platformInputStorage)
		if p.id != id || p.retired.Load() {
			return nil, ErrIdentity
		}
		p.service.Store(s)
		if p.projection.Load() == nil {
			if err := p.run(context.Background(), "load_projection", func(context.Context) error { return nil }); err != nil {
				return nil, err
			}
		}
		return p, nil
	}
	p, err := s.store.openPlatformInputStorage(id, s.inputAdapters)
	if err == nil {
		p.service.Store(s)
	}
	if err == nil && p.projection.Load() == nil {
		err = p.run(context.Background(), "load_projection", func(context.Context) error { return nil })
	}
	return p, err
}

func (r *Store) roomInputProtected(through uint64) error {
	if err := r.roomRetentionProtected(through); err != nil {
		return err
	}
	if through == 0 {
		return nil
	}
	protected, err := r.continuationProtectionLocked()
	if err != nil {
		return err
	}
	room, err := r.loadRoom()
	if err != nil {
		return err
	}
	for l := range protected {
		if l.Partition == roomPartitionRef(room.RoomIdentity) && l.Seq <= through {
			return ErrBusy
		}
	}
	if through > 0 {
		var disk RoomSnapshot
		if err := readSnapshot(filepath.Join(r.dir, "room.json"), &disk, maxRoomFileBytes); err == nil && through > disk.ClearedThrough {
			for _, m := range disk.Members {
				if r.platformInputs[m.MembershipID] == nil {
					id := MemberIdentity{RoomIdentity: disk.RoomIdentity, AgentID: m.AgentID, MembershipID: m.MembershipID}
					state, exists, err := inputstream.LoadExecutionState(r.dir, inputMember(id))
					if err != nil {
						return err
					}
					if exists && !state.Closed {
						for _, a := range state.Attempts {
							if a.Kind == "room" && a.Phase != "failed_before_output" && a.From < through {
								return ErrBusy
							}
						}
					}
				}
			}
		}
	}

	for _, p := range r.platformInputs {
		state, ok, err := p.repository.CurrentState()
		if err != nil {
			return err
		}
		if !ok || state.Closed {
			continue
		}
		for _, a := range state.Attempts {
			if a.Kind == "room" && a.Phase != "failed_before_output" && a.From < through {
				return ErrBusy
			}
		}
	}
	return nil
}

type unifiedInputStatus struct {
	Pending  int
	Ready    bool
	Recovery *inputstream.InputStall
	Blocked  string
	Progress string
}

type inputRecoveryView struct {
	Pending  int       `json:"pending"`
	Attempts int       `json:"attempts"`
	Since    time.Time `json:"since"`
	NextAt   time.Time `json:"next_at"`
	Blocked  string    `json:"blocked,omitempty"`
}

func (s *service) inputStatus(ctx context.Context, id MemberIdentity) (unifiedInputStatus, error) {
	p, err := s.inputStorage(id)
	if err != nil {
		return unifiedInputStatus{}, err
	}
	return p.owner.Call[unifiedInputStatus](ctx, inspectMemberInputs{id})
}
func (p *platformInputStorage) computeInputStatus(ctx context.Context) (unifiedInputStatus, error) {
	out := unifiedInputStatus{}
	p.store.mu.Lock()
	locations, err := p.repository.PendingLocations(nil)
	p.store.mu.Unlock()
	if err != nil {
		return out, err
	}
	admissions := map[inputstream.Location]notification.Admission{}
	for _, l := range locations {
		p.store.mu.Lock()
		e, err := p.store.businessInputLocked(p.id, 0, &l)
		p.store.mu.Unlock()
		if err != nil {
			return out, err
		}
		ad, err := p.store.inboxAdmission(e)
		if err != nil {
			return out, err
		}
		admissions[l] = ad
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	sharedPending, sharedErr := p.sharedPending()
	if sharedErr != nil {
		return out, sharedErr
	}
	out.Pending += sharedPending
	readable := 0
	if sharedPending > 0 {
		readable++
	}
	counts := map[string]int{}
	blockedStreams := map[string]bool{}
	readyStreams := map[string]bool{}
	for _, l := range locations {
		ad := admissions[l]
		if ad.Verified && ad.Decision == notification.AdmissionExcluded {
			err := p.engine().Consumption.ExcludeLocal(l, "admission_excluded:"+ad.ReasonCode)
			if err != nil && !errors.Is(err, inputstream.ErrBusy) {
				return out, p.result(err)
			}
			continue
		}
		stream, err := p.repository.StreamAt(l)
		if err != nil {
			return out, err
		}
		blockedStreams[stream] = blockedStreams[stream] || !ad.Verified
		readyStreams[stream] = true
		counts[stream]++
	}
	for stream := range readyStreams {
		if !blockedStreams[stream] {
			readable++
			out.Pending += counts[stream]
		}
	}
	if out.Pending == 0 && len(blockedStreams) > 0 {
		for _, blocked := range blockedStreams {
			if blocked {
				out.Blocked = "source_admission_unverified"
				break
			}
		}
	}
	p.admissions = admissions
	var sharedBound inputstream.Snapshot
	if shared := p.store.sharedHandle.Load(); shared != nil {
		sharedBound = shared.view.Load().snapshot
		sharedBound.Revision = 0
	}
	out.Progress = inputstream.Ref("pending_", locations, admissionsFingerprint(admissions), sharedPending, sharedBound)
	state, exists, err := p.repository.CurrentState()
	if err != nil {
		return out, err
	}
	if !exists {
		out.Ready = readable > 0
		return out, nil
	}
	agent, err := p.store.loadInputAgentLocked(p.id)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if agent.Turn == nil || agent.Turn.Status != "completed" {
		return out, nil
	}
	if state.SelectionDone && state.Closed && state.Execution.Turn == agent.Turn.Number {
		// New arrivals can wake the member. Leaving an observed stream
		// unread is not a stalled delivery, even after reopening the Room.
		for _, l := range locations {
			if ad := admissions[l]; !ad.Verified || ad.Decision == notification.AdmissionExcluded {
				continue
			}
			provider, _, err := p.repository.Locate(l)
			if err != nil {
				return out, err
			}
			if l.Seq > state.Bounds[provider].Through {
				stream, err := p.repository.StreamAt(l)
				if err != nil {
					return out, err
				}
				if !blockedStreams[stream] {
					out.Ready = true
					break
				}
			}
		}
		return out, nil
	}
	if state.Stall != nil || state.Used == 0 && out.Pending > 0 {
		out.Recovery, err = p.repository.ReconcileStall(state.Execution, time.Now(), inboxRecoveryBackoff[:])
		if err != nil {
			return out, err
		}
	}
	if out.Recovery != nil {
		out.Ready = readable > 0 && out.Recovery.Attempts < 3 && !out.Recovery.Next.IsZero() && !time.Now().Before(out.Recovery.Next)
	} else {
		out.Ready = readable > 0
	}
	return out, nil
}

func (p *platformInputStorage) refreshInputProjection(ctx context.Context) error {
	if err := p.reconcileSharedPages(); err != nil {
		return err
	}
	status, err := p.computeInputStatus(ctx)
	if err != nil {
		return p.result(err)
	}
	p.store.mu.Lock()
	history, err := p.historyStatusLocked(p.repository.ExistingSnapshots())
	state, _, stateErr := p.repository.CurrentState()
	p.store.mu.Unlock()
	if err != nil || stateErr != nil {
		return errors.Join(err, stateErr)
	}
	p.projection.Store(&inputProjection{status: status, history: history, state: state})
	p.projectionDirty.Store(false)
	return nil
}
func (s *Store) loadInputAgentLocked(id MemberIdentity) (AgentSnapshot, error) {
	var a AgentSnapshot
	path, _, err := s.memberPath(id, "agent.json", false)
	if err != nil {
		return a, err
	}
	err = readSnapshot(path, &a, maxPrivateFileBytes)
	return a, err
}
func (s *service) claimInputRecovery(ctx context.Context, id MemberIdentity) error {
	if err := s.checkSessionRecovery(id); err != nil {
		return err
	}
	p, err := s.inputStorage(id)
	if err != nil {
		return err
	}
	return p.run(ctx, "claim_recovery", func(ctx context.Context) error {
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		state, ok, err := p.repository.CurrentState()
		if err != nil {
			return err
		}
		if !ok || state.Stall == nil {
			return nil
		}
		return p.repository.ClaimStall(state.Execution, time.Now(), inboxRecoveryBackoff[:])
	})
}

func (m *MemberAgent) continueInput() error {
	if m.active || m.paused || m.fault || m.ModelGate != "" || m.BackendBlocked != "" || m.rotationWork != nil || m.rotationRequest || (m.rotationRecord != nil && m.rotationRecord.Phase != "completed") || (m.ExecutionFrozen != nil && m.ExecutionFrozen.Load()) {
		return ErrBusy
	}
	if !m.automaticRotation() && m.turnsUsed >= m.turnLimit {
		return ErrTurnBudget
	}
	if m.inputStatus == nil || m.inputStatus.Recovery == nil || m.inputStatus.Blocked != "" || m.state.Turn == nil {
		return ErrConflict
	}
	if err := m.Store.continueInputRecovery(m.Options.MemberIdentity, m.now); err != nil {
		return err
	}
	m.inputStatus.Ready = true
	m.lastError = ""
	return nil
}

func admissionsFingerprint(a map[inputstream.Location]notification.Admission) []string {
	out := []string{}
	for l, v := range a {
		out = append(out, inputstream.Ref("admission_", l, v))
	}
	sort.Strings(out)
	return out
}

func (p *platformInputStorage) refreshHistoryProjection() error {
	previous := p.projection.Load()
	if previous == nil {
		return nil
	}
	p.store.mu.Lock()
	history, err := p.historyStatusLocked(p.repository.ExistingSnapshots())
	p.store.mu.Unlock()
	if err != nil {
		return err
	}
	next := *previous
	next.history = history
	p.projection.Store(&next)
	return nil
}

// The input owner continues the same persisted stall; the member never reads
// or mutates repository state directly. This does not confirm a formal page.
func (s *Store) continueInputRecovery(id MemberIdentity, now func() time.Time) error {
	p := s.platformInputHandle(id)
	if p == nil {
		return ErrIdentity
	}
	return p.run(context.Background(), "continue_recovery", func(ctx context.Context) error {
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		state, ok, err := p.repository.CurrentState()
		if err != nil {
			return err
		}
		if !ok {
			return ErrConflict
		}
		return p.repository.ContinueStall(state.Execution, now())
	})
}
