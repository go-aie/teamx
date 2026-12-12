package room

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type collaborationDispatcher struct {
	scopeError string
	// Ordinary browser reads use this observation. Explicit refresh joins the
	// maintenance owner's in-flight source read rather than starting another poll.
	observation taskapi.Observation
	scopeRead   *collaborationScopeRead
	readyAt     time.Time
	decisions   []collaboration.DispatchDecision
	iteration   sync.Mutex
	cancel      context.CancelFunc
	done        chan struct{}
	wake        chan struct{}
	Error       string    `json:"error,omitempty"`
	ObservedAt  time.Time `json:"observed_at,omitempty"`
	codeAfter   string    // round-robin cursor; never durable business state
}

type collaborationScopeRead struct {
	cancel      context.CancelFunc
	done        chan struct{}
	observation taskapi.Observation
	err         error
}

func (m *roomManager) observeCollaborationScope(ctx context.Context, id RoomIdentity, binding *collaborationTaskBinding, loop *collaborationDispatcher) (taskapi.Observation, error) {
	m.mu.Lock()
	if pending := loop.scopeRead; pending != nil {
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return taskapi.Observation{}, ctx.Err()
		case <-pending.done:
			return pending.observation, pending.err
		}
	}
	entry, entryErr := m.workspaceRoom(id)
	if entryErr != nil || entry.Status != "ready" || m.closing {
		m.mu.Unlock()
		return taskapi.Observation{}, ErrBusy
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pending := &collaborationScopeRead{done: make(chan struct{}), cancel: cancel}
	loop.scopeRead = pending
	m.mu.Unlock()
	pending.observation, pending.err = binding.ReadScope(ctx, taskapi.Scope{Root: binding.definition.Root, Limit: collaboration.MaxTasks})
	m.mu.Lock()
	if pending.err != nil {
		loop.scopeError = "scope_observation_failed"
	} else {
		loop.scopeError = ""
		loop.observation = pending.observation
		loop.readyAt = time.Time{}
		loop.decisions = nil
	}
	loop.scopeRead = nil
	close(pending.done)
	m.markCollaborationViewsChanged(id)
	m.mu.Unlock()
	return pending.observation, pending.err
}

// One bounded, non-overlapping dispatch loop per explicitly enabled Room.
// The manager joins it at shutdown; model turns never own its lifetime.
func (m *roomManager) startCollaborationDispatchLocked(id RoomIdentity) {
	if m.closing {
		return
	}
	if m.collaborationDispatchers == nil {
		m.collaborationDispatchers = map[RoomIdentity]*collaborationDispatcher{}
	}
	if d := m.collaborationDispatchers[id]; d != nil {
		select {
		case d.wake <- struct{}{}:
		default:
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &collaborationDispatcher{cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1)}
	m.collaborationDispatchers[id] = d
	go func() {
		defer close(d.done)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			use, stop := context.WithTimeout(ctx, 45*time.Second)
			err := m.dispatchCollaboration(use, id)
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(id)
			notifyErr := m.notifyCollaborationLeadToolLocked(use, id)
			m.mu.Unlock()
			if err == nil {
				err = notifyErr
			}
			if svc != nil && svc.collaborationLead != (MemberIdentity{}) {
				if answerErr := svc.syncCollaborationAnswers(use, svc.collaborationLead, svc.collaborationLead); err == nil {
					err = answerErr
				}
			}
			if noticeErr := m.syncCollaborationOperations(use, id); err == nil {
				err = noticeErr
			}
			stop()
			m.mu.Lock()
			d.ObservedAt = time.Now().UTC()
			d.Error = ""
			if err != nil {
				d.Error = err.Error()
			}
			m.markCollaborationViewsChanged(id)
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-d.wake:
			}
		}
	}()
}

func (m *roomManager) dispatchCollaboration(ctx context.Context, id RoomIdentity) error {
	m.mu.Lock()
	loop := m.collaborationDispatchers[id]
	m.mu.Unlock()
	if loop != nil {
		if !loop.iteration.TryLock() {
			return ErrBusy
		}
		defer loop.iteration.Unlock()
	}
	m.mu.Lock()
	if m.closing || m.roomBusyLocked(id) {
		m.mu.Unlock()
		return ErrBusy
	}
	control, err := m.loadCollaborationControl(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if control.Ended {
		m.mu.Unlock()
		return nil
	}
	j, err := m.loadCollaborationJournal(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if j.Pending != nil {
		p := *j.Pending
		req := collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: Caller{Author: Author{Kind: "human", ID: control.Initiator}}, RoomIdentity: id, OperationID: p.OperationID, ExpectedRevision: j.Revision}
		if req.Caller.ID == "" {
			m.mu.Unlock()
			return ErrBusy
		}
		if p.Action == "retire" {
			req.AssignmentID = p.AssignmentID
		} else {
			for _, a := range j.Assignments {
				if a.ID == p.AssignmentID {
					req.Task, req.Preset = a.Task, a.Preset
				}
			}
		}
		m.mu.Unlock()
		_, err = m.changeCollaborationMember(req, p.Action)
		if err == nil {
			m.mu.Lock()
			m.startCollaborationDispatchLocked(id)
			m.mu.Unlock()
		}
		return err
	}
	entry, err := m.workspaceRoom(id)
	var c managedRoomConfig
	if err == nil {
		c, err = m.readWorkspaceRoomConfig(entry)
	}
	if err != nil {
		m.mu.Unlock()
		return err
	}
	definition := c.Collaboration.Definition
	if !m.collaborationProviderAvailable(definition.Root.Provider) {
		m.mu.Unlock()
		return hostToolUnavailable("managed_repository")
	}
	source, ok := m.platformCatalog.TaskSource(definition.Root.Provider)
	if !ok {
		m.mu.Unlock()
		return taskapi.ErrUnsupported
	}
	account, _, err := m.resolvePlatformAccountLocked(id, collaborationTaskAccess(definition).PlatformID, definition.Root.Provider)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	// Existing work closes before the new-dispatch gate, including when the
	// user has disabled new reservations. The owner rechecks durable controls
	// between steps and Runner repeats them before every actual write.
	advanceErr := m.advanceCollaborationCode(ctx, id, loop)
	// Retire only confirmed terminal responsibilities. Submitted, unknown,
	// waiting and cancelling work continues to occupy its original slot.
	runs := []collaboration.Execution{}
	for _, a := range j.Assignments {
		e, loadErr := m.loadCollaborationExecution(id, a.ID)
		if errors.Is(loadErr, os.ErrNotExist) {
			continue
		}
		if loadErr != nil {
			return loadErr
		}
		runs = append(runs, e)
		if control.DispatchEnabled && a.Phase != "archived" && e.CanArchive() {
			_, err = m.changeCollaborationMember(collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: Caller{Author: Author{Kind: "human", ID: control.Initiator}}, RoomIdentity: id, AssignmentID: a.ID, OperationID: collaborationDerivedID("auto-retire", e.StartID, a.ID), ExpectedRevision: j.Revision}, "retire")
			if err != nil {
				return err
			}
			m.mu.Lock()
			j, err = m.loadCollaborationJournal(id)
			m.mu.Unlock()
			if err != nil {
				return err
			}
		}
	}
	binding := &collaborationTaskBinding{m: m, definition: definition, account: account, source: source}
	var scope taskapi.Observation
	if loop != nil {
		scope, err = m.observeCollaborationScope(ctx, id, binding, loop)
	} else {
		scope, err = binding.ReadScope(ctx, taskapi.Scope{Root: definition.Root, Limit: collaboration.MaxTasks})
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(id)
	m.mu.Unlock()
	if svc != nil {
		for _, r := range svc.collaborationExecutions() {
			r.RefreshObservation(ctx, scope, err)
		}
	}
	if err != nil {
		return err
	}
	if !control.DispatchEnabled || control.DispatchPaused || control.Paused || control.Pending != "" {
		return advanceErr
	}
	ready, err := binding.Ready(ctx, taskapi.Scope{Root: definition.Root, Limit: collaboration.MaxTasks})
	if err != nil {
		return err
	}
	limit := definition.MaxParallelWorkers
	if control.MaxParallelWorkers != 0 {
		limit = control.MaxParallelWorkers
	}
	assignments := []collaboration.Assignment{}
	for _, a := range j.Assignments {
		assignments = append(assignments, a.Assignment)
	}
	candidates, decisions, err := collaboration.CandidatesExplained(definition, scope, ready, assignments, control.Stopped, limit)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if loop != nil {
		loop.readyAt, loop.decisions = ready.ObservedAt, decisions
	}
	m.mu.Unlock()
	recordDecision := func(ref taskapi.TaskRef, code string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if loop == nil {
			return
		}
		for i := range loop.decisions {
			if loop.decisions[i].Task == ref {
				loop.decisions[i].Code = code
				return
			}
		}
	}
	// A prepared member with no execution is an already reserved slot, not an
	// occupied native claim. Resume that original reservation in ready order.
	ordered := []taskapi.Task{}
	for _, task := range ready.Tasks {
		// A definitive rejection is not an uncertain write, but unchanged ready
		// facts must not manufacture another competing attempt every tick. A
		// bounded cooldown also permits recovery from repository-wide WIP limits.
		rejected := false
		for _, e := range runs {
			if e.Assignment.Task == task.Ref {
				rejected = e.Phase == "rejected" && !task.UpdatedAt.After(e.ObservedAt) && time.Since(e.UpdatedAt) < time.Minute
			}
		}
		if rejected {
			recordDecision(task.Ref, "rejection_cooldown")
			continue
		}
		include := false
		for _, candidate := range candidates {
			include = include || candidate.Ref == task.Ref
		}
		for _, a := range j.Assignments {
			if a.Task != task.Ref || a.Phase != "prepared" {
				continue
			}
			hasExecution := false
			for _, e := range runs {
				hasExecution = hasExecution || e.Assignment.ID == a.ID
			}
			stopped := false
			for _, stop := range control.Stopped {
				stopped = stopped || stop == task.Ref
			}
			if !hasExecution && !stopped && !task.Claimed {
				include = true
			}
		}
		if include {
			checked, e := collaboration.ScopeCheck(definition, task.Ref, scope)
			if e != nil {
				return e
			}
			ordered = append(ordered, checked)
		}
	}
	candidates = ordered

	var blocked error
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		deps, err := collaboration.DependencyVersions(definition, candidate, scope, runs)
		if err != nil {
			blocked = errors.Join(blocked, err)
			recordDecision(candidate.Ref, "dependency_version_missing")
			continue
		}
		available := true
		for _, v := range deps {
			if err = binding.VerifyVersion(ctx, v.Task, v.Commit); err != nil {
				blocked = errors.Join(blocked, err)
				available = false
				recordDecision(candidate.Ref, "dependency_version_unavailable")
				break
			}
		}
		if !available {
			continue
		}
		recordDecision(candidate.Ref, "eligible")
		// Every reservation repeats the current durable human-intent gate. A stale
		// ready response cannot clear a stop, a pause, or a newly lowered limit.
		m.mu.Lock()
		err = m.collaborationStartAllowed(id, candidate.Ref)
		j, loadErr := m.loadCollaborationJournal(id)
		m.mu.Unlock()
		if err != nil {
			return err
		}
		if loadErr != nil {
			return loadErr
		}
		var selected collaborationMemberRecord
		for _, a := range j.Assignments {
			if a.Task == candidate.Ref && a.Phase == "prepared" {
				selected = a
			}
		}
		caller := Caller{Author: Author{Kind: "human", ID: control.Initiator}}
		if selected.ID == "" {
			op, err := newOpaqueID()
			if err != nil {
				return err
			}
			_, err = m.changeCollaborationMember(collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: caller, RoomIdentity: id, OperationID: op, Task: candidate.Ref, Preset: control.Preset, ExpectedRevision: j.Revision}, "prepare")
			if err != nil {
				return err
			}
			m.mu.Lock()
			j, err = m.loadCollaborationJournal(id)
			m.mu.Unlock()
			if err != nil {
				return err
			}
			for _, a := range j.Assignments {
				if a.Task == candidate.Ref && a.Phase == "prepared" {
					selected = a
				}
			}
		}
		start := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: id, ServiceEpoch: m.epoch}, Caller: caller, AssignmentID: selected.ID, OperationID: collaborationDerivedID("auto-start", selected.PrepareID, selected.ID), ExpectedRevision: j.Revision, Dependencies: deps}
		_, err = m.startCollaborationExecution(start)
		if err != nil {
			// An explicit native conflict is terminal and may be retired next tick;
			// an unknown claim retains its exact assignment and must be reconciled.
			if errors.Is(err, taskapi.ErrConflict) {
				continue
			}
			return err
		}
	}
	return errors.Join(advanceErr, blocked)
}

func collaborationCodeStepBudget(e collaboration.Execution) time.Duration {
	// Publication, handoff and result verification need several sequential
	// platform reads around one write. Keep the Room's 20s cap and rotation.
	if e.HasActiveDeliverySubmission() || e.Phase == "delivery_ready" && e.Delivery != nil {
		return 15 * time.Second
	}
	if len(e.CodeMerges) > 0 && e.CodeMerges[len(e.CodeMerges)-1].State == codeapi.MergeApplied {
		return 10 * time.Second
	}
	return 5 * time.Second
}

// Keep time for source observation and independent new work in the 45s Room
// iteration. A slow Runner cannot consume every tick ahead of the same peers.
func (m *roomManager) advanceCollaborationCode(ctx context.Context, id RoomIdentity, loop *collaborationDispatcher) error {
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(id)
	m.mu.Unlock()
	if svc == nil {
		return nil
	}
	runners := svc.collaborationExecutions()
	slices.SortFunc(runners, func(a, b *collaboration.Runner) int {
		return strings.Compare(a.AssignmentID(), b.AssignmentID())
	})
	start := 0
	if loop != nil {
		for i, r := range runners {
			if r.AssignmentID() <= loop.codeAfter {
				start = i + 1
			}
		}
	}
	use, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var result error
	for i := range runners {
		if use.Err() != nil {
			break
		}
		r := runners[(start+i)%len(runners)]
		before := r.Snapshot()
		m.mu.Lock()
		control, err := m.loadCollaborationControl(id)
		allowed := err == nil && !m.closing && !control.Paused && !control.Ended && control.Pending == "" && !slices.Contains(control.Stopped, before.Assignment.Task)
		m.mu.Unlock()
		if err != nil {
			return errors.Join(result, err)
		}
		if !allowed {
			continue
		}
		// Don't start a publication or Review with only the tail of this
		// iteration left. Keep the cursor on the last attempted Runner.
		if deadline, ok := use.Deadline(); ok && loop != nil && collaborationCodeStepBudget(before) == 15*time.Second && time.Until(deadline) < 10*time.Second {
			break
		}
		if loop != nil {
			loop.codeAfter = r.AssignmentID()
		}
		step, stop := context.WithTimeout(use, collaborationCodeStepBudget(before))
		err = r.AdvanceCode(step)
		stop()
		result = errors.Join(result, err)
		after := r.Snapshot()
		if err == nil && after.CodeAdvancedSince(before) {
			m.mu.Lock()
			m.wakeCollaborationDispatchLocked(id)
			m.mu.Unlock()
		}
	}
	return result
}

// Wake only an already retained owner. Save callbacks can run beneath Runner.mu
// and must never construct a dispatcher or acquire manager.mu themselves.
func (m *roomManager) wakeCollaborationDispatchLocked(id RoomIdentity) {
	if d := m.collaborationDispatchers[id]; d != nil {
		select {
		case d.wake <- struct{}{}:
		default:
		}
	}
}
