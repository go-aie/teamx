package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/inputstream"
)

type workContinuationView struct {
	WorkID             string                `json:"work_id"`
	Revision           uint64                `json:"revision"`
	Execution          inputstream.Execution `json:"execution"`
	State              string                `json:"state"`
	AutoResumeAttempts int                   `json:"auto_resume_attempts"`
	NextAt             time.Time             `json:"next_at,omitempty"`
	RetryGrants        uint64                `json:"retry_grants,omitempty"`
	Reason             string                `json:"reason,omitempty"`
	confirmedRoomEnd   bool
}

func (p *platformInputStorage) publishContinuation(v workContinuation) {
	if v.Closure != nil {
		p.continuation.Store(nil)
		return
	}
	view := &workContinuationView{WorkID: v.WorkID, Revision: v.Revision, Execution: v.CurrentExecution, State: "pending", AutoResumeAttempts: v.AutoResumeAttempts, NextAt: v.NextAt, RetryGrants: v.RetryGrants}
	locations := map[inputstream.Location]bool{}
	for _, page := range v.Pages {
		if page.Kind == "room" && page.Evidence != nil && page.Evidence.Received && !page.Segment.Partial() && page.Through == page.Snapshot.Through {
			view.confirmedRoomEnd = true
		}
		for _, l := range page.Locations {
			locations[l] = true
		}
	}
	if len(v.Pages) == workContinuationPages || len(locations) == workContinuationLocations {
		view.State, view.Reason = "blocked", "work_context_capacity"
	}
	if v.AutoResumeAttempts >= 3 {
		view.State, view.Reason = "blocked", "work_resume_exhausted"
	}
	p.continuation.Store(view)
}

func (s *Store) continuationStatus(id MemberIdentity) *workContinuationView {
	p := s.continuationInputHandle(id)
	if p == nil {
		return nil
	}
	v := p.continuation.Load()
	if v == nil {
		return nil
	}
	copy := *v
	return &copy
}

func (s *Store) continuationTarget(id MemberIdentity, workID string, revision uint64) (workContinuation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check(true); err != nil {
		return workContinuation{}, err
	}
	v, err := s.loadMemberContinuationLocked(id)
	if err != nil {
		return v, err
	}
	if v.WorkID != workID {
		return v, ErrConflict
	}
	if v.Closure != nil {
		if v.Closure.EndKind != "user_stop" || v.Closure.StopRevision != revision {
			return v, ErrConflict
		}
		return v, nil
	}
	if v.Revision != revision {
		control, err := s.loadSchedulingLocked(id)
		if err != nil || control.UserStop == nil || control.UserStop.WorkID != workID || control.UserStop.ExpectedRevision != revision {
			return v, ErrConflict
		}
	}
	return v, nil
}

type continuationControlStore interface {
	continuationStatus(MemberIdentity) *workContinuationView
	continuationTarget(MemberIdentity, string, uint64) (workContinuation, error)
	stopContinuation(context.Context, MemberIdentity, *userStop, func() error) error
}

func (m *MemberAgent) stopIdleContinuation(ctx context.Context, msg ControlMember) error {
	store, ok := m.Store.(continuationControlStore)
	if !ok {
		return ErrIdentity
	}
	if msg.stopActor.Kind != "human" || !validText(msg.stopActor.ID) {
		return ErrIdentity
	}
	v, err := store.continuationTarget(m.Options.MemberIdentity, msg.WorkID, msg.ExpectedRevision)
	if err != nil {
		return err
	}
	if v.Closure != nil {
		return nil
	} // Exact retained stop receipt, no new intent.
	if m.active || m.rotationWork != nil || m.rotationRequest {
		return ErrBusy
	}
	if m.work != nil {
		if m.userStop != nil && m.userStop.WorkID == msg.WorkID && m.userStop.ExpectedRevision == msg.ExpectedRevision {
			return nil
		}
		return ErrBusy
	}
	if m.userStop == nil || m.userStop.WorkID != msg.WorkID || m.userStop.ExpectedRevision != msg.ExpectedRevision {
		if m.userStop != nil && !m.userStop.Published {
			return ErrBusy
		}
		previous := m.userStop
		m.userStop = &userStop{WorkID: v.WorkID, ExpectedRevision: v.Revision, Turn: v.CurrentExecution.Turn, ExecutionID: m.turnsUsed, Generation: v.CurrentExecution.Generation, Actor: msg.stopActor, Name: msg.stopName, CreatedAt: m.now().UTC()}
		m.PersistentScheduling = true
		if err := m.persistScheduling(m.enabled, m.turnsUsed); err != nil {
			m.userStop = previous
			return err
		}
	}
	m.withdrawTurn()
	m.RecoveryPending, m.recoveryArmed, m.recoveryAttempted = false, false, false
	m.sessionRecovery, m.rotationNext = nil, time.Time{}
	return m.completeIdleContinuationStop(ctx)
}

func (m *MemberAgent) completeIdleContinuationStop(ctx context.Context) error {
	if m.active || m.work != nil || m.rotationWork != nil || m.ExecutionFrozen != nil && m.ExecutionFrozen.Load() {
		return ErrBusy
	}
	if m.session != nil {
		return m.closeIdleContinuationSession()
	}
	store, ok := m.Store.(continuationControlStore)
	if !ok {
		return ErrIdentity
	}
	// Backend-owned settlement is required even with a nil Session, including
	// failed Open. Never interpret idle, a failed turn, or cancellation as proof.
	checker, ok := m.Backend.(interface {
		checkReset(SessionOptions, string) error
	})
	if !ok {
		return ErrBusy
	}
	if err := store.stopContinuation(ctx, m.Options.MemberIdentity, m.userStop, func() error { return checker.checkReset(m.Options, m.userStop.Generation) }); err != nil {
		return err
	}
	m.RecoveryPending, m.recoveryArmed, m.recoveryAttempted = false, false, false
	m.sessionRecovery, m.rotationNext = nil, time.Time{}
	m.finishUserStop(true)
	return m.persistScheduling(m.enabled, m.turnsUsed)
}

// Loading validates both files before any Begin can replace old Attempts. A
// prepared binding may be one turn ahead of the last terminal checkpoint; it
// keeps its protection but never borrows that checkpoint's success.
func (p *platformInputStorage) initializeContinuationLocked() error {
	v, err := p.loadContinuationLocked()
	a, agentErr := p.loadContinuationAgentLocked()
	if errors.Is(err, os.ErrNotExist) {
		if agentErr == nil && a.Turn != nil && a.Turn.WorkID != "" {
			return ErrInvalid
		}
		return nil
	}
	if err != nil {
		return err
	}
	if agentErr != nil {
		if !errors.Is(agentErr, os.ErrNotExist) || v.Closure != nil || v.CurrentExecution.Turn != 1 || v.Origin.Execution != v.CurrentExecution || len(v.Pages) != 0 {
			return agentErr
		}
		a = AgentSnapshot{Version: formatVersion, MemberIdentity: p.id}
	}
	if v.Closure == nil {
		bound := a.Turn != nil && a.Turn.WorkID == v.WorkID && workExecution(a.Turn) == v.CurrentExecution
		prepared := v.CurrentExecution.Turn == a.TurnNumber+1
		if !bound && !prepared {
			return ErrConflict
		}
		if bound {
			state, exists, err := p.repository.CurrentState()
			if err != nil {
				return err
			}
			if exists && state.Execution == v.CurrentExecution {
				before := workChecksum(v)
				if err := p.captureContinuationEvidenceLocked(&v); err != nil {
					return err
				}
				if before != workChecksum(v) {
					if err := p.saveContinuationLocked(v); err != nil {
						return err
					}
					v, err = p.loadContinuationLocked()
					if err != nil {
						return err
					}
				}
			}
			if err := p.reconcileContinuationLocked(&v, a); err != nil {
				return err
			}
		}
	}
	// No model or backend operation is performed by startup reconciliation.
	p.publishContinuation(v)
	return nil
}

func overlayContinuationProtection(f *inputstream.ReleaseSet, v workContinuation, partition string) {
	for _, page := range v.Pages {
		if page.Kind != "" || page.Snapshot.Partition != partition {
			continue
		}
		for _, l := range page.Locations {
			// ReleaseSet is partition-local; compare the page's partition before
			// calling this helper (the caller selects the provider below).
			if fact, ok := f.Records[l.Seq]; ok {
				fact.InFlight = true
				f.Records[l.Seq] = fact
			}
		}
	}
	f.Revision = inputstream.Ref("continuation_release_", f.Revision, v.WorkID, v.Revision, f.Records)
}

// Reuses the authoritative scheduling stop. The caller obtains backend
// settlement outside Store.mu and the input owner rechecks the exact identity
// and native delivery barrier before releasing any continuation protection.
func (s *Store) stopContinuation(ctx context.Context, id MemberIdentity, stop *userStop, settled func() error) error {
	return s.finishStoppedWork(ctx, id, stop, settled, false)
}

func (s *Store) finishStoppedWork(ctx context.Context, id MemberIdentity, stop *userStop, settled func() error, retire bool) error {
	p := s.continuationInputHandle(id)
	if p == nil || stop == nil || stop.WorkID == "" || settled == nil {
		return ErrIdentity
	}
	if err := settled(); err != nil {
		return err
	}
	pending, err := inputOwnerValue(ctx, p, "work_context", func(context.Context) ([]inputstream.ReadAttempt, error) {
		drain, err := p.stopContinuationOwned(stop, false, retire)
		if err != nil || !drain {
			return nil, err
		}
		state, err := p.repository.State(inputstream.Execution{Generation: stop.Generation, Turn: stop.Turn})
		if err != nil {
			return nil, p.result(err)
		}
		pages := []inputstream.ReadAttempt{}
		for _, page := range state.Attempts {
			if page.Kind == "shared" && page.Shared != nil && page.Phase == "failed_before_output" {
				pages = append(pages, page)
			}
		}
		if intent := state.SharedIntent; intent != nil {
			pages = append(pages, inputstream.ReadAttempt{Shared: &inputstream.SharedPage{Request: intent.Page}, Failure: "user_stop"})
		}
		return pages, nil
	})
	if err != nil || len(pending) == 0 {
		return err
	}
	// Leave the member owner before joining the original body-owner release.
	// The open work protects the body throughout this cross-owner window.
	shared := s.sharedHandle.Load()
	if shared == nil {
		return ErrIdentity
	}
	for _, page := range pending {
		if _, err := sharedOwnerValue(ctx, shared, func() (struct{}, error) {
			// Resolve an intent in the body owner, after any already accepted
			// FixSharedPage. A member-side cached absence is not release proof.
			fixed, exists := shared.view.Load().root.Pages[page.Shared.Request.Page]
			if !exists {
				return struct{}{}, nil
			}
			q := fixed.Request
			if q.Member != inputMember(id) || q.Execution != page.Shared.Request.Execution || q.Grant != page.Shared.Request.Grant || q.Stream != page.Shared.Request.Stream || page.Shared.Digest != "" && fixed.Digest != page.Shared.Digest {
				return struct{}{}, ErrConflict
			}
			proof := inputstream.Ref("shared_abort_", fixed.Digest, page.Failure)
			return struct{}{}, shared.repository.ReleaseSharedPage(fixed, proof, true)
		}); err != nil {
			return err
		}
	}
	return p.run(ctx, "work_context", func(context.Context) error { _, err := p.stopContinuationOwned(stop, true, retire); return err })
}

func (p *platformInputStorage) stopContinuationOwned(stop *userStop, drained, retire bool) (bool, error) {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if err := p.checkLocked(); err != nil {
		return false, err
	}
	v, err := p.loadContinuationLocked()
	if err != nil {
		return false, err
	}
	if v.WorkID != stop.WorkID || v.CurrentExecution != (inputstream.Execution{Generation: stop.Generation, Turn: stop.Turn}) {
		return false, ErrConflict
	}
	if v.Closure != nil {
		if v.Closure.EndKind == "user_stop" && v.Closure.StopRevision == stop.ExpectedRevision {
			return false, nil
		}
		return false, ErrConflict
	}
	if v.Revision < stop.ExpectedRevision {
		return false, ErrConflict
	}
	// Read the control authority again; a caller-supplied struct is never
	// sufficient to authorize releasing materials.
	control, err := p.store.loadSchedulingLocked(p.id)
	if err != nil {
		return false, err
	}
	intent := control.UserStop
	if intent == nil || intent.WorkID != stop.WorkID || intent.ExpectedRevision != stop.ExpectedRevision || intent.Generation != stop.Generation || intent.Turn != stop.Turn || intent.Actor != stop.Actor || !intent.CreatedAt.Equal(stop.CreatedAt) {
		return false, ErrConflict
	}
	a, err := p.loadContinuationAgentLocked()
	if err != nil {
		return false, err
	}
	if a.Turn != nil && a.Turn.WorkID == v.WorkID && workExecution(a.Turn) == v.CurrentExecution && a.Turn.Status == "running" {
		return false, ErrBusy
	}
	state, hasExecution, err := p.continuationInputStateLocked(v)
	if err != nil {
		return false, err
	}
	// A collaboration stop must not use the Room exception to cancel a
	// different input owner's pending release or delivery.
	if retire && hasExecution && !drained {
		if state.SharedIntent != nil {
			return false, inputstream.ErrBusy
		}
		for _, page := range state.Attempts {
			if page.Kind != "room" && page.Phase != "settled" && page.Phase != "failed_before_output" {
				return false, inputstream.ErrBusy
			}
		}
	}
	if state.SharedIntent != nil {
		if !drained {
			return true, nil
		}
		if err := p.repository.AbortSharedIntent(v.CurrentExecution, state.SharedIntent.Page.Page); err != nil {
			return false, p.result(err)
		}
	}
	sharedAbort := false
	for _, page := range state.Attempts {
		if page.Phase == "reserved" || page.Phase == "prepared" {
			if err := p.repository.Abort(v.CurrentExecution, page.ID, "user_stop"); err != nil {
				return false, p.result(err)
			}
			if page.Kind == "shared" {
				sharedAbort = true
			}
		}
		if page.Kind == "shared" && page.Phase == "failed_before_output" {
			sharedAbort = true
		}
	}
	if sharedAbort && !drained {
		return true, nil
	}

	if hasExecution {
		err := p.repository.Seal(v.CurrentExecution)
		if retire && errors.Is(err, inputstream.ErrBusy) && a.Turn != nil && a.Turn.Status == "failed" && a.Turn.WorkID == v.WorkID && workExecution(a.Turn) == v.CurrentExecution {
			err = p.retireRoomInputLocked(state)
		}
		if err != nil {
			return false, p.result(err)
		}
	}
	v.Closure = &workContinuationClosure{Execution: v.CurrentExecution, EndKind: "user_stop", StopRevision: stop.ExpectedRevision}
	v.Pages = nil
	return false, p.saveContinuationLocked(v)
}

// Only a terminal assignment stop can relinquish a Room page without
// claiming it was delivered. A pending device operation still fences stop.
func (p *platformInputStorage) retireRoomInputLocked(state inputstream.CoordinatorState) error {
	e := state.Execution
	if !validSessionGeneration(e.Generation) {
		return inputstream.ErrBusy
	}
	dir := filepath.Join(p.store.dir, "agents", p.id.MembershipID)
	ref, exists, err := readSessionReference(filepath.Join(dir, "session.json"), p.id)
	if err != nil {
		return err
	}
	if !exists || ref.Pending || ref.Directory != e.Generation {
		return ErrIdentity
	}
	if err := checkSessionGenerationSettled(filepath.Join(dir, e.Generation)); err != nil {
		return err
	}
	for _, page := range state.Attempts {
		if page.Kind != "room" || page.Phase != "awaiting_confirmation" && page.Phase != "stopped_unconfirmed" {
			continue
		}
		if page.Stream != roomStreamRef(p.id) || page.Snapshot.Partition != roomPartitionRef(p.id.RoomIdentity) {
			return ErrIdentity
		}
		room, err := p.store.loadRoom()
		if err != nil {
			return err
		}
		if proof, ok := room.ReadProofs[p.id.MembershipID]; ok && proof.Confirmation.ReadReceipt == page.Proof() {
			if err := p.repository.SettleOwned(e, page.ID, page.Proof()); err != nil {
				return err
			}
			return p.repository.Seal(e)
		}
		return p.repository.SealStoppedRoom(e, page.ID)
	}
	return inputstream.ErrBusy
}

// Use the existing owned Session close and retain member work ownership until
// cleanup joins. No callback or idle flag substitutes for settlement evidence.
func (m *MemberAgent) closeIdleContinuationSession() error {
	checker, ok := m.Backend.(interface {
		checkRotationClosed(SessionOptions, string, bool) error
	})
	if !ok {
		return ErrBusy
	}
	store, ok := m.Store.(continuationControlStore)
	if !ok {
		return ErrIdentity
	}
	work := &memberTurn{session: m.session}
	opts, stop := m.Options, *m.userStop
	_, err := actorx.StartTask(m.owner, func(ctx context.Context) (bool, error) {
		err := work.session.close()
		if !backendCleanupSettled(err) {
			return false, err
		}
		return true, store.stopContinuation(ctx, opts.MemberIdentity, &stop, func() error {
			return checker.checkRotationClosed(opts, stop.Generation, true)
		})
	}, func(settled bool, err error) bool {
		m.work, m.session = nil, nil
		if !settled {
			m.session = work.session
		} else if backend, ok := m.Backend.(interface{ afterOwnedClose() Backend }); ok {
			m.Backend = backend.afterOwnedClose()
		}
		if err == nil {
			m.lastError = ""
			m.finishUserStop(true)
			_ = m.persistScheduling(m.enabled, m.turnsUsed)
		} else {
			m.lastError = "waiting for work stop settlement: " + err.Error()
			m.observeStatus()
			return true
		}
		m.schedule()
		return true
	}, func(bool) { _ = work.session.close() })
	if err != nil {
		return err
	}
	m.work, m.session = work, nil
	return nil
}

func (s *Store) continuationInputHandle(id MemberIdentity) *platformInputStorage {
	handle, ok := s.inputHandles.Load(id.MembershipID)
	if !ok {
		return nil
	}
	p := handle.(*platformInputStorage)
	if p.id != id || p.retired.Load() {
		return nil
	}
	return p
}
