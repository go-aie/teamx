package room

import (
	"reflect"
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func validateCollaborationJournalRecords(e roomIndexEntry, c managedRoomConfig, j collaborationJournal, catalog *platforms.Catalog) error {
	return validateCollaborationJournalReadRecords(e, c, j, catalog, false)
}

// Read projections must be able to explain competing task responsibilities.
// All other record/roster checks and every write admission remain strict.
func validateCollaborationJournalReadRecords(e roomIndexEntry, c managedRoomConfig, j collaborationJournal, catalog *platforms.Catalog, allowTaskConflict bool) error {
	seenIDs, seenOps, seenMembers, seenAgents := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	activeTasks := map[taskapi.TaskRef]bool{}
	active := 0
	var pending *collaborationMemberRecord
	for _, a := range j.Assignments {
		if !safeMembershipID(a.ID) || !safeMembershipID(a.PrepareID) || !safeMembershipID(a.Worker.MembershipID) || !safeMembershipID(a.Worker.AgentID) ||
			seenIDs[a.ID] || seenOps[a.PrepareID] || seenMembers[a.Worker.MembershipID] || seenAgents[a.Worker.AgentID] || a.Worker.RoomIdentity != j.RoomIdentity ||
			a.Worker.AgentID == c.Collaboration.Definition.Lead.AgentID || a.Worker.MembershipID == c.Collaboration.Definition.Lead.MembershipID {
			return ErrInvalid
		}
		seenIDs[a.ID], seenOps[a.PrepareID], seenMembers[a.Worker.MembershipID], seenAgents[a.Worker.AgentID] = true, true, true, true
		if a.RetireID != "" {
			if !safeMembershipID(a.RetireID) || seenOps[a.RetireID] {
				return ErrInvalid
			}
			seenOps[a.RetireID] = true
		}
		if (a.Phase == "retiring" || a.Phase == "archived") != (a.RetireID != "") {
			return ErrInvalid
		}
		if !slices.Contains(c.Collaboration.Definition.Tasks, a.Task) {
			return ErrInvalid
		}
		presetFound := false
		for _, preset := range c.Collaboration.WorkerPresets {
			if preset.AgentID == a.Preset {
				presetFound = true
				preset.AgentID, preset.MembershipID = a.Worker.AgentID, a.Worker.MembershipID
				preset.Runner = managedRunner(c, a.Worker.AgentID)
				preset.Workspace = workspaceMemberPath(*c.Workspace, a.Worker.MembershipID)
				// Archived directories may predate a subsequent explicit Room Workspace change.
				if a.Phase == "archived" {
					preset.Workspace = a.Member.Workspace
				}
				if a.WorkspacePreparation != nil {
					preset = applyCollaborationWorkspace(preset, *a.WorkspacePreparation)
				}
				if !reflect.DeepEqual(preset, a.Member) {
					return ErrIdentity
				}
			}
		}
		if !presetFound {
			return ErrInvalid
		}
		if a.RetiredMember != nil {
			member := a.RetiredMember
			if member.AgentID != a.Worker.AgentID || member.MembershipID != a.Worker.MembershipID || member.Participation != ParticipationWorker || member.Runner != a.Member.Runner {
				return ErrIdentity
			}
		}
		if a.Phase == "archived" && a.RetiredMember == nil {
			return ErrInvalid
		}
		if a.ReadProof != nil {
			p := a.ReadProof
			c := p.Confirmation
			if a.RetiredMember == nil || c.RoomIdentity != j.RoomIdentity || c.AgentID != a.Worker.AgentID || c.MembershipID != a.Worker.MembershipID || c.ReadThrough > a.RetiredMember.ReadThrough || p.Digest != p.digest() {
				return ErrInvalid
			}
		}
		if a.Phase != "archived" {
			active++
			if activeTasks[a.Task] && !allowTaskConflict {
				return ErrInvalid
			}
			activeTasks[a.Task] = true
		}
		if j.Pending != nil && a.ID == j.Pending.AssignmentID {
			copy := a
			pending = &copy
		}
	}
	if active > collaboration.MaxParallelWorkers || len(j.Assignments) > collaboration.MaxTasks {
		return ErrCapacity
	}
	p := j.Pending
	if p == nil {
		for _, a := range j.Assignments {
			if a.Phase == "preparing" || a.Phase == "retiring" {
				return ErrInvalid
			}
		}
		return nil
	}
	if pending == nil || p.Before.RoomIdentity != j.RoomIdentity || p.After.RoomIdentity != j.RoomIdentity ||
		validateInitialization(e, roomInitialization{Config: p.Before}, catalog) != nil || validateInitialization(e, roomInitialization{Config: p.After}, catalog) != nil {
		return ErrInvalid
	}
	before, after := p.Before, p.After
	after.Members = before.Members
	if !reflect.DeepEqual(before, after) {
		return ErrConflict
	}
	if p.Preparation != nil && (p.Action != "prepare" || p.Phase != "preparing" || (p.Preparation.Phase != "starting" || p.Preparation.PID != 0) && (p.Preparation.Phase != "running" || p.Preparation.PID <= 0)) {
		return ErrInvalid
	}
	wanted := slices.Clone(p.Before.Members)
	switch p.Action {
	case "prepare":
		if p.OperationID != pending.PrepareID || pending.Phase != "preparing" || p.Phase != "preparing" && p.Phase != "committing" {
			return ErrInvalid
		}
		if slices.ContainsFunc(wanted, func(m managedMember) bool { return m.MembershipID == pending.Worker.MembershipID }) {
			return ErrConflict
		}
		wanted = append(wanted, pending.Member)
	case "retire":
		if p.OperationID != pending.RetireID || pending.Phase != "retiring" || p.Phase != "retiring" && p.Phase != "committing" {
			return ErrInvalid
		}
		if !slices.ContainsFunc(wanted, func(m managedMember) bool { return reflect.DeepEqual(m, pending.Member) }) {
			return ErrConflict
		}
		wanted = slices.DeleteFunc(wanted, func(m managedMember) bool { return m.MembershipID == pending.Worker.MembershipID })
	default:
		return ErrInvalid
	}
	if !reflect.DeepEqual(wanted, p.After.Members) {
		return ErrConflict
	}
	return nil
}

func (m *roomManager) validateCollaborationWorkspaceRoster(c managedRoomConfig, op workspaceOperation) error {
	j, err := m.loadCollaborationJournal(c.RoomIdentity)
	if err != nil {
		return err
	}
	lead := c.Collaboration.Definition.Lead
	for _, member := range op.Members {
		known := member.AgentID == lead.AgentID && member.MembershipID == lead.MembershipID
		for _, a := range j.Assignments {
			known = known || member.AgentID == a.Worker.AgentID && member.MembershipID == a.Worker.MembershipID
		}
		if !known {
			return ErrIdentity
		}
	}
	return nil
}
