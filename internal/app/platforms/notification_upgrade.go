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
	Supports func(from, to int) bool
	Convert  func(json.RawMessage, int, int, platform.RoomIdentity) (json.RawMessage, notification.State, error)
	Journal  func(schema int) string
}

func (c *Catalog) NotificationUpgrade(id notification.SourceID) *NotificationUpgrade {
	for _, d := range c.definitions {
		for _, s := range d.Sources {
			if s.ID == id && s.Upgrade != nil {
				v := *s.Upgrade
				return &v
			}
		}
	}
	return nil
}
