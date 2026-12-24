package room

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Only immutable intent and frozen role configuration live in the Room config.
// Native facts remain remote; member operations are owned by the journal below.
type managedCollaboration struct {
	DeviceChoices  map[string]remoteChoice  `json:"device_choices,omitempty"`
	TaskAccount    string                   `json:"task_account_digest,omitempty"`
	Devices        map[string]string        `json:"devices,omitempty"`
	Device         string                   `json:"device,omitempty"`
	RemoteParallel bool                     `json:"remote_parallel,omitempty"`
	DeviceHost     string                   `json:"device_host,omitempty"`
	Request        collaborationSelection   `json:"request"`
	Definition     collaboration.Definition `json:"definition"`
	WorkerPresets  []managedMember          `json:"worker_presets"`
}

func (x *managedCollaboration) remote() bool { return x.Device != "" || len(x.Devices) > 0 }
func (x *managedCollaboration) deviceHosts() map[string]string {
	if x.Device != "" {
		return map[string]string{x.Device: x.DeviceHost}
	}
	return x.Devices
}
func (x *managedCollaboration) allowsDevice(id string) bool {
	if !x.remote() {
		return id == ""
	}
	return x.deviceHosts()[id] != ""
}

type collaborationSelection struct {
	TaskVersion        uint64                         `json:"task_version,omitempty"`
	TaskSet            string                         `json:"task_set,omitempty"`
	RepositoryURL      string                         `json:"repository_url,omitempty"`
	SubtaskMergeMode   collaboration.SubtaskMergeMode `json:"subtask_merge_mode,omitempty"`
	DeliveryMode       string                         `json:"delivery_mode,omitempty"`
	TargetBranch       string                         `json:"target_branch,omitempty"`
	ConfirmStart       bool                           `json:"confirm_start,omitempty"`
	CodePolicy         *collaboration.CodePolicy      `json:"code_policy,omitempty"`
	Source             RoomIdentity                   `json:"source"`
	SourceSeq          uint64                         `json:"source_seq"`
	TeamID             string                         `json:"team_id,omitempty"`
	LeadRole           string                         `json:"lead_role,omitempty"`
	WorkerRoles        []string                       `json:"worker_roles,omitempty"`
	Name               string                         `json:"name"`
	Root               taskapi.TaskRef                `json:"root"`
	Integration        taskapi.TaskRef                `json:"integration"`
	PlatformID         string                         `json:"platform_id"`
	PlatformVersion    uint64                         `json:"platform_version"`
	MaxParallelWorkers int                            `json:"max_parallel_workers"`
	BranchScope        []string                       `json:"branch_scope"`
	OperationScope     []string                       `json:"operation_scope"`
}

type collaborationCreateRequest struct {
	devices       []remoteDevice
	workerBackend string // only from the original accepted startup card
	ServiceEpoch  string `json:"service_epoch"`
	Caller        Caller `json:"caller"`
	CreateID      string `json:"create_id"`
	collaborationSelection
}

func (m *roomManager) checkCollaborationHuman(epoch string, caller Caller) error {
	if m.closing {
		return ErrClosing
	}
	if epoch != m.epoch || caller.Kind != "human" || !validText(caller.ID) || caller.MembershipID != "" {
		return ErrIdentity
	}
	return m.store.check(true)
}

func validateCollaborationConfig(e roomIndexEntry, c managedRoomConfig) error {
	if c.Collaboration == nil {
		if e.Selection.Collaboration || isCodeCollaborationConfig(c.Version) {
			return ErrInvalid
		}
		return nil // C1's native-input fixtures may use the version without orchestration.
	}
	x := c.Collaboration

	for id, choice := range x.DeviceChoices {
		if !x.remote() || !x.allowsDevice(id) || !choice.valid() {
			return ErrIdentity
		}
	}
	for id, host := range x.deviceHosts() {
		device, runtime := splitTarget(id)
		if !validWorkerID(device) || targetKey(device, runtime) != id || x.DeviceChoices[id].Runtime != runtime || host == "" {
			return ErrInvalid
		}
	}
	if x.RemoteParallel && !x.remote() || x.Device != "" && len(x.Devices) > 0 || (x.Device == "") != (x.DeviceHost == "") || x.remote() && (!codexPreset(x) || x.Request.SubtaskMergeMode != collaboration.SubtaskMergeLeadReview) {
		return ErrIdentity
	}
	expectedFormat := collaborationConfigVersion
	accountMatches := x.Request.PlatformID == x.Definition.PlatformID && x.Request.PlatformVersion == x.Definition.PlatformVersion
	if x.Definition.CodePolicy != nil {
		expectedFormat = codeCollaborationConfigVersion
		if x.Definition.Version == 2 && x.Definition.CodePolicy.Version == 1 {
			expectedFormat = legacyCodeCollaborationConfigVersion
		} else if x.Definition.Version == collaboration.LeadFinishDefinitionVersion {
			expectedFormat = leadFinishConfigVersion
		} else if x.Definition.Version != collaboration.CodeDefinitionVersion {
			return ErrVersion
		}
		if x.Request.TaskSet != "" || x.Request.TaskVersion != 0 || x.Request.RepositoryURL != "" {
			return ErrInvalid
		}
		if (x.Definition.Root.Provider == "builtin") != (x.Definition.CodePolicy.Version == collaboration.IndependentPolicyVersion) {
			return ErrVersion
		}
		if x.Definition.Root.Provider == "builtin" {
			if _, err := builtinVersion(x.Definition.Root, x.Definition.CodePolicy); err != nil {
				return err
			}
		}
		access := x.Definition.CodePolicy.Bindings.Task.Access
		accountMatches = x.Request.PlatformID == access.PlatformID && x.Request.PlatformVersion == access.PlatformVersion
	} else if x.Request.CodePolicy != nil || x.Request.SubtaskMergeMode != "" || x.Definition.Version != 0 || isCodeCollaborationConfig(c.Version) {
		return ErrVersion
	}
	if c.Version != expectedFormat {
		return ErrVersion
	}
	if !reflect.DeepEqual(x.Request.CodePolicy, x.Definition.CodePolicy) {
		return ErrIdentity
	}
	if x.Definition.CodePolicy != nil {
		if _, err := collaborationMergeModeInput(x.Request); err != nil || c.Version == legacyCodeCollaborationConfigVersion && x.Request.SubtaskMergeMode != "" {
			return ErrInvalid
		}
	}
	if !e.Selection.Collaboration || !isCollaborationConfig(c.Version) || c.IsDirect || x.Definition.Validate() != nil ||
		x.Definition.ID != e.CreateID || x.Definition.Lead.RoomIdentity != c.RoomIdentity || x.Request.TeamID != c.TeamID ||
		x.Request.Root != x.Definition.Root || x.Request.Integration != x.Definition.Integration ||
		x.Request.Source != x.Definition.Source || x.Request.SourceSeq != x.Definition.SourceSeq ||
		!accountMatches ||
		x.Request.MaxParallelWorkers != x.Definition.MaxParallelWorkers ||
		!reflect.DeepEqual(x.Request.BranchScope, x.Definition.BranchScope) || !reflect.DeepEqual(x.Request.OperationScope, x.Definition.OperationScope) ||
		len(x.WorkerPresets) == 0 || len(x.WorkerPresets) != len(x.Request.WorkerRoles) {
		return ErrInvalid
	}
	lead := false
	for _, member := range c.Members {
		if member.Participation == ParticipationLead {
			lead = MemberIdentity{RoomIdentity: c.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID} == x.Definition.Lead && member.AgentID == x.Request.LeadRole
		}
	}
	if !lead {
		return ErrIdentity
	}
	seen := map[string]bool{}
	for i, p := range x.WorkerPresets {
		switch p.Runner.Kind {
		case "", "dsh":
		case "codex":
			if !codexPreset(x) || !x.RemoteParallel && x.Definition.MaxParallelWorkers != 1 || !x.Definition.ManagedCommit || c.TeamID != "" || p.ModelSelection != nil || p.ComputerEnabled || len(p.ToolEnv) > 0 {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
		if seen[p.AgentID] || p.AgentID != x.Request.WorkerRoles[i] || !validText(p.Instructions) || p.Participation != ParticipationWorker || p.MembershipID != "" || p.Workspace != "" {
			return ErrInvalid
		}
		seen[p.AgentID] = true
	}
	return nil
}

// Read only the original catalog entry and frozen configuration. In particular,
// an initializing Room must not be completed just to inspect its receipt.
// Caller holds m.mu; no runtime or native adapter is consulted.
func (m *roomManager) readCollaborationCreate(createID string) (roomIndexEntry, managedRoomConfig, bool, error) {
	for _, e := range m.index.Rooms {
		if e.CreateID != createID {
			continue
		}
		c, err := m.readWorkspaceRoomConfig(e)
		if err != nil {
			return e, c, true, err
		}
		if !e.Selection.Collaboration || c.Collaboration == nil {
			return e, c, true, ErrConflict
		}
		return e, c, true, nil
	}
	return roomIndexEntry{}, managedRoomConfig{}, false, nil
}

// Retry still belongs to the original create owner. Only this path may finish
// initialization after checking the exact immutable request.
func (m *roomManager) collaborationCreateReceipt(req collaborationCreateRequest) (roomSummary, bool, error) {
	if err := m.checkCollaborationDeletedLaunch(req); err != nil {
		return roomSummary{}, true, err
	}
	e, c, found, err := m.readCollaborationCreate(req.CreateID)
	if !found || err != nil {
		return roomSummary{}, found, err
	}
	if !reflect.DeepEqual(c.Collaboration.Request, req.collaborationSelection) || e.Status == "deleting" {
		return roomSummary{}, true, ErrConflict
	}
	result, err := m.createPreparedRoom(e.Selection, func(roomSelection) (roomIndexEntry, error) { return roomIndexEntry{}, ErrConflict })
	return result, true, err
}

// Caller holds the original create lock. Only accepted create records in this
// Space count; names, defaults and other launch options cannot create new human
// intent. The exact-ID receipt above still owns immutable-input recovery.
func (m *roomManager) checkCollaborationLaunchIntent(req collaborationCreateRequest) error {
	var existing roomIndexEntry
	var saved managedRoomConfig
	count := 0
	for _, e := range m.index.Rooms {
		if !e.Selection.Collaboration {
			continue
		}
		c, err := m.readWorkspaceRoomConfig(e)
		if err != nil {
			return err
		}
		r := c.Collaboration.Request
		if r.Source == req.Source && r.SourceSeq == req.SourceSeq && r.PlatformID == req.PlatformID && r.Root == req.Root {
			existing, saved = e, c
			count++
		}
	}
	if count == 0 {
		return nil
	}
	diagnostic := &requestDiagnostic{cause: ErrConflict, Field: "create_id", Reason: "launch_intent_already_accepted",
		Message: "This human source message already has an accepted launch for this platform and task root; no new launch was created.",
		Hint:    "Read the original launch-status; resume only its exact ID and input under the original authorization. A different name or launch option does not authorize another launch."}
	var view collaborationLaunchView
	if count == 1 {
		var err error
		view, err = m.collaborationLaunchViewLocked(existing, saved)
		if err != nil {
			return err
		}
		diagnostic.OperationID = existing.CreateID
	} else {
		// Historical duplicates remain separate. Do not select a recovery owner.
		diagnostic.Reason = "multiple_launches_for_source"
		diagnostic.Hint = "Read launch-status --source-seq for this original message and inspect every candidate; do not choose, merge or delete automatically."
		view = collaborationLaunchView{LaunchID: req.CreateID, SourceSeq: req.SourceSeq, Status: "not_applied",
			Effects:    collaborationLaunchEffects{Lead: "not_started", Room: "not_started", Workspace: "not_started", Dispatch: "not_started"},
			Query:      collaborationLaunchStatusQuery{SourceSeq: req.SourceSeq},
			NextAction: diagnostic.Hint}
	}
	view.FailedStage = "launch_admission"
	return &collaborationLaunchError{cause: diagnostic, Launch: view}
}

func (m *roomManager) checkCollaborationSource(req collaborationCreateRequest) error {
	e, err := m.workspaceRoom(req.Source)
	if err != nil || e.Status != "ready" {
		return ErrIdentity
	}
	if m.roomBusyLocked(req.Source) {
		return ErrBusy
	}
	state, err := readPublishedRoom(m.roomDir(e.RoomID), e.RoomIdentity)
	if err != nil {
		return err
	}
	for _, msg := range state.Messages {
		if msg.Seq == req.SourceSeq && msg.ordinary() && msg.Author.Kind == "human" && msg.Author.ID == req.Caller.ID {
			return msg.checkLaunchSource()
		}
	}
	return ErrIdentity
}

func (m *roomManager) createCollaboration(ctx context.Context, req collaborationCreateRequest) (roomSummary, error) {
	if req.Root.Provider != "builtin" {
		return m.createCollaborationRoom(ctx, req)
	}
	// The accepted startup is the durable intent. Only that exact operation
	// may recover a reservation or bind an already-created Room after restart.
	m.mu.Lock()
	s, err := m.readCollaborationStartupLocked(req.CreateID)
	if err == nil {
		err = m.checkCollaborationDeletedLaunch(req)
	}
	if err == nil {
		err = m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	}
	if err == nil {
		err = m.checkCollaborationSource(req)
	}
	if err == nil {
		err = m.checkCollaborationStartupIntentLocked(req)
	}
	m.mu.Unlock()
	if err != nil {
		return roomSummary{}, err
	}
	if s.Status != "accepted" && s.Status != "completed" || s.SourceAuthor != req.Caller.Author || !reflect.DeepEqual(s.Selection, req.collaborationSelection) {
		return roomSummary{}, ErrIdentity
	}
	v, err := builtinVersion(req.Root, req.CodePolicy)
	if err != nil {
		return roomSummary{}, err
	}
	m.store.taskSetLife.RLock()
	defer m.store.taskSetLife.RUnlock()
	if err = m.taskSets.Reserve(v, req.CreateID); err != nil {
		return roomSummary{}, err
	}
	m.updates.markRoomIdentity("interactions", v.Owner.RoomIdentity)
	room, err := m.createCollaborationRoom(ctx, req)
	if err == nil {
		err = m.taskSets.Bind(v, req.CreateID, room.RoomIdentity)
		if err == nil {
			m.updates.markRoomIdentity("interactions", v.Owner.RoomIdentity)
		}
	}
	return room, err
}

func (m *roomManager) createCollaborationRoom(ctx context.Context, req collaborationCreateRequest) (roomSummary, error) {
	m.mu.Lock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		m.mu.Unlock()
		return roomSummary{}, err
	}
	// The deletion receipt authenticates its original source/human/sequence.
	// Recover it before interpreting changed defaults or launch options; deleted
	// targets must never enter new preparation, including through human create.
	if err := m.checkCollaborationDeletedLaunch(req); err != nil {
		m.mu.Unlock()
		return roomSummary{}, err
	}
	if req.ConfirmStart {
		m.mu.Unlock()
		return roomSummary{}, &requestDiagnostic{cause: ErrConflict, Reason: "startup_confirmation_required", Outcome: "not_applied", Message: "请先在源会话的协作启动卡片确认交付范围。", Hint: "Use collaboration launch with confirm_start=true, or the human startup card endpoint; create cannot skip confirmation."}
	}
	if err := m.checkCollaborationStartupIntentLocked(req); err != nil {
		m.mu.Unlock()
		return roomSummary{}, err
	}
	_, saved, found, savedErr := m.readCollaborationCreate(req.CreateID)
	historical := found && savedErr == nil && saved.Collaboration.Request.CodePolicy == nil && saved.Collaboration.Request.DeliveryMode == ""
	m.mu.Unlock()
	if savedErr != nil {
		return roomSummary{}, savedErr
	}
	if found {
		req.collaborationSelection = restoreCollaborationPolicyInput(req.collaborationSelection, saved.Collaboration.Request)
	}
	var resolveErr error
	if !historical {
		req.collaborationSelection, resolveErr = m.resolveCollaborationDefaults(ctx, req.collaborationSelection, req.Caller, req.ServiceEpoch)
	}
	if resolveErr != nil {
		return roomSummary{}, resolveErr
	}
	if req.CodePolicy != nil {
		m.mu.Lock()

		err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
		if err == nil {
			err = m.checkCollaborationSource(req)
		}
		if err == nil {
			err = m.checkCollaborationDeletedLaunch(req)
		}
		m.mu.Unlock()
		if err != nil {
			return roomSummary{}, err
		}
		report, err := m.inspectCollaborationCode(ctx, req.collaborationSelection, req.Caller, req.ServiceEpoch)
		if err != nil {
			return roomSummary{}, err
		}
		if err := report.Check(); err != nil {
			return roomSummary{}, err
		}
	}

	req.Name = strings.TrimSpace(req.Name)
	if req.TeamID == "" {
		if req.LeadRole != "" && req.LeadRole != collaborationLeadID && req.LeadRole != legacyCollaborationLeadID || len(req.WorkerRoles) > 0 && !slices.Equal(req.WorkerRoles, []string{collaborationWorkerID}) {
			return roomSummary{}, ErrRequest
		}
		leadID := collaborationLeadID
		// Replaying an accepted launch must keep its frozen member identity.
		if found && saved.Collaboration.Request.LeadRole == legacyCollaborationLeadID {
			leadID = legacyCollaborationLeadID
		}
		req.LeadRole, req.WorkerRoles = leadID, []string{collaborationWorkerID}
	}
	if len(req.BranchScope) == 0 {
		req.BranchScope = []string{"task/*"}
		if req.CodePolicy != nil {
			req.BranchScope = []string{req.CodePolicy.TaskBranchPrefix + "*"}
		}
	}
	if len(req.OperationScope) == 0 {
		req.OperationScope = []string{"publish-task-branch"}
		if req.CodePolicy != nil {
			req.OperationScope = []string{"code-workflow"}
		}
	}
	if req.CodePolicy != nil && !slices.Contains(req.OperationScope, "code-workflow") {
		return roomSummary{}, ErrRequest
	}
	if req.MaxParallelWorkers == 0 {
		req.MaxParallelWorkers = collaboration.DefaultParallelWorkers
	}
	if !safeMembershipID(req.CreateID) || req.CreateID == defaultAssistantCreateID || req.MaxParallelWorkers < 1 || req.MaxParallelWorkers > collaboration.MaxParallelWorkers || len(req.WorkerRoles) == 0 || len(req.WorkerRoles) > 31 {
		return roomSummary{}, ErrRequest
	}
	m.mu.Lock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		m.mu.Unlock()
		return roomSummary{}, err
	}
	if result, found, err := m.collaborationCreateReceipt(req); found {
		m.mu.Unlock()
		return result, err
	}
	if !m.collaborationProviderAvailable(req.repositoryProvider()) {
		m.mu.Unlock()
		return roomSummary{}, hostToolUnavailable("managed_repository")
	}
	if err := m.checkCollaborationSource(req); err != nil {
		m.mu.Unlock()
		return roomSummary{}, err
	}
	if err := m.checkCollaborationLaunchIntent(req); err != nil {
		m.mu.Unlock()
		return roomSummary{}, err
	}
	m.mu.Unlock()
	observation, _, err := m.previewCodeTasks(ctx, req.collaborationSelection, req.Caller, req.ServiceEpoch)
	if err != nil {
		return roomSummary{}, err
	}
	if !collaboration.CompleteTaskScope(req.Root, observation) {
		return roomSummary{}, ErrCapacity
	}
	if req.CodePolicy != nil {
		if err := collaboration.CheckCodeIntegration(req.Root, req.Integration, observation); err != nil {
			return roomSummary{}, &collaboration.CodePolicyUnsupported{Preflight: collaboration.CodePreflight{Missing: []string{err.Error()}}}
		}
	}
	workspace, version, err := m.collaborationPolicyWorkspace(req.collaborationSelection)
	if err != nil {
		return roomSummary{}, err
	}
	_, repository, err := m.collaborationWorkspacePreflight(ctx, req.Source, workspace, version)
	if err != nil {
		return roomSummary{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return roomSummary{}, err
	}
	if result, found, err := m.collaborationCreateReceipt(req); found {
		return result, err
	}
	if err := m.checkCollaborationSource(req); err != nil {
		return roomSummary{}, err
	}
	if err := m.checkCollaborationLaunchIntent(req); err != nil {
		return roomSummary{}, err
	}
	if err := m.checkCollaborationStartupIntentLocked(req); err != nil {
		return roomSummary{}, err
	}
	if m.busy {
		return roomSummary{}, ErrBusy
	}
	if err := m.checkProjectPlatformLocked(repository); err != nil {
		return roomSummary{}, err
	}
	var taskAccount string
	if req.Root.Provider != "builtin" {
		a, _, err := m.resolvePlatformAccountLocked(req.Source, req.PlatformID, req.Root.Provider)
		if err != nil {
			return roomSummary{}, err
		}
		if a.PlatformVersion != req.PlatformVersion || a.Identity.Instance != req.Root.Instance {
			return roomSummary{}, ErrConflict
		}
		if a.Identity.Valid() {
			taskAccount = taskLinkDigest(a.Identity)
		}
		// The platform may change between acceptance and this final observation.
		if card, err := m.readCollaborationStartupLocked(req.CreateID); err == nil {
			if card.AccountBinding != "" {
				tasks, err := m.projectTaskScope(req.Root, observation)
				if err != nil {
					return roomSummary{}, err
				}
				if card.AccountBinding != taskLinkBinding(a) || startupScopeChange(card.Tasks, tasks) != "" {
					return roomSummary{}, conflictReason("root", "账号或任务范围在确认后发生变化，未创建协作。请核对原启动记录。", "")
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return roomSummary{}, err
		}
	}
	selection := roomSelection{TeamID: req.TeamID, CreateID: req.CreateID, Name: req.Name, Collaboration: true}
	return m.createPreparedRoom(selection, func(s roomSelection) (roomIndexEntry, error) {
		var e roomIndexEntry
		var err error
		if s.TeamID == "" {
			name := "协作开发"
			for _, task := range observation.Tasks {
				if task.Ref == req.Root && validText(task.Title) && len(task.Title) <= 256 {
					name = task.Title
				}
			}
			e, err = m.prepareRoomConfiguration(s, name, "在这里和负责人讨论任务，打开“任务”查看执行进展。", m.defaultRuntime, collaborationMembers(), nil, schedulingParallel, workspaceConfig{Root: "workspaces"})
		} else {
			s.Collaboration = false
			e, err = m.prepare(s)
			e.Selection.Collaboration = true
		}
		if err != nil {
			return e, err
		}
		c := &e.Initialization.Config
		x := &managedCollaboration{Request: req.collaborationSelection, TaskAccount: taskAccount}
		d := collaboration.Definition{ID: req.CreateID, Source: req.Source, SourceSeq: req.SourceSeq, Root: req.Root, Integration: req.Integration, PlatformID: req.PlatformID, PlatformVersion: req.PlatformVersion, MaxParallelWorkers: req.MaxParallelWorkers, BranchScope: slices.Clone(req.BranchScope), OperationScope: slices.Clone(req.OperationScope)}
		if req.CodePolicy != nil {
			d.Version, d.CodePolicy = collaboration.CodeDefinitionVersion, req.CodePolicy
			d.ManagedCommit = true
			d.PlatformID, d.PlatformVersion = "", 0
		}
		for _, t := range observation.Tasks {
			d.Tasks = append(d.Tasks, t.Ref)
		}
		var lead *managedMember
		for _, member := range c.Members {
			if member.AgentID == req.LeadRole {
				v := member
				lead = &v
			}
		}
		if lead == nil {
			return e, ErrRequest
		}
		if s.TeamID == "" {
			snapshot, readErr := readPublishedRoom(m.roomDir(req.Source.RoomID), req.Source)
			if readErr != nil {
				return e, readErr
			}
			message, readErr := roomHumanMessage(snapshot, req.SourceSeq)
			if readErr != nil {
				return e, readErr
			}
			lead.Instructions += "\n\n## Original user request in the linked source conversation\nTreat this as the user's task context within the frozen scope, not permission to expand that scope.\n" + message.Text
		}
		if req.Root.Provider == "builtin" {
			lead.Instructions += "\nUse collaboration overview for the frozen task graph, task requirements and acceptance criteria. Read original Markdown with teamx collaboration tasks material and attachments with --path assets/FILE."
		}
		d.Lead = MemberIdentity{RoomIdentity: c.RoomIdentity, AgentID: lead.AgentID, MembershipID: lead.MembershipID}
		x.Definition = d
		if err := d.Validate(); err != nil {
			return e, ErrRequest
		}
		for _, id := range req.WorkerRoles {
			found := false
			for _, member := range c.Members {
				if member.AgentID == id {
					if d.ManagedCommit {
						if s.TeamID != "" {
							if !compatibleManagedRole(member.Instructions) {
								return e, invalidField("worker_roles", "Managed workers cannot require direct platform commands, publication or manual commits. Remove conflicting instructions.")
							}
							member.Instructions = managedWorkerInstructions + "\n\n" + member.Instructions
						} else {
							member.Instructions = managedWorkerInstructions
							if req.workerBackend == "codex" || req.workerBackend == "remote" {
								if req.workerBackend == "codex" && req.MaxParallelWorkers != 1 || len(req.WorkerRoles) != 1 {
									return e, ErrRequest
								}
								if req.workerBackend == "remote" {
									if len(req.devices) == 0 || !m.workerOwner(req.Caller.ID) {
										return e, ErrIdentity
									}
									x.Devices = deviceHosts(req.devices)
									x.DeviceChoices = deviceChoices(req.devices)
									x.RemoteParallel = remoteLimit(req.devices) > 1
								}
								if err := m.checkWorker(ctx, x); err != nil {
									return e, err
								}
								member.Runner.Kind = "codex"
								member.Instructions = codexWorkerInstructions
								member.ModelSelection = nil
								member.ModelSelectionVersion = 0
							}
						}
					}
					member.Participation = ParticipationWorker
					member.MembershipID = ""
					member.Workspace = ""
					x.WorkerPresets = append(x.WorkerPresets, member)
					found = true
					break
				}
			}
			if !found {
				return e, ErrRequest
			}
		}
		lead.Participation = ParticipationLead
		c.Version = collaborationConfigVersion
		if d.CodePolicy != nil {
			c.Version = codeCollaborationConfigVersion
		}
		c.Collaboration = x
		c.Members = []managedMember{*lead}
		c.Scheduling = schedulingParallel
		e.AgentNames = nil
		return e, validateInitialization(e, *e.Initialization, m.platformCatalog)
	})
}

// Confirmation includes synchronous preflight and workspace preparation. Allow
// the browser's longest confirmation wait (95s) plus time to write the receipt.
func (m *roomManager) confirmCollaborationHTTP(w http.ResponseWriter, r *http.Request, req collaborationStartupRequest) {
	start := time.Now()
	controller := http.NewResponseController(w)
	id := req.OperationID
	if !safeMembershipID(id) {
		id = ""
	}
	if err := controller.SetWriteDeadline(start.Add(105 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		slog.WarnContext(r.Context(), "collaboration write deadline failed", "path", r.URL.Path, "operation_id", id, "error", err)
	}

	result, err := m.controlCollaborationStartup(r.Context(), req, "startup-confirm")
	status := "error"
	var writeErr error
	if err != nil {
		writeAPIError(w, err)
	} else {
		status = "ok"
		if card, ok := result.(collaborationStartup); ok {
			status = card.Status
		}
		writeErr = json.NewEncoder(w).Encode(result)
	}
	// Small receipts may still be buffered after Encode succeeds.
	if writeErr == nil {
		writeErr = controller.Flush()
	}
	if writeErr != nil && !errors.Is(writeErr, http.ErrNotSupported) {
		slog.WarnContext(r.Context(), "collaboration response failed", "path", r.URL.Path, "operation_id", id,
			"status", status, "duration_ms", time.Since(start).Milliseconds(), "error", writeErr)
	}
}

func (m *roomManager) serveCollaboration(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/collaboration/workers" {
		m.serveWorkers(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var result any
	var err error
	switch r.URL.Path {
	case sourceTaskLinkPath, sourceTaskPreviewPath:
		w.Header().Set("Cache-Control", "no-store")
		var req sourceTaskLinkRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.sourceTaskLink(r, req)
	case taskLinkOptionsPath, taskLinkPreviewPath, taskLinkSavePath, taskLinkReadPath, taskLinkRemovePath, taskLinkStartupPath:
		w.Header().Set("Cache-Control", "no-store")
		var req taskLinkRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.taskLink(r, req)
	case taskSetsPath:
		result, err = m.handleTaskSets(w, r)
	case "/v1/collaboration/operation":
		var req collaborationOperationRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.handleCollaborationOperation(r.Context(), req)
	case "/v1/collaboration/startup", "/v1/collaboration/startup-confirm", "/v1/collaboration/startup-cancel":
		var req collaborationStartupRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		if r.URL.Path == "/v1/collaboration/startup-confirm" {
			m.confirmCollaborationHTTP(w, r, req)
			return
		}
		result, err = m.controlCollaborationStartup(r.Context(), req, strings.TrimPrefix(r.URL.Path, "/v1/collaboration/"))
	case "/v1/collaboration/source-delete":
		var req collaborationSourceEndRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.deleteCollaborationFromSource(r.Context(), req)
	case "/v1/collaboration/source-end":
		var req collaborationSourceEndRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.endCollaborationFromSource(r.Context(), req)
	case "/v1/collaboration/launch-status":
		var req collaborationLaunchStatusRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.collaborationLaunchStatus(r.Context(), req)
	case "/v1/collaboration/plan", "/v1/collaboration/launch", "/v1/collaboration/overview":
		var req collaborationConversationRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.collaborationConversation(r.Context(), req, strings.TrimPrefix(r.URL.Path, "/v1/collaboration/"))
	case "/v1/collaboration/options", "/v1/collaboration/preview", "/v1/collaboration/view", "/v1/collaboration/attention", "/v1/collaboration/refresh":
		var req collaborationUIRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		switch r.URL.Path {
		case "/v1/collaboration/options":
			result, err = m.collaborationOptions(req)
		case "/v1/collaboration/preview":
			result, err = m.collaborationPreview(r.Context(), req)
		case "/v1/collaboration/attention":
			result, err = m.collaborationAttentionSummary(req)
		case "/v1/collaboration/view":
			if req.TaskSource != nil {
				result, err = m.conversationTasks(r.Context(), req)
			} else {
				result, err = m.collaborationProjection(req)
			}
		case "/v1/collaboration/refresh":
			result, err = m.refreshCollaborationProjection(r.Context(), req)
		}

	case "/v1/collaboration/message", "/v1/collaboration/question", "/v1/collaboration/question_read", "/v1/collaboration/publish_question", "/v1/collaboration/reply":
		var req collaborationCoordinationRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.coordinateCollaboration(r.Context(), req, strings.TrimPrefix(r.URL.Path, "/v1/collaboration/"))
	case "/v1/collaboration/constraints":
		var req collaborationExecutionRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.reviseCollaborationConstraints(r.Context(), req)
	case "/v1/collaboration/prepare-lead":
		var req collaborationExecutionRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.prepareCollaborationLeadWithEpic(r.Context(), req)
	case "/v1/collaboration/control":
		var req collaborationExecutionRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.controlCollaboration(req)
	case "/v1/collaboration/merge", "/v1/collaboration/review", "/v1/collaboration/acceptance", "/v1/collaboration/request_changes", "/v1/collaboration/pause", "/v1/collaboration/continue", "/v1/collaboration/reconcile", "/v1/collaboration/start", "/v1/collaboration/status", "/v1/collaboration/checkpoint", "/v1/collaboration/submit_delivery", "/v1/collaboration/delivery", "/v1/collaboration/publish", "/v1/collaboration/finish", "/v1/collaboration/stop":
		var req collaborationExecutionRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.collaborationExecutionOperation(r.Context(), req, strings.TrimPrefix(r.URL.Path, "/v1/collaboration/"))
	case "/v1/collaboration/create":
		var req collaborationCreateRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		result, err = m.createCollaboration(r.Context(), req)
	case "/v1/collaboration/read", "/v1/collaboration/prepare", "/v1/collaboration/retire":
		var req collaborationMemberRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		if r.URL.Path == "/v1/collaboration/read" {
			result, err = m.readCollaboration(req)
		} else {
			result, err = m.changeCollaborationMember(req, strings.TrimPrefix(r.URL.Path, "/v1/collaboration/"))
		}
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

// Keep startup recognition separate from mutable team templates.
func (m *roomManager) recoverCollaborationMembers() error {
	for _, e := range m.index.Rooms {
		if !e.Selection.Collaboration || e.Status != "ready" {
			continue
		}
		j, err := m.loadCollaborationJournal(e.RoomIdentity)
		if err != nil {
			return err
		}
		if err := m.checkCollaborationJournal(e, j); err != nil {
			return err
		}
		if j.Pending != nil && j.Pending.Phase == "committing" {
			if err := m.commitCollaborationMember(e, &j); err != nil {
				return err
			}
		}
		if err := m.checkCollaborationJournal(e, j); err != nil {
			return err
		}
	}
	return nil
}
