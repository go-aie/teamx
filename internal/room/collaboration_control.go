package room

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type collaborationControlReceipt struct {
	AssignmentID       string          `json:"assignment_id,omitempty"`
	ResumeWorkers      bool            `json:"resume_workers,omitempty"`
	Task               taskapi.TaskRef `json:"task,omitempty"`
	Action             string          `json:"action"`
	MaxParallelWorkers int             `json:"max_parallel_workers,omitempty"`
	Preset             string          `json:"preset,omitempty"`
	ExpectedRevision   uint64          `json:"expected_revision"`
	Done               bool            `json:"done"`
}
type collaborationControl struct {
	LeadPreparation *collaborationLeadPreparation `json:"lead_preparation,omitempty"`
	RoomIdentity
	Version            int                                    `json:"version"`
	MaxParallelWorkers int                                    `json:"max_parallel_workers,omitempty"`
	DispatchEnabled    bool                                   `json:"dispatch_enabled"`
	Preset             string                                 `json:"preset,omitempty"`
	Initiator          string                                 `json:"initiator,omitempty"`
	Revision           uint64                                 `json:"revision"`
	DispatchPaused     bool                                   `json:"dispatch_paused"`
	Paused             bool                                   `json:"paused"`
	Ended              bool                                   `json:"ended"`
	Stopped            []taskapi.TaskRef                      `json:"stopped,omitempty"`
	Pending            string                                 `json:"pending,omitempty"`
	Receipts           map[string]collaborationControlReceipt `json:"receipts,omitempty"`
}

func (m *roomManager) collaborationControlPath(id RoomIdentity) string {
	return filepath.Join(m.roomDir(id.RoomID), "collaboration", "control.json")
}
func (m *roomManager) loadCollaborationControl(id RoomIdentity) (collaborationControl, error) {
	var v collaborationControl
	e := readSnapshot(m.collaborationControlPath(id), &v, maxCollaborationJournalBytes)
	if errors.Is(e, os.ErrNotExist) {
		return collaborationControl{RoomIdentity: id, Version: 1, Revision: 1}, nil
	}
	if e == nil && (v.RoomIdentity != id || v.Version != 1 || v.Revision == 0 || len(v.Receipts) > 256 || v.MaxParallelWorkers < 0 || v.MaxParallelWorkers > 31 || v.DispatchEnabled && (v.Preset == "" || v.Initiator == "")) {
		e = ErrIdentity
	}
	if e == nil && v.LeadPreparation != nil {
		p := v.LeadPreparation
		if p.Member.RoomIdentity != id || !safeMembershipID(p.Member.AgentID) || !safeMembershipID(p.Member.MembershipID) || !tool.OpaqueID(p.PlatformID) || p.PlatformVersion == 0 || p.BindingRevision == 0 {
			e = ErrIdentity
		}
	}
	return v, e
}
func (m *roomManager) saveCollaborationControl(v collaborationControl) error {
	err := m.store.save(m.collaborationControlPath(v.RoomIdentity), v, maxCollaborationJournalBytes)
	if err == nil {
		m.updates.markRoomIdentity("collaboration", v.RoomIdentity)
	}
	return err
}
func (m *roomManager) collaborationStartAllowed(id RoomIdentity, task taskapi.TaskRef) error {
	if !m.collaborationProviderAvailable(task.Provider) {
		return hostToolUnavailable("managed_repository")
	}
	v, e := m.loadCollaborationControl(id)
	if e != nil {
		return e
	}
	if v.Ended || v.Paused || v.DispatchPaused || v.Pending != "" || slices.Contains(v.Stopped, task) {
		return ErrBusy
	}
	if v.LeadPreparation != nil {
		entry, err := m.workspaceRoom(id)
		if err != nil {
			return err
		}
		c, err := m.readWorkspaceRoomConfig(entry)
		if err != nil {
			return err
		}
		if c.Collaboration == nil || !v.LeadPreparation.matches(c.Collaboration.Definition) {
			return ErrIdentity
		}
		if reason := m.collaborationLeadToolReasonLocked(c.Collaboration.Definition); reason != "" {
			return collaborationLeadPreparationError(reason)
		}
	}
	return nil
}

// The global intent precedes cancellation and is independent of model turns.
// Existing assignments retain their own execution and settlement owners.
func (m *roomManager) controlCollaboration(req collaborationExecutionRequest) (collaborationControl, error) {
	m.mu.Lock()
	if e := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); e != nil {
		m.mu.Unlock()
		return collaborationControl{}, e
	}
	if req.Action == "continue" {
		constraints, err := m.loadCollaborationConstraints(req.RoomIdentity)
		if err != nil || constraints.Pending {
			m.mu.Unlock()
			return collaborationControl{}, ErrBusy
		}
	}
	entry, e := m.workspaceRoom(req.RoomIdentity)
	if e != nil || !entry.Selection.Collaboration {
		m.mu.Unlock()
		return collaborationControl{}, ErrIdentity
	}
	v, e := m.loadCollaborationControl(req.RoomIdentity)
	if e != nil {
		m.mu.Unlock()
		return v, e
	}
	if req.Action == "status" {
		m.mu.Unlock()
		return v, nil
	}
	if !safeMembershipID(req.OperationID) {
		m.mu.Unlock()
		return v, ErrRequest
	}
	if req.Action == "stop_task" {
		j, err := m.loadCollaborationJournal(req.RoomIdentity)
		if err != nil {
			m.mu.Unlock()
			return v, err
		}
		found := false
		for _, a := range j.Assignments {
			if a.ID == req.AssignmentID {
				if req.Task != (taskapi.TaskRef{}) && req.Task != a.Task {
					m.mu.Unlock()
					return v, ErrIdentity
				}
				req.Task = a.Task
				found = true
			}
		}
		if !found {
			m.mu.Unlock()
			return v, ErrIdentity
		}
	}
	receipt, exists := v.Receipts[req.OperationID]
	if exists {
		if receipt.AssignmentID != req.AssignmentID || receipt.Action != string(req.Action) || receipt.Task != req.Task || receipt.ExpectedRevision != req.ExpectedRevision || receipt.MaxParallelWorkers != req.MaxParallelWorkers || receipt.Preset != req.Preset {
			m.mu.Unlock()
			return v, ErrConflict
		}
		if receipt.Done {
			m.mu.Unlock()
			return v, nil
		}
	} else {
		simple := req.Action == "pause_dispatch" || req.Action == "continue_dispatch" || req.Action == "set_parallel"
		if v.Revision != req.ExpectedRevision || v.Pending != "" || len(v.Receipts) >= 256 || v.Ended || m.roomBusyLocked(req.RoomIdentity) && !simple {
			m.mu.Unlock()
			return v, ErrConflict
		}
		wasPaused := v.Paused
		switch req.Action {
		case "stop_task":
			if !slices.Contains(v.Stopped, req.Task) {
				v.Stopped = append(v.Stopped, req.Task)
			}
		case "continue_task":
			j, err := m.loadCollaborationJournal(req.RoomIdentity)
			if err != nil {
				m.mu.Unlock()
				return v, err
			}
			known := false
			for _, a := range j.Assignments {
				if a.Task == req.Task {
					known = true
					if a.Phase != "archived" {
						_, executionErr := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
						if a.Phase != "prepared" || !errors.Is(executionErr, os.ErrNotExist) {
							m.mu.Unlock()
							return v, ErrBusy
						}
					}
				}
			}
			if !known || !slices.Contains(v.Stopped, req.Task) {
				m.mu.Unlock()
				return v, ErrIdentity
			}
			v.Stopped = slices.DeleteFunc(v.Stopped, func(t taskapi.TaskRef) bool { return t == req.Task })
		case "dispatch":
			c, err := m.readWorkspaceRoomConfig(entry)
			if err != nil {
				m.mu.Unlock()
				return v, err
			}
			if c.Workspace == nil || c.Workspace.Repository == nil || c.Workspace.Binding == nil {
				m.mu.Unlock()
				return v, ErrConflict
			}
			found := false
			for _, p := range c.Collaboration.WorkerPresets {
				found = found || p.AgentID == req.Preset
			}
			if !found {
				m.mu.Unlock()
				return v, ErrRequest
			}
			v.DispatchEnabled, v.Preset, v.Initiator = true, req.Preset, req.Caller.ID
		case "set_parallel":
			if !v.DispatchPaused || req.MaxParallelWorkers < 1 || req.MaxParallelWorkers > 31 {
				m.mu.Unlock()
				return v, ErrRequest
			}
			v.MaxParallelWorkers = req.MaxParallelWorkers
		case "pause_dispatch":
			v.DispatchPaused = true
		case "continue_dispatch":
			v.DispatchPaused = false
		case "pause":
			v.Paused = true
			v.DispatchPaused = true
		case "continue":
			v.Paused = false
			v.DispatchPaused = false
		case "end":
			v.Ended = true
			v.Paused = true
			v.DispatchPaused = true
		default:
			m.mu.Unlock()
			return v, ErrRequest
		}
		if v.Receipts == nil {
			v.Receipts = map[string]collaborationControlReceipt{}
		}
		v.Pending = req.OperationID
		v.Receipts[req.OperationID] = collaborationControlReceipt{AssignmentID: req.AssignmentID, ResumeWorkers: wasPaused && req.Action == "continue", Task: req.Task, Action: string(req.Action), ExpectedRevision: req.ExpectedRevision, MaxParallelWorkers: req.MaxParallelWorkers, Preset: req.Preset}
		v.Revision++
		if e = m.saveCollaborationControl(v); e != nil {
			m.mu.Unlock()
			return v, e
		}
	}
	receipt = v.Receipts[req.OperationID]
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	if svc != nil && svc.collaborationRun != nil {
		for _, run := range svc.collaborationExecutions() {
			run.Freeze(v.Paused || v.Ended)
		}
	}
	j, e := m.loadCollaborationJournal(req.RoomIdentity)
	m.mu.Unlock()
	if e != nil {
		return v, e
	}
	if svc != nil && svc.collaborationRun != nil && (req.Action == "pause" || req.Action == "end") {
		ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		err := svc.settleCollaborationLead(ctx)
		cancel()
		if err != nil {
			return v, err
		}
	}
	if req.Action == "pause" || req.Action == "end" || req.Action == "continue" && receipt.ResumeWorkers || req.Action == "stop_task" {
		for _, a := range j.Assignments {
			if req.Action == "stop_task" && a.ID != req.AssignmentID {
				continue
			}
			run, err := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return v, err
			}
			if run.Terminal() {
				continue
			}
			if req.Action == "continue" && slices.Contains(v.Stopped, a.Task) {
				continue
			}
			if svc == nil || svc.collaborationExecution(a.ID) == nil {
				restore := req
				restore.AssignmentID = a.ID
				if err = m.restoreCollaborationExecution(restore); err != nil {
					return v, err
				}
				m.mu.Lock()
				svc, _ = m.runtimeServiceLocked(req.RoomIdentity)
				m.mu.Unlock()
			}
			if svc == nil || svc.collaborationExecution(a.ID) == nil {
				return v, ErrBusy
			}
			ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
			if req.Action == "end" || req.Action == "stop_task" {
				err = svc.collaborationExecution(a.ID).Stop(ctx, collaborationDerivedID("end", req.OperationID, a.ID))
			} else if req.Action == "continue" {
				err = svc.collaborationExecution(a.ID).Control(ctx, collaborationDerivedID("continue", req.OperationID, a.ID), "continue", 0)
			} else {
				err = svc.collaborationExecution(a.ID).Control(ctx, collaborationDerivedID("pause", req.OperationID, a.ID), "pause", 0)
			}
			cancel()
			if err != nil {
				return v, err
			}
		}
	}
	if req.Action == "stop_task" || req.Action == "end" {
		for _, a := range j.Assignments {
			if a.Phase == "archived" || req.Action == "stop_task" && a.ID != req.AssignmentID {
				continue
			}
			m.mu.Lock()
			latest, err := m.loadCollaborationJournal(req.RoomIdentity)
			m.mu.Unlock()
			if err != nil {
				return v, err
			}
			_, err = m.changeCollaborationMember(collaborationMemberRequest{ServiceEpoch: req.ServiceEpoch, Caller: req.Caller, RoomIdentity: req.RoomIdentity, OperationID: collaborationDerivedID("retire", req.OperationID, a.ID), ExpectedRevision: latest.Revision, AssignmentID: a.ID}, "retire")
			if err != nil {
				return v, err
			}
		}
	}
	if req.Action == "continue" && svc != nil {
		ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		err := svc.resumeMembers(ctx)
		cancel()
		if err != nil {
			return v, err // Keep the original control receipt pending for retry.
		}
	}
	// Every resumed Assignment has passed its original ownership/input gates.
	m.mu.Lock()
	current, e := m.loadCollaborationControl(req.RoomIdentity)
	if e != nil {
		m.mu.Unlock()
		return current, e
	}
	r := current.Receipts[req.OperationID]
	r.Done = true
	current.Receipts[req.OperationID] = r
	current.Pending = ""
	current.Revision++
	err := m.saveCollaborationControl(current)
	if err == nil && current.DispatchEnabled && !current.Ended {
		m.startCollaborationDispatchLocked(req.RoomIdentity)
	}
	m.mu.Unlock()
	return current, err
}

// Derived intents stay within the original path/ID bounds for 128-byte IDs.
func collaborationDerivedID(action, id, assignment string) string {
	sum := sha256.Sum256([]byte(action + "\x00" + id + "\x00" + assignment))
	return fmt.Sprintf("%s-%x", action, sum)
}
