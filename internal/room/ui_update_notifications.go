package room

import (
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
)

type notificationSummary = platforms.NotificationSummary

func (m *roomManager) summarizeNotification(state notification.State, now time.Time) notificationSummary {
	app, ok := m.platformCatalog.NotificationApplication(state.Metadata().Key.Source)
	if !ok || app.Summary == nil {
		return notificationSummary{}
	}
	return app.Summary(state, now)
}

// Called after publication. Never query the state owner or construct an HTTP
// projection, and skip classification entirely without a matching Room stream.
func (m *roomManager) observeNotificationChange(before, after notification.State) {
	if m.updates == nil || m.updates.listeners.Load() == 0 {
		return
	}
	state := after
	if state == nil {
		state = before
	}
	// Resolve ownership from the provider header before Metadata: Lark's
	// pending count may inspect excluded Inbox items and is unnecessary for a
	// stream subscribed to another Room (or only to the global catalog).
	owned, ok := state.(interface{ NotificationOwner() RoomIdentity })
	if !ok {
		return
	}
	owner := owned.NotificationOwner()
	var info *ServiceInfo
	if catalog := m.catalog.Load(); catalog != nil {
		for _, r := range catalog.rooms {
			if r.RoomIdentity == owner {
				info = r.Service
				break
			}
		}
	}
	if info == nil || !m.updates.observesRoom(*info) {
		return
	}
	now := m.notifications.Now()
	current := m.summarizeNotification(state, now)
	kind := "summary"
	if before != nil && after != nil && m.summarizeNotification(before, now) == current {
		kind = "diagnostics"
	}
	u := roomUIUpdate("notifications", *info)
	u.Kind = kind
	u.AgentID, u.MembershipID = current.Target.AgentID, current.Target.MembershipID
	m.updates.mark(u)
	// Inbox installation/consumption and member owners publish their own
	// signals. Source checkpoints never imply that those resources changed.
}
