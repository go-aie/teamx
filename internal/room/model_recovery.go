package room

import (
	"context"
	"path/filepath"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Only an exact failed model request on the replaced generation qualifies.
func modelRejection(dir string, t *TurnRecord, r *rotationRecord) string {
	if r == nil || r.ModelTarget == nil || r.Reason != "model_change" ||
		t == nil || t.Status != "failed" || t.WorkID == "" || t.WorkGeneration != r.From ||
		t.StopIntent != stopIntentNone || t.EndKind != "" {
		return ""
	}
	generation := filepath.Join(dir, r.From)
	checker, ok := savedFactory(generation).(agent.ModelRejectionChecker)
	if !ok {
		return ""
	}
	return checker.RejectedModelShutdown(agent.FailedTurn{
		MemberIdentity: r.MemberIdentity, StateDir: generation, Turn: t.Number, Failure: t.Error,
	})
}

func modelWorkMatches(t *TurnRecord, v *workContinuationView) bool {
	return t != nil && v != nil && v.WorkID == t.WorkID && v.Execution == workExecution(t) &&
		(v.State == "pending" || v.Reason == "work_resume_exhausted")
}

// A failed shutdown normally requires inspection. Only an isolated direct
// member whose exact failure has since been settled by a model rotation may
// re-enter ordinary startup. The input owner still gates every continuation.
func (s *Store) repairedDirectShutdown(room RoomSnapshot, failure string) bool {
	if !room.IsDirect || len(room.Members) != 1 {
		return false
	}
	member := room.Members[0]
	id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
	r, err := s.loadRotation(id)
	if err != nil || r == nil || r.ModelTarget == nil || r.Phase != "completed" {
		return false
	}
	control, err := s.loadScheduling(id)
	if err != nil || !control.Enabled || control.UserStop != nil || control.SessionGeneration != r.To || control.Used != r.BaseUsed {
		return false
	}
	a, err := s.LoadAgent(id)
	if err != nil || a.Turn == nil || failure == "" {
		return false
	}
	dir := filepath.Join(s.dir, "agents", id.MembershipID)
	ref, _, err := readSessionReference(filepath.Join(dir, "session.json"), id)
	if err != nil || !ref.Pending || ref.Directory != r.To || modelRejection(dir, a.Turn, r) != failure {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.loadMemberContinuationLocked(id)
	return err == nil && v.Closure == nil && v.WorkID == a.Turn.WorkID && v.CurrentExecution == workExecution(a.Turn) && s.checkRecoveryBusinessLocked(id) == nil
}

// The model gate and original rotation still own admission. Never renew a
// different work item or undo a later human pause.
func renewModelWork(ctx context.Context, store continuationSchedulingStore, id MemberIdentity, v *workContinuationView, now time.Time) error {
	if v.Reason != "work_resume_exhausted" {
		return nil
	}
	return store.grantInputWork(ctx, id, v, now, true)
}

func (m *MemberAgent) resumeAfterModelRepair(pending *workContinuationView) {
	if !m.enabled || m.userStop != nil || m.fault || m.sessionRecovery != nil && m.sessionRecovery.Stage != "backend" {
		return
	}
	store, ok := m.Store.(continuationSchedulingStore)
	if !ok {
		return
	}
	if err := renewModelWork(m.owner, store, m.Options.MemberIdentity, pending, m.now()); err != nil {
		m.lastError = err.Error()
		return
	}
	m.sessionRecovery, m.recoveryAttempted = nil, false
	m.rotationNext = time.Time{}
	if m.persistScheduling(m.enabled, m.turnsUsed) == nil {
		m.paused = false
	}
}

func (s *service) restoreModelWork(agent AgentSnapshot, state *memberScheduling) error {
	if !state.Enabled || state.UserStop != nil || state.SessionRecovery != nil && state.SessionRecovery.Stage != "backend" {
		return nil
	}
	id := agent.MemberIdentity
	v := s.store.continuationStatus(id)
	if !modelWorkMatches(agent.Turn, v) {
		return nil
	}
	r, err := s.store.loadRotation(id)
	if err != nil {
		return err
	}
	if r == nil || r.Phase != "completed" || r.To != state.SessionGeneration || modelRejection(filepath.Join(s.store.dir, "agents", id.MembershipID), agent.Turn, r) == "" {
		return nil
	}
	if err := renewModelWork(s.ctx, s.store, id, v, time.Now()); err != nil {
		return err
	}
	if state.SessionRecovery == nil && !state.RecoveryAttempted {
		return nil
	}
	state.SessionRecovery, state.RecoveryAttempted = nil, false
	return s.store.saveScheduling(*state)
}
