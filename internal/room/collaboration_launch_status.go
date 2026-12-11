package room

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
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
	Missing     []string                       `json:"missing_fields,omitempty"`
	Selection   *collaborationLaunchSelection  `json:"selection,omitempty"`
	Startup     *collaborationStartup          `json:"startup,omitempty"`
	Deletion    *collaborationDeletionView     `json:"deletion,omitempty"`
	End         *collaborationLaunchEnd        `json:"end,omitempty"`
	Epic        *collaborationEpicPreparation  `json:"epic_preparation,omitempty"`
	Lead        *collaborationLaunchLead       `json:"lead_preparation,omitempty"`
	FailedStage string                         `json:"failed_stage,omitempty"`
	LaunchID    string                         `json:"launch_id"`
	SourceSeq   uint64                         `json:"source_seq"`
	Room        *roomSummary                   `json:"room,omitempty"`
	RoomLink    string                         `json:"room_link,omitempty"`
	Workspace   *collaborationLaunchWorkspace  `json:"workspace,omitempty"`
	Control     *collaborationLaunchControl    `json:"control,omitempty"`
	Status      string                         `json:"status"`
	Blocker     string                         `json:"blocker,omitempty"`
	Effects     collaborationLaunchEffects     `json:"effects"`
	Query       collaborationLaunchStatusQuery `json:"query"`
	NextAction  string                         `json:"next_action"`
}

type collaborationLaunchSelection struct {
	OperationID string `json:"operation_id"`
	Status      string `json:"status"`
}

type collaborationLaunchEnd struct {
	OperationID           string       `json:"operation_id,omitempty"`
	SourceOperationID     string       `json:"source_operation_id,omitempty"`
	Target                RoomIdentity `json:"target"`
	ExpectedRevision      uint64       `json:"expected_revision,omitempty"`
	Done                  bool         `json:"done"`
	Pending               bool         `json:"pending"`
	ResponsibilitySettled bool         `json:"responsibility_settled"`
	Blocker               string       `json:"blocker,omitempty"`
	NextOwner             string       `json:"next_owner,omitempty"`
	NextAction            string       `json:"next_action,omitempty"`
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
		RoomLink: "#room/" + url.PathEscape(e.RoomID) + "/" + e.RoomInstance,
		Room:     &summary,
		Status:   "room_created", Effects: collaborationLaunchEffects{Lead: "not_started", Room: "created", Workspace: "not_started", Dispatch: "not_started"},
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
	if c.Collaboration.Definition.CodePolicy != nil {
		v.Epic = control.EpicPreparation
		if !m.collaborationEpicReady(c, control) && v.Status == "workspace_completed" {
			v.Status = "epic_preparation_unverified"
			v.Blocker = "epic_preparation_unverified"
			v.NextAction = "Keep the original launch ID and input. Reconcile the saved Epic preparation; an unknown branch write must not be repeated or taken over."
		}
	}
	if e.Status == "ready" {
		d := collaborationToolDefinition(c.Collaboration.Definition)
		v.Lead = &collaborationLaunchLead{Member: d.Lead, PlatformID: collaborationTaskAccess(d).PlatformID, PlatformVersion: collaborationTaskAccess(d).PlatformVersion, Status: "not_started"}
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
	if e.Status == "ready" {
		v.Control = &collaborationLaunchControl{Revision: control.Revision}
	}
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
			v.Status, v.Effects.Dispatch, v.Blocker = "end_pending", "pending", "control_pending"
			v.End = &collaborationLaunchEnd{Target: e.RoomIdentity, Pending: control.Pending != "", Blocker: "end_unverified", NextOwner: "operator", NextAction: "Inspect the original control end receipt; do not infer settlement from Ended alone."}
			for id, receipt := range control.Receipts {
				if receipt.Action != "end" {
					continue
				}
				v.End.OperationID, v.End.ExpectedRevision = id, receipt.ExpectedRevision
				if receipt.Source != nil {
					v.End.SourceOperationID = receipt.Source.OperationID
				}
				v.End.Done = receipt.Done
				v.End.ResponsibilitySettled = receipt.Done && control.Pending == ""
				v.End.Blocker = "end_settlement_pending"
				v.End.NextAction = "Retry only the original end operation with its original input and expected revision; unknown native writes require the existing operator reconciliation."
				if v.End.ResponsibilitySettled {
					v.Status, v.Effects.Dispatch, v.Blocker = "ended", "ended", "human_control"
					v.End.Blocker, v.End.NextOwner, v.End.NextAction = "", "", "History is retained. This does not complete unfinished native tasks."
				}
				break
			}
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
	if v.End != nil {
		v.NextAction = v.End.NextAction
	}
	for _, receipt := range control.Receipts {
		if receipt.Deletion != nil {
			deletion := deletionView(*receipt.Deletion, control, e)
			v.Deletion = &deletion
			v.NextAction = deletion.NextAction
			break
		}
	}
	if v.Status == "dispatch_enabled" {
		v.NextAction = "Report that collaboration started and send room_link verbatim now, then finish the source turn. The linked Room lead owns worker startup and progress. Do not sleep, poll or inspect native workbench to wait for a worker. Dispatch admission does not establish task completion."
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
	snapshot, err := m.collaborationSourceSnapshotLocked(ctx, req.ServiceInfo, req.Caller)
	if err != nil {
		return nil, err
	}
	if (req.OperationID == "") == (req.SourceSeq == 0) || req.OperationID != "" && !safeMembershipID(req.OperationID) {
		return nil, invalidField("launch-status", "provide exactly one of --id LAUNCH_ID or --source-seq SEQ")
	}
	visibleSource := func(seq uint64) bool {
		message, err := roomHumanMessage(snapshot, seq)
		return err == nil && roomVisible(message, req.Caller, true)
	}
	if req.SourceSeq != 0 && !visibleSource(req.SourceSeq) {
		return nil, ErrIdentity
	}
	matches := collaborationLaunchMatches{Launches: []collaborationLaunchView{}}
	seen := map[RoomIdentity]bool{}
	// Catalog provenance takes precedence even while a target entry remains:
	// removing may already have deleted its configuration and control files.
	for _, d := range m.index.CollaborationDeletions {
		seen[d.Target] = true
		if req.OperationID != "" && d.LaunchID != req.OperationID {
			continue
		}
		message, messageErr := roomHumanMessage(snapshot, d.StartSeq)
		if d.Source != req.RoomIdentity || req.SourceSeq != 0 && d.StartSeq != req.SourceSeq || d.StartHumanID == "" || messageErr != nil || message.Author.ID != d.StartHumanID || !roomVisible(message, req.Caller, true) {
			if req.OperationID != "" {
				return nil, ErrIdentity
			}
			continue
		}
		v := m.collaborationDeletionLaunchViewLocked(d)
		if req.OperationID != "" {
			return v, nil
		}
		if len(matches.Launches) == 20 {
			matches.Truncated = true
			continue
		}
		matches.Launches = append(matches.Launches, v)
	}
	for _, entry := range m.index.Rooms {
		if seen[entry.RoomIdentity] {
			continue
		}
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
	// A lost response while collecting human intent has no target Room yet.
	// Recover the original card read-only through the same source status API.
	startups, err := m.collaborationStartupsLocked(req.RoomIdentity, "")
	if err != nil {
		return nil, err
	}
	for _, s := range startups {
		if req.OperationID != "" && s.ID != req.OperationID || req.SourceSeq != 0 && s.SourceSeq != req.SourceSeq {
			continue
		}
		message, messageErr := roomHumanMessage(snapshot, s.SourceSeq)
		if messageErr != nil || message.Author != s.SourceAuthor || !visibleSource(s.SourceSeq) {
			if req.OperationID != "" {
				return nil, ErrIdentity
			}
			continue
		}
		recorded := false
		for _, entry := range m.index.Rooms {
			if entry.CreateID == s.ID {
				recorded = true
				break
			}
		}
		for _, d := range m.index.CollaborationDeletions {
			if d.LaunchID == s.ID {
				recorded = true
				break
			}
		}
		if recorded {
			continue
		}
		status := "awaiting_confirmation"
		next := "The original human confirms delivery scope in the saved source startup card. Reading starts no Room or workers; do not change IDs or remove confirmation."
		if s.Status == "cancelled" {
			status = "startup_cancelled"
			next = "This startup was cancelled; a new launch requires a new explicit human request."
		} else if s.Status != "waiting" {
			status = "startup_accepted"
			next = "Continue only the original saved human card and its frozen launch input. Inspect original uncertainty; never allocate a replacement ID."
		}
		card := s
		v := collaborationLaunchView{LaunchID: s.ID, SourceSeq: s.SourceSeq, Status: status, Startup: &card, Effects: collaborationLaunchEffects{Room: "not_started", Workspace: "not_started", Lead: "not_started", Dispatch: "not_started"}, Query: collaborationLaunchStatusQuery{OperationID: s.ID}, NextAction: next}
		if status == "startup_accepted" {
			v.Effects = collaborationLaunchEffects{Room: "unknown", Workspace: "unknown", Lead: "unknown", Dispatch: "unknown"}
		}
		if req.OperationID != "" {
			return v, nil
		}
		if len(matches.Launches) == 20 {
			matches.Truncated = true
			continue
		}
		matches.Launches = append(matches.Launches, v)
	}
	// Account selection precedes any execution reservation. Recover its existing
	// card from the original launch ID without creating cards or querying accounts.
	if req.OperationID != "" && len(matches.Launches) == 0 {
		selections, err := m.platformSelectionsLocked()
		if err != nil {
			return nil, err
		}
		for _, s := range selections {
			if s.Input.Kind != "account" || s.ID != collaborationLaunchAccountID(req.OperationID, s.Input.Origin) {
				continue
			}
			message, messageErr := roomHumanMessage(snapshot, s.Source.Seq)
			if s.MemberIdentity != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) || messageErr != nil || message.Author != s.Source.Author || !visibleSource(s.Source.Seq) {
				return nil, ErrIdentity
			}
			return collaborationLaunchAccountChoice(collaborationConversationRequest{OperationID: req.OperationID, Input: collaborationSelection{SourceSeq: s.Source.Seq}}, s), nil
		}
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
	cause       error
	Launch      collaborationLaunchView
	OperationID string // optional source control operation, distinct from launch
	Outcome     string // optional source operation outcome
}

func (e *collaborationLaunchError) Error() string { return e.cause.Error() }
func (e *collaborationLaunchError) Unwrap() error { return e.cause }
