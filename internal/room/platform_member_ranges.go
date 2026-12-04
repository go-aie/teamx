package room

import (
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
)

type platformMemberGroupPatch = notification.GroupRangePatch
type platformMemberPrivatePatch = notification.PrivateRangePatch

func (in platformMemberInput) hasRangeNotificationFields() bool {
	return len(in.AddChatIDs) > 0 || len(in.RemoveChatIDs) > 0 || in.GroupMessageMode != "" || in.Groups != nil || in.Private != nil
}

func (m *roomManager) rangeMemberSource(provider string) (notification.SourceID, *platforms.RangeNotification, bool) {
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider != provider {
			continue
		}
		for _, s := range d.Sources {
			if s.Application != nil && s.Application.Range != nil {
				return s.ID, s.Application.Range, true
			}
		}
	}
	return notification.SourceID{}, nil, false
}
func memberInputJSON(in platformMemberInput) json.RawMessage { raw, _ := json.Marshal(in); return raw }
func (m *roomManager) validMemberRangePatch(in platformMemberInput) bool {
	for _, d := range m.platformCatalog.Definitions() {
		for _, s := range d.Sources {
			if s.Application != nil && s.Application.Range != nil {
				return s.Application.Range.ValidPatch(memberInputJSON(in))
			}
		}
	}
	return !in.hasRangeNotificationFields()
}
func memberRangeConfig(m *roomManager, v platformMemberView, in platformMemberInput) (platforms.NotificationConfig, error) {
	id, r, ok := m.rangeMemberSource(v.Account.Provider)
	if !ok || m.notifications.Source(id) == nil {
		return platforms.NotificationConfig{}, ErrRequest
	}
	app, _ := m.platformCatalog.NotificationApplication(id)
	if app.MemberConfig == nil {
		return platforms.NotificationConfig{}, ErrRequest
	}
	patch, e := r.MemberPatch(memberInputJSON(in))
	if e != nil {
		return platforms.NotificationConfig{}, notificationRoomError(e)
	}
	q := platforms.NotificationMemberRequest{PlatformID: in.PlatformID, Target: platformMemberTarget(v.MemberIdentity), Account: v.account, Now: m.notifications.Now(), Schema: m.notifications.Source(id).Schema(), PureToggle: in.pureNotificationToggle(), Patch: patch}
	if v.Config != nil {
		q.Config = *v.Config
	}
	result, e := app.MemberConfig(q)
	if e != nil {
		return platforms.NotificationConfig{}, notificationRoomError(toolRuntimeError(e))
	}
	return platforms.ProjectNotificationGroupConfig(result.Config)
}
func (m *roomManager) memberRangeUnchanged(v platformMemberView, in platformMemberInput, cfg platforms.NotificationConfig) bool {
	_, app, ok := m.rangeMemberSource(v.Account.Provider)
	return ok && app.Unchanged(v.Config, memberInputJSON(in), cfg)
}

func (m *roomManager) rangeSourceID(provider string) notification.SourceID {
	id, _, _ := m.rangeMemberSource(provider)
	return id
}
func (m *roomManager) isRangeProvider(provider string) bool {
	_, _, ok := m.rangeMemberSource(provider)
	return ok
}
func (m *roomManager) normalizeRangeConfig(provider string, c platforms.NotificationConfig) (platforms.NotificationConfig, error) {
	_, a, ok := m.rangeMemberSource(provider)
	if !ok {
		return c, ErrRequest
	}
	return a.Normalize(c)
}
func (m *roomManager) hasAccountCapabilities(provider string) bool {
	_, ok := m.platformCatalog.AccountCapabilities(provider)
	return ok
}

func (m *roomManager) memberRangeVerifications(provider string, in platformMemberInput) []platforms.DirectoryVerification {
	_, r, ok := m.rangeMemberSource(provider)
	if !ok {
		return nil
	}
	return r.Verifications(memberInputJSON(in))
}
