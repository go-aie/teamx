package room

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func shareHistoryFixture(t *testing.T, s RoomSnapshot) (*roomManager, *Store) {
	t.Helper()
	m := testManager(t, t.TempDir(), nil)
	entry := roomIndexEntry{roomSummary: roomSummary{RoomIdentity: s.RoomIdentity, Name: "架构讨论", Status: "ready", IsDirect: s.IsDirect}}
	if s.IsDirect {
		entry.AgentRoleID = s.Members[0].AgentID
		entry.Selection.Avatar = assistantAvatar{Icon: "flower", Color: "sky"}
	} else {
		entry.AgentNames = map[string]agentDisplayName{"generation-A": {AgentID: "A", AgentName: "架构师"}}
	}
	entry.Selection.Collaboration = s.Version == collaborationRoomVersion
	m.index.Rooms = []roomIndexEntry{entry}
	m.publishAgentNames()
	m.publishRoomsCatalogLocked()
	store, err := OpenStore(m.roomDir(s.RoomID), s.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.SaveRoom(s); err != nil {
		t.Fatal(err)
	}
	return m, store
}

func TestShareMessagePreviewAndPublishedHistory(t *testing.T) {
	for _, kind := range []string{"direct", "room", "collaboration"} {
		t.Run(kind, func(t *testing.T) {
			s := historyRoom(4, "隐藏")
			s.IsDirect = kind == "direct"
			if kind != "room" {
				s.InputLog = &roomLogRoot{Version: 1}
			}
			s.Messages[0].Text = "第一步做什么？"
			internal := &s.Messages[1]
			if kind == "collaboration" {
				s.Version = collaborationRoomVersion
				s.Members[0].Participation = ParticipationLead
				internal.Type = "directed"
				internal.Directed = &RoomDirected{Category: "message", Targets: []string{"generation-A"}}
				s.DirectedReceipts = map[string]roomEventReceipt{directedMessageKey(*internal): {Seq: 2, Digest: directedMessageDigest(*internal)}}
			} else {
				internal.Type = "event"
				internal.Event = &RoomEvent{ID: "op", Kind: "result", OperationID: "op", ResultVersion: 1, ResultRef: "result/op", Actor: internal.Author}
			}
			answer := &s.Messages[2]
			answer.Author, answer.AuthorMembershipID = Author{Kind: "agent", ID: "A"}, "generation-A"
			answer.Text, answer.ReplyTo = "建议先验证阅读路径。", 1
			answer.WorkspaceRootID = "wr1_" + strings.Repeat("a", 64)
			notice := &s.Messages[3]
			notice.Author, notice.AuthorMembershipID = answer.Author, answer.AuthorMembershipID
			notice.ClientMessageID = "followup-generation-A-question"
			s.FollowupNoticeReceipts = map[string]followupNoticeReceipt{notice.ClientMessageID: {
				Author: notice.Author, MembershipID: notice.AuthorMembershipID, Seq: 4, Digest: noticeDigest(notice.Text),
			}}
			// A different author can already have used this same client key.
			s.Messages[0].ClientMessageID = notice.ClientMessageID
			m, store := shareHistoryFixture(t, s)
			read := func() shareMessageHistory {
				h, err := m.readShareMessageHistory(s.RoomIdentity)
				if err != nil {
					t.Fatal(err)
				}
				return h
			}
			h := read()
			now := notice.CreatedAt.Add(time.Minute)
			p, err := h.preview("user", now)
			if err != nil || p.title != "架构讨论" || p.throughSeq != 4 || !p.asOf.Equal(now) {
				t.Fatal(p, err)
			}
			name := "架构师"
			avatar := assistantAvatar{Color: "sage"} // Original color for A.
			if s.IsDirect {
				avatar = assistantAvatar{Icon: "flower", Color: "sky"}
				name = p.title
			}
			want := shareMessagePage{Through: 2, Messages: []shareMessage{
				{Number: 1, Kind: "human", Name: "分享者", Text: s.Messages[0].Text, At: s.Messages[0].CreatedAt},
				{Number: 2, Kind: "agent", Name: name, Avatar: avatar, Text: answer.Text, ReplyTo: 1, At: answer.CreatedAt},
			}}
			check := func(h shareMessageHistory) {
				got, err := h.page(p, shareMessageQuery{})
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatal(got, err)
				}
			}
			check(h)
			subset := p
			for _, bad := range [][]uint64{{0}, {2}, {4}, {5}, {1, 1}, {3, 1}} {
				if !errors.Is(h.selectMessages(&subset, "snapshot", bad), ErrRequest) {
					t.Fatal("accepted invalid selection", bad)
				}
			}
			if !errors.Is(h.selectMessages(&subset, "live", []uint64{3}), ErrRequest) {
				t.Fatal("accepted live subset")
			}
			if err := h.selectMessages(&subset, "snapshot", []uint64{3}); err != nil {
				t.Fatal(err)
			}
			only, e := h.page(subset, shareMessageQuery{})
			if e != nil || only.Through != 1 || len(only.Messages) != 1 || only.Messages[0].Number != 1 || !only.Messages[0].ReplyUnavailable || only.Messages[0].ReplyTo != 0 || only.Messages[0].Text != answer.Text {
				t.Fatal("excluded reply target", only, e)
			}
			s.LatestSeq, s.Revision = 5, 5
			late := RoomMessage{Seq: 5, Author: humanCaller.Author, Text: "稍后发送", ClientMessageID: "late", CreatedAt: now.Add(time.Second)}
			if kind == "room" {
				s.Members = append(s.Members, MemberState{AgentID: "B", MembershipID: "new-member", Runner: s.Members[0].Runner, JoinedAfter: 4, ReadThrough: 4})
				late.Author, late.AuthorMembershipID = Author{Kind: "agent", ID: "B"}, "new-member"
			}
			s.Messages = append(s.Messages, late)
			if err := store.SaveRoom(s); err != nil {
				t.Fatal(err)
			}
			h = read()
			if err := h.confirm(p); err != nil {
				t.Fatal(err)
			}
			check(h)
			batch, err := h.latestBatch(p)
			if s.IsDirect {
				if !errors.Is(err, ErrRequest) {
					t.Fatal("direct conversation allowed live updates", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				next, err := h.page(batch, shareMessageQuery{After: new(2)})
				if err != nil || next.Through != 3 || len(next.Messages) != 1 || next.Messages[0].Text != "稍后发送" {
					t.Fatal(next, err)
				}
				if kind == "room" && next.Messages[0].Name != "成员 2" {
					t.Fatal("new member did not receive a local alias", next)
				}
			}
			if _, err := h.page(p, shareMessageQuery{Around: new(3)}); !errors.Is(err, ErrRequest) {
				t.Fatal("located a message outside the preview", err)
			}
			entry := &m.index.Rooms[0]
			if s.IsDirect {
				entry.Name = "新标题"
			} else {
				entry.AgentNames["generation-A"] = agentDisplayName{AgentID: "A", AgentName: "新名字"}
			}
			m.publishAgentNames()
			m.publishRoomsCatalogLocked()
			h = read()
			if !errors.Is(h.confirm(p), ErrConflict) {
				t.Fatal("changed preview accepted")
			}
			check(h)
			if kind == "room" {
				s.Messages[3].AuthorMembershipID = "other-generation"
				if err := writeTestJSON(filepath.Join(store.dir, "room.json"), s); err != nil {
					t.Fatal(err)
				}
				if _, err := m.readShareMessageHistory(s.RoomIdentity); !errors.Is(err, ErrInvalid) {
					t.Fatal("publication with contradictory membership", err)
				}
			}
			if _, err := os.Stat(filepath.Join(store.dir, "human-read.json")); !os.IsNotExist(err) || len(m.runtimes) != 0 {
				t.Fatal("reading created receipts or runtime", err)
			}
		})
	}
}

func TestShareMessageFieldsAndReferences(t *testing.T) {
	s := historyRoom(7, "隐藏")
	s.ClearedThrough, s.Messages, s.Members[0].ReadThrough = 1, s.Messages[1:], 1
	s.Messages[0].Author.ID = "another-operator"
	source := IntegrationSource{Provider: "gitlab", Instance: "private", Channel: "events", SubscriptionID: strings.Repeat("a", 32), ItemKey: "external"}
	s.Messages[1].Author, s.Messages[1].Source = Author{Kind: "integration", ID: source.Provider}, &source
	s.IntegrationReceipts = map[string]IntegrationReceipt{s.Messages[1].ClientMessageID: {Seq: 3, Source: source}}
	calendar := &s.Messages[2]
	calendar.Author, calendar.AuthorMembershipID = Author{Kind: "agent", ID: "A"}, "generation-A"
	calendar.ClientMessageID = "calendar-generation-A-" + strings.Repeat("a", 32)
	s.FollowupNoticeReceipts = map[string]followupNoticeReceipt{calendar.ClientMessageID: {
		Author: calendar.Author, MembershipID: calendar.AuthorMembershipID, Seq: 4, Digest: noticeDigest(calendar.Text),
	}}
	reply := &s.Messages[3]
	reply.Text, reply.ReplyTo = "😀 @old @user https://example.org", 3
	reply.Mentions = []MessageMention{{Kind: "agent", ID: "A", MembershipID: "retired", Start: 3, End: 7}, {Kind: "human", ID: "user", Start: 8, End: 13}}
	agent := &s.Messages[4]
	agent.Author, agent.AuthorMembershipID = calendar.Author, "retired"
	agent.Text, agent.ReplyTo = "原文", 5
	file := &s.Messages[5]
	file.Text, file.ReplyTo = "", 1
	file.Attachments = []RoomAttachment{
		{Kind: "image", ID: "img_" + strings.Repeat("b", 32), Name: "private.png", MIMEType: "image/png", Size: 1, Width: 1, Height: 1},
		{Kind: "file", ID: "file_" + strings.Repeat("a", 32), Name: "private.pdf", MIMEType: "application/octet-stream", Size: 1},
	}
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
	h := shareMessageHistory{room: s, title: "讨论"}
	p, err := h.preview("user", file.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	page, err := h.page(p, shareMessageQuery{})
	if err != nil {
		t.Fatal(err)
	}
	// Keep a complete visitor response example for the reader. An added
	// field must be reviewed even when none of the visible text changes.
	data, err := json.MarshalIndent(page, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/conversation_share_messages.json")
	if err != nil || string(data)+"\n" != string(want) {
		t.Fatalf("unexpected message page: %v\n%s", err, data)
	}
}

func TestShareMessageSourceChanges(t *testing.T) {
	s := historyRoom(1, "消息")
	m, store := shareHistoryFixture(t, s)
	root := conversationShareRoot{InstallationID: "installation", SpaceID: strings.Repeat("a", 32), OwnerUserID: "owner_" + strings.Repeat("b", 32)}
	m.shares = newConversationShareStore(m.store.dir, root, m.catalog.Load)
	checkPublication := func(wantRestart string, wantClear uint64) {
		t.Helper()
		src, err := m.currentShareSource(s.RoomIdentity)
		if err != nil || src.RestartID != wantRestart || src.ClearedThrough != wantClear || src.LatestSeq != s.LatestSeq {
			t.Fatalf("stale share boundary: %+v, %v", src, err)
		}
	}
	checkPublication("", 0)
	h, err := m.readShareMessageHistory(s.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	p, err := h.preview("user", s.Messages[0].CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(h shareMessageHistory, p shareMessagePreview, want error) {
		t.Helper()
		got, err := h.page(p, shareMessageQuery{})
		if !errors.Is(err, want) || got.Messages != nil || !errors.Is(h.confirm(p), want) {
			t.Fatal(got, err)
		}
	}
	wrong := p
	wrong.room.RoomInstance = "other"
	reject(h, wrong, ErrIdentity)
	if _, err := m.readShareMessageHistory(wrong.room); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	future := p
	future.throughSeq++
	reject(h, future, ErrConflict)
	record := discussionRestart{Version: formatVersion, RoomIdentity: s.RoomIdentity, ID: strings.Repeat("a", 32)}
	restart := func(status string) (shareMessageHistory, error) {
		record.Status = status
		if err := writeTestJSON(filepath.Join(store.dir, "discussion-restart.json"), record); err != nil {
			t.Fatal(err)
		}
		return m.readShareMessageHistory(s.RoomIdentity)
	}
	if _, err := restart("running"); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	h, err = restart("failed")
	if err != nil {
		t.Fatal(err)
	}
	checkPublication(record.ID, 0)
	reject(h, p, ErrConflict)
	p, err = h.preview("user", s.Messages[0].CreatedAt)
	if err != nil || p.restartID != record.ID || h.confirm(p) != nil {
		t.Fatal(p, err)
	}
	s.ClearedThrough, s.Messages, s.Members[0].ReadThrough = 1, []RoomMessage{}, 1
	if err := store.SaveRoom(s); err != nil {
		t.Fatal(err)
	}
	h, err = m.readShareMessageHistory(s.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	reject(h, p, ErrConflict)
	checkPublication(record.ID, 1)
	empty, err := h.preview("user", p.asOf)
	if err != nil {
		t.Fatal(err)
	}
	if page, err := h.page(empty, shareMessageQuery{}); err != nil || page.Through != 0 || page.Messages == nil || len(page.Messages) != 0 || page.HasOlder || page.HasNewer {
		t.Fatal(page, err)
	}
	if _, err := restart("unknown"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	m.index.Rooms[0].Status = "deleting"
	m.publishRoomsCatalogLocked()
	if _, err := m.readShareMessageHistory(s.RoomIdentity); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
}

func TestShareMessageVisiblePagination(t *testing.T) {
	s := historyRoom(208, "讨论")
	for i := 0; i < len(s.Messages); i += 2 {
		s.Messages[i].Author.ID = "unshared"
	}
	s.Messages[207].ReplyTo = 4
	h := shareMessageHistory{room: s, title: "讨论"}
	p, err := h.preview("user", s.Messages[207].CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	check := func(q shareMessageQuery, first, last, through int) shareMessagePage {
		t.Helper()
		got, err := h.page(p, q)
		if err != nil || got.Through != through || got.HasOlder != (first > 1) || got.HasNewer != (last < through) || len(got.Messages) != last-first+1 {
			t.Fatal(q, got.Through, got.HasOlder, got.HasNewer, len(got.Messages), err)
		}
		for i, m := range got.Messages {
			if m.Number != first+i || !m.At.Equal(s.Messages[2*m.Number-1].CreatedAt) {
				t.Fatal(m)
			}
		}
		return got
	}
	latest := check(shareMessageQuery{}, 55, 104, 104)
	if latest.Messages[49].ReplyTo != 2 {
		t.Fatal(latest.Messages[49])
	}
	check(shareMessageQuery{Before: new(55)}, 5, 54, 104)
	check(shareMessageQuery{Around: new(2), Limit: 5}, 1, 5, 104)
	check(shareMessageQuery{Around: new(55), Limit: 5}, 53, 57, 104)
	check(shareMessageQuery{After: new(0), Limit: 100}, 1, 100, 104)
	check(shareMessageQuery{After: new(100), Through: new(102)}, 101, 102, 102)
	check(shareMessageQuery{After: new(104)}, 105, 104, 104)
	for _, q := range []shareMessageQuery{{Limit: 101}, {Limit: -1}, {After: new(0), Before: new(1)}, {Before: new(0)}, {After: new(-1)}, {Around: new(0)}, {After: new(103), Through: new(102)}, {Through: new(105)}} {
		if _, err := h.page(p, q); !errors.Is(err, ErrRequest) {
			t.Fatal(q, err)
		}
	}
}

func TestShareMessageEncodedPageBudget(t *testing.T) {
	h := shareMessageHistory{room: historyRoom(25, strings.Repeat("<", maxTextBytes)), title: "长文"}
	p, err := h.preview("user", h.room.Messages[24].CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []shareMessageQuery{{}, {Around: new(15)}, {After: new(0)}} {
		page, err := h.page(p, q)
		if err != nil || page.Through != 25 || len(page.Messages) == 0 || len(page.Messages) == 25 {
			t.Fatal(len(page.Messages), err)
		}
		data, err := json.Marshal(page)
		if err != nil || len(data) > maxPageBytes {
			t.Fatal(len(data), err)
		}
		first, last := page.Messages[0].Number, page.Messages[len(page.Messages)-1].Number
		if q.Around != nil && (first > 15 || last < 15) || q.After != nil && first != 1 || q.Around == nil && q.After == nil && last != 25 || page.HasOlder != (first > 1) || page.HasNewer != (last < 25) {
			t.Fatal(first, last, page.HasOlder, page.HasNewer)
		}
	}
}

func TestShareWorkspaceLinks(t *testing.T) {
	raw, err := os.ReadFile("testdata/workspace_message_paths.json")
	if err != nil {
		t.Fatal(err)
	}
	var sample map[string]string
	if err := json.Unmarshal(raw, &sample); err != nil {
		t.Fatal(err)
	}
	for href, want := range sample {
		if got := shareWorkspacePath([]byte(href)); got != want {
			t.Error(href, got)
		}
	}
	if got := shareWorkspacePath([]byte("a&copy;b&amp;c&#065;&#38;amp;.md")); got != "a&copy;b&cA&amp;.md" {
		t.Fatal(got)
	}
	body := "[报告](docs/报告.md) [修订][ref]\n\n[ref]: docs/报告.md\n\n> [引用](docs/quoted.md)\n\n![图](docs/image.png) [外链](https://example.org/a)\n\n`[代码](docs/code.md)`\n\n```md\n[代码块](docs/fenced.md)\n```"
	var paths []string
	got, n := shareLinks(body, func(p string, _ int, _ string) { paths = append(paths, p) })
	if n != 2 || !reflect.DeepEqual(paths, []string{"docs/报告.md", "docs/报告.md"}) || strings.Contains(got, "docs/报告") || strings.Contains(got, "docs/quoted") || !strings.Contains(got, "docs/fenced.md") || !strings.Contains(got, "https://example.org/a") {
		t.Fatal(got, paths)
	}
	h := shareMessageHistory{room: historyRoom(5, "")}
	for i := range h.room.Messages {
		m := &h.room.Messages[i]
		m.Text = "[报告](docs/报告.md)"
		m.Author, m.AuthorMembershipID, m.WorkspaceRootID = Author{Kind: "agent", ID: "A"}, "one", "root"
	}
	h.room.Messages[2].AuthorMembershipID = "another"
	h.room.Messages[3].WorkspaceRootID = "changed"
	h.room.Messages[4].Author = humanCaller.Author
	p, err := h.preview("user", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	files, err := h.fileCandidates(t.Context(), p, "preview")
	if err != nil || len(files) != 3 || len(files[0].Refs) != 2 {
		t.Fatal(files, err)
	}
	subset := p
	if err := h.selectMessages(&subset, "snapshot", []uint64{3, 5}); err != nil {
		t.Fatal(err)
	}
	only, err := h.fileCandidates(t.Context(), subset, "preview")
	if err != nil || len(only) != 1 || !reflect.DeepEqual(only[0].Refs, []shareFileRef{{3, 1, 1}}) {
		t.Fatal("file reference outside selection", only, err)
	}
	h.room.Messages[0].Text = strings.Repeat("[a](a.md) ", maxShareLinks+1)
	if files, err = h.fileCandidates(t.Context(), p, "preview"); !errors.Is(err, errShareScanLimit) || len(files) > 0 {
		t.Fatal("partial scan", err)
	}
}
