package lark

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func selection() *platforms.Selection {
	return &platforms.Selection{ValidInput: validSelectionInput, ValidDraft: validSelectionDraft, ValidResult: validSelectionResult,
		Summary: selectionSummary, Timeout: 30 * time.Second, MemberContext: true,
		Bind: platforms.BindSelectionQuery}
}
func validText(s string) bool { return strings.TrimSpace(s) != "" && utf8.ValidString(s) }
func validSelectionInput(in platforms.SelectionInput) bool {
	if in.Provider != "" && in.Provider != "lark" || in.Origin != "" {
		return false
	}
	return len(in.Query) <= 256 && !strings.ContainsAny(in.Query, "\x00\r\n") && (in.Kind == "account" && in.PlatformID == "" && in.PlatformVersion == 0 && in.Query == "" || in.Kind == "groups" && tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0)
}
func validSelectionDraft(in platforms.SelectionInput, d platforms.SelectionDraft) bool {
	if d.Repository != nil || d.Workspace != nil || d.ProjectID != 0 || d.ProjectPath != "" || d.EventsFilter != nil {
		return false
	}
	if in.Kind == "account" {
		if d.Name != "" {
			name, _, err := registry.Normalize(d.Name, lark.Origin("feishu"))
			if err != nil || name != d.Name {
				return false
			}
		}
		return len(d.ChatIDs) == 0 && d.GroupMessageMode == "" && len(d.Name) <= 128 && (d.Name == "" || validText(d.Name)) && (d.PlatformID == "" && d.PlatformVersion == 0 || tool.OpaqueID(d.PlatformID) && d.PlatformVersion > 0)
	}
	if in.Kind != "groups" || d.PlatformID != "" || d.PlatformVersion != 0 || d.Name != "" || len(d.ChatIDs) > 32 || d.GroupMessageMode != "" && d.GroupMessageMode != "all" && d.GroupMessageMode != "mentions" {
		return false
	}
	seen := map[string]bool{}
	for _, id := range d.ChatIDs {
		if !(lark.Chat{ID: id, Mode: "group"}).Valid() || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
func validSelectionResult(s platforms.SelectionEvidence) bool {
	if s.Project != nil || s.Input.Kind != "groups" && len(s.Chats) != 0 {
		return false
	}
	chats := make([]lark.Chat, len(s.Chats))
	for i, raw := range s.Chats {
		if !platforms.DecodeSelectionValue(raw, &chats[i]) {
			return false
		}
	}
	if s.Status != "completed" {
		return true
	}
	if s.Account.Valid() && s.Account.Provider != "lark" {
		return false
	}
	if s.Input.Kind == "account" {
		return (s.Draft.PlatformID == "" || s.Account.Valid()) && validText(s.Draft.Name)
	}
	if !s.Account.Valid() || len(chats) != len(s.Draft.ChatIDs) || len(chats) == 0 {
		return false
	}
	for i, c := range chats {
		if !c.Valid() || c.Mode == "p2p" || c.ID != s.Draft.ChatIDs[i] {
			return false
		}
	}
	return true
}
func selectionSummary(s platforms.SelectionEvidence) string {
	if s.Input.Kind == "groups" && s.Status == "completed" && len(s.Chats) > 0 {
		return fmt.Sprintf("已选择 %d 个飞书群", len(s.Chats))
	}
	return platforms.SelectionOutcome(s, "飞书", map[string]string{"account": "账号", "groups": "群"}[s.Input.Kind])
}

func (r *ConnectionRuntime) SelectionQuery(ctx context.Context, a platforms.SelectionAccess, q platforms.SelectionQuery) (platforms.SelectionQueryResult, error) {
	var result platforms.SelectionQueryResult
	if !validMemberAccount(a.Account) {
		return result, registry.ErrConflict
	}
	client, err := r.clients.New(*a.Account.CLIProfile)
	if err != nil {
		return result, err
	}
	var page lark.ChatPage
	if q.Submit {
		if len(q.Draft.ChatIDs) == 0 {
			return result, registry.ErrRequest
		}
		page.Chats = []lark.Chat{}
		for _, id := range q.Draft.ChatIDs {
			chat, e := client.Chat(ctx, a.Account.Identity, id)
			if e != nil {
				return result, e
			}
			if chat.Mode != "group" && chat.Mode != "topic" {
				return result, registry.ErrRequest
			}
			page.Chats = append(page.Chats, chat)
		}
	} else {
		if len(q.PageToken) > 8192 || strings.ContainsAny(q.PageToken, "\x00\r\n") {
			return result, registry.ErrRequest
		}
		if q.Query != "" {
			search := lark.ChatSearchRequest{Query: q.Query, Type: "group", PageToken: q.PageToken}
			if !search.Valid() {
				return result, registry.ErrRequest
			}
			page, err = client.SearchChats(ctx, a.Account.Identity, search)
		} else {
			page, err = client.Chats(ctx, a.Account.Identity, lark.ChatsRequest{PageSize: 100, PageToken: q.PageToken})
		}
		page.Chats = slices.DeleteFunc(page.Chats, func(c lark.Chat) bool { return c.Mode == "p2p" })
	}
	if err != nil {
		return result, err
	}
	result.Candidates = page
	if q.Submit {
		result.Chats = make([]json.RawMessage, len(page.Chats))
		for i, c := range page.Chats {
			result.Chats[i] = *platforms.SelectionValue(c)
		}
	}
	return result, nil
}

func validMemberAccount(a registry.Account) bool {
	return a.CLIProfile != nil && lark.ValidAccount(a.Identity, *a.CLIProfile)
}
