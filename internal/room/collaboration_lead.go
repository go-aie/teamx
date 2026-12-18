package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// A receipt in the original launch control owner distinguishes unfinished
// preparation from a later permission gap. Replaying launch cannot repair the latter.
type collaborationLeadPreparation struct {
	Member          MemberIdentity `json:"member"`
	PlatformID      string         `json:"platform_id"`
	PlatformVersion uint64         `json:"platform_version"`
	BindingRevision uint64         `json:"binding_revision"`
}

func (p collaborationLeadPreparation) matches(d collaboration.Definition) bool {
	d = collaborationToolDefinition(d)
	return p.Member == d.Lead && p.PlatformID == collaborationTaskAccess(d).PlatformID && p.PlatformVersion == collaborationTaskAccess(d).PlatformVersion
}

// Both the human HTTP creation flow and source-conversation launch use the
// same startup preparation before the existing lead/tool receipt.
func (m *roomManager) prepareCollaborationLeadWithEpic(ctx context.Context, req collaborationExecutionRequest) (collaborationControl, error) {
	m.mu.Lock()
	err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	if err == nil {
		entry, e := m.workspaceRoom(req.RoomIdentity)
		err = e
		if err == nil && (entry.CreateID != req.OperationID || !entry.Selection.Collaboration) {
			err = ErrIdentity
		}
	}
	m.mu.Unlock()
	if err != nil {
		return collaborationControl{}, err
	}
	if err = m.prepareCollaborationEpic(ctx, req.RoomIdentity); err != nil {
		return collaborationControl{}, err
	}
	return m.prepareCollaborationLead(req)
}

func (m *roomManager) prepareCollaborationLead(req collaborationExecutionRequest) (collaborationControl, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return collaborationControl{}, err
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil || entry.CreateID != req.OperationID || !entry.Selection.Collaboration {
		return collaborationControl{}, ErrIdentity
	}
	c, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return collaborationControl{}, err
	}
	v, err := m.loadCollaborationControl(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	// Human controls and completed launch effects always win over replay.
	if v.Paused || v.DispatchPaused || v.Ended || v.Pending != "" || v.DispatchEnabled {
		return v, nil
	}
	d := collaborationToolDefinition(c.Collaboration.Definition)
	if v.LeadPreparation != nil {
		if !v.LeadPreparation.matches(d) {
			return v, ErrIdentity
		}
		if reason := m.collaborationLeadToolReasonLocked(d); reason != "" {
			return v, collaborationLeadPreparationError(reason)
		}
		return v, nil
	}
	// Old control records are never retroactively treated as unfinished new launches.
	if c.Collaboration.Definition.CodePolicy == nil && (v.Revision != 1 || len(v.Receipts) != 0) {
		return v, ErrConflict
	}
	journal, err := m.loadCollaborationJournal(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	for _, a := range journal.Assignments {
		_, err := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
		if err == nil || a.Phase == "archived" {
			return v, collaborationLeadPreparationError("lead_preparation_not_recorded")
		}
		if !errors.Is(err, os.ErrNotExist) {
			return v, err
		}
	}
	if !m.collaborationEpicReady(c, v) || c.Workspace == nil || c.Workspace.Repository == nil || c.Workspace.Binding == nil {
		return v, ErrConflict
	}
	if !m.collaborationProviderAvailable(d.Root.Provider) {
		return v, hostToolUnavailable("managed_repository")
	}
	if _, err := m.normalizeWorkspaceDirectories(c, *c.Workspace, true); err != nil {
		return v, err
	}
	b := c.Workspace.Binding
	if b.Provider != d.Root.Provider || b.URL != d.Root.Instance || b.Project != d.Root.Scope || b.PlatformID != collaborationTaskAccess(d).PlatformID || c.Workspace.Repository.Kind != d.Root.Provider || c.Workspace.Repository.URL != d.Root.Instance+"/"+d.Root.Scope {
		return v, ErrConflict
	}
	if err := m.bindCollaborationMemberToolLocked(req, d, d.Lead); err != nil {
		reason := m.collaborationLeadToolReasonLocked(d)
		if reason == "" {
			reason = "lead_preparation_unavailable"
		}
		return v, &requestDiagnostic{cause: err, Reason: reason, Message: "collaboration lead tool preparation is blocked", Hint: "Inspect the exact lead member platform configuration. Keep the original launch ID and input; explicit disabled bindings and account changes require operator repair."}
	}
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	v.LeadPreparation = &collaborationLeadPreparation{d.Lead, collaborationTaskAccess(d).PlatformID, collaborationTaskAccess(d).PlatformVersion, f.Revision}
	v.Revision++
	return v, m.saveCollaborationControl(v)
}

func collaborationLeadPreparationError(reason string) error {
	return &requestDiagnostic{cause: ErrConflict, Reason: reason, Message: "the launch lead tool is unavailable", Hint: "Use the existing member platform configuration to explicitly repair this lead. Launch replay does not restore revoked tools."}
}

// Called on the original binding writer and maintenance path. The binding's
// target revision is the stable event identity; no new message cursor is stored.
// Caller holds m.mu; Room publication never calls back into the manager.
func (m *roomManager) notifyCollaborationLeadToolLocked(ctx context.Context, id RoomIdentity) error {
	svc, _ := m.runtimeServiceLocked(id)
	if svc == nil {
		return nil
	}
	entry, err := m.workspaceRoom(id)
	if err != nil || !entry.Selection.Collaboration {
		return err
	}
	c, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return err
	}
	d := collaborationToolDefinition(c.Collaboration.Definition)
	if m.collaborationLeadToolReasonLocked(d) != "" {
		return nil
	}
	f, err := m.readToolBindingsLocked(id)
	if err != nil {
		return err
	}
	typ, _ := m.platformCatalog.Types().LookupType(d.Root.Provider)
	b := tool.Binding{AgentID: d.Lead.AgentID, MembershipID: d.Lead.MembershipID, Tool: typ.ToolType, PlatformID: collaborationTaskAccess(d).PlatformID}
	revision := f.TargetRevisions[toolBindingKey(b)]
	if revision == 0 {
		return nil
	} // Historical bindings have no new enable evidence.
	eventID := collaborationDerivedID("lead-tool", d.Lead.MembershipID, fmt.Sprint(revision))
	state, err := svc.store.LoadRoom()
	if err != nil {
		return err
	}
	event := RoomEvent{ID: eventID, Kind: "collaboration_lead_tool_ready", OperationID: eventID, ResultVersion: revision, ResultRef: "collaboration/lead-tool", Targets: []string{d.Lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}
	if _, ok := state.EventReceipts[roomEventKey(event)]; ok {
		return nil
	}
	use, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err = callRoomWrite[PostReceipt](use, svc.room, AppendRoomEvent{RoomIdentity: id, Event: event, Summary: "The selected collaboration platform tool is configured for the lead. Inspect current scope and delivery evidence and continue authorized technical verification; human pause/end and execution controls remain in force.", CreatedAt: time.Now().UTC()})
	return err
}
