package room

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

func TestDirectRecoveryRequiresMatchingShutdownAndExit(t *testing.T) {
	f, status := legacyCapacityTurn(t)
	store, id := f.h.store, f.id
	room, err := store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	room.IsDirect = true
	if err := store.SaveRoom(room); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.LoadAgent(id)
	if err != nil {
		t.Fatal(err)
	}
	const rpc = "ACP request failed (code -32603)"
	failure := dsh.ErrRecoveryUnsupported.Error() + ": " + rpc
	snapshot.Turn.Error = errors.Join(errBackendPaused, errBackendDisabled, dsh.ErrUncertain, errors.New(rpc), errors.New(failure)).Error()
	if err := store.SaveAgent(snapshot); err != nil {
		t.Fatal(err)
	}
	control, err := store.loadScheduling(id)
	if err != nil {
		t.Fatal(err)
	}
	control.SessionRecovery = &sessionRecovery{Stage: "backend", Blocked: true, Error: snapshot.Turn.Error}
	if err := store.saveScheduling(control); err != nil {
		t.Fatal(err)
	}
	opts := adapterOptions(store, id)
	ref := sessionReference{Version: 1, MemberIdentity: id, Directory: status.CurrentGeneration}
	if err := store.save(opts.StatePath, ref, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(opts.StatePath), ref.Directory)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backend.json"), []byte(`{"version":1,"workspace":"workspace","sessionId":"original","configSHA256":"digest"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	m := &roomManager{store: &Store{dir: filepath.Dir(filepath.Dir(store.dir))}, platformCatalog: defaultPlatformCatalog()}
	check := func(diagnostic string, settled *bool, want bool) {
		t.Helper()
		receipt := roomShutdown{RoomIdentity: room.RoomIdentity, Error: diagnostic, BackendSettled: settled}
		needed, err := m.runtimeRecoveryNeeded(t.Context(), room.RoomIdentity, receipt)
		if needed != want || (err == nil) != want {
			t.Fatalf("receipt %+v: needed=%t err=%v", receipt, needed, err)
		}
	}
	check(failure, nil, false)
	check(failure, new(true), false)
	if err := os.WriteFile(filepath.Join(dir, "settled.json"), []byte(`{"version":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(failure, nil, true)
	check(failure, new(false), false)
	check(failure+"\ncleanup incomplete", nil, false)
	check("unrelated failure", nil, false)
	check("settled close diagnostic", new(true), true)
	if err := dsh.CheckResume(dir); err == nil {
		t.Fatal("Room recovery authorized resuming a disabled Session")
	}
	restored, err := OpenStore(store.dir, id.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	svc := &service{ctx: t.Context(), store: restored, cliPath: os.Args[0], endpoint: "http://127.0.0.1:1",
		dshProfiles: map[string]dshProfile{room.Members[0].Runner.Profile: {}}, maxTurns: 16, unifiedInputs: true, inputAdapters: storageAdapters()}
	if _, err := svc.inputStorage(id); err != nil {
		t.Fatal(err)
	}
	if err := svc.loadMembers(room); err != nil {
		t.Fatal(err)
	}
	if len(svc.recovered) != 1 || svc.recovered[0].resume || svc.recovered[0].recovery || svc.recovered[0].blocked == "" {
		t.Fatal("opening the Room must keep blocked work paused", svc.recovered)
	}
	after, err := restored.LoadAgent(id)
	if err != nil || after.Turn == nil || *after.Turn != *snapshot.Turn {
		t.Fatal("recovery changed the failed turn", err)
	}
}

func TestRoomRecoveryWaitsOnlyForTransientDirectoryLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &roomManager{store: &Store{dir: t.TempDir()}}
		room := emptyRoom()
		s, err := OpenStore(m.roomDir(room.RoomID), room.RoomID)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if _, err := m.recoveryStore(t.Context(), room.RoomIdentity); !errors.Is(err, ErrLocked) {
			t.Fatal(err)
		}
		time.AfterFunc(time.Millisecond, func() {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		})
		recovered, err := m.recoveryStore(t.Context(), room.RoomIdentity)
		if err != nil {
			t.Fatal(err)
		}
		recovered.Close()
	})
}

func hasRoomOwner(owners []RoomIdentity, owner RoomIdentity) bool {
	for _, id := range owners {
		if id == owner {
			return true
		}
	}
	return false
}

func awaitRecovery(t *testing.T, m *roomManager) {
	t.Helper()
	m.mu.Lock()
	var done []chan struct{}
	for _, rt := range m.runtimes {
		if rt.busy {
			done = append(done, rt.operationDone)
		}
	}
	m.mu.Unlock()
	for _, ch := range done {
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatal("runtime recovery did not settle")
		}
	}
}

func restoredTestManager(t *testing.T, previous *roomManager) *roomManager {
	t.Helper()
	m := testManager(t, previous.store.dir, nil)
	m.config, m.factory = previous.config, previous.factory
	return m
}

func awaitOpenRuntime(t *testing.T, m *roomManager, owner RoomIdentity) {
	t.Helper()
	m.mu.Lock()
	rt := m.runtimes[owner]
	done := rt.operationDone
	m.mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Room did not recover", owner)
	}
	if rt.service == nil || rt.status != "ready" {
		t.Fatal("Room recovery failed", rt)
	}
}
