package room

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/app/agents"
	"github.com/go-aie/teamx/internal/inputstream"
)

const defaultMaxTurns uint64 = 16

// MemberAgent owns scheduling and agent.json. The worker owns session.json
// through Session. Neither worker mutates the Actor's live state.
//
//actorx:actor
type MemberAgent struct {
	CapabilityReady     func() bool
	AdditionalWorkReady func() bool
	ExecutionBinding    func(uint64) (turnExecution, error)
	ObserveTurnFinished func(MemberIdentity, turnExecution, TurnRecord, error)

	Inputs             func(context.Context) (unifiedInputStatus, error)
	ClaimInputRecovery func(context.Context) error
	// CheckContinuation gates both pending Work and stalled input before a new turn.
	CheckContinuation    func(context.Context) error
	inputStatus          *unifiedInputStatus
	Observe              func()
	ObserveEnabled       func() bool
	observedStatus       *observedMember
	ModelGate            string
	Options              SessionOptions
	Backend              Backend
	Store                memberStateStore
	Room                 actorx.Addr
	MergeWindow          time.Duration
	Restored             *AgentSnapshot // Loaded and validated before Spawn; starts paused.
	MaxTurns             uint64         // Cumulative limit for backends without automatic rotation.
	SessionMaxTurns      uint64
	RequestRotation      func(context.Context, MemberIdentity, string) error
	RequestRecovery      func(context.Context, MemberIdentity, string) error
	RecoveryPending      bool        // Startup candidate; armed only after HTTP is serving.
	remoteExitReady      func() bool // Recheck a late device exit after service interruption.
	ResumeContinuation   bool        // Startup verified the original backend and terminal input binding.
	recoveryArmed        bool
	recoveryAttempted    bool
	sessionRecovery      *sessionRecovery
	userStop             *userStop
	enabled              bool                // Durable user intent, independent of fault pause.
	environmentControl   *environmentHandoff // Actor-owned; a lost viewer leaves durable scheduling paused.
	rotationRequest      bool
	rotationNext         time.Time
	BackendBlocked       string // Restored backend cannot safely open a new session.
	PersistentScheduling bool
	RestoredTurnsUsed    uint64
	RestoredTurnLimit    uint64
	ExecutionFrozen      *atomic.Bool                               // shared service shutdown boundary
	Inbox                func(context.Context) (InboxStatus, error) // Bounded, asynchronous reconciliation.
	inbox                *InboxStatus
	inboxPolling         bool
	inboxNext            time.Time
	inboxRecovery        *inboxRecovery
	inboxRecoveryBlock   string
	inboxContinuedAt     time.Time
	inboxContinueCount   uint64
	inboxContinuePending bool // Explicit operator request; never restored as automatic retry.

	owner             actorx.Context
	latest            *UnreadChanged
	state             AgentSnapshot
	session           *ownedSession
	capacityWait      *sessionCapacityError
	capacitySince     time.Time
	idleOffer         *idleSession
	idleChecking      bool
	reclaiming        bool
	reclaimed         bool // Only a verified resume may reopen the idle generation.
	idleRetry         time.Time
	work              *memberTurn
	active            bool
	paused            bool
	retry             bool
	fault             bool
	lastError         string
	due               time.Time
	deviceWait        int
	cancel            context.CancelFunc
	now               func() time.Time
	waitMaintenance   func(context.Context) error
	turnsUsed         uint64
	turnLimit         uint64
	rotation          *SessionRotation
	rotationWork      *memberRotation
	rotationRecord    *rotationRecord
	rotationLease     *rotationLease
	schedulingVersion int
	schedulingReady   bool
	pauseRevision     uint64
	currentGeneration string
	sessionGeneration string
	sessionStartUsed  uint64
	rotationEnable    bool

	scheduler     actorx.Addr
	target        actorx.Addr
	request       *agents.RequestTurn
	requestNumber uint64
	checking      bool
	checked       *checkedTurn
	releasing     map[agents.TurnGranted]struct{}
}

func (m *MemberAgent) Started(ctx actorx.Context, _ actorx.Started) error {
	defer m.observeStatus()
	m.owner = ctx.WithContext(context.WithoutCancel(ctx))
	m.paused = true // New members start only after an explicit run request.
	m.turnsUsed = m.RestoredTurnsUsed
	m.lastError = m.BackendBlocked
	if m.MaxTurns == 0 {
		m.MaxTurns = defaultMaxTurns
	}
	m.turnLimit = max(m.MaxTurns, m.RestoredTurnLimit)
	m.state = AgentSnapshot{Version: formatVersion, MemberIdentity: m.Options.MemberIdentity}
	if m.Restored != nil {
		m.state = *m.Restored
		if m.state.MemberIdentity != m.Options.MemberIdentity {
			return ErrIdentity
		}
		if err := m.state.validate(); err != nil {
			return err
		}
		if m.state.Turn != nil && m.state.Turn.Status == "running" {
			return fmt.Errorf("running checkpoint must be recovered before Spawn")
		}
	}
	if m.now == nil {
		m.now = time.Now
	}
	if err := m.initializeScheduling(); err != nil && !errors.Is(err, ErrIdentity) {
		return err
	}
	if m.lastError == "" && m.sessionRecovery != nil {
		m.lastError = m.sessionRecovery.Error
	}
	if _, capable := m.Backend.(rotatingBackend); m.schedulingReady && capable {
		if r, err := m.Store.loadRotation(m.Options.MemberIdentity); err != nil {
			return err
		} else if r != nil {
			m.rotationRecord = r
			if r.Phase == "completed" {
				m.rotationStatus("completed")
			} else {
				m.rotationStatus("failed")
				m.BackendBlocked = "rotation requires reconciliation"
			}
		}
	}

	if m.ModelGate != "" {
		m.paused = !m.enabled
	}
	return m.maintain()
}

func (m *MemberAgent) Notify(_ actorx.Context, msg UnreadChanged) error {
	defer m.observeStatus()
	if msg.MemberIdentity != m.Options.MemberIdentity {
		return ErrIdentity
	}
	if m.latest == nil || msg.Revision > m.latest.Revision {
		copy := msg
		m.latest = &copy
		if m.due.IsZero() {
			m.due = m.now().Add(m.MergeWindow)
		}
	}
	m.schedule()
	return nil
}

func (m *MemberAgent) Inspect(_ actorx.Context, msg InspectMember) (MemberStatus, error) {
	if msg.MemberIdentity != m.Options.MemberIdentity {
		return MemberStatus{}, ErrIdentity
	}
	return m.status(), nil
}

func (m *MemberAgent) status() MemberStatus {
	status := "idle"
	switch {
	case m.reclaiming:
		status = "closing"
	case m.rotation != nil && (m.rotation.Status == "waiting" || m.rotation.Status == "closing"):
		status = "rotating"
	case m.fault:
		status = "checkpoint_failed"
	case m.active:
		status = "running"
	case m.request != nil || m.deviceWait > 0 && !m.paused:
		status = "waiting"
	case !m.automaticRotation() && m.turnsUsed >= m.turnLimit:
		status = "budget_exhausted"
	case m.BackendBlocked != "":
		status = "backend_blocked"
	case m.paused:
		status = "paused"
	case m.inputStatus != nil && m.inputStatus.Recovery != nil:
		status = "inbox_waiting"
		if m.inputStatus.Recovery.Attempts >= 3 || m.inputStatus.Blocked != "" {
			status = "inbox_stalled"
		}
	case m.inboxRecovery != nil:
		status = "inbox_waiting"
		if m.inboxRecovery.Attempts >= 3 || m.inboxRecoveryBlock != "" || m.state.Turn == nil || m.state.Turn.Status != "completed" {
			status = "inbox_stalled"
		}
	}
	if m.recoveringSession() {
		status = "recovering"
	}
	// Turn records the last attempt, which may remain interrupted or failed
	// after scheduling is explicitly resumed. It is not the current status.
	state := m.state
	if state.Turn != nil {
		copy := *state.Turn
		state.Turn = &copy
	}
	result := MemberStatus{CurrentGeneration: m.currentGeneration, PauseRevision: m.pauseRevision, Status: status, Active: m.active, Paused: m.paused || m.rotation != nil && m.rotation.Status == "failed", Agent: &state, Error: m.lastError,
		SessionResetRequired: m.BackendBlocked != "", SessionGeneration: m.sessionGeneration, SessionStartUsed: m.sessionStartUsed,
		TurnBudget: &TurnBudget{Limit: m.turnLimit, Used: m.turnsUsed, Grant: m.MaxTurns}}
	if m.sessionRecovery != nil {
		copy := *m.sessionRecovery
		result.SessionRecovery = &copy
	}
	result.EnvironmentControl = m.environmentControlView()
	if m.automaticRotation() {
		result.TurnBudget = nil
		result.SessionTurns = &SessionTurns{Limit: m.SessionMaxTurns, Total: m.turnsUsed, BaselineKnown: m.sessionGeneration != ""}
		if result.SessionTurns.BaselineKnown {
			result.SessionTurns.Used = m.turnsUsed - m.sessionStartUsed
		}
	}
	if m.inbox != nil {
		copy := *m.inbox
		result.Inbox = &copy
	}
	if m.inboxRecovery != nil {
		copy := *m.inboxRecovery
		result.InboxRecovery = &copy
	}
	if v := m.inputStatus; v != nil && v.Recovery != nil {
		result.InputRecovery = &inputRecoveryView{Pending: v.Pending, Attempts: v.Recovery.Attempts, Since: v.Recovery.Since, NextAt: v.Recovery.Next, Blocked: v.Blocked}
	}
	if m.work != nil {
		result.ExecutionID = m.turnsUsed
		result.Stopping = m.work.stopRequested
		if reason := m.work.cleanupReason.Load(); reason != nil {
			result.Error = *reason
			result.Status = "closing"
		}
	}
	if m.rotation != nil {
		copy := *m.rotation
		result.Rotation = &copy
	}
	if m.latest != nil {
		copy := *m.latest
		result.Notification = &copy
	}
	if store, ok := m.Store.(continuationControlStore); ok {
		result.WorkContinuation = store.continuationStatus(m.Options.MemberIdentity)
		if v := result.WorkContinuation; v != nil {
			if m.active {
				v.State = "running"
			} else if m.userStop != nil && m.userStop.WorkID == v.WorkID {
				v.State, v.Reason = "blocked", "waiting_for_stop_settlement"
			} else if m.remoteReleaseUnknown(v) {
				v.State, v.Reason = "blocked", "remote_work_release_unknown"
			} else if m.awaitingReceiptRecovery(v) {
				result.Status = "recovering"
			} else if m.state.Turn != nil && m.state.Turn.EndKind == "" && !m.continuationReady(v) && !m.canRecoverSession() && (m.state.Turn.Status == "failed" || m.state.Turn.Status == "interrupted") {
				v.State, v.Reason = "blocked", m.state.Turn.Error
			} else if m.inputStatus != nil && m.inputStatus.Blocked != "" {
				v.State, v.Reason = "blocked", m.inputStatus.Blocked
			} else if v.Execution.Generation != m.currentGeneration && !m.continuationRotated(v) {
				v.State = "blocked"
				if v.Reason == "" {
					v.Reason = "work_generation_requires_reconciliation"
				}
			} else if m.paused || m.fault || result.Error != "" || m.BackendBlocked != "" {
				v.State = "blocked"
				if v.Reason == "" {
					v.Reason = result.Error
				}
				if v.Reason == "" {
					v.Reason = m.BackendBlocked
				}
				if v.Reason == "" {
					v.Reason = "paused"
				}
			}
			if result.Status == "idle" && v.State == "blocked" && v.Reason != "waiting_for_stop_settlement" {
				result.Status = "work_blocked"
			}
		}
	}
	result.Notice = executionNotice(result, m.Backend)
	if m.deviceWait > 0 && result.Status == "waiting" {
		result.Notice = &ExecutionNotice{Code: "device_wait", Message: "消息已保留，设备可用且有名额后将自动继续。"}
	}
	if w := m.capacityWait; w != nil && (result.Status == "idle" || result.Status == "recovering" || result.Status == "inbox_waiting") && result.Error == "" && m.ModelGate == "" {
		result.Status = "waiting"
		result.Notice = &ExecutionNotice{Code: "session_capacity", Message: w.Error()}
	}
	if result.Status == "recovering" {
		if notice := m.recoveryWaitNotice(); notice != nil {
			result.Notice = notice
			if notice.Code == "recovery_check_failed" {
				result.Status = "backend_blocked"
				if m.inputStatus != nil && m.inputStatus.Blocked != "" {
					if result.Error == "" {
						result.Error = m.inputStatus.Blocked
					} else if !strings.Contains(result.Error, m.inputStatus.Blocked) {
						result.Error += "\n" + m.inputStatus.Blocked
					}
				}
			}
		}
	}
	return result
}

func (m *MemberAgent) Control(ctx actorx.Context, msg ControlMember) (MemberStatus, error) {
	defer m.observeStatus()
	if msg.MemberIdentity != m.Options.MemberIdentity {
		return MemberStatus{}, ErrIdentity
	}
	m.expireEnvironmentControl()
	if m.environmentHeld() && (msg.Action == "run" || msg.Action == "enable" || msg.Action == "rotate" || msg.modelGate != nil) {
		return m.status(), ErrBusy
	}
	if msg.capabilitiesChanged {
		m.withdrawTurn()
		m.schedule()
		return m.status(), nil
	}
	if msg.modelGate != nil {
		if *msg.modelGate != "" && m.ModelGate != "" && m.ModelGate != *msg.modelGate {
			return m.status(), ErrBusy
		}
		m.ModelGate = *msg.modelGate
		m.withdrawTurn()
		m.schedule()
		return m.status(), nil
	}
	// Shutdown cancels retained work without changing durable collaboration intent.
	if msg.Action == "settle" {
		m.cancelCapacityWait()
		m.withdrawTurn()
		if m.cancel != nil {
			m.cancel()
		}
		return m.status(), nil
	}
	if m.reclaiming && msg.Action != "pause" {
		return m.status(), ErrBusy
	}
	if !m.schedulingReady {
		if err := m.initializeScheduling(); err != nil {
			return MemberStatus{}, err
		}
	}
	if strings.HasPrefix(msg.Action, "environment_") {
		return m.controlEnvironment(ctx, msg)
	}
	switch msg.Action {
	case "inbox_continue":
		if m.Inputs != nil {
			if err := m.continueInput(); err != nil {
				return m.status(), err
			}
			m.schedule()
			return m.status(), nil
		}
		if err := m.continueInbox(); err != nil {
			return m.status(), err
		}
		m.schedule()
	case "recover":
		if !msg.automatic {
			return MemberStatus{}, ErrRequest
		}
		m.recoveryArmed = true
		m.schedule()
	case "rotate":
		if err := m.prepareRotation(msg); err != nil {
			return m.status(), err
		}

	case "cancel_bound":
		if msg.expectedBinding == nil || m.ExecutionBinding == nil || !m.active || m.work == nil {
			return m.status(), ErrConflict
		}
		binding, err := m.ExecutionBinding(msg.expectedBinding.Turn)
		if err != nil || binding != *msg.expectedBinding {
			return m.status(), ErrConflict
		}
		m.work.stopRequested = true
		if m.cancel != nil {
			m.cancel()
		}
	case "cancel":
		if msg.WorkID != "" || msg.ExpectedRevision != 0 {
			if msg.ExecutionID != 0 || msg.WorkID == "" || msg.ExpectedRevision == 0 {
				return m.status(), ErrRequest
			}
			if err := m.stopIdleContinuation(ctx, msg); err != nil {
				return m.status(), err
			}
			m.schedule()
			return m.status(), nil
		}
		// Bind the request to one admitted attempt. A delayed click must never
		// cancel a later turn, including one in a replacement Session.
		if msg.ExecutionID == 0 {
			return MemberStatus{}, ErrRequest
		}
		if msg.ExecutionID != m.turnsUsed {
			return m.status(), ErrConflict
		}
		if m.active && m.work != nil && m.cancel != nil {
			if err := m.recordUserStop(msg.stopActor, msg.stopName); err != nil {
				return m.status(), err
			}
			m.work.stopRequested = true
			m.cancel()
		}
		// The result event is published by schedule after the worker settles.

	case "pause":
		m.inboxContinuePending = false
		if !msg.internalPause {
			m.pauseRevision++
		}
		m.rotationEnable = false
		if err := m.persistScheduling(false, m.turnsUsed); err != nil {
			return MemberStatus{}, err
		}
		m.paused, m.retry = true, false
		// Keep the nomination until an in-flight close settles. Otherwise a
		// second waiter could close another session for the same shortage.
		if !m.reclaiming {
			m.withdrawIdle()
		}
		m.cancelCapacityWait()
		m.withdrawTurn()
		if msg.Cancel && m.cancel != nil {
			m.lastError = "cancellation requested; waiting for turn settlement"
			m.cancel()
		}
	case "run", "enable":
		if msg.expectedPause != nil && *msg.expectedPause != m.pauseRevision {
			return m.status(), nil
		}
		if msg.State.MemberIdentity != m.Options.MemberIdentity {
			return MemberStatus{}, ErrIdentity
		}
		if m.fault {
			return MemberStatus{}, fmt.Errorf("checkpoint failure requires inspection and service recovery: %s", m.lastError)
		}
		if m.rotationRecord != nil && m.rotationRecord.Phase != "completed" {
			if msg.Action != "enable" {
				return m.status(), rotationDiagnostic(m.rotation)
			}
			err := m.enableRotation(msg)
			return m.status(), err
		}
		if msg.lease != nil && msg.lease.enableOperation != "" {
			return m.status(), ErrConflict
		}
		if m.ModelGate != "" || m.rotationWork != nil {
			return MemberStatus{}, ErrBusy
		}
		if msg.Action == "enable" && m.active {
			return MemberStatus{}, ErrBusy
		}
		if msg.Action == "enable" {
			m.recoveryAttempted = false
			m.sessionRecovery = nil
			m.rotationNext = time.Time{}
			m.RecoveryPending, m.recoveryArmed = false, false
			if v := m.pendingContinuation(); v != nil && m.remoteMember() && m.state.Turn != nil && m.state.Turn.EndKind == memberHistoryMissing && v.Execution.Generation == m.currentGeneration {
				m.RecoveryPending, m.recoveryArmed = true, true
			}
		}
		if m.active && msg.Retry {
			return MemberStatus{}, ErrBusy
		}
		if !m.active && (msg.Action == "enable" || msg.Retry) {
			if err := m.grantContinuation(); err != nil {
				return m.status(), err
			}
		}
		if m.BackendBlocked != "" {
			if msg.Action != "enable" {
				return MemberStatus{}, fmt.Errorf("%s", m.BackendBlocked)
			}
			// The same settlement checks as explicit rotation remain mandatory.
			status, err := m.Control(ctx, ControlMember{MemberIdentity: msg.MemberIdentity, Action: "rotate", Resume: true, Replenish: true, lease: msg.lease})
			if err == nil {
				m.rotationEnable = true
			}
			return status, err
		}
		if !m.automaticRotation() && m.turnsUsed >= m.turnLimit && msg.Action != "enable" {
			return MemberStatus{}, ErrTurnBudget
		}
		if backend, ok := m.Backend.(backendRunCheck); ok && m.session == nil && !m.active {
			if err := backend.CheckRun(); err != nil {
				return MemberStatus{}, err
			}
		}
		if err := m.resumeScheduling(msg.Action == "enable"); err != nil {
			return MemberStatus{}, err
		}
		m.retry = msg.Retry
		if msg.Action == "enable" && !m.active && m.state.Turn != nil && (m.state.Turn.Status == "failed" || m.state.Turn.Status == "interrupted") {
			m.retry = true
		}
		if !m.active {
			// Resuming acknowledges the settled error; Turn retains its history.
			m.lastError = ""
		}
		if err := m.Notify(ctx, msg.State); err != nil {
			return MemberStatus{}, err
		}
	default:
		return MemberStatus{}, ErrRequest
	}
	return m.status(), nil
}

// This small owned timer also retries task admission without requiring a new
// notification. One timer plus one turn bounds the member's work allocation.
func (m *MemberAgent) maintain() error {
	wait := m.waitMaintenance
	if wait == nil {
		wait = waitMemberMaintenance
	}
	_, err := actorx.StartTask(m.owner, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, wait(ctx)
	}, func(_ struct{}, err error) bool {
		defer m.observeStatus()
		if err == nil {
			m.expireEnvironmentControl()
			if err := m.maintain(); err != nil {
				m.owner.Stop(fmt.Errorf("member maintenance unavailable: %w", err))
			} else {
				m.maintainIdleSession()
				m.pollInbox()
				m.schedule()
			}
		}
		return true
	}, nil)
	return err
}

func waitMemberMaintenance(ctx context.Context) error {
	timer := time.NewTimer(25 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type memberTurn struct {
	wake          chan<- struct{} // Actor-owned, for an accepted delivery only.
	stopRequested bool            // Actor-owned; inspected only after the worker has settled.
	userStopped   atomic.Bool     // Worker reads only when writing the terminal checkpoint.
	session       *ownedSession
	state         AgentSnapshot
	started       bool
	ended         bool
	openSettled   bool // Worker-verified durable settlement after failed Open.
	// The worker publishes only an immutable diagnostic while joining cleanup;
	// all scheduling fields remain owned by the actor.
	cleanupReason atomic.Pointer[string]
}

func (m *MemberAgent) BindScheduler(_ actorx.Context, msg bindTurnScheduler) (struct{}, error) {
	if msg.Scheduler.IsZero() || msg.Target.IsZero() || !m.scheduler.IsZero() {
		return struct{}{}, ErrRequest
	}
	m.scheduler, m.target = msg.Scheduler, msg.Target
	return struct{}{}, nil
}

func (m *MemberAgent) ready() bool {
	return (m.CapabilityReady == nil || m.CapabilityReady()) && m.ModelGate == "" && (m.ExecutionFrozen == nil || !m.ExecutionFrozen.Load()) && !m.active && !m.paused && !m.fault && m.BackendBlocked == "" &&
		m.rotationWork == nil && (m.rotation == nil || (m.rotation.Status != "waiting" && m.rotation.Status != "closing")) &&
		(m.rotationRecord == nil || m.rotationRecord.Phase == "completed") && (m.automaticRotation() || m.turnsUsed < m.turnLimit) && m.workReady() && !m.now().Before(m.due)
}

func (m *MemberAgent) roomReady() bool {
	if m.latest == nil || m.latest.UnreadCount == 0 {
		return false
	}
	if m.retry || m.latest.NewestUnreadSeq > m.state.LastOfferedUnreadSeq {
		return true
	}
	// This backend confirms at most one page per attempt. The remaining
	// messages were in the original offer, so no newer wake-up is required.
	return m.remoteMember() && m.state.Turn != nil && m.state.Turn.Status == "completed"
}

func (m *MemberAgent) remoteMember() bool {
	b, ok := m.Backend.(interface{ memberRemote() bool })
	return ok && b.memberRemote()
}

func (m *MemberAgent) inboxReady() bool {
	if m.Inputs != nil {
		return !m.inboxPolling && m.inputStatus != nil && (m.inputStatus.Ready || m.retry && m.inputStatus.Pending > 0 && m.inputStatus.Blocked == "")
	}
	if m.inboxPolling {
		return false
	}
	i := m.inbox
	if r := m.inboxRecovery; r != nil {
		return i != nil && i.WriteError == "" && (!i.AutomaticChecked || i.AutomaticReady && !i.AutomaticBlocked) &&
			i.LatestSeq > i.inputThrough() && m.state.Turn != nil && (m.state.Turn.Status == "completed" || m.inboxContinuePending) &&
			m.inboxRecoveryBlock == "" && r.Attempts < 3 && !r.NextAt.IsZero() && !m.now().Before(r.NextAt)
	}
	return i != nil && i.WriteError == "" && (!i.AutomaticChecked || i.AutomaticReady && !i.AutomaticBlocked) && i.LatestSeq > i.inputThrough() &&
		(m.retry || m.state.LastOfferedInboxSeq == 0 || i.inputThrough() >= m.state.LastOfferedInboxSeq || i.inputThrough() > m.state.LastOfferedInboxThrough)
}

func (m *MemberAgent) pollInbox() {
	if m.Inputs != nil {
		if m.inboxPolling || m.now().Before(m.inboxNext) {
			return
		}
		// Finish admission against the last completed input inspection. Starting
		// another poll here would repeatedly withdraw a continuation whose
		// settlement check takes longer than the polling interval. The granted
		// turn still passes CheckContinuation before it can start.
		if !m.active && (m.request != nil || m.rotationRequest) && m.pendingContinuation() != nil {
			return
		}
		m.inboxPolling = true
		m.inboxNext = m.now().Add(250 * time.Millisecond)
		_, err := actorx.StartTask(m.owner, m.Inputs, func(v unifiedInputStatus, err error) bool {
			m.inboxPolling = false
			if err != nil {
				m.inputStatus = nil
				m.lastError = err.Error()
			} else {
				changed := m.inputStatus == nil || m.inputStatus.Progress != v.Progress
				m.inputStatus = &v
				if changed && m.due.IsZero() {
					m.due = m.now().Add(m.MergeWindow)
				}
			}
			m.schedule()
			return true
		}, nil)
		if err != nil {
			m.inboxPolling = false
			m.lastError = err.Error()
		}
		return
	}

	if m.Inbox == nil || m.inboxPolling || m.now().Before(m.inboxNext) {
		return
	}
	m.inboxPolling = true
	m.inboxNext = m.now().Add(250 * time.Millisecond)
	_, err := actorx.StartTask(m.owner, m.Inbox, func(status InboxStatus, err error) bool {
		defer m.observeStatus()
		m.inboxPolling = false
		if err == nil {
			changed := m.inbox == nil || m.inbox.LatestSeq != status.LatestSeq || m.inbox.ConsumedThrough != status.ConsumedThrough || m.inbox.ExpiredThrough != status.ExpiredThrough || m.inbox.SkippedThrough != status.SkippedThrough || m.inbox.AutomaticReady != status.AutomaticReady || m.inbox.AutomaticBlocked != status.AutomaticBlocked
			m.inbox = &status
			m.reconcileInboxRecovery(status)
			if changed && m.due.IsZero() {
				m.due = m.now().Add(m.MergeWindow)
			}
		} else {
			m.inbox = nil
			m.lastError = "inbox reconciliation: " + err.Error()
		}
		m.schedule()
		return true
	}, nil)
	if err != nil {
		m.inboxPolling = false
		m.lastError = err.Error()
	}
}

// A failed release admission retains responsibility and blocks another request.
func (m *MemberAgent) flushRelease() bool {
	for grant := range m.releasing {
		if err := m.scheduler.Send(m.owner, agents.ReleaseTurn{TurnGranted: grant}); err != nil {
			m.lastError = "execution slot release pending: " + err.Error()
			return false
		}
		delete(m.releasing, grant)
	}
	return true
}

func (m *MemberAgent) queueRelease(grant agents.TurnGranted) {
	if m.releasing == nil {
		m.releasing = make(map[agents.TurnGranted]struct{})
	}
	m.releasing[grant] = struct{}{}
	m.flushRelease()
}

func (m *MemberAgent) releaseTurn() {
	if m.request != nil {
		grant := agents.TurnGranted{MemberIdentity: m.request.MemberIdentity, ID: m.request.ID}
		if m.checked != nil && m.checked.request == m.request {
			m.checked = nil
		}
		m.request = nil
		m.queueRelease(grant)
	}
}

func (m *MemberAgent) withdrawTurn() {
	if m.request != nil && !m.active {
		_ = m.scheduler.Send(m.owner, agents.CancelTurnRequest{TurnGranted: agents.TurnGranted{MemberIdentity: m.request.MemberIdentity, ID: m.request.ID}})
		// No execution was admitted, so we can also acknowledge a grant that
		// may already be in transit. Its eventual delivery is harmless.
		m.releaseTurn()
	}
}

func (m *MemberAgent) schedule() {
	if m.reclaiming {
		return
	}
	defer m.observeStatus()
	if m.userStop != nil && m.userStop.WorkID != "" && m.userStop.Outcome == "" {
		m.withdrawTurn()
		if err := m.completeIdleContinuationStop(m.owner); err != nil {
			m.lastError = "waiting for work stop settlement: " + err.Error()
			return
		}
		if strings.HasPrefix(m.lastError, "waiting for work stop settlement: ") {
			m.lastError = ""
		}
	}
	if m.userStop != nil && !m.userStop.Published {
		ctx, cancel := context.WithTimeout(m.owner, time.Second)
		err := m.publishUserStop(ctx)
		cancel()
		if err != nil {
			m.lastError = "stop event publication pending: " + err.Error()
			return
		}
		if strings.HasPrefix(m.lastError, "stop event publication pending: ") {
			m.lastError = ""
		}
	}
	if !m.flushRelease() {
		return
	}
	if m.rotation != nil && (m.rotation.Status == "waiting" || m.rotation.Status == "closing") {
		m.withdrawTurn()
		m.rotate()
		return
	}
	if m.ModelGate != "" {
		m.withdrawTurn()
		return
	}
	if m.CapabilityReady != nil && !m.CapabilityReady() {
		m.withdrawTurn()
		return
	}
	if v := m.pendingContinuation(); v != nil && !m.active && !m.continuationEligible(v) {
		m.withdrawTurn()
		return
	}
	if r := m.sessionRecovery; r != nil && m.enabled {
		if r.Blocked || m.now().Before(r.NextAt) && (m.RecoveryPending || r.Stage != "backend") {
			m.withdrawTurn()
			return
		}
		if r.Stage == "rotation" && m.recoveryArmed && !m.active && !m.fault &&
			(m.ExecutionFrozen == nil || !m.ExecutionFrozen.Load()) {
			m.withdrawTurn()
			m.requestSessionChange(m.RequestRecovery, true)
			return
		}
	}
	if m.recoveryArmed && m.canRecoverSession() {
		m.withdrawTurn()
		m.requestSessionChange(m.RequestRecovery, true)
		return
	}
	if !m.automaticRotation() && !m.active && m.turnsUsed >= m.turnLimit {
		m.paused, m.retry = true, false
	}
	if !m.ready() {
		if !m.active && !m.checking {
			m.withdrawTurn()
		}
		return
	}
	if m.automaticRotation() && m.needsRotation() {
		m.withdrawTurn()
		m.requestRotation()
		return
	}
	if m.rotationRequest {
		return
	}
	// Maintenance observes the release without holding a scheduler slot or
	// repeatedly polling the Room. All ordinary admission checks still apply.
	if m.capacityWait != nil {
		select {
		case <-m.capacityWait.released:
			m.capacityWait = nil
		default:
			m.capacityWait.requestIdle(m.now())
			return
		}
	}
	if m.checked != nil {
		_ = m.target.Send(m.owner, startGrantedTurn{m.checked.request.ID})
		return
	}
	if m.scheduler.IsZero() || m.checking {
		return
	}
	if m.request == nil {
		m.requestNumber++
		m.request = &agents.RequestTurn{MemberIdentity: m.Options.MemberIdentity, ID: m.requestNumber, Target: m.target}
	}
	if err := m.scheduler.Send(m.owner, *m.request); err != nil {
		m.lastError = "execution slot request pending: " + err.Error()
	}
}

func (m *MemberAgent) Granted(_ actorx.Context, msg agents.TurnGranted) error {
	defer m.observeStatus()
	if msg.MemberIdentity != m.Options.MemberIdentity {
		return ErrIdentity
	}
	if m.request == nil || m.request.ID != msg.ID {
		// Exact numbers protect a later holder against a delayed grant.
		m.queueRelease(msg)
		return nil
	}
	if m.active || m.checking || m.checked != nil {
		return nil
	}
	if !m.ready() || m.needsRotation() {
		m.withdrawTurn()
		m.schedule()
		return nil
	}
	request, room, id := m.request, m.Room, m.Options.MemberIdentity
	checkRecovery := m.CheckContinuation
	recovering := m.pendingContinuation() != nil || m.Inputs != nil && m.inputStatus != nil && m.inputStatus.Recovery != nil
	_, err := actorx.StartTask(m.owner, func(ctx context.Context) (MemberList, error) {
		list, err := room.Call[MemberList](ctx, ListMembers{id.RoomIdentity})
		if err == nil && recovering && checkRecovery != nil {
			err = checkRecovery(ctx)
		}
		return list, err
	}, func(list MemberList, err error) bool {
		defer m.observeStatus()
		m.checking = false
		if m.request != request {
			m.schedule()
			return true
		}
		m.checked = &checkedTurn{request: request, list: list, err: err, recovering: recovering}
		m.schedule()
		return true
	}, nil)
	if err != nil {
		m.lastError = err.Error()
		m.releaseTurn()
		return nil
	}
	m.checking = true
	return nil
}

type startGrantedTurn struct{ ID uint64 }

type checkedTurn struct {
	recovering bool
	request    *agents.RequestTurn
	list       MemberList
	err        error
}

func (m *MemberAgent) StartGranted(_ actorx.Context, msg startGrantedTurn) error {
	defer m.observeStatus()
	checked := m.checked
	if checked == nil || checked.request.ID != msg.ID {
		return nil
	}
	m.checked = nil
	if m.request != checked.request {
		m.schedule()
		return nil
	}
	list, err, id := checked.list, checked.err, m.Options.MemberIdentity
	var member *MemberInfo
	if err == nil {
		for i := range list.Members {
			if list.Members[i].AgentID == id.AgentID && list.Members[i].MembershipID == id.MembershipID {
				member = &list.Members[i]
				break
			}
		}
		if member == nil {
			err = ErrIdentity
		}
	}
	if err != nil {
		m.lastError = err.Error()
		if errors.Is(err, ErrIdentity) {
			m.paused = true
		}
		if checked.recovering {
			// A failed safety check grants no execution. Keep the error visible
			// and retry admission with backoff, rather than rescan on every tick.
			m.due = m.now().Add(workContinuationDelay(0))
		}
		m.releaseTurn()
		return nil
	}
	input := UnreadChanged{MemberIdentity: id, Revision: list.Revision, LatestSeq: list.LatestSeq,
		NewestUnreadSeq: member.NewestUnreadSeq, UnreadCount: member.UnreadCount}
	if m.latest == nil || input.Revision >= m.latest.Revision {
		m.latest = &input
	}
	if !m.ready() || m.needsRotation() {
		m.withdrawTurn()
		m.schedule()
		return nil
	}
	if m.latest.Revision > input.Revision {
		// A newer notification arrived while querying. Requeue rather than
		// offer an older snapshot or reserve this turn indefinitely.
		m.releaseTurn()
		m.schedule()
		return nil
	}
	if m.inboxReady() && m.Inputs == nil {
		i := m.inbox
		through := i.inputThrough()
		end := min(i.LatestSeq, through+inboxBatchSize)
		if i.Batch != nil && i.Batch.SnapshotSeq > through {
			end = i.Batch.SnapshotSeq
		}
		if m.inboxRecovery != nil && m.inboxRecovery.SnapshotSeq > through {
			end = m.inboxRecovery.SnapshotSeq
		}
		input.Inbox = &InboxInput{Through: through, SnapshotSeq: end}
	}
	m.startTurn(input, list.LatestSeq, member.ReadThrough)
	return nil
}

func (m *MemberAgent) startTurn(input UnreadChanged, snapshotSeq, readThrough uint64) {
	if m.automaticRotation() {
		generation, err := m.Backend.(rotatingBackend).sessionGeneration(m.Options)
		if err != nil || generation != m.sessionGeneration || m.needsRotation() {
			m.withdrawTurn()
			if err != nil || (m.sessionGeneration != "" && generation != m.sessionGeneration) {
				m.BackendBlocked = "Session generation changed before admission"
			}
			m.schedule()
			return
		}
	}
	if m.turnsUsed == ^uint64(0) {
		m.fault = true
		m.lastError = "cumulative turn count overflow"
		m.releaseTurn()
		return
	}
	// A device slot belongs to this attempt, including on a reused Session.
	var releaseDevice func()
	if gate, ok := m.Backend.(interface {
		reserveTurn(MemberIdentity) (func(), error)
	}); ok {
		var err error
		releaseDevice, err = gate.reserveTurn(m.Options.MemberIdentity)
		if err != nil {
			m.lastError = err.Error()
			m.due = m.now().Add(time.Second << min(m.deviceWait, 4))
			if m.deviceWait < 4 {
				m.deviceWait++
			}
			m.releaseTurn()
			return
		}
		if m.deviceWait > 0 {
			m.lastError = ""
			m.deviceWait = 0
		}
	}
	admitted := false
	defer func() {
		if !admitted && releaseDevice != nil {
			releaseDevice()
		}
	}()
	admission, limited := m.Backend.(sessionAdmission)
	var release func()
	if m.session == nil && limited {
		var err error
		release, err = admission.reserveSession()
		if err != nil {
			m.releaseTurn()
			var capacity *sessionCapacityError
			if errors.As(err, &capacity) {
				m.capacityWait = capacity
				if m.capacitySince.IsZero() {
					m.capacitySince = m.now()
				}
				id := m.Options.MemberIdentity
				slog.InfoContext(m.owner, "waiting for Session capacity", "scope", capacity.scope, "used", capacity.used, "limit", capacity.limit, "room", id.RoomID, "member", id.AgentID)
			} else {
				m.paused, m.lastError = true, err.Error()
			}
			return
		}
	}
	if !m.capacitySince.IsZero() {
		slog.InfoContext(m.owner, "Session capacity acquired", "room", m.Options.RoomID, "member", m.Options.AgentID, "wait", m.now().Sub(m.capacitySince))
		m.capacitySince = time.Time{}
	}
	// Reserve budget before execution. A crash or failed task admission may
	// conservatively consume one attempt, but can never renew the allowance.
	if input.Inbox != nil && m.inboxRecovery != nil {
		m.inboxRecovery.Attempts++
		m.inboxRecovery.NextAt = time.Time{}
		input.Inbox.Recovery = true
		m.inboxContinuePending = false
	}
	if err := m.persistScheduling(m.enabled, m.turnsUsed+1); err != nil {
		if release != nil {
			release()
		}
		m.releaseTurn()
		return
	}
	opts, backend, store := m.Options, m.Backend, m.Store
	unified := m.Inputs != nil
	claimRecovery := m.ClaimInputRecovery
	recoverInput := m.inputStatus != nil && m.inputStatus.Recovery != nil && m.pendingContinuation() == nil
	continuation := m.pendingContinuation()
	generation := m.currentGeneration
	inputWork := unified && generation != "" && (continuation != nil || m.roomReady() || m.inboxReady())
	resumingIdle := m.reclaimed
	work := &memberTurn{session: m.session, state: m.state}
	// Capture immutable inputs before transferring the Session to the task.
	cancel, err := actorx.StartTask(m.owner, func(ctx context.Context) (_ struct{}, runErr error) {
		if releaseDevice != nil {
			defer releaseDevice()
		}
		// Preparation, cancellation and checkpoint failures can all precede Open.
		defer func() {
			if release != nil {
				release()
			}
		}()
		work.state.TurnNumber++
		work.state.LastOfferedUnreadSeq = input.NewestUnreadSeq
		work.state.Turn = &TurnRecord{StopIntent: stopIntentNone, Number: work.state.TurnNumber, Status: "running", StartReadThrough: readThrough,
			SnapshotSeq: snapshotSeq, OfferedUnreadSeq: input.NewestUnreadSeq}
		if input.Inbox != nil {
			work.state.LastOfferedInboxSeq, work.state.LastOfferedInboxThrough = input.Inbox.SnapshotSeq, input.Inbox.Through
			work.state.Turn.InboxStart, work.state.Turn.InboxSnapshotSeq = input.Inbox.Through, input.Inbox.SnapshotSeq
		}
		if unified {
			work.state.InputStateRef = "input-state.json"
			work.state.LastOfferedInboxSeq = 0
			work.state.LastOfferedInboxThrough = 0
		}
		if inputWork {
			preparer, ok := store.(continuationSchedulingStore)
			if !ok {
				return struct{}{}, ErrIdentity
			}
			w, err := preparer.prepareInputWork(ctx, opts.MemberIdentity, inputstream.Execution{Generation: generation, Turn: work.state.TurnNumber}, continuation)
			if err != nil {
				return struct{}{}, fmt.Errorf("prepare input work: %w", err)
			}
			work.state.Turn.WorkID, work.state.Turn.WorkGeneration = w.WorkID, generation
		}
		if unified && recoverInput && claimRecovery != nil {
			if err := claimRecovery(ctx); err != nil {
				return struct{}{}, err
			}
		}
		if err := store.SaveAgent(work.state); err != nil {
			return struct{}{}, fmt.Errorf("running checkpoint: %w", err)
		}
		work.started = true
		var binding turnExecution
		if m.ExecutionBinding != nil {
			binding, _ = m.ExecutionBinding(work.state.TurnNumber)
		}
		// Terminal checkpoint runs on failure and cancellation too. It does not
		// make external tool effects transactional or safe to replay.
		defer func() {
			store.finishMCPTurn(opts.MemberIdentity, work.state.TurnNumber)
			// A Calendar turn may have acquired its input association during a
			// formal read. Join admitted reads before adopting that checkpoint.
			if unified && work.state.Turn.WorkID == "" {
				if loader, ok := store.(interface {
					LoadAgent(MemberIdentity) (AgentSnapshot, error)
				}); ok {
					saved, err := loader.LoadAgent(opts.MemberIdentity)
					runErr = errors.Join(runErr, err)
					if err == nil && saved.Turn != nil && saved.Turn.Number == work.state.TurnNumber {
						work.state.Turn.WorkID, work.state.Turn.WorkGeneration = saved.Turn.WorkID, saved.Turn.WorkGeneration
					}
				}
			}
			if v := recover(); v != nil {
				runErr = fmt.Errorf("backend panic: %v", v)
				// A backend panic may abandon activity; join cleanup before
				// returning the Room slot, and forbid Session reuse.
				runErr = errors.Join(runErr, errBackendDisabled)
			}
			if errors.Is(runErr, errBackendDisabled) {
				reason := "waiting for backend cleanup: " + runErr.Error()
				work.cleanupReason.Store(&reason)
				runErr = errors.Join(runErr, work.session.close())
			}
			work.state.Turn.Status = "completed"
			if runErr != nil {
				work.state.Turn.Status = "failed"
				if errors.Is(runErr, errMemberDeviceRevoked) || errors.Is(runErr, errRemoteIsolated) {
					work.state.Turn.Status = "interrupted"
				}
				work.state.Turn.Error = runErr.Error()
			}
			if ctx.Err() != nil {
				work.state.Turn.Status = "interrupted"
				work.state.Turn.Error = ctx.Err().Error()
				runErr = errors.Join(runErr, ctx.Err())
				if work.state.Turn.WorkID != "" {
					work.state.Turn.Error = runErr.Error()
				}
			}
			if work.state.Turn.WorkID != "" {
				work.state.Turn.EndKind = workTurnEndKind(backend, runErr)
				if ctx.Err() != nil && backendTurnCancellation(backend, runErr) {
					work.state.Turn.EndKind = "cancelled"
				}
			}
			if work.userStopped.Load() {
				work.state.Turn.StopIntent = stopIntentUser
			}
			err := store.SaveAgent(work.state)
			work.ended = err == nil
			runErr = errors.Join(runErr, err)
			if err == nil && m.ObserveTurnFinished != nil {
				m.ObserveTurnFinished(opts.MemberIdentity, binding, *work.state.Turn, runErr)
			}
		}()
		if work.session == nil {
			var session Session
			openedAt := time.Now()
			var err error
			if release != nil {
				reserved := release
				release = nil
				session, err = admission.openReservedSession(ctx, opts, reserved)
			} else {
				session, err = backend.OpenSession(ctx, opts)
			}
			if resumingIdle {
				slog.InfoContext(ctx, "reclaimed Session resume", "room", opts.RoomID, "member", opts.AgentID, "success", err == nil && session != nil, "elapsed", time.Since(openedAt))
			}
			if session != nil {
				work.session = &ownedSession{Session: session}
			}
			if err != nil {
				reason := "waiting for failed Session open cleanup: " + err.Error()
				work.cleanupReason.Store(&reason)
				closeErr := work.session.close()
				work.session = nil
				work.openSettled = backendCleanupSettled(closeErr) && settledSessionOpenFailure(backend, opts, errors.Join(err, closeErr))
				return struct{}{}, errors.Join(err, closeErr)
			}
			if work.session == nil {
				return struct{}{}, fmt.Errorf("backend returned no Session")
			}
		}
		if m.ExecutionBinding != nil {
			binding, _ = m.ExecutionBinding(work.state.TurnNumber)
		}
		if continuation != nil {
			if err := store.(continuationSchedulingStore).reserveInputWork(ctx, opts.MemberIdentity, workExecution(work.state.Turn), work.state.Turn.WorkID); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, work.session.Run(ctx, input)
	}, func(_ struct{}, err error) bool {
		defer m.observeStatus()
		m.active, m.cancel = false, nil
		m.work = nil
		if work.wake != nil {
			defer signalDispatch(work.wake)
		}
		m.session = work.session
		resumeFailed := m.reclaimed && work.started && work.session == nil && err != nil
		if m.reclaimed && work.session != nil {
			m.reclaimed = false
			if e := m.persistScheduling(m.enabled, m.turnsUsed); e != nil {
				work.ended = false
				err = errors.Join(err, e)
			}
		}
		m.state = work.state
		if work.userStopped.Load() && m.state.Turn != nil && m.state.Turn.StopIntent != stopIntentUser {
			m.state.Turn.StopIntent = stopIntentUser
			checkpointErr := m.Store.SaveAgent(m.state)
			work.ended = work.ended && checkpointErr == nil
			err = errors.Join(err, checkpointErr)
		}
		m.fault = !work.started || !work.ended || errors.Is(err, ErrCommitUnknown)
		m.lastError = ""
		if err != nil && !(work.stopRequested && backendTurnCancellation(backend, err)) {
			m.lastError = err.Error()
			if errors.Is(err, errBackendPaused) {
				m.paused, m.retry = true, false
			}
			if errors.Is(err, errBackendDisabled) {
				m.BackendBlocked = m.lastError
			}
			if resumeFailed {
				m.paused = true
				m.BackendBlocked = m.lastError
			} else if m.healthyContinuation(work) {
				m.paused = !m.enabled
				m.lastError = ""
				m.RecoveryPending, m.recoveryArmed = false, false
				m.sessionRecovery = nil
				m.rotationNext = time.Time{}
				_ = m.persistScheduling(m.enabled, m.turnsUsed)
			} else {
				m.backendRecoveryResult(err, work.session != nil || work.openSettled, work.stopRequested || work.userStopped.Load())
			}
		} else {
			m.RecoveryPending, m.recoveryArmed = false, false
			if m.recoveryAttempted || m.sessionRecovery != nil {
				m.recoveryAttempted = false
				m.sessionRecovery = nil
				m.rotationNext = time.Time{}
				_ = m.persistScheduling(m.enabled, m.turnsUsed)
			}
		}
		if work.userStopped.Load() && m.userStop != nil && m.userStop.ExecutionID == m.turnsUsed {
			m.finishUserStop(!m.fault && (err == nil || backendTurnCancellation(backend, err)))
		}
		m.releaseTurn()
		m.inboxNext = time.Time{} // Observe formal consumption before reoffering.
		m.pollInbox()
		m.schedule()
		return true
	}, func(struct{}) {
		if err := work.session.close(); err != nil {
			fmt.Fprintln(os.Stderr, "discarded Session cleanup failed:", err)
		}
	})
	if err != nil {
		if release != nil {
			release()
		}
		m.lastError = err.Error() // Pending state is retained for maintenance.
		_ = m.persistScheduling(m.enabled, m.turnsUsed)
		m.releaseTurn()
		return
	}
	admitted = true
	if continuation != nil && pendingInputDelivery(m.lastError) {
		m.lastError = ""
	}
	m.withdrawIdle()
	m.idleRetry = time.Time{}
	m.session = nil
	m.ResumeContinuation = false
	m.work = work
	// Count admitted attempts, including failed or canceled turns. Failed task
	// admission consumes nothing, and run/retry never renews the allowance.
	m.turnsUsed++
	m.active, m.cancel, m.retry = true, cancel, false
	m.due = time.Time{}
}

func (m *MemberAgent) Stopped(_ actorx.Context, _ actorx.Stopped) error {
	m.cancelCapacityWait()
	m.withdrawIdle()
	defer m.releaseTurn()
	defer m.rotationLease.close()
	if m.rotationWork != nil {
		return m.rotationWork.session.close()
	}
	if m.work != nil {
		// Wait joins the discarded task before Stopped. Preserve its cleanup
		// error in Exit as well as diagnostics, so assembly cannot hide it.
		return m.work.session.close()
	}
	return m.session.close()
}
