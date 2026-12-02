package room

import (
	"encoding/json"
	"fmt"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func convertSavedNotification(catalog *platforms.Catalog, id notification.SourceID, raw json.RawMessage, from, to int, owner RoomIdentity) (json.RawMessage, notification.State, error) {
	if catalog == nil {
		return nil, nil, ErrVersion
	}
	if u := catalog.NotificationUpgrade(id); u != nil {
		if !u.Supports(from, to) {
			return nil, nil, ErrVersion
		}
		raw, state, err := u.Convert(raw, from, to, owner)
		return raw, state, notificationRoomError(err)
	}
	for _, d := range catalog.Definitions() {
		for _, s := range d.Sources {
			if s.ID == id {
				source := s.New()
				// The old member-scope envelope did not change native payloads.
				if to != source.Schema() || from != to && from != 2 {
					return nil, nil, ErrVersion
				}
				state, err := source.Decode(raw, owner)
				return raw, state, notificationRoomError(err)
			}
		}
	}
	return nil, nil, fmt.Errorf("%w: saved notification %s/%s capability not selected", ErrVersion, id.Provider, id.Channel)
}

// Upgrade planning needs static validation and codecs, without account factories,
// source execution bindings, collectors or remote verification.
func (m *roomManager) initOfflinePlatform() {
	if m.platformCatalog == nil {
		m.platformCatalog = m.store.catalog
		if m.platformCatalog == nil {
			m.platformCatalog = emptyPlatformCatalog()
		}
	}
	m.connectionProviders = make(map[string]connectionProvider)
	for _, d := range m.platformCatalog.Definitions() {
		if c := d.Connection; c != nil {
			m.connectionProviders[d.Type.Provider] = staticConnectionProvider(c)
		}
	}
	m.notificationAdapters = notificationAdaptersFor(nil, m.platformCatalog)
	m.initPlatform()
}
