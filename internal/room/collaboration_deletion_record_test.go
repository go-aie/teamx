package room

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCollaborationDeletionCatalogValidationAndCopy(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	d := collaborationDeletionRecord{Target: RoomIdentity{RoomID: "deleted-target", RoomInstance: "target-instance"}, LaunchID: "launch", OperationID: "delete", Operator: "operator", RequestDigest: strings.Repeat("ab", 32), DeletedAt: time.Now().UTC()}
	m.index.CollaborationDeletions = []collaborationDeletionRecord{d}
	if err := m.validateIndex(); err != nil {
		t.Fatal("receipt depended on removed directory or source", err)
	}
	for name, change := range map[string]func(*collaborationDeletionRecord){
		"missing-final-proof": func(d *collaborationDeletionRecord) { d.DeletedAt = time.Time{} },
		"target":              func(d *collaborationDeletionRecord) { d.Target.RoomID = "../escape" },
		"launch":              func(d *collaborationDeletionRecord) { d.LaunchID = "" },
		"digest":              func(d *collaborationDeletionRecord) { d.RequestDigest = "invalid" },
		"operator":            func(d *collaborationDeletionRecord) { d.Operator = "" },
		"oversized": func(d *collaborationDeletionRecord) {
			d.Target.RoomInstance = strings.Repeat("x", maxCollaborationDeletionBytes)
		},
	} {
		t.Run(name, func(t *testing.T) {
			next := m.copyIndex()
			change(&next.CollaborationDeletions[0])
			saved := m.index
			m.index = next
			err := m.validateIndex()
			m.index = saved
			if err == nil {
				t.Fatal("invalid receipt admitted")
			}
		})
	}
	a := collaborationSourceAuthorization{Member: MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "source", RoomInstance: "source-instance"}, AgentID: "agent", MembershipID: "member"}}
	m.index.CollaborationDeletions[0].Authorization = &a
	next := m.copyIndex()
	next.CollaborationDeletions[0].Authorization.Member.AgentID = "changed"
	next.CollaborationDeletions[0].Operator = "changed"
	if m.index.CollaborationDeletions[0].Authorization.Member.AgentID != "agent" || m.index.CollaborationDeletions[0].Operator != "operator" {
		t.Fatal("catalog copy shared mutable receipt")
	}
	m.index.CollaborationDeletions = []collaborationDeletionRecord{d}
}

func TestCollaborationDeletionCatalogV3Conversion(t *testing.T) {
	dir := t.TempDir()
	m := testManager(t, dir, nil)
	old := m.copyIndex()
	old.Version = 3
	if err := m.store.save(m.indexPath(), old, maxRoomsFileBytes); err != nil {
		t.Fatal(err)
	}
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManager(t, dir, nil)
	if restored.index.Version != roomsIndexVersion || restored.index.Rooms == nil || len(restored.index.CollaborationDeletions) != 0 {
		t.Fatal("invalid schema conversion", restored.index)
	}
	var saved roomsIndex
	if err := readSnapshot(filepath.Join(dir, "rooms.json"), &saved, maxRoomsFileBytes); err != nil || saved.Version != roomsIndexVersion {
		t.Fatal("conversion not committed", saved, err)
	}
}

func TestCollaborationDeletionCatalogCapacityDoesNotEvict(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	next := m.copyIndex()
	for i := 0; i < maxCollaborationDeletions+1; i++ {
		next.CollaborationDeletions = append(next.CollaborationDeletions, collaborationDeletionRecord{Target: RoomIdentity{RoomID: fmt.Sprintf("target-%d", i), RoomInstance: fmt.Sprintf("instance-%d", i)}, LaunchID: fmt.Sprintf("launch-%d", i), OperationID: "delete", Operator: "operator", RequestDigest: strings.Repeat("ab", 32), DeletedAt: time.Now().UTC()})
	}
	before, err := os.ReadFile(m.indexPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.saveIndex(next); !errors.Is(err, ErrCapacity) {
		t.Fatal("capacity overflow accepted", err)
	}
	after, err := os.ReadFile(m.indexPath())
	if err != nil || string(after) != string(before) || len(m.index.CollaborationDeletions) != 0 {
		t.Fatal("capacity rejection mutated catalog", err)
	}
}

func TestCollaborationDeletionLaunchProjectionAndGuard(t *testing.T) {
	m := &roomManager{}
	d := collaborationDeletionRecord{Target: RoomIdentity{RoomID: "target", RoomInstance: "target-instance"}, Source: RoomIdentity{RoomID: "source", RoomInstance: "source-instance"}, StartSeq: 7, StartHumanID: "original-human", LaunchID: "old-launch", OperationID: "delete", EndOperationID: "original-end"}
	m.index.CollaborationDeletions = []collaborationDeletionRecord{d}
	m.index.Rooms = []roomIndexEntry{{roomSummary: roomSummary{RoomIdentity: d.Target, Status: "deleting", DeletionPhase: "removing", Error: "PRIVATE_PATH"}}}
	v := m.collaborationDeletionLaunchViewLocked(d)
	if v.Status != "room_deleting" || v.Deletion.Deleted || v.Deletion.Phase != "removing" || v.Room.Error != "" || !v.End.ResponsibilitySettled {
		t.Fatal(v)
	}
	d.DeletedAt = time.Now().UTC()
	m.index.Rooms = nil
	m.index.CollaborationDeletions[0] = d
	req := collaborationCreateRequest{CreateID: d.LaunchID, Caller: Caller{Author: Author{Kind: "human", ID: d.StartHumanID}}, collaborationSelection: collaborationSelection{Source: d.Source, SourceSeq: d.StartSeq}}
	var replay *collaborationLaunchError
	if err := m.checkCollaborationDeletedLaunch(req); !errors.As(err, &replay) || replay.Launch.Room != nil || replay.Launch.Status != "deleted" || replay.Outcome != "not_applied" {
		t.Fatal("missing replay receipt", err)
	}
	req.Source.RoomInstance = "other-source-instance"
	if err := m.checkCollaborationDeletedLaunch(req); !errors.Is(err, ErrConflict) || errors.As(err, &replay) {
		t.Fatal("cross-source receipt disclosed", err)
	}
	req.CreateID = "new-launch"
	if err := m.checkCollaborationDeletedLaunch(req); err != nil {
		t.Fatal("receipt blocked a new launch ID", err)
	}
	// A separate Space's catalog cannot inherit another Space's guard.
	other := &roomManager{}
	req.CreateID = d.LaunchID
	if err := other.checkCollaborationDeletedLaunch(req); err != nil {
		t.Fatal("guard escaped the owning catalog", err)
	}
}
