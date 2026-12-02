// Package types owns Lark values and deterministic validation, without a client runtime.
package types

import (
	"strings"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/platform"
)

// Chat is verified independently from the sending account's tenant.
type Chat struct {
	ID        string               `json:"chat_id"`
	Mode      string               `json:"chat_mode"`
	Name      string               `json:"name"`
	TenantKey string               `json:"tenant_key"`
	Relation  ConversationRelation `json:"relation,omitzero"`
}

func (c Chat) Valid() bool {
	return NativeID(c.ID, "oc_") && (c.Mode == "p2p" || c.Mode == "group" || c.Mode == "topic") && len(c.Name) <= 4096 && len(c.TenantKey) <= 256 && !strings.ContainsAny(c.Name+c.TenantKey, "\x00\r\n")
}

// ConversationRelation is native relationship evidence, scoped to the actual
// account (including app namespace, tenant and instance), never to a sender.
// P2P relationships are immutable; incomplete evidence is never a peer proof.
type ConversationRelation struct {
	Account platform.AccountIdentity `json:"account"`
	ChatID  string                   `json:"chat_id"`
	Kind    string                   `json:"kind"` // self, peer, group
	Peer    platform.ExternalID      `json:"peer,omitzero"`
}

func (r ConversationRelation) ValidFor(a platform.AccountIdentity, id string) bool {
	if r.Account != a || !a.Valid() || a.Provider != "lark" || (a.Instance != Origin("feishu") && a.Instance != Origin("lark")) || a.Tenant.Namespace != "lark:tenant_key" || !strings.HasPrefix(a.ID.Namespace, "lark:open_id:cli_") || !NativeID(a.ID.Value, "ou_") || !NativeID(id, "oc_") || r.ChatID != id {
		return false
	}
	switch r.Kind {
	case "self", "group":
		return r.Peer == (platform.ExternalID{})
	case "peer":
		return r.Peer.Namespace == a.ID.Namespace && NativeID(r.Peer.Value, "ou_") && r.Peer != a.ID
	}
	return false
}

// Search is separate from directory discovery: results are display metadata,
// never proof of membership, message access or sending authority.
type ChatSearchRequest struct {
	Query         string
	Type          string // all, group, p2p
	PageToken     string // group search only; user/bot shortcuts cannot paginate
	PersonnelOnly bool   // p2p personnel candidates; never search bots
}

func (q ChatSearchRequest) Valid() bool {
	return utf8.ValidString(q.Query) && strings.TrimSpace(q.Query) != "" && len([]rune(q.Query)) <= 50 && !strings.ContainsAny(q.Query, "\x00\r\n") &&
		(q.Type == "all" || q.Type == "group" || q.Type == "p2p") && (!q.PersonnelOnly || q.Type == "p2p") && len(q.PageToken) <= 8192 && !strings.ContainsAny(q.PageToken, "\x00\r\n") && (q.Type != "p2p" || q.PageToken == "")
}

type ChatSearchWarning struct {
	Source string `json:"source"` // group, user, bot
	Code   string `json:"code"`   // classified error or refine_query
}

type ChatPage struct {
	Chats          []Chat              `json:"chats"`
	HasMore        bool                `json:"has_more"`
	PageToken      string              `json:"page_token"`
	SearchWarnings []ChatSearchWarning `json:"search_warnings,omitempty"`
}

type MessagesRequest struct {
	ChatID    string `json:"chat_id"`
	Start     int64  `json:"start_time"`
	End       int64  `json:"end_time"`
	PageSize  int    `json:"page_size"`
	PageToken string `json:"page_token,omitempty"`
}

func (r MessagesRequest) Valid() bool {
	return NativeID(r.ChatID, "oc_") && r.Start > 0 && r.End >= r.Start && r.PageSize >= 1 && r.PageSize <= 50 && len(r.PageToken) <= 8192 && !strings.ContainsAny(r.PageToken, "\x00\r\n")
}

// NativeID retains the persisted native identifier rules shared with settings.
func NativeID(s, prefix string) bool {
	return strings.HasPrefix(s, prefix) && len(s) > len(prefix) && len(s) <= 256 && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") == ""
}

// ChatQuery is metadata-only. The core fixes Audience after human/member admission.
type ChatQuery struct {
	Audience  string
	Type      string
	Query     string
	PageToken string
	ChatID    string
	VerifyIDs []string
}

func (q ChatQuery) Valid() bool {
	if q.Audience != "human" && q.Audience != "member" || q.Type != "all" && q.Type != "group" && q.Type != "p2p" || len(q.PageToken) > 8192 || strings.ContainsAny(q.PageToken, "\x00\r\n") {
		return false
	}
	if q.Audience == "member" && (q.Type == "all" || q.ChatID != "") {
		return false
	}
	if q.ChatID != "" && (!NativeID(q.ChatID, "oc_") || q.Query != "" || q.PageToken != "" || len(q.VerifyIDs) != 0) {
		return false
	}
	if len(q.VerifyIDs) > 32 || len(q.VerifyIDs) > 0 && (q.Audience != "member" || q.Query != "" || q.PageToken != "" || q.ChatID != "") {
		return false
	}
	seen := map[string]bool{}
	for _, id := range q.VerifyIDs {
		if !NativeID(id, "oc_") || seen[id] {
			return false
		}
		seen[id] = true
	}
	return q.Query == "" || (ChatSearchRequest{Query: q.Query, Type: q.Type, PageToken: q.PageToken, PersonnelOnly: q.Audience == "member" && q.Type == "p2p"}).Valid()
}

func ValidMemberPrivateChat(c Chat, account platform.AccountIdentity, id string) bool {
	return c.Valid() && c.ID == id && c.Mode == "p2p" && c.Relation.Kind == "peer" && c.Relation.ValidFor(account, id)
}

func (r ConversationRelation) MatchesSource(source platform.SourceRef) bool {
	s := source.Reference
	return source.Provider == "lark" && strings.HasPrefix(r.Account.ID.Namespace, "lark:open_id:cli_") && r.ValidFor(r.Account, s.ChatID.Value) && r.Account.Instance == source.Instance &&
		r.Account.ID == s.RecipientID && (!s.AccountTenant.Valid() || r.Account.Tenant == s.AccountTenant) &&
		s.ChatID.Namespace == "lark:chat_id:"+r.Account.ID.Namespace[len("lark:open_id:"):]
}

func Origin(brand string) string {
	if brand == "feishu" {
		return "https://open.feishu.cn"
	}
	if brand == "lark" {
		return "https://open.larksuite.com"
	}
	return ""
}
