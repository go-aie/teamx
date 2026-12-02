package settings

import (
	"reflect"
	"slices"
)

type GroupPatch struct {
	Enabled *bool     `json:"enabled,omitempty"`
	Scope   string    `json:"scope,omitempty"`
	ChatIDs *[]string `json:"chat_ids,omitempty"`
	AtMe    *bool     `json:"at_me,omitempty"`
	AtAll   *bool     `json:"at_all,omitempty"`
}
type PrivatePatch struct {
	Enabled *bool     `json:"enabled,omitempty"`
	Scope   string    `json:"scope,omitempty"`
	ChatIDs *[]string `json:"chat_ids,omitempty"`
}
type MemberPatch struct {
	Enabled                   *bool
	AddChatIDs, RemoveChatIDs []string
	GroupMessageMode          string
	Groups                    *GroupPatch
	Private                   *PrivatePatch
}

func ValidChatIDs(ids []string) bool {
	if len(ids) > 32 {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !NativeID(id, "oc_") || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
func ValidMemberPatch(in MemberPatch) bool {
	if !ValidChatIDs(in.AddChatIDs) || !ValidChatIDs(in.RemoveChatIDs) || in.GroupMessageMode != "" && in.GroupMessageMode != "all" && in.GroupMessageMode != "mentions" {
		return false
	}
	for _, id := range in.AddChatIDs {
		if slices.Contains(in.RemoveChatIDs, id) {
			return false
		}
	}
	if p := in.Groups; p != nil {
		if p.Enabled == nil && p.Scope == "" && p.ChatIDs == nil && p.AtMe == nil && p.AtAll == nil || p.Scope != "" && p.Scope != "all" && p.Scope != "specified" {
			return false
		}
		if p.ChatIDs != nil && (*p.ChatIDs == nil || !ValidChatIDs(*p.ChatIDs) || len(in.AddChatIDs)+len(in.RemoveChatIDs) > 0) {
			return false
		}
		if len(in.AddChatIDs) > 0 && p.Enabled != nil && !*p.Enabled || len(in.AddChatIDs)+len(in.RemoveChatIDs) > 0 && p.Scope == "all" {
			return false
		}
	}
	if p := in.Private; p != nil {
		if p.Enabled == nil && p.Scope == "" && p.ChatIDs == nil || p.Scope != "" && p.Scope != "all" && p.Scope != "specified" {
			return false
		}
		if p.ChatIDs != nil && (*p.ChatIDs == nil || !ValidChatIDs(*p.ChatIDs)) {
			return false
		}
	}
	return true
}
func MemberUnchanged(current *Config, in MemberPatch, cfg Config) bool {
	if current != nil {
		return reflect.DeepEqual(cfg, *current)
	}
	// Closing an absent subscription or removing absent targets must not create
	// a disabled subscription or lock a first-reception baseline.
	if in.Enabled != nil && *in.Enabled || len(in.AddChatIDs) > 0 || in.GroupMessageMode != "" {
		return false
	}
	if p := in.Groups; p != nil && (p.Enabled != nil && *p.Enabled || p.Scope != "" || p.ChatIDs != nil && len(*p.ChatIDs) > 0 || p.AtMe != nil || p.AtAll != nil) {
		return false
	}
	if p := in.Private; p != nil && (p.Enabled != nil && *p.Enabled || p.Scope != "" || p.ChatIDs != nil && len(*p.ChatIDs) > 0) {
		return false
	}
	return true
}
