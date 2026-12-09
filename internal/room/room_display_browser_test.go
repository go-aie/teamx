//go:build e2e

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Actual Store, Room, HTTP and Chromium, with no Backend or execution members.
// The C2 prepared-execution gate remains closed; this fixture assembles only
// the observation service to test C1's human projection.
func TestCollaborationPublicTimelineBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_BROWSER") != "1" {
		t.Skip("optional local Chromium public timeline acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m := activationTestManager(t)
	selection := roomSelection{CreateID: "public-timeline-browser", TeamID: "software-development", Name: "协作展示"}
	entry, err := m.prepare(selection)
	if err != nil {
		t.Fatal(err)
	}
	entry.Initialization.Config.Version = collaborationConfigVersion
	for i := range entry.Initialization.Config.Members {
		entry.Initialization.Config.Members[i].Participation = ParticipationWorker
	}
	entry.Initialization.Config.Members[0].Participation = ParticipationLead
	next := m.copyIndex()
	next.Rooms = append(next.Rooms, entry)
	if err := m.saveIndex(next); err != nil {
		t.Fatal(err)
	}
	room, err := m.createRoom(selection)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := startService(m.roomDir(room.RoomID), room.RoomID, serviceConfig{updates: m.updates,
		settings: m.settings, agentNames: m.agentNames}, func(*service, RoomSnapshot) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.runtimes[room.RoomIdentity] = &roomRuntime{service: svc, status: "ready"}
	m.catalogChangedLocked()
	m.mu.Unlock()
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	leader, worker := state.Members[0], state.Members[1]
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	private := func(i int) {
		t.Helper()
		_, err := svc.room.Call[PostReceipt](ctx, AppendDirectedMessage{RoomIdentity: room.RoomIdentity,
			Caller: agentCaller(leader.AgentID, leader.MembershipID), ClientMessageID: fmt.Sprintf("private-%d", i),
			Text: "@user 内部协作正文", Directed: RoomDirected{Category: "message", Targets: []string{worker.MembershipID}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	public := func(i int) uint64 {
		t.Helper()
		r, err := svc.room.Call[PostReceipt](ctx, PostMessage{RoomIdentity: room.RoomIdentity,
			Caller: agentCaller(leader.AgentID, leader.MembershipID), ClientMessageID: fmt.Sprintf("public-%d", i), Text: fmt.Sprintf("公共结论 %d", i)})
		if err != nil {
			t.Fatal(err)
		}
		return r.Seq
	}
	private(0)
	seqs := []uint64{public(0)}
	for i := range 100 {
		private(i + 1)
	}
	for i := 1; i <= 60; i++ {
		seqs = append(seqs, public(i))
	}
	private(101)
	server := browserTestServer(t, m)
	defer server.Close()
	fixture, _ := json.Marshal(struct {
		Room roomSummary `json:"room"`
		Seqs []uint64    `json:"seqs"`
	}{room, seqs})
	cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_public_browser.cjs", server.URL, string(fixture))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
