package room

import (
	"context"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type collaborationProgressView struct {
	questions []collaborationQuestionView // endpoint-private decoration, never serialized to Lead
	collaborationView
	Tasks      []collaborationTaskView `json:"tasks"`
	Progress   collaboration.Progress  `json:"progress"`
	ObservedAt time.Time               `json:"observed_at"`
	Stale      bool                    `json:"stale"`
}

// Human views count plan tasks while retaining the integration step and its
// evidence in the execution graph. Apply only after projecting operations on
// the full scope, never to the Lead's progress or dispatch inputs.
func countPlanTasks(d *collaboration.Definition, p *collaboration.Progress) *collaboration.TaskProgress {
	if d == nil || d.Root.Provider != "builtin" || d.Integration.NativeID != localtasks.IntegrationID {
		return nil
	}
	for i := range p.Tasks {
		step := &p.Tasks[i]
		if step.Task != d.Integration || step.Container || step.Native == nil {
			continue
		}
		if step.Stage == "cancelled" {
			p.Cancelled--
		} else {
			p.Total--
			p.Counts[step.Stage]--
			if p.Counts[step.Stage] == 0 {
				delete(p.Counts, step.Stage)
			}
		}
		return step
	}
	return nil
}

func (m *roomManager) collaborationProjection(req collaborationUIRequest) (collaborationUIView, error) {
	m.mu.Lock()
	err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	m.mu.Unlock()
	if err != nil {
		return collaborationUIView{}, err
	}
	facts, err := m.readCollaborationProgress(context.Background(), req.RoomIdentity)
	if err != nil {
		return collaborationUIView{}, err
	}
	v, err := m.collaborationHumanProjection(req, facts.collaborationView, facts.questions)
	if err != nil {
		return v, err
	}
	v.collaborationView, v.Tasks, v.ObservedAt, v.Stale = facts.collaborationView, facts.Tasks, facts.ObservedAt, facts.Stale
	v.Progress = &facts.Progress
	v.Operations = m.collaborationOperationViews(facts.collaborationView, facts.Progress, v.Control)
	countPlanTasks(facts.Scope, v.Progress)
	if facts.Scope != nil {
		for i := range v.Operations {
			if v.Operations[i].WriteAvailable {
				if _, err := m.collaborationOperationService(req.RoomIdentity, v.Operations[i].HumanID); err != nil {
					v.Operations[i].WriteAvailable = false
					v.Operations[i].Unavailable = "协作 Room 暂不可用；请稍后重新核对。"
				}
			}
		}
	}
	return v, nil
}

// Explicit source refresh is an observation, never a dispatch/control command.
// It shares the existing maintenance cache and source read with automatic updates.
func (m *roomManager) refreshCollaborationProjection(ctx context.Context, req collaborationUIRequest) (collaborationUIView, error) {
	m.mu.Lock()
	binding, loop, err := func() (*collaborationTaskBinding, *collaborationDispatcher, error) {
		if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
			return nil, nil, err
		}
		base, _, err := m.readCollaborationFactsLocked(req.RoomIdentity, nil)
		if err != nil {
			return nil, nil, err
		}
		if base.Scope == nil || m.closing {
			return nil, nil, ErrBusy
		}
		d := *base.Scope
		binding, err := m.collaborationTasksLocked(req.RoomIdentity, d)
		if err != nil {
			return nil, nil, err
		}
		if m.collaborationDispatchers[req.RoomIdentity] == nil {
			m.startCollaborationDispatchLocked(req.RoomIdentity)
		}
		return binding, m.collaborationDispatchers[req.RoomIdentity], nil
	}()
	m.mu.Unlock()
	if err != nil {
		return collaborationUIView{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// Join a source read already underway. Otherwise wait for the original
	// dispatch iteration so observation cannot race its ready/claim decisions.
	m.mu.Lock()
	pending := loop.scopeRead
	m.mu.Unlock()
	if pending != nil {
		select {
		case <-ctx.Done():
			return collaborationUIView{}, ctx.Err()
		case <-pending.done:
			err = pending.err
		}
	} else {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for !loop.iteration.TryLock() {
			select {
			case <-ctx.Done():
				return collaborationUIView{}, ctx.Err()
			case <-ticker.C:
			}
		}
		_, err = m.observeCollaborationScope(ctx, req.RoomIdentity, binding, loop)
		loop.iteration.Unlock()
	}
	if err != nil {
		return collaborationUIView{}, err
	}
	return m.collaborationProjection(req)
}

// Called only after the endpoint has authenticated its human or exact lead.
// All source and capability reads are local; runtime inspection has a bounded
// timeout and happens outside the catalog lock, through the original actor.
func (m *roomManager) readCollaborationProgress(ctx context.Context, id RoomIdentity) (collaborationProgressView, error) {
	m.mu.Lock()
	v, in, svc, err := m.collaborationProgressInputLocked(id)
	m.mu.Unlock()
	if err != nil {
		return v, err
	}
	in.Runtime = map[MemberIdentity]string{}
	in.TurnFailures = map[MemberIdentity]collaboration.TurnFailure{}
	if svc != nil {
		for _, a := range in.Assignments {
			if a.Phase == "archived" {
				continue
			}
			target := svc.target(a.Worker.MembershipID)
			if target.IsZero() {
				continue
			}
			use, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
			status, e := target.Call[MemberStatus](use, InspectMember{a.Worker})
			cancel()
			if e != nil {
				continue
			}
			state := "unknown"
			switch {
			case status.Active:
				state = "running"
			case status.Status == "waiting" || status.Status == "idle" && status.Agent != nil && status.Agent.Turn.inputRetryPending(status.WorkContinuation):
				state = "queued"
			case status.Status == "idle" || status.Status == "work_blocked" || status.Status == "paused" || status.Status == "budget_exhausted" || status.Status == "backend_blocked" || status.Status == "checkpoint_failed":
				state = "idle"
			}
			in.Runtime[a.Worker] = state
			if status.Agent != nil && status.Agent.Turn != nil {
				t := status.Agent.Turn
				if code := workerlink.FailureCode(t.Error); t.Status == "failed" && code != "" {
					in.TurnFailures[a.Worker] = collaboration.TurnFailure{Turn: t.Number, WorkID: t.WorkID, Code: code}
				}
			}
		}
	}
	in.Now = time.Now().UTC()
	in.RuntimeObservedAt = in.Now
	v.Progress = collaboration.ProjectProgress(in)
	v.Stale, v.ObservedAt = v.Progress.Freshness.Stale, v.Progress.Freshness.ObservedAt
	return v, nil
}

// Collect only published local facts. Platform links, tool availability and
// active runner state belong to the owner and Lead views below.
func (m *roomManager) localCollaborationProgressLocked(id RoomIdentity, published *RoomSnapshot) (collaborationProgressView, collaboration.ProgressInput, error) {
	v := collaborationProgressView{Tasks: []collaborationTaskView{}, Stale: true}
	in := collaboration.ProgressInput{}
	base, facts, err := m.readCollaborationFactsLocked(id, published)
	if err != nil {
		return v, in, err
	}
	if base.Scope == nil {
		return v, in, ErrIdentity
	}
	v.collaborationView = base
	in.Definition = *base.Scope
	in.Assignments = base.Assignments
	in.JournalRevision = base.Revision
	control := facts.control
	in.ControlRevision = control.Revision
	in.DispatchPaused = control.DispatchPaused
	in.DispatchDisabled = !control.DispatchEnabled
	in.Paused, in.Ended, in.Stopped = control.Paused, control.Ended, control.Stopped
	in.Executions = facts.runs
	if d := m.collaborationDispatchers[id]; d != nil {
		in.Scope = d.observation
		in.SourceError = d.scopeError
		in.ReadyAt = d.readyAt
		in.Dispatch = slices.Clone(d.decisions)
		if d.Error != "" {
			in.DispatchError = "dispatch_failed"
		}
	}
	if published == nil {
		state, err := readPublishedRoom(m.roomDir(id.RoomID), id)
		if err != nil {
			return v, in, err
		}
		published = &state
	}
	questions, err := m.collaborationQuestionsLocked(id, facts.journal, *published)
	if err != nil {
		return v, in, err
	}
	v.questions = questions
	for _, q := range questions {
		in.Questions = append(in.Questions, collaboration.ProgressQuestion{AssignmentID: q.AssignmentID, Owner: q.QuestionOwner, ObjectRef: q.ObjectRef, UnitRef: q.UnitRef, ID: q.Question.Ref, Seq: q.Question.Seq, Answered: len(q.Question.Answers) > 0})
	}
	return v, in, nil
}

func (m *roomManager) collaborationProgressInputLocked(id RoomIdentity) (collaborationProgressView, collaboration.ProgressInput, *service, error) {
	v, in, err := m.localCollaborationProgressLocked(id, nil)
	if err != nil {
		return v, in, nil, err
	}
	v.addExecutions(in.Executions)
	for _, t := range in.Scope.Tasks {
		if slices.Contains(in.Definition.Tasks, t.Ref) {
			v.Tasks = append(v.Tasks, m.collaborationTaskProjection(t))
		}
	}
	in.LeadToolReason = m.collaborationLeadToolReasonLocked(in.Definition)
	svc, _ := m.runtimeServiceLocked(id)
	if svc != nil && !in.Paused && !in.Ended {
		for i, e := range in.Executions {
			f := e.FinishReceipts[e.FinishID]
			pendingReview := len(e.CodeReviews) > 0 && e.CodeReviews[len(e.CodeReviews)-1].State == "pending"
			if e.PendingID != "" || pendingReview || (f.NativeStarted && !f.Done && !f.Superseded) {
				if r := svc.collaborationExecution(e.Assignment.ID); r != nil && !slices.Contains(in.Stopped, e.Assignment.Task) {
					in.Executions[i] = r.ForDisplay(e)
				}
			}
		}
	}
	return v, in, svc, nil
}

// This describes saved binding facts only. It never calls Prepare, acquires a
// credential, enables a tool, or promises that a remote call will succeed.
func (m *roomManager) collaborationLeadToolReasonLocked(d collaboration.Definition) string {
	repo := collaborationRepositoryBinding(d)
	typ, ok := m.platformCatalog.Types().LookupType(repo.Repository.Provider)
	if !ok || typ.ToolType == "" {
		return "lead_tool_unsupported"
	}
	f, err := m.readToolBindingsLocked(d.Lead.RoomIdentity)
	if err != nil {
		return "lead_tool_unknown"
	}
	matches := func(b tool.Binding) bool {
		return b.AgentID == d.Lead.AgentID && b.MembershipID == d.Lead.MembershipID && b.Tool == typ.ToolType
	}
	for _, b := range f.Disabled {
		if matches(b) {
			return "lead_tool_disabled"
		}
	}
	for _, b := range f.Bindings {
		if !matches(b) {
			continue
		}
		if b.PlatformID != repo.Access.PlatformID {
			return "lead_tool_account_mismatch"
		}
		platforms, err := m.readPlatforms()
		if err != nil {
			return "lead_tool_unknown"
		}
		for _, p := range platforms.Platforms {
			if p.ID == repo.Access.PlatformID {
				if p.Provider != repo.Repository.Provider || p.Version != repo.Access.PlatformVersion || p.Generation != b.PlatformGeneration {
					return "lead_tool_account_mismatch"
				}
				return ""
			}
		}
		return "lead_tool_account_unavailable"
	}
	return "lead_tool_missing"
}

// Keep task identities complete when a directed source reference is created.
// Assignment references remain stable for their original owner.
func collaborationTaskSourceRef(ref taskapi.TaskRef) string {
	return referenceDigest("task_", ref.Provider, ref.Instance, ref.Scope, ref.NativeID)
}

// Historical bare references are readable only when the frozen scope establishes
// exactly one full identity. New writes always carry the complete identity.
func collaborationLegacyTaskSourceRef(d collaboration.Definition, ref taskapi.TaskRef) string {
	count := 0
	for _, task := range d.Tasks {
		if task.NativeID == ref.NativeID {
			count++
			if task != ref {
				return ""
			}
		}
	}
	if count != 1 {
		return ""
	}
	return "task:" + ref.NativeID
}

// The source conversation needs task progress, never the Room's messages,
// operation handles, execution histories or code policy.
type conversationTaskView struct {
	Total        int            `json:"total"`
	Cancelled    int            `json:"cancelled"`
	Unclassified int            `json:"unclassified"`
	Counts       map[string]int `json:"counts"`
	RoomIdentity
	collaborationSummary
	Publication *collaboration.TaskPublication  `json:"publication,omitempty"`
	Tasks       []collaborationTaskView         `json:"tasks"`
	Freshness   collaboration.ProgressFreshness `json:"freshness"`
	Progress    []conversationTaskProgress      `json:"progress"`
	Assignments []conversationAssignment        `json:"assignments"`
}

type conversationTaskProgress struct {
	Native       bool                            `json:"native,omitempty"`
	Code         bool                            `json:"code,omitempty"`
	Task         taskapi.TaskRef                 `json:"task_ref"`
	Container    bool                            `json:"container"`
	AssignmentID string                          `json:"assignment_id,omitempty"`
	Stage        string                          `json:"stage"`
	Reasons      []collaboration.ProgressReason  `json:"reasons"`
	Next         collaboration.ProgressNext      `json:"next"`
	Delivery     *collaboration.ProgressDelivery `json:"delivery,omitempty"`
	Freshness    collaboration.ProgressFreshness `json:"freshness"`
}

type conversationWorker struct {
	MemberIdentity
	AgentName string `json:"agent_name"`
}

type conversationAssignment struct {
	ID     string             `json:"id"`
	Task   taskapi.TaskRef    `json:"task"`
	Worker conversationWorker `json:"worker"`
	Phase  string             `json:"phase"`
}

func (m *roomManager) conversationTasks(ctx context.Context, req collaborationUIRequest) (conversationTaskView, error) {
	var v conversationTaskView
	m.mu.Lock()
	err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	m.mu.Unlock()
	if err != nil {
		return v, err
	}
	f, err := m.readCollaborationProgress(ctx, req.RoomIdentity)
	if err != nil {
		return v, err
	}
	if req.TaskSource == nil || f.Scope.Source != *req.TaskSource {
		return v, ErrIdentity
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err = m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return v, err
	}
	control, err := m.loadCollaborationControl(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	v.RoomIdentity = req.RoomIdentity
	v.collaborationSummary = collaborationSummary{Source: f.Scope.Source, Root: f.Scope.Root, ControlStatus: control.catalogStatus()}
	if v.Root.Provider == "builtin" {
		version, e := m.builtinRoomVersion(req.RoomIdentity, *f.Scope)
		if e == nil && version.Owner.Human == req.Caller.ID {
			if _, e = m.taskSets.BoundPackage(version, req.RoomIdentity); e == nil {
				v.Publication = f.Scope.CodePolicy.Publication
			}
		}
	}
	v.Tasks = f.Tasks
	for i := range v.Tasks {
		v.Tasks[i].Checkpoint = nil
		v.Tasks[i].Handoff = nil
	}
	countPlanTasks(f.Scope, &f.Progress)
	v.Freshness = f.Progress.Freshness
	v.Total, v.Cancelled = f.Progress.Total, f.Progress.Cancelled
	v.Counts, v.Unclassified = f.Progress.Counts, f.Progress.Unclassified
	current := make(map[string]collaboration.Assignment)
	for _, a := range f.Assignments {
		current[a.ID] = a
	}
	v.Assignments = []conversationAssignment{}
	for _, p := range f.Progress.Tasks {
		next := collaboration.ProgressNext{Owner: p.Next.Owner, Action: p.Next.Action, Task: p.Next.Task}
		v.Progress = append(v.Progress, conversationTaskProgress{
			Native: p.Native != nil, Task: p.Task, Container: p.Container, AssignmentID: p.AssignmentID, Stage: p.Stage,
			Reasons: p.Reasons, Next: next, Delivery: p.Delivery, Freshness: p.Freshness, Code: p.Code != nil,
		})
		if a, ok := current[p.AssignmentID]; ok && a.Task == p.Task {
			worker := conversationWorker{a.Worker, m.agentNames.name(a.Worker)}
			v.Assignments = append(v.Assignments, conversationAssignment{a.ID, a.Task, worker, a.Phase})
		}
	}
	return v, nil
}
