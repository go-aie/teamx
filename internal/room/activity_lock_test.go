package room

import (
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

type blockedActivity struct {
	entered chan struct{}
	release chan struct{}
}

func (a *blockedActivity) currentActivity() *backendDiagnostic {
	close(a.entered)
	<-a.release
	return &backendDiagnostic{Result: dsh.TurnResult{Text: "private snapshot"}}
}

func TestActivityReleasesBusinessLockAndRejectsReplacedTurn(t *testing.T) {
	h := newRoomHarness(t, historyRoom(0, ""), nil)
	id := h.memberID("A", "generation-A")
	live := &blockedActivity{make(chan struct{}), make(chan struct{})}
	h.store.activeSessions.Store(id, live)
	done := make(chan error, 1)
	go func() { _, err := (dshBackend{store: h.store}).activity(id, activityRead{active: true}); done <- err }()
	<-live.entered
	// Independent business work must progress while the model snapshot blocks.
	business := make(chan error, 1)
	go func() { _, err := h.store.LoadRoom(); business <- err }()
	select {
	case err := <-business:
		if err != nil {
			close(live.release)
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		close(live.release)
		<-done
		t.Fatal("activity snapshot held the business lock")
	}
	h.store.activeSessions.Delete(id)
	close(live.release)
	if err := <-done; !errors.Is(err, ErrConflict) {
		t.Fatal("replaced live turn exposed its snapshot", err)
	}
}
