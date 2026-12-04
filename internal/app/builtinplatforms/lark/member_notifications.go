package lark

import (
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform/lark/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func memberConflict(field, message, hint string) error {
	return &platformtools.Diagnostic{Conflict: true, Field: field, Message: message, Hint: hint}
}
func memberNotificationConfig(q platforms.NotificationMemberRequest) (platforms.NotificationMemberResult, error) {
	in, ok := q.Patch.(settings.MemberPatch)
	if !ok {
		return platforms.NotificationMemberResult{}, notification.ErrRequest
	}
	var current *settings.Config
	if q.Config != nil {
		if c, ok := q.Config.(platforms.NotificationConfig); ok {
			var e error
			q.Config, e = rangeConfig(c)
			if e != nil {
				return platforms.NotificationMemberResult{}, e
			}
		}
		v, ok := q.Config.(settings.Config)
		if !ok {
			return platforms.NotificationMemberResult{}, notification.ErrInvalid
		}
		current = &v
	}
	pureToggle := q.PureToggle
	var cfg settings.Config
	if current != nil {
		cfg = *current
		cfg.Private.ChatIDs = slices.Clone(cfg.Private.ChatIDs)
		cfg.Groups.ChatIDs = slices.Clone(cfg.Groups.ChatIDs)
	} else {
		cfg = defaultNotificationConfig(q.Schema)
		cfg.PlatformID = q.PlatformID
		if !pureToggle {
			// Customization opts into only the explicitly enabled branches.
			cfg.Enabled, cfg.Private.Enabled = false, false
			cfg.Groups = settings.GroupConfig{Scope: "specified", MessageMode: "all"}
		}
		cfg.Target = q.Target
	}
	wasEnabled := cfg.Enabled
	if len(in.AddChatIDs)+len(in.RemoveChatIDs) > 0 && cfg.Groups.Scope == "all" {
		return platforms.NotificationMemberResult{Config: cfg}, memberConflict("groups.scope", "existing subscription covers all groups", "Choose an explicit specified scope and complete group list; all groups has no exclusion list.")
	}
	if p := in.Groups; p != nil {
		if p.Scope == "specified" && cfg.Groups.Scope == "all" && p.ChatIDs == nil {
			return platforms.NotificationMemberResult{Config: cfg}, memberConflict("groups.chat_ids", "switching from all groups needs a complete list", "Supply group-scope specified and the complete group-chat-id list, or an explicit empty list to clear it.")
		}
		if p.Scope != "" {
			cfg.Groups.Scope = p.Scope
		}
		if p.ChatIDs != nil {
			cfg.Groups.ChatIDs = slices.Clone(*p.ChatIDs)
		}
		if p.Enabled != nil {
			cfg.Groups.Enabled = *p.Enabled
		}
		if p.AtMe != nil {
			cfg.Groups.AtMe = *p.AtMe
		}
		if p.AtAll != nil {
			cfg.Groups.AtAll = *p.AtAll
		}
	}
	for _, id := range in.AddChatIDs {
		if !slices.Contains(cfg.Groups.ChatIDs, id) {
			cfg.Groups.ChatIDs = append(cfg.Groups.ChatIDs, id)
		}
	}
	if len(in.AddChatIDs) > 0 {
		cfg.Groups.Scope, cfg.Groups.Enabled = "specified", true
	}
	if len(in.RemoveChatIDs) > 0 {
		cfg.Groups.ChatIDs = slices.DeleteFunc(cfg.Groups.ChatIDs, func(id string) bool { return slices.Contains(in.RemoveChatIDs, id) })
	}
	if in.GroupMessageMode != "" {
		cfg.Groups.MessageMode = in.GroupMessageMode
	}
	mentionPatch := in.Groups != nil && (in.Groups.AtMe != nil || in.Groups.AtAll != nil)
	if cfg.Groups.MessageMode == "mentions" && !cfg.Groups.AtMe && !cfg.Groups.AtAll {
		if mentionPatch {
			return platforms.NotificationMemberResult{Config: cfg}, memberConflict("groups.mentions", "mentions mode needs at least one mention condition", "Enable group-at-me or group-at-all, or explicitly choose all group messages.")
		}
		if in.GroupMessageMode == "mentions" {
			cfg.Groups.AtMe = true
		}
	}
	if p := in.Private; p != nil {
		if p.Scope == "specified" && cfg.Private.Scope == "all" && p.ChatIDs == nil {
			return platforms.NotificationMemberResult{Config: cfg}, memberConflict("private.chat_ids", "switching from all private conversations needs a complete list", "Supply private-scope specified and the complete verified private-chat-id list, or an explicit empty list to clear it.")
		}
		if p.Scope != "" {
			cfg.Private.Scope = p.Scope
		}
		if p.ChatIDs != nil {
			cfg.Private.ChatIDs = slices.Clone(*p.ChatIDs)
		}
		if p.Enabled != nil {
			cfg.Private.Enabled = *p.Enabled
		}
	}
	if cfg.Groups.Scope != "all" && len(cfg.Groups.ChatIDs) == 0 {
		if in.Groups != nil && in.Groups.Enabled != nil && *in.Groups.Enabled {
			return platforms.NotificationMemberResult{Config: cfg}, memberConflict("groups.chat_ids", "specified group range is empty", "Choose at least one group, choose all groups explicitly, or disable group reception.")
		}
		cfg.Groups.Enabled = false
	}
	if cfg.Private.Scope == "specified" && len(cfg.Private.ChatIDs) == 0 {
		if in.Private != nil && in.Private.Enabled != nil && *in.Private.Enabled {
			return platforms.NotificationMemberResult{Config: cfg}, memberConflict("private.chat_ids", "specified private range is empty", "Choose at least one verified personnel conversation, choose all private conversations explicitly, or disable private reception.")
		}
		cfg.Private.Enabled = false
	}
	groupEnable := len(in.AddChatIDs) > 0 || in.Groups != nil && in.Groups.Enabled != nil && *in.Groups.Enabled
	privateEnable := in.Private != nil && in.Private.Enabled != nil && *in.Private.Enabled
	if groupEnable || privateEnable {
		cfg.Enabled = true
	}
	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
	}
	privateChosen := in.Private != nil && in.Private.Enabled != nil
	groupChosen := len(in.AddChatIDs) > 0 || in.Groups != nil && in.Groups.Enabled != nil
	if !pureToggle && !wasEnabled && cfg.Enabled && cfg.Private.Enabled && cfg.Groups.Enabled && (!privateChosen || !groupChosen) {
		return platforms.NotificationMemberResult{Config: cfg}, memberConflict("notifications.enabled", "enabling reception would also activate an unrequested dormant source", "Explicitly choose both private-enabled and group-enabled when resuming both sources; disable the unrequested source otherwise.")
	}
	if !cfg.Private.Enabled && !cfg.Groups.Enabled {
		if in.Enabled != nil && *in.Enabled {
			return platforms.NotificationMemberResult{Config: cfg}, memberConflict("notifications.enabled", "no reception source is enabled", "Explicitly enable a valid private or group range, or leave notifications disabled.")
		}
		cfg.Enabled = false
	}
	if current == nil && cfg.Enabled {
		baseline, err := notification.BackfillBaseline(cfg.BackfillSeconds, cfg.BackfillStart, q.Now)
		if err != nil {
			return platforms.NotificationMemberResult{Config: cfg}, err
		}
		cfg.BackfillSeconds, cfg.BackfillStart = 0, baseline.UTC().Truncate(time.Second)
	}
	cfg, err := settings.NormalizeConfig(cfg)
	return platforms.NotificationMemberResult{Config: cfg}, err
}
