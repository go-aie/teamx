package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/inputstream"
)

func groupFixture(t *testing.T, run func(MemberIdentity, context.Context) error) (*roomManager, roomSummary, *service, []assistantChoice, roomSummary) {
	t.Helper()
	m := directTestManager(t, t.TempDir(), testTeamDefinition(t).Runtime)
	m.config.access = workerTestAccess(t.TempDir(), link.Scope{Account: humanCaller.ID, Space: "space"})
	m.config.access.executions = map[[32]byte]executionBinding{}
	m.config.unifiedInputs = true
	m.factory = controlledActivationFactory(run, nil)
	createDirectConversation(t, m, directSelection("first"))
	dm := createDirectConversation(t, m, directSelection("second"))
	items := assistantChoices(t, m)
	group := chooseAssistants(t, m, "group", 200, *items[0].Source)
	s := openRoomOK(t, m, group, "open")
	return m, group, s, items, dm
}

func changeGroupForTest(t *testing.T, m *roomManager, q groupChangeRequest, code int) {
	t.Helper()
	w := managerHTTP(m, "/v1/rooms/members", q)
	if w.Code != code {
		t.Fatalf("change: got %d, want %d: %s", w.Code, code, w.Body.String())
	}
}

func pauseGroupMember(t *testing.T, s *service, v MemberState) {
	t.Helper()
	if _, err := s.control(t.Context(), apiRequest{AgentID: v.AgentID, MembershipID: v.MembershipID}, "pause"); err != nil {
		t.Fatal(err)
	}
}

func TestGroupMemberHistoryAndRejoin(t *testing.T) {
	parallelFixtureTest(t)
	m, group, s, items, dm := groupFixture(t, nil)
	_, state := readManagedRoom(t, m, group)
	first := state.Members[0]
	pauseGroupMember(t, s, first)
	fileID := "file_" + strings.Repeat("a", 32)
	if _, err := s.store.uploadAttachment(t.Context(), humanCaller.ID, fileID, "old.txt", strings.NewReader("private")); err != nil {
		t.Fatal(err)
	}
	post := func(caller Caller, text string, reply uint64, attachments ...RoomAttachmentInput) error {
		_, err := s.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: group.RoomIdentity, Caller: caller, Text: text, ClientMessageID: text, ReplyTo: reply, Attachments: attachments})
		return err
	}
	if err := post(humanCaller, "before", 0, RoomAttachmentInput{ID: fileID}); err != nil {
		t.Fatal(err)
	}
	q := groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: 1, Invite: items[1].Source}
	bad := q
	bad.Invite = items[0].Source
	changeGroupForTest(t, m, bad, 409)
	bad = q
	stale := *q.Invite
	stale.Revision = referenceDigest("", "stale")
	bad.Invite = &stale
	changeGroupForTest(t, m, bad, 409)
	bad = q
	bad.RoomInstance = "wrong"
	changeGroupForTest(t, m, bad, 403)
	changeGroupForTest(t, m, q, 200)
	changeGroupForTest(t, m, q, 409)
	saved, state := readManagedRoom(t, m, group)
	old := state.Members[1]
	pauseGroupMember(t, s, old)
	id := groupMemberID(group.RoomIdentity, old)
	caller := agentCallerIdentity(id)
	if old.JoinedAfter != 1 || old.ReadThrough != 1 || old.MembershipID == q.Invite.MembershipID || s.target(old.MembershipID).IsZero() {
		t.Fatal(old)
	}
	if _, release, err := s.store.pinAttachment(caller, fileID, 1); err == nil {
		release()
		t.Fatal("old attachment readable")
	}
	if _, release, err := s.store.pinAttachment(agentCallerIdentity(groupMemberID(group.RoomIdentity, first)), fileID, 1); err != nil {
		t.Fatal(err)
	} else {
		release()
	}
	if err := post(caller, "invalid", 1); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	if err := post(humanCaller, "new", 1); err != nil {
		t.Fatal(err)
	}
	read := func(mode ReadMode) (ReadPage, error) {
		return s.room.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: group.RoomIdentity, Caller: caller, Mode: mode})
	}
	page, err := read(ReadUnread)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].ReplyTo != 0 || page.Messages[0].Seq != 2 {
		t.Fatal(page, err)
	}
	if _, err := s.room.Call[ReadConfirmation](t.Context(), ConfirmRead{id, page.ReadReceipt}); err != nil {
		t.Fatal(err)
	}
	if page, err := read(ReadAll); err != nil || len(page.Messages) != 1 || page.Messages[0].Seq != 2 || page.UnreadCount != 0 {
		t.Fatal(page, err)
	}
	inputs, err := s.inputStorage(id)
	if err != nil {
		t.Fatal(err)
	}
	session := &inputSession{storage: inputs, service: s, roomHistoryOnly: true}
	streams, err := session.captureHistory(t.Context(), roomStreamRef(id))
	if err != nil || len(streams) != 1 || len(streams[0].locations) != 1 || streams[0].locations[0].Seq != 2 {
		t.Fatal(streams, err)
	}
	full, err := s.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.historyEntry(streams[0], inputstream.Location{Seq: 1}, full); !errors.Is(err, errHistoryAccess) {
		t.Fatal(err)
	}
	if _, err := full.humanMessageFor(caller, 1); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	if err := post(caller, "mine", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.configureSharedMembers(t.Context(), 0, []MemberIdentity{id}); err != nil {
		t.Fatal(err)
	}
	remove := groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: 2, Remove: &deletionMember{old.AgentID, old.MembershipID}}
	changeGroupForTest(t, m, remove, 200)
	if _, err := read(ReadAll); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	if _, err := session.captureHistory(t.Context(), roomStreamRef(id)); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	if err := post(humanCaller, "during absence", 0); err != nil {
		t.Fatal(err)
	}
	q.RosterVersion = 3
	changeGroupForTest(t, m, q, 200)
	if err := post(caller, "late", 2); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	current, state := readManagedRoom(t, m, group)
	fresh := state.Members[1]
	if fresh.JoinedAfter != 4 || fresh.ReadThrough != 4 || fresh.MembershipID == old.MembershipID || fresh.AgentID == old.AgentID || current.Members[1].Workspace == saved.Members[1].Workspace || state.Members[0] != first {
		t.Fatal(state.Members)
	}
	if _, err := os.Stat(filepath.Join(s.store.dir, current.Members[1].Workspace)); err != nil {
		t.Fatal(err)
	}
	view := s.store.sharedHandle.Load().view.Load()
	if _, err := view.grant(inputMember(id)); err == nil {
		t.Fatal("removed member retained a shared grant")
	}
	if _, err := view.grant(inputMember(groupMemberID(group.RoomIdentity, fresh))); err == nil {
		t.Fatal("new member inherited a shared grant")
	}
	remove.RosterVersion = 4
	changeGroupForTest(t, m, remove, 403)
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := directTestManager(t, m.store.dir, m.defaultRuntime)
	restored.factory = controlledActivationFactory(nil, nil)
	restored.config.access = m.config.access
	restored.config.unifiedInputs = true
	if chooseAssistants(t, restored, "group", 200, *items[0].Source).RoomIdentity != group.RoomIdentity {
		t.Fatal("creation receipt changed")
	}
	s = openRoomOK(t, restored, group, "reopen")
	caller = agentCallerIdentity(groupMemberID(group.RoomIdentity, fresh))
	if page, err := read(ReadAll); err != nil || len(page.Messages) != 0 {
		t.Fatal(page, err)
	}
	caller = humanCaller
	page, err = read(ReadAll)
	if err != nil || len(page.Messages) != 4 || page.Messages[2].AuthorMembershipID != old.MembershipID || page.Messages[1].ReplyTo != 1 || s.agentName(old.AgentID, old.MembershipID) != items[1].Name {
		t.Fatal(page, err)
	}
	direct := openRoomOK(t, restored, dm, "open-source")
	if direct.target(items[1].Source.MembershipID).IsZero() {
		t.Fatal("source lost")
	}
	_, directState := readManagedRoom(t, restored, dm)
	pauseGroupMember(t, direct, directState.Members[0])
	managedPost(t, restored, direct, "private")
	if page, err := read(ReadAll); err != nil || len(page.Messages) != 4 {
		t.Fatal("unexpected change in group", page, err)
	}
	q.ServiceInfo = direct.info
	changeGroupForTest(t, restored, q, 403)
}

func TestGroupMemberRemoveDuringTurn(t *testing.T) {
	parallelFixtureTest(t)
	started := make(chan MemberIdentity, 2)
	stopped := make(chan struct{})
	m, g, s, items, _ := groupFixture(t, func(id MemberIdentity, ctx context.Context) error {
		started <- id
		if id.AgentID == "assistant-1" {
			return nil
		}
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	})
	_, state := readManagedRoom(t, m, g)
	first := state.Members[0]
	pauseGroupMember(t, s, first)
	q := groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: 1, Invite: items[1].Source}
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- managerHTTP(m, "/v1/rooms/members", q).Code }()
	}
	a, b := <-codes, <-codes
	if (a == 200) == (b == 200) {
		t.Fatal(a, b)
	}
	managedPost(t, m, s, "start")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var id MemberIdentity
	select {
	case id = <-started:
	case <-ctx.Done():
		list, err := s.members(t.Context())
		t.Fatal("invited member did not run", list, err)
	}
	changeGroupForTest(t, m, groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: 2, Remove: &deletionMember{id.AgentID, id.MembershipID}}, 200)
	select {
	case <-stopped:
	default:
		t.Fatal("turn still running")
	}
	if !s.target(id.MembershipID).IsZero() {
		t.Fatal("stale target")
	}
	if _, err := s.control(ctx, apiRequest{AgentID: first.AgentID, MembershipID: first.MembershipID}, "run"); err != nil {
		t.Fatal(err)
	}
	select {
	case other := <-started:
		if other.MembershipID != first.MembershipID {
			t.Fatal(other)
		}
	case <-ctx.Done():
		t.Fatal("remaining member starved")
	}
}

func TestGroupMemberCommitRecovery(t *testing.T) {
	parallelFixtureTest(t)
	for _, stage := range []string{"before publication", "after publication", "after configuration"} {
		t.Run(stage, func(t *testing.T) {
			m, g, s, items, _ := groupFixture(t, nil)
			_, state := readManagedRoom(t, m, g)
			pauseGroupMember(t, s, state.Members[0])
			managedPost(t, m, s, "before")
			fault := errors.New("interrupted roster change")
			switch stage {
			case "before publication":
				create := s.store.ops.createTemp
				s.store.ops.createTemp = func(dir, pattern string) (snapshotFile, error) {
					if dir == s.store.dir {
						return nil, fault
					}
					return create(dir, pattern)
				}
			case "after publication":
				create := m.store.ops.createTemp
				m.store.ops.createTemp = func(dir, pattern string) (snapshotFile, error) {
					if dir == s.store.dir {
						return nil, fault
					}
					return create(dir, pattern)
				}
			case "after configuration":
				replace := m.store.ops.rename
				m.store.ops.rename = func(from, to string) error {
					if err := replace(from, to); err != nil {
						return err
					}
					if filepath.Base(to) == "room-config.json" {
						return fault
					}
					return nil
				}
			}
			q := groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: 1, Invite: items[1].Source}
			changeGroupForTest(t, m, q, 500)
			s.store.ops = defaultSnapshotOps()
			m.mu.Lock()
			entry, err := m.workspaceRoom(g.RoomIdentity)
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			pending := entry.GroupChange
			if stage == "before publication" {
				if pending != nil {
					t.Fatal("rejected change retained")
				}
				managedPost(t, m, s, "still available")
			} else if pending == nil {
				t.Fatal("lost recovery identity")
			}
			if err := m.close(); err != nil && !errors.Is(err, ErrCommitUnknown) {
				t.Fatal(err)
			}
			restored := directTestManager(t, m.store.dir, nil)
			restored.config.access, restored.config.unifiedInputs = m.config.access, true
			restored.factory = controlledActivationFactory(nil, nil)
			reopened := openRoomOK(t, restored, g, "recover")
			c, v := readManagedRoom(t, restored, g)
			restored.mu.Lock()
			entry, err = restored.workspaceRoom(g.RoomIdentity)
			restored.mu.Unlock()
			if err != nil || v.Members[0] != state.Members[0] || entry.GroupChange != nil {
				t.Fatal(v.Members)
			}
			if stage == "before publication" {
				if len(v.Members) != 1 || v.LatestSeq != 2 {
					t.Fatal(v)
				}
				return
			}
			added := pending.After.Members[1]
			if len(v.Members) != 2 || c.Members[1].MembershipID != added.MembershipID || v.Members[1].JoinedAfter != 1 || reopened.target(added.MembershipID).IsZero() {
				t.Fatal("wrong recovered member", v.Members)
			}
			if _, err := os.Stat(filepath.Join(reopened.store.dir, added.Workspace)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestGroupMemberRemovalRecovery(t *testing.T) {
	parallelFixtureTest(t)
	m, g, s, items, _ := groupFixture(t, nil)
	q := groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: 1, Invite: items[1].Source}
	changeGroupForTest(t, m, q, 200)
	_, state := readManagedRoom(t, m, g)
	old := state.Members[1]
	id := groupMemberID(g.RoomIdentity, old)
	if _, err := s.configureSharedMembers(t.Context(), 0, []MemberIdentity{id}); err != nil {
		t.Fatal(err)
	}
	// Lose the publication acknowledgement before the manager can revoke
	// the shared grant or clear the old execution record.
	replace := s.store.ops.rename
	s.store.ops.rename = func(from, to string) error {
		if err := replace(from, to); err != nil {
			return err
		}
		if filepath.Base(to) == "room.json" {
			return errors.New("lost Room acknowledgement")
		}
		return nil
	}
	changeGroupForTest(t, m, groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: 2, Remove: &deletionMember{old.AgentID, old.MembershipID}}, 500)
	if err := m.close(); err != nil && !errors.Is(err, ErrCommitUnknown) {
		t.Fatal(err)
	}
	restored := directTestManager(t, m.store.dir, m.defaultRuntime)
	restored.config.access, restored.config.unifiedInputs = m.config.access, true
	restored.factory = controlledActivationFactory(nil, nil)
	s = openRoomOK(t, restored, g, "recover")
	if !s.target(old.MembershipID).IsZero() {
		t.Fatal("restored retired member")
	}
	q.ServiceInfo, q.RosterVersion = s.info, 3
	changeGroupForTest(t, restored, q, 409)
	changeGroupForTest(t, restored, groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: 3, Reconcile: true}, 200)
	if _, err := s.store.sharedHandle.Load().view.Load().grant(inputMember(id)); err == nil {
		t.Fatal("old shared grant still active")
	}
	changeGroupForTest(t, restored, q, 200)
}
