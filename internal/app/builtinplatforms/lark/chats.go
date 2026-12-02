package lark

import (
	"context"
	"slices"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform/lark"
	larktypes "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// QueryChats shares the selected client queues; it owns no core admission or writer.
func (r *ConnectionRuntime) QueryChats(ctx context.Context, a registry.Account, q larktypes.ChatQuery) (larktypes.ChatPage, error) {
	page, err := r.queryChats(ctx, a, q)
	return page, readDiagnostic(err)
}

func (r *ConnectionRuntime) queryChats(ctx context.Context, a registry.Account, q larktypes.ChatQuery) (larktypes.ChatPage, error) {
	if !q.Valid() {
		return larktypes.ChatPage{}, registry.ErrRequest
	}
	if !validMemberAccount(a) {
		return larktypes.ChatPage{}, registry.ErrConflict
	}
	client, err := r.clients.New(*a.CLIProfile)
	if err != nil {
		return larktypes.ChatPage{}, err
	}
	personnel := q.Audience == "member" && q.Type == "p2p"
	search := lark.ChatSearchRequest{Query: q.Query, Type: q.Type, PageToken: q.PageToken, PersonnelOnly: personnel}
	var page lark.ChatPage
	if q.ChatID != "" {
		var chat lark.Chat
		chat, err = client.Chat(ctx, a.Identity, q.ChatID)
		if err == nil {
			page.Chats = []lark.Chat{chat}
		}
	} else if len(q.VerifyIDs) > 0 {
		page.Chats = []lark.Chat{}
		for _, id := range q.VerifyIDs {
			var chat lark.Chat
			if personnel {
				chat, err = client.NotificationChat(ctx, a.Identity, id)
			} else {
				chat, err = client.Chat(ctx, a.Identity, id)
			}
			if err != nil {
				break
			}
			if personnel && !larktypes.ValidMemberPrivateChat(chat, a.Identity, id) {
				err = &platformtools.Diagnostic{Field: "private.chat_ids", Message: "not a verified personnel conversation", Hint: "Use an existing personnel p2p chat_id from this account; groups, bots, self chats and user open_id values are not supported.", Conflict: true}
				break
			}
			if !personnel && chat.Mode != "group" && chat.Mode != "topic" {
				err = registry.ErrRequest
				break
			}
			page.Chats = append(page.Chats, chat)
		}
	} else if q.Query != "" {
		page, err = client.SearchChats(ctx, a.Identity, search)
	} else {
		pageSize := 100
		if personnel {
			// Personnel candidates need independent native relationship reads.
			// Bound that work per directory page like the name-search page.
			pageSize = 20
		}
		page, err = client.Chats(ctx, a.Identity, lark.ChatsRequest{PageSize: pageSize, PageToken: q.PageToken})
	}
	if err == nil && q.Audience == "member" && len(q.VerifyIDs) == 0 {
		if !personnel {
			page.Chats = slices.DeleteFunc(page.Chats, func(c lark.Chat) bool { return c.Mode == "p2p" })
		} else {
			candidates := page.Chats
			page.Chats = []lark.Chat{}
			for _, candidate := range candidates {
				if candidate.Mode != "p2p" {
					continue
				}
				chat, readErr := client.NotificationChat(ctx, a.Identity, candidate.ID)
				if readErr != nil {
					code := lark.ErrorCode(readErr)
					if code != "conversation_unverified" && code != "permission_denied" && code != "query_failed" {
						err = readErr
						break
					}
					warning := lark.ChatSearchWarning{Source: "user", Code: code}
					if !slices.Contains(page.SearchWarnings, warning) {
						page.SearchWarnings = append(page.SearchWarnings, warning)
					}
					continue
				}
				if larktypes.ValidMemberPrivateChat(chat, a.Identity, candidate.ID) {
					// Search may carry the person's localized name rather than a
					// blank P2P metadata title. IDs and relationship come from re-read.
					if candidate.Name != "" {
						chat.Name = candidate.Name
					}
					page.Chats = append(page.Chats, chat)
				}
			}
		}
	}

	return page, err
}
