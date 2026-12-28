package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// Transport identity is always bound to the source execution. The body cannot
// supply an operator, an action, or target member authority.
type collaborationSourceEndInput struct {
	SourceSeq uint64       `json:"source_seq"`
	LaunchID  string       `json:"launch_id"`
	Target    RoomIdentity `json:"target"`
}

type collaborationSourceEndRequest struct {
	ServiceInfo
	Caller           Caller `json:"caller"`
	OperationID      string `json:"operation_id"`
	ExpectedRevision uint64 `json:"expected_revision"`
	collaborationSourceEndInput
}

// Kept only on the original control receipt, without source message bodies or
// transport credentials. Epoch changes do not change the semantic request.
type collaborationSourceAuthorization struct {
	Member        MemberIdentity `json:"member"`
	OperationID   string         `json:"operation_id"`
	LaunchID      string         `json:"launch_id"`
	SourceSeq     uint64         `json:"source_seq"`
	HumanID       string         `json:"human_id"`
	RequestDigest string         `json:"request_digest"`
}

// Shared current-source admission for read and write operations. Call with mu
// held; it never opens a runtime or inspects a target's private credentials.
func (m *roomManager) collaborationSourceSnapshotLocked(ctx context.Context, info ServiceInfo, caller Caller) (RoomSnapshot, error) {
	if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: info, Caller: caller}); err != nil {
		return RoomSnapshot{}, err
	}
	e, err := m.workspaceRoom(info.RoomIdentity)
	if err != nil {
		return RoomSnapshot{}, err
	}
	c, err := m.readWorkspaceRoomConfig(e)
	if err != nil {
		return RoomSnapshot{}, err
	}
	for _, member := range c.Members {
		if member.AgentID == caller.ID && member.MembershipID == caller.MembershipID && member.Participation == ParticipationWorker {
			return RoomSnapshot{}, ErrIdentity
		}
	}
	return readPublishedRoom(m.roomDir(e.RoomID), e.RoomIdentity)
}

func (m *roomManager) authorizeCollaborationSourceEndLocked(ctx context.Context, req collaborationSourceEndRequest) (collaborationExecutionRequest, *collaborationSourceAuthorization, error) {
	return m.authorizeCollaborationSourceOperationLocked(ctx, req, "end")
}

func (m *roomManager) authorizeCollaborationSourceOperationLocked(ctx context.Context, req collaborationSourceEndRequest, action string) (collaborationExecutionRequest, *collaborationSourceAuthorization, error) {
	snapshot, err := m.collaborationSourceSnapshotLocked(ctx, req.ServiceInfo, req.Caller)
	if err != nil {
		return collaborationExecutionRequest{}, nil, err
	}
	if !safeMembershipID(req.OperationID) || !safeMembershipID(req.LaunchID) || req.ExpectedRevision == 0 || req.Target == req.RoomIdentity {
		return collaborationExecutionRequest{}, nil, ErrRequest
	}
	e, err := m.workspaceRoom(req.Target)
	if err != nil || !e.Selection.Collaboration || e.CreateID != req.LaunchID {
		return collaborationExecutionRequest{}, nil, ErrIdentity
	}
	if e.Status != "ready" {
		return collaborationExecutionRequest{}, nil, &requestDiagnostic{cause: ErrBusy, Reason: "source_end_target_not_ready", Message: "The linked collaboration is not initialized and ready", Hint: "Inspect the original launch-status and the existing Room initialization or deletion operation. Do not resume creation to clean up."}
	}
	c, err := m.readWorkspaceRoomConfig(e)
	if err != nil {
		return collaborationExecutionRequest{}, nil, err
	}
	d := c.Collaboration.Definition
	start, startErr := roomHumanMessage(snapshot, d.SourceSeq)
	command, commandErr := roomHumanMessage(snapshot, req.SourceSeq)
	if d.Source != req.RoomIdentity || startErr != nil || commandErr != nil || req.SourceSeq <= d.SourceSeq || start.Author.Kind != command.Author.Kind || start.Author.ID != command.Author.ID || !snapshot.visibleTo(start, req.Caller, true) || !snapshot.visibleTo(command, req.Caller, true) {
		return collaborationExecutionRequest{}, nil, ErrIdentity
	}
	control, err := m.loadCollaborationControl(req.Target)
	if err != nil {
		return collaborationExecutionRequest{}, nil, err
	}
	if control.Initiator != "" && control.Initiator != start.Author.ID {
		return collaborationExecutionRequest{}, nil, ErrIdentity
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == req.Target && !op.finished() {
			return collaborationExecutionRequest{}, nil, &requestDiagnostic{cause: ErrBusy, Reason: "source_end_workspace_unsettled", Message: "The linked Workspace preparation is not settled", Hint: "Inspect the original Workspace operation through the existing human management workflow."}
		}
	}
	member := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	operationID := collaborationDerivedID("source-"+action, req.OperationID, req.RoomInstance)
	// Control receipts live with their target. Reject moving an already saved
	// source operation to another linked target rather than ending both Rooms.
	for _, other := range m.index.Rooms {
		if other.RoomIdentity == req.Target || !other.Selection.Collaboration || other.Status != "ready" {
			continue
		}
		saved, err := m.readWorkspaceRoomConfig(other)
		if err != nil {
			return collaborationExecutionRequest{}, nil, err
		}
		if saved.Collaboration.Definition.Source != req.RoomIdentity {
			continue
		}
		previous, err := m.loadCollaborationControl(other.RoomIdentity)
		if err != nil {
			return collaborationExecutionRequest{}, nil, err
		}
		for _, receipt := range previous.Receipts {
			if d := receipt.Deletion; d != nil && d.Authorization != nil && d.Authorization.Member.RoomIdentity == req.RoomIdentity && d.Authorization.OperationID == req.OperationID {
				return collaborationExecutionRequest{}, nil, ErrConflict
			}
			if receipt.Source != nil && receipt.Source.Member.RoomIdentity == req.RoomIdentity && receipt.Source.OperationID == req.OperationID {
				return collaborationExecutionRequest{}, nil, ErrConflict
			}
		}
		if _, exists := previous.Receipts[operationID]; exists {
			return collaborationExecutionRequest{}, nil, ErrConflict
		}
	}
	for _, receipt := range control.Receipts {
		if a := receipt.Source; a != nil && a.Member.RoomIdentity == req.RoomIdentity && a.OperationID == req.OperationID {
			savedAction := "end"
			if d := receipt.Deletion; d != nil && d.Authorization != nil && *d.Authorization == *a {
				savedAction = "delete"
			}
			if action != savedAction {
				return collaborationExecutionRequest{}, nil, ErrConflict
			}
		}
		if receipt.Deletion != nil && receipt.Deletion.Authorization != nil && receipt.Deletion.Authorization.Member.RoomIdentity == req.RoomIdentity && receipt.Deletion.Authorization.OperationID == req.OperationID && action != "delete" {
			return collaborationExecutionRequest{}, nil, ErrConflict
		}
	}
	for _, deletion := range m.index.CollaborationDeletions {
		if deletion.Source == req.RoomIdentity && deletion.EndOperationID == collaborationDerivedID("source-end", req.OperationID, req.RoomInstance) {
			return collaborationExecutionRequest{}, nil, ErrConflict
		}
		if a := deletion.Authorization; a != nil && a.Member.RoomIdentity == req.RoomIdentity && a.OperationID == req.OperationID && (deletion.Target != req.Target || action != "delete") {
			return collaborationExecutionRequest{}, nil, ErrConflict
		}
	}
	// The action, full target, revision and source are all part of the digest.
	canonical, _ := json.Marshal(struct {
		Input    collaborationSourceEndInput
		Member   MemberIdentity
		Revision uint64
		Action   string
	}{req.collaborationSourceEndInput, member, req.ExpectedRevision, action})
	digest := sha256.Sum256(canonical)
	auth := &collaborationSourceAuthorization{Member: member, OperationID: req.OperationID, LaunchID: req.LaunchID, SourceSeq: req.SourceSeq, HumanID: command.Author.ID, RequestDigest: fmt.Sprintf("%x", digest)}
	return collaborationExecutionRequest{
		ServiceInfo: ServiceInfo{RoomIdentity: req.Target, ServiceEpoch: m.epoch},
		Caller:      Caller{Author: command.Author}, Action: "end", ExpectedRevision: req.ExpectedRevision,
		OperationID: operationID,
	}, auth, nil
}

func (m *roomManager) endCollaborationFromSource(ctx context.Context, req collaborationSourceEndRequest) (collaborationLaunchView, error) {
	_, err := m.controlCollaborationFromSource(ctx, collaborationExecutionRequest{}, &req)
	if err != nil {
		// Re-read only visible original evidence, including an accepted pending
		// receipt after a settlement failure. Never infer not_applied on timeout.
		value, readErr := m.collaborationLaunchStatus(ctx, collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.LaunchID})
		if readErr == nil {
			v := value.(collaborationLaunchView)
			id := collaborationDerivedID("source-end", req.OperationID, req.RoomInstance)
			outcome := "not_applied"
			// Only read the exact target proven visible by launch-status, never a
			// rejected Agent-supplied path/identity during error projection.
			if v.Room != nil && v.Room.RoomIdentity == req.Target {
				m.mu.Lock()
				control, controlErr := m.loadCollaborationControl(v.Room.RoomIdentity)
				m.mu.Unlock()
				if controlErr != nil {
					outcome = "unknown"
				} else if receipt, exists := control.Receipts[id]; exists && receipt.Source != nil && receipt.ExpectedRevision == req.ExpectedRevision && receipt.Source.SourceSeq == req.SourceSeq && receipt.Source.LaunchID == req.LaunchID && receipt.Source.Member == (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) {
					outcome = "partial"
				}
			}
			return v, &collaborationLaunchError{cause: err, Launch: v, OperationID: id, Outcome: outcome}
		}
		return collaborationLaunchView{}, err
	}
	value, err := m.collaborationLaunchStatus(ctx, collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.LaunchID})
	if err != nil {
		return collaborationLaunchView{}, err
	}
	return value.(collaborationLaunchView), nil
}
