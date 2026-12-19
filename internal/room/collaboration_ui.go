package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

// Browser projections are human-only and contain neither runtime configuration
// nor private claim records. Native facts stay behind the selected contribution.
type collaborationUIRequest struct {
	SubtaskMergeMode collaboration.SubtaskMergeMode `json:"subtask_merge_mode,omitempty"`
	CodePolicy       *collaboration.CodePolicy      `json:"code_policy,omitempty"`
	collaborationMemberRequest
	PlatformID      string          `json:"platform_id,omitempty"`
	PlatformVersion uint64          `json:"platform_version,omitempty"`
	Root            taskapi.TaskRef `json:"root,omitempty"`
	Integration     taskapi.TaskRef `json:"integration,omitempty"`
	TaskURL         string          `json:"task_url,omitempty"`
	Text            string          `json:"text,omitempty"`
	Target          string          `json:"target_membership,omitempty"`
}
type collaborationTaskView struct {
	Parent        *taskapi.TaskRef            `json:"parent,omitempty"`
	Relations     []collaborationRelationView `json:"relations,omitempty"`
	Claimed       bool                        `json:"claimed"`
	Checkpoint    *taskapi.Checkpoint         `json:"checkpoint,omitempty"`
	Handoff       *taskapi.Handoff            `json:"handoff,omitempty"`
	ReviewPending bool                        `json:"review_pending"`
	Kind          string                      `json:"kind"`
	Ref           taskapi.TaskRef             `json:"ref"`
	Title         string                      `json:"title"`
	Body          string                      `json:"body"`
	Acceptance    string                      `json:"acceptance"`
	State         taskapi.State               `json:"state"`
	NativeState   string                      `json:"native_state"`
	URL           string                      `json:"url,omitempty"`
}
type collaborationPreviewView struct {
	Integration          taskapi.TaskRef                  `json:"integration,omitempty"`
	CodeBlocker          string                           `json:"code_blocker,omitempty"`
	Root                 taskapi.TaskRef                  `json:"root"`
	Tasks                []collaborationTaskView          `json:"tasks"`
	ObservedAt           time.Time                        `json:"observed_at"`
	TaskReadiness        string                           `json:"task_readiness"`
	Repository           collaborationRepositoryReadiness `json:"repository_readiness"`
	DeliveryMode         string                           `json:"delivery_mode,omitempty"`
	CodePolicy           *collaboration.CodePolicy        `json:"code_policy,omitempty"`
	CodePreflight        *collaboration.CodePreflight     `json:"code_preflight,omitempty"`
	ConfirmationRequired bool                             `json:"confirmation_required,omitempty"`
}
type collaborationRelationView struct {
	Kind       string           `json:"kind"`
	Target     *taskapi.TaskRef `json:"target,omitempty"`
	Unresolved string           `json:"unresolved,omitempty"`
	State      taskapi.State    `json:"state"`
}
type collaborationQuestionView struct {
	QuestionOwner MemberIdentity   `json:"question_owner"`
	AssignmentID  string           `json:"assignment_id"`
	Worker        MemberIdentity   `json:"worker"`
	ObjectRef     string           `json:"object_ref"`
	UnitRef       string           `json:"unit_ref"`
	Question      followupQuestion `json:"question"`
}
type collaborationMessageView struct {
	Seq     uint64   `json:"seq"`
	Author  Author   `json:"author"`
	Text    string   `json:"text"`
	Targets []string `json:"target_memberships"`
	Read    bool     `json:"read"`
}
type collaborationUIView struct {
	AssignmentDevices map[string]string                `json:"assignment_devices,omitempty"`
	RemoteParallel    bool                             `json:"remote_parallel,omitempty"`
	Remote            bool                             `json:"remote,omitempty"`
	CodexHost         string                           `json:"codex_host,omitempty"`
	CodexModel        string                           `json:"codex_model,omitempty"`
	WorkerWait        string                           `json:"worker_wait,omitempty"`
	WorkerBlocker     string                           `json:"worker_blocker,omitempty"`
	Operations        []collaborationOperationView     `json:"operations,omitempty"`
	ReviewLinks       []platforms.ReviewLink           `json:"review_links,omitempty"`
	CodeWorkflow      *collaborationCodeWorkflowOption `json:"code_workflow,omitempty"`
	collaborationView
	Progress       *collaboration.Progress     `json:"progress,omitempty"`
	Control        collaborationControl        `json:"control"`
	Presets        []teamMemberSummary         `json:"presets"`
	Messages       []collaborationMessageView  `json:"messages"`
	ReadAt         time.Time                   `json:"read_at"`
	Tasks          []collaborationTaskView     `json:"tasks"`
	ObservedAt     time.Time                   `json:"observed_at"`
	Stale          bool                        `json:"stale"`
	RefreshSeconds int                         `json:"refresh_seconds"`
	Questions      []collaborationQuestionView `json:"questions"`
}

func (m *roomManager) collaborationTaskProjection(t taskapi.Task) collaborationTaskView {
	v := collaborationTaskView{Claimed: t.Claimed, Checkpoint: t.Checkpoint, Handoff: t.Handoff, Kind: t.Kind, Ref: t.Ref, Title: t.Title, Body: t.Body, Acceptance: t.Acceptance, State: t.State, NativeState: t.NativeState, Parent: t.Parent, ReviewPending: t.AwaitingIndependentReview || t.Handoff != nil && t.State != taskapi.Completed}
	if source, ok := m.platformCatalog.TaskSource(t.Ref.Provider); ok && source.TaskURL != nil {
		v.URL = source.TaskURL(t.Ref)
	}
	for _, r := range t.Relations {
		v.Relations = append(v.Relations, collaborationRelationView{r.Kind, r.Target, r.UnresolvedTargetID, r.State})
	}
	return v
}

func (m *roomManager) collaborationOptions(req collaborationUIRequest) (any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return nil, err
	}
	file, err := m.readPlatforms()
	if err != nil {
		return nil, err
	}
	accounts := []managedPlatform{}
	codeWorkflows := []collaborationCodeWorkflowOption{}
	available := !m.config.hostTools.restricted
	for _, c := range file.Platforms {
		if _, ok := m.platformCatalog.TaskSource(c.Provider); !ok {
			continue
		}
		if !m.collaborationProviderAvailable(c.Provider) {
			continue
		}
		available = true
		p, e := m.publicPlatformLocked(c.Platform)
		if e != nil {
			return nil, e
		}
		accounts = append(accounts, p)
		codeWorkflows = append(codeWorkflows, m.collaborationCodeWorkflowOption(p.ID, p.Provider, p.Provider))
	}
	var binding *workspaceBinding
	if req.RoomIdentity != (RoomIdentity{}) {
		e, eErr := m.workspaceRoom(req.RoomIdentity)
		if eErr != nil {
			return nil, eErr
		}
		c, eErr := m.readWorkspaceRoomConfig(e)
		if eErr != nil {
			return nil, eErr
		}
		if c.Workspace != nil && c.Workspace.Binding != nil {
			b := *c.Workspace.Binding
			if _, ok := m.platformCatalog.TaskSource(b.Provider); ok {
				binding = &b
			}
		}
	}
	return struct {
		SpaceID         string                            `json:"space_id"`
		CodeWorkflows   []collaborationCodeWorkflowOption `json:"code_workflows"`
		Accounts        []managedPlatform                 `json:"accounts"`
		Workspace       *workspaceBinding                 `json:"workspace,omitempty"`
		Restricted      bool                              `json:"restricted"`
		DefaultParallel int                               `json:"default_parallel"`
		MaxParallel     int                               `json:"max_parallel"`
	}{m.collaborationSpaceID(), codeWorkflows, accounts, binding, !available, collaboration.DefaultParallelWorkers, collaboration.MaxParallelWorkers}, nil
}

// Called while holding manager.mu. This public identity lets plan clients form
// exact code access references without guessing a service-private value.
func (m *roomManager) collaborationSpaceID() string {
	if m.config.access != nil {
		return m.config.access.space.SpaceID
	}
	return ""
}

func (m *roomManager) collaborationPreview(ctx context.Context, req collaborationUIRequest) (any, error) {
	if req.SubtaskMergeMode != "" && req.CodePolicy == nil {
		return nil, invalidField("subtask_merge_mode", "请使用带原用户消息的 plan 预览合入方式，或提供完整 code_policy。")
	}
	m.mu.Lock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		m.mu.Unlock()
		return nil, err
	}

	if req.CodePolicy != nil {
		m.mu.Unlock()
		return m.inspectCollaborationCode(ctx, collaborationSelection{Source: req.RoomIdentity, SourceSeq: req.CodePolicy.Authorization.SourceSeq, Root: req.Root, Integration: req.Integration, PlatformID: req.PlatformID, PlatformVersion: req.PlatformVersion, CodePolicy: req.CodePolicy, SubtaskMergeMode: req.SubtaskMergeMode}, req.Caller, req.ServiceEpoch)
	}
	if req.TaskURL != "" {
		file, err := m.readPlatforms()
		if err != nil {
			m.mu.Unlock()
			return nil, err
		}
		provider := ""
		for _, p := range file.Platforms {
			if p.ID == req.PlatformID {
				provider = p.Provider
			}
		}
		a, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, req.PlatformID, provider)
		if err != nil {
			m.mu.Unlock()
			return nil, err
		}
		if a.PlatformVersion != req.PlatformVersion {
			m.mu.Unlock()
			return nil, ErrConflict
		}
		source, ok := m.platformCatalog.TaskSource(a.Identity.Provider)
		if !ok || source.ResolveTaskURL == nil {
			m.mu.Unlock()
			return nil, taskapi.ErrUnsupported
		}
		root, err := source.ResolveTaskURL(a.Identity.Instance, req.TaskURL)
		if err != nil || req.Root != (taskapi.TaskRef{}) && req.Root != root {
			m.mu.Unlock()
			return nil, invalidField("task_url", "任务链接与所选连接不匹配，或不是有效的任务链接。")
		}
		req.Root = root
	}
	source, ok := m.platformCatalog.TaskSource(req.Root.Provider)
	m.mu.Unlock()
	if !ok {
		return nil, taskapi.ErrUnsupported
	}
	var observation taskapi.Observation
	_, err := m.readQueryAccount(ctx, req.Root.Provider, platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: req.RoomIdentity, ServiceEpoch: req.ServiceEpoch}, Caller: req.Caller}, PlatformID: req.PlatformID, PlatformVersion: req.PlatformVersion}, false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
		facts, e := source.Facts(a, req.Root)
		if e != nil {
			return e
		}
		observation, e = facts.ReadScope(ctx, taskapi.Scope{Root: req.Root, Limit: collaboration.MaxTasks})
		return e
	})
	if err != nil {
		return nil, err
	}
	if observation.Root != req.Root || observation.Truncated || observation.ObservedAt.IsZero() || len(observation.Tasks) == 0 {
		return nil, ErrCapacity
	}
	tasks := []collaborationTaskView{}
	for _, t := range observation.Tasks {
		tasks = append(tasks, m.collaborationTaskProjection(t))
	}
	repository, _, _ := m.collaborationRepositoryPreflight(ctx, req.RoomIdentity, req.Root, req.PlatformID, req.PlatformVersion)
	return collaborationPreviewView{Root: req.Root, Tasks: tasks, ObservedAt: observation.ObservedAt, TaskReadiness: "ready", Repository: repository}, nil
}

// Keep private device labels in the existing detail. A specific summary
// applies only when all selected devices report the same blocker.
func remoteWaitSummary(devices []remoteDevice) string {
	if len(devices) == 0 {
		return "等待发起人核对设备授权"
	}
	reason := devices[0].Reason
	for _, d := range devices[1:] {
		if d.Reason != reason {
			return "等待 Worker 就绪"
		}
	}
	switch reason {
	case remoteOffline:
		return "Worker 设备离线，等待重新连接"
	case remoteAtCapacity:
		return "等待空闲 Worker"
	default:
		return "等待 Worker 就绪"
	}
}

func (m *roomManager) collaborationHumanProjection(req collaborationUIRequest, base collaborationView, questions []collaborationQuestionView) (collaborationUIView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return collaborationUIView{}, err
	}
	var err error
	v := collaborationUIView{collaborationView: base, Messages: []collaborationMessageView{}, ReadAt: time.Now().UTC()}
	v.ReviewLinks = m.collaborationReviewLinks(base)
	if base.Scope != nil {
		taskProvider, reviewProvider := base.Scope.Root.Provider, base.Scope.Root.Provider
		platformID := collaborationTaskAccess(*base.Scope).PlatformID
		if policy := base.Scope.CodePolicy; policy != nil {
			taskProvider, reviewProvider = policy.Bindings.Task.Provider, policy.Bindings.Review.Provider
		}
		option := m.collaborationCodeWorkflowOption(platformID, taskProvider, reviewProvider)
		if base.Scope.CodePolicy != nil {
			option.Missing = nil
		} // Already admitted; per-step observations carry current blockers.
		v.CodeWorkflow = &option
	}
	v.Control, err = m.loadCollaborationControl(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	var c managedRoomConfig
	if err = readSnapshot(filepath.Join(m.roomDir(req.RoomID), "room-config.json"), &c, maxPrivateFileBytes); err != nil {
		return v, err
	}
	labels := map[string]string{}
	waiting := map[string]string{}
	if codexPreset(c.Collaboration) {
		v.CodexModel, v.CodexHost = codex.Model, codexHost()
		if x := c.Collaboration; x.remote() {
			v.Remote = true
			v.RemoteParallel = x.RemoteParallel
			var names, reasons []string
			var devices []remoteDevice
			if m.ownsRemote(x) {
				devices = m.remoteDevices(x.Definition.Root, x.deviceHosts())
			}
			private := len(devices) > 0 && req.Caller.ID == x.Definition.CodePolicy.Authorization.HumanID
			for _, d := range devices {
				if !private {
					if d.Reason != "" && !slices.Contains(reasons, d.Reason) {
						reasons = append(reasons, d.Reason)
					}
					continue
				}
				label := d.Host + " · " + d.ID[:min(10, len(d.ID))]
				names = append(names, label)
				if d.Reason != "" {
					reasons = append(reasons, label+" "+d.Reason)
					if !d.Online {
						waiting[d.ID] = "（" + d.Reason + "，等待原设备恢复）"
					}
				}
				labels[d.ID] = label
			}
			v.CodexHost = strings.Join(names, "、")
			if !private {
				v.CodexHost = "私有设备"
			}
			if chooseRemote(devices) == "" {
				v.WorkerWait = remoteWaitSummary(devices)
				v.WorkerBlocker = v.WorkerWait
				if len(reasons) > 0 {
					v.WorkerBlocker = strings.Join(reasons, "、")
				}
			}
		} else if !m.offersCodex() {
			v.WorkerWait = "本机 Codex 已停用"
			v.WorkerBlocker = "本机 Codex 已停用。请在原个人部署恢复运行配置后继续，保留原任务和线程。"
		}
	}
	for _, p := range c.Collaboration.WorkerPresets {
		v.Presets = append(v.Presets, teamMemberSummary{ID: p.AgentID, Name: p.Name})
	}
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	if len(labels) > 0 {
		v.AssignmentDevices = map[string]string{}
		for _, a := range j.Assignments {
			label := labels[a.Device]
			switch a.Phase {
			case "archived":
				label += "（已释放名额）"
			case "retiring":
				label += "（结清中）"
			default:
				label += waiting[a.Device]
				if m.remoteSlotOccupied(req.RoomIdentity, a) {
					label += "（保留名额）"
				} else {
					label += "（已释放名额，继续时需原设备有空位）"
				}
			}
			v.AssignmentDevices[a.ID] = label
		}
	}
	state, err := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
	if err != nil {
		return v, err
	}
	v.RefreshSeconds = 10
	v.Questions = questions
	if req.AssignmentID != "" || req.Task != (taskapi.TaskRef{}) {
		var selected *collaboration.Assignment
		for i := range base.Assignments {
			if base.Assignments[i].ID == req.AssignmentID {
				selected = &base.Assignments[i]
			}
		}
		if selected != nil && req.Task != (taskapi.TaskRef{}) && selected.Task != req.Task {
			return v, ErrIdentity
		}
		if selected == nil && (req.AssignmentID != "" || !slices.Contains(base.Scope.Tasks, req.Task)) {
			return v, ErrIdentity
		}
		sourceRef := collaborationTaskSourceRef(req.Task)
		if selected != nil {
			sourceRef = "assignment:" + selected.ID
		}
		// The original Room Seq and current input owner's acknowledgement are the
		// only read status. A delivery never asserts business task completion.
		for _, msg := range state.Messages {
			legacyRef := ""
			if selected == nil {
				legacyRef = collaborationLegacyTaskSourceRef(*base.Scope, req.Task)
			}
			if msg.Directed == nil || (msg.Directed.SourceRef != sourceRef && !slices.Contains(msg.Directed.ArtifactRefs, sourceRef) && (legacyRef == "" || msg.Directed.SourceRef != legacyRef && !slices.Contains(msg.Directed.ArtifactRefs, legacyRef))) {
				continue
			}
			read := true
			for _, target := range msg.Directed.Targets {
				through := uint64(0)
				for _, member := range state.Members {
					if member.MembershipID == target {
						through = member.ReadThrough
					}
				}
				for _, original := range j.Assignments {
					if original.Worker.MembershipID == target && original.RetiredMember != nil {
						through = original.RetiredMember.ReadThrough
					}
				}
				if through < msg.Seq {
					read = false
				}
			}
			text := msg.Text
			if msg.Directed.Category == "assignment_ready" {
				text = "已向执行者交付本任务的要求、执行范围与版本依据。"
			}
			v.Messages = append(v.Messages, collaborationMessageView{msg.Seq, msg.Author, text, slices.Clone(msg.Directed.Targets), read})
		}
		if len(v.Messages) > 100 {
			v.Messages = v.Messages[len(v.Messages)-100:]
		}
	}
	// Control receipts carry stable intents but aren't needed in the inspector.
	v.Control.Receipts = nil
	return v, nil
}

func (m *roomManager) collaborationSupplement(ctx context.Context, req collaborationUIRequest) (PostReceipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return PostReceipt{}, err
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil || !entry.Selection.Collaboration {
		return PostReceipt{}, ErrIdentity
	}
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	if err != nil {
		return PostReceipt{}, err
	}
	var selected *collaborationMemberRecord
	for i := range j.Assignments {
		if j.Assignments[i].ID == req.AssignmentID {
			selected = &j.Assignments[i]
		}
	}
	var c managedRoomConfig
	if err = readSnapshot(filepath.Join(m.roomDir(req.RoomID), "room-config.json"), &c, maxPrivateFileBytes); err != nil {
		return PostReceipt{}, err
	}
	if selected != nil && req.Task != (taskapi.TaskRef{}) && selected.Task != req.Task {
		return PostReceipt{}, ErrIdentity
	}
	if selected == nil && (req.AssignmentID != "" || !slices.Contains(c.Collaboration.Definition.Tasks, req.Task) || req.Target != c.Collaboration.Definition.Lead.MembershipID) {
		return PostReceipt{}, ErrIdentity
	}
	sourceRef := collaborationTaskSourceRef(req.Task)
	if selected != nil {
		sourceRef = "assignment:" + selected.ID
	}
	msg := AppendDirectedMessage{RoomIdentity: req.RoomIdentity, Caller: req.Caller, ClientMessageID: req.OperationID, Text: req.Text, Directed: RoomDirected{Targets: []string{req.Target}, Category: "human_update", SourceRef: sourceRef}}
	state, err := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
	if err != nil {
		return PostReceipt{}, err
	}
	candidate := RoomMessage{Author: req.Caller.Author, ClientMessageID: req.OperationID, Text: req.Text, Directed: &msg.Directed}
	if receipt, ok := state.DirectedReceipts[directedMessageKey(candidate)]; ok {
		if receipt.Digest != directedMessageDigest(candidate) {
			legacyRef := collaborationLegacyTaskSourceRef(c.Collaboration.Definition, req.Task)
			if selected != nil || legacyRef == "" {
				return PostReceipt{}, ErrConflict
			}
			legacy := *candidate.Directed
			legacy.SourceRef = legacyRef
			candidate.Directed = &legacy
			if receipt.Digest != directedMessageDigest(candidate) {
				return PostReceipt{}, ErrConflict
			}
		}
		return PostReceipt{RoomIdentity: req.RoomIdentity, Seq: receipt.Seq, ClientMessageID: req.OperationID}, nil
	}
	if req.Target != c.Collaboration.Definition.Lead.MembershipID {
		if req.Target != selected.Worker.MembershipID {
			return PostReceipt{}, ErrIdentity
		}
		run, e := m.loadCollaborationExecution(req.RoomIdentity, selected.ID)
		if selected.Phase != "prepared" || e != nil || run.CodingEnded() {
			if e != nil && !errors.Is(e, os.ErrNotExist) {
				return PostReceipt{}, e
			}
			return PostReceipt{}, ErrConflict
		}
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	if svc == nil || svc.closing.Load() || m.roomBusyLocked(req.RoomIdentity) {
		return PostReceipt{}, ErrBusy
	}
	return svc.room.Call[PostReceipt](ctx, msg)
}

// The original followup owner and public receipt determine visibility, for both
// human inspection and the lead's progress summary. No private peer body is read
// into the shared progress model.
func (m *roomManager) collaborationQuestionsLocked(id RoomIdentity, j collaborationJournal, state RoomSnapshot) ([]collaborationQuestionView, error) {
	var questions []collaborationQuestionView
	store := &Store{dir: m.roomDir(id.RoomID)}
	if svc, _ := m.runtimeServiceLocked(id); svc != nil {
		store = svc.store
	}
	store.mu.Lock()
	entry, err := m.workspaceRoom(id)
	if err != nil {
		store.mu.Unlock()
		return nil, err
	}
	c, err := m.readWorkspaceRoomConfig(entry)
	if err != nil || c.Collaboration == nil {
		store.mu.Unlock()
		return nil, ErrIdentity
	}
	for _, a := range j.Assignments {
		for _, owner := range []MemberIdentity{a.Worker, c.Collaboration.Definition.Lead} {
			ref := referenceDigest("ref_", owner, "assignment", a.ID)
			u, e := store.loadUnitLocked(owner, ref, referenceDigest("unit_", ref))
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			if e != nil {
				store.mu.Unlock()
				return nil, e
			}
			if u.AssignmentID != a.ID {
				store.mu.Unlock()
				return nil, ErrIdentity
			}
			for _, q := range u.Questions {
				if receipt, ok := state.FollowupNoticeReceipts[q.ClientMessageID]; ok && receipt.Author == (Author{Kind: "agent", ID: owner.AgentID}) && receipt.MembershipID == owner.MembershipID && receipt.Digest == noticeDigest(q.Text) {
					q.Seq = receipt.Seq
					questions = append(questions, collaborationQuestionView{QuestionOwner: owner, AssignmentID: a.ID, Worker: a.Worker, ObjectRef: u.ObjectRef, UnitRef: u.Ref, Question: q})
				}
			}
		}
	}
	store.mu.Unlock()
	return questions, nil
}
