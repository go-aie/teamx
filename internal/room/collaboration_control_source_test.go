package room

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollaborationSourceEndReceiptValidation(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	id := RoomIdentity{RoomID: "target", RoomInstance: "target-instance"}
	if err := os.MkdirAll(filepath.Dir(m.collaborationControlPath(id)), 0700); err != nil {
		t.Fatal(err)
	}
	proof := collaborationSourceAuthorization{Member: MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "source", RoomInstance: "source-instance"}, AgentID: "source-agent", MembershipID: "source-membership"}, OperationID: "original-cli-end", LaunchID: "original-launch", SourceSeq: 42, HumanID: "human", RequestDigest: strings.Repeat("ab", 32)}
	for _, tc := range []struct {
		name   string
		change func(*collaborationControlReceipt)
	}{
		{"valid", func(*collaborationControlReceipt) {}},
		{"membership", func(r *collaborationControlReceipt) { r.Source.Member.MembershipID = "../escape" }},
		{"launch", func(r *collaborationControlReceipt) { r.Source.LaunchID = "" }},
		{"operation", func(r *collaborationControlReceipt) { r.Source.OperationID = "" }},
		{"source", func(r *collaborationControlReceipt) { r.Source.Member.RoomInstance = "" }},
		{"human", func(r *collaborationControlReceipt) { r.Source.HumanID = "" }},
		{"sequence", func(r *collaborationControlReceipt) { r.Source.SourceSeq = 0 }},
		{"digest", func(r *collaborationControlReceipt) { r.Source.RequestDigest = strings.Repeat("z", 64) }},
		{"action", func(r *collaborationControlReceipt) { r.Action = "continue" }},
		{"revision", func(r *collaborationControlReceipt) { r.ExpectedRevision = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := proof
			r := collaborationControlReceipt{Source: &p, Action: "end", ExpectedRevision: 1, Done: true}
			tc.change(&r)
			v := collaborationControl{RoomIdentity: id, Version: 1, Revision: 3, Ended: true, Paused: true, DispatchPaused: true, Receipts: map[string]collaborationControlReceipt{"original-end": r}}
			if err := m.saveCollaborationControl(v); err != nil {
				t.Fatal(err)
			}
			_, err := m.loadCollaborationControl(id)
			if tc.name == "valid" && err != nil || tc.name != "valid" && !errors.Is(err, ErrIdentity) {
				t.Fatal("invalid source proof admission", err)
			}
		})
	}
}
