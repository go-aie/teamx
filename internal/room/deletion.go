package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Called with mu held. The persisted phase records authorization to remove
// data only after execution has settled. A restart never replays this operation.
func (m *roomManager) startDeletion(target RoomIdentity) (roomSummary, error) {
	return m.startDeletionWithRecord(target, nil)
}

func (m *roomManager) startDeletionWithRecord(target RoomIdentity, record *collaborationDeletionRecord) (roomSummary, error) {
	if m.closing {
		return roomSummary{}, ErrClosing
	}
	if err := m.store.check(true); err != nil {
		return roomSummary{}, err
	}
	if record := m.index.DefaultAssistant; record != nil && record.RoomIdentity == target && record.Status != "deleting" {
		return roomSummary{}, fmt.Errorf("%w: the default assistant cannot be deleted; pause it or restart the conversation instead", ErrConflict)
	}
	if m.roomBusyLocked(target) {
		return roomSummary{}, ErrBusy
	}
	if rt := m.runtimes[target]; rt != nil {
		if rt.ending {
			return roomSummary{}, ErrBusy
		}
	}
	next := m.copyIndex()
	at := -1
	for i, e := range next.Rooms {
		if e.RoomIdentity == target {
			at = i
			break
		}
	}
	if at < 0 {
		return roomSummary{}, ErrIdentity
	}
	e := &next.Rooms[at]
	if e.GroupChange != nil || e.Retiring != nil {
		return roomSummary{}, ErrBusy
	}
	if record != nil {
		if record.Target != target || validateCollaborationDeletion(*record) != nil {
			return roomSummary{}, ErrIdentity
		}
		found := false
		for _, saved := range next.CollaborationDeletions {
			if saved.Target == target {
				if !sameCollaborationDeletion(saved, *record) {
					return roomSummary{}, ErrConflict
				}
				found = true
			}
		}
		if !found {
			next.CollaborationDeletions = append(next.CollaborationDeletions, *record)
		}
	}
	if e.Status != "deleting" {
		phase := "closing"
		if e.Status == "creating" {
			// Reservation may have committed before its directory was created.
			if _, err := os.Lstat(m.roomDir(e.RoomID)); errors.Is(err, os.ErrNotExist) {
				phase = "removing"
			}
		}
		e.Status, e.DeletionPhase, e.Initialization = "deleting", phase, nil
	}
	e.Error, e.UpdatedAt = "", time.Now().UTC()
	if next.DefaultAssistant != nil && next.DefaultAssistant.RoomIdentity == target {
		next.DefaultAssistant.Status = "deleting"
		next.DefaultAssistant.ErrorCode, next.DefaultAssistant.Error, next.DefaultAssistant.NextStep = "", "", ""
	}
	if err := m.saveIndex(next); err != nil {
		return roomSummary{}, err
	}
	if loop := m.collaborationDispatchers[target]; loop != nil {
		loop.cancel()
		if pending := loop.scopeRead; pending != nil {
			pending.cancel()
		}
	}
	rt := m.reserveRuntimeLocked(target)
	if rt.service != nil {
		rt.service.beginClosing()
		m.catalogChangedLocked()
	}
	m.notifications.CancelRoomLocked(target)
	m.cancelPlatformCallsLocked(func(c *platformCall) bool { return c.owner == target })
	go m.runDeletion(e.roomSummary, rt)
	return e.roomSummary, nil
}

func (m *roomManager) runDeletion(target roomSummary, rt *roomRuntime) {
	var runErr error
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if runErr != nil {
			next := m.copyIndex()
			for i := range next.Rooms {
				if next.Rooms[i].RoomIdentity == target.RoomIdentity {
					next.Rooms[i].Error = runErr.Error()
					if err := m.saveIndex(next); err != nil {
						m.index.Rooms[i].Error = errors.Join(runErr, err).Error()
					}
					break
				}
			}
		}
		m.finishRuntimeLocked(rt, runErr)
		if runErr == nil {
			delete(m.runtimes, target.RoomIdentity)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
	m.mu.Lock()
	loop := m.collaborationDispatchers[target.RoomIdentity]
	var scope *collaborationScopeRead
	if loop != nil {
		scope = loop.scopeRead
	}
	m.mu.Unlock()
	// No dispatcher or independent explicit scope query may outlive removal.
	if loop != nil {
		select {
		case <-loop.done:
		case <-ctx.Done():
			runErr = ctx.Err()
		}
	}
	if runErr == nil && scope != nil {
		select {
		case <-scope.done:
		case <-ctx.Done():
			runErr = ctx.Err()
		}
	}
	if runErr == nil {
		runErr = m.stopRoomGrants(ctx, target.RoomIdentity)
	}
	if runErr == nil {
		runErr = m.waitPlatformCalls(ctx, &target.RoomIdentity)
	}
	if runErr == nil {
		runErr = m.notifications.QuiesceRoom(ctx, target.RoomIdentity)
	}
	cancel()
	if runErr != nil {
		runErr = fmt.Errorf("notification query cleanup: %w", runErr)
		return
	}
	m.mu.Lock()
	active, _ := m.runtimeServiceLocked(target.RoomIdentity)
	m.mu.Unlock()
	if active != nil && active.info.RoomIdentity == target.RoomIdentity {
		ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		err := active.close(ctx)
		cancel()
		released := active.store.directoryReleased()
		if released && err == nil {
			m.mu.Lock()
			m.setRuntimeServiceLocked(target.RoomIdentity, nil)
			m.mu.Unlock()
		}
		if err != nil {
			runErr = fmt.Errorf("Room cleanup: %w", err)
			return
		}
	}
	if x := m.settings.computer; x != nil && x.members != nil {
		if err := x.members.stopRoom(context.Background(), target.RoomIdentity); err != nil {
			runErr = err
			return
		}
	}
	if target.DeletionPhase != "removing" {
		m.mu.Lock()
		entry, entryErr := m.workspaceRoom(target.RoomIdentity)
		if entryErr == nil && entry.Selection.Collaboration {
			entryErr = m.collaborationDeletionJournalSettledLocked(target.RoomIdentity, false)
		}
		m.mu.Unlock()
		if entryErr != nil {
			runErr = entryErr
			return
		}
		if err := m.checkDeletionSettled(target.RoomIdentity); err != nil {
			runErr = err
			return
		}
		m.mu.Lock()
		next := m.copyIndex()
		for i := range next.Rooms {
			if next.Rooms[i].RoomIdentity == target.RoomIdentity {
				next.Rooms[i].DeletionPhase = "removing"
			}
		}
		runErr = m.saveIndex(next)
		m.mu.Unlock()
		if runErr != nil {
			return
		}
	}
	// Scope deletion to the generated Room directory. RemoveAll unlinks nested
	// symlinks; it does not follow them into external projects or team templates.
	dir := m.roomDir(target.RoomID)
	if runErr = os.RemoveAll(dir); runErr != nil {
		return
	}
	if runErr = syncDirectory(filepath.Dir(dir)); errors.Is(runErr, os.ErrNotExist) {
		runErr = syncDirectory(m.store.dir) // No Room directory was ever created.
	}
	if runErr != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.copyIndex()
	next.Rooms = next.Rooms[:0]
	for _, e := range m.index.Rooms {
		if e.RoomIdentity != target.RoomIdentity {
			next.Rooms = append(next.Rooms, e)
		}
	}
	next.WorkspaceOperations = next.WorkspaceOperations[:0]
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity != target.RoomIdentity {
			next.WorkspaceOperations = append(next.WorkspaceOperations, op)
		}
	}
	next.OwnedRooms = nil
	for _, owner := range m.index.OwnedRooms {
		if owner != target.RoomIdentity {
			next.OwnedRooms = append(next.OwnedRooms, owner)
		}
	}
	next.Opens = nil
	next.forgetShutdown(target.RoomIdentity)
	for _, op := range m.index.Opens {
		if op.RoomIdentity != target.RoomIdentity {
			next.Opens = append(next.Opens, op)
		}
	}
	if next.DefaultAssistant != nil && next.DefaultAssistant.RoomIdentity == target.RoomIdentity {
		next.DefaultAssistant.Status = "deleted"
	}
	for i := range next.CollaborationDeletions {
		if next.CollaborationDeletions[i].Target == target.RoomIdentity {
			next.CollaborationDeletions[i].DeletedAt = time.Now().UTC()
		}
	}
	runErr = m.saveIndex(next)
	if runErr == nil {
		delete(m.collaborationDispatchers, target.RoomIdentity)
		m.notifications.ForgetRoomLocked(target.RoomIdentity)
		delete(m.notificationGroups, target.RoomIdentity)
	}
}

func (m *roomManager) checkDeletionSettled(target RoomIdentity) error {
	if err := m.checkWorkspacePreparationSettled(target.RoomID); err != nil {
		return err
	}
	dir := m.roomDir(target.RoomID)
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrInvalid
	}
	// Hold the original Store lock while validating the saved roster and
	// checking execution evidence for each membership.
	lock, err := lockDirectory(dir)
	if err != nil {
		return err
	}
	defer unlockDirectory(lock)
	if _, err := os.Stat(filepath.Join(dir, "room.json")); errors.Is(err, os.ErrNotExist) {
		// An interrupted creation has not published a Room or opened a backend.
		if _, err := os.Lstat(filepath.Join(dir, "agents")); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: incomplete Room has private execution data", ErrInvalid)
		}
		var config managedRoomConfig
		if err := readSnapshot(filepath.Join(dir, "room-config.json"), &config, maxPrivateFileBytes); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else if config.RoomIdentity != target {
			return ErrIdentity
		}
		return nil
	}
	members, err := deletionMembers(dir, target)
	if err != nil {
		return err
	}
	for _, member := range members {
		identity := MemberIdentity{RoomIdentity: target, AgentID: member.AgentID, MembershipID: member.MembershipID}
		path := filepath.Join(dir, "agents", member.MembershipID, "session.json")
		ref, exists, err := readSessionReference(path, identity)
		if err != nil {
			return err
		}
		if ref.Pending {
			continue // A rotation commits only after old cleanup; history is checked below.
		}
		if exists {
			backend := ref.Directory
			if err := checkSessionGenerationSettled(filepath.Join(filepath.Dir(path), backend)); err != nil {
				return fmt.Errorf("private Session %s has no verified settlement: %w", member.AgentID, err)
			}
		} else {
			var agent AgentSnapshot
			err := readSnapshot(filepath.Join(filepath.Dir(path), "agent.json"), &agent, maxPrivateFileBytes)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if agent.validate() != nil || agent.MemberIdentity != identity {
				return ErrIdentity
			}
			if agent.Turn != nil && !legacySessionAdmissionFailure(SessionOptions{MemberIdentity: identity, StatePath: path}, agent) {
				return fmt.Errorf("%w: Room has a recorded turn without backend settlement", ErrInvalid)
			}
		}
	}
	// Check historical generations and removed memberships too; no backend
	// directory is discarded solely because the current reference moved on.
	agents, err := os.ReadDir(filepath.Join(dir, "agents"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, agent := range agents {
		if !agent.IsDir() {
			return fmt.Errorf("%w: invalid private member directory", ErrInvalid)
		}
		path := filepath.Join(dir, "agents", agent.Name())
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			// Model and capability snapshots are ordinary files beside a generation.
			// The execution directory and external fence are checked separately.
			metadata := strings.HasSuffix(entry.Name(), ".model.json") && validSessionGeneration(strings.TrimSuffix(entry.Name(), ".model.json")) || strings.HasSuffix(entry.Name(), ".computer.json") && validSessionGeneration(strings.TrimSuffix(entry.Name(), ".computer.json"))
			if entry.Type().IsRegular() && metadata {
				continue
			}
			if !isSessionGenerationEntry(entry.Name()) {
				continue
			}
			if !entry.IsDir() {
				return fmt.Errorf("%w: invalid backend directory %s", ErrInvalid, entry.Name())
			}
			if err := checkSessionGenerationSettled(filepath.Join(path, entry.Name())); err != nil {
				return fmt.Errorf("private Session %s/%s has no verified settlement: %w", agent.Name(), entry.Name(), err)
			}
		}
	}
	return nil
}

type deletionMember struct {
	AgentID      string `json:"agent_id"`
	MembershipID string `json:"membership_id"`
}

// Deletion accepts only the current validated snapshot, like normal loading.
func deletionMembers(dir string, expected RoomIdentity) ([]deletionMember, error) {
	state, err := readPublishedRoom(dir, expected)
	if err != nil {
		return nil, err
	}
	if state.Members == nil || len(state.Members) > maxMembers {
		return nil, ErrInvalid
	}
	agents, memberships := map[string]bool{}, map[string]bool{}
	for _, member := range state.Members {
		if !validText(member.AgentID) || !safeMembershipID(member.MembershipID) || agents[member.AgentID] || memberships[member.MembershipID] {
			return nil, ErrIdentity
		}
		agents[member.AgentID], memberships[member.MembershipID] = true, true
	}
	members := make([]deletionMember, 0, len(state.Members))
	for _, m := range state.Members {
		members = append(members, deletionMember{m.AgentID, m.MembershipID})
	}
	return members, nil
}
