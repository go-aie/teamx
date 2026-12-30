package room

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func publicRead(t *testing.T, h *roomHarness, mode ReadMode, latest int, after, snapshot *uint64) ReadPage {
	t.Helper()
	return roomCall[ReadPage](t, h, ReadMessages{RoomIdentity: h.id, Caller: humanCaller, PublicTimeline: true,
		Mode: mode, Latest: latest, After: after, SnapshotSeq: snapshot})
}

func messageSeqs(page ReadPage) []uint64 {
	seqs := []uint64{}
	for _, m := range page.Messages {
		seqs = append(seqs, m.Seq)
	}
	return seqs
}

func TestCollaborationPublicTimelineGapsSnapshotsAndRestart(t *testing.T) {
	h, _ := collaborationFixture(t, 0, time.Minute)
	for i, gap := range []int{1, 3, 2} {
		for j := range gap {
			roomCall[PostReceipt](t, h, directedRequest(h, humanCaller, fmt.Sprintf("internal-%d-%d", i, j), "@user internal", "generation-A"))
		}
		roomCall[PostReceipt](t, h, h.post(agentCaller("lead", "generation-lead"), fmt.Sprintf("public-%d", i), "@user public conclusion"))
	}
	for j := range 4 {
		roomCall[PostReceipt](t, h, directedRequest(h, humanCaller, fmt.Sprintf("suffix-%d", j), "@user hidden suffix", "generation-B"))
	}
	latest := publicRead(t, h, ReadLatest, 2, nil, nil)
	if !reflect.DeepEqual(messageSeqs(latest), []uint64{6, 9}) || latest.SnapshotSeq != 13 || latest.ScannedThrough != 13 || latest.NextAfter != 13 || latest.HasMore || latest.ReadReceipt != "" || latest.TimelineStart == nil || *latest.TimelineStart != 2 {
		t.Fatal(latest)
	}
	// A fixed older snapshot crosses a whole hidden interval and keeps Seq.
	snapshot := latest.Messages[0].Seq - 1
	older := publicRead(t, h, ReadLatest, 2, nil, &snapshot)
	if !reflect.DeepEqual(messageSeqs(older), []uint64{2}) || older.SnapshotSeq != 5 || older.NextAfter != 5 || older.HasMore {
		t.Fatal(older)
	}
	// Newer range and its snapshot are independent of later publication.
	after, fixed := uint64(2), latest.SnapshotSeq
	roomCall[PostReceipt](t, h, h.post(agentCaller("lead", "generation-lead"), "late-summary", "later public"))
	h.reload(t, true)
	newer := publicRead(t, h, ReadRange, 0, &after, &fixed)
	if !reflect.DeepEqual(messageSeqs(newer), []uint64{6, 9}) || newer.SnapshotSeq != fixed || newer.NextAfter != fixed || newer.HasMore {
		t.Fatal(newer)
	}
	if got := publicRead(t, h, ReadLatest, 2, nil, nil); !reflect.DeepEqual(messageSeqs(got), []uint64{9, 14}) {
		t.Fatal(got)
	}
	// The details view still has the original bodies; human reading consumes
	// no Agent input and display must not become a delivery filter.
	raw := roomCall[ReadPage](t, h, ReadMessages{RoomIdentity: h.id, Caller: humanCaller, Mode: ReadLatest, Latest: 2})
	if !reflect.DeepEqual(messageSeqs(raw), []uint64{13, 14}) || raw.Messages[0].Text != "@user hidden suffix" || raw.Messages[1].Text != "later public" {
		t.Fatal(raw)
	}
	for _, m := range h.list(t).Members {
		if m.ReadThrough != 0 {
			t.Fatal("human view consumed Agent input", m)
		}
	}
	saved, err := h.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	reading, err := newHumanReadStore(h.store.dir, saved, "user").update(h.store, humanReadDelta{}, "")
	if err != nil || reading.UnreadCount != 4 || reading.MentionCount != 3 {
		t.Fatal("internal traffic changed public counts", reading, err)
	}
	roomError[ReadPage](t, h, ReadMessages{RoomIdentity: h.id, Caller: agentCaller("A", "generation-A"), PublicTimeline: true, Mode: ReadUnread}, ErrRequest)
}

func TestCollaborationPublicTimelineLongHiddenGap(t *testing.T) {
	// Latest must skip the gap in both directions. An extra public message
	// before the requested pair makes a fallback to the full history visible.
	state := historyRoom(maxPageMessages+4, "message")
	state.Version = collaborationRoomVersion
	for i := 2; i < len(state.Messages)-1; i++ {
		state.Messages[i].Type = "directed"
		state.Messages[i].Directed = &RoomDirected{Category: "message", Targets: []string{"generation-A"}}
	}
	page, err := (&Room{state: state}).Read(nil, ReadMessages{
		RoomIdentity: state.RoomIdentity, Caller: humanCaller, PublicTimeline: true, Mode: ReadLatest, Latest: 2,
	})
	if err != nil || !reflect.DeepEqual(messageSeqs(page), []uint64{2, state.LatestSeq}) ||
		page.FromExclusive != 1 || page.ScannedThrough != state.LatestSeq || page.NextAfter != state.LatestSeq || page.HasMore {
		t.Fatal(page, err)
	}
}

func TestCollaborationPublicTimelinePageContinuation(t *testing.T) {
	// Persist the interleaved history once. The cursor still has to cross
	// the private message at the page boundary after reopening the Store.
	state := historyRoom(2*105, "conclusion")
	for i := 0; i < len(state.Messages); i += 2 {
		state.Messages[i].Author = agentCaller("lead", "generation-lead").Author
		state.Messages[i].AuthorMembershipID = "generation-lead"
		seedDirectedMessage(&state, i+1, "generation-A")
	}
	h, _ := collaborationHistoryFixture(t, state)
	page := publicRead(t, h, ReadLatest, 105, nil, nil)
	if len(page.Messages) != maxPageMessages || !page.HasMore || page.NextAfter != 200 || page.Messages[0].Seq != 1 || page.Messages[99].Seq != 199 {
		t.Fatal(page)
	}
	h.reload(t, true)
	next := publicRead(t, h, ReadRange, 0, &page.NextAfter, &page.SnapshotSeq)
	if !reflect.DeepEqual(messageSeqs(next), []uint64{201, 203, 205, 207, 209}) || next.HasMore || next.NextAfter != 210 {
		t.Fatal(next)
	}
}

func TestCollaborationHumanReadingFiltersInternalMentionsAndRecovers(t *testing.T) {
	h, _ := collaborationFixture(t, 0)
	first := roomCall[PostReceipt](t, h, h.post(agentCaller("lead", "generation-lead"), "public", "@user public"))
	private := roomCall[PostReceipt](t, h, directedRequest(h, agentCaller("A", "generation-A"), "private", "@user private", "generation-B"))
	roomCall[PostReceipt](t, h, AppendRoomEvent{RoomIdentity: h.id, Event: RoomEvent{ID: "op", Kind: "result", OperationID: "op", ResultVersion: 1, ResultRef: "result/op", Targets: []string{"generation-A"}, Actor: Author{Kind: "system", ID: "service"}}, Summary: "@user operation record", CreatedAt: time.Now()})
	saved, err := h.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	reading := newHumanReadStore(h.store.dir, saved, "user")
	state, err := reading.update(h.store, humanReadDelta{IncludeNewMessages: true}, "")
	if err != nil || state.UnreadCount != 1 || state.MentionCount != 1 || !reflect.DeepEqual(*state.NewMessageSeqs, []uint64{first.Seq}) {
		t.Fatal(state, err)
	}
	// Even a guessed private mention cannot acquire a human read receipt.
	state = humanReadConfirm(t, reading, h.store, saved.LatestSeq, private.Seq)
	if state.Revision != 0 || len(state.MentionSeenSeqs) != 0 {
		t.Fatal(state)
	}
	state = humanReadOpen(t, reading, h.store, saved.LatestSeq)
	if state.UnreadCount != 1 || state.MentionCount != 1 {
		t.Fatal("opening does not acknowledge an unseen public mention", state)
	}
	humanReadConfirm(t, reading, h.store, saved.LatestSeq, first.Seq)
	h.reload(t, true)
	reading = newHumanReadStore(h.store.dir, saved, "user")
	state, err = reading.update(h.store, humanReadDelta{IncludeNewMessages: true}, "")
	if err != nil || state.OpenedThrough != saved.LatestSeq || state.UnreadCount != 0 || state.MentionCount != 0 || !reflect.DeepEqual(state.MentionSeenSeqs, []uint64{first.Seq}) {
		t.Fatal(state, err)
	}
	_, err, catalog := readHumanReadCatalog(h.store.dir, h.id, "user", "")
	if err != nil || catalog.Status != "ready" || catalog.UnreadCount != 0 || catalog.MentionCount != 0 {
		t.Fatal(catalog, err)
	}
	if page := publicRead(t, h, ReadAll, 0, nil, nil); !reflect.DeepEqual(messageSeqs(page), []uint64{first.Seq}) {
		t.Fatal(page)
	}
}

func TestCollaborationPublicTimelineEmptyAndOrdinaryCompatibility(t *testing.T) {
	h, _ := collaborationFixture(t, 0)
	roomCall[PostReceipt](t, h, directedRequest(h, humanCaller, "internal-only", "internal", "generation-A"))
	page := publicRead(t, h, ReadLatest, 50, nil, nil)
	if len(page.Messages) != 0 || page.TimelineStart == nil || *page.TimelineStart != 0 || page.NextAfter != 1 || page.HasMore {
		t.Fatal(page)
	}
	for _, direct := range []bool{false, true} {
		s := historyRoom(3, "public")
		s.IsDirect = direct
		s.InputLog = &roomLogRoot{Version: 1}
		x := newRoomHarness(t, s, nil)
		// Existing operation records remain visible in ordinary Rooms / DMs.
		roomCall[PostReceipt](t, x, AppendRoomEvent{RoomIdentity: x.id, Event: RoomEvent{ID: "legacy-op", Kind: "result", OperationID: "op", ResultVersion: 1, ResultRef: "result/op", Actor: Author{Kind: "system", ID: "service"}}, Summary: "operation result", CreatedAt: time.Now()})
		for _, mode := range []ReadMode{ReadLatest, ReadAll} {
			latest := 0
			if mode == ReadLatest {
				latest = 2
			}
			raw := roomCall[ReadPage](t, x, ReadMessages{RoomIdentity: x.id, Caller: humanCaller, Mode: mode, Latest: latest})
			got := publicRead(t, x, mode, latest, nil, nil)
			if !reflect.DeepEqual(raw, got) {
				t.Fatal("ordinary pagination changed", raw, got)
			}
		}
	}
}

func TestCollaborationCatalogPublicPreviewAndTimestamp(t *testing.T) {
	h, _ := collaborationFixture(t, 1)
	roomCall[PostReceipt](t, h, directedRequest(h, agentCaller("A", "generation-A"), "private-tail", "@user never preview this", "generation-B"))
	saved, err := h.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	m := testManager(t, t.TempDir(), managerTestProfiles(t))
	if err := os.CopyFS(m.roomDir(h.id.RoomID), os.DirFS(h.store.dir)); err != nil {
		t.Fatal(err)
	}
	// A valid managed configuration permits the real catalog to assemble this
	// stopped Room, without launching any Backend or task source.
	cfg := managedRoomConfig{Version: collaborationConfigVersion, RoomIdentity: h.id}
	for _, member := range saved.Members {
		cfg.Members = append(cfg.Members, managedMember{MemberState: member})
	}
	if err := writeTestJSON(m.roomDir(h.id.RoomID)+"/room-config.json", cfg); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(time.Hour)
	m.index.Rooms = []roomIndexEntry{{roomSummary: roomSummary{RoomIdentity: h.id, LastMessageAt: &stale}}}
	m.publishRoomsCatalogLocked()
	w := managerHTTP(m, "/v1/rooms", nil)
	var catalog roomsResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &catalog) != nil || len(catalog.Rooms) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	got := catalog.Rooms[0]
	if got.SummaryStatus != "ready" || got.HumanRead.Status != "ready" || got.LastMessagePreview == nil || got.LastMessagePreview.Text != "public discussion" || got.LastMessageAt == nil || !got.LastMessageAt.Equal(saved.Messages[0].CreatedAt) {
		t.Fatal(w.Body.String())
	}
	// Clearing the only public message leaves internal history in the same
	// native log. It must not inherit the old indexed activity timestamp.
	roomCall[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: 1})
	if err := os.RemoveAll(m.roomDir(h.id.RoomID)); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(m.roomDir(h.id.RoomID), os.DirFS(h.store.dir)); err != nil {
		t.Fatal(err)
	}
	if err := writeTestJSON(m.roomDir(h.id.RoomID)+"/room-config.json", cfg); err != nil {
		t.Fatal(err)
	}
	w = managerHTTP(m, "/v1/rooms", nil)
	catalog = roomsResponse{}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &catalog) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	got = catalog.Rooms[0]
	if got.LastMessageAt != nil || got.LastMessagePreview != nil || got.HumanRead.Status != "ready" || got.HumanRead.UnreadCount != 0 || got.HumanRead.MentionCount != 0 {
		t.Fatal(w.Body.String())
	}
}

func writeTestJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0600)
}

func TestCollaborationHumanReadHTTPSelectsPublicView(t *testing.T) {
	h, session := collaborationFixture(t, 1)
	roomCall[PostReceipt](t, h, directedRequest(h, humanCaller, "http-hidden", "internal HTTP body", "generation-A"))
	svc := session.service
	svc.requests = make(chan struct{}, 1)
	req := apiRequest{ServiceInfo: svc.info, Caller: humanCaller, Mode: ReadLatest, Latest: 50}
	b, _ := json.Marshal(req)
	w := httptest.NewRecorder()
	fixtureHTTPHandler(svc).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/read", bytes.NewReader(b)))
	var page ReadPage
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || !reflect.DeepEqual(messageSeqs(page), []uint64{1}) || page.TimelineStart == nil {
		t.Fatal(w.Code, w.Body.String())
	}
}
