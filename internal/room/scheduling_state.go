package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const schedulingVersion = 2

// Separate from the worker's agent.json: pause/run can change intent while a
// turn is executing. A terminal turn must never overwrite a newer pause.
type memberScheduling struct {
	Version int `json:"version"`
	MemberIdentity
	Enabled            bool             `json:"enabled"`
	RecoveryAttempted  bool             `json:"recovery_attempted,omitempty"`
	SessionRecovery    *sessionRecovery `json:"session_recovery,omitempty"`
	UserStop           *userStop        `json:"user_stop,omitempty"`
	Used               uint64           `json:"used"`
	SessionGeneration  string           `json:"session_generation"`
	Reclaimed          bool             `json:"session_reclaimed,omitempty"`
	SessionStartUsed   uint64           `json:"session_start_used"`
	Limit              uint64           `json:"limit,omitempty"` // Absent in older snapshots: use the Room's original limit.
	InboxRecovery      *inboxRecovery   `json:"inbox_recovery,omitempty"`
	InboxContinuedAt   time.Time        `json:"inbox_continued_at,omitempty"`
	InboxContinueCount uint64           `json:"inbox_continue_count,omitempty"`
}

func (s *Store) loadScheduling(id MemberIdentity) (memberScheduling, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadSchedulingLocked(id)
}

func (s *Store) loadSchedulingLocked(id MemberIdentity) (memberScheduling, error) {
	path, _, err := s.memberPath(id, "collaboration.json", false)
	if err != nil {
		return memberScheduling{}, err
	}
	var state memberScheduling
	if err := readSnapshot(path, &state, maxPrivateFileBytes); err != nil {
		return state, err
	}
	if (state.Version != formatVersion && state.Version != schedulingVersion) || state.MemberIdentity != id {
		return state, ErrIdentity
	}
	if r := state.UserStop; r != nil && (r.ExecutionID == 0 || r.ExecutionID > state.Used || r.Turn == 0 || r.Turn > state.Used || r.CreatedAt.IsZero() || r.Actor.Kind != "human" || !validText(r.Actor.ID) || r.Generation != "" && (r.WorkID == "" && !validSessionGeneration(r.Generation) || r.WorkID != "" && !validWorkGeneration(r.Generation)) || r.Name != "" && !validText(r.Name)) {
		return state, fmt.Errorf("%w: user stop", ErrInvalid)
	}
	if r := state.UserStop; r != nil && ((r.WorkID == "") != (r.ExpectedRevision == 0) || r.WorkID != "" && !validText(r.WorkID)) {
		return state, fmt.Errorf("%w: user stop target", ErrInvalid)
	}
	if r := state.UserStop; r != nil && (r.Outcome != "" && r.Outcome != userStopConfirmed && r.Outcome != userStopUnconfirmed || (r.Outcome == "") != r.FinishedAt.IsZero()) {
		return state, fmt.Errorf("%w: user stop outcome", ErrInvalid)
	}
	if r := state.InboxRecovery; r != nil && (r.SnapshotSeq <= r.Start || r.SnapshotSeq-r.Start > inboxBatchSize || r.Attempts < 0 || r.Attempts > 3 || r.Since.IsZero() || r.ConsumedThrough > r.Start) {
		return state, fmt.Errorf("%w: Inbox recovery", ErrInvalid)
	}
	if r := state.SessionRecovery; r != nil {
		validStage := func(stage string) bool {
			return stage == "backend" || stage == "admission" || stage == "rotation"
		}
		if !validStage(r.Stage) || r.Attempts < 0 || r.Attempts > 64 || !r.Blocked && r.NextAt.IsZero() ||
			len(r.Error) > 64<<10 || len(r.FirstError) > 64<<10 || r.FirstStage != "" && !validStage(r.FirstStage) {
			return state, fmt.Errorf("%w: Session recovery", ErrInvalid)
		}
	}
	if state.Version == schedulingVersion {
		var fields map[string]json.RawMessage
		if err := readSnapshot(path, &fields, maxPrivateFileBytes); err != nil {
			return state, err
		}
		for _, key := range []string{"enabled", "used", "session_generation", "session_start_used"} {
			if len(fields[key]) == 0 || string(fields[key]) == "null" {
				return state, fmt.Errorf("%w: missing collaboration %s", ErrInvalid, key)
			}
		}
		if state.SessionStartUsed > state.Used || (state.SessionGeneration != "" && !validSessionGeneration(state.SessionGeneration)) {
			return state, fmt.Errorf("%w: collaboration baseline", ErrInvalid)
		}
	}
	return state, nil
}

func (s *Store) saveScheduling(state memberScheduling) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, _, err := s.memberPath(state.MemberIdentity, "collaboration.json", true)
	if err != nil {
		return err
	}
	return s.save(path, state, maxPrivateFileBytes)
}

func (m *MemberAgent) persistScheduling(enabled bool, used uint64) error {
	return m.persistSchedulingLimit(enabled, used, m.turnLimit)
}

func (m *MemberAgent) persistSchedulingLimit(enabled bool, used, limit uint64) error {
	if !m.PersistentScheduling {
		m.enabled = enabled
		return nil
	}
	version := m.schedulingVersion
	if version == 0 {
		version = formatVersion
	}
	if m.automaticRotation() {
		limit = 0
	}
	err := m.Store.saveScheduling(memberScheduling{Version: version, MemberIdentity: m.Options.MemberIdentity, Enabled: enabled, RecoveryAttempted: m.recoveryAttempted, SessionRecovery: m.sessionRecovery, UserStop: m.userStop, Used: used, Limit: limit, SessionGeneration: m.sessionGeneration, SessionStartUsed: m.sessionStartUsed, Reclaimed: m.reclaimed, InboxRecovery: m.inboxRecovery, InboxContinuedAt: m.inboxContinuedAt, InboxContinueCount: m.inboxContinueCount})
	if err != nil {
		m.fault, m.paused = true, true
		m.lastError = "collaboration checkpoint failed: " + err.Error()
	} else {
		m.enabled = enabled
	}
	return err
}

// Only an operator enable grants more turns. Automatic resume and rotation do
// not replenish the allowance. Commit the limit before publishing it in memory.
func (m *MemberAgent) resumeScheduling(replenish bool) error {
	limit := m.turnLimit
	if !m.automaticRotation() && replenish && m.turnsUsed >= limit {
		if m.turnsUsed > ^uint64(0)-m.MaxTurns {
			return fmt.Errorf("%w: turn budget overflow", ErrInvalid)
		}
		limit = m.turnsUsed + m.MaxTurns
	}
	if err := m.persistSchedulingLimit(true, m.turnsUsed, limit); err != nil {
		return err
	}
	m.turnLimit, m.paused = limit, false
	return nil
}

func (s *service) restoreScheduling(member *recoveredMember, agent AgentSnapshot) error {
	state, err := s.store.loadScheduling(member.id)
	if errors.Is(err, os.ErrNotExist) {
		// Only an untouched membership may acquire the new-Room enable intent.
		// Legacy executed members have no durable pause proof and remain paused.
		opts := SessionOptions{MemberIdentity: member.id, StatePath: filepath.Join(s.store.dir, "agents", member.id.MembershipID, "session.json")}
		ref, _, refErr := storedSessionBackend(s.store).reference(opts)
		if refErr != nil {
			return refErr
		}
		state = memberScheduling{Version: formatVersion, MemberIdentity: member.id, Enabled: agent.TurnNumber == 0 && ref.Directory == "", Used: agent.TurnNumber}
		if member.automatic && agent.TurnNumber == 0 && ref.Directory == "" {
			state.Version = schedulingVersion
			state.SessionGeneration, err = storedSessionBackend(s.store).sessionGeneration(opts)
			if err != nil {
				return err
			}
		}
		if err := s.store.saveScheduling(state); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if state.Used < agent.TurnNumber {
		return fmt.Errorf("%w: collaboration budget behind agent checkpoint", ErrInvalid)
	}
	if member.automatic && state.Version == formatVersion {
		state, err = convertScheduling(state)
		if err != nil {
			return err
		}
		state.Limit = 0
		if err := s.store.saveScheduling(state); err != nil {
			return err
		}
	}
	member.used = state.Used
	member.limit = max(s.maxTurns, state.Limit)
	inputResume := agent.Turn != nil && agent.Turn.WorkID != "" && member.backendResume &&
		(agent.Turn.canContinueSession() || agent.Turn.EndKind == "cancelled")
	interrupted := agent.Turn != nil && agent.Turn.Status == "interrupted" &&
		(agent.Turn.WorkID == "" || agent.Turn.EndKind == "cancelled" || agent.Turn.EndKind == "service_interrupted")
	safe := agent.Turn == nil || member.contextReset || (member.runtimeResume || member.retryFreshOpen) && state.UserStop == nil || inputResume || ((agent.Turn.Status == "completed" || interrupted) && member.backendResume)
	if r := state.SessionRecovery; r != nil && r.Stage == "rotation" && !r.Blocked {
		rotation, err := s.store.loadRotation(member.id)
		if err != nil {
			return err
		}
		if rotation != nil && rotation.Phase == "completed" {
			if rotation.Recovery {
				r.Stage = "backend"
			} else {
				state.SessionRecovery = nil
			}
			if err := s.store.saveScheduling(state); err != nil {
				return err
			}
		} else {
			member.recovery = member.recovery || rotation != nil && rotation.Automatic
		}
	}
	if member.contextReset && s.unifiedInputs && member.blocked == "" {
		if err := s.restoreModelWork(agent, &state); err != nil {
			return err
		}
	}
	// A reclaimed generation must never fall through to automatic replacement,
	// even if startup can prove settlement but cannot resume its context.
	if state.Reclaimed {
		member.recovery = false
		if !member.backendResume && member.blocked == "" {
			member.blocked = "reclaimed Session requires verified original backend"
		}
	}
	member.resume = state.Enabled && safe && member.blocked == "" && (member.automatic || state.Used < member.limit) && (state.SessionRecovery == nil || !state.SessionRecovery.Blocked)
	member.recovery = member.recovery && state.Enabled && (state.SessionRecovery == nil || !state.SessionRecovery.Blocked)
	return nil
}

// Upgrade old scheduling without inventing a baseline for an executed Session.
// Empty generation means the old Session must be rotated before S3 admission.
func convertScheduling(state memberScheduling) (memberScheduling, error) {
	if state.Version != formatVersion || state.SessionGeneration != "" || state.SessionStartUsed != 0 {
		return state, ErrVersion
	}
	state.Version = schedulingVersion
	return state, nil
}

func (m *MemberAgent) initializeScheduling() error {
	if _, ok := m.Backend.(rotatingBackend); !ok {
		m.schedulingReady = true
		return nil
	}
	m.PersistentScheduling = true // Standalone DSH members persist counts as well.
	state, err := m.Store.loadScheduling(m.Options.MemberIdentity)
	if errors.Is(err, os.ErrNotExist) {
		// Only untouched members have a trustworthy first-generation baseline.
		state = memberScheduling{Version: formatVersion, MemberIdentity: m.Options.MemberIdentity, Used: max(m.turnsUsed, m.state.TurnNumber), Limit: m.turnLimit}
		var ref sessionReference
		var exists bool
		if m.Options.StatePath != "" {
			var refErr error
			ref, exists, refErr = m.Backend.(rotatingBackend).reference(m.Options)
			if refErr != nil {
				return refErr
			}
		}
		if m.state.TurnNumber == 0 && m.turnsUsed == 0 && !exists && !ref.Pending && ref.Directory == "" {
			generation, err := m.Backend.(rotatingBackend).sessionGeneration(m.Options)
			if err != nil {
				return err
			}
			state.Version, state.SessionGeneration = schedulingVersion, generation
		}
		err = m.Store.saveScheduling(state)
	}
	if err != nil {
		return err
	}
	if m.automaticRotation() && state.Version == formatVersion {
		state, err = convertScheduling(state)
		if err != nil {
			return err
		}
		state.Limit = 0
		if err = m.Store.saveScheduling(state); err != nil {
			return err
		}
	}
	m.schedulingVersion, m.sessionGeneration, m.sessionStartUsed = state.Version, state.SessionGeneration, state.SessionStartUsed
	m.enabled, m.recoveryAttempted = state.Enabled, state.RecoveryAttempted
	m.inboxRecovery, m.inboxContinuedAt, m.inboxContinueCount = state.InboxRecovery, state.InboxContinuedAt, state.InboxContinueCount
	m.turnsUsed, m.turnLimit = state.Used, max(m.turnLimit, state.Limit)
	m.reclaimed = state.Reclaimed
	m.sessionRecovery = state.SessionRecovery
	m.userStop = state.UserStop
	if m.sessionRecovery == nil && state.RecoveryAttempted {
		// Old one-shot recovery becomes a cooled-down retry, preserving the
		// spent attempt instead of renewing it on every service restart.
		m.sessionRecovery = &sessionRecovery{Stage: "backend", Attempts: 1, NextAt: m.now().Add(recoveryDelay(1))}
		if err := m.persistScheduling(m.enabled, state.Used); err != nil {
			return err
		}
	}
	if m.sessionRecovery != nil {
		m.rotationNext = m.sessionRecovery.NextAt
	}
	m.schedulingReady = true
	generation, err := m.Backend.(rotatingBackend).sessionGeneration(m.Options)
	if err != nil {
		return err
	}
	m.currentGeneration = generation
	if state.Version == schedulingVersion {
		if (state.SessionGeneration == "" && !m.automaticRotation()) || (state.SessionGeneration != "" && state.SessionGeneration != generation) {
			m.BackendBlocked = "Session generation and collaboration baseline require reconciliation"
		}
	}
	return nil
}

func (s *service) recoverMemberRotation(id MemberIdentity, agent AgentSnapshot) (*rotationRecord, error) {
	r, err := s.store.loadRotation(id)
	if err != nil || r == nil {
		return r, err
	}
	state, err := s.store.loadScheduling(id)
	if errors.Is(err, os.ErrNotExist) {
		return r, fmt.Errorf("%w: rotation has no collaboration checkpoint", ErrInvalid)
	}
	if err != nil {
		return r, err
	}
	if state.Used < agent.TurnNumber {
		return r, ErrConflict
	}
	opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(s.store.dir, "agents", id.MembershipID, "session.json")}
	return r, reconcileRotation(s.store, opts, r, &state)
}
