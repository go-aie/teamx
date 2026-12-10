package lark

import (
	"encoding/json"
	"flag"
	"github.com/go-aie/teamx/internal/app/platforms"
	native "github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/lark/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
)

type rangeMemberInput struct {
	Enabled          *bool                  `json:"enabled,omitempty"`
	AddChatIDs       []string               `json:"add_chat_ids,omitempty"`
	RemoveChatIDs    []string               `json:"remove_chat_ids,omitempty"`
	GroupMessageMode string                 `json:"group_message_mode,omitempty"`
	Groups           *settings.GroupPatch   `json:"groups,omitempty"`
	Private          *settings.PrivatePatch `json:"private,omitempty"`
	Actions          []string               `json:"actions,omitempty"`
	TodosEnabled     *bool                  `json:"todos_enabled,omitempty"`
	EventsEnabled    *bool                  `json:"events_enabled,omitempty"`
	ProjectID        int64                  `json:"project_id,omitempty"`
	ProjectPath      string                 `json:"project_path,omitempty"`
	EventsFilter     *json.RawMessage       `json:"events_filter,omitempty"`
	TodosFilter      *json.RawMessage       `json:"todos_filter,omitempty"`
	Scion            *json.RawMessage       `json:"scion,omitempty"`
}

func rangePatch(raw json.RawMessage) settings.MemberPatch {
	var in rangeMemberInput
	_ = json.Unmarshal(raw, &in)
	return settings.MemberPatch{Enabled: in.Enabled, AddChatIDs: in.AddChatIDs, RemoveChatIDs: in.RemoveChatIDs, GroupMessageMode: in.GroupMessageMode, Groups: in.Groups, Private: in.Private}
}
func rangeConfig(c platforms.NotificationConfig) (settings.Config, error) {
	raw, e := json.Marshal(c)
	if e != nil {
		return settings.Config{}, e
	}
	var v settings.Config
	if !platforms.DecodeSelectionValue(raw, &v) {
		return v, notification.ErrRequest
	}
	return settings.NormalizeConfig(v)
}
func projectRangeConfig(c settings.Config) platforms.NotificationConfig {
	v, _ := platforms.ProjectNotificationGroupConfig(c)
	return v
}
func rangeApplication() *platforms.RangeNotification {
	return &platforms.RangeNotification{ConfigKey: "lark",
		SelectionPatch: func(s platforms.SelectionEvidence, mode string) (json.RawMessage, error) {
			if s.Status != "completed" || s.Input.Kind != "groups" || !validSelectionInput(s.Input) || !validSelectionDraft(s.Input, s.Draft) || !validSelectionResult(s) {
				return nil, notification.ErrRequest
			}
			in := rangeMemberInput{GroupMessageMode: s.Draft.GroupMessageMode}
			ids := append([]string(nil), s.Draft.ChatIDs...)
			switch mode {
			case "add":
				in.AddChatIDs = ids
			case "replace":
				in.Groups = &settings.GroupPatch{Scope: "specified", ChatIDs: &ids}
			default:
				return nil, notification.ErrRequest
			}
			return json.Marshal(in)
		},
		Normalize: func(c platforms.NotificationConfig) (platforms.NotificationConfig, error) {
			v, e := rangeConfig(c)
			if e != nil {
				return c, e
			}
			return projectRangeConfig(v), nil
		},
		Defaults: func(id string, schema int) platforms.NotificationConfig {
			c := defaultNotificationConfig(schema)
			c.PlatformID = id
			return projectRangeConfig(c)
		},
		Observe: func(state notification.State) (platforms.RangeObservation, bool) {
			s, ok := platforms.NotificationNative(state).(native.State)
			if !ok {
				return platforms.RangeObservation{}, false
			}
			return platforms.RangeObservation{State: s, RoomIdentity: s.RoomIdentity, SubscriptionID: s.SubscriptionID, SubscriptionVersion: s.SubscriptionVersion, Baseline: s.Baseline, RuntimeState: s.RuntimeState, Binding: notification.AccountBinding{PlatformID: s.Binding.PlatformID, Generation: s.Binding.Generation, Account: s.Binding.Account, CredentialVersion: s.Binding.CredentialVersion, Fingerprint: s.Binding.Fingerprint}, Config: projectRangeConfig(s.Config), Retired: s.Retired}, true
		},
		MemberPatch: func(raw json.RawMessage) (any, error) {
			p := rangePatch(raw)
			if !settings.ValidMemberPatch(p) {
				return nil, notification.ErrRequest
			}
			return p, nil
		},
		ValidPatch: func(raw json.RawMessage) bool { return settings.ValidMemberPatch(rangePatch(raw)) },
		ValidInput: func(kind string, raw json.RawMessage) bool {
			var in rangeMemberInput
			if json.Unmarshal(raw, &in) != nil || in.Scion != nil || in.TodosEnabled != nil || in.EventsEnabled != nil || in.ProjectID != 0 || in.ProjectPath != "" || in.EventsFilter != nil || in.TodosFilter != nil {
				return false
			}
			for _, op := range in.Actions {
				if op != "message.reply" && op != "message.send" && op != "message.send_self" {
					return false
				}
			}
			return true
		},
		Verifications: func(raw json.RawMessage) []platforms.DirectoryVerification {
			p := rangePatch(raw)
			groups := p.AddChatIDs
			if p.Groups != nil && p.Groups.ChatIDs != nil {
				groups = *p.Groups.ChatIDs
			}
			var private []string
			if p.Private != nil && p.Private.ChatIDs != nil {
				private = *p.Private.ChatIDs
			}
			return []platforms.DirectoryVerification{{Type: "group", IDs: groups}, {Type: "p2p", IDs: private}}
		},
		Unchanged: func(current *platforms.NotificationConfig, raw json.RawMessage, next platforms.NotificationConfig) bool {
			c, e := rangeConfig(next)
			if e != nil {
				return false
			}
			var old *settings.Config
			if current != nil {
				v, e := rangeConfig(*current)
				if e != nil {
					return false
				}
				old = &v
			}
			return settings.MemberUnchanged(old, rangePatch(raw), c)
		},
		ConfigureFlags: configureRangeFlags,
	}
}
func configureRangeFlags(f *flag.FlagSet) func() json.RawMessage {
	in := rangeMemberInput{}
	f.Func("add-chat-id", "exact selected group ID; repeat to add multiple groups", func(id string) error { in.AddChatIDs = append(in.AddChatIDs, id); return nil })
	f.Func("remove-chat-id", "exact followed group ID; repeat to remove groups without a remote read", func(id string) error { in.RemoveChatIDs = append(in.RemoveChatIDs, id); return nil })
	f.StringVar(&in.GroupMessageMode, "group-message-mode", "", "all or mentions; omitted preserves existing mode")
	groupPatch := func() *settings.GroupPatch {
		if in.Groups == nil {
			in.Groups = &settings.GroupPatch{}
		}
		return in.Groups
	}
	privatePatch := func() *settings.PrivatePatch {
		if in.Private == nil {
			in.Private = &settings.PrivatePatch{}
		}
		return in.Private
	}
	boolFlag := func(name string, field func() **bool) {
		f.Func(name, "Feishu: true or false; omitted preserves current value", func(s string) error {
			if s != "true" && s != "false" {
				return notification.ErrRequest
			}
			v := s == "true"
			*field() = &v
			return nil
		})
	}
	boolFlag("group-enabled", func() **bool { return &groupPatch().Enabled })
	boolFlag("group-at-me", func() **bool { return &groupPatch().AtMe })
	boolFlag("group-at-all", func() **bool { return &groupPatch().AtAll })
	boolFlag("private-enabled", func() **bool { return &privatePatch().Enabled })
	f.Func("group-scope", "Feishu: all or specified; changing all to specified also needs a complete list", func(s string) error {
		if s != "all" && s != "specified" {
			return notification.ErrRequest
		}
		groupPatch().Scope = s
		return nil
	})
	f.Func("private-scope", "Feishu: all or specified; changing all to specified needs a complete list", func(s string) error {
		if s != "all" && s != "specified" {
			return notification.ErrRequest
		}
		privatePatch().Scope = s
		return nil
	})
	f.Func("private-chat-id", "Feishu: complete personnel p2p chat_id list; repeat; a single empty value clears it", func(id string) error {
		p := privatePatch()
		if p.ChatIDs == nil {
			p.ChatIDs = new([]string)
			*p.ChatIDs = []string{}
		} else if id == "" || len(*p.ChatIDs) == 0 {
			return notification.ErrRequest
		}
		if id != "" {
			*p.ChatIDs = append(*p.ChatIDs, id)
		}
		return nil
	})
	f.Func("group-chat-id", "Feishu: complete replacement list; repeat for multiple IDs; a single empty value clears it", func(id string) error {
		p := groupPatch()
		if p.ChatIDs == nil {
			p.ChatIDs = new([]string)
			*p.ChatIDs = []string{}
		} else if id == "" || len(*p.ChatIDs) == 0 {
			return notification.ErrRequest // Do not mix an explicit clear with selected IDs.
		}
		if id != "" {
			*p.ChatIDs = append(*p.ChatIDs, id)
		}
		return nil
	})
	return func() json.RawMessage { b, _ := json.Marshal(in); return b }
}
