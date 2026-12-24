package room

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/go-aie/actorx"
)

// Offers carry no handle to the backend. The waiting actor can only nominate
// one; the owner rechecks its live state on the next maintenance event.
type idleSession struct {
	resources   *executionResources
	user, space string
	since       time.Time
	request     atomic.Pointer[sessionCapacityError]
}

func (w *sessionCapacityError) live() bool {
	select {
	case <-w.released:
		return false
	default:
		return !w.cancelled.Load()
	}
}

func (w *sessionCapacityError) requestIdle(now time.Time) {
	if w.resources == nil || now.Before(w.next) {
		return
	}
	w.next = now.Add(250 * time.Millisecond)
	r := w.resources
	r.mu.Lock()
	defer r.mu.Unlock()
	if !w.live() {
		return
	}
	var oldest *idleSession
	for offer := range r.idle {
		if pending := offer.request.Load(); pending != nil {
			if pending.released == w.released || offer.space == w.space {
				return
			}
			continue
		}
		if offer.space == w.space && offer.user == w.user && (oldest == nil || offer.since.Before(oldest.since)) {
			oldest = offer
		}
	}
	if oldest != nil {
		oldest.request.Store(w)
	}
}

func (m *MemberAgent) cancelCapacityWait() {
	m.capacitySince = time.Time{}
	if m.capacityWait != nil {
		m.capacityWait.cancelled.Store(true)
		m.capacityWait = nil
	}
}

func (m *MemberAgent) withdrawIdle() {
	if o := m.idleOffer; o != nil {
		r := o.resources
		r.mu.Lock()
		delete(r.idle, o)
		r.mu.Unlock()
		m.idleOffer = nil
	}
}

func idleInputs(v *unifiedInputStatus) bool {
	return v != nil && !v.Ready && v.Pending == 0 && v.Blocked == "" && v.Recovery == nil
}

func (m *MemberAgent) idleDSH() *dshSession {
	if m.session == nil || m.active || m.work != nil || m.request != nil || m.checking || m.checked != nil ||
		m.paused || m.fault || m.retry || m.lastError != "" || m.BackendBlocked != "" || m.ModelGate != "" {
		return nil
	}
	if m.rotationWork != nil || m.rotationRequest || m.rotationRecord != nil && m.rotationRecord.Phase != "completed" ||
		m.sessionRecovery != nil || m.RecoveryPending || m.environmentHeld() || m.ExecutionFrozen != nil && m.ExecutionFrozen.Load() ||
		m.CapabilityReady != nil && !m.CapabilityReady() || m.now().Before(m.idleRetry) {
		return nil
	}
	if m.state.Turn == nil || m.state.Turn.Status != "completed" || m.latest == nil || m.latest.UnreadCount != 0 ||
		m.Inputs == nil || m.CheckContinuation == nil || !idleInputs(m.inputStatus) || m.pendingContinuation() != nil ||
		m.AdditionalWorkReady != nil && m.AdditionalWorkReady() {
		return nil
	}
	s, ok := m.session.Session.(*dshSession)
	if !ok {
		return nil
	}
	b := s.backend
	if b.executionResources == nil || b.access == nil || b.runner.Kind == "codex" || b.profile.remote != nil ||
		b.managedAssignment != "" || b.collaborationLead != (MemberIdentity{}) ||
		b.inputService == nil || b.inputService.collaborationRun != nil || s.computerCapability.Enabled || b.model != nil && b.model.Legacy {
		return nil
	}
	return s
}

func (m *MemberAgent) maintainIdleSession() {
	if m.idleChecking || m.reclaiming || m.inboxPolling {
		return
	}
	// While listed, only recheck the candidate when nominated. New turns,
	// rotation and shutdown withdraw their offers before transferring ownership.
	if m.idleOffer != nil && m.idleOffer.request.Load() == nil {
		return
	}
	s := m.idleDSH()
	if s == nil {
		if m.idleOffer != nil {
			slog.InfoContext(m.owner, "idle Session skipped", "room", m.Options.RoomID, "member", m.Options.AgentID, "reason", "no_longer_idle")
		}
		m.withdrawIdle()
		return
	}
	if m.idleOffer == nil {
		b := s.backend
		r := b.executionResources
		m.idleOffer = &idleSession{resources: r, user: b.ownerUserID, space: b.access.space.SpaceID, since: m.now()}
		r.mu.Lock()
		if r.idle == nil {
			r.idle = make(map[*idleSession]struct{})
		}
		r.idle[m.idleOffer] = struct{}{}
		r.mu.Unlock()
		return
	}
	w := m.idleOffer.request.Load()
	if !w.live() {
		slog.InfoContext(m.owner, "idle Session skipped", "room", m.Options.RoomID, "member", m.Options.AgentID, "reason", "cancelled")
		m.idleOffer.request.Store(nil)
		return
	}
	backend, ok := m.Backend.(dshBackend)
	if !ok {
		m.withdrawIdle()
		return
	}
	// The actor remains available while checking durable business state. A
	// new turn can withdraw this exact offer before the check returns.
	check, inputs := m.CheckContinuation, m.Inputs
	offer := m.idleOffer
	id := m.Options.MemberIdentity
	slog.InfoContext(m.owner, "idle Session nominated", "room", id.RoomID, "member", id.AgentID, "scope", w.scope, "idle", m.now().Sub(offer.since))
	_, err := actorx.StartTask(m.owner, func(ctx context.Context) (string, error) {
		if err := check(ctx); err != nil {
			return "business", err
		}
		v, err := inputs(ctx)
		if err != nil || !idleInputs(&v) {
			return "input", err
		}
		b := s.backend
		if err := b.CheckRun(); err != nil {
			return "runtime", err
		}
		ref, exists, err := b.reference(s.opts)
		if err != nil || !exists || ref.Directory != s.computerGeneration || ref.Pending {
			return "generation", ErrConflict
		}
		return "", nil
	}, func(reason string, err error) bool {
		m.idleChecking = false
		if m.idleOffer != offer {
			reason = "withdrawn"
		} else if !w.live() {
			reason = "cancelled"
		} else if m.inboxPolling || m.idleDSH() != s {
			reason = "busy"
		}
		if reason != "" || err != nil {
			if m.idleOffer == offer {
				m.withdrawIdle()
				if err != nil {
					m.idleRetry = m.now().Add(15 * time.Second)
				}
			}
			slog.InfoContext(m.owner, "idle Session skipped", "room", id.RoomID, "member", id.AgentID, "reason", reason)
			return true
		}
		m.closeIdleSession(backend, s, w)
		return true
	}, nil)
	if err != nil {
		m.withdrawIdle()
		return
	}
	m.idleChecking = true
}

// Checkpoint the original-session requirement before allowing Close to
// release capacity. Only a successful reopen or a committed rotation clears it.
func (m *MemberAgent) closeIdleSession(backend dshBackend, s *dshSession, w *sessionCapacityError) {
	m.reclaimed = true
	if err := m.persistScheduling(m.enabled, m.turnsUsed); err != nil {
		m.reclaimed = false
		m.withdrawIdle()
		return
	}
	session := m.session
	start := time.Now()
	_, err := actorx.StartTask(m.owner, func(ctx context.Context) (bool, error) {
		if !w.live() || ctx.Err() != nil {
			return false, nil
		}
		if err := session.close(); err != nil {
			return backendCleanupSettled(err), err
		}
		return true, s.backend.checkResume(s.opts, s.computerGeneration)
	}, func(closed bool, err error) bool {
		m.withdrawIdle()
		m.reclaiming = false
		m.work = nil
		if closed {
			m.Backend = backend.afterOwnedClose()
		} else {
			m.session = session
			if err == nil {
				m.reclaimed = false
				_ = m.persistScheduling(m.enabled, m.turnsUsed)
			}
		}
		if err != nil {
			m.paused = true
			m.BackendBlocked = "idle Session cleanup or recovery failed: " + err.Error()
			m.lastError = m.BackendBlocked
		}
		slog.InfoContext(m.owner, "idle Session close", "room", m.Options.RoomID, "member", m.Options.AgentID, "settled", closed, "resumable", closed && err == nil, "elapsed", time.Since(start))
		m.schedule()
		return true
	}, func(bool) { _ = session.close() })
	if err != nil {
		m.reclaimed = false
		_ = m.persistScheduling(m.enabled, m.turnsUsed)
		m.withdrawIdle()
		return
	}
	m.work = &memberTurn{session: session}
	m.session = nil
	m.reclaiming = true
}
