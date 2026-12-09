package room

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// A source Agent may prepare/start only a new, linked collaboration under an
// original human request. It receives no cross-Room member/control authority.
type collaborationConversationRequest struct {
	ServiceInfo
	Caller      Caller                 `json:"caller"`
	OperationID string                 `json:"operation_id,omitempty"`
	Input       collaborationSelection `json:"input"`
	TaskURL     string                 `json:"task_url,omitempty"`
}

func (m *roomManager) collaborationConversation(ctx context.Context, req collaborationConversationRequest, action string) (any, error) {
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
		defer m.mu.Unlock()
		if c.Collaboration == nil || c.Collaboration.Definition.Lead != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) {
			return nil, ErrIdentity
		}
		base, err := m.readCollaborationLocked(req.RoomIdentity)
		if err != nil {
			return nil, err
		}
		v := struct {
			collaborationView
			Tasks []collaborationTaskView `json:"tasks"`
			Stale bool                    `json:"stale"`
		}{collaborationView: base, Stale: true}
		if d := m.collaborationDispatchers[req.RoomIdentity]; d != nil {
			v.Stale = d.Error != "" || d.observation.Truncated || d.observation.Root != base.Scope.Root || time.Since(d.observation.ObservedAt) > 55*time.Second
			for _, task := range d.observation.Tasks {
				v.Tasks = append(v.Tasks, m.collaborationTaskProjection(task))
			}
		}
		return v, nil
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
	snapshot, readErr := svc.store.LoadRoom()
	var message RoomMessage
	if readErr == nil {
		message, readErr = roomHumanMessage(snapshot, req.Input.SourceSeq)
	}
	if readErr != nil || action == "launch" && !safeMembershipID(req.OperationID) {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	human := Caller{Author: message.Author}
	epoch := m.epoch
	m.mu.Unlock()
	query := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.RoomIdentity, ServiceEpoch: epoch, Caller: human}, PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion, Root: req.Input.Root, TaskURL: req.TaskURL}
	if action == "plan" {
		if req.Input.PlatformID == "" && req.Input.Root == (taskapi.TaskRef{}) && req.TaskURL == "" {
			return m.collaborationOptions(query)
		}
		return m.collaborationPreview(ctx, query)
	}
	if req.TaskURL != "" || req.Input.TeamID != "" || req.Input.LeadRole != "" || len(req.Input.WorkerRoles) != 0 {
		return nil, ErrRequest // Conversation starts use built-in responsibilities.
	}
	req.Input.Source = req.RoomIdentity
	room, err := m.createCollaboration(ctx, collaborationCreateRequest{ServiceEpoch: epoch, Caller: human, CreateID: req.OperationID, collaborationSelection: req.Input})
	if err != nil {
		return nil, fmt.Errorf("create linked collaboration: %w", err)
	}
	// Stable child operations reuse the original Workspace and dispatch owners;
	// no second launch journal, worker pool or execution state machine is added.
	sum := sha256.Sum256([]byte("collaboration-workspace\x00" + req.OperationID))
	workspaceReq := workspaceApplyRequest{ServiceEpoch: epoch, Caller: human, RoomIdentity: room.RoomIdentity, OperationID: fmt.Sprintf("%x", sum[:16]), ExpectedVersion: 1, PlatformVersion: req.Input.PlatformVersion, Target: workspaceConfig{Root: "workspaces", Repository: &workspaceRepository{Kind: req.Input.Root.Provider, URL: req.Input.Root.Instance + "/" + req.Input.Root.Scope}, Binding: &workspaceBinding{Provider: req.Input.Root.Provider, URL: req.Input.Root.Instance, Project: req.Input.Root.Scope, PlatformID: req.Input.PlatformID}}}
	if err := m.prepareWorkspacePlatform(ctx, &workspaceReq); err != nil {
		return nil, fmt.Errorf("verify collaboration Workspace: %w", err)
	}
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
		return struct {
			Room   roomSummary `json:"room"`
			Status string      `json:"status"`
		}{room, "workspace_" + op.Status}, nil
	}
	controlID := collaborationDerivedID("launch", req.OperationID, room.RoomInstance)
	control, err := m.controlCollaboration(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: epoch}, Caller: human, OperationID: controlID, ExpectedRevision: 1, Action: "dispatch", Preset: collaborationWorkerID})
	if err != nil {
		return nil, fmt.Errorf("enable collaboration dispatch: %w", err)
	}
	status := "dispatch_enabled"
	if control.Paused || control.DispatchPaused {
		status = "dispatch_paused"
	}
	if control.Ended {
		status = "ended"
	}
	return struct {
		Room   roomSummary `json:"room"`
		Status string      `json:"status"`
	}{room, status}, nil
}
