//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sourceDeleteRequest(t *testing.T, m *roomManager, target RoomIdentity, id string) collaborationSourceEndRequest {
	t.Helper()
	req := sourceEndRequest(t, m, target, id)
	m.mu.Lock()
	source, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	message, err := callRoomWrite[PostReceipt](t.Context(), source.room, PostMessage{RoomIdentity: req.RoomIdentity, Caller: humanCaller, ClientMessageID: "delete-linked-" + id, Text: "End and permanently delete this exact linked collaboration room."})
	if err != nil {
		t.Fatal(err)
	}
	req.SourceSeq = message.Seq
	return req
}

func savedCollaborationDeletion(t *testing.T, m *roomManager, target RoomIdentity) collaborationDeletionRecord {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.index.CollaborationDeletions {
		if d.Target == target {
			return d
		}
	}
	t.Fatal("missing catalog deletion evidence")
	return collaborationDeletionRecord{}
}

func TestCollaborationSourceDeleteCLIAndAuthority(t *testing.T) {
	m, in, native, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "delete-from-source")
	before := launchStatusFiles(t, m.roomDir(room.RoomID), native)
	for name, change := range map[string]func(*collaborationSourceEndRequest){
		"human":           func(r *collaborationSourceEndRequest) { r.Caller = humanCaller },
		"membership":      func(r *collaborationSourceEndRequest) { r.Caller.MembershipID = "stale" },
		"epoch":           func(r *collaborationSourceEndRequest) { r.ServiceEpoch = "stale" },
		"instance":        func(r *collaborationSourceEndRequest) { r.Target.RoomInstance = "other" },
		"launch":          func(r *collaborationSourceEndRequest) { r.LaunchID = "other" },
		"source":          func(r *collaborationSourceEndRequest) { r.Target = r.RoomIdentity },
		"startup-message": func(r *collaborationSourceEndRequest) { r.SourceSeq = in.SourceSeq },
		"revision":        func(r *collaborationSourceEndRequest) { r.ExpectedRevision++ },
	} {
		t.Run(name, func(t *testing.T) {
			bad := req
			change(&bad)
			if _, err := m.deleteCollaborationFromSource(t.Context(), bad); err == nil {
				t.Fatal("invalid deletion admitted")
			}
		})
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, m.roomDir(room.RoomID), native)) {
		t.Fatal("rejected deletion changed target")
	}
	body, _ := json.Marshal(req.collaborationSourceEndInput)
	args := []string{"delete", "--id", req.OperationID, "--revision", fmt.Sprint(req.ExpectedRevision), "--input", "-"}
	for _, extra := range [][]string{{"--assignment", "forged"}, {"--room", "another"}} {
		if err := runCollaborationCLI(t.Context(), append(append([]string{}, args...), extra...), bytes.NewReader(body), io.Discard, io.Discard, env); err == nil {
			t.Fatal("unbound CLI admitted")
		}
	}
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	var view collaborationLaunchView
	if err := json.Unmarshal(out.Bytes(), &view); err != nil || view.Deletion == nil || !view.Deletion.EndDone || view.Deletion.Phase != "closing" || view.End == nil || !view.End.Done {
		t.Fatal(view, err, out.String())
	}
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
	d := savedCollaborationDeletion(t, m, room.RoomIdentity)
	if d.DeletedAt.IsZero() || d.Authorization == nil || d.Authorization.SourceSeq != req.SourceSeq || d.Source != in.Source || d.StartSeq != in.SourceSeq || d.EndOperationID != view.Deletion.EndOperationID || d.StartHumanID != humanCaller.ID {
		t.Fatal("incorrect final provenance", d)
	}
	if _, err := os.Stat(m.roomDir(room.RoomID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("target still present", err)
	}
	if _, err := readPublishedRoom(m.roomDir(in.Source.RoomID), in.Source); err != nil {
		t.Fatal("source was changed", err)
	}
	before = launchStatusFiles(t, filepath.Join(m.store.dir, "rooms.json"), native)
	replay, err := m.deleteCollaborationFromSource(t.Context(), req)
	if err != nil || replay.Deletion == nil || !replay.Deletion.Deleted || replay.Room != nil {
		t.Fatal("lost-response replay", replay, err)
	}
	changed := req
	changed.ExpectedRevision++
	if _, err := m.deleteCollaborationFromSource(t.Context(), changed); !errors.Is(err, ErrConflict) {
		t.Fatal("changed revision replay admitted", err)
	}
	other := req
	other.OperationID = "different-delete-id"
	canonical, err := m.deleteCollaborationFromSource(t.Context(), other)
	if err != nil || canonical.Deletion.OperationID != req.OperationID {
		t.Fatal("new ID replaced canonical receipt", canonical, err)
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, filepath.Join(m.store.dir, "rooms.json"), native)) {
		t.Fatal("replay wrote new evidence/native calls")
	}
	if err := m.validateIndex(); err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationSourceDeleteWaitsForEndWithoutDeletionSlot(t *testing.T) {
	entered, cancelled, settle := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m, room, start, native := collaborationExecutionFixture(t, func(s *service, _ MemberIdentity, ctx context.Context) error {
		if s.collaborationRun != nil {
			close(entered)
		}
		<-ctx.Done()
		close(cancelled)
		<-settle
		return ctx.Err()
	}, nil)
	t.Cleanup(func() {
		select {
		case <-settle:
		default:
			close(settle)
		}
	})
	collaborationExecutionOperation(t, m, "start", start)
	<-entered
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "delete-live")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := m.deleteCollaborationFromSource(ctx, req); done <- err }()
	select {
	case <-cancelled:
	case err := <-done:
		t.Fatal("rejected before stopping", err)
	case <-time.After(8 * time.Second):
		t.Fatal("end never reached worker")
	}
	cancel()
	m.mu.Lock()
	e, _ := m.workspaceRoom(room.RoomIdentity)
	control, err := m.loadCollaborationControl(room.RoomIdentity)
	rt := m.runtimes[room.RoomIdentity]
	busy := rt != nil && rt.busy
	records := len(m.index.CollaborationDeletions)
	m.mu.Unlock()
	if err != nil || e.Status != "ready" || busy || records != 0 || !control.Ended || control.Pending == "" || control.Receipts[control.Pending].Deletion == nil {
		t.Fatal("deletion nested in end", e, control, busy, records, err)
	}
	// Same-ID retries cannot run a second end owner while the first settles.
	if _, err := m.deleteCollaborationFromSource(t.Context(), req); !errors.Is(err, ErrBusy) {
		t.Fatal("concurrent end admitted", err)
	}
	member := collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: humanCaller, RoomIdentity: room.RoomIdentity, OperationID: "late-prepare", ExpectedRevision: 1, Task: start.Task, Preset: "coder"}
	if _, err := m.changeCollaborationMember(member, "prepare"); err == nil {
		t.Fatal("new member admitted across end freeze")
	}
	close(settle)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("disconnect canceled accepted deletion")
	}
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
	calls, _ := os.ReadFile(filepath.Join(native, "task-calls"))
	if strings.Count(string(calls), `"claim", "release"`) != 1 || strings.Contains(string(calls), `"claim", "complete"`) {
		t.Fatal("incorrect native settlement", string(calls))
	}
}

func TestCollaborationSourceDeleteCapacityRetainsEndAndRetries(t *testing.T) {
	m, in, _, _ := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "capacity-delete")
	m.mu.Lock()
	next := m.copyIndex()
	for i := 0; i < maxCollaborationDeletions; i++ {
		next.CollaborationDeletions = append(next.CollaborationDeletions, collaborationDeletionRecord{Target: RoomIdentity{RoomID: fmt.Sprintf("old-%d", i), RoomInstance: fmt.Sprintf("instance-%d", i)}, LaunchID: fmt.Sprintf("launch-%d", i), OperationID: fmt.Sprintf("delete-%d", i), Operator: "operator", RequestDigest: strings.Repeat("ab", 32), DeletedAt: time.Now().UTC()})
	}
	err := m.saveIndex(next)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	view, err := m.deleteCollaborationFromSource(t.Context(), req)
	if !errors.Is(err, ErrCapacity) || view.Deletion == nil || !view.Deletion.EndDone || view.Deletion.Blocker != "deletion_not_submitted" {
		t.Fatal("capacity hid successful end", view, err)
	}
	m.mu.Lock()
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	control, readErr := m.loadCollaborationControl(room.RoomIdentity)
	count := len(m.index.CollaborationDeletions)
	m.mu.Unlock()
	if readErr != nil || entry.Status != "ready" || !control.Ended || control.Pending != "" || count != maxCollaborationDeletions {
		t.Fatal("capacity changed end/deletion", entry, control, readErr)
	}
	query, queryErr := m.collaborationLaunchStatus(t.Context(), collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.LaunchID})
	if queryErr != nil {
		t.Fatal(queryErr)
	}
	projection := query.(collaborationLaunchView)
	if projection.Status != "ended" || projection.Deletion == nil || projection.Deletion.Blocker != "deletion_not_submitted" || !projection.Deletion.EndDone || projection.Deletion.Deleted {
		t.Fatal("query lost ended/unsubmitted boundary", projection)
	}
	// An independent end receipt is not coupled to catalog deletion capacity.
	another := in
	another.CreateID = "only-end-capacity"
	m.mu.Lock()
	source, _ := m.runtimeServiceLocked(in.Source)
	m.mu.Unlock()
	message, postErr := callRoomWrite[PostReceipt](t.Context(), source.room, PostMessage{RoomIdentity: in.Source, Caller: humanCaller, ClientMessageID: "start-second-capacity", Text: "Start a separate collaboration for this task scope."})
	if postErr != nil {
		t.Fatal(postErr)
	}
	another.SourceSeq = message.Seq
	second := createCollaborationRoom(t, m, another)
	end := sourceEndRequest(t, m, second.RoomIdentity, "end-capacity")
	if v, err := m.endCollaborationFromSource(t.Context(), end); err != nil || !v.End.Done {
		t.Fatal("deletion capacity blocked end", v, err)
	}
	// Test fixture releases a slot explicitly; production never evicts receipts.
	m.mu.Lock()
	next = m.copyIndex()
	next.CollaborationDeletions = next.CollaborationDeletions[:maxCollaborationDeletions-1]
	err = m.saveIndex(next)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.deleteCollaborationFromSource(t.Context(), req); err != nil {
		t.Fatal("original intent failed to resume", err)
	}
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
}

func TestCollaborationSourceDeleteOriginalEndAndActionIsolation(t *testing.T) {
	m, in, _, _ := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	end := sourceEndRequest(t, m, room.RoomIdentity, "end-only")
	if _, err := m.endCollaborationFromSource(t.Context(), end); err != nil {
		t.Fatal(err)
	}
	if _, err := m.deleteCollaborationFromSource(t.Context(), end); !errors.Is(err, ErrConflict) {
		t.Fatal("end intent upgraded to delete", err)
	}
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "delete-ended")
	if _, err := m.deleteCollaborationFromSource(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
	d := savedCollaborationDeletion(t, m, room.RoomIdentity)
	if d.EndOperationID != collaborationDerivedID("source-end", end.OperationID, end.RoomInstance) {
		t.Fatal("created a second end", d)
	}
}

func TestCollaborationSourceDeleteFinalCatalogFailureRecovery(t *testing.T) {
	m, in, _, _ := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "commit-failure-delete")
	rename := m.store.ops.rename
	commits := 0
	m.store.ops.rename = func(from, to string) error {
		if to == m.indexPath() {
			commits++
			if commits == 3 {
				return errors.New("lost final catalog commit")
			}
		}
		return rename(from, to)
	}
	if _, err := m.deleteCollaborationFromSource(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	failed := awaitDeletion(t, m, room)
	if failed == nil || failed.DeletionPhase != "removing" {
		t.Fatal("final failure lost removing authority", failed)
	}
	d := savedCollaborationDeletion(t, m, room.RoomIdentity)
	if !d.DeletedAt.IsZero() {
		t.Fatal("failed final catalog claimed deleted")
	}
	if _, err := os.Stat(m.roomDir(room.RoomID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected removed directory", err)
	}
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	if d := savedCollaborationDeletion(t, restored, room.RoomIdentity); !d.DeletedAt.IsZero() {
		t.Fatal("restart forged completion")
	}
	restored.mu.Lock()
	entry, readErr := restored.workspaceRoom(room.RoomIdentity)
	rt := restored.runtimes[room.RoomIdentity]
	autoRan := rt != nil && (rt.service != nil || rt.busy)
	restored.mu.Unlock()
	if readErr != nil || entry.Status != "deleting" || autoRan {
		t.Fatal("restart auto-replayed deletion", entry, readErr)
	}
	source := openRoomOK(t, restored, roomSummary{RoomIdentity: req.RoomIdentity}, "source-delete-removing-retry")
	req.ServiceInfo = source.info
	before := launchStatusFiles(t, restored.roomDir(room.RoomID), filepath.Join(restored.store.dir, "rooms.json"))
	value, queryErr := restored.collaborationLaunchStatus(t.Context(), collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.LaunchID})
	if queryErr != nil {
		t.Fatal("removing query required missing config", queryErr)
	}
	v := value.(collaborationLaunchView)
	if v.Deletion == nil || v.Deletion.Phase != "removing" || v.Deletion.Deleted || !v.Deletion.EndDone || v.Deletion.NextOwner != "operator" {
		t.Fatal("partial removal was projected as final", v)
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, restored.roomDir(room.RoomID), filepath.Join(restored.store.dir, "rooms.json"))) {
		t.Fatal("query changed interrupted deletion")
	}
	if _, err := restored.deleteCollaborationFromSource(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if failed := awaitDeletion(t, restored, room); failed != nil {
		t.Fatal(failed)
	}
	if d := savedCollaborationDeletion(t, restored, room.RoomIdentity); d.DeletedAt.IsZero() {
		t.Fatal("explicit retry did not commit final evidence")
	}
	if err := restored.validateIndex(); err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationSourceDeleteHumanPausedResponsibility(t *testing.T) {
	m, room, start, native := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	collaborationExecutionOperation(t, m, "start", start)
	pause := start
	pause.OperationID, pause.Action, pause.ExpectedRevision = "pause-before-delete", "pause", 1
	if _, err := m.controlCollaboration(pause); err != nil {
		t.Fatal(err)
	}
	beginDeletion(t, m, room)
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
	calls, _ := os.ReadFile(filepath.Join(native, "task-calls"))
	if strings.Count(string(calls), `"claim", "release"`) != 1 {
		t.Fatal("human deletion used Close instead of explicit Stop", string(calls))
	}
	d := savedCollaborationDeletion(t, m, room.RoomIdentity)
	if d.Authorization != nil || d.Operator != humanCaller.ID || d.EndOperationID == "" || d.DeletedAt.IsZero() {
		t.Fatal("human provenance incorrect", d)
	}
}

func TestCollaborationSourceDeleteJoinsDispatchAndScopeQuery(t *testing.T) {
	m, in, _, _ := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "delete-dispatch")
	dispatchCtx, stopDispatch := context.WithCancel(context.Background())
	scopeCtx, stopScope := context.WithCancel(context.Background())
	defer stopDispatch()
	defer stopScope()
	releaseScope := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-releaseScope:
		default:
			close(releaseScope)
		}
	})
	loop := &collaborationDispatcher{cancel: stopDispatch, done: make(chan struct{}), scopeRead: &collaborationScopeRead{cancel: stopScope, done: make(chan struct{})}}
	loop.iteration.Lock()
	m.mu.Lock()
	m.collaborationDispatchers = map[RoomIdentity]*collaborationDispatcher{room.RoomIdentity: loop}
	m.mu.Unlock()
	go func() { <-dispatchCtx.Done(); close(loop.done) }()
	go func() {
		<-scopeCtx.Done()
		<-releaseScope
		m.mu.Lock()
		close(loop.scopeRead.done)
		loop.scopeRead = nil
		m.mu.Unlock()
	}()
	done := make(chan error, 1)
	go func() { _, err := m.deleteCollaborationFromSource(t.Context(), req); done <- err }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		m.mu.Lock()
		control, err := m.loadCollaborationControl(room.RoomIdentity)
		e, _ := m.workspaceRoom(room.RoomIdentity)
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if control.Ended {
			if e.Status != "ready" {
				t.Fatal("deletion entered before dispatch joined")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("end did not freeze dispatch")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case err := <-done:
		t.Fatal("delete skipped entered iteration", err)
	default:
	}
	loop.iteration.Unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handoff blocked")
	}
	select {
	case <-scopeCtx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("scope query not canceled")
	}
	if _, err := os.Stat(m.roomDir(room.RoomID)); err != nil {
		t.Fatal("directory removed before query joined", err)
	}
	retry, retryErr := m.deleteCollaborationFromSource(t.Context(), req)
	if retryErr != nil || retry.Deletion == nil || !retry.Deletion.EndDone || retry.Deletion.EndPending || retry.Deletion.Phase != "closing" || retry.Deletion.Deleted {
		t.Fatal("in-flight retry lost admitted end/deletion evidence", retry, retryErr)
	}
	close(releaseScope)
	if failed := awaitDeletion(t, m, room); failed != nil {
		t.Fatal(failed)
	}
	m.mu.Lock()
	retained := m.collaborationDispatchers[room.RoomIdentity]
	m.mu.Unlock()
	if retained != nil {
		t.Fatal("deleted target retained its dispatcher")
	}
}

func TestCollaborationSourceDeletePendingEndRestart(t *testing.T) {
	entered := make(chan struct{})
	m, room, start, native := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	}, nil)
	collaborationExecutionOperation(t, m, "start", start)
	select {
	case <-entered:
	case <-time.After(8 * time.Second):
		t.Fatal("worker backend did not open")
	}
	pause := start
	pause.OperationID, pause.Action, pause.ExpectedRevision = "pause-before-delete-restart", "pause", 1
	if _, err := m.controlCollaboration(pause); err != nil {
		t.Fatal(err)
	}
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "interrupted-delete")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	svc.settleCollaborationTools = func(context.Context, MemberIdentity) error { return ErrBusy }
	first, err := m.deleteCollaborationFromSource(t.Context(), req)
	if !errors.Is(err, ErrBusy) || first.Deletion == nil || !first.Deletion.EndPending || first.Deletion.EndDone {
		t.Fatal("missing pending end", first, err)
	}
	m.mu.Lock()
	e, _ := m.workspaceRoom(room.RoomIdentity)
	count := len(m.index.CollaborationDeletions)
	m.mu.Unlock()
	if e.Status != "ready" || count != 0 {
		t.Fatal("failed end entered deletion", e, count)
	}
	// Another explicit delete returns the canonical intent, never replaces it.
	other := req
	other.OperationID = "other-delete"
	canonical, err := m.deleteCollaborationFromSource(t.Context(), other)
	if err != nil || canonical.Deletion.OperationID != req.OperationID {
		t.Fatal("canonical pending delete lost", canonical, err)
	}
	svc.settleCollaborationTools = nil
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	source := openRoomOK(t, restored, roomSummary{RoomIdentity: req.RoomIdentity}, "source-delete-end-retry")
	req.ServiceInfo = source.info
	m.mu.Lock()
	oldControl, readErr := m.loadCollaborationControl(room.RoomIdentity)
	m.mu.Unlock()
	if readErr != nil || oldControl.Receipts[first.Deletion.EndOperationID].Deletion == nil {
		t.Fatal("lost original deletion followup", readErr)
	}
	if _, err := restored.deleteCollaborationFromSource(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if failed := awaitDeletion(t, restored, room); failed != nil {
		t.Fatal(failed)
	}
	d := savedCollaborationDeletion(t, restored, room.RoomIdentity)
	if d.EndOperationID != first.Deletion.EndOperationID || d.DeletedAt.IsZero() {
		t.Fatal("replaced original end on recovery", d)
	}
	calls, _ := os.ReadFile(filepath.Join(native, "task-calls"))
	if strings.Count(string(calls), `"claim", "release"`) != 1 || strings.Count(string(calls), `"claim", "2"`) != 1 {
		t.Fatal("restart duplicated native responsibility", string(calls))
	}
}

func TestCollaborationSourceDeleteDoesNotAdoptUnrelatedPendingEnd(t *testing.T) {
	m, room, start, _ := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	collaborationExecutionOperation(t, m, "start", start)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	svc.settleCollaborationTools = func(context.Context, MemberIdentity) error { return ErrBusy }
	t.Cleanup(func() { svc.settleCollaborationTools = nil })
	end := sourceEndRequest(t, m, room.RoomIdentity, "unrelated-end")
	if _, err := m.endCollaborationFromSource(t.Context(), end); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	req := sourceDeleteRequest(t, m, room.RoomIdentity, "new-delete-during-end")
	before := launchStatusFiles(t, m.collaborationControlPath(room.RoomIdentity), filepath.Join(m.store.dir, "rooms.json"))
	if _, err := m.deleteCollaborationFromSource(t.Context(), req); !errors.Is(err, ErrBusy) {
		t.Fatal("unrelated pending end adopted", err)
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, m.collaborationControlPath(room.RoomIdentity), filepath.Join(m.store.dir, "rooms.json"))) {
		t.Fatal("delete changed unrelated pending end")
	}
}
