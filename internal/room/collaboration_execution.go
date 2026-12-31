package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type collaborationAccountKey struct{}
type collaborationExecutionRequest struct {
	CheckRoot          string                                 `json:"check_root,omitempty"`
	Submission         *collaboration.DeliverySubmissionInput `json:"submission,omitempty"`
	Merge              *collaboration.MergeInput              `json:"merge,omitempty"`
	Review             *collaboration.ReviewInput             `json:"review,omitempty"`
	SourceSeq          uint64                                 `json:"source_seq,omitempty"`
	Task               taskapi.TaskRef                        `json:"task,omitempty"`
	Preset             string                                 `json:"preset,omitempty"`
	MaxParallelWorkers int                                    `json:"max_parallel_workers,omitempty"`
	ServiceInfo
	Caller               Caller                             `json:"caller"`
	AssignmentID         string                             `json:"assignment_id"`
	OperationID          string                             `json:"operation_id,omitempty"`
	Publish              *collaboration.PublishInput        `json:"-"`
	PublishCommit        *string                            `json:"-"`
	Acceptance           *collaboration.AcceptanceInput     `json:"-"`
	AcceptanceReference  *collaboration.AcceptanceReference `json:"-"`
	Technical            *collaboration.TechnicalInput      `json:"request_changes,omitempty"`
	DeliveryID           string                             `json:"delivery_id,omitempty"`
	AcceptanceID         string                             `json:"acceptance_id,omitempty"`
	SupersedesDeliveryID string                             `json:"supersedes_delivery_id,omitempty"`
	ExpectedRevision     uint64                             `json:"expected_revision,omitempty"`
	Checkpoint           taskapi.Checkpoint                 `json:"checkpoint,omitempty"`
	Waiting              string                             `json:"waiting,omitempty"`
	Delivery             *taskapi.Delivery                  `json:"-"`
	DeliveryReferences   *collaboration.DeliveryReferences  `json:"-"`
	Action               taskapi.Action                     `json:"action,omitempty"`
	Dependencies         []taskapi.DependencyVersion        `json:"dependencies,omitempty"`
}
type collaborationExecutionFile struct {
	RoomIdentity
	Execution collaboration.Execution
}

func (m *roomManager) collaborationExecutionPath(id RoomIdentity, assignment string) string {
	return filepath.Join(m.roomDir(id.RoomID), "collaboration", "executions", assignment+".json")
}

// The worker can inspect its workspace before global continue has finished
// resuming its siblings. Only its own durable child receipt admits this work.
func (v collaborationControl) resumesWorker(task taskapi.TaskRef, assignment string, run collaboration.Execution) bool {
	id := collaborationDerivedID("continue", v.Pending, assignment)
	r := run.ControlReceipts[id]
	return v.Pending != "" && v.allowsStart(task, assignment, id) && r.Action == "continue" && !r.Cancelled && !run.Paused && !run.StopRequested
}

func (m *roomManager) readCollaborationExecution(id RoomIdentity, assignment string) (collaboration.Execution, error) {
	var f collaborationExecutionFile
	if !safeMembershipID(assignment) {
		return f.Execution, ErrInvalid
	}
	e := readSnapshot(m.collaborationExecutionPath(id, assignment), &f, maxCollaborationJournalBytes)
	if e == nil && (f.RoomIdentity != id || f.Execution.ValidateFormat() != nil || f.Execution.Assignment.ID != assignment || f.Execution.Assignment.Worker.RoomIdentity != id || !safeMembershipID(f.Execution.StartID) || f.Execution.Revision == 0) {
		e = ErrIdentity
	}
	return f.Execution, e
}

func (m *roomManager) loadCollaborationExecution(id RoomIdentity, assignment string) (collaboration.Execution, error) {
	run, e := m.readCollaborationExecution(id, assignment)
	if e == nil && run.Initiator == "" {
		state, err := readPublishedRoom(m.roomDir(id.RoomID), id)
		if err != nil {
			return run, err
		}
		for _, msg := range state.Messages {
			if msg.Directed != nil && msg.Directed.SourceRef == "assignment:"+assignment && msg.Directed.Category == "assignment_ready" && msg.Author.Kind == "human" {
				run.Initiator = msg.Author.ID
				break
			}
		}
	}
	return run, e
}
func (m *roomManager) saveCollaborationExecution(id RoomIdentity, e collaboration.Execution) error {
	err := m.store.save(m.collaborationExecutionPath(id, e.Assignment.ID), collaborationExecutionFile{id, e}, maxCollaborationJournalBytes)
	if err == nil {
		m.markCollaborationViewsChanged(id)
	}
	return err
}

type collaborationPrivateClaims struct {
	m          *roomManager
	owner      RoomIdentity
	assignment string
}
type collaborationPrivateRecord struct {
	RoomIdentity
	Assignment, Ref string
	Data            json.RawMessage
}

func (s collaborationPrivateClaims) path(ref taskapi.ClaimRef) (string, error) {
	if !safeMembershipID(string(ref)) {
		return "", taskapi.ErrInvalid
	}
	return filepath.Join(s.m.roomDir(s.owner.RoomID), "collaboration", "claims", s.assignment, string(ref)+".json"), nil
}
func (s collaborationPrivateClaims) Load(ctx context.Context, ref taskapi.ClaimRef) ([]byte, error) {
	p, e := s.path(ref)
	if e != nil {
		return nil, e
	}
	var f collaborationPrivateRecord
	e = readSnapshot(p, &f, 64<<10)
	if e == nil && (f.RoomIdentity != s.owner || f.Assignment != s.assignment || f.Ref != string(ref)) {
		e = ErrIdentity
	}
	return f.Data, e
}
func (s collaborationPrivateClaims) Save(ctx context.Context, ref taskapi.ClaimRef, b []byte) error {
	p, e := s.path(ref)
	if e != nil {
		return e
	}
	return s.m.store.save(p, collaborationPrivateRecord{s.owner, s.assignment, string(ref), b}, 64<<10)
}

// Each maintenance/mutation owns an original platform Call, including private
// preparation and physical process/HTTP settlement. Only this retained owner
// may finish its accepted cleanup while the manager is closing.
type collaborationTaskBinding struct {
	local      *localtasks.Facts
	m          *roomManager
	definition collaboration.Definition
	account    registry.Account
	private    taskapi.PrivateClaims
	source     platforms.TaskSource
	catalog    *platforms.Catalog // Frozen source registration for paired submissions.
}

func (b *collaborationTaskBinding) call(ctx context.Context, fn func(context.Context, platforms.SelectionAccess) error) error {
	return b.m.collaborationAccountCall(ctx, b.definition.Lead.RoomIdentity, b.account, 45*time.Second, fn)
}

func (m *roomManager) collaborationAccountCall(ctx context.Context, owner RoomIdentity, frozen registry.Account, timeout time.Duration, fn func(context.Context, platforms.SelectionAccess) error) error {
	ctx = context.WithValue(ctx, collaborationAccountKey{}, true)
	m.mu.Lock()
	a, _, e := m.resolvePlatformAccountLocked(owner, frozen.PlatformID, frozen.Identity.Provider, true)
	if e == nil && !reflect.DeepEqual(a, frozen) {
		e = ErrConflict
	}
	if e != nil {
		m.mu.Unlock()
		return e
	}
	use, cancel := context.WithTimeout(ctx, timeout)
	call := &platformCall{owner: owner, platformID: a.PlatformID, account: a}
	call.Call = m.platformCalls.Register(call, cancel)
	access := platforms.SelectionAccess{Owner: owner, Account: a, Execute: m.accountQueryExecute(use, owner, a), WithPrepared: m.accountQueryPrepared(use, owner, a)}
	m.mu.Unlock()
	defer m.finishPlatformCall(call)
	e = fn(use, access)
	m.mu.Lock()
	defer m.mu.Unlock()
	current, _, check := m.resolvePlatformAccountLocked(owner, frozen.PlatformID, frozen.Identity.Provider, true)
	if check != nil || !reflect.DeepEqual(current, frozen) {
		if e == nil {
			return taskapi.ErrOutcomeUnknown
		}
	}
	return e
}
func (b *collaborationTaskBinding) ReadScope(ctx context.Context, s taskapi.Scope) (v taskapi.Observation, e error) {
	if b.local != nil {
		return frozenBuiltinScope(ctx, b.local, b.definition, s)
	}
	e = b.call(ctx, func(ctx context.Context, a platforms.SelectionAccess) error {
		f, x := b.source.Facts(a, b.definition.Root)
		if x != nil {
			return x
		}
		if pair, ok := ctx.Value(submissionScopeKey{}).(*submissionScope); ok && b.catalog != nil && b.catalog == b.m.platformCatalog && pair.room == b.definition.Lead.RoomIdentity && s.Root == b.definition.Root && s.Limit == collaboration.MaxTasks {
			v, x = pair.read(ctx, b, f, s)
		} else {
			v, x = f.ReadScope(ctx, s)
		}
		return x
	})
	return
}

// Only the two independent initial submissions share this context. Each keeps
// its own account Call, control and task checks. No completed read is cached,
// and the later Room dispatch observation always starts after both steps.
type submissionScopeKey struct{}
type submissionScope struct {
	room     RoomIdentity
	revision uint64
	pending  atomic.Pointer[submissionScopeRead]
}
type submissionScopeRead struct {
	scope       taskapi.Scope
	account     registry.Account
	catalog     *platforms.Catalog
	done        chan struct{}
	observation taskapi.Observation
	err         error
}

func (p *submissionScope) read(ctx context.Context, b *collaborationTaskBinding, f taskapi.TaskFacts, scope taskapi.Scope) (taskapi.Observation, error) {
	own := &submissionScopeRead{scope: scope, account: b.account, catalog: b.catalog, done: make(chan struct{})}
	if p.pending.CompareAndSwap(nil, own) {
		own.observation, own.err = f.ReadScope(ctx, scope)
		if own.err == nil {
			own.err = ctx.Err()
		}
		p.pending.Store(nil)
		close(own.done)
		return own.observation, own.err
	}
	other := p.pending.Load()
	if other != nil && other.scope == scope && other.catalog == b.catalog && reflect.DeepEqual(other.account, b.account) {
		select {
		case <-ctx.Done():
			return taskapi.Observation{}, ctx.Err()
		case <-other.done:
		}
		o := other.observation
		if other.err == nil && b.definition.CompleteScope(o) {
			b.m.mu.Lock()
			control, err := b.m.loadCollaborationControl(p.room)
			b.m.mu.Unlock()
			if err == nil && control.Revision == p.revision && !control.Paused && !control.Ended && control.Pending == "" {
				return o, ctx.Err()
			}
		}
	}
	return f.ReadScope(ctx, scope)
}

func (b *collaborationTaskBinding) Ready(ctx context.Context, s taskapi.Scope) (v taskapi.Observation, e error) {
	if b.local != nil {
		return b.local.Ready(ctx, s)
	}
	e = b.call(ctx, func(ctx context.Context, a platforms.SelectionAccess) error {
		f, x := b.source.Facts(a, b.definition.Root)
		if x != nil {
			return x
		}
		v, x = f.Ready(ctx, s)
		return x
	})
	return
}
func (b *collaborationTaskBinding) claims(ctx context.Context, fn func(context.Context, taskapi.TaskClaims) (taskapi.ClaimResult, error)) (v taskapi.ClaimResult, e error) {
	e = b.call(ctx, func(ctx context.Context, a platforms.SelectionAccess) error {
		c, x := b.source.Claims(a, b.definition.Root, b.private)
		if x != nil {
			return x
		}
		v, x = fn(ctx, c)
		return x
	})
	return
}
func (b *collaborationTaskBinding) Acquire(ctx context.Context, r taskapi.AcquireRequest) (taskapi.ClaimResult, error) {
	return b.claims(ctx, func(ctx context.Context, c taskapi.TaskClaims) (taskapi.ClaimResult, error) { return c.Acquire(ctx, r) })
}
func (b *collaborationTaskBinding) Inspect(ctx context.Context, r taskapi.InspectRequest) (taskapi.ClaimResult, error) {
	return b.claims(ctx, func(ctx context.Context, c taskapi.TaskClaims) (taskapi.ClaimResult, error) { return c.Inspect(ctx, r) })
}
func (b *collaborationTaskBinding) Renew(ctx context.Context, r taskapi.RenewRequest) (taskapi.ClaimResult, error) {
	return b.claims(ctx, func(ctx context.Context, c taskapi.TaskClaims) (taskapi.ClaimResult, error) { return c.Renew(ctx, r) })
}
func (b *collaborationTaskBinding) Transition(ctx context.Context, r taskapi.TransitionRequest) (taskapi.ClaimResult, error) {
	return b.claims(ctx, func(ctx context.Context, c taskapi.TaskClaims) (taskapi.ClaimResult, error) {
		return c.Transition(ctx, r)
	})
}
func (b *collaborationTaskBinding) VerifyDelivery(ctx context.Context, t taskapi.TaskRef, d taskapi.Delivery) (v taskapi.DeliveryVerification, e error) {
	e = b.call(ctx, func(ctx context.Context, a platforms.SelectionAccess) error {
		f, x := b.source.Deliveries(a, b.definition.Root)
		if x != nil {
			return x
		}
		v, x = f.VerifyDelivery(ctx, t, d)
		return x
	})
	return
}

func (b *collaborationTaskBinding) VerifyVersion(ctx context.Context, t taskapi.TaskRef, id string) error {
	return b.call(ctx, func(ctx context.Context, a platforms.SelectionAccess) error {
		f, e := b.source.Deliveries(a, b.definition.Root)
		if e != nil {
			return e
		}
		return f.VerifyVersion(ctx, t, id)
	})
}

func (s *service) collaborationAdmitted(id MemberIdentity) bool {
	if s.collaborationRun == nil {
		return true
	}
	if id == s.collaborationRun.Lead() {
		return s.collaborationRun.LeadAdmitted()
	}
	run := s.collaborationWorker(id)
	return run != nil && run.Admitted()
}
func (s *service) settleCollaborationWorker(ctx context.Context, id MemberIdentity) error {
	target := s.target(id.MembershipID)
	if target.IsZero() {
		return ErrIdentity
	}
	_, _ = target.Call[MemberStatus](ctx, ControlMember{MemberIdentity: id, Action: "settle"})
	_ = target.Stop(nil)
	exit, e := target.Wait(ctx)
	if e != nil {
		return e
	}
	// An unhealthy Session may still carry the backend's verified physical
	// settlement receipt. Stop may release its claim after joining tools; it
	// never authorizes resuming that Session or retrying the interrupted work.
	if !backendCleanupSettled(exit.Reason) {
		return exit.Reason
	}
	if s.settleCollaborationTools != nil {
		if err := s.settleCollaborationTools(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (m *roomManager) startCollaborationExecution(req collaborationExecutionRequest) (collaboration.ExecutionView, error) {
	result := m.startCollaborationExecutions([]collaborationExecutionRequest{req})[0]
	return result.view, result.err
}

type collaborationStart struct {
	config managedRoomConfig
	member collaborationMemberRecord
	record collaboration.Execution
	view   collaboration.ExecutionView
	err    error
}

// Reserve and bind the whole roster before taking the Room operation slot.
// Service creation and member attachment remain serial. Once attached, each
// runner can acquire, prepare and hand off while peers are still starting.
func (m *roomManager) startCollaborationExecutions(requests []collaborationExecutionRequest) []collaborationStart {
	if len(requests) == 0 {
		return nil
	}
	starts := make([]collaborationStart, len(requests))
	workers := make(map[MemberIdentity]bool)
	m.mu.Lock()
	for i, req := range requests {
		if req.RoomIdentity != requests[0].RoomIdentity {
			starts[i].err = ErrIdentity
			continue
		}
		s := &starts[i]
		s.view, s.err = m.reserveCollaborationStartLocked(req, s)
		if s.member.ID != "" {
			workers[s.member.Worker] = true
		}
	}
	if len(workers) == 0 {
		m.mu.Unlock()
		return starts
	}
	rt := m.reserveRuntimeLocked(requests[0].RoomIdentity)
	rt.startingWorkers = workers
	m.mu.Unlock()

	var wg sync.WaitGroup
	var runtimeErr error
	for i, req := range requests {
		s := &starts[i]
		if s.member.ID == "" {
			continue
		}
		svc, runner, err := m.assembleCollaborationExecution(req, s.record, s.config, s.member, rt)
		// Initial service activation may admit tools while resuming members.
		// Once attached, only unchanged peers may read during startup.
		m.mu.Lock()
		rt.resuming = false
		m.mu.Unlock()
		if svc == nil && runner == nil && errors.Is(err, taskapi.ErrUnavailable) {
			runtimeErr = errors.Join(runtimeErr, m.rejectUnavailableStart(rt, s, err))
			continue
		}
		runtimeErr = errors.Join(runtimeErr, err)
		wg.Go(func() {
			s.view, s.err = beginCollaborationExecution(rt.operationContext, s.record, svc, runner, err)
			m.mu.Lock()
			delete(rt.startingWorkers, s.member.Worker)
			m.mu.Unlock()
		})
	}
	wg.Wait()
	m.mu.Lock()
	m.finishRuntimeLocked(rt, runtimeErr)
	m.mu.Unlock()
	return starts
}

// A failed source read before attachment has no Runner to close. Reject
// only this fresh reservation. Peers in a live Room remain accessible.
func (m *roomManager) rejectUnavailableStart(rt *roomRuntime, start *collaborationStart, cause error) error {
	start.err = cause
	e := start.record
	if e.Phase != "reserved" || e.Revision != 1 || e.Claim != "" || e.PendingID != "" || e.PendingAction != "" {
		return cause
	}
	e.Phase, e.LocalSettled, e.Error = "rejected", true, taskapi.ErrUnavailable.Error()
	e.Revision++
	e.UpdatedAt = time.Now().UTC()
	if err := m.saveCollaborationExecution(e.Assignment.Worker.RoomIdentity, e); err != nil {
		start.err = errors.Join(cause, err)
		return start.err
	}
	start.view = e.View()
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(rt.startingWorkers, e.Assignment.Worker)
	if rt.service == nil || rt.status != "ready" {
		return cause
	}
	return nil
}

func (m *roomManager) reserveCollaborationStartLocked(req collaborationExecutionRequest, start *collaborationStart) (collaboration.ExecutionView, error) {
	if e := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); e != nil {
		return collaboration.ExecutionView{}, e
	}
	entry, e := m.workspaceRoom(req.RoomIdentity)
	if e != nil || !entry.Selection.Collaboration {
		return collaboration.ExecutionView{}, ErrIdentity
	}
	if !safeMembershipID(req.AssignmentID) || !safeMembershipID(req.OperationID) {
		return collaboration.ExecutionView{}, ErrRequest
	}
	if old, e := m.loadCollaborationExecution(req.RoomIdentity, req.AssignmentID); e == nil {
		if old.StartID != req.OperationID || old.JournalRevision != req.ExpectedRevision || !slices.Equal(old.Dependencies, req.Dependencies) {
			return old.View(), ErrConflict
		}
		return old.View(), nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return collaboration.ExecutionView{}, e
	}
	if m.roomBusyLocked(req.RoomIdentity) {
		return collaboration.ExecutionView{}, ErrBusy
	}
	j, e := m.loadCollaborationJournal(req.RoomIdentity)
	if e == nil {
		e = m.checkCollaborationJournal(entry, j)
	}
	if e != nil {
		return collaboration.ExecutionView{}, e
	}
	if j.Pending != nil || j.Revision != req.ExpectedRevision {
		return collaboration.ExecutionView{}, ErrConflict
	}
	var selected collaborationMemberRecord
	for _, a := range j.Assignments {
		if a.ID == req.AssignmentID {
			selected = a
		}
		_, err := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return collaboration.ExecutionView{}, err
		}
	}
	if e := m.checkCollaborationStart(req.RoomIdentity, selected.Task, &selected, ""); e != nil {
		return collaboration.ExecutionView{}, e
	}
	if selected.Phase != "prepared" {
		return collaboration.ExecutionView{}, ErrIdentity
	}
	c, e := m.readWorkspaceRoomConfig(entry)
	if e != nil {
		return collaboration.ExecutionView{}, e
	}
	if c.Collaboration.remote() && !m.workerOwner(req.Caller.ID) {
		return collaboration.ExecutionView{}, ErrIdentity
	}
	d := c.Collaboration.Definition
	tasks, e := m.collaborationTasksLocked(req.RoomIdentity, d)
	if e != nil {
		return collaboration.ExecutionView{}, e
	}
	if c.Workspace == nil || c.Workspace.Repository == nil || c.Workspace.Binding == nil || c.Workspace.Binding.PlatformID != collaborationRepositoryBinding(d).Access.PlatformID {
		return collaboration.ExecutionView{}, ErrConflict
	}
	baseline := ""
	if d.CodePolicy == nil {
		baseline, e = tasks.source.WorkspaceVersion(selected.Task, resolveMemberWorkspace(m.roomDir(req.RoomID), *c.Workspace, selected.Member).Directory)
	}
	if e != nil {
		return collaboration.ExecutionView{}, ErrConflict
	}
	constraints, constraintErr := m.loadCollaborationConstraints(req.RoomIdentity)
	if constraintErr != nil || constraints.Pending {
		return collaboration.ExecutionView{}, ErrBusy
	}
	if d.ManagedCommit {
		source, ok := m.platformCatalog.CodeRepository(d.CodePolicy.Bindings.Repository.Repository.Provider)
		if !ok || !source.ManagedCommit {
			return collaboration.ExecutionView{}, invalidField("repository", "Managed worker delivery requires repository commit and inspection support. No worker was started.")
		}
	}
	if e = m.bindCollaborationMemberToolLocked(req, d, selected.Worker); e != nil {
		return collaboration.ExecutionView{}, e
	}
	record := collaboration.Execution{ManagedCommit: d.ManagedCommit, Version: d.InitialExecutionVersion(), ControlRevision: 1, Initiator: req.Caller.ID, Assignment: selected.Assignment, StartID: req.OperationID, JournalRevision: req.ExpectedRevision, Revision: 1, Phase: "reserved", Baseline: baseline, Dependencies: req.Dependencies}
	if len(constraints.Revisions) > 0 {
		latest := constraints.Revisions[len(constraints.Revisions)-1]
		record.Constraints = latest.Source.Text
		record.ConstraintRevision = latest.Revision
	}
	if err := m.saveCollaborationExecution(req.RoomIdentity, record); err != nil {
		return record.View(), err
	}
	start.member, start.config, start.record = selected, c, record
	return record.View(), nil
}

// Once assembly succeeds, Begin belongs to this assignment. A failed start
// must not close the Room or discard an uncertain preparation.
func beginCollaborationExecution(ctx context.Context, record collaboration.Execution, svc *service, runner *collaboration.Runner, e error) (collaboration.ExecutionView, error) {
	retain := false
	if e == nil {
		e = runner.Begin(ctx)
		retain = e != nil && runner.Snapshot().PreparationBlocked()
	}
	if e != nil && runner != nil && !retain {
		cleanup, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		if svc != nil {
			e = errors.Join(e, runner.Close(cleanup))
		} else {
			e = errors.Join(e, runner.AbortAssembly(cleanup))
		}
		cancel()
	}
	if runner != nil {
		return runner.Snapshot().View(), e
	}
	return record.View(), e
}

// The selected repository account is part of the explicit execution scope.
// Bind only its declared tool through the original owner before acquiring a
// claim. Never inherit sibling tools, action grants or notification inputs.
func (m *roomManager) bindCollaborationMemberToolLocked(req collaborationExecutionRequest, d collaboration.Definition, member MemberIdentity) error {

	repo := collaborationRepositoryBinding(d)
	if member.RoomIdentity != req.RoomIdentity || d.Lead.RoomIdentity != req.RoomIdentity {
		return ErrIdentity
	}
	typ, ok := m.platformCatalog.Types().LookupType(repo.Repository.Provider)
	if !ok || typ.ToolType == "" {
		return taskapi.ErrUnsupported
	}
	if d.CodePolicy == nil {
		source, ok := m.platformCatalog.TaskSource(repo.Repository.Provider)
		if !ok || source.Claims == nil || source.Deliveries == nil || source.WorkspaceVersion == nil {
			return taskapi.ErrUnsupported
		}
	}
	if _, err := m.toolDefinition(typ.ToolType); err != nil {
		return err
	}
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return err
	}
	account, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, repo.Access.PlatformID, repo.Repository.Provider)
	if err != nil || account.PlatformVersion != repo.Access.PlatformVersion || account.Identity.Instance != repo.Repository.Instance {
		return ErrConflict
	}
	b := tool.Binding{AgentID: member.AgentID, MembershipID: member.MembershipID, Tool: typ.ToolType, PlatformID: repo.Access.PlatformID}
	for _, old := range f.Disabled {
		if old.AgentID == b.AgentID && old.MembershipID == b.MembershipID && old.Tool == b.Tool {
			return ErrConflict // A saved revocation is never undone by dispatch.
		}
	}
	for _, old := range f.Bindings {
		if old.AgentID == b.AgentID && old.MembershipID == b.MembershipID && old.Tool == b.Tool {
			if old.PlatformID != b.PlatformID || old.PlatformGeneration != account.Generation {
				return ErrConflict
			}
			return nil
		}
	}
	_, waits, err := m.changeToolBindingLocked(context.Background(), toolBindingChange{ServiceEpoch: req.ServiceEpoch, RoomIdentity: req.RoomIdentity, Caller: req.Caller, ExpectedBindingRevision: new(uint64), Binding: b, Enabled: true, PlatformVersion: repo.Access.PlatformVersion})
	if err == nil && len(waits) != 0 {
		return ErrBusy
	}
	return err
}

func (m *roomManager) collaborationExecutionOperation(ctx context.Context, req collaborationExecutionRequest, action string) (collaboration.ExecutionView, error) {

	if action == "start" {
		return m.startCollaborationExecution(req)
	}
	m.mu.Lock()
	svc, rt := m.runtimeServiceLocked(req.RoomIdentity)
	if (svc == nil || svc.collaborationExecution(req.AssignmentID) == nil) && req.Caller.Kind == "human" && (action == "status" || action == "reconcile" || action == "continue" || action == "pause" || action == "stop") {
		if e := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); e != nil {
			m.mu.Unlock()
			return collaboration.ExecutionView{}, e
		}
		if action == "status" {
			if req.AssignmentID == "" {
				m.mu.Unlock()
				return collaboration.ExecutionView{}, missingCollaborationAssignment()
			}
			record, e := m.loadCollaborationExecution(req.RoomIdentity, req.AssignmentID)
			m.mu.Unlock()
			if e != nil {
				return record.View(), e
			}
			return m.collaborationExecutionView(record), nil
		}
		m.mu.Unlock()
		if e := m.restoreCollaborationExecution(req); e != nil {
			return collaboration.ExecutionView{}, e
		}
		m.mu.Lock()
		svc, rt = m.runtimeServiceLocked(req.RoomIdentity)
	}
	var e error
	if req.Caller.Kind == "human" {
		e = m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	} else {
		access := toolNormalAccess
		if action == "status" {
			access = toolDiscoveryRead
		}
		e = m.checkToolMemberAdmissionLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, access)
	}
	if e == nil && action == "status" && req.AssignmentID == "" {
		e = missingCollaborationAssignment()
	}
	if e == nil && (!safeMembershipID(req.AssignmentID) || svc == nil || svc.collaborationRun == nil || rt.busy && !rt.resuming && req.Caller.Kind != "agent") {
		e = ErrBusy
	}
	if e != nil {
		m.mu.Unlock()
		return collaboration.ExecutionView{}, e
	}
	runner := svc.collaborationExecution(req.AssignmentID)
	m.mu.Unlock()
	if runner == nil {
		return collaboration.ExecutionView{}, ErrIdentity
	}
	snapshot := runner.Snapshot()
	if snapshot.Assignment.ID != req.AssignmentID {
		return collaboration.ExecutionView{}, ErrIdentity
	}
	lead := false
	if req.Caller.Kind == "agent" {
		m.mu.Lock()
		entry, readErr := m.workspaceRoom(req.RoomIdentity)
		var config managedRoomConfig
		if readErr == nil {
			config, readErr = m.readWorkspaceRoomConfig(entry)
		}
		m.mu.Unlock()
		if readErr != nil || config.Collaboration == nil {
			return collaboration.ExecutionView{}, ErrIdentity
		}
		identity := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
		lead = identity == config.Collaboration.Definition.Lead
		worker := identity == snapshot.Assignment.Worker
		if (!worker && !lead) || (lead && action != "merge" && action != "status" && action != "finish" && action != "acceptance" && action != "request_changes") || (worker && (action == "merge" || action == "finish" || action == "acceptance" || action == "request_changes")) {
			return collaboration.ExecutionView{}, ErrIdentity
		}
	}
	if action != "status" && !safeMembershipID(req.OperationID) {
		return snapshot.View(), ErrRequest
	}
	// Mutation work is owned by the service, independent of HTTP disconnects.
	use, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
	defer cancel()
	by := req.Caller.ID
	if req.Caller.Kind == "agent" {
		by = "agent:" + req.Caller.ID + "/" + req.Caller.MembershipID
	}
	switch action {
	case "authorize_final":
		if req.Caller.Kind != "human" {
			e = ErrIdentity
			break
		}
		m.mu.Lock()
		entry, readErr := m.workspaceRoom(req.RoomIdentity)
		var config managedRoomConfig
		if readErr == nil {
			config, readErr = m.readWorkspaceRoomConfig(entry)
		}
		if readErr == nil && config.Collaboration == nil {
			readErr = ErrIdentity
		}
		if readErr == nil {
			readErr = m.checkCollaborationSource(collaborationCreateRequest{Caller: req.Caller, collaborationSelection: collaborationSelection{Source: req.RoomIdentity, SourceSeq: req.SourceSeq}})
		}
		m.mu.Unlock()
		if readErr != nil {
			e = readErr
			break
		}
		e = runner.AuthorizeFinalMerge(use, req.OperationID, by, req.ExpectedRevision, req.RoomIdentity, req.SourceSeq)
		if e == nil {
			e = m.notifyCollaborationFinalAuthorization(use, svc, config.Collaboration.Definition, runner.Snapshot())
		}

	case "submit_delivery":
		if req.Caller.Kind != "agent" || req.Submission == nil {
			e = ErrIdentity
			break
		}
		task := snapshot.Assignment.Task
		if task.Provider == "builtin" && task.NativeID == localtasks.IntegrationID && !slices.ContainsFunc(snapshot.DeliverySubmissions, func(s collaboration.DeliverySubmission) bool { return s.ID == req.OperationID }) {
			if e = svc.store.checkIntegrationAnswers(snapshot.Assignment.Worker, snapshot.Assignment.ID); e != nil {
				break
			}
		}
		e = runner.SubmitDelivery(use, req.OperationID, MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, req.ExpectedRevision, *req.Submission)
	case "publish":
		if req.Caller.Kind != "agent" || req.Publish == nil && req.PublishCommit == nil {
			e = ErrIdentity
		} else if req.PublishCommit != nil {
			e = runner.PublishCommit(use, req.OperationID, MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, req.ExpectedRevision, *req.PublishCommit)
		} else {
			e = runner.Publish(use, req.OperationID, MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, req.ExpectedRevision, *req.Publish)
		}
	case "status":
	case "pause", "continue", "reconcile":
		if action == "continue" {
			m.mu.Lock()
			control, err := m.loadCollaborationControl(req.RoomIdentity)
			m.mu.Unlock()
			if err != nil {
				return snapshot.View(), err
			}
			constraints, err := m.loadCollaborationConstraints(req.RoomIdentity)
			if err != nil || constraints.Pending {
				return snapshot.View(), ErrBusy
			}
			if control.Paused || control.Ended || control.Pending != "" {
				return snapshot.View(), ErrBusy
			}
		}
		if req.Caller.Kind != "human" {
			e = ErrIdentity
		} else if req.ExpectedRevision == 0 {
			e = ErrRequest
		} else {
			if action == "continue" && !snapshot.ControlReceipts[req.OperationID].Done {
				m.mu.Lock()
				release, err := m.reserveRemoteResumeLocked(req.RoomIdentity, req.AssignmentID, nil)
				m.mu.Unlock()
				if err != nil {
					return snapshot.View(), err
				}
				if release != nil {
					defer release()
				}
			}
			e = runner.Control(use, req.OperationID, action, req.ExpectedRevision)
		}
	case "checkpoint":
		e = runner.Progress(use, req.OperationID, req.Checkpoint, req.Waiting)
	case "merge":
		if req.Merge == nil {
			e = ErrRequest
		} else {
			e = runner.Merge(use, req.OperationID, by, req.ExpectedRevision, *req.Merge)
		}
	case "review":
		if req.Review == nil || req.Caller.Kind != "agent" {
			e = ErrIdentity
		} else {
			e = runner.Review(use, req.OperationID, MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, req.ExpectedRevision, *req.Review)
		}
	case "delivery":
		if req.Delivery == nil && req.DeliveryReferences == nil {
			e = ErrRequest
		} else {
			revision := req.ExpectedRevision
			if req.SupersedesDeliveryID == "" {
				revision = 0
			}
			if req.DeliveryReferences != nil {
				e = runner.DeliverReferences(use, req.OperationID, by, revision, req.SupersedesDeliveryID, *req.DeliveryReferences)
			} else {
				e = runner.DeliverRevision(use, req.OperationID, by, revision, req.SupersedesDeliveryID, *req.Delivery)
			}
		}
	case "acceptance":
		if req.Acceptance == nil {
			e = ErrRequest
		} else if e = svc.store.checkIntegrationAcceptance(snapshot, runner.Lead(), req); e == nil {
			e = runner.AcceptReport(use, req.OperationID, by, req.ExpectedRevision, *req.Acceptance, req.AcceptanceReference)
		}
	case "request_changes":
		if req.Technical != nil && req.Technical.QuestionRef != "" && !slices.ContainsFunc(snapshot.TechnicalRequests, func(q collaboration.TechnicalRequest) bool { return q.ID == req.OperationID }) {
			m.mu.Lock()
			j, err := m.loadCollaborationJournal(req.RoomIdentity)
			state, readErr := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
			var qs []collaborationQuestionView
			if err == nil && readErr == nil {
				qs, err = m.collaborationQuestionsLocked(req.RoomIdentity, j, state)
			}
			m.mu.Unlock()
			if err != nil || readErr != nil || !slices.ContainsFunc(qs, func(q collaborationQuestionView) bool {
				return q.AssignmentID == req.AssignmentID && q.Question.Ref == req.Technical.QuestionRef
			}) {
				return snapshot.View(), ErrIdentity
			}
		}
		if req.Technical == nil {
			e = ErrRequest
		} else {
			e = runner.RequestChanges(use, req.OperationID, by, req.ExpectedRevision, *req.Technical)
		}
	case "finish":
		if req.Caller.Kind != "human" && !lead {
			e = ErrIdentity
		} else {
			by := req.Caller.ID
			if lead {
				by = "agent:" + req.Caller.ID + "/" + req.Caller.MembershipID
			}
			e = runner.Finish(use, req.OperationID, by, req.Action, req.DeliveryID, req.AcceptanceID)
		}
	case "stop":
		if req.Caller.Kind != "human" {
			e = ErrIdentity
		} else {
			m.mu.Lock()
			control, err := m.loadCollaborationControl(req.RoomIdentity)
			if err == nil && !slices.Contains(control.Stopped, snapshot.Assignment.Task) {
				control.Stopped = append(control.Stopped, snapshot.Assignment.Task)
				control.Revision++
				err = m.saveCollaborationControl(control)
			}
			m.mu.Unlock()
			if err != nil {
				e = err
			} else {
				e = runner.Stop(use, req.OperationID)
			}
		}
	default:
		e = ErrRequest
	}
	record := runner.Snapshot()
	wakeReviewed := action == "acceptance" && e == nil && runner.ReviewedServiceNext(record) != nil
	if action == "submit_delivery" && e == nil && len(record.DeliverySubmissions) > len(snapshot.DeliverySubmissions) {
		m.wakeSubmittedDelivery(ctx, svc, runner.Worker())
	}
	if wakeReviewed || action == "delivery" || action == "finish" || action == "stop" || action == "reconcile" || action == "continue" || action == "pause" || action == "authorize_final" {
		m.mu.Lock()
		m.startCollaborationDispatchLocked(req.RoomIdentity)
		m.mu.Unlock()
	}
	if e != nil {
		return record.View(), collaborationDiagnostic(e)
	}
	view := m.collaborationExecutionView(runner.ForDisplay(record))
	if action == "status" && req.Caller.Kind == "agent" && !lead && runner.ManagedCommit() && runner.Admitted() {
		if req.CheckRoot != "" {
			if record.CodePreparation == nil {
				return view, ErrConflict
			}
			root, err := filepath.EvalSymlinks(record.CodePreparation.Request.Directory)
			if err != nil || root != req.CheckRoot {
				return view, invalidField("check", "Run from the prepared workspace root. No check result was recorded.")
			}
		}
		changes, err := runner.WorkspaceChanges(ctx)
		if err != nil {
			return view, collaborationDiagnostic(err)
		}
		if req.CheckRoot == "" {
			changes.Digest = ""
		}
		view.WorkspaceChanges = &changes
	}
	return view, nil
}

func (m *roomManager) assembleCollaborationExecution(req collaborationExecutionRequest, record collaboration.Execution, c managedRoomConfig, selected collaborationMemberRecord, rt *roomRuntime) (*service, *collaboration.Runner, error) {
	d := c.Collaboration.Definition
	if x := c.Collaboration; x.remote() && (!m.ownsRemote(x) || record.Initiator != d.CodePolicy.Authorization.HumanID || req.Caller.ID != record.Initiator || !x.allowsDevice(selected.targetKey())) {
		return nil, nil, ErrIdentity
	}
	m.mu.Lock()
	binding, e := m.collaborationTasksLocked(req.RoomIdentity, d)
	m.mu.Unlock()
	if e != nil {
		return nil, nil, e
	}
	var claims taskapi.TaskClaims
	var deliveries taskapi.TaskDeliveries
	if binding.local == nil {
		binding.private = collaborationPrivateClaims{m, req.RoomIdentity, selected.ID}
	}
	if d.CodePolicy == nil {
		claims, deliveries = binding, binding
	}
	var code *collaboration.CodeServices
	if d.CodePolicy != nil {
		ctx := rt.operationContext
		if ctx == nil {
			ctx = context.Background()
		}
		code, e = m.assembleCollaborationCode(ctx, c, selected, record, binding)
		if e != nil {
			return nil, nil, e
		}
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	var runner *collaboration.Runner
	if e == nil && svc != nil && svc.target(selected.Worker.MembershipID).IsZero() {
		e = m.attachCollaborationMember(req.RoomIdentity, selected.ID, svc)
	}
	if e == nil {
		pauseOwner := &collaborationWorkerPause{service: func() *service { return svc }, id: selected.Worker}
		start := func(ctx context.Context, action string) error {
			// A code continuation may have already consumed its assignment
			// message. Resume the retained WorkID rather than waiting for new
			// unread input; initial handoff has no prior work to retry.
			retry := d.CodePolicy != nil && runner.Snapshot().WorkID != ""
			_, e := svc.control(ctx, apiRequest{AgentID: selected.Worker.AgentID, MembershipID: selected.Worker.MembershipID, Retry: retry}, action)
			if errors.Is(e, ErrBusy) && runner.Snapshot().TechnicalPending != "" {
				return fmt.Errorf("start worker: %w", errors.Join(e, collaboration.ErrTechnicalBusy))
			}
			return e
		}
		runner, e = collaboration.NewRunner(d, record, binding, claims, deliveries, collaboration.ExecutionHost{
			Code:        code,
			SharedFacts: true,
			CheckStart: func(continueID string) error {
				m.mu.Lock()
				defer m.mu.Unlock()
				return m.checkCollaborationStart(req.RoomIdentity, selected.Task, &selected, continueID)
			},
			CheckTechnical: func() error {
				m.mu.Lock()
				defer m.mu.Unlock()
				control, err := m.loadCollaborationControl(req.RoomIdentity)
				if err != nil {
					return err
				}
				if control.Paused || control.Ended || slices.Contains(control.Stopped, selected.Task) {
					return ErrBusy
				}
				if control.Pending != "" {
					run, err := m.loadCollaborationExecution(req.RoomIdentity, selected.ID)
					if err != nil {
						return err
					}
					if !control.resumesWorker(selected.Task, selected.ID, run) {
						return ErrBusy
					}
				}
				journal, err := m.loadCollaborationJournal(req.RoomIdentity)
				if err != nil {
					return err
				}
				if !slices.ContainsFunc(journal.Assignments, func(a collaborationMemberRecord) bool {
					return a.ID == selected.ID && a.Phase == "prepared" && a.Worker == selected.Worker
				}) {
					return ErrIdentity
				}
				memberDefinition := d
				memberDefinition.Lead = selected.Worker
				if reason := m.collaborationLeadToolReasonLocked(memberDefinition); reason != "" {
					return collaborationWorkerToolDiagnostic(reason, selected.Worker)
				}
				return nil
			},
			Coordinate: func(ctx context.Context) error { return svc.syncCollaborationAnswers(ctx, selected.Worker, d.Lead) },
			Save:       func(v collaboration.Execution) error { return m.saveCollaborationRunnerExecution(req.RoomIdentity, v) },
			Handoff: func(ctx context.Context, v collaboration.Execution) (uint64, error) {
				return svc.collaborationAssignmentReady(ctx, v)
			},
			Continue: func(ctx context.Context) error {
				if selected.Device == "" {
					return start(ctx, "run")
				}
				return start(ctx, "enable")
			},
			Start: func(ctx context.Context) error {
				action := "run"
				if runner.Snapshot().Paused == false && runner.Snapshot().ControlPending != "" {
					action = "enable"
				}
				return start(ctx, action)
			},
			Pause: func(ctx context.Context) error {
				if svc == nil {
					return ErrBusy
				}
				return pauseOwner.pause(ctx)
			},
			Resume: pauseOwner.resume,
			CheckDeliverySubmission: func(ctx context.Context, v collaboration.Execution) error {
				if svc == nil {
					return ErrBusy
				}
				target := svc.target(selected.Worker.MembershipID)
				if target.IsZero() {
					return ErrIdentity
				}
				status, err := target.Call[MemberStatus](ctx, InspectMember{selected.Worker})
				if err != nil {
					exit, waitErr := target.Wait(ctx)
					if waitErr != nil {
						return waitErr
					}
					if !backendCleanupSettled(exit.Reason) {
						return exit.Reason
					}
				}
				if status.Active || status.Stopping {
					codetiming.Gate(ctx, "member_busy")
					return errSubmissionWaiting
				}
				if err = svc.checkSessionRecovery(selected.Worker); err != nil {
					codetiming.Gate(ctx, "session_recovery")
					return err
				}
				m.mu.Lock()
				pending := m.platformCalls.Pending(func(call *platformCall) bool {
					return call.owner == selected.Worker.RoomIdentity && call.agentID == selected.Worker.AgentID && call.membershipID == selected.Worker.MembershipID
				})
				m.mu.Unlock()
				if len(pending) != 0 {
					codetiming.Gate(ctx, "platform_pending")
					return errSubmissionWaiting
				}
				return nil
			},
			CheckRecovery: func(ctx context.Context) error {
				if svc == nil {
					return ErrBusy
				}
				return svc.checkSessionRecovery(selected.Worker)
			},
			CloseWork: func(ctx context.Context, stopping bool) error {
				if selected.Phase == "archived" && record.CanArchive() {
					return nil // The original retirement already closed this work.
				}
				if svc == nil {
					return ErrBusy
				}
				return svc.closeCollaborationWork(ctx, selected.Worker, req.Caller, stopping)
			},
			Settle: func(ctx context.Context) error {
				if svc == nil {
					return nil
				}
				return svc.settleCollaborationWorker(ctx, selected.Worker)
			},
			WorkerExecution: func(ctx context.Context) (uint64, error) {
				target := svc.target(selected.Worker.MembershipID)
				if target.IsZero() {
					return 0, ErrIdentity
				}
				status, err := target.Call[MemberStatus](ctx, InspectMember{selected.Worker})
				if err == nil && status.Stopping {
					return 0, collaboration.ErrTechnicalBusy
				}
				if err != nil {
					return 0, err
				}
				// ExecutionID disappears when a fast turn finishes. The scheduling
				// counter survives completion, Session rotation and member restoration.
				if status.SessionTurns != nil {
					// Used resets on automatic rotation. Total is the same cumulative
					// scheduling counter as the legacy budget.
					return status.SessionTurns.Total, nil
				}
				if status.TurnBudget == nil {
					return 0, ErrIdentity
				}
				return status.TurnBudget.Used, nil
			},
			TechnicalReady: func(ctx context.Context, v collaboration.Execution, q collaboration.TechnicalRequest) (uint64, error) {
				var previous actorx.Addr
				if v.LocalSettled {
					target := svc.target(selected.Worker.MembershipID)
					if !target.IsZero() {
						if _, err := target.Call[MemberStatus](ctx, InspectMember{selected.Worker}); err != nil {
							exit, waitErr := target.Wait(ctx)
							if waitErr != nil {
								return 0, waitErr
							}
							if exit.Reason != nil {
								return 0, exit.Reason
							}
							previous = target
						}
					}
				}
				if err := m.attachCollaborationMember(req.RoomIdentity, selected.ID, svc, previous); err != nil {
					if errors.Is(err, ErrBusy) {
						return 0, fmt.Errorf("attach worker: %w", errors.Join(collaboration.ErrTechnicalBusy, err))
					}
					return 0, err
				}
				caller := Caller{Author: Author{Kind: "human", ID: q.Reviewer}}
				if q.Reviewer == "agent:"+d.Lead.AgentID+"/"+d.Lead.MembershipID {
					caller = Caller{Author: Author{Kind: "agent", ID: d.Lead.AgentID}, MembershipID: d.Lead.MembershipID}
				}
				receipt, err := callRoomWrite[PostReceipt](ctx, svc.room, AppendDirectedMessage{RoomIdentity: req.RoomIdentity, Caller: caller, ClientMessageID: collaborationDerivedID("technical", q.ID, selected.ID), Text: fmt.Sprintf("Technical request %s (%s) for Assignment %s, delivery %s. Retain the original scope, input proofs and Session. Submit an explicit delivery revision after this work.\n%s", q.ID, q.Kind, selected.ID, q.DeliveryID, q.Summary), Directed: RoomDirected{Targets: []string{selected.Worker.MembershipID}, Category: "message", SourceRef: "assignment:" + selected.ID}})
				if errors.Is(err, ErrBusy) {
					return 0, fmt.Errorf("append technical message: %w", errors.Join(collaboration.ErrTechnicalBusy, err))
				}
				return receipt.Seq, err
			},
			DeliveryReady: func(ctx context.Context, v collaboration.Execution) error {
				var tasks []taskapi.Task
				if binding.local != nil && v.Assignment.Task.NativeID == localtasks.IntegrationID {
					scope, err := binding.ReadScope(ctx, taskapi.Scope{Root: d.Root, Limit: collaboration.MaxTasks})
					if err != nil {
						return err
					}
					tasks = scope.Tasks
				}
				return svc.collaborationDeliveryReady(ctx, d, v, tasks)
			},
			Attention: func(ctx context.Context, v collaboration.Execution) error {
				return svc.collaborationExecutionAttention(ctx, d, v)
			},
		})
	}
	if e == nil {
		control, err := m.loadCollaborationControl(req.RoomIdentity)
		if err != nil {
			e = err
		} else {
			runner.Freeze(control.Paused || control.Ended)
		}
	}
	if e == nil && svc == nil {
		var config serviceConfig
		config, e = m.workspaceActivationConfig(req.RoomIdentity, "", runner)
		if e == nil {
			svc, e = m.factory(m.roomDir(req.RoomID), req.RoomID, config)
		}
		if svc != nil {
			svc.settleTools = func(ctx context.Context) error { return m.waitPlatformCalls(ctx, &req.RoomIdentity) }
			svc.settleCollaborationTools = func(ctx context.Context, id MemberIdentity) error {
				m.mu.Lock()
				done := m.cancelPlatformCallsLocked(func(call *platformCall) bool {
					return call.owner == id.RoomIdentity && call.agentID == id.AgentID && call.membershipID == id.MembershipID
				})
				m.mu.Unlock()
				return platforms.WaitCalls(ctx, done)
			}
			m.bindPlatformReferences(svc)
			m.mu.Lock()
			rt.service = svc
			rt.resuming = true
			m.mu.Unlock()
		}
	}
	if e == nil && svc != nil {
		svc.addCollaborationExecution(runner)
		// Assembly leaves actors paused. Restore only the lead's saved intent;
		// Begin/Control remains the sole owner of worker execution admission.
		e = svc.resumeMembers(rt.operationContext)
		m.mu.Lock()
		m.startCollaborationDispatchLocked(req.RoomIdentity)
		m.mu.Unlock()
	}
	return svc, runner, e
}

// Assignment readiness belongs to the worker. Lead verification starts at the
// final worker's formal delivery, not while its Epic baseline is being prepared.
func (s *service) collaborationAssignmentReady(ctx context.Context, v collaboration.Execution) (uint64, error) {
	receipt, err := callRoomWrite[PostReceipt](ctx, s.room, AppendDirectedMessage{RoomIdentity: v.Assignment.Worker.RoomIdentity, Caller: Caller{Author: Author{Kind: "human", ID: v.Initiator}}, ClientMessageID: "assignment-" + v.StartID, Text: v.HandoffText, Directed: RoomDirected{Targets: []string{v.Assignment.Worker.MembershipID}, Category: "assignment_ready", SourceRef: "assignment:" + v.Assignment.ID}})
	return receipt.Seq, err
}

func (s *service) collaborationDeliveryReady(ctx context.Context, d collaboration.Definition, v collaboration.Execution, tasks []taskapi.Task) error {
	mode, _ := d.EffectiveCodeMergeMode(v.Assignment.Task)
	if mode == collaboration.SubtaskMergeAuto {
		return nil // The dispatcher owns normal automatic delivery, never Lead input.
	}
	summary := "Assignment delivery saved; remote versions and technical acceptance are still pending."
	reviewed := v.ServiceReviewed(d)
	if reviewed {
		n := v.CodeReviewNext(d, time.Now())
		if n == nil || n.Owner != "lead" || n.Action != "verify_delivery" || v.Phase != "delivery_ready" || n.OperationID != "" {
			return nil
		}
		summary = reviewedInputSummary(v, collaboration.ProgressNext{Owner: n.Owner, Action: n.Action, AssignmentID: v.Assignment.ID, CodeReferences: n.References()}, nil, nil, tasks)
	}
	_, err := callRoomWrite[PostReceipt](ctx, s.room, AppendRoomEvent{reuseReviewedSummary: reviewed, RoomIdentity: v.Assignment.Worker.RoomIdentity, Event: RoomEvent{ID: collaborationDerivedID("delivery", v.DeliveryID, v.Assignment.ID), Kind: "delivery_ready", OperationID: v.DeliveryID, ResultVersion: 1, ResultRef: "assignment:" + v.Assignment.ID, Targets: []string{d.Lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: summary, CreatedAt: v.DeliveryAt})
	return err
}

func (s *service) collaborationExecutionAttention(ctx context.Context, d collaboration.Definition, v collaboration.Execution) error {
	if d.CodePolicy != nil {
		// These have a more precise retained notification owner. Do not wake the
		// Lead for a normal wait or before original-result observation finishes.
		for _, merge := range v.CodeMerges {
			if merge.State == codeapi.MergeUnknown || merge.State == codeapi.MergePending {
				return nil
			}
		}
		if n := v.CodeReviewNext(d, time.Now()); n != nil {
			// The dispatcher publishes reviewed Lead actions from Progress.next.
			// Human notices retain their original authorization and fallback path.
			if v.ServiceReviewed(d) && (n.Owner != "operator" || n.Action == "authorize_final_merge" || n.Action == "reconcile") {
				return nil
			}
			switch n.Action {
			case "deliver_rework", "inspect_authority", "inspect_publication", "reconcile", "reviewed_submit", "reviewed_finish", "await_native_checks", "await_native_approval", "await_settlement", "authorize_final_merge":
				return nil
			}
		}
	}
	alert, created := fmt.Sprint(v.ProgressEpoch), v.LastProgressAt
	if submissions := v.View().DeliverySubmissions; len(submissions) > 0 {
		s := submissions[len(submissions)-1]
		if s.State == "not_applied" {
			alert = "submission:" + s.ID + ":" + s.State
		}
	}
	mode, _ := d.EffectiveCodeMergeMode(v.Assignment.Task)
	if v.Delivery != nil && (mode == collaboration.SubtaskMergeAuto || v.RecoveryFailure != nil || v.SavedCodeNext() != nil || len(v.CodeTransitions) > 0) {
		// Stable original business facts, not observation time or poll revision.
		kind := "automatic"
		if mode != collaboration.SubtaskMergeAuto {
			kind = "recovery"
		}
		alert = fmt.Sprintf("%s:%s:%s:%s:%s:%d", kind, v.DeliveryID, v.FinishID, v.PendingID, v.Error, len(v.CodeMerges))
		if n := v.CodeReviewNext(d, time.Now()); n != nil {
			alert += fmt.Sprintf(":%s:%q", n.Action, n.Reasons)
		}
		created = v.DeliveryAt
	}
	if v.RenewalFailure != nil {
		alert += ":renew:" + v.RenewalFailure.ObservedAt.Format(time.RFC3339Nano)
	}
	_, err := callRoomWrite[PostReceipt](ctx, s.room, AppendRoomEvent{RoomIdentity: v.Assignment.Worker.RoomIdentity, Event: RoomEvent{ID: collaborationDerivedID("attention", alert, v.Assignment.ID), Kind: "attention_required", OperationID: v.StartID, ResultVersion: 1, ResultRef: "assignment:" + v.Assignment.ID, Targets: []string{d.Lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: "Assignment needs attention; inspect saved progress, waiting reason and original questions before continuing.", CreatedAt: created})
	return err
}

// Pause uses the original member cancellation and waits for its turn owner to
// join. The actor, Membership, input evidence and Session history are retained.
func (s *service) pauseCollaborationWorker(ctx context.Context, id MemberIdentity) error {
	if s.closing.Load() {
		return ErrClosing
	}
	if _, e := s.control(ctx, apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID, Cancel: true}, "pause"); e != nil {
		// Finalization/stop may already have joined this exact actor. Its retained
		// exit, rather than actor absence, is the local settlement proof.
		exit, waitErr := s.target(id.MembershipID).Wait(ctx)
		if waitErr != nil || exit.Reason != nil {
			return errors.Join(e, waitErr, exit.Reason)
		}
		if s.settleCollaborationTools != nil {
			return s.settleCollaborationTools(ctx, id)
		}
		return nil
	}
	for {
		v, e := s.target(id.MembershipID).Call[MemberStatus](ctx, InspectMember{id})
		if e != nil {
			return e
		}
		if !v.Active {
			if s.settleCollaborationTools != nil {
				return s.settleCollaborationTools(ctx, id)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (s *service) closeCollaborationWork(ctx context.Context, id MemberIdentity, caller Caller, stopping bool) error {
	check := func() error {
		err := s.checkSessionRecovery(id)
		// Completion requires delivery proof. Only Stop may let the original
		// input owner retire a pending Room page after joining worker and tools.
		if !stopping || !errors.Is(err, inputstream.ErrBusy) {
			return err
		}
		return s.checkSessionBusiness(id)
	}
	if e := check(); e != nil {
		return e
	}
	v := s.store.continuationStatus(id)
	if v == nil {
		return nil
	}
	// The original input owner consumes the durable stop intent; no cursor or
	// read proof is manufactured to make retirement possible.
	s.store.mu.Lock()
	control, e := s.store.loadSchedulingLocked(id)
	if e != nil {
		s.store.mu.Unlock()
		return e
	}
	stop := control.UserStop
	if stop == nil || stop.WorkID != v.WorkID {
		stop = &userStop{WorkID: v.WorkID, ExpectedRevision: v.Revision, Turn: v.Execution.Turn, ExecutionID: control.Used, Generation: v.Execution.Generation, Actor: caller.Author, CreatedAt: time.Now().UTC()}
		control.UserStop = stop

	}
	s.store.mu.Unlock()
	if e == nil {
		e = s.store.saveScheduling(control)
	}
	if e != nil {
		return e
	}
	return s.store.finishStoppedWork(ctx, id, stop, check, stopping)
}

func (m *roomManager) restoreCollaborationExecution(req collaborationExecutionRequest) error {
	m.mu.Lock()
	if e := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); e != nil {
		m.mu.Unlock()
		return e
	}
	if m.roomBusyLocked(req.RoomIdentity) {
		m.mu.Unlock()
		return ErrBusy
	}
	entry, e := m.workspaceRoom(req.RoomIdentity)
	if e != nil || !entry.Selection.Collaboration {
		m.mu.Unlock()
		return ErrIdentity
	}
	j, e := m.loadCollaborationJournal(req.RoomIdentity)
	if e == nil {
		e = m.checkCollaborationJournal(entry, j)
	}
	if e != nil || j.Pending != nil {
		m.mu.Unlock()
		return ErrBusy
	}
	record, e := m.loadCollaborationExecution(req.RoomIdentity, req.AssignmentID)
	if e != nil {
		m.mu.Unlock()
		return e
	}
	var selected collaborationMemberRecord
	for _, a := range j.Assignments {
		if a.ID == req.AssignmentID {
			selected = a
		}
	}
	if selected.Phase != "prepared" || selected.Assignment != record.Assignment {
		m.mu.Unlock()
		return ErrIdentity
	}
	c, e := m.readWorkspaceRoomConfig(entry)
	if e != nil {
		m.mu.Unlock()
		return e
	}
	if !m.collaborationProviderAvailable(collaborationRepositoryBinding(c.Collaboration.Definition).Repository.Provider) {
		m.mu.Unlock()
		return hostToolUnavailable("managed_repository")
	}
	rt := m.reserveRuntimeLocked(req.RoomIdentity)
	m.mu.Unlock()
	// Store lock plus backend-owned process/action checks precede construction.
	if rt.service == nil {
		e = m.checkRoomSettled(req.RoomID)
	}
	var svc *service
	var runner *collaboration.Runner
	if e == nil {
		svc, runner, e = m.assembleCollaborationExecution(req, record, c, selected, rt)
	}

	// A failed remote read leaves a fenced, inspectable service and its claim
	// responsibility alive. No HTTP response owns its maintenance lifetime.
	m.mu.Lock()
	m.finishRuntimeLocked(rt, nil)
	m.mu.Unlock()
	if svc == nil && runner != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		e = errors.Join(e, runner.AbortAssembly(cleanup))
		cancel()
	}
	return e
}

func (m *roomManager) recoverCollaborationOpen(id RoomIdentity, c managedRoomConfig, rt *roomRuntime) (*service, error) {
	if e := m.checkRoomSettled(id.RoomID); e != nil {
		return nil, e
	}
	m.mu.Lock()
	entry, e := m.workspaceRoom(id)
	var j collaborationJournal
	if e == nil {
		j, e = m.loadCollaborationJournal(id)
	}
	if e == nil {
		e = m.checkCollaborationJournal(entry, j)
	}
	m.mu.Unlock()
	if e != nil {
		return nil, e
	}
	if j.Pending != nil {
		return nil, ErrBusy
	}
	var svc *service
	for _, selected := range j.Assignments {
		if selected.Phase != "prepared" {
			continue
		}
		record, err := m.loadCollaborationExecution(id, selected.ID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return svc, err
		}
		req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: id, ServiceEpoch: m.epoch}, Caller: Caller{Author: Author{Kind: "human", ID: record.Initiator}}, AssignmentID: selected.ID, OperationID: record.StartID}
		var runner *collaboration.Runner
		svc, runner, err = m.assembleCollaborationExecution(req, record, c, selected, rt)
		if err != nil {
			return svc, err
		}
		_ = runner.Recover(rt.operationContext)
	}
	if svc == nil {
		// Once every worker is archived, the original terminal Runner still
		// supplies the collaboration-mode marker and lead controls. Restore it
		// without attaching its retired worker or reconciling settled work.
		// Prepared reservations and any unsettled record retain the old gate.
		var archived *collaborationMemberRecord
		var terminal collaboration.Execution
		for i := range j.Assignments {
			selected := &j.Assignments[i]
			if selected.Phase != "archived" {
				return nil, collaboration.ErrPrepared
			}
			record, err := m.loadCollaborationExecution(id, selected.ID)
			if errors.Is(err, os.ErrNotExist) {
				continue // A preparation-only member never owned an execution.
			}
			if err != nil {
				return nil, err
			}
			if !record.CanArchive() {
				return nil, collaboration.ErrPrepared
			}
			archived, terminal = selected, record
		}
		if archived == nil {
			return nil, collaboration.ErrPrepared
		}
		req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: id, ServiceEpoch: m.epoch}, Caller: Caller{Author: Author{Kind: "human", ID: terminal.Initiator}}, AssignmentID: archived.ID, OperationID: terminal.StartID}
		var err error
		svc, _, err = m.assembleCollaborationExecution(req, terminal, c, *archived, rt)
		return svc, err
	}
	return svc, nil
}
