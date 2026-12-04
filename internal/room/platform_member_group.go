package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"time"
)

func memberGroupNotificationUnchanged(v platformMemberView, in platformMemberInput, cfg platforms.NotificationGroupConfig) bool {
	n := *v.Group
	if n.Applying || len(n.Errors) != 0 || groupPending(n) {
		return false
	}
	if !groupHasConfiguration(n) {
		return in.pureNotificationToggle() && !*in.Enabled
	}
	return equalNotificationGroupConfig(cfg, n.Config)
}
func (m *roomManager) groupMemberBaselineLocked(req platformMemberRequest) time.Time {
	var start time.Time
	g := m.notificationGroup()
	if g == nil {
		return start
	}
	for _, s := range m.notifications.StatesLocked(req.RoomIdentity) {
		meta := s.Metadata()
		if meta.Key.Source.Provider != g.Provider || meta.PlatformID != req.Input.PlatformID || meta.Target != platformMemberTarget(req.member()) || meta.Retired {
			continue
		}
		_, _, baseline := g.Backfill(platforms.NotificationNative(s))
		if !baseline.IsZero() && (start.IsZero() || baseline.Before(start)) {
			start = baseline
		}
	}
	return start
}
func (m *roomManager) memberGroupNotificationConfigLocked(v platformMemberView, req platformMemberRequest) (platforms.NotificationGroupConfig, error) {
	g := m.notificationGroup()
	if g == nil {
		return platforms.NotificationGroupConfig{}, ErrRequest
	}
	app, ok := m.platformCatalog.NotificationApplication(notification.SourceID{Provider: g.Provider, Channel: g.Channels[0]})
	if !ok || app.MemberConfig == nil {
		return platforms.NotificationGroupConfig{}, ErrRequest
	}
	raw, e := json.Marshal(req.Input)
	if e != nil {
		return platforms.NotificationGroupConfig{}, ErrInvalid
	}
	patch, e := g.MemberPatch(raw)
	if e != nil {
		return platforms.NotificationGroupConfig{}, notificationRoomError(e)
	}
	n := v.Group
	q := platforms.NotificationMemberRequest{PlatformID: v.PlatformID, Target: platformMemberTarget(v.MemberIdentity), Account: v.account, Config: n.Config, Now: m.notifications.Now(), PureToggle: req.Input.pureNotificationToggle(), HasConfiguration: groupHasConfiguration(*n), Applying: n.Applying, Pending: len(n.Errors) != 0 || groupPending(*n), Patch: patch}
	result, e := app.MemberConfig(q)
	if e != nil {
		return platforms.NotificationGroupConfig{}, notificationRoomError(toolRuntimeError(e))
	}
	cfg, ok := result.Config.(platforms.NotificationGroupConfig)
	if !ok {
		return cfg, ErrInvalid
	}
	return cfg, nil
}
func platformMemberNotificationContext(ctx context.Context, version uint64) context.Context {
	a, ok := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission)
	if !ok {
		return ctx
	}
	in := *a.Request.Input
	in.NotificationVersion = version
	a.Request.Input = &in
	return context.WithValue(ctx, platformMemberContextKey{}, a)
}
