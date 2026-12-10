package room

import (
	"context"
	"crypto/sha256"
	"fmt"
)

// Status has its own strict read DTO: it accepts no launch payload or target
// membership. Execution credentials bind the source Room and current member.
type collaborationLaunchStatusRequest struct {
	ServiceInfo
	Caller      Caller `json:"caller"`
	OperationID string `json:"operation_id,omitempty"`
	SourceSeq   uint64 `json:"source_seq,omitempty"`
}

type collaborationLaunchWorkspace struct {
	OperationID     string `json:"operation_id"`
	Status          string `json:"status"`
	Phase           string `json:"phase"`
	ConfigCommitted bool   `json:"config_committed"`
	ErrorCode       string `json:"error_code,omitempty"`
}

type collaborationLaunchControl struct {
	OperationID     string `json:"operation_id,omitempty"`
	Revision        uint64 `json:"revision"`
	Pending         bool   `json:"pending"`
	DispatchEnabled bool   `json:"dispatch_enabled"`
	Paused          bool   `json:"paused"`
	DispatchPaused  bool   `json:"dispatch_paused"`
	Ended           bool   `json:"ended"`
}

type collaborationLaunchLead struct {
	Member          MemberIdentity `json:"member"`
	PlatformID      string         `json:"platform_id"`
	PlatformVersion uint64         `json:"platform_version"`
	Prepared        bool           `json:"prepared"`
	Status          string         `json:"status"`
	Blocker         string         `json:"blocker,omitempty"`
}

type collaborationLaunchEffects struct {
	Lead      string `json:"lead_preparation"`
	Room      string `json:"room"`
	Workspace string `json:"workspace"`
	Dispatch  string `json:"dispatch"`
}

type collaborationLaunchView struct {
	Lead        *collaborationLaunchLead       `json:"lead_preparation,omitempty"`
	FailedStage string                         `json:"failed_stage,omitempty"`
	LaunchID    string                         `json:"launch_id"`
	SourceSeq   uint64                         `json:"source_seq"`
	Room        *roomSummary                   `json:"room,omitempty"`
	Workspace   *collaborationLaunchWorkspace  `json:"workspace,omitempty"`
	Control     *collaborationLaunchControl    `json:"control,omitempty"`
	Status      string                         `json:"status"`
	Blocker     string                         `json:"blocker,omitempty"`
	Effects     collaborationLaunchEffects     `json:"effects"`
	Query       collaborationLaunchStatusQuery `json:"query"`
	NextAction  string                         `json:"next_action"`
}

type collaborationLaunchStatusQuery struct {
	OperationID string `json:"operation_id,omitempty"`
	SourceSeq   uint64 `json:"source_seq,omitempty"`
}

type collaborationLaunchMatches struct {
	Launches  []collaborationLaunchView `json:"launches"`
	Warning   string                    `json:"warning,omitempty"`
	Truncated bool                      `json:"truncated"`
}

func collaborationLaunchWorkspaceID(id string) string {
	sum := sha256.Sum256([]byte("collaboration-workspace\x00" + id))
	return fmt.Sprintf("%x", sum[:16])
}

// Projection uses only saved create/Workspace/control evidence. Never call the
// Workspace status UI projection here: no directory/credential checks are needed.
func (m *roomManager) collaborationLaunchViewLocked(e roomIndexEntry, c managedRoomConfig) (collaborationLaunchView, error) {
	// Keep the existing successful launch Room shape, without raw initializer
	// errors (which can include private paths or native stderr).
	summary := e.roomSummary
	summary.Error = ""
	v := collaborationLaunchView{LaunchID: e.CreateID, SourceSeq: c.Collaboration.Request.SourceSeq,
		Room:   &summary,
		Status: "room_created", Effects: collaborationLaunchEffects{Lead: "not_started", Room: "created", Workspace: "not_started", Dispatch: "not_started"},
		Query:      collaborationLaunchStatusQuery{OperationID: e.CreateID},
		NextAction: "Inspect launch-status with the original ID. Continue only the same authorized launch and exact input after its blocker is resolved; never probe with a new ID."}
	if e.Status != "ready" {
		v.Blocker = "room_initialization_pending"
		if e.Error != "" {
			v.Blocker = "room_initialization_failed"
		}
		if e.Status == "deleting" {
			v.Blocker = "room_deleting"
		}
		if e.Status == "creating" {
			return v, nil
		}
	} else {
		v.Status = "workspace_not_reserved"
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity != e.RoomIdentity || op.OperationID != collaborationLaunchWorkspaceID(e.CreateID) {
			continue
		}
		v.Workspace = &collaborationLaunchWorkspace{op.OperationID, op.Status, op.Phase, op.ConfigCommitted, op.ErrorCode}
		v.Status = "workspace_" + op.Status
		v.Effects.Workspace = op.Status
		if op.Status == "failed" {
			v.Blocker = op.ErrorCode
			if op.ErrorCode == "commit_unknown" {
				v.Effects.Workspace = "unknown"
			}
		}
		if op.Status == "running" {
			v.Blocker = "workspace_pending"
		}
	}
	control, err := m.loadCollaborationControl(e.RoomIdentity)
	if err != nil {
		return v, err
	}
	if e.Status == "ready" {
		d := c.Collaboration.Definition
		v.Lead = &collaborationLaunchLead{Member: d.Lead, PlatformID: d.PlatformID, PlatformVersion: d.PlatformVersion, Status: "not_started"}
		v.Effects.Lead = "not_started"
		if control.LeadPreparation != nil {
			if !control.LeadPreparation.matches(d) {
				return v, ErrIdentity
			}
			if v.Status == "workspace_completed" {
				v.Status = "lead_prepared"
			}
			v.Lead.Prepared, v.Lead.Status, v.Effects.Lead = true, "ready", "prepared"
		}
		reason := m.collaborationLeadToolReasonLocked(d)
		if reason != "" {
			v.Lead.Status, v.Lead.Blocker = "blocked", reason
			if v.Workspace != nil && v.Workspace.Status == "completed" {
				v.Status, v.Blocker = "lead_preparation_blocked", reason
			}
		} else if !v.Lead.Prepared {
			v.Lead.Status = "binding_available"
		}
	}
	// Revision 1 with no receipts is the reader's default, not a saved effect.
	if control.Revision > 1 || len(control.Receipts) != 0 {
		id := collaborationDerivedID("launch", e.CreateID, e.RoomInstance)
		ref := ""
		if _, ok := control.Receipts[id]; ok {
			ref = id
		}
		v.Control = &collaborationLaunchControl{ref, control.Revision, control.Pending != "", control.DispatchEnabled, control.Paused, control.DispatchPaused, control.Ended}
		if control.DispatchEnabled {
			v.Status, v.Effects.Dispatch = "dispatch_enabled", "enabled"
			v.Blocker = ""
		}
		if control.Paused || control.DispatchPaused {
			v.Status, v.Effects.Dispatch, v.Blocker = "dispatch_paused", "paused", "human_control"
		}
		if control.Ended {
			v.Status, v.Effects.Dispatch, v.Blocker = "ended", "ended", "human_control"
		}
		if control.Pending != "" {
			v.Effects.Dispatch = "pending"
			if !control.Ended && !control.Paused && !control.DispatchPaused {
				v.Status, v.Blocker = "dispatch_pending", "control_pending"
			}
		}
	}
	if v.Status == "workspace_not_reserved" {
		v.NextAction = "No Workspace operation is recorded. Use plan for new repository facts; status performs no remote checks. Resume only the original authorized launch with its exact ID/input after resolving prerequisites."
	}
	if v.Status == "workspace_failed" {
		v.NextAction = "Inspect the original Workspace operation; recovery remains with its existing owner and settlement checks. Retain the original launch ID and input. Reconcile commit_unknown before any write retry."
	}
	if v.Status == "dispatch_paused" || v.Status == "ended" {
		v.NextAction = "Preserve the saved human control. Only the existing human control workflow may resume or change it."
	}
	if v.Status == "dispatch_enabled" {
		v.NextAction = "Dispatch admission is saved; this does not establish task completion."
		if v.Lead != nil && v.Lead.Blocker != "" {
			v.Blocker = v.Lead.Blocker
			v.NextAction = "Dispatch was enabled, but the lead tool now requires explicit repair through member platform configuration. Launch replay never restores revoked tools."
		}
	}
	if v.Status == "lead_preparation_blocked" {
		v.NextAction = "Inspect the exact lead member platform configuration and repair its reported blocker explicitly. Retain the original launch ID/input; no worker is started by this read."
	}
	if e.Status == "deleting" {
		v.Status, v.Blocker = "room_deleting", "room_deleting"
		v.NextAction = "Preserve the original Room deletion and settlement owner; do not resume this launch."
	}
	return v, nil
}

func (m *roomManager) collaborationLaunchStatus(ctx context.Context, req collaborationLaunchStatusRequest) (any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}); err != nil {
		return nil, err
	}
	if (req.OperationID == "") == (req.SourceSeq == 0) || req.OperationID != "" && !safeMembershipID(req.OperationID) {
		return nil, invalidField("launch-status", "provide exactly one of --id LAUNCH_ID or --source-seq SEQ")
	}
	source, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil {
		return nil, err
	}
	c, err := m.readWorkspaceRoomConfig(source)
	if err != nil {
		return nil, err
	}
	for _, member := range c.Members {
		if member.AgentID == req.Caller.ID && member.MembershipID == req.Caller.MembershipID && member.Participation == ParticipationWorker {
			return nil, ErrIdentity
		}
	}
	snapshot, err := readPublishedRoom(m.roomDir(source.RoomID), source.RoomIdentity)
	if err != nil {
		return nil, err
	}
	visibleSource := func(seq uint64) bool {
		message, err := roomHumanMessage(snapshot, seq)
		return err == nil && roomVisible(message, req.Caller, true)
	}
	if req.SourceSeq != 0 && !visibleSource(req.SourceSeq) {
		return nil, ErrIdentity
	}
	matches := collaborationLaunchMatches{Launches: []collaborationLaunchView{}}
	for _, entry := range m.index.Rooms {
		if req.OperationID != "" && entry.CreateID != req.OperationID {
			continue
		}
		if !entry.Selection.Collaboration {
			if req.OperationID != "" {
				return nil, ErrIdentity
			}
			continue
		}
		// Pending initialization config is already frozen in the catalog. For ready
		// entries use the shared reader, with full original config/definition checks.
		e := entry
		saved, err := m.readWorkspaceRoomConfig(e)
		if err != nil {
			return nil, err
		} // insufficient evidence never expands access
		d := saved.Collaboration.Definition
		if d.Source != req.RoomIdentity || req.SourceSeq != 0 && d.SourceSeq != req.SourceSeq {
			if req.OperationID != "" {
				return nil, ErrIdentity
			}
			continue
		}
		if !visibleSource(d.SourceSeq) {
			return nil, ErrIdentity
		}
		if e.Status != "creating" {
			control, err := m.loadCollaborationControl(e.RoomIdentity)
			if err != nil {
				return nil, err
			}
			message, _ := roomHumanMessage(snapshot, d.SourceSeq)
			if control.Initiator != "" && control.Initiator != message.Author.ID {
				return nil, ErrIdentity
			}
		}
		if len(matches.Launches) == 20 {
			matches.Truncated = true
			continue
		}
		v, err := m.collaborationLaunchViewLocked(e, saved)
		if err != nil {
			return nil, err
		}
		if req.OperationID != "" {
			return v, nil
		}
		matches.Launches = append(matches.Launches, v)
	}
	if req.OperationID != "" {
		return nil, ErrIdentity
	}
	if len(matches.Launches) > 1 {
		matches.Warning = "multiple_launches_for_source; inspect each original ID; do not merge, delete or choose automatically"
	}
	return matches, nil
}

// Carry source-bound launch evidence, or an explicit unknown result. This
// cannot grant access to another source or continue an operation on a read.
type collaborationLaunchError struct {
	cause  error
	Launch collaborationLaunchView
}

func (e *collaborationLaunchError) Error() string { return e.cause.Error() }
func (e *collaborationLaunchError) Unwrap() error { return e.cause }
