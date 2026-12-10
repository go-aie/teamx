package room

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

const maxCollaborationDeletions = 4096
const maxCollaborationDeletionBytes = 8 << 10
const collaborationDeletionCompletionReserve = 128

// Only provenance, authorization and final evidence live in the catalog. End,
// execution and deletion progress retain their existing control/catalog owners.
type collaborationDeletionRecord struct {
	Target           RoomIdentity                      `json:"target"`
	LaunchID         string                            `json:"launch_id"`
	Source           RoomIdentity                      `json:"source,omitzero"`
	StartSeq         uint64                            `json:"start_seq,omitempty"`
	StartHumanID     string                            `json:"start_human_id,omitempty"`
	OperationID      string                            `json:"operation_id"`
	Operator         string                            `json:"operator"`
	RequestDigest    string                            `json:"request_digest"`
	ExpectedRevision uint64                            `json:"expected_revision,omitempty"`
	Authorization    *collaborationSourceAuthorization `json:"authorization,omitempty"`
	EndOperationID   string                            `json:"end_operation_id,omitempty"`
	DeletedAt        time.Time                         `json:"deleted_at,omitzero"`
}

type collaborationDeletionView struct {
	OperationID      string       `json:"operation_id"`
	ExpectedRevision uint64       `json:"expected_revision,omitempty"`
	Target           RoomIdentity `json:"target"`
	EndOperationID   string       `json:"end_operation_id,omitempty"`
	EndDone          bool         `json:"end_done"`
	EndPending       bool         `json:"end_pending"`
	Phase            string       `json:"phase,omitempty"`
	Deleted          bool         `json:"deleted"`
	DeletedAt        time.Time    `json:"deleted_at,omitzero"`
	Blocker          string       `json:"blocker,omitempty"`
	NextOwner        string       `json:"next_owner,omitempty"`
	NextAction       string       `json:"next_action,omitempty"`
}

func validateCollaborationDeletion(d collaborationDeletionRecord) error {
	digest, err := hex.DecodeString(d.RequestDigest)
	if !safeMembershipID(d.Target.RoomID) || !validText(d.Target.RoomInstance) || !safeMembershipID(d.LaunchID) || !safeMembershipID(d.OperationID) || !validText(d.Operator) || len(d.Operator) > 256 || err != nil || len(digest) != sha256.Size || d.EndOperationID != "" && !safeMembershipID(d.EndOperationID) {
		return ErrInvalid
	}
	if d.Source != (RoomIdentity{}) && (!safeMembershipID(d.Source.RoomID) || !validText(d.Source.RoomInstance) || d.Source == d.Target) {
		return ErrIdentity
	}
	if d.StartHumanID != "" && (!validText(d.StartHumanID) || d.StartSeq == 0 || d.Source == (RoomIdentity{})) {
		return ErrInvalid
	}
	if a := d.Authorization; a != nil {
		hash, e := hex.DecodeString(a.RequestDigest)
		if validateMemberHeader(formatVersion, a.Member) != nil || a.Member.RoomIdentity != d.Source || a.LaunchID != d.LaunchID || a.OperationID != d.OperationID || a.SourceSeq <= d.StartSeq || a.HumanID != d.StartHumanID || a.HumanID != d.Operator || a.RequestDigest != d.RequestDigest || d.ExpectedRevision == 0 || e != nil || len(hash) != sha256.Size {
			return ErrIdentity
		}
	}
	data, err := json.Marshal(d)
	reserve := 0
	if d.DeletedAt.IsZero() {
		reserve = collaborationDeletionCompletionReserve
	}
	if err != nil || len(data)+reserve > maxCollaborationDeletionBytes {
		return ErrCapacity
	}
	return nil
}

func sameCollaborationDeletion(a, b collaborationDeletionRecord) bool {
	return a.Target == b.Target && a.OperationID == b.OperationID && a.RequestDigest == b.RequestDigest && a.Operator == b.Operator
}

// Reserve completion bytes on *every* catalog mutation. An admitted deletion
// can commit its final timestamp even when unrelated catalog writes fill it up.
func collaborationDeletionCapacity(index roomsIndex) error {
	if len(index.CollaborationDeletions) > maxCollaborationDeletions {
		return ErrCapacity
	}
	reserve := 0
	for _, d := range index.CollaborationDeletions {
		if err := validateCollaborationDeletion(d); err != nil {
			return err
		}
		if d.DeletedAt.IsZero() {
			reserve += collaborationDeletionCompletionReserve
		}
	}
	if reserve == 0 {
		return nil
	}
	data, err := json.Marshal(index)
	if err != nil {
		return err
	}
	if int64(len(data)+1+reserve) > maxRoomsFileBytes {
		return ErrCapacity
	}
	return nil
}

func (m *roomManager) validateCollaborationDeletions() error {
	seen := map[RoomIdentity]bool{}
	launches := map[string]bool{}
	for _, d := range m.index.CollaborationDeletions {
		if err := validateCollaborationDeletion(d); err != nil {
			return err
		}
		if seen[d.Target] || launches[d.LaunchID] {
			return ErrInvalid
		}
		seen[d.Target], launches[d.LaunchID] = true, true
		present := false
		for _, e := range m.index.Rooms {
			if e.RoomIdentity == d.Target {
				present = true
				if e.Status != "deleting" || e.CreateID != d.LaunchID || !d.DeletedAt.IsZero() {
					return ErrIdentity
				}
			}
		}
		if !present && d.DeletedAt.IsZero() {
			return ErrInvalid
		}
	}
	return collaborationDeletionCapacity(m.index)
}

func deletionView(d collaborationDeletionRecord, control collaborationControl, entry roomIndexEntry) collaborationDeletionView {
	v := collaborationDeletionView{OperationID: d.OperationID, ExpectedRevision: d.ExpectedRevision, Target: d.Target, EndOperationID: d.EndOperationID, Deleted: !d.DeletedAt.IsZero(), DeletedAt: d.DeletedAt, Phase: entry.DeletionPhase}
	if r, ok := control.Receipts[d.EndOperationID]; ok {
		v.EndDone = control.Ended && r.Action == "end" && r.Done && control.Pending == ""
		v.EndPending = control.Pending == d.EndOperationID
	}
	if entry.Status == "deleting" && d.EndOperationID != "" {
		v.EndDone = true
	}
	if v.Deleted {
		v.EndDone = d.EndOperationID != ""
		return v
	}
	v.NextOwner = "operator"
	v.NextAction = "Explicitly retry the original delete operation and exact input; inspect the existing end or deletion blocker."
	if entry.Status == "ready" && !v.EndDone {
		v.Blocker = "end_settlement_pending"
	}
	if entry.Status == "ready" && v.EndDone {
		v.Blocker = "deletion_not_submitted"
	}
	if entry.Status == "deleting" {
		v.Blocker = "deletion_pending"
	}
	if entry.Error != "" {
		v.Blocker = "deletion_requires_retry"
	}
	return v
}

// Deleting targets may already have lost config/control files. The catalog is
// the only evidence needed here; a missing directory alone proves nothing.
func (m *roomManager) collaborationDeletionLaunchViewLocked(d collaborationDeletionRecord) collaborationLaunchView {
	var entry roomIndexEntry
	for _, e := range m.index.Rooms {
		if e.RoomIdentity == d.Target {
			entry = e
			break
		}
	}
	deletion := deletionView(d, collaborationControl{}, entry)
	v := collaborationLaunchView{LaunchID: d.LaunchID, SourceSeq: d.StartSeq, Deletion: &deletion,
		Status: "room_deleting", Blocker: deletion.Blocker,
		Effects: collaborationLaunchEffects{Room: "deleting", Lead: "unknown", Workspace: "unknown", Dispatch: "unknown"},
		Query:   collaborationLaunchStatusQuery{OperationID: d.LaunchID}, NextAction: deletion.NextAction}
	if d.EndOperationID != "" {
		v.End = &collaborationLaunchEnd{OperationID: d.EndOperationID, Target: d.Target, Done: deletion.EndDone, ResponsibilitySettled: deletion.EndDone}
		v.Effects.Dispatch = "ended"
	}
	if deletion.Deleted {
		v.Status, v.Blocker, v.Effects.Room = "deleted", "", "deleted"
		v.NextAction = "Deletion is confirmed by the catalog receipt. Do not replay this launch or navigate to the removed Room. A new collaboration requires a new explicit human startup request."
	} else {
		summary := entry.roomSummary
		summary.Error = ""
		v.Room = &summary
		if rt := m.runtimes[d.Target]; rt != nil && rt.busy {
			deletion.NextOwner = "service"
			deletion.NextAction = "Read launch-status with the original launch ID for progress; the existing deletion owner is running."
			v.NextAction = deletion.NextAction
		}
	}
	return v
}

// Call under the create owner's lock, before any preflight or initializer.
// Records protect the original launch ID only, without inventing a new task
// deduplication policy or disclosing another source's receipt.
func (m *roomManager) checkCollaborationDeletedLaunch(req collaborationCreateRequest) error {
	for _, d := range m.index.CollaborationDeletions {
		if d.LaunchID != req.CreateID {
			continue
		}
		if d.Source != req.Source || d.StartSeq != req.SourceSeq || d.StartHumanID == "" || d.StartHumanID != req.Caller.ID {
			return ErrConflict
		}
		view := m.collaborationDeletionLaunchViewLocked(d)
		return &collaborationLaunchError{cause: &requestDiagnostic{cause: ErrConflict, Reason: "launch_room_deleted_or_deleting", OperationID: d.OperationID,
			Message: "The original launch is deleting or deleted; no launch was resumed.", Hint: view.NextAction}, Launch: view, OperationID: d.LaunchID, Outcome: "not_applied"}
	}
	return nil
}
