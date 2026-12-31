//go:build integration || e2e

package room

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestConversationShareHostedReading(t *testing.T) {
	home := t.TempDir()
	s := hostedFixture(t, home)
	s.access.config.Deployment.ConversationSharing = "authenticated"
	owner, alice, space := hostedLogin(t, s, "alice")
	reader, bob, reserved := hostedSession(t, s, "bob")
	m := hostedGitLabReady(t, s, space, owner)
	m.mu.Lock()
	room, err := m.create(roomSelection{CreateID: "review", IsDirect: true, AgentRoleID: assistantRoleID, Name: "讨论"})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	dir := m.roomDir(room.RoomID)
	appendSharedDiscussion(t, m, room, alice.UserID, RoomMessage{Text: "first"}, RoomMessage{Text: "second"})
	prefix := spaceRoute(space) + "/v1/rooms/share/"
	req := shareOwnerRequest{ServiceInfo{room.RoomIdentity, m.epoch}, Caller{Author: Author{Kind: "human", ID: alice.UserID}}}
	post := func(path string, in any, want int, out any) {
		t.Helper()
		w := hostedRequest(s, prefix+path, in, owner, "")
		if w.Code != want || out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("%s: HTTP %d, want %d", path, w.Code, want)
		}
	}
	var page sharePageResponse
	preview := sharePreviewRequest{shareOwnerRequest: req, Audience: "authenticated_link", Mode: "snapshot", Limit: new(1)}
	post("preview", preview, 200, &page)
	if page.Boundary == nil || page.Through != 2 || !page.HasOlder {
		t.Fatal("missing preview boundary")
	}
	appendSharedDiscussion(t, m, room, alice.UserID, RoomMessage{Text: "later"})
	preview.Boundary = page.Boundary
	preview.Before = new(2)
	post("preview", preview, 200, &page)
	if len(page.Messages) != 1 || page.Messages[0].Text != "first" || page.Through != 2 {
		t.Fatal("preview moved")
	}
	issue := shareApplyRequest{shareOwnerRequest: req, Action: "create", RequestID: "create", ExpectedRevision: new(uint64), conversationShareOptions: conversationShareOptions{Audience: "authenticated_link", Mode: "snapshot", ValidDays: 7}, Boundary: page.Boundary}
	preview.IncludeTasks, issue.IncludeTasks = true, true
	post("preview", preview, 400, nil)
	post("apply", issue, 400, nil)
	preview.IncludeTasks, issue.IncludeTasks = false, false
	preview.Mode, issue.Mode = "live", "live"
	post("preview", preview, 400, nil)
	post("apply", issue, 400, nil)
	preview.Mode, issue.Mode = "snapshot", "snapshot"
	issue.Boundary.ThroughSeq++
	post("apply", issue, 409, nil)
	issue.Boundary.ThroughSeq--
	var created, retry shareOwnerView
	post("apply", issue, 200, &created)
	if created.Grant == nil || !strings.HasPrefix(created.Fragment, "v1."+space+".") || created.Revision != 1 {
		t.Fatal("missing grant")
	}
	post("apply", issue, 200, &retry)
	if retry.Fragment != "" || retry.Revision != created.Revision {
		t.Fatal("retry issued another link")
	}
	post("state", req, 200, &retry)
	if retry.Fragment != "" || retry.RequestID != issue.RequestID {
		t.Fatal("invalid state")
	}
	if w := hostedRequest(s, prefix+"state", req, reader, ""); w.Code != 403 {
		t.Fatal("reader gained owner access", w.Code)
	}
	var existing shareOwnerView
	post("link", req, 200, &existing)
	if existing.Fragment != created.Fragment || existing.Revision != created.Revision {
		t.Fatal("owner link mismatch")
	}
	if w := hostedRequest(s, prefix+"link", req, reader, ""); w.Code != 403 {
		t.Fatal("visitor could fetch owner link", w.Code)
	}
	issue.MessageSeqs = []uint64{1}
	post("apply", issue, 409, nil)
	issue.MessageSeqs = nil
	fragment := created.Fragment
	request := func(path string, cookie *http.Cookie) *http.Request {
		t.Helper()
		r := httptest.NewRequest("GET", s.access.public+path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if fragment != "" {
			r.Header.Set(shareHeader, fragment)
		}
		return r
	}
	get := func(path string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		s.ServeHTTP(w, request(path, cookie))
		if w.Code != want {
			t.Fatalf("%s: HTTP %d, want %d", path, w.Code, want)
		}
		return w
	}
	const messages = "/v1/share/messages"
	const check = "/v1/share/check"
	readFile := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	index, history := readFile(m.indexPath()), readFile(filepath.Join(dir, "room.json"))
	get(messages, nil, 401)
	get("/v1/share/tasks", reader, 404)
	for _, tc := range []struct {
		header, value string
		status        int
	}{
		{"Authorization", "Bearer " + strings.Repeat("a", 43), 401},
		{"Origin", "https://other.example", 403},
		{"X-Forwarded-Host", "other.example", 403},
		{shareHeader, fragment, 404},
	} {
		r := request(messages, reader)
		r.Header.Add(tc.header, tc.value)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatal(tc.header, w.Code)
		}
	}
	write := request("/v1/access/logout", owner)
	write.Method = "POST"
	write.Header.Set("Origin", s.access.public)
	denied := httptest.NewRecorder()
	s.ServeHTTP(denied, write)
	if denied.Code != 404 {
		t.Fatal("share header accepted outside data route")
	}

	get(spaceRoute(space)+"/v1/rooms", owner, 404)
	get(spaceRoute(space)+messages, reader, 404)
	get(messages+"?room_id=other", reader, 400)
	get(messages+"?after=1&around=1", reader, 400)
	get(messages+"?limit=101", reader, 400)
	get(check, reader, 204)
	get(check+"?through=2", reader, 400)
	w := get(messages+"?limit=1", reader, 200)
	var data sharePageResponse
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Through != 2 || len(data.Messages) != 1 || data.Messages[0].Text != "second" || data.Boundary != nil || data.ExpiresAt.IsZero() {
		t.Fatal("invalid fixed page")
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("unsafe page caching")
	}
	for _, value := range []string{alice.UserID, room.RoomInstance, fragment, "later", "through_seq", "cleared_through", "share_id", "digest"} {
		if strings.Contains(w.Body.String(), value) {
			t.Fatal("private data in shared page")
		}
	}
	get(messages+"?before=2&through=2", reader, 200)
	get(messages+"?around=1", reader, 200)
	fragment = ""
	get(messages, reader, 404)
	get("/share", nil, 200)
	get("/ui/share.mjs", nil, 200)
	fragment = created.Fragment
	if !bytes.Equal(index, readFile(m.indexPath())) || !bytes.Equal(history, readFile(filepath.Join(dir, "room.json"))) {
		t.Fatal("reading changed room or catalog")
	}
	if _, err := os.Stat(filepath.Join(dir, "human-read.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected read receipt")
	}
	s.mu.Lock()
	_, published := s.spaceRecordLocked(reserved)
	s.mu.Unlock()
	if published {
		t.Fatal("reading published visitor Space")
	}
	m.mu.Lock()
	opened := m.runtimes[room.RoomIdentity] != nil
	m.mu.Unlock()
	if opened {
		t.Fatal("reading created a Room runtime")
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s = hostedFixture(t, home)
	get(messages, reader, 404)
	record := spaceRecordForTest(t, s, space)
	s.start(record, nil, spaceAddress(strings.TrimPrefix(s.access.internal, "http://")))
	m = waitSpaceState(t, s, space, "ready").manager
	req.ServiceEpoch = m.epoch
	get(messages, reader, 404)
	post("state", req, 200, &retry)
	if retry.Grant == nil || retry.Grant.ShareID != created.Grant.ShareID {
		t.Fatal("policy change lost grant")
	}
	preview.shareOwnerRequest = req
	post("preview", preview, 403, nil)
	if _, err := s.changeSpaceStatus(space, "archive", record.Version, alice); err != nil {
		t.Fatal(err)
	}
	get(messages, reader, 404)
	archived := waitSpaceArchived(t, s, space)
	s.access.config.Deployment.ConversationSharing = "authenticated"
	get(check, reader, 404)
	if _, err := s.changeSpaceStatus(space, "restore", archived.Version, alice); err != nil {
		t.Fatal(err)
	}
	m = waitSpaceState(t, s, space, "ready").manager
	req.ServiceEpoch = m.epoch
	get(messages, reader, 200)
	if _, err := s.access.users.setStatus(bob.UserID, "disabled"); err != nil {
		t.Fatal(err)
	}
	get(check, reader, 401)
	get(check, owner, 204)
	if _, err := s.access.users.setStatus(bob.UserID, "active"); err != nil {
		t.Fatal(err)
	}
	reader, _, _ = hostedSession(t, s, "bob")
	if _, err := s.access.users.setStatus(alice.UserID, "disabled"); err != nil {
		t.Fatal(err)
	}
	get(messages, reader, 404)
	if _, err := s.access.users.setStatus(alice.UserID, "active"); err != nil {
		t.Fatal(err)
	}
	get(check, reader, 404)
	owner, _, _ = hostedSession(t, s, "alice")
	preview.shareOwnerRequest = req
	preview.Boundary = nil
	preview.Before = nil
	post("preview", preview, 200, &page)
	issue.shareOwnerRequest = req
	issue.Action, issue.RequestID, issue.ShareID, issue.ExpectedRevision, issue.Boundary = "replace", "replace", created.Grant.ShareID, &created.Revision, page.Boundary
	var replaced shareOwnerView
	issue.MessageSeqs = []uint64{}
	post("apply", issue, 400, nil)
	issue.MessageSeqs = []uint64{page.EligibleSeqs[1]}
	post("apply", issue, 200, &replaced)
	get(messages, reader, 404)
	fragment = replaced.Fragment
	var selected sharePageResponse
	w = get(messages, reader, 200)
	if json.Unmarshal(w.Body.Bytes(), &selected) != nil || selected.Through != 1 || len(selected.Messages) != 1 || selected.Messages[0].Text != "second" || len(selected.EligibleSeqs) > 0 {
		t.Fatal("visitor selection")
	}
	issue.MessageSeqs = nil
	stop := shareApplyRequest{shareOwnerRequest: req, Action: "stop", RequestID: "stop", ExpectedRevision: &replaced.Revision, ShareID: replaced.Grant.ShareID}
	stopDuringShareRead(t, s, m, request(messages, reader), func() { post("apply", stop, 200, nil) })
	get(messages, reader, 404)
	get(check, reader, 404)
	issue.Action, issue.RequestID, issue.ShareID, issue.ExpectedRevision = "create", "new", "", new(uint64(3))
	post("apply", issue, 200, &created)
	fragment = created.Fragment
	get(check, reader, 204)
	// Startup inspects every room and retains an idle recovery entry.
	awaitRecovery(t, m)
	m.mu.Lock()
	rt := m.runtimes[room.RoomIdentity]
	if rt == nil || rt.status != "closed" || rt.service != nil {
		m.mu.Unlock()
		t.Fatal("reader opened Room")
	}
	_, err = m.startDeletion(room.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	get(messages, reader, 404)
	if awaitDeletion(t, m, room) != nil {
		t.Fatal("deletion failed")
	}
	get(check, reader, 404)
}

func stopDuringShareRead(t *testing.T, s *spaceServer, m *roomManager, inFlight *http.Request, stop func()) {
	t.Helper()
	// Pause after credential lookup at the first history read. Stop must
	// settle independently and the old request must discard its result.
	done := make(chan *httptest.ResponseRecorder, 1)
	func() {
		m.store.lockMu.Lock()
		defer m.store.lockMu.Unlock()
		go func() {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, inFlight)
			done <- w
		}()
		deadline := time.Now().Add(5 * time.Second)
		for len(m.shares.readers) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("reader did not enter")
			}
			time.Sleep(time.Millisecond)
		}
		stop()
	}()
	if w := <-done; w.Code != 404 || strings.Contains(w.Body.String(), "first") || strings.Contains(w.Body.String(), "changed") {
		t.Fatal("revoked response escaped", w.Code)
	}
}

func appendSharedDiscussion(t *testing.T, m *roomManager, room roomSummary, owner string, messages ...RoomMessage) {
	t.Helper()
	store, err := OpenStore(m.roomDir(room.RoomID), room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h, err := store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		h.LatestSeq++
		h.Revision++
		if message.Author.Kind == "" {
			message.Author = Author{Kind: "human", ID: owner}
		}
		message.Seq, message.CreatedAt, message.ClientMessageID = h.LatestSeq, time.Now().UTC(), message.Text
		h.Messages = append(h.Messages, message)
	}
	if err := store.SaveRoom(h); err != nil {
		t.Fatal(err)
	}
}

func TestConversationShareHostedLiveUpdates(t *testing.T) {
	home := t.TempDir()
	s := hostedFixture(t, home)
	s.access.config.Deployment.ConversationSharing = "authenticated"
	owner, alice, space := hostedLogin(t, s, "alice")
	reader, _, reserved := hostedSession(t, s, "bob")
	m := hostedGitLabReady(t, s, space, owner)
	m.mu.Lock()
	room, err := m.create(roomSelection{CreateID: "discussion", TeamID: "sample", Name: "进展"})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	appendSharedDiscussion(t, m, room, alice.UserID, RoomMessage{Text: "first"})
	req := shareOwnerRequest{ServiceInfo{room.RoomIdentity, m.epoch}, Caller{Author: Author{Kind: "human", ID: alice.UserID}}}
	post := func(path string, in any, want int, out any) {
		t.Helper()
		w := hostedRequest(s, spaceRoute(space)+"/v1/rooms/share/"+path, in, owner, "")
		if w.Code != want || out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("%s: HTTP %d, want %d", path, w.Code, want)
		}
	}
	preview := sharePreviewRequest{shareOwnerRequest: req, Audience: "authenticated_link", Mode: "snapshot"}
	var page sharePageResponse
	post("preview", preview, 200, &page)
	issue := shareApplyRequest{shareOwnerRequest: req, Action: "create", RequestID: "live", ExpectedRevision: new(uint64), conversationShareOptions: conversationShareOptions{Audience: preview.Audience, Mode: "live", ValidDays: 7}, Boundary: page.Boundary}
	post("apply", issue, 409, nil)
	preview.IncludeTasks = true
	post("preview", preview, 400, nil)
	preview.IncludeTasks = false
	preview.Mode = "live"
	post("preview", preview, 200, &page)
	issue.Boundary = page.Boundary
	appendSharedDiscussion(t, m, room, alice.UserID, RoomMessage{Text: "second"})
	var live shareOwnerView
	post("apply", issue, 200, &live)
	if live.Grant == nil || live.Grant.Mode != "live" || live.Grant.ThroughSeq != 1 {
		t.Fatal("wrong grant")
	}
	request := func(path string) *http.Request {
		t.Helper()
		r := httptest.NewRequest("GET", s.access.public+"/v1/share/"+path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.AddCookie(reader)
		r.Header.Set(shareHeader, live.Fragment)
		return r
	}
	get := func(path string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		s.ServeHTTP(w, request(path))
		if w.Code != want {
			t.Fatalf("%s: HTTP %d, want %d", path, w.Code, want)
		}
		return w.Body.String()
	}
	get("tasks", 404)
	var initial sharePageResponse
	if json.Unmarshal([]byte(get("messages", 200)), &initial) != nil || initial.Mode != "live" || initial.Through != 2 || len(initial.Messages) != 2 || initial.Messages[1].Text != "second" || initial.Boundary != nil {
		t.Fatal("wrong first page")
	}
	for _, path := range []string{"check?through=3", "check?through=1&limit=1", "check?after=1", "check?through=1&through=2", "messages?after=1"} {
		get(path, 400)
	}
	appendSharedDiscussion(t, m, room, alice.UserID, RoomMessage{Type: "event", Text: "internal-event",
		Event: &RoomEvent{ID: "op", Kind: "result", OperationID: "op", ResultVersion: 1, ResultRef: "result/op", Actor: req.Caller.Author}})
	check := func(want shareMessageChange) {
		t.Helper()
		var got shareMessageChange
		if json.Unmarshal([]byte(get("check?through=2", 200)), &got) != nil || got != want {
			t.Fatalf("check returned %+v, want %+v", got, want)
		}
	}
	check(shareMessageChange{Through: 2})
	appendSharedDiscussion(t, m, room, alice.UserID, RoomMessage{Text: "third"}, RoomMessage{Text: "fourth"})
	check(shareMessageChange{Changed: true, Through: 4})
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s = hostedFixture(t, home)
	s.access.config.Deployment.ConversationSharing = "authenticated"
	s.start(spaceRecordForTest(t, s, space), nil, spaceAddress(strings.TrimPrefix(s.access.internal, "http://")))
	m = waitSpaceState(t, s, space, "ready").manager
	awaitRecovery(t, m)
	check(shareMessageChange{Changed: true, Through: 4})
	var delta sharePageResponse
	if json.Unmarshal([]byte(get("messages?after=2&through=4", 200)), &delta) != nil || len(delta.Messages) != 2 || delta.Messages[0].Number != 3 || delta.Messages[0].Text != "third" || delta.Messages[1].Text != "fourth" {
		t.Fatal("incorrect delta")
	}
	m.mu.Lock()
	rt := m.runtimes[room.RoomIdentity]
	closed := rt != nil && rt.status == "closed" && rt.service == nil
	m.mu.Unlock()
	s.mu.Lock()
	_, published := s.spaceRecordLocked(reserved)
	s.mu.Unlock()
	if !closed || published {
		t.Fatal("reading activated a runtime")
	}
	stop := shareApplyRequest{shareOwnerRequest: req, Action: "stop", RequestID: "stop", ExpectedRevision: &live.Revision, ShareID: live.Grant.ShareID}
	stop.ServiceEpoch = m.epoch
	stopDuringShareRead(t, s, m, request("check?through=2"), func() { post("apply", stop, 200, nil) })
	get("check?through=4", 404)
	get("messages?after=2&through=4", 404)
}

// Use a real closed collaboration with a published observation. No dispatch
// loop, workspace preparation, external task provider or member is needed.
func sharedCollaborationRoom(t *testing.T, m *roomManager, source RoomIdentity) roomSummary {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	sel := roomSelection{CreateID: "export", Name: "导出协作", Collaboration: true}
	room, err := m.createPreparedRoom(sel, func(s roomSelection) (roomIndexEntry, error) {
		e, err := m.prepareRoomConfiguration(s, s.Name, "导出协作", m.defaultRuntime, collaborationMembers(), nil, schedulingParallel, workspaceConfig{Root: "workspaces"})
		if err != nil {
			return e, err
		}
		c := &e.Initialization.Config
		lead, worker := c.Members[0], c.Members[1]
		lead.Participation = ParticipationLead
		worker.Participation, worker.MembershipID, worker.Workspace = ParticipationWorker, "", ""
		d := sharedTaskFixture().in.Definition
		d.ID, d.Source, d.SourceSeq = s.CreateID, source, 1
		d.Lead = MemberIdentity{RoomIdentity: c.RoomIdentity, AgentID: lead.AgentID, MembershipID: lead.MembershipID}
		d.PlatformID, d.PlatformVersion, d.MaxParallelWorkers = "private-platform", 1, 1
		d.BranchScope, d.OperationScope = []string{"task/*"}, []string{"publish-task-branch"}
		c.Version, c.Members = collaborationConfigVersion, []managedMember{lead}
		c.Collaboration = &managedCollaboration{Definition: d, WorkerPresets: []managedMember{worker}, Request: collaborationSelection{
			Source: d.Source, SourceSeq: d.SourceSeq, Root: d.Root, Integration: d.Integration, LeadRole: lead.AgentID, WorkerRoles: []string{worker.AgentID},
			PlatformID: d.PlatformID, PlatformVersion: d.PlatformVersion, MaxParallelWorkers: d.MaxParallelWorkers, BranchScope: d.BranchScope, OperationScope: d.OperationScope,
		}}
		return e, validateInitialization(e, *e.Initialization, m.platformCatalog)
	})
	if err != nil {
		t.Fatal(err)
	}
	return room
}

func publishSharedTasks(m *roomManager, id RoomIdentity, edit func(*taskapi.Observation)) {
	obs := sharedTaskFixture().in.Scope
	obs.ObservedAt = time.Now().UTC()
	if edit != nil {
		edit(&obs)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.collaborationDispatchers == nil {
		m.collaborationDispatchers = make(map[RoomIdentity]*collaborationDispatcher)
	}
	done := make(chan struct{})
	close(done)
	m.collaborationDispatchers[id] = &collaborationDispatcher{observation: obs, done: done, cancel: func() {}}
}

func TestConversationShareHostedTasks(t *testing.T) {
	home := t.TempDir()
	s := hostedFixture(t, home)
	s.access.config.Deployment.ConversationSharing = "authenticated"
	owner, alice, space := hostedLogin(t, s, "alice")
	reader, _, reserved := hostedSession(t, s, "bob")
	m := hostedGitLabReady(t, s, space, owner)
	m.mu.Lock()
	source, err := m.create(roomSelection{CreateID: "source", TeamID: "sample", Name: "讨论"})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	appendSharedDiscussion(t, m, source, alice.UserID, RoomMessage{Text: "private-source"})
	room := sharedCollaborationRoom(t, m, source.RoomIdentity)
	id := room.RoomIdentity
	req := shareOwnerRequest{ServiceInfo{id, m.epoch}, Caller{Author: Author{Kind: "human", ID: alice.UserID}}}
	post := func(path string, input any, want int, out any) {
		t.Helper()
		w := hostedRequest(s, spaceRoute(space)+"/v1/rooms/share/"+path, input, owner, "")
		if w.Code != want || out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil || strings.Contains(w.Body.String(), "private-") {
			t.Fatalf("%s: HTTP %d, want %d or unexpected response fields", path, w.Code, want)
		}
	}
	var fragment string
	request := func(path string) *http.Request {
		r := httptest.NewRequest("GET", s.access.public+"/v1/share/"+path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.AddCookie(reader)
		r.Header.Set(shareHeader, fragment)
		return r
	}
	get := func(path string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		s.ServeHTTP(w, request(path))
		if w.Code != want || strings.Contains(w.Body.String(), "private-") || strings.Contains(w.Body.String(), "task_digest") || strings.Contains(w.Body.String(), "native_id") {
			t.Fatalf("%s: HTTP %d, want %d or unexpected response fields", path, w.Code, want)
		}
		return w.Body.String()
	}
	preview := sharePreviewRequest{shareOwnerRequest: req, Audience: "authenticated_link", Mode: "snapshot", IncludeTasks: true}
	var page sharePageResponse
	post("preview", preview, 409, nil)
	publishSharedTasks(m, id, nil)
	post("preview", preview, 200, &page)
	if page.Through != 0 || !page.IncludeTasks || page.Tasks == nil || page.Boundary.TaskDigest == "" {
		t.Fatal("missing task-only preview")
	}
	issue := shareApplyRequest{shareOwnerRequest: req, Action: "create", RequestID: "fixed", ExpectedRevision: new(uint64), conversationShareOptions: conversationShareOptions{Audience: preview.Audience, Mode: preview.Mode, IncludeTasks: true, ValidDays: 7}, Boundary: page.Boundary}
	review := func(o *taskapi.Observation) { o.Tasks[1].AwaitingIndependentReview = true }
	publishSharedTasks(m, id, review)
	post("apply", issue, 409, nil)
	publishSharedTasks(m, id, nil)
	issue.IncludeTasks = false
	post("apply", issue, 409, nil)
	issue.IncludeTasks = true
	var fixed, retry shareOwnerView
	post("apply", issue, 200, &fixed)
	fragment = fixed.Fragment
	publishSharedTasks(m, id, review)
	post("apply", issue, 200, &retry)
	if retry.Fragment != "" || !retry.Grant.IncludeTasks {
		t.Fatal("bad retry")
	}
	want, _ := json.Marshal(page.Tasks)
	if get("tasks", 200) != string(want) {
		t.Fatal("fixed panel drifted")
	}
	var messages sharePageResponse
	if json.Unmarshal([]byte(get("messages", 200)), &messages) != nil || !messages.IncludeTasks || messages.Tasks != nil || messages.Through != 0 {
		t.Fatal("invalid empty history")
	}
	for _, path := range []string{"tasks?known_version=" + page.Tasks.Version, "tasks?through=0", "tasks?room_id=other", "check?known_version=" + page.Tasks.Version} {
		get(path, 400)
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s = hostedFixture(t, home)
	s.access.config.Deployment.ConversationSharing = "authenticated"
	s.start(spaceRecordForTest(t, s, space), nil, spaceAddress(strings.TrimPrefix(s.access.internal, "http://")))
	m = waitSpaceState(t, s, space, "ready").manager
	awaitRecovery(t, m)
	if get("tasks", 200) != string(want) {
		t.Fatal("restart changed fixed panel")
	}
	preview.ServiceEpoch, issue.ServiceEpoch = m.epoch, m.epoch
	preview.Mode = "live"
	page = sharePageResponse{}
	publishSharedTasks(m, id, nil)
	post("preview", preview, 200, &page)
	issue.Action, issue.RequestID, issue.ExpectedRevision, issue.ShareID, issue.Mode, issue.Boundary = "replace", "live", &fixed.Revision, fixed.Grant.ShareID, preview.Mode, page.Boundary
	publishSharedTasks(m, id, func(o *taskapi.Observation) { o.Tasks[1].Body = "private-edit" })
	post("apply", issue, 409, nil)
	publishSharedTasks(m, id, review)
	var live shareOwnerView
	post("apply", issue, 200, &live)
	get("tasks", 404)
	fragment = live.Fragment
	var panel sharedTaskPanel
	if json.Unmarshal([]byte(get("tasks", 200)), &panel) != nil || panel.Tasks[1].Review != "pending" {
		t.Fatal("review not shared")
	}
	known := "tasks?known_version=" + panel.Version
	get(known, 204)
	get(known+"&known_version="+panel.Version, 400)
	publishSharedTasks(m, id, func(o *taskapi.Observation) {
		review(o)
		o.Tasks[1].Title = "private-edit"
		extra := o.Tasks[1]
		extra.Ref.NativeID = "private-extra"
		o.Tasks = append(o.Tasks, extra)
	})
	get(known, 204)
	publishSharedTasks(m, id, nil)
	if !strings.Contains(get("check?through=0", 200), `"changed":false`) || get(known, 200) == "" {
		t.Fatal("review-only change missed")
	}
	// Task projection can fail independently while the first discussion
	// message arrives on a link that started with an empty timeline.
	publishSharedTasks(m, id, func(o *taskapi.Observation) {
		o.Tasks = make([]taskapi.Task, collaboration.MaxTasks+1)
	})
	appendSharedDiscussion(t, m, room, alice.UserID, RoomMessage{Text: "首次讨论"})
	if !strings.Contains(get(known, 503), "share_tasks_unavailable") ||
		!strings.Contains(get("check?through=0", 200), `"through":1`) ||
		!strings.Contains(get("messages?after=0&through=1", 200), "首次讨论") {
		t.Fatal("task failure interfered with message catch-up")
	}
	publishSharedTasks(m, id, nil)
	s.mu.Lock()
	_, published := s.spaceRecordLocked(reserved)
	s.mu.Unlock()
	if published {
		t.Fatal("visitor Space initialized")
	}
	stop := shareApplyRequest{shareOwnerRequest: preview.shareOwnerRequest, Action: "stop", RequestID: "stop", ExpectedRevision: &live.Revision, ShareID: live.Grant.ShareID}
	var stopped shareOwnerView
	stopDuringShareRead(t, s, m, request("tasks"), func() { post("apply", stop, 200, &stopped) })
	get("tasks", 404)
	get("messages", 404)
	preview.IncludeTasks = false
	page = sharePageResponse{}
	post("preview", preview, 200, &page)
	if page.IncludeTasks || page.Tasks != nil || page.Boundary.TaskDigest != "" {
		t.Fatal("discussion-only preview retained task access")
	}
	issue.Action, issue.RequestID, issue.ExpectedRevision = "create", "discussion", &stopped.Revision
	issue.ShareID, issue.IncludeTasks, issue.Boundary = "", false, page.Boundary
	var discussion shareOwnerView
	post("apply", issue, 200, &discussion)
	fragment = discussion.Fragment
	get("messages", 200)
	get("tasks", 404)
}

func shareDeliveryFixture(t *testing.T, m *roomManager, room roomSummary) (string, RoomMessage) {
	t.Helper()
	config, _ := readManagedRoom(t, m, room)
	member := config.Members[0]
	root := resolveMemberWorkspace(m.roomDir(room.RoomID), *config.Workspace, member).Directory
	writeFileFixture(t, filepath.Join(root, "private", "月度任务单.md"), []byte("# 已核对版本\n\n![图](https://images.invalid/p.png) [另一份](other.md)"))
	var word bytes.Buffer
	archive := zip.NewWriter(&word)
	for name, part := range map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>月度任务单</w:t></w:r></w:p></w:body></w:document>`,
	} {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	writeFileFixture(t, filepath.Join(root, "private", "月度任务单.docx"), word.Bytes())
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return root, RoomMessage{Author: Author{Kind: "agent", ID: member.AgentID}, AuthorMembershipID: member.MembershipID, WorkspaceRootID: workspaceRootID(room.RoomIdentity, member.MembershipID, real), Text: "[月度任务单](private/月度任务单.md)"}
}

func TestConversationShareDelivery(t *testing.T) {
	home := t.TempDir()
	s := hostedFixture(t, home)
	s.access.config.Deployment.ConversationSharing = "authenticated"
	owner, alice, space := hostedLogin(t, s, "alice")
	reader, _, reserved := hostedSession(t, s, "bob")
	m := hostedGitLabReady(t, s, space, owner)
	m.mu.Lock()
	room, err := m.create(roomSelection{CreateID: "delivery", TeamID: "sample", Name: "交付"})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	root, msg := shareDeliveryFixture(t, m, room)
	latest := msg
	latest.Text = "更新 [月度任务单](./private/月度任务单.md) [Word](private/月度任务单.docx) [未找到](missing.md) [受保护](.git/config.txt) [网页](report.html)"
	appendSharedDiscussion(t, m, room, alice.UserID, msg, latest)
	req := shareOwnerRequest{ServiceInfo{room.RoomIdentity, m.epoch}, Caller{Author: Author{Kind: "human", ID: alice.UserID}}}
	post := func(endpoint string, in any, status int, out any) *httptest.ResponseRecorder {
		t.Helper()
		w := hostedRequest(s, spaceRoute(space)+"/v1/rooms/share/"+endpoint, in, owner, "")
		if w.Code != status || out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("%s: got %d, want %d", endpoint, w.Code, status)
		}
		return w
	}
	get := func(fragment, endpoint string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", s.access.public+"/v1/share/"+endpoint, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set(shareHeader, fragment)
		r.AddCookie(reader)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("read: got %d want %d", w.Code, status)
		}
		return w
	}
	preview := sharePreviewRequest{shareOwnerRequest: req, Audience: "authenticated_link", Mode: "live", Limit: new(1)}
	var page sharePageResponse
	post("preview", preview, 200, &page)
	if !page.HasFiles || !page.HasOlder {
		t.Fatal("no candidates")
	}
	preview.Boundary, preview.ListFiles, preview.Limit = page.Boundary, true, nil
	var listing sharePageResponse
	post("preview", preview, 200, &listing)
	files := listing.Candidates
	if len(files) != 5 || len(files[0].Messages) != 2 || files[0].Reason != "" || files[1].Reason != "" || files[2].Reason == "" || files[3].Reason == "" || files[4].Reason == "" {
		t.Fatal(files)
	}
	preview.ListFiles = false
	preview.FileIDs = []string{files[0].Candidate}
	var checked sharePageResponse
	post("preview", preview, 200, &checked)
	if checked.FilesDigest == "" {
		t.Fatal(checked.Candidates)
	}
	preview.FilesDigest, preview.Candidate = checked.FilesDigest, files[0].Candidate
	verified := post("file-preview", preview, 200, nil).Body.String()
	if _, err := os.Stat(m.shares.copiesPath()); !os.IsNotExist(err) {
		t.Fatal("preview wrote copies", err)
	}
	issue := shareApplyRequest{shareOwnerRequest: req, Action: "create", RequestID: "create", ExpectedRevision: new(uint64), conversationShareOptions: conversationShareOptions{Audience: preview.Audience, Mode: preview.Mode, ValidDays: 7}, Boundary: page.Boundary, shareFileSelection: preview.shareFileSelection}
	var first, created shareOwnerView
	post("apply", issue, 200, &first)
	oldRoute := "files?id=" + first.Grant.Files[0].ID
	get(first.Fragment, oldRoute, 200)
	issue.Action, issue.RequestID = "replace", "reissue"
	issue.ExpectedRevision, issue.ShareID, issue.ReviewedFiles = &first.Revision, first.Grant.ShareID, true
	post("apply", issue, 200, &created)
	get(first.Fragment, oldRoute, 404)
	get(created.Fragment, oldRoute, 404)
	if _, err := os.Stat(filepath.Join(m.shares.copiesPath(), first.Grant.ShareID)); !os.IsNotExist(err) {
		t.Fatal("superseded copies retained", err)
	}
	file := created.Grant.Files[0]
	route := "files?id=" + file.ID
	read := func() {
		w := get(created.Fragment, route, 200)
		if w.Body.String() != verified || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("wrong file response")
		}
	}
	read()
	get(created.Fragment, route+"&path=other", 400)
	get(created.Fragment, "files?id="+strings.Repeat("a", 32), 404)
	next := msg
	next.Text = "稍后 " + msg.Text
	appendSharedDiscussion(t, m, room, alice.UserID, next)
	w := get(created.Fragment, "messages", 200)
	var visitor sharePageResponse
	if json.Unmarshal(w.Body.Bytes(), &visitor) != nil || len(visitor.Messages) != 3 || strings.Contains(w.Body.String(), "private/") || strings.Contains(w.Body.String(), file.Source) || strings.Contains(w.Body.String(), file.Candidate) || strings.Count(w.Body.String(), file.ID) != 2 || visitor.Messages[2].Links[0].File != nil {
		t.Fatal("unexpected exposure or missing links")
	}
	md := filepath.Join(root, "private", "月度任务单.md")
	writeFileFixture(t, md, []byte("changed"))
	post("file-preview", preview, 409, nil)
	replace := issue
	replace.Action, replace.ExpectedRevision, replace.ShareID, replace.RequestID, replace.ReviewedFiles = "replace", &created.Revision, created.Grant.ShareID, "replace", true
	post("apply", replace, 409, nil)
	read()
	if err := os.Remove(md); err != nil {
		t.Fatal(err)
	}
	var retry shareOwnerView
	post("apply", issue, 200, &retry)
	if retry.Fragment != "" || retry.Revision != created.Revision {
		t.Fatal("replayed publication")
	}
	read()
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s = hostedFixture(t, home)
	s.access.config.Deployment.ConversationSharing = "authenticated"
	s.start(spaceRecordForTest(t, s, space), nil, spaceAddress(strings.TrimPrefix(s.access.internal, "http://")))
	m = waitSpaceState(t, s, space, "ready").manager
	req.ServiceEpoch = m.epoch
	read()
	if _, err := os.Stat(hostedSpaceRoots(home, reserved).Home); !os.IsNotExist(err) {
		t.Fatal("visitor space initialized", err)
	}
	copyPath := filepath.Join(m.shares.copiesPath(), created.Grant.ShareID, file.ID)
	writeFileFixture(t, copyPath, bytes.Repeat([]byte("x"), len(verified)))
	get(created.Fragment, route, 503)
	get(created.Fragment, "messages", 200)
	stop := shareApplyRequest{shareOwnerRequest: req, Action: "stop", ExpectedRevision: &created.Revision, ShareID: created.Grant.ShareID, RequestID: "stop"}
	writeFileFixture(t, copyPath, []byte(verified))
	inFlight := httptest.NewRequest("GET", s.access.public+"/v1/share/"+route, nil)
	inFlight.RemoteAddr = "127.0.0.1:1234"
	inFlight.Header.Set(shareHeader, created.Fragment)
	inFlight.AddCookie(reader)
	stopDuringShareRead(t, s, m, inFlight, func() { post("apply", stop, 200, nil) })
	get(created.Fragment, route, 404)
	if _, err := os.Stat(copyPath); !os.IsNotExist(err) {
		t.Fatal("copy retained", err)
	}
}
