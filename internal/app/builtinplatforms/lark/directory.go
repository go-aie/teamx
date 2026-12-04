package lark

import (
	"context"
	"encoding/json"
	"flag"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	types "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func directory() *platforms.Directory {
	return &platforms.Directory{Path: "/v1/platform/lark/chats", Command: directoryCommand(), ValidAccount: validMemberAccount,
		Decode: func(raw json.RawMessage) (platforms.AccountQueryRequest, platforms.DirectoryQuery, error) {
			var in struct {
				platforms.QueryIdentity
				PlatformID      string `json:"platform_id"`
				PlatformVersion uint64 `json:"platform_version"`
				Query           string `json:"query,omitempty"`
				PageToken       string `json:"page_token,omitempty"`
				Type            string `json:"type,omitempty"`
				ChatID          string `json:"chat_id,omitempty"`
			}
			if !platforms.DecodeSelectionValue(raw, &in) {
				return platforms.AccountQueryRequest{}, platforms.DirectoryQuery{}, registry.ErrRequest
			}
			return platforms.AccountQueryRequest{QueryIdentity: in.QueryIdentity, PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion}, platforms.DirectoryQuery{Query: in.Query, PageToken: in.PageToken, Type: in.Type, ObjectID: in.ChatID}, nil
		},
		Valid: func(q platforms.DirectoryQuery, member bool) bool { return nativeDirectoryQuery(q, member).Valid() },
		Bind: func(runtime platforms.ConnectionRuntime) platforms.DirectoryRuntime {
			reader, ok := runtime.Native.(interface {
				QueryChats(context.Context, registry.Account, types.ChatQuery) (types.ChatPage, error)
			})
			if !ok {
				return platforms.DirectoryRuntime{}
			}
			return platforms.DirectoryRuntime{
				Query: func(ctx context.Context, a registry.Account, q platforms.DirectoryQuery, member bool) (platforms.DirectoryPage, error) {
					page, err := reader.QueryChats(ctx, a, nativeDirectoryQuery(q, member))
					if err != nil {
						return platforms.DirectoryPage{}, err
					}
					raw, _ := json.Marshal(page)
					items := []json.RawMessage{}
					for _, c := range page.Chats {
						b, _ := json.Marshal(c)
						items = append(items, b)
					}
					return platforms.DirectoryPage{Items: items, Response: raw}, nil
				},
				Verify: func(ctx context.Context, a registry.Account, q platforms.DirectoryVerification) ([]json.RawMessage, error) {
					page, err := reader.QueryChats(ctx, a, types.ChatQuery{Audience: "member", Type: q.Type, VerifyIDs: q.IDs})
					if err != nil {
						return nil, err
					}
					items := []json.RawMessage{}
					for _, c := range page.Chats {
						b, _ := json.Marshal(c)
						items = append(items, b)
					}
					return items, nil
				},
			}
		},
		MemberResult: func(a registry.Account, page platforms.DirectoryPage) any {
			var value types.ChatPage
			if json.Unmarshal(page.Response, &value) != nil {
				return nil
			}
			return struct {
				PlatformID      string                   `json:"platform_id"`
				PlatformVersion uint64                   `json:"platform_version"`
				Account         platform.AccountIdentity `json:"account"`
				types.ChatPage
			}{a.PlatformID, a.PlatformVersion, a.Identity, value}
		},
		ValidateEvidence: func(a platform.AccountIdentity, items []json.RawMessage, q platforms.DirectoryVerification) bool {
			if len(items) != len(q.IDs) {
				return false
			}
			for i, raw := range items {
				var c types.Chat
				if !platforms.DecodeSelectionValue(raw, &c) {
					return false
				}
				if q.Type == "p2p" {
					if !types.ValidMemberPrivateChat(c, a, q.IDs[i]) {
						return false
					}
				} else if !c.Valid() || c.Mode == "p2p" || c.ID != q.IDs[i] {
					return false
				}
			}
			return true
		},
	}
}
func nativeDirectoryQuery(q platforms.DirectoryQuery, member bool) types.ChatQuery {
	audience, typ := "human", q.Type
	if member {
		audience = "member"
		if typ == "" {
			typ = "group"
		}
	} else if typ == "" {
		typ = "all"
	}
	return types.ChatQuery{Audience: audience, Type: typ, Query: q.Query, PageToken: q.PageToken, ChatID: q.ObjectID}
}

func directoryCommand() *platforms.QueryCommand {
	return &platforms.QueryCommand{Name: "chats", Path: "/v1/platforms/chats", OperationID: "chats", Help: "Usage: teamx platforms chats --platform-id ID --platform-version V [--type group|p2p] [--query NAME --page-token TOKEN]\nSearch the exact verified Feishu account without creating conversations. Default: groups, including topic groups; p2p excludes bots and self.\nReturns JSON with exact chat IDs, connection version, continuation and search_warnings. Follow tokens even on empty filtered pages; personnel name searches may require refining the query instead. Permission errors and partial pages do not prove absence; same names are not selections.\nExample: teamx platforms chats --platform-id ID --platform-version V --type group --query NAME\nFlags:\n", Configure: func(f *flag.FlagSet) func(platforms.QueryIdentity) any {
		var in struct {
			platforms.QueryIdentity
			Input struct {
				PlatformID          string `json:"platform_id"`
				PlatformVersion     uint64 `json:"platform_version"`
				NotificationVersion uint64 `json:"notification_version"`
			} `json:"input"`
			Query     string `json:"query,omitempty"`
			PageToken string `json:"page_token,omitempty"`
			Type      string `json:"type,omitempty"`
		}
		f.StringVar(&in.Input.PlatformID, "platform-id", "", "exact verified connection ID")
		f.Uint64Var(&in.Input.PlatformVersion, "platform-version", 0, "observed connection version")
		f.StringVar(&in.Query, "query", "", "name search (optional)")
		f.StringVar(&in.PageToken, "page-token", "", "exact continuation token")
		f.Func("type", "group (default) or p2p (verified personnel conversations)", func(s string) error {
			if s != "group" && s != "p2p" {
				return registry.ErrRequest
			}
			in.Type = s
			return nil
		})
		return func(id platforms.QueryIdentity) any { in.QueryIdentity = id; return in }
	}}
}
