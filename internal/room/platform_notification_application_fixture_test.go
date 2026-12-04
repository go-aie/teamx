package room

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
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
