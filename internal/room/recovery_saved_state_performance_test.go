//go:build e2e

package room

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// Supply only a disposable copy, with runtime/private Session directories
// excluded. This probe opens no backend, performs no external calls and checks
// that business observations preserve all saved evidence.
func TestRecoverySavedStateReadPerformance(t *testing.T) {
	root := os.Getenv("TEAMX_RECOVERY_STATE_COPY")
	if root == "" {
		t.Skip("set TEAMX_RECOVERY_STATE_COPY to a disposable Room copy")
	}
	if _, err := os.Stat(filepath.Join(root, ".recovery-read-probe-copy")); err != nil {
		t.Fatal("missing disposable-copy marker", err)
	}
	var room RoomSnapshot
	if err := readSnapshot(filepath.Join(root, "room.json"), &room, maxRoomFileBytes); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(root, room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	member := room.Members[0]
	id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
	agent, err := s.LoadAgent(id)
	if err != nil || agent.Turn == nil {
		t.Fatal(agent, err)
	}
	before := recoveryFiles(t, root)
	start := time.Now()
	facts, err := s.recoveryBusinessContext(id, *agent.Turn)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("recovery preview: %s, matters=%d, unknown_actions=%d", time.Since(start), facts.matters.Total, facts.unknownActions)
	start = time.Now()
	err = (&service{store: s}).checkSessionRecovery(id)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("recovery admission: %s", time.Since(start))
	start = time.Now()
	for range 20 {
		if _, err := (dshBackend{store: s}).activity(id, activityRead{}); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("20 diagnostic reads: %s", time.Since(start))
	// Exercise the shared Store under the same contention as operator activity
	// and recovery admission. No backend or scheduling is started in this copy.
	done := make(chan error, 1)
	go func() {
		for range 3 {
			if err := (&service{store: s}).checkSessionRecovery(id); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	var maximum time.Duration
	for range 20 {
		start := time.Now()
		if _, err := (dshBackend{store: s}).activity(id, activityRead{}); err != nil {
			t.Error(err)
			break
		}
		if elapsed := time.Since(start); elapsed > maximum {
			maximum = elapsed
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	t.Logf("concurrent diagnostic maximum: %s", maximum)
	if maximum >= 10*time.Second {
		t.Fatal("activity exceeded the browser request deadline")
	}
	if !reflect.DeepEqual(before, recoveryFiles(t, root)) {
		t.Fatal("read-only probe changed saved state")
	}
}
