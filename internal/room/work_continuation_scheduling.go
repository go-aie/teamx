package room

import (
	"context"
	"errors"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

func workContinuationDelay(attempt int) time.Duration {
	return [...]time.Duration{15 * time.Second, time.Minute, 5 * time.Minute}[min(max(attempt, 0), 2)]
}

type continuationSchedulingStore interface {
	prepareInputWork(context.Context, MemberIdentity, inputstream.Execution, *workContinuationView) (workContinuation, error)
	reserveInputWork(context.Context, MemberIdentity, inputstream.Execution, string) error
	grantInputWork(context.Context, MemberIdentity, *workContinuationView, time.Time, bool) error
}

// Calendar keeps its own run state; this only limits new work during input
// recovery, using the same durable association as Prompt preparation.
func (s *Store) recoveringInputWork(id MemberIdentity, e inputstream.Execution) (bool, error) {
	if s.continuationStatus(id) == nil {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.loadMemberContinuationLocked(id)
	if err != nil {
		return false, err
	}
	return v.Closure == nil && v.CurrentExecution == e && v.Origin.Execution != e, nil
}

func (m *MemberAgent) pendingContinuation() *workContinuationView {
	if m.Inputs == nil {
		return nil
	}
	if store, ok := m.Store.(continuationControlStore); ok {
		return store.continuationStatus(m.Options.MemberIdentity)
	}
	return nil
}

// An open root owns this member's input admission, including when newer input
// or Calendar work arrives. The original scheduler still owns every slot.
func (m *MemberAgent) workReady() bool {
	if v := m.pendingContinuation(); v != nil {
		return m.continuationReady(v)
	}
	return m.roomReady() || m.inboxReady() || m.AdditionalWorkReady != nil && m.AdditionalWorkReady()
}

// An adapter may report this only after joining the original operation
// and verifying that no formal input was handed off.
type inputNotSent struct{ error }

// The device exited before releasing work on the confirmed page.
// The backend must verify the original receipt before handing off work.
type memberWorkPending struct{ error }

// Only a bound, settled resume that failed before opening the native
// conversation may select a replacement. Generic worker errors never qualify.
var errMemberHistoryMissing = errors.New("Claude Code original history missing before work release")

const memberHistoryMissing = "member_history_missing"

func (e *inputNotSent) Unwrap() error { return e.error }

func (t *TurnRecord) canContinueSession() bool {
	return t.EndKind == "max_tokens" || t.EndKind == "max_turn_requests" || t.EndKind == "input_not_sent" || t.EndKind == "member_work_pending"
}

func (t *TurnRecord) inputRetryPending(v *workContinuationView) bool {
	return t != nil && t.EndKind == "input_not_sent" && t.Status == "failed" && t.StopIntent != stopIntentUser &&
		v != nil && v.State == "pending" && v.WorkID == t.WorkID && v.Execution == workExecution(t)
}

func (m *MemberAgent) continuationReady(v *workContinuationView) bool {
	if !m.continuationEligible(v) {
		return false
	}
	t := m.state.Turn
	// A completed original rotation is the authority for a replacement target.
	// The input root remains bound to the old attempt until the next checkpoint.
	if m.continuationRotated(v) {
		return true
	}
	return v.Execution.Generation == m.currentGeneration &&
		(m.session != nil && (t.canContinueSession() || t.EndKind == "cancelled") || m.ResumeContinuation)
}

func (m *MemberAgent) continuationRotated(v *workContinuationView) bool {
	r := m.rotationRecord
	return r != nil && r.Phase == "completed" && r.From == v.Execution.Generation && r.To == m.currentGeneration
}

// A joined device operation and a confirmed last page do not establish
// whether work started. A crash can lose the outcome before TurnRecord
// commits it, even if the original Session is still resumable.
func (m *MemberAgent) remoteReleaseUnknown(v *workContinuationView) bool {
	t := m.state.Turn
	return v.confirmedRoomEnd && t != nil && t.EndKind == "service_interrupted" &&
		t.WorkID == v.WorkID && workExecution(t) == v.Execution && m.remoteMember()
}

// Shared by Prompt admission and backend preparation. A pending root must not
// rotate a backend during backoff, after exhaustion, or through an input gate.
// Backend settlement and business outcome checks remain in the original owners.
func (m *MemberAgent) continuationEligible(v *workContinuationView) bool {
	t := m.state.Turn
	return m.enabled && v.State != "blocked" && !m.remoteReleaseUnknown(v) && v.AutoResumeAttempts < 3 && !m.now().Before(v.NextAt) &&
		!m.inboxPolling && m.inputStatus != nil && m.inputStatus.Blocked == "" &&
		(m.sessionRecovery == nil || !m.sessionRecovery.Blocked &&
			(!(m.RecoveryPending || m.sessionRecovery.Stage != "backend") || !m.now().Before(m.sessionRecovery.NextAt))) &&
		t != nil && t.WorkID == v.WorkID && workExecution(t) == v.Execution && t.StopIntent != stopIntentUser &&
		(t.Status == "failed" || t.Status == "interrupted") &&
		(m.userStop == nil || m.userStop.WorkID != v.WorkID && m.userStop.Turn != t.Number)
}
func (m *MemberAgent) healthyContinuation(w *memberTurn) bool {
	t := w.state.Turn
	return !m.fault && w.session != nil && !w.stopRequested && !w.userStopped.Load() && t != nil && t.WorkID != "" &&
		t.canContinueSession()
}
func (m *MemberAgent) grantContinuation() error {
	v := m.pendingContinuation()
	if v == nil {
		return nil
	}
	store, ok := m.Store.(continuationSchedulingStore)
	if !ok {
		return ErrIdentity
	}
	return store.grantInputWork(m.owner, m.Options.MemberIdentity, v, m.now(), false)
}

func (s *Store) prepareInputWork(ctx context.Context, id MemberIdentity, e inputstream.Execution, expected *workContinuationView) (workContinuation, error) {
	p := s.continuationInputHandle(id)
	if p == nil {
		return workContinuation{}, ErrIdentity
	}
	var work string
	var revision uint64
	if expected != nil {
		work, revision = expected.WorkID, expected.Revision
	}
	return p.prepareContinuation(ctx, e, work, revision)
}
func (s *Store) reserveInputWork(ctx context.Context, id MemberIdentity, e inputstream.Execution, work string) error {
	p := s.continuationInputHandle(id)
	if p == nil {
		return ErrIdentity
	}
	return p.run(ctx, "work_context", func(context.Context) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := p.checkLocked(); err != nil {
			return err
		}
		v, err := p.loadContinuationLocked()
		if err != nil {
			return err
		}
		a, err := p.loadContinuationAgentLocked()
		if err != nil {
			return err
		}
		control, err := s.loadSchedulingLocked(id)
		if err != nil {
			return err
		}
		if v.Closure != nil || v.WorkID != work || v.CurrentExecution != e || a.Turn == nil || a.Turn.Status != "running" || a.Turn.WorkID != work || workExecution(a.Turn) != e || v.AutoResumeAttempts >= 3 || control.UserStop != nil && (control.UserStop.WorkID == work || control.UserStop.Turn == e.Turn) {
			return ErrBusy
		}
		v.AutoResumeAttempts++
		return p.saveContinuationLocked(v)
	})
}
func (s *Store) grantInputWork(ctx context.Context, id MemberIdentity, expected *workContinuationView, now time.Time, modelRepair bool) error {
	p := s.continuationInputHandle(id)
	if p == nil {
		return ErrIdentity
	}
	return p.run(ctx, "work_context", func(context.Context) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := p.checkLocked(); err != nil {
			return err
		}
		v, err := p.loadContinuationLocked()
		if err != nil {
			return err
		}
		if v.Closure != nil || v.WorkID != expected.WorkID || v.Revision != expected.Revision || v.RetryGrants == ^uint64(0) {
			return ErrConflict
		}
		a, err := p.loadContinuationAgentLocked()
		if err != nil {
			return err
		}
		if a.Turn == nil || a.Turn.WorkID != v.WorkID || workExecution(a.Turn) != v.CurrentExecution || a.Turn.Status == "running" {
			return ErrBusy
		}
		control, err := s.loadSchedulingLocked(id)
		if err != nil {
			return err
		}
		if control.UserStop != nil && control.UserStop.WorkID == v.WorkID {
			return ErrBusy
		}
		if modelRepair {
			if !control.Enabled || control.UserStop != nil || v.AutoResumeAttempts != 3 || a.Turn.StopIntent == stopIntentUser {
				return ErrBusy
			}
			// One additional attempt, consumed through the normal reservation.
			// A restart before reservation observes the already renewed budget.
			v.AutoResumeAttempts--
		} else {
			v.AutoResumeAttempts = 0
		}
		v.NextAt = now
		v.RetryGrants++
		v.LastRetryAt = now
		return p.saveContinuationLocked(v)
	})
}

// Only explicit adapter outcomes qualify. A joined protocol, storage or
// cleanup error must never acquire the healthy Session continuation exemption.
func workTurnEndKind(backend Backend, err error) string {
	if err == nil {
		return "end_turn"
	}
	if policy, ok := backend.(interface{ workEndKind(error) string }); ok {
		return policy.workEndKind(err)
	}
	return ""
}
func (b dshBackend) workEndKind(err error) string {
	reason := ""
	var walk func(error) bool
	walk = func(e error) bool {
		if e == errBackendPaused {
			return true
		}
		if e == errMemberHistoryMissing && b.memberRemote() {
			if reason != "" {
				return false
			}
			reason = memberHistoryMissing
			return true
		}
		if _, ok := e.(*memberWorkPending); ok && b.memberRemote() {
			if reason != "" && reason != "member_work_pending" {
				return false
			}
			reason = "member_work_pending"
			return true
		}
		if _, ok := e.(*inputNotSent); ok {
			if reason != "" && reason != "input_not_sent" {
				return false
			}
			reason = "input_not_sent"
			return true
		}
		if stop, ok := e.(*dsh.StopError); ok {
			if stop.Reason != "max_tokens" && stop.Reason != "max_turn_requests" && stop.Reason != "refusal" {
				return false
			}
			if reason != "" && reason != stop.Reason {
				return false
			}
			reason = stop.Reason
			return true
		}
		switch e := e.(type) {
		case interface{ Unwrap() []error }:
			for _, child := range e.Unwrap() {
				if !walk(child) {
					return false
				}
			}
			return true
		case interface{ Unwrap() error }:
			return walk(e.Unwrap())
		}
		return false
	}
	if errors.Is(err, errBackendDisabled) || !walk(err) {
		return ""
	}
	return reason
}

// A joined owned close permits lazy reopening of this same generation only
// through the adapter's original resume/configuration checks.
func (b dshBackend) afterOwnedClose() Backend { b.recover = true; return b }
