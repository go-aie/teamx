package room

import (
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
)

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
	out := notificationView{NotificationView: v, Scan: v.Scan}
	if v.Lark != nil {
		raw, e := json.Marshal(v.Lark)
		if e != nil {
			return notificationView{}, ErrInvalid
		}
		value := json.RawMessage(raw)
		out.Lark = &value
	}

	if v.Scion != nil {
		var ok bool
		out.Scion, ok = v.Scion.(*notification.RepositoryDiscoveryProgress)
		if !ok {
			return notificationView{}, ErrInvalid
		}
	}

	if state != nil && app.Settings != nil && app.Settings.Repository != nil && app.Settings.Repository.Workspace != nil {
		if observed, ok := app.Settings.Repository.Workspace.Observe(state); ok {
			out.Workspace = m.subscriptionWorkspaceLocked(owner, id, observed, state.Metadata().Key.SubscriptionID)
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
