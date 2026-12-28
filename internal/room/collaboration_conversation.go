package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// A source Agent may prepare/start only a new, linked collaboration under an
// original human request. It receives no cross-Room member/control authority.
type collaborationConversationRequest struct {
	taskInput  string
	linkedTask *taskLinkRequest
	ServiceInfo
	Caller           Caller                 `json:"caller"`
	OperationID      string                 `json:"operation_id,omitempty"`
	Message          string                 `json:"message,omitempty"`
	Input            collaborationSelection `json:"input"`
	TaskURL          string                 `json:"task_url,omitempty"`
	IntegrationID    string                 `json:"integration_id,omitempty"`
	StartImmediately bool                   `json:"start_immediately,omitempty"`
}

func (m *roomManager) collaborationConversation(ctx context.Context, req collaborationConversationRequest, action string) (result any, resultErr error) {
	defer func() {
		if card, ok := result.(collaborationStartup); ok {
			card.Devices = nil
			result = card
		}
	}()
	if !validInteractionMessage(req.Message) || action != "launch" && req.Message != "" {
		return nil, ErrRequest
	}
	m.mu.Lock()
	if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	e, err := m.workspaceRoom(req.RoomIdentity)
	var c managedRoomConfig
	if err == nil {
		c, err = m.readWorkspaceRoomConfig(e)
	}
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if action == "overview" {
		if c.Collaboration == nil || c.Collaboration.Definition.Lead != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) {
			m.mu.Unlock()
			return nil, &requestDiagnostic{cause: ErrIdentity, Reason: "not_collaboration_lead", Message: "overview is available only to this collaboration's lead", Hint: "Source Agents read collaboration launch-status --id LAUNCH_ID (or --source-seq SEQ) for their linked result; retain the same launch ID and input on uncertainty. status requires an exact Assignment ID; this denial does not indicate a damaged snapshot."}
		}
		m.mu.Unlock()
		return m.readCollaborationProgress(ctx, req.RoomIdentity)
	}
	for _, member := range c.Members {
		if member.AgentID == req.Caller.ID && member.MembershipID == req.Caller.MembershipID && member.Participation == ParticipationWorker {
			m.mu.Unlock()
			return nil, ErrIdentity
		}
	}
	if req.Input.Source != (RoomIdentity{}) && req.Input.Source != req.RoomIdentity {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	// Bind the original human author from durable source evidence, never an
	// Agent-supplied human identity. Planning itself starts no execution.
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	var snapshot RoomSnapshot
	var message RoomMessage
	var readErr error
	builtinLaunch := action == "launch" && svc.isDirect && req.Input.RepositoryURL != "" && req.TaskURL == "" && req.Input.Root == (taskapi.TaskRef{})
	if builtinLaunch && req.Input.SourceSeq == 0 {
		snapshot, message, readErr = m.taskSourceLocked(ctx, svc, taskSetRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Action: action})
		if readErr != nil {
			m.mu.Unlock()
			if errors.Is(readErr, ErrRequest) {
				return nil, invalidField("source_seq", "无法确定唯一启动请求。请在输入中用 source_seq 指定本次启动消息。")
			}
			return nil, readErr
		}
		req.Input.SourceSeq = message.Seq
	} else {
		snapshot, readErr = svc.store.LoadRoom()
		if readErr != nil {
			m.mu.Unlock()
			return nil, ErrIdentity
		}
		message, readErr = roomHumanMessage(snapshot, req.Input.SourceSeq)
		if readErr != nil || !snapshot.visibleTo(message, req.Caller, true) {
			m.mu.Unlock()
			if builtinLaunch {
				// Never rebind an explicit source or reveal whether it exists.
				return nil, &requestDiagnostic{
					cause: ErrIdentity, Field: "source_seq", Outcome: "not_applied",
					Message: "本次未启动。指定序号无法作为当前可见的用户启动消息。",
					Hint:    "本轮首次启动且仅有一条用户请求时，本机 DSH 可省略 source_seq 重试 launch。多条请求请指定用户启动消息的序号。核对旧操作请用 launch-status 和原启动 ID 或原消息序号。",
				}
			}
			return nil, ErrIdentity
		}
	}
	if action == "launch" {
		if err := message.checkLaunchSource(); err != nil {
			m.mu.Unlock()
			return nil, err
		}
	}
	if builtinLaunch && req.OperationID == "" {
		req.OperationID = collaborationDerivedID("builtin", req.RoomInstance, fmt.Sprint(req.Input.SourceSeq))
	}
	if action == "launch" && !safeMembershipID(req.OperationID) {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	human := Caller{Author: message.Author}
	epoch := m.epoch
	if action == "launch" {
		if err := m.checkCollaborationDeletedLaunch(collaborationCreateRequest{CreateID: req.OperationID, Caller: human, collaborationSelection: collaborationSelection{Source: req.RoomIdentity, SourceSeq: req.Input.SourceSeq}}); err != nil {
			m.mu.Unlock()
			return nil, err
		}
	}
	m.mu.Unlock()
	req.Input.Source = req.RoomIdentity
	if (req.Input.TaskSet != "" || req.Input.RepositoryURL != "") && req.TaskURL != "" {
		return nil, invalidField("task_set", "内置任务集与平台任务链接不能同时使用。请保留用户指定的一个来源。")
	}
	if snapshot.IsDirect && (req.Input.RepositoryURL != "" || req.Input.TaskSet != "") {
		if err := m.bindTaskLaunch(snapshot, message, req.Caller, &req.Input); err != nil {
			return nil, err
		}
	}
	if old, e := m.resolveTaskRequest(ctx, &req, human, epoch); e != nil || old != nil {
		return old, e
	}
	if req.Input.Root.Provider == "builtin" {
		if action == "plan" {
			if err := req.resolveIntegrationID(); err != nil {
				return nil, err
			}
		}
		req.StartImmediately = false
		req.Input.ConfirmStart = true
	}
	if _, err := collaborationMergeModeInput(req.Input); err != nil {
		return nil, err
	}
	confirmationRequired := false
	if action == "launch" {
		var pending any
		req, pending, err = m.resolveCollaborationLaunchInput(ctx, req, human, epoch, snapshot.TaskPlans[message.Seq])
		if err != nil || pending != nil {
			return pending, err
		}
		req, err = m.resolveCollaborationLaunchIntegration(ctx, req, human, epoch)
		if err != nil {
			return nil, err
		}
		confirmationRequired, err = m.collaborationLaunchConfirmationRequired(req)
		if err != nil {
			return nil, err
		}
	}
	if req.Input.CodePolicy != nil && !(action == "launch" && confirmationRequired) {
		req.Input.Source = req.RoomIdentity
		report, err := m.inspectCollaborationCode(ctx, req.Input, human, epoch)
		if err != nil {
			return nil, err
		}
		if action == "plan" {
			return report, nil
		}
		if err := report.Check(); err != nil {
			return nil, err
		}
	}
	query := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.RoomIdentity, ServiceEpoch: epoch, Caller: human}, PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion, Root: req.Input.Root, TaskURL: req.TaskURL}
	if action == "plan" {
		if req.Input.PlatformID == "" && req.Input.Root == (taskapi.TaskRef{}) && req.TaskURL == "" {
			return m.collaborationOptions(query)
		}
		result, err := m.collaborationPreview(ctx, query)
		if err != nil {
			return nil, err
		}
		preview := result.(collaborationPreviewView)
		if req.Input.Integration == (taskapi.TaskRef{}) {
			req.Input.Integration = defaultCollaborationIntegration(preview.Tasks)
		}
		req.Input.Root = preview.Root
		resolved, resolveErr := m.resolveCollaborationDefaults(ctx, req.Input, human, epoch)
		preview.DeliveryMode = resolved.DeliveryMode
		preview.ConfirmationRequired = !req.StartImmediately || req.Input.ConfirmStart || req.Input.Integration == (taskapi.TaskRef{})
		preview.Integration = req.Input.Integration
		if resolveErr != nil {
			preview.CodeBlocker = "code_policy_resolution_blocked"
			var diagnostic *requestDiagnostic
			if errors.As(resolveErr, &diagnostic) && diagnostic.Reason != "" {
				preview.CodeBlocker = diagnostic.Reason
			}
		}
		if resolveErr == nil && resolved.CodePolicy != nil {
			preview.CodePolicy = resolved.CodePolicy
			report, err := m.inspectCollaborationCode(ctx, resolved, human, epoch)
			if err != nil {
				return nil, err
			}
			preview.CodePreflight = &report
		}
		return preview, nil
	}
	if req.Input.TeamID != "" || req.Input.LeadRole != "" || len(req.Input.WorkerRoles) != 0 {
		return nil, ErrRequest // Conversation starts use built-in responsibilities.
	}
	req.Input.Source = req.RoomIdentity
	if confirmationRequired {
		return m.prepareCollaborationStartup(ctx, req, human)
	}
	return m.launchCollaborationFromSource(ctx, req, human, epoch)
}

// New conversational launches wait for the human by default. A saved launch
// keeps its original recovery owner rather than acquiring a new confirmation.
func (m *roomManager) collaborationLaunchConfirmationRequired(req collaborationConversationRequest) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _, found, err := m.readCollaborationCreate(req.OperationID)
	if err != nil || found {
		return false, err
	}
	return !req.StartImmediately || req.Input.ConfirmStart || req.Input.Integration == (taskapi.TaskRef{}), nil
}

// Source Agents and confirmed human cards share the original launch owners.
func (m *roomManager) launchCollaborationFromSource(ctx context.Context, req collaborationConversationRequest, human Caller, epoch string) (result any, resultErr error) {
	var err error
	m.mu.Lock()
	startup, startupErr := m.readCollaborationStartupLocked(req.OperationID)
	m.mu.Unlock()
	if startupErr == nil {
		if startup.RoomIdentity != req.RoomIdentity || startup.SourceAuthor != human.Author || startup.SourceSeq != req.Input.SourceSeq || startup.Initial.Root != req.Input.Root || startup.Initial.PlatformID != req.Input.PlatformID {
			return nil, ErrIdentity
		}
		if startup.Status == "waiting" || startup.Status == "cancelled" {
			return startup, nil
		}
		if !reflect.DeepEqual(startup.Selection, req.Input) {
			return nil, ErrConflict
		}
	} else if !errors.Is(startupErr, os.ErrNotExist) {
		return nil, startupErr
	}
	// Preserve an existing legacy request verbatim. New omitted policies resolve
	// through the same backend default used by direct UI creation.
	m.mu.Lock()
	_, saved, found, readErr := m.readCollaborationCreate(req.OperationID)
	historical := found && readErr == nil && saved.Collaboration.Request.CodePolicy == nil && saved.Collaboration.Request.DeliveryMode == ""
	m.mu.Unlock()
	if readErr != nil {
		return nil, readErr
	}
	if found {
		req.Input = restoreCollaborationPolicyInput(req.Input, saved.Collaboration.Request)
	}
	// Even an initialization/Workspace/control error may follow a catalog save.
	// Re-read only the original receipt, never the create recovery path.
	launchStage := "room_creation"
	defer func() {
		// A cross-ID admission conflict already carries the original receipt (or
		// a source query for historical duplicates). Never replace it with an
		// unknown projection of the rejected new ID or continue the old launch.
		var conflict *collaborationLaunchError
		if errors.As(resultErr, &conflict) {
			return
		}
		m.mu.Lock()
		e, saved, found, readErr := m.readCollaborationCreate(req.OperationID)
		v := collaborationLaunchView{LaunchID: req.OperationID, SourceSeq: req.Input.SourceSeq, Status: "launch_unverified",
			Effects:    collaborationLaunchEffects{Lead: "unknown", Room: "unknown", Workspace: "unknown", Dispatch: "unknown"},
			Query:      collaborationLaunchStatusQuery{OperationID: req.OperationID},
			NextAction: "Read launch-status with the original ID before any retry. Retain the exact original launch input; never probe with a new ID."}
		if found && readErr == nil && saved.Collaboration.Request.Source == req.RoomIdentity && saved.Collaboration.Request.SourceSeq == req.Input.SourceSeq {
			v, readErr = m.collaborationLaunchViewLocked(e, saved)
			if readErr != nil {
				v.Status, v.Blocker = "launch_unverified", "saved_state_unavailable"
				v.Effects.Workspace, v.Effects.Dispatch = "unknown", "unknown"
			}
		}
		if resultErr != nil {
			var preflight *collaborationRepositoryPreflightError
			var unsupported *collaboration.CodePolicyUnsupported
			if !found && readErr == nil && (errors.As(resultErr, &preflight) || errors.As(resultErr, &unsupported)) {
				launchStage = "repository_preflight"
				if unsupported != nil {
					launchStage = "code_preflight"
					v.Blocker = "code_policy_unsupported"
				}
				v.Status = "not_applied"
				v.Effects = collaborationLaunchEffects{Lead: "not_started", Room: "not_started", Workspace: "not_started", Dispatch: "not_started"}
				v.NextAction = "Report the prerequisite blocker now and finish the source turn. No Room or Workspace was created; do not poll launch-status or retry unchanged prerequisites. After an authorized repair, retry the same launch ID and input."
			}
			v.FailedStage = launchStage
			var diagnostic *requestDiagnostic
			if errors.As(resultErr, &diagnostic) && diagnostic.Reason != "" {
				v.Blocker = diagnostic.Reason
			}
			if errors.Is(resultErr, ErrCommitUnknown) {
				v.Status, v.Blocker = "launch_unverified", "commit_unknown"
				v.Effects.Workspace, v.Effects.Dispatch = "unknown", "unknown"
			}
		}
		m.mu.Unlock()
		if resultErr != nil {
			resultErr = &collaborationLaunchError{cause: resultErr, Launch: v}
		} else if readErr != nil {
			resultErr = &collaborationLaunchError{cause: readErr, Launch: v}
			result = nil
		} else {
			result = v
		}
	}()
	if !historical {
		req.Input, err = m.resolveCollaborationDefaults(ctx, req.Input, human, epoch)
		if err != nil {
			return nil, err
		}
	}
	room, err := m.createCollaboration(ctx, collaborationCreateRequest{devices: startup.Devices, workerBackend: startup.WorkerBackend, ServiceEpoch: epoch, Caller: human, CreateID: req.OperationID, collaborationSelection: req.Input})
	if err != nil {
		return nil, fmt.Errorf("create linked collaboration: %w", err)
	}
	// Stable child operations reuse the original Workspace and dispatch owners;
	// no second launch journal, worker pool or execution state machine is added.
	workspace, version, err := m.collaborationPolicyWorkspace(req.Input)
	if err != nil {
		return nil, err
	}
	workspaceReq := workspaceApplyRequest{ServiceEpoch: epoch, Caller: human, RoomIdentity: room.RoomIdentity, OperationID: collaborationLaunchWorkspaceID(req.OperationID), ExpectedVersion: 1, PlatformVersion: version, Target: workspace}
	launchStage = "workspace_verification"
	if err := m.prepareWorkspacePlatform(ctx, &workspaceReq); err != nil {
		return nil, fmt.Errorf("verify collaboration Workspace: %w", err)
	}
	launchStage = "workspace_reservation"
	m.mu.Lock()
	op, err := m.startWorkspaceApply(workspaceReq)
	var prepared <-chan struct{}
	if rt := m.runtimes[room.RoomIdentity]; rt != nil && op.Status == "running" {
		prepared = rt.operationDone
	}
	m.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("prepare collaboration Workspace: %w", err)
	}
	// Join the existing owner for ordinary preparation instead of making the
	// model poll. Long preparation/disconnects still retain the same receipt.
	launchStage = "workspace_preparation"
	if prepared != nil {
		budget := time.NewTimer(45 * time.Second)
		defer budget.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-budget.C:
		case <-prepared:
			m.mu.Lock()
			status, readErr := m.workspaceStatus(room.RoomIdentity, workspaceReq.OperationID)
			m.mu.Unlock()
			if readErr != nil {
				return nil, readErr
			}
			op = *status.Operation
		}
	}
	if op.Status != "completed" {
		return nil, nil
	}
	launchStage = "epic_preparation"
	if err := m.prepareCollaborationEpic(ctx, room.RoomIdentity); err != nil {
		return nil, err
	}
	launchStage = "lead_preparation"
	control, err := m.prepareCollaborationLead(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: epoch}, Caller: human, OperationID: req.OperationID})
	if err != nil {
		return nil, fmt.Errorf("prepare collaboration lead: %w", err)
	}
	if control.Paused || control.DispatchPaused || control.Ended || control.Pending != "" {
		return nil, nil
	}
	launchStage = "dispatch"
	controlID := collaborationDerivedID("launch", req.OperationID, room.RoomInstance)
	dispatchRevision := control.Revision
	if receipt, ok := control.Receipts[controlID]; ok {
		dispatchRevision = receipt.ExpectedRevision
	}
	_, err = m.controlCollaboration(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: epoch}, Caller: human, OperationID: controlID, ExpectedRevision: dispatchRevision, Action: "dispatch", Preset: collaborationWorkerID})
	if err != nil {
		return nil, fmt.Errorf("enable collaboration dispatch: %w", err)
	}
	return nil, nil
}
