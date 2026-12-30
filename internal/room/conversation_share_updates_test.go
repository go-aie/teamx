package room

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestShareMessageChangesPerReader(t *testing.T) {
	s := historyRoom(1, "问题")
	m, store := shareHistoryFixture(t, s)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	svc, err := startService(store.dir, s.RoomID, serviceConfig{}, func(*service, RoomSnapshot) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	m.runtimes[s.RoomIdentity] = &roomRuntime{status: "ready", service: svc}
	m.publishRoomsCatalogLocked()
	p, err := (shareMessageHistory{room: s}).preview("user", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	check := func(known, want int) {
		t.Helper()
		got, err := m.checkShareMessages("link", p, known)
		if err != nil || got.Through != want || got.Changed != (known < want) {
			t.Errorf("known %d, want %d, got %+v, %v", known, want, got, err)
		}
	}
	post := func(id string, notice bool) {
		t.Helper()
		caller := agentCallerIdentity(MemberIdentity{RoomIdentity: p.room, AgentID: "A", MembershipID: "generation-A"})
		_, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: p.room, Caller: caller,
			ClientMessageID: id, Text: id, FollowupNotice: notice})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(1, 1)
	post("followup-generation-A-question", true)
	check(1, 1)
	post("answer", false)
	post("detail", false)
	var readers sync.WaitGroup
	for _, known := range []int{1, 3, 2, 1} {
		readers.Go(func() { check(known, 3) })
	}
	readers.Wait()

	// A new arrival between pages belongs to the next batch.
	page := func(after int, text string, more bool) {
		t.Helper()
		got, err := m.readLiveShareMessages("link", p, shareMessageQuery{After: &after, Through: new(3), Limit: 1})
		if err != nil || got.Through != 3 || got.HasNewer != more || len(got.Messages) != 1 ||
			got.Messages[0].Number != after+1 || got.Messages[0].Text != text {
			t.Fatal(got, err)
		}
	}
	page(1, "answer", true)
	post("later", false)
	page(2, "detail", false)
	check(3, 4)
	check(4, 4)
	if _, err := m.readLiveShareMessages("link", p, shareMessageQuery{After: new(1)}); !errors.Is(err, ErrRequest) {
		t.Fatal("unbounded catch-up", err)
	}
	for _, known := range []int{-1, 5} {
		if _, err := m.checkShareMessages("link", p, known); !errors.Is(err, ErrRequest) {
			t.Fatal(known, err)
		}
	}
	if _, err := svc.room.Call[ClearReceipt](t.Context(), ClearMessages{RoomIdentity: p.room, Caller: humanCaller, ThroughSeq: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.checkShareMessages("link", p, 4); !errors.Is(err, ErrConflict) {
		t.Fatal("clear did not invalidate an idle reader", err)
	}
	if _, err := m.readLiveShareMessages("link", p, shareMessageQuery{After: new(3), Through: new(4)}); !errors.Is(err, ErrConflict) {
		t.Fatal("clear during catch-up", err)
	}
}

func TestShareMessageChecksOnClosedRoom(t *testing.T) {
	s := historyRoom(1, "讨论")
	s.Version = collaborationRoomVersion
	s.Members[0].Participation = ParticipationLead
	s.InputLog = &roomLogRoot{Version: 1}
	m, store := shareHistoryFixture(t, s)
	p, err := (shareMessageHistory{room: s}).preview("user", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	check := func(share string, want int) {
		t.Helper()
		got, err := m.checkShareMessages(share, p, 1)
		if err != nil || got.Through != want || got.Changed != (want > 1) {
			t.Fatal(got, err)
		}
	}
	// The first live page warms both the count and the source boundary.
	root := conversationShareRoot{InstallationID: "installation", SpaceID: strings.Repeat("a", 32), OwnerUserID: "owner_" + strings.Repeat("b", 32)}
	m.shares = newConversationShareStore(m.store.dir, root, m.catalog.Load)
	grant := conversationShareGrant{ShareID: "first", conversationShareOptions: conversationShareOptions{Mode: "live"}, conversationSharePreview: p.snapshot()}
	access := conversationShareAccess{RoomIdentity: p.room, conversationShareGrant: grant}
	if _, err := m.sharedMessages(access, p.owner, shareMessageQuery{}); err != nil {
		t.Fatal(err)
	}
	// Make segment reads fail while leaving the publication header in
	// place. Idle polling can skip them, but a page or new grant cannot.
	dir := store.roomLogDir()
	if err := os.Rename(dir, dir+".offline"); err != nil {
		t.Fatal(err)
	}
	check("first", 1)
	if src, err := m.currentShareSource(p.room); err != nil || !grant.matches(src) {
		t.Fatal("idle recheck reread segments", err)
	}
	if _, err := m.checkShareMessages("replacement", p, 1); err == nil {
		t.Fatal("new grant reused a previous projection")
	}
	if _, err := m.sharedMessages(access, p.owner, shareMessageQuery{}); err == nil {
		t.Fatal("served unverified history")
	}
	m.runtimes[p.room] = &roomRuntime{status: "opening", busy: true}
	_, err = m.checkShareMessages("first", p, 1)
	delete(m.runtimes, p.room)
	if err == nil {
		t.Fatal("opening reused a closed Room's count")
	}
	if err := os.Rename(dir+".offline", dir); err != nil {
		t.Fatal(err)
	}
	s.LatestSeq, s.Revision = 2, 2
	s.Messages = append(s.Messages, historyRoom(2, "进展").Messages[1])
	if err := store.SaveRoom(s); err != nil {
		t.Fatal(err)
	}
	check("first", 2)
	record := discussionRestart{Version: formatVersion, RoomIdentity: p.room, ID: strings.Repeat("a", 32), Status: "completed"}
	if err := writeTestJSON(filepath.Join(store.dir, "discussion-restart.json"), record); err != nil {
		t.Fatal(err)
	}
	if _, err := m.checkShareMessages("first", p, 2); !errors.Is(err, ErrConflict) {
		t.Fatal("restart without clearing was missed", err)
	}
	if len(m.runtimes) != 0 || len(m.index.Opens) != 0 || len(m.index.OwnedRooms) != 0 {
		t.Fatal("polling opened the Room")
	}
}
