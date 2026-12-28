package lark

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func TestMemberReadArguments(t *testing.T) {
	window := []string{"messages", "--group", "发布群", "--start", "2026-12-25T17:29:00+08:00", "--end", "2026-12-25T09:30:00Z"}
	q, err := parseMemberMessages(window)
	if err != nil || q.Group != "发布群" || q.End-q.Start != 60 || q.Limit != 25 {
		t.Fatal(q, err)
	}
	for _, extra := range [][]string{{"--chat-id", "oc_extra"}, {"--group", "另一个群"}, {"--limit", "51"}, {"--page-token", "native"}, {"--cursor", "next"}, {"--profile", "other"}, {"--as", "bot"}, {"--limit"}} {
		if _, err := parseMemberMessages(append(window, extra...)); err == nil {
			t.Fatal("accepted", extra)
		}
	}
	for _, args := range [][]string{
		{"actions", "execute"}, {"docs", "fetch"}, {"message", "read", "--id", "om_any"},
		{"messages"}, {"messages", "--cursor", "next", "--limit", "1"}, window[:5],
		{"messages", "--chat-id", "oc_group", "--start", "2026-01-01", "--end", "2026-01-02"},
		{"messages", "--chat-id", "oc_group", "--start", window[6], "--end", window[4]},
	} {
		if _, err := parseMemberMessages(args); err == nil {
			t.Fatal("accepted", args)
		}
	}
}

type groupFixture struct {
	search lark.ChatPage
	chat   lark.Chat
	calls  int
}

func (f *groupFixture) SearchChats(_ context.Context, _ platform.AccountIdentity, q lark.ChatSearchRequest) (lark.ChatPage, error) {
	if q.Type != "group" || q.Query != "发布群" {
		return lark.ChatPage{}, &lark.Error{Code: "unexpected_query"}
	}
	return f.search, nil
}
func (f *groupFixture) Chat(_ context.Context, _ platform.AccountIdentity, id string) (lark.Chat, error) {
	if id != f.chat.ID {
		return lark.Chat{}, &lark.Error{Code: "unexpected_chat"}
	}
	return f.chat, nil
}
func (f *groupFixture) Messages(_ context.Context, _ platform.AccountIdentity, q lark.MessagesRequest) (lark.MessagePage, error) {
	f.calls++
	if q.ChatID != "oc_group" || q.Start != 10 || q.End != 11 {
		return lark.MessagePage{}, &lark.Error{Code: "unexpected_window"}
	}
	msg := lark.Message{ID: "om_source", ChatID: q.ChatID, Type: "text", Created: "10000"}
	msg.Body.Content = `{"text":"最终安排"}`
	end := msg
	end.ID, end.Created = "om_outside", "11000"
	return lark.MessagePage{Items: []lark.Message{msg, end}}, nil
}

func TestMemberReadRequiresVerifiedGroup(t *testing.T) {
	r := NewConnectionRuntime(nil)
	chat := lark.Chat{ID: "oc_group", Name: "发布群", Mode: "group"}
	duplicate := lark.Chat{ID: "oc_other", Name: chat.Name, Mode: "group"}
	q := memberQuery{Group: chat.Name, Start: 10, End: 11, Limit: 25}
	for _, bad := range []groupFixture{
		{search: lark.ChatPage{Chats: []lark.Chat{chat, duplicate}}, chat: chat},
		{search: lark.ChatPage{Chats: []lark.Chat{chat}, HasMore: true}, chat: chat},
		{search: lark.ChatPage{Chats: []lark.Chat{chat}}, chat: lark.Chat{ID: chat.ID, Mode: "group", Name: "改名"}},
		{search: lark.ChatPage{Chats: []lark.Chat{chat}}, chat: lark.Chat{ID: chat.ID, Mode: "p2p", Name: chat.Name}},
	} {
		if b, err := r.groupMessages(t.Context(), &bad, platform.AccessContext{}, q); err == nil || b != nil || bad.calls != 0 {
			t.Fatal("read without unique group evidence")
		}
	}
	f := groupFixture{search: lark.ChatPage{Chats: []lark.Chat{{ID: "oc_other", Name: "发布群2"}, chat}}, chat: chat}
	b, err := r.groupMessages(t.Context(), &f, platform.AccessContext{}, q)
	var page memberPage
	if err != nil || json.Unmarshal(b, &page) != nil || !page.Complete || len(page.Messages) != 1 || page.Messages[0].ID != "om_source" || page.Messages[0].Text != "最终安排" {
		t.Fatal(string(b), err)
	}
}
