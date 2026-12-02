package room

import (
	"github.com/go-aie/teamx/internal/app/platforms"

	larksettings "github.com/go-aie/teamx/internal/platform/lark/settings"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
)

// A nil field preserves the current value. In particular, a present empty
// ChatIDs list clears the specified range, rather than omitting the change.
type platformMemberGroupPatch = larksettings.GroupPatch

type platformMemberPrivatePatch = larksettings.PrivatePatch

func (in platformMemberInput) hasLarkNotificationFields() bool {
	return len(in.AddChatIDs) > 0 || len(in.RemoveChatIDs) > 0 || in.GroupMessageMode != "" || in.Groups != nil || in.Private != nil
}

func (in platformMemberInput) verifiedGroupIDs() []string {
	if in.Groups != nil && in.Groups.ChatIDs != nil {
		return *in.Groups.ChatIDs
	}
	return in.AddChatIDs
}

func (in platformMemberInput) verifiedPrivateIDs() []string {
	if in.Private != nil && in.Private.ChatIDs != nil {
		return *in.Private.ChatIDs
	}
	return nil
}

func validMemberPrivateChat(c lark.Chat, account platform.AccountIdentity, id string) bool {
	return c.Valid() && c.ID == id && c.Mode == "p2p" && c.Relation.Kind == "peer" && c.Relation.ValidFor(account, id)
}

func validMemberChatIDs(ids []string) bool { return larksettings.ValidChatIDs(ids) }

func validMemberLarkPatch(in platformMemberInput) bool {
	return larksettings.ValidMemberPatch(larkMemberPatch(in))
}

func memberNotificationConfig(m *roomManager, v platformMemberView, in platformMemberInput) (larksettings.Config, error) {
	if m == nil || m.notifications == nil {
		return larksettings.Config{}, ErrRequest
	}
	app, ok := m.platformCatalog.NotificationApplication(larksettings.MessagesSourceID)
	if !ok || app.MemberConfig == nil || m.notifications.Source(larksettings.MessagesSourceID) == nil {
		return larksettings.Config{}, ErrRequest
	}
	q := platforms.NotificationMemberRequest{PlatformID: in.PlatformID, Target: platformMemberTarget(v.MemberIdentity), Account: v.account, Now: m.notifications.Now(), Schema: m.notifications.Source(larksettings.MessagesSourceID).Schema(), PureToggle: in.pureNotificationToggle(), Patch: larkMemberPatch(in)}
	if v.Config != nil {
		q.Config = *v.Config
	}
	result, err := app.MemberConfig(q)
	if err != nil {
		return larksettings.Config{}, notificationRoomError(toolRuntimeError(err))
	}
	cfg, ok := result.Config.(larksettings.Config)
	if !ok {
		return cfg, ErrInvalid
	}
	return cfg, nil
}
func memberLarkNotificationUnchanged(v platformMemberView, in platformMemberInput, cfg larksettings.Config) bool {
	return larksettings.MemberUnchanged(v.Config, larkMemberPatch(in), cfg)
}

func larkMemberPatch(in platformMemberInput) larksettings.MemberPatch {
	return larksettings.MemberPatch{Enabled: in.Enabled, AddChatIDs: in.AddChatIDs, RemoveChatIDs: in.RemoveChatIDs, GroupMessageMode: in.GroupMessageMode, Groups: in.Groups, Private: in.Private}
}
