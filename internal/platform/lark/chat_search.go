package lark

import (
	"context"
	"strings"

	"github.com/go-aie/teamx/internal/platform"
	larktypes "github.com/go-aie/teamx/internal/platform/lark/types"
)

type ChatSearchRequest = larktypes.ChatSearchRequest
type ChatSearchWarning = larktypes.ChatSearchWarning

func (c *Client) SearchChats(ctx context.Context, a platform.AccountIdentity, q ChatSearchRequest) (ChatPage, error) {
	if !q.Valid() {
		return ChatPage{}, failure("invalid_request")
	}
	page := ChatPage{Chats: []Chat{}}
	err := c.guarded(ctx, a, func(ctx context.Context) error {
		seen := map[string]bool{}
		add := func(chat Chat) error {
			if !chat.Valid() {
				return failure("invalid_response")
			}
			if !seen[chat.ID] {
				page.Chats = append(page.Chats, chat)
				seen[chat.ID] = true
			}
			return nil
		}
		// A missing optional search permission does not invalidate an otherwise
		// usable connection or hide results from other search sources.
		warn := func(source string, err error) bool {
			code := ErrorCode(err)
			if code == "permission_denied" || code == "query_failed" {
				page.SearchWarnings = append(page.SearchWarnings, ChatSearchWarning{Source: source, Code: code})
				return true
			}
			return false
		}
		if q.Type != "p2p" {
			var raw struct {
				Chats     []Chat `json:"chats"`
				More      *bool  `json:"has_more"`
				PageToken string `json:"page_token"`
			}
			args := []string{"im", "+chat-search", "--query", q.Query, "--disable-search-by-user", "--search-types", "private,public_joined,external", "--chat-modes", "group,topic", "--page-size", "20"}
			if q.PageToken != "" {
				args = append(args, "--page-token", q.PageToken)
			}
			if err := c.apiJSON(ctx, args, &raw); err != nil {
				if !warn("group", err) {
					return err
				}
			} else {
				if raw.More == nil || raw.Chats == nil || len(raw.Chats) > 20 || len(raw.PageToken) > 8192 || strings.ContainsAny(raw.PageToken, "\x00\r\n") || *raw.More && (raw.PageToken == "" || raw.PageToken == q.PageToken) {
					return failure("invalid_response")
				}
				for _, chat := range raw.Chats {
					// Search metadata uses wire group modes DEFAULT/THREAD.
					switch strings.ToLower(chat.Mode) {
					case "default", "group":
						chat.Mode = "group"
					case "thread", "topic":
						chat.Mode = "topic"
					default:
						return failure("invalid_response")
					}
					if err := add(chat); err != nil {
						return err
					}
				}
				page.HasMore, page.PageToken = *raw.More, raw.PageToken
			}
		}
		if q.Type == "group" || q.PageToken != "" {
			return nil
		}
		var users struct {
			Users []struct {
				ID   string `json:"open_id"`
				Name string `json:"localized_name"`
				Chat string `json:"p2p_chat_id"`
			} `json:"users"`
			More *bool `json:"has_more"`
		}
		if err := c.apiJSON(ctx, []string{"contact", "+search-user", "--query", q.Query, "--has-chatted", "--page-size", "20"}, &users); err != nil {
			if !warn("user", err) {
				return err
			}
		} else {
			if users.More == nil || users.Users == nil || len(users.Users) > 20 {
				return failure("invalid_response")
			}
			for _, u := range users.Users {
				if !nativeID(u.ID, "ou_") {
					return failure("invalid_response")
				}
				if u.Chat != "" { // Never create a conversation during search.
					if err := add(Chat{ID: u.Chat, Mode: "p2p", Name: u.Name}); err != nil {
						return err
					}
				}
			}
			if *users.More {
				page.SearchWarnings = append(page.SearchWarnings, ChatSearchWarning{Source: "user", Code: "refine_query"})
			}
		}
		if q.PersonnelOnly {
			return nil
		}
		var bots struct {
			Bots []struct {
				ID   string `json:"open_id"`
				Name string `json:"name"`
				Chat string `json:"chat_id"`
			} `json:"bots"`
			More *bool `json:"has_more"`
		}
		if err := c.apiJSON(ctx, []string{"contact", "+search-bot", "--query", q.Query, "--has-chatted", "--page-size", "20"}, &bots); err != nil {
			if !warn("bot", err) {
				return err
			}
		} else {
			if bots.More == nil || bots.Bots == nil || len(bots.Bots) > 20 {
				return failure("invalid_response")
			}
			for _, b := range bots.Bots {
				if !nativeID(b.ID, "ou_") {
					return failure("invalid_response")
				}
				if b.Chat != "" {
					if err := add(Chat{ID: b.Chat, Mode: "p2p", Name: b.Name}); err != nil {
						return err
					}
				}
			}
			if *bots.More {
				page.SearchWarnings = append(page.SearchWarnings, ChatSearchWarning{Source: "bot", Code: "refine_query"})
			}
		}
		return nil
	})
	if err != nil {
		return ChatPage{}, err
	}
	return page, nil
}
