package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
)

// A receipt records settlement, never permission to replay an execution. It is
// invalidated durably before the next assembly acquires external resources.
type roomShutdown struct {
	RoomIdentity
	Error          string `json:"error,omitempty"`
	BackendSettled *bool  `json:"backend_settled,omitempty"`
}

func (index *roomsIndex) forgetShutdown(id RoomIdentity) {
	kept := index.Shutdowns[:0]
	for _, record := range index.Shutdowns {
		if record.RoomIdentity != id {
			kept = append(kept, record)
		}
	}
	index.Shutdowns = kept
}

// Reserve before inspecting disk. Recovery is independent of the old UI
// selection and one slow or broken Room cannot hold up any other Room.
func (m *roomManager) restoreRuntimes() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing {
		return ErrClosing
	}
	if err := m.store.check(true); err != nil {
		return err
	}
	if m.recoveryStarted {
		return nil
	}
	m.recoveryStarted = true
	for _, entry := range m.index.Rooms {
		if entry.Selection.Collaboration && entry.Status == "ready" {
			control, err := m.loadCollaborationControl(entry.RoomIdentity)
			if err != nil {
				return err
			}
			if control.DispatchEnabled && !control.Ended {
				m.startCollaborationDispatchLocked(entry.RoomIdentity)
			}
		}
	}
	for _, entry := range m.index.Rooms {
		if entry.Status == "creating" || m.runtimes[entry.RoomIdentity] != nil {
			continue
		}
		m.beginRestoreLocked(entry)
	}
	return nil
}

func (m *roomManager) beginRestoreLocked(entry roomIndexEntry) {
	rt := m.reserveRuntimeLocked(entry.RoomIdentity)
	rt.status, rt.err = "opening", ""
	m.catalogChangedLocked()
	go m.restoreRuntime(entry, rt)
}

func (index *roomsIndex) shutdownRecord(id RoomIdentity) roomShutdown {
	for _, record := range index.Shutdowns {
		if record.RoomIdentity == id {
			return record
		}
	}
	return roomShutdown{}
}

// Recheck only failed direct conversations. Ordinary closed rooms stay lazy.
func (m *roomManager) restoreAfterModelChangeLocked(id RoomIdentity) {
	rt := m.runtimes[id]
	if m.closing || m.roomBusyLocked(id) || rt == nil || rt.service != nil || rt.status != "failed" || m.index.shutdownRecord(id).Error == "" {
		return
	}
	for _, entry := range m.index.Rooms {
		if entry.RoomIdentity == id && entry.IsDirect && entry.Status == "ready" {
			m.beginRestoreLocked(entry)
			return
		}
	}
}

func (m *roomManager) recoveryOperationErrorLocked(entry roomIndexEntry) error {
	if entry.Status == "deleting" {
		return fmt.Errorf("%w: deletion %s requires explicit retry", ErrBusy, entry.DeletionPhase)
	}
	if err := m.checkWorkspaceOperations(entry.RoomIdentity); err != nil {
		return fmt.Errorf("workspace recovery requires explicit retry: %w", err)
	}
	var open *roomOpen
	for i := len(m.index.Opens) - 1; i >= 0; i-- {
		op := m.index.Opens[i]
		if op.RoomIdentity == entry.RoomIdentity {
			open = &op
			break
		}
	}
	if open != nil && open.Status != "completed" {
		return fmt.Errorf("open %s requires explicit retry: %s", open.OpenID, open.Error)
	}
	return nil
}

func (m *roomManager) restoreRuntime(entry roomIndexEntry, rt *roomRuntime) {
	m.mu.Lock()
	err := m.recoveryOperationErrorLocked(entry)
	shutdown := m.index.shutdownRecord(entry.RoomIdentity)
	m.mu.Unlock()
	needed := false
	if err == nil {
		needed, err = m.runtimeRecoveryNeeded(rt.operationContext, entry.RoomIdentity, shutdown)
	}
	m.mu.Lock()
	if err == nil && m.closing {
		err = ErrClosing
	}
	if err != nil || !needed {
		m.finishRuntimeLocked(rt, err)
		m.mu.Unlock()
		return
	}
	next := m.copyIndex()
	next.OwnedRooms = appendOwner(next.OwnedRooms, entry.RoomIdentity)
	next.forgetShutdown(entry.RoomIdentity)
	err = m.saveIndex(next)
	if err != nil {
		m.finishRuntimeLocked(rt, err)
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	m.runOpen(roomOpen{RoomIdentity: entry.RoomIdentity}, rt)
}

// A short-lived directory lock can outlast the previous service. Only retry
// acquisition, before touching any Room state or admitting an execution.
func (m *roomManager) recoveryStore(ctx context.Context, owner RoomIdentity) (*Store, error) {
	for attempt := 0; ; attempt++ {
		store, err := openStoreWithCatalog(m.roomDir(owner.RoomID), owner.RoomID, nil, m.platformCatalog)
		if !errors.Is(err, ErrLocked) || attempt >= 2 {
			return store, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond << attempt):
		}
	}
}

// Older receipts stored only text. Attribute a single backend diagnostic
// to the current failed turn, never an unrelated or joined cleanup failure.
// The caller still requires independent exit and business checks.
func matchesDirectClose(opts SessionOptions, generation string, turn *TurnRecord, failure string) bool {
	if turn == nil || turn.Status != "failed" ||
		turn.WorkGeneration != generation || failure == "" || strings.Contains(failure, "\n") ||
		!strings.HasSuffix(turn.Error, "\n"+failure) {
		return false
	}
	dir := filepath.Join(filepath.Dir(opts.StatePath), generation)
	classifier, ok := savedFactory(dir).(agent.FailureClassifier)
	return ok && classifier.ClassifyDiagnostic(failure).ResumeUnsupported
}

// An untouched or wholly paused, settled team stays lazy. Inspect only the
// authoritative roster, including enable intent even if ownership was absent in
// an old index. Actual execution eligibility remains loadMembers' responsibility.
func (m *roomManager) runtimeRecoveryNeeded(ctx context.Context, owner RoomIdentity, shutdown roomShutdown) (bool, error) {
	store, err := m.recoveryStore(ctx, owner)
	if err != nil {
		return false, err
	}
	defer store.Close()
	state, err := store.LoadRoom()
	if err != nil {
		return false, err
	}
	if state.RoomIdentity != owner {
		return false, ErrIdentity
	}
	var inspection error
	if shutdown.Error != "" {
		inspection = fmt.Errorf("previous Room shutdown requires inspection: %s", shutdown.Error)
		if shutdown.BackendSettled != nil && !*shutdown.BackendSettled {
			return false, inspection
		}
		if store.repairedDirectShutdown(state, shutdown.Error) {
			inspection = nil
		} else if len(state.Members) == 0 || shutdown.BackendSettled == nil && (!state.IsDirect || len(state.Members) != 1) {
			return false, inspection
		}
	}
	_, calendarErr := os.Stat(filepath.Join(store.dir, "calendar", "state.json"))
	if calendarErr != nil && !errors.Is(calendarErr, os.ErrNotExist) {
		return false, calendarErr
	}
	needed := calendarErr == nil
	m.mu.Lock()
	entries := append([]roomIndexEntry(nil), m.index.Rooms...)
	m.mu.Unlock()
	for _, entry := range entries {
		if entry.RoomIdentity != owner || !entry.Selection.Collaboration {
			continue
		}
		j, e := m.loadCollaborationJournal(owner)
		if e != nil {
			return false, e
		}
		for _, a := range j.Assignments {
			if a.Phase != "prepared" {
				continue
			}
			run, e := m.loadCollaborationExecution(owner, a.ID)
			if e != nil && !errors.Is(e, os.ErrNotExist) {
				return false, e
			}
			if e == nil && !run.CodingEnded() {
				needed = true
			}
		}
	}
	for _, member := range state.Members {
		id := MemberIdentity{RoomIdentity: owner, AgentID: member.AgentID, MembershipID: member.MembershipID}
		intent, err := store.loadScheduling(id)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		rotation, err := store.loadRotation(id)
		if err != nil {
			return false, err
		}
		needed = needed || rotation != nil && rotation.Phase != "completed"
		agent, err := store.LoadAgent(id)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		needed = needed || agent.Turn != nil && agent.Turn.Status != "completed"
		opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(store.dir, "agents", id.MembershipID, "session.json")}
		backend := storedSessionBackend(store)
		ref, exists, err := backend.reference(opts)
		if err != nil {
			return false, err
		}
		if inspection != nil {
			if rotation != nil && rotation.Phase != "completed" {
				return false, inspection
			}
			if shutdown.BackendSettled == nil && (!exists || intent.SessionGeneration != ref.Directory ||
				!matchesDirectClose(opts, ref.Directory, agent.Turn, shutdown.Error)) {
				return false, inspection
			}
			if exists {
				if err := backend.checkReset(opts, ref.Directory); err != nil {
					return false, errors.Join(inspection, err)
				}
			} else if !ref.Pending && agent.Turn != nil {
				return false, inspection
			}
			if err := store.checkRecoveryBusiness(id); err != nil {
				return false, errors.Join(inspection, err)
			}
		}
		if intent.Version == formatVersion {
			intent, err = convertScheduling(intent)
			if err != nil {
				return false, err
			}
			intent.Limit = 0
			if err := store.saveScheduling(intent); err != nil {
				return false, err
			}
		}
		needed = needed || intent.Enabled
		if exists {
			dir := ref.Directory
			needed = needed || backend.checkResume(opts, dir) != nil
		} else if agent.Turn != nil && !ref.Pending {
			needed = true // retain a missing-backend diagnostic even while paused
		}
	}
	var restart discussionRestart
	err = readSnapshot(filepath.Join(store.dir, "discussion-restart.json"), &restart, maxPrivateFileBytes)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return needed || err == nil && restart.Status != "completed", nil
}
