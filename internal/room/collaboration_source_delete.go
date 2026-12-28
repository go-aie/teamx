package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
)

// An authenticated human uses the existing permanent-delete confirmation.
// Decode before taking the catalog gate; the end owner must run outside it.
func (m *roomManager) serveRoomDeletion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ServiceEpoch string `json:"service_epoch"`
		Caller       Caller `json:"caller"`
		RoomIdentity
	}
	if !decodeToolRequest(w, r, &req) {
		return
	}
	summary, _, err := m.deleteCollaborationRoom(context.Background(), collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: req.RoomIdentity, ServiceEpoch: req.ServiceEpoch}, Caller: req.Caller}, nil)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(summary)
}

func (m *roomManager) deleteCollaborationFromSource(ctx context.Context, req collaborationSourceEndRequest) (collaborationLaunchView, error) {
	summary, deletion, err := m.deleteCollaborationRoom(ctx, collaborationExecutionRequest{}, &req)
	v := collaborationLaunchView{LaunchID: req.LaunchID, Query: collaborationLaunchStatusQuery{OperationID: req.LaunchID}}
	if deletion != nil {
		v.Deletion = deletion
		v.End = &collaborationLaunchEnd{OperationID: deletion.EndOperationID, Target: deletion.Target, Done: deletion.EndDone, Pending: deletion.EndPending, ResponsibilitySettled: deletion.EndDone}
		v.Status = "deletion_pending"
		if summary.RoomIdentity == req.Target {
			v.Room = &summary
		}
		v.NextAction = deletion.NextAction
		if deletion.Deleted {
			v.Status = "deleted"
			v.Room = nil
		}
	}
	if err != nil && deletion != nil {
		return v, &collaborationLaunchError{cause: err, Launch: v, OperationID: deletion.OperationID, Outcome: "partial"}
	}
	return v, err
}

// Both management entries use the original end, then atomically hand off to
// startDeletion. No deletion slot is reserved during end/restore/retirement.
func (m *roomManager) deleteCollaborationRoom(ctx context.Context, req collaborationExecutionRequest, source *collaborationSourceEndRequest) (roomSummary, *collaborationDeletionView, error) {
	m.mu.Lock()
	if err := m.store.check(true); err != nil {
		m.mu.Unlock()
		return roomSummary{}, nil, err
	}
	if m.closing {
		m.mu.Unlock()
		return roomSummary{}, nil, ErrClosing
	}
	var auth *collaborationSourceAuthorization
	var err error
	if source != nil {
		// Retry a deleting target from catalog provenance, without requiring its
		// potentially partially removed config/control/directory.
		for _, d := range m.index.CollaborationDeletions {
			if d.Target == source.Target {
				if err = m.authorizeSavedCollaborationDeleteLocked(ctx, *source, d); err != nil {
					m.mu.Unlock()
					return roomSummary{}, nil, err
				}
				v := deletionView(d, collaborationControl{}, roomIndexEntry{})
				if !d.DeletedAt.IsZero() || d.OperationID != source.OperationID {
					m.mu.Unlock()
					return roomSummary{}, &v, nil
				}
				e, eErr := m.workspaceRoom(d.Target)
				if eErr != nil {
					m.mu.Unlock()
					return roomSummary{}, &v, eErr
				}
				v = deletionView(d, collaborationControl{}, e)
				if rt := m.runtimes[d.Target]; rt != nil && rt.busy {
					m.mu.Unlock()
					return e.roomSummary, &v, nil
				}
				summary, runErr := m.startDeletion(d.Target)
				m.mu.Unlock()
				return summary, &v, runErr
			}
		}
		req, auth, err = m.authorizeCollaborationSourceOperationLocked(ctx, *source, "delete")
	} else {
		err = m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	}
	if err != nil {
		m.mu.Unlock()
		return roomSummary{}, nil, err
	}
	e, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		return roomSummary{}, nil, err
	}
	// Existing ordinary, creating and legacy deleting paths retain their gates.
	if !e.Selection.Collaboration || e.Status != "ready" {
		if source != nil {
			m.mu.Unlock()
			return e.roomSummary, nil, ErrBusy
		}
		var record *collaborationDeletionRecord
		if e.Selection.Collaboration && e.Status == "creating" {
			d, dErr := m.newCollaborationDeletionLocked(e, req, nil)
			if dErr != nil {
				m.mu.Unlock()
				return e.roomSummary, nil, dErr
			}
			record = &d
		}
		summary, runErr := m.startDeletionWithRecord(e.RoomIdentity, record)
		m.mu.Unlock()
		return summary, nil, runErr
	}
	control, err := m.loadCollaborationControl(e.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		return e.roomSummary, nil, err
	}
	d, err := m.newCollaborationDeletionLocked(e, req, auth)
	if err != nil {
		m.mu.Unlock()
		return e.roomSummary, nil, err
	}
	var saved *collaborationDeletionRecord
	for _, r := range control.Receipts {
		if r.Deletion != nil {
			saved = r.Deletion
			break
		}
	}
	if saved != nil {
		if source != nil && saved.OperationID == d.OperationID && !sameCollaborationDeletion(*saved, d) {
			m.mu.Unlock()
			return e.roomSummary, nil, ErrConflict
		}
		if source != nil && saved.OperationID != d.OperationID {
			v := deletionView(*saved, control, e)
			m.mu.Unlock()
			return e.roomSummary, &v, nil
		}
		d = *saved // Human retry explicitly continues the original saved operation.
	}
	var endReceipt collaborationControlReceipt
	if d.EndOperationID != "" {
		endReceipt = control.Receipts[d.EndOperationID]
	}
	if control.Ended && saved == nil {
		// An unrelated pending end is never adopted or silently resumed.
		if control.Pending != "" {
			m.mu.Unlock()
			return e.roomSummary, nil, collaborationDeleteBlocked("end_operation_pending", "Inspect and explicitly finish the original end operation before deleting.", control.Pending)
		}
		for id, r := range control.Receipts {
			if r.Action == "end" && r.Done {
				d.EndOperationID = id
				endReceipt = r
				break
			}
		}
		if d.EndOperationID == "" || !endReceipt.Done {
			m.mu.Unlock()
			return e.roomSummary, nil, ErrBusy
		}
		if source != nil && control.Revision != source.ExpectedRevision {
			m.mu.Unlock()
			return e.roomSummary, nil, ErrConflict
		}
		endReceipt.Deletion = &d
		control.Receipts[d.EndOperationID] = endReceipt
		control.Revision++
		if err = m.saveCollaborationControl(control); err != nil {
			m.mu.Unlock()
			return e.roomSummary, nil, err
		}
	} else if saved == nil {
		if control.Pending != "" {
			m.mu.Unlock()
			return e.roomSummary, nil, collaborationDeleteBlocked("end_operation_pending", "Inspect the original pending control operation; deletion has not been accepted.", control.Pending)
		}
		d.EndOperationID = req.OperationID
		if source == nil {
			d.EndOperationID = collaborationDerivedID("delete-end", d.OperationID, e.RoomInstance)
		}
	}
	// The first control revision is immutable across retries and restarts.
	req.OperationID, req.Action, req.ExpectedRevision = d.EndOperationID, "end", d.ExpectedRevision
	m.mu.Unlock()
	if !control.Ended || !endReceipt.Done {
		control, err = m.controlCollaborationWithDeletion(context.Background(), req, source, &d)
		if err != nil {
			r, accepted := control.Receipts[d.EndOperationID]
			if !accepted || r.Deletion == nil {
				return e.roomSummary, nil, err
			}
			v := deletionView(d, control, e)
			return e.roomSummary, &v, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, err = m.workspaceRoom(d.Target)
	if err != nil {
		return roomSummary{}, nil, err
	}
	control, err = m.loadCollaborationControl(d.Target)
	v := deletionView(d, control, e)
	if err != nil {
		return e.roomSummary, &v, err
	}
	if !v.EndDone || control.Pending != "" {
		return e.roomSummary, &v, ErrBusy
	}
	if err = m.collaborationDeletionSettledLocked(e); err != nil {
		return e.roomSummary, &v, err
	}
	summary, err := m.startDeletionWithRecord(d.Target, &d)
	if err != nil {
		return e.roomSummary, &v, collaborationDeleteBlocked("deletion_not_submitted", "Collaboration has ended; deletion was not admitted. Retain history and explicitly retry the original delete operation after resolving the blocker.", d.OperationID, err)
	}
	v = deletionView(d, control, roomIndexEntry{roomSummary: summary})
	return summary, &v, nil
}

func collaborationDeleteBlocked(reason, hint, id string, causes ...error) error {
	cause := error(ErrBusy)
	if len(causes) > 0 {
		cause = causes[0]
	}
	outcome := "partial"
	if reason == "end_operation_pending" {
		outcome = "not_applied"
	}
	return &requestDiagnostic{cause: cause, Reason: reason, Message: hint, Hint: hint, OperationID: id, Outcome: outcome}
}

func (m *roomManager) newCollaborationDeletionLocked(e roomIndexEntry, req collaborationExecutionRequest, auth *collaborationSourceAuthorization) (collaborationDeletionRecord, error) {
	c, err := m.readWorkspaceRoomConfig(e)
	if err != nil {
		return collaborationDeletionRecord{}, err
	}
	if c.Collaboration == nil {
		return collaborationDeletionRecord{}, ErrIdentity
	}
	definition := c.Collaboration.Definition
	control, err := m.loadCollaborationControl(e.RoomIdentity)
	if err != nil {
		return collaborationDeletionRecord{}, err
	}
	d := collaborationDeletionRecord{Target: e.RoomIdentity, LaunchID: e.CreateID, Source: definition.Source, StartSeq: definition.SourceSeq, Operator: req.Caller.ID, ExpectedRevision: control.Revision}
	if auth != nil {
		d.OperationID, d.Operator, d.Authorization, d.RequestDigest, d.ExpectedRevision, d.StartHumanID = auth.OperationID, auth.HumanID, auth, auth.RequestDigest, req.ExpectedRevision, auth.HumanID
	} else {
		d.OperationID = collaborationDerivedID("delete", e.CreateID, e.RoomInstance)
		data, _ := json.Marshal(struct {
			Target   RoomIdentity
			Operator string
			Action   string
		}{e.RoomIdentity, req.Caller.ID, "delete"})
		hash := sha256.Sum256(data)
		d.RequestDigest = fmt.Sprintf("%x", hash)
		if d.Source != (RoomIdentity{}) && d.StartSeq != 0 {
			if snapshot, readErr := readPublishedRoom(m.roomDir(d.Source.RoomID), d.Source); readErr == nil {
				if message, msgErr := roomHumanMessage(snapshot, d.StartSeq); msgErr == nil {
					d.StartHumanID = message.Author.ID
				}
			}
		}
	}
	return d, validateCollaborationDeletion(d)
}

func (m *roomManager) collaborationDeletionSettledLocked(e roomIndexEntry) error {
	if e.Status != "ready" || m.roomBusyLocked(e.RoomIdentity) {
		return ErrBusy
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == e.RoomIdentity && !op.finished() {
			return ErrBusy
		}
	}
	return m.collaborationDeletionJournalSettledLocked(e.RoomIdentity, true)
}

func (m *roomManager) collaborationDeletionJournalSettledLocked(target RoomIdentity, archived bool) error {
	j, err := m.loadCollaborationJournal(target)
	if err != nil {
		return err
	}
	if j.Pending != nil {
		return ErrBusy
	}
	for _, a := range j.Assignments {
		if archived && a.Phase != "archived" {
			return ErrBusy
		}
		execution, readErr := m.loadCollaborationExecution(target, a.ID)
		if errors.Is(readErr, os.ErrNotExist) && (a.Phase == "prepared" || a.Phase == "archived") {
			continue
		} // Original member owner already archived a never-started assignment.
		if readErr != nil || !execution.CanArchive() {
			return ErrBusy
		}
	}
	return nil
}

// The saved authorization is still checked against today's execution/member
// and visible human messages. Missing target data is never success evidence.
func (m *roomManager) authorizeSavedCollaborationDeleteLocked(ctx context.Context, req collaborationSourceEndRequest, d collaborationDeletionRecord) error {
	snapshot, err := m.collaborationSourceSnapshotLocked(ctx, req.ServiceInfo, req.Caller)
	if err != nil {
		return err
	}
	if !safeMembershipID(req.OperationID) || req.ExpectedRevision == 0 || req.Target != d.Target || req.LaunchID != d.LaunchID || req.RoomIdentity != d.Source || d.StartHumanID == "" {
		return ErrIdentity
	}
	start, startErr := roomHumanMessage(snapshot, d.StartSeq)
	command, commandErr := roomHumanMessage(snapshot, req.SourceSeq)
	if startErr != nil || commandErr != nil || req.SourceSeq <= d.StartSeq || start.Author.ID != d.StartHumanID || command.Author != start.Author || !snapshot.visibleTo(start, req.Caller, true) || !snapshot.visibleTo(command, req.Caller, true) {
		return ErrIdentity
	}
	if d.EndOperationID == collaborationDerivedID("source-end", req.OperationID, req.RoomInstance) {
		return ErrConflict
	}
	if req.OperationID == d.OperationID {
		member := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
		canonical, _ := json.Marshal(struct {
			Input    collaborationSourceEndInput
			Member   MemberIdentity
			Revision uint64
			Action   string
		}{req.collaborationSourceEndInput, member, req.ExpectedRevision, "delete"})
		hash := sha256.Sum256(canonical)
		if d.Authorization == nil || d.RequestDigest != fmt.Sprintf("%x", hash) {
			return ErrConflict
		}
	}
	return nil
}
