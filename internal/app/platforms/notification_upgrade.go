package platforms

import (
	"encoding/json"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// NotificationUpgrade interprets historical source schemas locally. The host
// retains directory locks, whole-set preflight, backups and journal publication.
// Convert also strictly decodes the destination; it never binds a runtime.
type NotificationUpgrade struct {
	// SourceOnly opts into a separate transaction containing only this source's
	// conversions. Whole-directory validation and the existing writer still apply.
	// Its journal uses the discoverable .notifications-upgrade.json suffix so a
	// binary without this source can also fence interrupted upgrades at startup.
	SourceOnly bool
	Legacy     *LegacyNotificationUpgrade
	Supports   func(from, to int) bool
	Convert    func(json.RawMessage, int, int, platform.RoomIdentity) (json.RawMessage, notification.State, error)
	Journal    func(schema int) string
}

func (c *Catalog) NotificationUpgrade(id notification.SourceID) *NotificationUpgrade {
	for _, d := range c.definitions {
		for _, s := range d.Sources {
			if s.ID == id && s.Upgrade != nil {
				v := *s.Upgrade
				if v.Legacy != nil {
					legacy := *v.Legacy
					v.Legacy = &legacy
				}
				return &v
			}
		}
	}
	return nil
}

type LegacyNotificationUpgrade struct {
	Journal, Command, Label string
	From, To                int
}

func (c *Catalog) LegacyNotificationUpgrade() (notification.SourceID, *LegacyNotificationUpgrade, bool) {
	if c != nil {
		for _, d := range c.definitions {
			for _, s := range d.Sources {
				if s.Upgrade != nil && s.Upgrade.Legacy != nil {
					v := *s.Upgrade.Legacy
					return s.ID, &v, true
				}
			}
		}
	}
	return notification.SourceID{}, nil, false
}
