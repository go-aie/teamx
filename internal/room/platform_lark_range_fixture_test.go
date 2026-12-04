package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/lark/settings"
	types "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func rangeConfigForTest(value any) native.Config {
	var v *platforms.NotificationConfig
	switch x := value.(type) {
	case native.Config:
		return x
	case *native.Config:
		if x != nil {
			return *x
		}
		return native.Config{}
	case platforms.NotificationConfig:
		v = &x
	case *platforms.NotificationConfig:
		v = x
	default:
		return native.Config{}
	}
	if v == nil {
		return native.Config{}
	}
	var c native.Config
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &c)
	return c
}

func rangeConfigPtrForTest(v native.Config) *platforms.NotificationConfig {
	c, _ := platforms.ProjectNotificationGroupConfig(v)
	return &c
}
func larkDiagnosticsForTest(v *json.RawMessage) *settings.LarkDiagnostics {
	if v == nil {
		return nil
	}
	var c settings.LarkDiagnostics
	_ = json.Unmarshal(*v, &c)
	return &c
}
func larkBinding(a registry.Account) native.Binding {
	b := accountBinding(a)
	return native.Binding{PlatformID: b.PlatformID, Generation: b.Generation, Account: b.Account, CredentialVersion: b.CredentialVersion, Fingerprint: b.Fingerprint}
}
func (m *roomManager) defaultLarkConfig(id string) native.Config {
	v := m.defaultRangeConfig(native.MessagesSourceID, id)
	return rangeConfigForTest(&v)
}
func (m *roomManager) configureLarkNotification(ctx context.Context, key notification.Key, version uint64, c native.Config) (settings.Subscription, error) {
	next, e := m.configureRangeNotification(ctx, key, version, *rangeConfigPtrForTest(c))
	if next.State == nil {
		return settings.Subscription{}, e
	}
	v, ok := notificationInspect[settings.Subscription](m, next)
	if !ok {
		return v, ErrInvalid
	}
	return v, e
}
func (m *roomManager) configureLarkState(owner RoomIdentity, current *settings.Subscription, b native.Binding, c native.Config) (settings.Subscription, error) {
	return notificationConfigure[settings.Subscription](m, native.MessagesSourceID, owner, current, registry.Account{}, c, b, m.notifications.Now())
}
func (m *roomManager) currentLarkObservationLocked(owner RoomIdentity, id string, target notification.Target) (*settings.Subscription, error) {
	s, e := m.currentRangeObservationLocked(owner, native.MessagesSourceID, id, target)
	if e != nil || s == nil {
		return nil, e
	}
	v, ok := notificationInspect[settings.Subscription](m, s)
	if !ok {
		return nil, ErrInvalid
	}
	return &v, nil
}
func (m *roomManager) syncLarkSubscription(ctx context.Context, k notification.Key, v uint64, t notification.Target) error {
	return m.syncRangeSubscription(ctx, k, v, t)
}
func (m *roomManager) resumeLarkSubscriptionsLocked(id string) error {
	return m.resumeNotificationSubscriptionsLocked(id, "lark", true)
}
func validMemberPrivateChat(c types.Chat, a platform.AccountIdentity, id string) bool {
	return types.ValidMemberPrivateChat(c, a, id)
}
func validMemberChatIDs(ids []string) bool { return settings.ValidChatIDs(ids) }
func validMemberLarkPatch(in platformMemberInput) bool {
	app, _ := defaultPlatformCatalog().NotificationApplication(native.MessagesSourceID)
	return app.Range.ValidPatch(memberInputJSON(in))
}

func memberNotificationConfig(m *roomManager, v platformMemberView, in platformMemberInput) (native.Config, error) {
	if v.Account.Provider == "" {
		v.Account.Provider = "lark"
	}
	c, e := memberRangeConfig(m, v, in)
	return rangeConfigForTest(&c), e
}
