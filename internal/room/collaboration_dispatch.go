package room

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/codetiming"
)

// Only the original member and its outstanding calls are expected waits.
// Keep other busy errors (including session recovery) visible.
var errSubmissionWaiting = fmt.Errorf("%w: %w", collaboration.ErrSubmissionWaiting, ErrBusy)

type dispatchWakeKey struct{}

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
	mergeAfter  string    // read-only observations rotate separately, including while paused
	slowMerges  map[string]bool
	// Only the iteration owner can defer its own final wake. External signals
	// and the fallback ticker are never drained by scope observation.
	completionWake bool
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
		signalDispatch(d.wake)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &collaborationDispatcher{cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1)}
	m.collaborationDispatchers[id] = d
	go func() {
		defer close(d.done)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		wake := "start"
		for {
			use, stop := context.WithTimeout(ctx, 45*time.Second)
			if codetiming.Enabled() {
				use = context.WithValue(use, dispatchWakeKey{}, wake)
				slog.InfoContext(use, "collaboration wake", "room", id.RoomInstance, "wake_ms", time.Now().UnixMilli(), "source", wake)
			}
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
				wake = "ticker"
				select {
				case <-d.wake:
					wake = "signal"
				default:
				}
			case <-d.wake:
				wake = "signal"
				// A tick already due is covered by the same full iteration.
				select {
				case <-ticker.C:
				default:
				}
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
	if loop != nil && loop.completionWake {
		defer func() {
			if loop.completionWake {
				loop.completionWake = false
				signalDispatch(loop.wake)
			}
		}()
	}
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
	startedRead := time.Now()
	if loop != nil {
		scope, err = m.observeCollaborationScope(ctx, id, binding, loop)
	} else {
		scope, err = binding.ReadScope(ctx, taskapi.Scope{Root: definition.Root, Limit: collaboration.MaxTasks})
	}
	if codetiming.Enabled() {
		slog.InfoContext(ctx, "collaboration scope", "error_class", dispatchErrorClass(err), "room", id.RoomInstance, "start_ms", startedRead.UnixMilli(), "elapsed", time.Since(startedRead), "failed", err != nil)
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(id)
	m.mu.Unlock()
	if svc != nil {
		for _, r := range svc.collaborationExecutions() {
			r.RefreshObservation(ctx, scope, err)
			if err != nil && codetiming.Enabled() {
				e := r.Snapshot()
				operation, owner, action, retry := r.CodeTiming(e, e)
				slog.InfoContext(ctx, "collaboration scope_result", "room", id.RoomInstance, "start_ms", startedRead.UnixMilli(),
					"assignment", e.Assignment.ID, "revision", e.Revision, "control_revision", e.ControlRevision,
					"operation_id", timingOperation(operation, e.Assignment.ID), "after_phase", e.Phase,
					"next_owner", owner, "next_action", action, "retry_ms", retry)
			}
		}
	}
	if err != nil {
		return err
	}
	// The last settled runner has no more facts to maintain. Only a complete
	// post-write observation can consume its wake, never a failed or older
	// in-flight read. With reservations enabled keep the normal dispatch pass.
	if loop != nil && loop.completionWake && !control.DispatchEnabled && ctx.Err() == nil &&
		!scope.ObservedAt.Before(startedRead) && definition.CompleteScope(scope) {
		m.mu.Lock()
		current, check := m.loadCollaborationControl(id)
		m.mu.Unlock()
		if check == nil && current.Revision == control.Revision {
			loop.completionWake = false
		}
	}
	if !control.DispatchEnabled || control.DispatchPaused || control.Paused || control.Pending != "" {
		return advanceErr
	}
	limit := definition.MaxParallelWorkers
	if control.MaxParallelWorkers != 0 {
		limit = control.MaxParallelWorkers
	}
	assignments := []collaboration.Assignment{}
	for _, a := range j.Assignments {
		assignments = append(assignments, a.Assignment)
	}
	if limit < 1 || limit > collaboration.MaxParallelWorkers {
		return taskapi.ErrUnavailable
	}
	needed, err := collaboration.NeedsReady(definition, scope, assignments, runs)
	if err != nil {
		return err
	}
	if !needed {
		// The new scope cleared the previous ready timestamp and decisions.
		// Never report a native observation that did not take place.
		if codetiming.Enabled() {
			slog.InfoContext(ctx, "collaboration ready_skipped")
		}
		return advanceErr
	}
	startedRead = time.Now()
	ready, err := binding.Ready(ctx, taskapi.Scope{Root: definition.Root, Limit: collaboration.MaxTasks})
	if codetiming.Enabled() {
		slog.InfoContext(ctx, "collaboration ready", "elapsed", time.Since(startedRead), "failed", err != nil)
	}
	if err != nil {
		return err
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
				// A source failure before Begin has no observation to compare.
				// A failed acquisition settled by inspection also needs a
				// cooldown before a new reservation under fresh ready facts.
				rejected = time.Since(e.UpdatedAt) < time.Minute && (e.Phase == "released" && e.AcquireFailure != nil ||
					e.Phase == "rejected" && (e.ObservedAt.IsZero() || !task.UpdatedAt.After(e.ObservedAt)))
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
	var starts []collaborationExecutionRequest
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// The retirement pass predates this scope read and skips reservations
		// without an execution. Recheck the latest responsibility before
		// reserving the final worker, including archived assignments.
		evidence := runs
		if definition.CodePolicy != nil && candidate.Ref == definition.Integration {
			evidence, err = m.readCodeExecutions(ctx, id)
			if err != nil {
				return err
			}
		}
		deps, err := collaboration.DependencyVersions(definition, candidate, scope, evidence)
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
		var loadErr error
		j, loadErr = m.loadCollaborationJournal(id)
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
			if errors.Is(err, errRemoteFull) {
				// Start the reservations already won in this batch. Later candidates
				// may also have existing bindings that require no new device slot.
				continue
			}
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
		start := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: id, ServiceEpoch: m.epoch}, Caller: caller, AssignmentID: selected.ID, OperationID: collaborationDerivedID("auto-start", selected.PrepareID, selected.ID), Dependencies: deps}
		starts = append(starts, start)
	}
	// Each member transaction advances the journal. Start against the final
	// roster, rechecking the revision and human intent under the Room lock.
	for i := range starts {
		starts[i].ExpectedRevision = j.Revision
	}
	for _, result := range m.startCollaborationExecutions(starts) {
		// Native rejections are retired next tick. Unknown claims retain
		// their original assignment for reconciliation.
		if result.err != nil && !errors.Is(result.err, taskapi.ErrConflict) {
			blocked = errors.Join(blocked, result.err)
		}
	}
	return errors.Join(advanceErr, blocked)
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
	admission := func(task taskapi.TaskRef) (collaborationControl, bool, error) {
		m.mu.Lock()
		control, err := m.loadCollaborationControl(id)
		allowed := err == nil && !m.closing && !control.Paused && !control.Ended && control.Pending == "" && !slices.Contains(control.Stopped, task)
		m.mu.Unlock()
		return control, allowed, err
	}
	advance := func(parent context.Context, r *collaboration.Runner, before collaboration.Execution, budget collaboration.CodeBudget, roomRevision uint64) error {
		for {
			step, stop := context.WithTimeout(parent, budget.Limit)
			if codetiming.Enabled() {
				wake, _ := step.Value(dispatchWakeKey{}).(string)
				if wake == "" {
					wake = "direct"
				}
				step = codetiming.Start(step, before.Assignment.ID, before.Revision, before.CodeStage(),
					"room", id.RoomInstance, "room_revision", roomRevision, "control_revision", before.ControlRevision, "wake", wake)
			}
			err := r.AdvanceCode(step)
			end := time.Now()
			waiting := err == errSubmissionWaiting
			if waiting {
				err = nil
			}
			stop()
			after := r.Snapshot()
			advanced := after.CodeAdvancedSince(before)
			if codetiming.Enabled() {
				operation, owner, action, retry := r.CodeTiming(before, after)
				codetiming.EndAt(step, end, err, "after_revision", after.Revision, "after_phase", after.Phase,
					"operation_id", timingOperation(operation, before.Assignment.ID),
					"advanced", advanced, "waiting_worker", waiting, "next_owner", owner, "next_action", action, "retry_ms", retry, "error_class", dispatchErrorClass(err))
			}
			if loop != nil && len(runners) == 1 && err == nil && !waiting && advanced && after.BusinessCompleted() && after.LocalSettled {
				loop.completionWake = true
			} else if !waiting && err == nil && (advanced || budget.NeedsLongerTurn(r, after)) {
				m.mu.Lock()
				m.wakeCollaborationDispatchLocked(id)
				m.mu.Unlock()
			}
			// Keep the wake above even if we can use the rest of this turn.
			// A second runner always gets the original rotation and pairing.
			if err != nil || waiting || !advanced || len(runners) != 1 || parent.Err() != nil || !r.CanContinueSubmission(before, after) {
				return err
			}
			budget = r.CodeStepBudget(after)
			if budget.Limit == 0 || !budget.Fits(parent) {
				return nil
			}
			control, allowed, err := admission(after.Assignment.Task)
			current := svc.collaborationExecutions()
			if err != nil || !allowed || control.Revision != roomRevision || len(current) != 1 || current[0] != r || !budget.Fits(parent) {
				return err
			}
			before = after
		}
	}
	var result error
	for i := 0; i < len(runners); i++ {
		if use.Err() != nil {
			break
		}
		r := runners[(start+i)%len(runners)]
		before := r.Snapshot()
		control, allowed, err := admission(before.Assignment.Task)
		if err != nil {
			return errors.Join(result, err)
		}
		if !allowed {
			continue
		}
		// A deferred long step goes first next turn. A short observation
		// can still leave enough time for another assignment's handoff.
		budget := r.CodeStepBudget(before)
		if budget.Limit == 0 {
			continue
		}
		if !budget.Fits(use) {
			if codetiming.Enabled() {
				deadline, _ := use.Deadline()
				slog.InfoContext(ctx, "collaboration deferred", "room", id.RoomInstance, "stage", before.CodeStage(), "control_revision", before.ControlRevision, "deferred_ms", time.Now().UnixMilli(), "assignment", before.Assignment.ID, "revision", before.Revision, "remaining", time.Until(deadline), "minimum", budget.Minimum)
			}
			break
		}
		if loop != nil {
			loop.codeAfter = r.AssignmentID()
		}
		// The Room owner joins both steps before moving the cursor again.
		// No target merge, retry or existing PR update participates in a pair.
		if i+1 < len(runners) && control.MaxParallelWorkers != 1 && before.InitialCodeSubmission() {
			peer := runners[(start+i+1)%len(runners)]
			other := peer.Snapshot()
			next := peer.CodeStepBudget(other)
			if independentSubmissions(before, other) && !slices.Contains(control.Stopped, other.Assignment.Task) &&
				next.Limit > 0 && next.Fits(use) && budget.Fits(use) {
				if loop != nil {
					loop.codeAfter = peer.AssignmentID()
				}
				pair := context.WithValue(use, submissionScopeKey{}, &submissionScope{room: id, revision: control.Revision})
				done := make(chan error, 1)
				go func() { done <- advance(pair, r, before, budget, control.Revision) }()
				peerErr := advance(pair, peer, other, next, control.Revision)
				result = errors.Join(result, <-done, peerErr)
				i++
				continue
			}
		}
		result = errors.Join(result, advance(use, r, before, budget, control.Revision))
	}
	return result
}

func timingOperation(operation, assignment string) string {
	if operation == "" {
		return ""
	}
	return collaborationDerivedID("op", operation, assignment)
}

func dispatchErrorClass(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, ErrBusy):
		return "busy"
	case errors.Is(err, taskapi.ErrUnavailable), errors.Is(err, codeapi.ErrUnavailable):
		return "unavailable"
	case errors.Is(err, taskapi.ErrConflict), errors.Is(err, codeapi.ErrConflict):
		return "conflict"
	case errors.Is(err, taskapi.ErrOutcomeUnknown), errors.Is(err, codeapi.ErrOutcomeUnknown):
		return "outcome_unknown"
	}
	return "other"
}

func independentSubmissions(a, b collaboration.Execution) bool {
	if !a.InitialCodeSubmission() || !b.InitialCodeSubmission() {
		return false
	}
	x, y := a.CodePreparation.Request, b.CodePreparation.Request
	return a.Assignment.Task != b.Assignment.Task && a.Assignment.Worker.MembershipID != b.Assignment.Worker.MembershipID &&
		x.Directory != y.Directory && x.Branch.Repository == y.Branch.Repository && x.Branch.Name != y.Branch.Name
}

// Wake only an already retained owner. Save callbacks can run beneath Runner.mu
// and must never construct a dispatcher or acquire manager.mu themselves.
func (m *roomManager) wakeCollaborationDispatchLocked(id RoomIdentity) {
	if d := m.collaborationDispatchers[id]; d != nil {
		signalDispatch(d.wake)
	}
}

func signalDispatch(wake chan<- struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

// Register on the actor that owns the active flag. A checkpoint can already
// be durable while InspectMember still reports the original turn as active.
type wakeAfterTurn struct {
	MemberIdentity
	wake chan<- struct{}
}

func (a *MemberAgent) WakeAfterTurn(_ actorx.Context, msg wakeAfterTurn) error {
	if msg.MemberIdentity != a.Options.MemberIdentity {
		return ErrIdentity
	}
	if a.work != nil {
		a.work.wake = msg.wake
	} else {
		signalDispatch(msg.wake)
	}
	return nil
}

func (m *roomManager) wakeSubmittedDelivery(ctx context.Context, svc *service, worker MemberIdentity) {
	m.mu.Lock()
	d := m.collaborationDispatchers[worker.RoomIdentity]
	if d == nil {
		m.startCollaborationDispatchLocked(worker.RoomIdentity)
		d = m.collaborationDispatchers[worker.RoomIdentity]
	}
	m.mu.Unlock()
	if d == nil {
		return
	}
	if err := svc.target(worker.MembershipID).Send(ctx, wakeAfterTurn{worker, d.wake}); err != nil {
		signalDispatch(d.wake)
	}
}
