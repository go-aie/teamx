package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func collaborationNewSourceMessage(t *testing.T, m *roomManager, source RoomIdentity, text string) uint64 {
	t.Helper()
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(source)
	m.mu.Unlock()
	managedPost(t, m, svc, text)
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	return snapshot.LatestSeq
}

func TestCollaborationLaunchIntentConcurrentIDs(t *testing.T) {
	parallelFixtureTest(t)
	m, in, nativeDir := collaborationMembersFixture(t)
	// Both requests pass the first admission before either can reserve a Room.
	// The second check must share the original catalog reservation lock.
	entered, release := make(chan struct{}, 2), make(chan struct{})
	replaceReferenceApplication(t, m, "scion", func(d *platforms.Definition) {
		verify := d.Workspace.Verify
		d.Workspace.Verify = func(ctx context.Context, h platforms.WorkspaceHost, q platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
			v, err := verify(ctx, h, q)
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return v, ctx.Err()
			}
			return v, err
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	type response struct {
		room roomSummary
		err  error
	}
	done := make(chan response, 2)
	for i := 0; i < 2; i++ {
		req := in
		req.CreateID, req.Name = fmt.Sprintf("concurrent-%d", i), fmt.Sprintf("Probe %d", i)
		go func() {
			r, err := m.createCollaboration(ctx, req)
			done <- response{r, err}
		}()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("both launches did not reach remote preparation")
		}
	}
	close(release)
	var winner roomSummary
	var loser apiError
	for i := 0; i < 2; i++ {
		select {
		case r := <-done:
			if r.err == nil {
				if winner.RoomID != "" {
					t.Fatal("both launches were accepted")
				}
				winner = r.room
			} else {
				w := httptest.NewRecorder()
				writeAPIError(w, r.err)
				if w.Code != http.StatusConflict || json.Unmarshal(w.Body.Bytes(), &loser) != nil || loser.Reason != "launch_intent_already_accepted" {
					t.Fatal(w.Code, w.Body.String())
				}
			}
		case <-ctx.Done():
			t.Fatal("launch did not settle")
		}
	}
	if winner.RoomID == "" || loser.Launch == nil || loser.Launch.Room.RoomIdentity != winner.RoomIdentity || loser.OperationID != winner.CreateID {
		t.Fatal(winner, loser)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, e := range m.index.Rooms {
		if e.Selection.Collaboration {
			count++
		}
	}
	if count != 1 || len(m.index.WorkspaceOperations) != 0 || m.platformCalls.Len() != 0 {
		t.Fatal("duplicate durable effects or unsettled native calls", count)
	}
	data, _ := os.ReadFile(filepath.Join(nativeDir, "queries"))
	if strings.Contains(string(data), "claim") {
		t.Fatal("create acquired a claim")
	}
}

func TestCollaborationLaunchIntentCLIConflictAndNewHumanRequest(t *testing.T) {
	parallelFixtureTest(t)
	m, in, nativeDir, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.BranchScope, in.OperationScope = nil, nil
	original := createCollaborationRoom(t, m, in)
	// The source and original Room are already durable; duplicate admission
	// must not perform remote preparation, even if that repository is now empty.
	if err := os.WriteFile(filepath.Join(nativeDir, "mode"), []byte("empty"), 0600); err != nil {
		t.Fatal(err)
	}
	remoteBefore := launchStatusFiles(t, nativeDir)
	for _, change := range []string{"name", "defaults", "integration", "scope", "platform-version"} {
		t.Run(change, func(t *testing.T) {
			input := in.collaborationSelection
			input.Source = RoomIdentity{}
			switch change {
			case "name":
				input.Name = "probe-new-name"
			case "defaults":
				input.MaxParallelWorkers = collaboration.DefaultParallelWorkers
				input.BranchScope, input.OperationScope = []string{"task/*"}, []string{"publish-task-branch"}
			case "integration":
				input.Integration = input.Root
			case "scope":
				input.BranchScope = []string{"other/*"}
			case "platform-version":
				input.PlatformVersion++
			}
			body, _ := json.Marshal(input)
			var out bytes.Buffer
			err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "replacement-" + change}, bytes.NewReader(body), &out, io.Discard, env)
			if err == nil || !strings.Contains(err.Error(), "launch_intent_already_accepted") || !strings.Contains(err.Error(), "original_operation_id="+in.CreateID) || !strings.Contains(err.Error(), original.RoomID) || !strings.Contains(err.Error(), `"failed_stage":"launch_admission"`) || strings.Contains(err.Error(), "repository_empty") {
				t.Fatal(err, out.String())
			}
		})
	}
	if !reflect.DeepEqual(remoteBefore, launchStatusFiles(t, nativeDir)) {
		t.Fatal("duplicate launch performed remote I/O")
	}
	// Source admission runs before exposing any existing receipt.
	for _, change := range []string{"human", "message", "instance", "platform", "root"} {
		bad := in
		bad.CreateID = "invalid-" + change
		switch change {
		case "human":
			bad.Caller.ID = "unrelated-human"
		case "message":
			bad.SourceSeq++
		case "instance":
			bad.Source.RoomInstance = "other-instance"
		case "platform":
			bad.PlatformID = "unrelated-platform"
		case "root":
			bad.Root.NativeID = "9999"
		}
		w := managerHTTP(m, "/v1/collaboration/create", bad)
		if w.Code == http.StatusOK || strings.Contains(w.Body.String(), original.RoomID) || strings.Contains(w.Body.String(), "launch_intent_already_accepted") {
			t.Fatal("unrelated request received original receipt", change, w.Code, w.Body.String())
		}
	}
	// Only the duplicate variations are expected to avoid remote reads; test
	// that boundary directly again after the unrelated-root read above.
	remoteBefore = launchStatusFiles(t, nativeDir)
	bad := in
	bad.CreateID = "another-probe"
	if w := managerHTTP(m, "/v1/collaboration/create", bad); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	if !reflect.DeepEqual(remoteBefore, launchStatusFiles(t, nativeDir)) {
		t.Fatal("duplicate launch performed remote I/O")
	}
	// Reusing an ID with different immutable input remains a conflict.
	bad = in
	bad.Integration = bad.Root
	if w := managerHTTP(m, "/v1/collaboration/create", bad); w.Code != http.StatusConflict {
		t.Fatal("same-ID payload change accepted", w.Code, w.Body.String())
	}
	// A later explicit human message may authorize another collaboration with
	// the same platform/root; there is no global Epic uniqueness constraint.
	if err := os.WriteFile(filepath.Join(nativeDir, "mode"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	in.SourceSeq = collaborationNewSourceMessage(t, m, in.Source, "explicitly-start-another")
	in.CreateID = "new-human-launch"
	second := createCollaborationRoom(t, m, in)
	if second.RoomIdentity == original.RoomIdentity {
		t.Fatal("new human request was merged into the old launch")
	}
}

func TestCollaborationLaunchIntentPendingReservationAndRestart(t *testing.T) {
	parallelFixtureTest(t)
	m, in, nativeDir := collaborationMembersFixture(t)
	original := createCollaborationRoom(t, m, in)
	m.mu.Lock()
	e, _ := m.workspaceRoom(original.RoomIdentity)
	c, _ := m.readWorkspaceRoomConfig(e)
	for i := range m.index.Rooms {
		if m.index.Rooms[i].RoomIdentity == original.RoomIdentity {
			m.index.Rooms[i].Status = "creating"
			m.index.Rooms[i].Initialization = &roomInitialization{Config: c}
			m.index.Rooms[i].Error = "PRIVATE_INITIALIZATION_FAILURE"
		}
	}
	err := m.saveIndex(m.index)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(m.roomDir(original.RoomID)); err != nil {
		t.Fatal(err)
	}
	root, catalog := m.store.dir, m.platformCatalog
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
	in.ServiceEpoch = restored.epoch
	for i := 0; i < 3; i++ {
		bad := in
		bad.CreateID = fmt.Sprintf("after-restart-%d", i)
		roots := []string{nativeDir, filepath.Join(root, "rooms.json"), restored.roomDir(original.RoomID)}
		before := launchStatusFiles(t, roots...)
		w := managerHTTP(restored, "/v1/collaboration/create", bad)
		var failure apiError
		if w.Code != http.StatusConflict || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Launch == nil || failure.Launch.Room.RoomIdentity != original.RoomIdentity || failure.Launch.Blocker != "room_initialization_failed" || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatal(w.Code, w.Body.String())
		}
		if !reflect.DeepEqual(before, launchStatusFiles(t, roots...)) {
			t.Fatal("duplicate admission resumed initialization or wrote state")
		}
	}
	// The exact original request still recovers the original reservation.
	in.collaborationSelection = c.Collaboration.Request
	if got := createCollaborationRoom(t, restored, in); got.RoomIdentity != original.RoomIdentity || got.Status != "ready" {
		t.Fatal(got)
	}
}
