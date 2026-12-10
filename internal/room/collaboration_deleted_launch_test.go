//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func TestCollaborationDeletedLaunchQueryReplayAndRestart(t *testing.T) {
	m, in, native, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "deleted-launch")
	if _, err := m.deleteCollaborationFromSource(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
	roots := []string{native, m.roomDir(room.RoomID), filepath.Join(m.store.dir, "rooms.json")}
	before := launchStatusFiles(t, roots...)
	assertDeleted := func(v collaborationLaunchView) {
		t.Helper()
		if v.LaunchID != in.CreateID || v.SourceSeq != in.SourceSeq || v.Status != "deleted" || v.Room != nil || v.Control != nil || v.Deletion == nil || !v.Deletion.Deleted || v.Deletion.DeletedAt.IsZero() || v.Deletion.Target != room.RoomIdentity || v.Deletion.OperationID != req.OperationID || v.Deletion.ExpectedRevision != req.ExpectedRevision || v.End == nil || !v.End.Done || !v.End.ResponsibilitySettled {
			t.Fatalf("lost final evidence: %+v", v)
		}
	}
	for i := 0; i < 3; i++ {
		assertDeleted(launchStatusCLI(t, env, "--id", in.CreateID))
	}
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"launch-status", "--source-seq", fmt.Sprint(in.SourceSeq)}, nil, &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	var matches collaborationLaunchMatches
	if err := json.Unmarshal(out.Bytes(), &matches); err != nil || len(matches.Launches) != 1 || matches.Truncated {
		t.Fatal(out.String(), err)
	}
	assertDeleted(matches.Launches[0])
	// Both production source CLI and human create paths must stop before even
	// code-policy preflight, regardless of changed launch options.
	for _, code := range []bool{false, true} {
		input := in.collaborationSelection
		input.Source, input.Name = RoomIdentity{}, "changed name"
		if code {
			input.CodePolicy = &collaboration.CodePolicy{Version: 1}
		}
		body, _ := json.Marshal(input)
		out.Reset()
		err := runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID, "--input", "-"}, bytes.NewReader(body), &out, io.Discard, env)
		if err == nil {
			t.Fatal("deleted launch was accepted")
		}
		var failure apiError
		// CLI preserves a filtered launch JSON and the original outcome.
		_, raw, found := strings.Cut(err.Error(), "; launch=")
		raw, _, _ = strings.Cut(raw, "; original_operation_id=")
		var v collaborationLaunchView
		if !found || json.Unmarshal([]byte(raw), &v) != nil || !strings.Contains(err.Error(), "outcome=not_applied") {
			t.Fatal("replay lost original receipt", err)
		}
		assertDeleted(v)
		in.CodePolicy = input.CodePolicy
		w := managerHTTP(m, "/v1/collaboration/create", in)
		if w.Code != http.StatusConflict || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Launch == nil {
			t.Fatal(w.Code, w.Body.String())
		}
		assertDeleted(*failure.Launch)
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, roots...)) {
		t.Fatal("query/replay changed catalog, target or native calls")
	}
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.defaultRuntime = m.defaultRuntime
	restored.config.access, _, _ = accessFixture(t)
	source := openRoomOK(t, restored, roomSummary{RoomIdentity: req.RoomIdentity}, "source-deleted-query")
	before = launchStatusFiles(t, roots...)
	q := collaborationLaunchStatusRequest{ServiceInfo: source.info, Caller: req.Caller, OperationID: in.CreateID}
	value, err := restored.collaborationLaunchStatus(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	assertDeleted(value.(collaborationLaunchView))
	in.ServiceEpoch, in.CodePolicy = restored.epoch, nil
	if _, err := restored.createCollaboration(t.Context(), in); !errors.Is(err, ErrConflict) {
		t.Fatal("restart replay admitted", err)
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, roots...)) {
		t.Fatal("restart query/replay wrote files")
	}
	restored.mu.Lock()
	rt, calls := restored.runtimes[room.RoomIdentity], restored.platformCalls.Len()
	restored.mu.Unlock()
	if rt != nil || calls != 0 {
		t.Fatal("deleted target runtime/native call was recreated")
	}
	// A genuinely new human request and launch ID still use normal admission.
	in.SourceSeq = collaborationNewSourceMessage(t, restored, in.Source, "Start another collaboration with the same task scope.")
	in.CreateID = "fresh-authorized-launch"
	fresh := createCollaborationRoom(t, restored, in)
	if fresh.RoomIdentity == room.RoomIdentity {
		t.Fatal("new launch reused deleted target")
	}
}

func TestCollaborationDeletedLaunchSearchVisibilityAndBound(t *testing.T) {
	m, in, native, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	req := sourceEndRequest(t, m, room.RoomIdentity, "query-only")
	// Historical valid receipts allow query-capacity and mixed live/deleted
	// coverage without running 22 identical deletion lifecycles.
	m.mu.Lock()
	next := m.copyIndex()
	for i := 0; i < 22; i++ {
		next.CollaborationDeletions = append(next.CollaborationDeletions, collaborationDeletionRecord{Target: RoomIdentity{RoomID: fmt.Sprintf("deleted-%d", i), RoomInstance: fmt.Sprintf("instance-%d", i)}, LaunchID: fmt.Sprintf("old-launch-%d", i), Source: in.Source, StartSeq: in.SourceSeq, StartHumanID: humanCaller.ID, OperationID: "human-delete", Operator: humanCaller.ID, RequestDigest: fmt.Sprintf("%064x", i), DeletedAt: time.Now().UTC()})
	}
	// A receipt without original author evidence is never source-visible.
	next.CollaborationDeletions[0].StartHumanID = ""
	err := m.saveIndex(next)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	before := launchStatusFiles(t, native, filepath.Join(m.store.dir, "rooms.json"), m.roomDir(room.RoomID))
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"launch-status", "--source-seq", fmt.Sprint(in.SourceSeq)}, nil, &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	var matches collaborationLaunchMatches
	if json.Unmarshal(out.Bytes(), &matches) != nil || len(matches.Launches) != 20 || !matches.Truncated || matches.Warning == "" {
		t.Fatal(out.String())
	}
	q := collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: "old-launch-1"}
	for _, change := range []func(*collaborationLaunchStatusRequest){
		func(q *collaborationLaunchStatusRequest) { q.OperationID = "old-launch-0" },
		func(q *collaborationLaunchStatusRequest) { q.Caller.MembershipID = "stale" },
		func(q *collaborationLaunchStatusRequest) { q.ServiceEpoch = "stale" },
		func(q *collaborationLaunchStatusRequest) { q.RoomInstance = "other-instance" },
	} {
		bad := q
		change(&bad)
		if _, err := m.collaborationLaunchStatus(t.Context(), bad); err == nil {
			t.Fatal("unproven source accessed deletion", bad)
		}
	}
	// Another visible human's message cannot substitute for the saved author.
	m.mu.Lock()
	m.index.CollaborationDeletions[1].StartHumanID = "another-human"
	m.mu.Unlock()
	if _, err := m.collaborationLaunchStatus(t.Context(), q); !errors.Is(err, ErrIdentity) {
		t.Fatal("changed author accepted", err)
	}
	m.mu.Lock()
	m.index.CollaborationDeletions[1].StartHumanID = humanCaller.ID
	m.mu.Unlock()
	if !reflect.DeepEqual(before, launchStatusFiles(t, native, filepath.Join(m.store.dir, "rooms.json"), m.roomDir(room.RoomID))) {
		t.Fatal("queries changed files")
	}
	if _, err := os.Stat(m.roomDir("deleted-1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("query recreated deleted directory", err)
	}
}

func TestCollaborationDeletedLaunchSpaceAndSourceIsolation(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "space-delete")
	if _, err := m.deleteCollaborationFromSource(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
	other, otherIn, _, otherEnv := collaborationSourceCLIFixture(t)
	otherIn.TeamID, otherIn.LeadRole, otherIn.WorkerRoles = "", "", nil
	second := createCollaborationRoom(t, other, otherIn)
	if own := launchStatusCLI(t, otherEnv, "--id", in.CreateID); own.Deletion != nil || own.Room.RoomIdentity != second.RoomIdentity {
		t.Fatal("another Space inherited the deletion", own)
	}
	if deleted := launchStatusCLI(t, env, "--id", in.CreateID); deleted.Room != nil || !deleted.Deletion.Deleted {
		t.Fatal("independent creation changed original receipt", deleted)
	}
	// Exercise the two catalog/access owners concurrently with the same launch
	// ID, rather than relying only on sequential independence.
	results := make(chan error, 2)
	for _, space := range []struct {
		manager *roomManager
		request collaborationLaunchStatusRequest
		deleted bool
	}{
		{m, collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: in.CreateID}, true},
		{other, collaborationLaunchStatusRequest{ServiceInfo: ServiceInfo{RoomIdentity: otherIn.Source, ServiceEpoch: otherEnv("TEAMX_SERVICE_EPOCH")}, Caller: agentCaller(otherEnv("TEAMX_AGENT_ID"), otherEnv("TEAMX_MEMBERSHIP_ID")), OperationID: otherIn.CreateID}, false},
	} {
		go func() {
			for i := 0; i < 10; i++ {
				value, err := space.manager.collaborationLaunchStatus(t.Context(), space.request)
				if err != nil {
					results <- err
					return
				}
				v := value.(collaborationLaunchView)
				if (v.Status == "deleted") != space.deleted || !space.deleted && (v.Room == nil || v.Room.RoomIdentity != second.RoomIdentity) {
					results <- errors.New("concurrent Space query crossed catalogs")
					return
				}
			}
			results <- nil
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	// Even with a valid target-local member body, the first Space's execution
	// credential cannot authenticate to the second access owner.
	q := collaborationLaunchStatusRequest{ServiceInfo: ServiceInfo{RoomIdentity: otherIn.Source, ServiceEpoch: other.epoch}, Caller: agentCaller(otherEnv("TEAMX_AGENT_ID"), otherEnv("TEAMX_MEMBERSHIP_ID")), OperationID: in.CreateID}
	raw, _ := json.Marshal(q)
	w := accessRequest(other.config.access.wrap(other), http.MethodPost, "/v1/collaboration/launch-status", env("TEAMX_EXECUTION_TOKEN"), "", string(raw), nil)
	if w.Code == http.StatusOK || strings.Contains(w.Body.String(), second.RoomInstance) {
		t.Fatal("cross-Space credential accepted or disclosed target", w.Code, w.Body.String())
	}
	// A second legitimate source in the same Space gets no receipt from the
	// first conversation, even though its member and message are valid.
	m.mu.Lock()
	otherSource, err := m.create(roomSelection{CreateID: "other-source", IsDirect: true, AgentRoleID: assistantRoleID})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	svc := openRoomOK(t, m, otherSource, "other-source-open")
	managedPost(t, m, svc, "Can I inspect a different source's collaboration?")
	snapshot, _ := svc.store.LoadRoom()
	q.ServiceInfo, q.Caller = svc.info, agentCaller(snapshot.Members[0].AgentID, snapshot.Members[0].MembershipID)
	if _, err := m.collaborationLaunchStatus(t.Context(), q); !errors.Is(err, ErrIdentity) {
		t.Fatal("unrelated source read deletion evidence", err)
	}
}
