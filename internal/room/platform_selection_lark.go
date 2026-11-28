package room

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func validLarkSelectionInput(in platformSelectionInput) bool {
	if in.Provider != "" && in.Provider != "lark" || in.Origin != "" {
		return false
	}
	return len(in.Query) <= 256 && !strings.ContainsAny(in.Query, "\x00\r\n") && (in.Kind == "account" && in.PlatformID == "" && in.PlatformVersion == 0 && in.Query == "" || in.Kind == "groups" && tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0)
}
func validLarkSelectionDraft(in platformSelectionInput, d platformSelectionDraft) bool {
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

func validLarkSelectionResult(s platformSelection) bool {
	if s.Project != nil || s.Input.Kind != "groups" && len(s.Chats) != 0 {
		return false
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
	if !s.Account.Valid() || len(s.Chats) != len(s.Draft.ChatIDs) || len(s.Chats) == 0 {
		return false
	}
	for i, c := range s.Chats {
		if !c.Valid() || c.Mode == "p2p" || c.ID != s.Draft.ChatIDs[i] {
			return false
		}
	}
	return true
}
func (m *roomManager) prepareLarkSelectionLocked(ctx context.Context, s *platformSelection, member platformMemberRequest) error {
	if s.Input.Kind == "account" {
		return nil
	}
	a, err := m.checkLarkChatsLocked(ctx, member.chatsRequest(), nil)
	if err == nil {
		s.Account = a.Identity
	}
	return err
}

// Called with mu held; remote reads own the gate only for admission and recheck.
func (m *roomManager) larkSelectionCandidatesLocked(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (any, error) {
	q := member.chatsRequest()
	q.Query, q.PageToken = req.Query, req.PageToken
	m.mu.Unlock()
	page, err := m.listLarkChats(ctx, q)
	m.mu.Lock()
	if err == nil {
		err = m.checkSelectionCurrentLocked(ctx, req, s, member)
	}
	page.Chats = slices.DeleteFunc(page.Chats, func(c lark.Chat) bool { return c.Mode == "p2p" })
	return page, err
}
func (m *roomManager) submitLarkGroupSelection(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (platformSelection, error) {
	if len(s.Draft.ChatIDs) == 0 {
		return s, ErrRequest
	}
	q := member.chatsRequest()
	q.verifyIDs = s.Draft.ChatIDs
	page, err := m.listLarkChats(ctx, q)
	if err != nil {
		return s, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, err := m.selectionAfterReadLocked(ctx, req, s, member)
	if err != nil || current.Status == "completed" {
		return current, err
	}
	current.Chats = page.Chats
	return m.finishSelectionLocked(current, "completed", req.Caller.Author)
}

func larkSelectionResultSummary(s platformSelection) string {
	if s.Input.Kind == "groups" && s.Status == "completed" && len(s.Chats) > 0 {
		return fmt.Sprintf("已选择 %d 个飞书群", len(s.Chats))
	}
	object := map[string]string{"account": "账号", "groups": "群"}[s.Input.Kind]
	return selectionOutcomeSummary(s, "飞书", object)
}
