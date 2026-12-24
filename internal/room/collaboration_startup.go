package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/platform"
)

// A startup card stores only the choice awaiting the original human. Execution
// receipts, recovery, Workspace and dispatch stay with the original launch.
type collaborationStartup struct {
	AccountName    string         `json:"account_name,omitempty"`
	AccountBinding string         `json:"account_binding,omitempty"`
	TaskInput      string         `json:"task_input,omitempty"`
	Devices        []remoteDevice `json:"devices,omitempty"`
	Remote         *remoteDevice  `json:"remote,omitempty"`
	CodexHost      string         `json:"codex_host,omitempty"`
	CodexModel     string         `json:"codex_model,omitempty"`
	WorkerBackend  string         `json:"worker_backend,omitempty"`
	Schema         int            `json:"schema"`
	MemberIdentity
	ID           string                       `json:"operation_id"`
	Message      string                       `json:"message,omitempty"`
	SourceAuthor Author                       `json:"source_author"`
	SourceSeq    uint64                       `json:"source_seq"`
	CreatedAt    time.Time                    `json:"created_at"`
	Version      uint64                       `json:"version"`
	Status       string                       `json:"status"`
	Initial      collaborationSelection       `json:"initial"`
	Selection    collaborationSelection       `json:"selection"`
	Tasks        []collaborationTaskView      `json:"tasks"`
	Preflight    *collaboration.CodePreflight `json:"preflight,omitempty"`
	Launch       *collaborationLaunchView     `json:"launch,omitempty"`
	Blocker      string                       `json:"blocker,omitempty"`
}

func deviceChoices(devices []remoteDevice) map[string]remoteChoice {
	var choices map[string]remoteChoice
	for _, d := range devices {
		if d.Choice != (remoteChoice{}) {
			if choices == nil {
				choices = map[string]remoteChoice{}
			}
			choices[d.ID] = d.Choice
		}
	}
	return choices
}

type collaborationStartupRequest struct {
	DeviceChoices    map[string]remoteChoice        `json:"device_choices,omitempty"`
	Devices          []string                       `json:"devices,omitempty"`
	Device           string                         `json:"device,omitempty"`
	WorkerBackend    string                         `json:"worker_backend,omitempty"`
	MergeFinal       *bool                          `json:"merge_final,omitempty"`
	SubtaskMergeMode collaboration.SubtaskMergeMode `json:"subtask_merge_mode,omitempty"`
	ServiceInfo
	Caller             Caller                  `json:"caller"`
	OperationID        string                  `json:"operation_id"`
	Message            string                  `json:"message,omitempty"`
	Version            uint64                  `json:"version,omitempty"`
	Input              *collaborationSelection `json:"input,omitempty"`
	DeliveryMode       string                  `json:"delivery_mode,omitempty"`
	TargetBranch       string                  `json:"target_branch,omitempty"`
	Integration        taskapi.TaskRef         `json:"integration,omitempty"`
	MaxParallelWorkers int                     `json:"max_parallel_workers,omitempty"`
}

func (m *roomManager) collaborationStartupPath(id string) string {
	return filepath.Join(m.store.dir, "collaboration-startups", id+".json")
}

// A missing flag or different launch ID cannot bypass a human card already
// attached to this exact source request. Cancellation ends that original intent.
func (m *roomManager) checkCollaborationStartupIntentLocked(req collaborationCreateRequest) error {
	startups, err := m.collaborationStartupsLocked(req.Source, req.Caller.ID)
	if err != nil {
		return err
	}
	for _, s := range startups {
		if s.SourceSeq != req.SourceSeq || s.Initial.Root != req.Root {
			continue
		}
		if req.Root.Provider == "builtin" && s.Status == "waiting" && s.ID != req.CreateID && req.CodePolicy != nil && req.CodePolicy.Publication != nil && s.Selection.CodePolicy.Publication.Version < req.CodePolicy.Publication.Version {
			continue
		}
		if s.ID != req.CreateID || s.Status == "waiting" || s.Status == "cancelled" {
			return &requestDiagnostic{cause: ErrConflict, Reason: "startup_confirmation_required", Outcome: "not_applied", OperationID: s.ID, Message: "请在原协作启动卡片中确认交付范围；取消后需要新的明确启动请求。", Hint: "Use the original startup card. Do not change IDs, omit confirm_start or set start_immediately to bypass the human decision."}
		}
		if s.WorkerBackend == "codex" && (s.CodexHost != codexHost() || s.CodexModel != codex.Model) {
			return invalidField("worker_backend", "本机 Codex 执行环境已变化，请恢复原服务机器、运行账号和受管模型。")
		}
		if s.WorkerBackend == "remote" && !reflect.DeepEqual(s.Devices, req.devices) {
			return ErrIdentity
		}
		if s.WorkerBackend != req.workerBackend {
			return ErrConflict
		}
		if err := m.checkCollaborationStartupOwnerLocked(s); err != nil {
			return err
		}
	}
	return nil
}

func (m *roomManager) checkCollaborationStartupOwnerLocked(s collaborationStartup) error {
	svc, _ := m.runtimeServiceLocked(s.RoomIdentity)
	if svc == nil {
		return ErrIdentity
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		return err
	}
	for _, member := range state.Members {
		if member.AgentID == s.AgentID && member.MembershipID == s.MembershipID && member.Participation != ParticipationWorker {
			return nil
		}
	}
	return ErrIdentity
}
func (m *roomManager) readCollaborationStartupLocked(id string) (collaborationStartup, error) {
	var s collaborationStartup
	if !safeMembershipID(id) {
		return s, ErrRequest
	}
	if err := m.store.check(false); err != nil {
		return s, err
	}
	info, err := os.Lstat(m.collaborationStartupPath(id))
	if err != nil {
		return s, err
	}
	if !info.Mode().IsRegular() {
		return s, ErrInvalid
	}
	if err := readSnapshot(m.collaborationStartupPath(id), &s, 512<<10); err != nil {
		return s, err
	}
	if s.Remote != nil {
		if len(s.Devices) != 0 {
			return s, ErrInvalid
		}
		s.Devices = []remoteDevice{*s.Remote}
		s.Remote = nil
	}
	if !validInteractionMessage(s.Message) || s.validateMergeFormat() != nil || s.ID != id || s.Version == 0 || s.SourceSeq == 0 || s.CreatedAt.IsZero() || s.SourceAuthor.Kind != "human" || !validText(s.SourceAuthor.ID) || !safeMembershipID(s.MembershipID) || s.Initial.Source != s.RoomIdentity || s.Initial.SourceSeq != s.SourceSeq || s.Selection.Source != s.RoomIdentity || s.Selection.SourceSeq != s.SourceSeq {
		return s, ErrInvalid
	}
	if s.Initial.Root.Provider == "builtin" {
		if _, err := collaborationCodePreflight(s.Initial, s.SourceAuthor.ID); err != nil || s.Initial.CodePolicy.Authorization.MergeFinal {
			return s, ErrIdentity
		}
		expected := *s.Initial.CodePolicy
		if s.Status == "accepted" || s.Status == "completed" {
			if s.Selection.CodePolicy == nil {
				return s, ErrIdentity
			}
			expected.Authorization.MergeFinal = s.Selection.CodePolicy.Authorization.MergeFinal
		}
		if _, err := collaborationCodePreflight(s.Selection, s.SourceAuthor.ID); err != nil || !reflect.DeepEqual(s.Selection.CodePolicy, &expected) {
			return s, ErrIdentity
		}
	}
	if s.Selection.Root != s.Initial.Root || s.Selection.PlatformID != s.Initial.PlatformID || s.Selection.PlatformVersion != s.Initial.PlatformVersion {
		return s, ErrIdentity
	}
	switch s.Status {
	case "waiting", "accepted", "cancelled", "completed":
	default:
		return s, ErrInvalid
	}
	return s, nil
}

func (s collaborationStartup) validateMergeFormat() error {
	if s.WorkerBackend != "" && s.WorkerBackend != "dsh" && s.WorkerBackend != "codex" && s.WorkerBackend != "remote" {
		return ErrInvalid
	}
	if s.WorkerBackend == "codex" && (s.CodexModel == "" || s.Schema != 2 || s.Selection.TeamID != "" || s.Selection.CodePolicy == nil || s.Selection.MaxParallelWorkers != 1 || s.Status == "waiting" || s.Status == "cancelled") {
		return ErrInvalid
	}
	if s.WorkerBackend == "remote" && (s.Schema != 2 || len(s.Devices) == 0 || len(deviceHosts(s.Devices)) != len(s.Devices) || s.Selection.TeamID != "" || s.Selection.CodePolicy == nil || s.Selection.MaxParallelWorkers < 1 || s.Selection.MaxParallelWorkers > remoteLimit(s.Devices) || s.Selection.SubtaskMergeMode != collaboration.SubtaskMergeLeadReview || s.Status == "waiting" || s.Status == "cancelled") {
		return ErrInvalid
	}
	if s.Schema != 1 && s.Schema != 2 {
		return ErrVersion
	}
	for _, in := range []collaborationSelection{s.Initial, s.Selection} {
		if _, err := collaborationMergeModeInput(in); err != nil {
			return err
		}
		if s.Schema == 1 && (in.SubtaskMergeMode != "" || in.CodePolicy != nil && in.CodePolicy.Version != 1) {
			return ErrVersion
		}
	}
	if s.Schema == 2 && (s.Selection.DeliveryMode == "" || s.Selection.DeliveryMode == "code" && !s.Selection.SubtaskMergeMode.Valid()) {
		return ErrInvalid
	}
	return nil
}

func (m *roomManager) saveCollaborationStartupLocked(s collaborationStartup) error {
	if !validInteractionMessage(s.Message) {
		return ErrRequest
	}
	if err := s.validateMergeFormat(); err != nil {
		return err
	}
	if err := m.store.check(true); err != nil {
		return err
	}
	if err := m.store.save(m.collaborationStartupPath(s.ID), s, 512<<10); err != nil {
		return err
	}
	m.invalidateRoomLocked("interactions", s.MemberIdentity)
	return nil
}
func (m *roomManager) collaborationStartupsLocked(room RoomIdentity, humanID string) ([]collaborationStartup, error) {
	entries, err := os.ReadDir(filepath.Dir(m.collaborationStartupPath("unused")))
	if errors.Is(err, os.ErrNotExist) {
		return []collaborationStartup{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(entries) > 1000 {
		return nil, ErrCapacity
	}
	result := []collaborationStartup{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		s, err := m.readCollaborationStartupLocked(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		if s.RoomIdentity == room && (humanID == "" || s.SourceAuthor.ID == humanID) {
			result = append(result, s)
		}
	}
	return result, nil
}

// Run before remote reads and again at publication. A new sidebar operation
// may refer to the same human request as a card prepared from the original URL.
func (m *roomManager) existingStartupLocked(req collaborationConversationRequest, human Caller, in collaborationSelection) (any, error) {
	old, err := m.readCollaborationStartupLocked(req.OperationID)
	if err == nil {
		if old.SourceAuthor != human.Author || old.RoomIdentity != in.Source || !reflect.DeepEqual(old.Initial, in) || old.Message != req.Message {
			return nil, ErrConflict
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if req.linkedTask == nil {
			return nil, m.checkCollaborationStartupIntentLocked(collaborationCreateRequest{CreateID: req.OperationID, Caller: human, collaborationSelection: in})
		}
		cards, e := m.collaborationStartupsLocked(in.Source, human.ID)
		if e != nil {
			return nil, e
		}
		for _, card := range cards {
			if card.SourceSeq == in.SourceSeq && card.Initial.Root == in.Root {
				old = card
				break
			}
		}
		if old.ID == "" {
			return nil, nil
		}
	} else {
		return nil, err
	}
	if req.linkedTask != nil {
		if old.Status == "cancelled" {
			return nil, conflictReason("source_seq", "该请求已取消，请在会话中发送新的启动请求。", "")
		}
		if old.Initial.PlatformID != in.PlatformID || old.Initial.PlatformVersion != in.PlatformVersion || old.AccountBinding != req.linkedTask.Binding {
			return nil, conflictReason("platform_id", "原启动卡的账号或连接版本与当前连接不一致，请核对原卡。", "")
		}
	}
	return old, nil
}

func (m *roomManager) prepareCollaborationStartup(ctx context.Context, req collaborationConversationRequest, human Caller) (any, error) {
	if !validInteractionMessage(req.Message) {
		return nil, ErrRequest
	}
	in := req.Input
	in.Source = req.RoomIdentity
	if _, err := collaborationMergeModeInput(in); err != nil {
		return nil, err
	}
	m.mu.Lock()
	err := m.checkCollaborationHuman(m.epoch, human)
	if err == nil {
		err = m.checkCollaborationSource(collaborationCreateRequest{Caller: human, collaborationSelection: in})
	}
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if old, e := m.existingStartupLocked(req, human, in); e != nil || old != nil {
		m.mu.Unlock()
		return old, e
	}
	if err := m.checkCollaborationLaunchIntent(collaborationCreateRequest{CreateID: req.OperationID, Caller: human, collaborationSelection: in}); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	_, _, found, err := m.readCollaborationCreate(req.OperationID)
	if err != nil || found {
		m.mu.Unlock()
		if err == nil {
			err = ErrConflict
		}
		return nil, err
	}
	var binding, accountName string
	if in.Root.Provider != "builtin" {
		a, _, e := m.resolvePlatformAccountLocked(in.Source, in.PlatformID, in.Root.Provider)
		if e != nil {
			m.mu.Unlock()
			return nil, e
		}
		if a.PlatformVersion != in.PlatformVersion || req.linkedTask != nil && req.linkedTask.Binding != taskLinkBinding(a) {
			m.mu.Unlock()
			return nil, ErrConflict
		}
		binding = taskLinkBinding(a)
		accountName = a.Username
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	snapshot, err := svc.store.LoadRoom()
	owner := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	if req.Caller.Kind == "human" && err == nil {
		for _, member := range snapshot.Members {
			if member.Participation != ParticipationWorker {
				owner.AgentID, owner.MembershipID = member.AgentID, member.MembershipID
				break
			}
		}
	}
	epoch := m.epoch
	m.mu.Unlock()
	if err != nil || !safeMembershipID(owner.MembershipID) {
		return nil, ErrIdentity
	}
	var preview collaborationPreviewView
	selection := in
	if in.Root.Provider == "builtin" {
		if in.CodePolicy == nil || in.CodePolicy.Authorization.MergeFinal {
			return nil, ErrIdentity
		}
		if _, err := collaborationCodePreflight(in, human.ID); err != nil {
			return nil, err
		}
		if in.Integration.NativeID == localtasks.IntegrationID {
			return nil, invalidField("integration", "请省略集成任务，由 TeamX 根据计划确定。未启动。")
		}
		o, final, e := m.previewCodeTasks(ctx, in, human, epoch)
		if e != nil {
			return nil, e
		}
		if e = collaboration.CheckCodeIntegration(in.Root, final, o); e != nil {
			return nil, invalidField("integration", e.Error()+"。未启动，请省略集成任务由 TeamX 集成，或按实际需要修订依赖。")
		}
		selection.Integration = final
		preview.Tasks = m.builtinStartupTasks(o)
	} else {
		value, err := m.collaborationPreview(ctx, collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.RoomIdentity, ServiceEpoch: epoch, Caller: human}, PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion, Root: in.Root})
		if err != nil {
			return nil, err
		}
		preview = value.(collaborationPreviewView)
	}
	selection.ConfirmStart = false
	if selection.Integration == (taskapi.TaskRef{}) {
		selection.Integration = defaultCollaborationIntegration(preview.Tasks)
	}
	if selection.MaxParallelWorkers == 0 {
		selection.MaxParallelWorkers = collaboration.DefaultParallelWorkers
	}
	if selection.DeliveryMode == "" {
		if source, ok := m.platformCatalog.TaskSource(in.Root.Provider); ok && source.DefaultCodeBindings != nil {
			selection.DeliveryMode = "code"
		} else {
			selection.DeliveryMode = "task_branch"
		}
	}
	if selection.TargetBranch == "" && selection.DeliveryMode == "code" {
		selection.TargetBranch = preview.Repository.Branch
	}
	if selection.CodePolicy != nil {
		selection.DeliveryMode = "code"
		selection.TargetBranch = selection.CodePolicy.Target.Name
	}
	if selection.DeliveryMode == "code" {
		mode, err := collaborationMergeModeInput(selection)
		if err != nil {
			return nil, err
		}
		selection.SubtaskMergeMode = mode
	}
	s := collaborationStartup{AccountName: accountName, AccountBinding: binding, TaskInput: req.taskInput, Schema: 2, MemberIdentity: owner, ID: req.OperationID, Message: req.Message, SourceAuthor: human.Author, SourceSeq: in.SourceSeq, CreatedAt: time.Now().UTC(), Version: 1, Status: "waiting", Initial: in, Selection: selection, Tasks: preview.Tasks}
	if selection.TeamID == "" && m.offersCodex() {
		s.CodexModel, s.CodexHost = codex.Model, codexHost()
	}
	if resolved, e := m.resolveCollaborationDefaults(ctx, selection, human, epoch); e == nil && resolved.CodePolicy != nil {
		report, e := m.inspectCollaborationCode(ctx, resolved, human, epoch)
		if e == nil {
			s.Preflight = &report
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(epoch, human); err != nil {
		return nil, err
	}
	if err := m.checkStartupAccountLocked(s); err != nil {
		return nil, err
	}
	if req.linkedTask != nil {
		owner, err := m.taskSetOwnerLocked(ctx, &taskSetRequest{ServiceInfo: req.ServiceInfo, Caller: human})
		if err != nil {
			return nil, err
		}
		f, err := m.loadTaskLinks(owner)
		i := f.find(req.linkedTask.LinkID)
		if err != nil || i < 0 || f.Links[i].Revision != req.linkedTask.ExpectedRevision {
			return nil, ErrIdentity
		}
	}
	if old, e := m.existingStartupLocked(req, human, in); e != nil || old != nil {
		return old, e
	}
	if err := m.checkCollaborationLaunchIntent(collaborationCreateRequest{CreateID: req.OperationID, Caller: human, collaborationSelection: in}); err != nil {
		return nil, err
	}
	if err := m.checkBuiltinStartup(selection, s.ID, human, req.RoomIdentity); err != nil {
		return nil, err
	}
	if err := m.saveCollaborationStartupLocked(s); err != nil {
		return nil, err
	}
	return s, nil
}

func (m *roomManager) controlCollaborationStartup(ctx context.Context, req collaborationStartupRequest, action string) (any, error) {
	if req.Device != "" {
		if req.Devices != nil {
			return nil, ErrRequest
		}
		req.Devices = []string{req.Device}
	}
	if (req.Devices != nil || req.DeviceChoices != nil) && req.WorkerBackend != "remote" {
		return nil, ErrRequest
	}
	if (req.WorkerBackend != "" || req.MergeFinal != nil) && action != "startup-confirm" {
		return nil, ErrRequest
	}
	if !validInteractionMessage(req.Message) || action != "startup" && req.Message != "" {
		return nil, ErrRequest
	}
	m.mu.Lock()
	err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if action == "startup" {
		m.mu.Unlock()
		if req.Input == nil || req.Input.Source != (RoomIdentity{}) && req.Input.Source != req.RoomIdentity {
			return nil, ErrRequest
		}
		in := *req.Input
		in.Source = req.RoomIdentity
		launch := collaborationConversationRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.OperationID, Message: req.Message, Input: in}
		if old, e := m.resolveTaskRequest(ctx, &launch, req.Caller, req.ServiceEpoch); e != nil || old != nil {
			return old, e
		}
		return m.prepareCollaborationStartup(ctx, launch, req.Caller)
	}
	s, err := m.readCollaborationStartupLocked(req.OperationID)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if s.RoomIdentity != req.RoomIdentity || s.SourceAuthor != req.Caller.Author {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	if req.WorkerBackend == "remote" || s.WorkerBackend == "remote" {
		if !m.workerOwner(req.Caller.ID) {
			m.mu.Unlock()
			return nil, ErrIdentity
		}
		if s.Status == "waiting" {
			s.Devices = m.remoteDevices(s.Selection.remoteRepository(), m.workers.hosts())
		}
	}
	var selected map[string]string
	if req.WorkerBackend == "remote" {
		offered := deviceHosts(s.Devices)
		for _, d := range s.Devices {
			if !d.Choice.valid() || d.Model != d.Choice.effective().Model {
				delete(offered, d.ID)
			}
		}
		selected = map[string]string{}
		for _, id := range req.Devices {
			if offered[id] != "" {
				selected[id] = offered[id]
			}
		}
		for id := range req.DeviceChoices {
			if selected[id] == "" {
				m.mu.Unlock()
				return nil, ErrIdentity
			}
		}
		for _, d := range s.Devices {
			if selected[d.ID] != "" && req.DeviceChoices[d.ID] != d.Choice {
				m.mu.Unlock()
				return nil, conflictReason("devices", "设备模型或推理强度与确认内容不符。", "请刷新启动卡并重新核对所选设备。")
			}
		}
		if len(selected) == 0 || len(selected) != len(req.Devices) || s.Status != "waiting" && len(selected) != len(s.Devices) {
			m.mu.Unlock()
			return nil, ErrIdentity
		}
	}
	if req.WorkerBackend != "" && s.Status != "waiting" && req.WorkerBackend != s.WorkerBackend {
		m.mu.Unlock()
		return nil, ErrConflict
	}
	if s.Status == "cancelled" || s.Status == "completed" {
		m.mu.Unlock()
		return s, nil
	}
	if req.Input != nil || req.Version != s.Version {
		m.mu.Unlock()
		return nil, ErrConflict
	}
	if action == "startup-cancel" {
		if s.Status != "waiting" {
			m.mu.Unlock()
			return nil, ErrConflict
		}
		s.Status = "cancelled"
		s.Version++
		err = m.saveCollaborationStartupLocked(s)
		m.mu.Unlock()
		return s, err
	}
	if action != "startup-confirm" {
		m.mu.Unlock()
		return nil, ErrRequest
	}
	if err := m.checkCollaborationSource(collaborationCreateRequest{Caller: req.Caller, collaborationSelection: s.Selection}); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	svc, _ := m.runtimeServiceLocked(s.RoomIdentity)
	snapshot, err := svc.store.LoadRoom()
	available := false
	for _, member := range snapshot.Members {
		if member.AgentID == s.AgentID && member.MembershipID == s.MembershipID && member.Participation != ParticipationWorker {
			available = true
		}
	}
	if err != nil || !available {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	selection := s.Selection
	if req.SubtaskMergeMode != "" && (!req.SubtaskMergeMode.Valid() || s.Schema == 1 && req.SubtaskMergeMode != collaboration.SubtaskMergeLeadReview) {
		m.mu.Unlock()
		return nil, invalidField("subtask_merge_mode", "旧启动卡片仅支持评审后合入；新卡片可选择 auto 或 lead_review。")
	}
	if s.Status == "waiting" {
		if err := m.checkStartupAccountLocked(s); err != nil {
			m.mu.Unlock()
			return nil, err
		}
		if selection.CodePolicy != nil && (req.DeliveryMode != "" && req.DeliveryMode != "code" || req.TargetBranch != selection.CodePolicy.Target.Name) {
			m.mu.Unlock()
			return nil, ErrConflict
		}
		if req.DeliveryMode != "" {
			selection.DeliveryMode = req.DeliveryMode
		}
		if s.Schema == 2 {
			if req.SubtaskMergeMode != "" {
				selection.SubtaskMergeMode = req.SubtaskMergeMode
			} else if selection.DeliveryMode != "code" {
				selection.SubtaskMergeMode = ""
			}
			if selection.DeliveryMode == "code" {
				mode, err := collaborationMergeModeInput(selection)
				if err != nil {
					m.mu.Unlock()
					return nil, err
				}
				selection.SubtaskMergeMode = mode
			}
		} else if req.SubtaskMergeMode != "" && selection.DeliveryMode != "code" {
			m.mu.Unlock()
			return nil, ErrRequest
		}
		selection.TargetBranch = req.TargetBranch
		if selection.Root.Provider == "builtin" && (selection.Integration == (taskapi.TaskRef{}) || req.Integration != (taskapi.TaskRef{}) && req.Integration != selection.Integration) {
			m.mu.Unlock()
			return nil, conflictReason("integration", "集成范围与启动卡不一致，未启动。", "请核对原卡，旧卡缺少最终任务时请取消后重新准备。")
		}
		if req.Integration != (taskapi.TaskRef{}) {
			selection.Integration = req.Integration
		}
		if req.MaxParallelWorkers != 0 {
			selection.MaxParallelWorkers = req.MaxParallelWorkers
		}
		switch req.WorkerBackend {
		case "", "dsh":
			if s.CodexModel != "" {
				s.WorkerBackend = "dsh"
			}
		case "remote":
			devices := m.remoteDevices(selection.remoteRepository(), selected)
			valid := len(devices) == len(selected)
			for _, d := range devices {
				valid = valid && d.Online && !d.Paused && d.Choice == req.DeviceChoices[d.ID]
			}
			if s.Schema != 2 || selection.TeamID != "" || selection.DeliveryMode != "code" || !valid || selection.MaxParallelWorkers > remoteLimit(devices) || selection.SubtaskMergeMode != collaboration.SubtaskMergeLeadReview {
				m.mu.Unlock()
				return nil, invalidField("worker_backend", "请确认所选设备均在线、未暂停派工且预检通过，选择代码开发和 Lead 评审后合入，并发不能超过所选设备总上限。尚未派发。")
			}
			s.Devices = devices
			s.WorkerBackend = "remote"
		case "codex":
			if s.Schema != 2 || s.CodexModel == "" || selection.TeamID != "" || selection.DeliveryMode != "code" || selection.MaxParallelWorkers != 1 {
				m.mu.Unlock()
				return nil, invalidField("worker_backend", "未派发任务。本机 Codex 仅适用于已启用的内置代码协作，请选择代码开发并将并发设为 1。")
			}
			s.WorkerBackend = "codex"
		default:
			m.mu.Unlock()
			return nil, invalidField("worker_backend", "未知执行后端，请使用卡片提供的选项。")
		}
		if selection.Integration == (taskapi.TaskRef{}) || selection.MaxParallelWorkers < 1 || selection.MaxParallelWorkers > collaboration.MaxParallelWorkers || !validCollaborationTarget(selection.TargetBranch) {
			m.mu.Unlock()
			return nil, ErrRequest
		}
		eligible := false
		for _, t := range s.Tasks {
			if t.Ref == selection.Integration && t.Kind != "epic" {
				eligible = true
			}
		}
		if !eligible {
			m.mu.Unlock()
			return nil, ErrRequest
		}
	} else if req.SubtaskMergeMode != "" && req.SubtaskMergeMode != selection.SubtaskMergeMode && !(s.Schema == 1 && req.SubtaskMergeMode == collaboration.SubtaskMergeLeadReview && selection.DeliveryMode == "code") || req.DeliveryMode != "" && req.DeliveryMode != selection.DeliveryMode || req.TargetBranch != selection.TargetBranch || req.Integration != (taskapi.TaskRef{}) && req.Integration != selection.Integration || req.MaxParallelWorkers != 0 && req.MaxParallelWorkers != selection.MaxParallelWorkers {
		m.mu.Unlock()
		return nil, ErrConflict
	}
	if req.MergeFinal != nil {
		if s.Schema != 2 || selection.DeliveryMode != "code" || *req.MergeFinal && selection.TargetBranch == "" {
			m.mu.Unlock()
			return nil, ErrRequest
		}
		if selection.Root.Provider == "builtin" && s.Status == "waiting" {
			p := *selection.CodePolicy
			p.Authorization.MergeFinal = *req.MergeFinal
			selection.CodePolicy = &p
		}
		if selection.CodePolicy != nil && selection.CodePolicy.Authorization.MergeFinal != *req.MergeFinal {
			m.mu.Unlock()
			return nil, ErrConflict
		}
	}
	m.mu.Unlock()
	resolved, err := m.resolveCollaborationDefaults(ctx, selection, req.Caller, req.ServiceEpoch)
	if err != nil {
		return nil, err
	}
	if err := m.checkBuiltinStartup(resolved, s.ID, req.Caller, req.RoomIdentity); err != nil {
		return nil, err
	}
	// Only a human confirmation can grant the newly resolved target. Existing
	// policies (including accepted retries) already own their authorization.
	if req.MergeFinal != nil && selection.CodePolicy == nil {
		if resolved.CodePolicy == nil || resolved.CodePolicy.Target.Name != selection.TargetBranch && *req.MergeFinal {
			return nil, ErrConflict
		}
		resolved.CodePolicy.Authorization.MergeFinal = *req.MergeFinal
	}
	if s.Schema == 1 && selection.CodePolicy == nil && resolved.CodePolicy != nil {
		// This is the original strict intent, not a new-mode launch. Keep its
		// saved selection readable as schema 1 and never rewrite an old policy.
		resolved.CodePolicy.Version = 1
		resolved.CodePolicy.SubtaskMergeMode = ""
	}
	// Reuse the code preflight observation. Other delivery modes must
	// independently verify the same scope before accepting the human choice.
	var observation taskapi.Observation
	var blocked error
	recheck := s.Status == "waiting" && s.AccountBinding != ""
	if resolved.CodePolicy != nil {
		report, o, e := m.inspectCollaborationCodeScope(ctx, resolved, req.Caller, req.ServiceEpoch)
		if e != nil {
			return nil, e
		}
		observation = o
		blocked = report.Check()
		s.Preflight = &report
	} else {
		s.Preflight = nil
		if recheck {
			observation, err = m.previewTasks(ctx, selection, req.Caller, req.ServiceEpoch, accountQueryPolicy{ValidAccount: func(a platform.AccountSnapshot) bool { return taskLinkBinding(a) == s.AccountBinding }})
			if err != nil {
				return nil, err
			}
		}
	}
	if resolved.Root.Provider == "builtin" && s.Status == "waiting" && blocked == nil && !reflect.DeepEqual(s.Tasks, m.builtinStartupTasks(observation)) {
		return nil, conflictReason("task_set", "执行范围与启动卡不一致，未启动。", "请取消旧卡并重新准备。")
	}
	var updated []collaborationTaskView
	var change string
	if recheck {
		updated, err = m.projectTaskScope(selection.Root, observation)
		if err != nil {
			if blocked != nil {
				return nil, blocked
			}
			return nil, err
		}
		change = startupScopeChange(s.Tasks, updated)
	}
	if change == "" {
		if blocked != nil {
			return nil, blocked
		}
		if s.WorkerBackend == "codex" && s.Status == "waiting" {
			if err := m.preflightCodex(ctx, s); err != nil {
				return nil, err
			}
		}
	}
	m.mu.Lock()
	current, err := m.readCollaborationStartupLocked(s.ID)
	if err == nil && (current.Version != s.Version || current.Status != s.Status) {
		err = ErrConflict
	}
	if err == nil {
		err = m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	}
	if err == nil {
		err = m.checkCollaborationStartupOwnerLocked(s)
	}
	if err == nil && s.WorkerBackend == "remote" && !m.workerOwner(s.SourceAuthor.ID) {
		err = ErrIdentity
	}
	if err == nil && s.Status == "waiting" {
		err = m.checkStartupAccountLocked(s)
	}
	if err == nil && change != "" {
		defer m.mu.Unlock()
		current.Tasks = updated
		current.Selection.Integration = defaultCollaborationIntegration(updated)
		current.Preflight = nil
		current.Blocker = "任务范围已变化（" + change + "）。尚未启动，请核对任务和集成选择后重新确认。"
		current.Version++
		if err := m.saveCollaborationStartupLocked(current); err != nil {
			return nil, err
		}
		return current, blocked
	}
	if err == nil && s.Status == "waiting" {
		s.Blocker = ""
		s.Selection = resolved
		s.Status = "accepted"
		s.Version++
		err = m.saveCollaborationStartupLocked(s)
	}
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	result, launchErr := m.launchCollaborationFromSource(ctx, collaborationConversationRequest{ServiceInfo: req.ServiceInfo, OperationID: s.ID, Input: s.Selection}, req.Caller, req.ServiceEpoch)
	m.mu.Lock()
	defer m.mu.Unlock()
	latest, readErr := m.readCollaborationStartupLocked(s.ID)
	if readErr != nil {
		return nil, readErr
	}
	if latest.Status == "completed" {
		return latest, nil
	}
	s = latest
	if launch, ok := result.(collaborationLaunchView); ok {
		s.Launch = &launch
		if launch.Status == "dispatch_enabled" {
			s.Status = "completed"
		}
	}
	var failed *collaborationLaunchError
	if errors.As(launchErr, &failed) {
		s.Launch = &failed.Launch
	}
	if launchErr != nil {
		s.Blocker = "启动尚未完成，请核对原启动记录后继续同一操作。"
	} else {
		s.Blocker = ""
	}
	s.Version++
	if err := m.saveCollaborationStartupLocked(s); err != nil {
		return nil, err
	}
	return s, nil
}

func (m *roomManager) checkStartupAccountLocked(s collaborationStartup) error {
	if s.AccountBinding == "" {
		return nil
	}
	in := s.Initial
	a, _, err := m.resolvePlatformAccountLocked(in.Source, in.PlatformID, in.Root.Provider)
	if err != nil || a.PlatformVersion != in.PlatformVersion || taskLinkBinding(a) != s.AccountBinding {
		return conflictReason("platform_id", "启动卡的账号或连接版本已变化。尚未启动，请恢复原连接，或取消后用新请求重新确认。", "")
	}
	return nil
}

// Compare by complete reference, independently of platform list order.
func startupScopeChange(before, after []collaborationTaskView) string {
	old := make(map[taskapi.TaskRef]collaborationTaskView, len(before))
	for _, t := range before {
		old[t.Ref] = t
	}
	var changes []string
	for _, t := range after {
		if prev, ok := old[t.Ref]; !ok {
			changes = append(changes, "新增 #"+t.Ref.NativeID)
		} else if !reflect.DeepEqual(prev, t) {
			changes = append(changes, "更新 #"+t.Ref.NativeID)
		}
		delete(old, t.Ref)
	}
	for _, t := range before {
		if _, ok := old[t.Ref]; ok {
			changes = append(changes, "移除 #"+t.Ref.NativeID)
		}
	}
	return strings.Join(changes, "、")
}

func (m *roomManager) builtinStartupTasks(o taskapi.Observation) []collaborationTaskView {
	var tasks []collaborationTaskView
	for _, t := range o.Tasks {
		v := m.collaborationTaskProjection(t)
		// The card links to the immutable package instead of copying its contents.
		v.Body, v.Acceptance, v.DesignDoc = "", "", ""
		tasks = append(tasks, v)
	}

	return tasks
}

// The version may have changed during repository preflight. Check again
// before publishing the card and before accepting it, without reserving.
func (m *roomManager) checkBuiltinStartup(resolved collaborationSelection, id string, human Caller, source RoomIdentity) error {
	if resolved.Root.Provider == "builtin" {
		v, e := builtinVersion(resolved.Root, resolved.CodePolicy)
		if e != nil || v.Owner.Human != human.ID || v.Owner.RoomIdentity != source || v.Owner.Space != m.collaborationSpaceID() || m.taskSets == nil {
			return ErrIdentity
		}
		if e = m.taskSets.CheckReservation(v, id); errors.Is(e, localtasks.ErrConflict) {
			return conflictReason("task_set", "任务集版本或执行状态已变化。", "请重新查看正文、附件和任务状态，再准备启动卡。")
		} else if e != nil {
			return e
		}
	}
	return nil
}
