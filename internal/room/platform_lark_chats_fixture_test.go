package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	lark "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/registry"
)

type larkChatsRequest struct {
	member       *toolsRequest // Internal admission only; human HTTP cannot populate it.
	verifyIDs    []string      // Exact selected IDs, re-read through the same guarded client.
	ServiceEpoch string        `json:"service_epoch"`
	RoomIdentity
	Caller          Caller `json:"caller"`
	PlatformID      string `json:"platform_id"`
	PlatformVersion uint64 `json:"platform_version"`
	PageToken       string `json:"page_token,omitempty"`
	Query           string `json:"query,omitempty"`
	Type            string `json:"type,omitempty"`
	ChatID          string `json:"chat_id,omitempty"` // Exact metadata lookup, independent of directory pages.
}

func (r larkChatsRequest) query() platforms.AccountQueryRequest {
	return platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: r.RoomIdentity, ServiceEpoch: r.ServiceEpoch}, Caller: r.Caller}, PlatformID: r.PlatformID, PlatformVersion: r.PlatformVersion}
}
func (req platformMemberRequest) chatsRequest() larkChatsRequest {
	typ := req.Type
	if typ == "" {
		typ = "group"
	}
	return larkChatsRequest{member: &toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, ServiceEpoch: req.ServiceEpoch, RoomIdentity: req.RoomIdentity, Caller: req.Caller, PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion, Query: req.Query, PageToken: req.PageToken, Type: typ}
}
func (m *roomManager) checkLarkChatsLocked(ctx context.Context, r larkChatsRequest, a *registry.Account) (registry.Account, error) {
	return m.checkAccountQueryLocked(ctx, r.query(), "lark", r.member != nil, a)
}
func (m *roomManager) listLarkChats(ctx context.Context, r larkChatsRequest) (lark.ChatPage, error) {
	var page lark.ChatPage
	if len(r.verifyIDs) > 0 {
		run := m.connectionProviders["lark"].Directory
		var items []json.RawMessage
		_, err := m.readDirectoryAccount(ctx, "lark", r.query(), r.member != nil, func(ctx context.Context, a registry.Account) error {
			var e error
			items, e = run.Verify(ctx, a, platforms.DirectoryVerification{Type: r.Type, IDs: r.verifyIDs})
			return e
		})
		for _, raw := range items {
			var c lark.Chat
			_ = json.Unmarshal(raw, &c)
			page.Chats = append(page.Chats, c)
		}
		return page, err
	}
	value, _, err := m.queryDirectory(ctx, "lark", r.query(), platforms.DirectoryQuery{Type: r.Type, Query: r.Query, PageToken: r.PageToken, ObjectID: r.ChatID}, r.member != nil)
	if err == nil {
		err = json.Unmarshal(value.Response, &page)
	}
	return page, err
}
