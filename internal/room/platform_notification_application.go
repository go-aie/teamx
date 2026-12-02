package room

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	gitlabsettings "github.com/go-aie/teamx/internal/platform/gitlab/settings"
	larksettings "github.com/go-aie/teamx/internal/platform/lark/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	scionsettings "github.com/go-aie/teamx/internal/platform/scion/settings"
	"time"
)

func notificationInspect[T any](m *roomManager, state notification.State) (T, bool) {
	var zero T
	state = platforms.NotificationNative(state)
	if state == nil {
		return zero, false
	}
	app, ok := m.platformCatalog.NotificationApplication(state.Metadata().Key.Source)
	if !ok || app.Inspect == nil {
		return zero, false
	}
	v, ok := app.Inspect(platforms.NotificationNative(state))
	if !ok {
		return zero, false
	}
	out, ok := v.(T)
	return out, ok
}
func notificationConfigure[T any](m *roomManager, id notification.SourceID, owner RoomIdentity, current notification.State, a registry.Account, cfg, evidence any, now time.Time) (T, error) {
	var zero T
	app, ok := m.platformCatalog.NotificationApplication(id)
	if !ok || app.Configure == nil || m.notifications.Source(id) == nil {
		return zero, ErrRequest
	}
	next, err := app.Configure(owner, platforms.NotificationNative(current), a, cfg, evidence, now, m.notifications.Source(id).Schema())
	if err != nil {
		return zero, notificationRoomError(err)
	}
	v, ok := notificationInspect[T](m, next)
	if !ok {
		return zero, ErrInvalid
	}
	return v, nil
}
func notificationRetire[T any](m *roomManager, id notification.SourceID, state notification.State) (T, error) {
	var zero T
	app, ok := m.platformCatalog.NotificationApplication(id)
	if !ok || app.Retire == nil {
		return zero, ErrRequest
	}
	next, err := app.Retire(platforms.NotificationNative(state))
	if err != nil {
		return zero, notificationRoomError(err)
	}
	v, ok := notificationInspect[T](m, next)
	if !ok {
		return zero, ErrInvalid
	}
	return v, nil
}
func (m *roomManager) notificationViewLocked(owner RoomIdentity, id notification.SourceID, state notification.State) (notificationView, error) {
	state = platforms.NotificationNative(state)
	entry, err := m.workspaceRoom(owner)
	if err != nil || entry.Status != "ready" {
		return notificationView{}, ErrIdentity
	}
	app, ok := m.platformCatalog.NotificationApplication(id)
	if !ok || app.View == nil || m.notifications.Source(id) == nil {
		return notificationView{}, ErrRequest
	}
	v := app.View(owner, platforms.NotificationNative(state), m.notifications.Now(), m.config.inboxExpiry.Resolved(), m.notifications.Source(id).Schema())
	out := notificationView{NotificationView: v}
	if v.Lark != nil {
		var ok bool
		out.Lark, ok = v.Lark.(*larksettings.LarkDiagnostics)
		if !ok {
			return notificationView{}, ErrInvalid
		}
	}
	if v.Scion != nil {
		var ok bool
		out.Scion, ok = v.Scion.(*scionsettings.DiscoveryProgress)
		if !ok {
			return notificationView{}, ErrInvalid
		}
	}
	if v.Scan != nil {
		var ok bool
		out.Scan, ok = v.Scan.(*gitlabsettings.TodosScan)
		if !ok {
			return notificationView{}, ErrInvalid
		}
	}
	if state != nil {
		m.setNotificationTargetViewLocked(&out, state.Metadata().Target)
		if code := m.notificationTargetErrorLocked(owner, state.PendingItems()); code != "" {
			out.DeliveryErrorCode = code
		}
	}
	return out, nil
}
