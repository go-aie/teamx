package room

import (
	"fmt"
	"slices"
)

// Frozen creation sources must agree even after their templates disappear.
func validRoomSource(e roomIndexEntry) bool {
	if (e.RosterRevision == 0) != (e.OriginalGroup == nil) {
		return false
	}
	if e.OriginalGroup != nil && (!e.assistantGroup() || len(e.OriginalGroup.Sources) == 0 ||
		e.OriginalGroup.Scheduling != e.Selection.Group.Scheduling || !validSelection(e.creationSelection())) {
		return false
	}
	if old := e.Retiring; old != nil {
		if e.OriginalGroup == nil || e.Status != "ready" || e.GroupChange != nil ||
			!safeMembershipID(old.MembershipID) || !teamIdentifier(old.AgentID) || e.AgentNames[old.MembershipID].AgentID != old.AgentID ||
			old.Runner != groupRunner(old.AgentID, "", "") && !old.Runner.validRemoteMember(false, old.AgentID) {
			return false
		}
	}
	return validSelection(e.Selection) && e.Selection.TeamID == e.TeamID &&
		e.Selection.AgentRoleID == e.AgentRoleID && e.Selection.IsDirect == e.IsDirect
}

func (m *roomManager) validateRoomSnapshot(c managedRoomConfig) error {
	snapshot, err := readPublishedRoom(m.roomDir(c.RoomID), c.RoomIdentity)
	if err != nil {
		return err
	}
	return checkManagedSnapshotIdentity(c, snapshot)
}

func validateManagedSnapshot(c managedRoomConfig, snapshot RoomSnapshot) error {
	if err := snapshot.validate(); err != nil {
		return fmt.Errorf("%w: room.json: %w", ErrInvalid, err)
	}
	return checkManagedSnapshotIdentity(c, snapshot)
}

func (c managedRoomConfig) roomVersion() int {
	if isCollaborationConfig(c.Version) {
		return collaborationRoomVersion
	}
	return formatVersion
}

func checkManagedSnapshotIdentity(c managedRoomConfig, snapshot RoomSnapshot) error {
	if snapshot.Version != c.roomVersion() {
		return ErrVersion
	}
	// A group has no template or direct role. Freeze the complete ordered
	// roster, including local peers. Templates cannot acquire a remote runner.
	group := !c.IsDirect && c.TeamID == "" && c.Version == managedConfigVersion
	if !group && !c.IsDirect && snapshot.hasRemoteMember() {
		return ErrIdentity
	}
	if group || isCollaborationConfig(c.Version) {
		if len(c.Members) != len(snapshot.Members) {
			return ErrIdentity
		}
		for i, configured := range c.Members {
			matches := func(saved MemberState) bool {
				return configured.AgentID == saved.AgentID && configured.MembershipID == saved.MembershipID && configured.JoinedAfter == saved.JoinedAfter && configured.Participation == saved.Participation && configured.Runner == saved.Runner
			}
			if group && !matches(snapshot.Members[i]) || !group && !slices.ContainsFunc(snapshot.Members, matches) {
				return ErrIdentity
			}
		}
	}
	if snapshot.RoomIdentity != c.RoomIdentity || snapshot.IsDirect != c.IsDirect {
		return fmt.Errorf("%w: room snapshot and configuration disagree", ErrIdentity)
	}
	if c.IsDirect && (len(c.Members) != 1 || snapshot.Members[0].AgentID != c.Members[0].AgentID ||
		snapshot.Members[0].MembershipID != c.Members[0].MembershipID || snapshot.Members[0].Runner != c.Members[0].Runner) {
		return fmt.Errorf("%w: direct conversation membership differs from creation", ErrIdentity)
	}
	return nil
}
