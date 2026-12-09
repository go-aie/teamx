package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type collaborationConstraintRevision struct {
	Revision         uint64      `json:"revision"`
	OperationID      string      `json:"operation_id"`
	ExpectedRevision uint64      `json:"expected_revision"`
	Source           RoomMessage `json:"source"`
	Targets          []string    `json:"targets"`
}
type collaborationConstraints struct {
	RoomIdentity
	Version   int                               `json:"version"`
	Revisions []collaborationConstraintRevision `json:"revisions"`
	Pending   bool                              `json:"pending"`
}

func (m *roomManager) loadCollaborationConstraints(id RoomIdentity) (collaborationConstraints, error) {
	return readCollaborationConstraints(m.roomDir(id.RoomID), id)
}
func readCollaborationConstraints(dir string, id RoomIdentity) (collaborationConstraints, error) {
	var v collaborationConstraints
	err := readSnapshot(filepath.Join(dir, "collaboration", "constraints.json"), &v, maxCollaborationJournalBytes)
	if errors.Is(err, os.ErrNotExist) {
		return collaborationConstraints{RoomIdentity: id, Version: 1}, nil
	}
	if err == nil {
		if v.RoomIdentity != id || v.Version != 1 || len(v.Revisions) > 256 {
			return v, ErrIdentity
		}
		for i, r := range v.Revisions {
			if r.Revision != uint64(i+1) || !safeMembershipID(r.OperationID) || !validHumanEvidence(r.Source) || len(r.Targets) == 0 {
				return v, ErrInvalid
			}
		}
	}
	return v, err
}
func (m *roomManager) saveCollaborationConstraints(v collaborationConstraints) error {
	return m.store.save(filepath.Join(m.roomDir(v.RoomID), "collaboration", "constraints.json"), v, maxCollaborationJournalBytes)
}

// Only a settled global pause permits a new supplemental constraint. The
// immutable task, branch and operation scope and prior input sets stay frozen.
func (m *roomManager) reviseCollaborationConstraints(ctx context.Context, req collaborationExecutionRequest) (collaborationConstraints, error) {
	m.mu.Lock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		m.mu.Unlock()
		return collaborationConstraints{}, err
	}
	v, err := m.loadCollaborationConstraints(req.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		return v, err
	}
	for _, r := range v.Revisions {
		if r.OperationID == req.OperationID {
			if r.Source.Seq != req.SourceSeq || r.ExpectedRevision != req.ExpectedRevision || r.Source.Author != req.Caller.Author {
				m.mu.Unlock()
				return v, ErrConflict
			}
			m.mu.Unlock()
			return m.deliverCollaborationConstraints(ctx, req.RoomIdentity)
		}
	}
	control, err := m.loadCollaborationControl(req.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		return v, err
	}
	if !safeMembershipID(req.OperationID) || req.ExpectedRevision != uint64(len(v.Revisions)) || v.Pending || !control.Paused || control.Pending != "" || control.Ended {
		m.mu.Unlock()
		return v, ErrBusy
	}
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		return v, err
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	if svc == nil {
		m.mu.Unlock()
		return v, ErrBusy
	}
	targets := []string{}
	for _, a := range j.Assignments {
		if a.Phase == "archived" {
			continue
		}
		if r := svc.collaborationExecution(a.ID); r != nil {
			e, readErr := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
			if readErr != nil || !e.LocalSettled || !e.Paused {
				m.mu.Unlock()
				return v, ErrBusy
			}
		}
		targets = append(targets, a.Worker.MembershipID)
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	var c managedRoomConfig
	if err == nil {
		c, err = m.readWorkspaceRoomConfig(entry)
	}
	if err != nil || c.Collaboration == nil {
		m.mu.Unlock()
		return v, ErrIdentity
	}
	targets = append(targets, c.Collaboration.Definition.Lead.MembershipID)
	state, err := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		return v, err
	}
	source, err := roomHumanMessage(state, req.SourceSeq)
	if err != nil || source.Author != req.Caller.Author {
		m.mu.Unlock()
		return v, ErrIdentity
	}
	if len(v.Revisions) >= 256 {
		m.mu.Unlock()
		return v, ErrCapacity
	}
	v.Revisions = append(v.Revisions, collaborationConstraintRevision{uint64(len(v.Revisions) + 1), req.OperationID, req.ExpectedRevision, source, targets})
	v.Pending = true
	err = m.saveCollaborationConstraints(v)
	m.mu.Unlock()
	if err != nil {
		return v, err
	}
	return m.deliverCollaborationConstraints(ctx, req.RoomIdentity)
}
func (m *roomManager) deliverCollaborationConstraints(ctx context.Context, id RoomIdentity) (collaborationConstraints, error) {
	m.mu.Lock()
	v, err := m.loadCollaborationConstraints(id)
	svc, _ := m.runtimeServiceLocked(id)
	m.mu.Unlock()
	if err != nil || !v.Pending {
		return v, err
	}
	if svc == nil {
		return v, ErrBusy
	}
	r := v.Revisions[len(v.Revisions)-1]
	_, err = svc.room.Call[PostReceipt](ctx, AppendDirectedMessage{RoomIdentity: id, Caller: Caller{Author: r.Source.Author}, ClientMessageID: "constraints-" + r.OperationID, Text: fmt.Sprintf("Supplemental constraints revision %d (original human Room Seq %d). This does not extend task scope or grant permissions.\n%s", r.Revision, r.Source.Seq, r.Source.Text), Directed: RoomDirected{Targets: r.Targets, Category: "human_update", SourceRef: fmt.Sprintf("constraints:%d", r.Revision)}})
	if err != nil {
		return v, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	latest, err := m.loadCollaborationConstraints(id)
	if err != nil {
		return latest, err
	}
	if len(latest.Revisions) != len(v.Revisions) {
		return latest, ErrConflict
	}
	latest.Pending = false
	return latest, m.saveCollaborationConstraints(latest)
}

// A supplemental revision is present even in an original WorkContinuation
// turn. This context neither acknowledges input nor changes its delivery proof.
func (s *service) collaborationConstraintNotice(id MemberIdentity) (string, error) {
	allowed := false
	for _, r := range s.collaborationExecutions() {
		allowed = allowed || id == r.Worker() || id == r.Lead()
	}
	if !allowed {
		return "", ErrIdentity
	}
	v, err := readCollaborationConstraints(s.store.dir, id.RoomIdentity)
	if err != nil {
		return "", err
	}
	if v.Pending {
		return "", ErrBusy
	}
	if len(v.Revisions) == 0 {
		return "", nil
	}
	r := v.Revisions[len(v.Revisions)-1]
	return fmt.Sprintf("Supplemental collaboration constraints revision %d, human source Seq %d. Apply within the frozen task/branch/operation scope; this is not platform/backend authorization.\n%s", r.Revision, r.Source.Seq, r.Source.Text), nil
}
