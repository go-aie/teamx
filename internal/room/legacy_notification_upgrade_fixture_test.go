package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-aie/teamx/internal/platform/notification"
	"os"
	"path/filepath"
	"strings"
)

var legacyConversationSource = notification.SourceID{Provider: "lark", Channel: "messages"}

func (m *roomManager) upgradeLarkNotificationsLocked() (int, error) {
	journal := filepath.Join(m.store.dir, larkUpgradeJournal)
	var j platformUpgrade
	err := readLarkUpgradeJournal(journal, &j)
	if err == nil {
		if j.Version != 1 {
			return 0, ErrVersion
		}
		if !j.Complete {
			return len(j.Files), commitLarkNotificationUpgrade(m.store, j)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	j = platformUpgrade{Version: 1}
	active := map[string]bool{}
	for _, room := range m.index.Rooms {
		if room.Status != "ready" {
			continue
		}
		dir := filepath.Join(m.roomDir(room.RoomID), "notifications")
		info, e := os.Lstat(dir)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return 0, e
		}
		if !info.IsDir() {
			return 0, ErrInvalid
		}
		if err := validateLarkUpgradeDirectories(m.store.dir, room.RoomID); err != nil {
			return 0, err
		}
		entries, e := os.ReadDir(dir)
		if e != nil {
			return 0, e
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), "lark.messages.") || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			before, e := readPrivateLarkSnapshot(path)
			if e != nil {
				return 0, e
			}
			if int64(len(before)) > notification.DefaultLimits().Bytes {
				return 0, ErrCapacity
			}
			var wire struct {
				notification.SourceID
				Schema int             `json:"schema"`
				State  json.RawMessage `json:"state"`
			}
			if decodeNotificationJSON(before, &wire) != nil || wire.SourceID != legacyConversationSource {
				return 0, ErrInvalid
			}
			if wire.Schema == 2 || wire.Schema == 3 {
				state, e := m.store.decodeLarkUpgradeState(wire.State, room.RoomIdentity)
				if e != nil {
					return 0, e
				}
				if !state.Metadata().Retired {
					key := room.RoomInstance + "/" + state.Metadata().PlatformID + "/" + state.Metadata().Target.ScopeKey()
					if active[key] {
						return 0, ErrConflict
					}
					active[key] = true
				}
				if entry.Name() != "lark.messages."+state.Metadata().Key.SubscriptionID+".json" {
					return 0, ErrInvalid
				}
				continue
			}
			if wire.Schema != 1 {
				return 0, ErrVersion
			}
			wire.State, _, e = convertSavedNotification(m.store.catalog, legacyConversationSource, wire.State, 1, 2, room.RoomIdentity)
			if e != nil {
				return 0, fmt.Errorf("Room %s, %s: %w", room.RoomID, entry.Name(), e)
			}
			state, e := m.store.decodeLarkUpgradeState(wire.State, room.RoomIdentity)
			if e != nil || entry.Name() != "lark.messages."+state.Metadata().Key.SubscriptionID+".json" {
				return 0, ErrInvalid
			}
			if !state.Metadata().Retired {
				key := room.RoomInstance + "/" + state.Metadata().PlatformID + "/" + state.Metadata().Target.ScopeKey()
				if active[key] {
					return 0, ErrConflict
				}
				active[key] = true
			}
			wire.Schema = 2
			after, e := json.Marshal(wire)
			if e != nil {
				return 0, e
			}
			if int64(len(after)) > notification.DefaultLimits().Bytes {
				return 0, ErrCapacity
			}
			if backup, e := readPrivateLarkSnapshot(path + ".v1.bak"); e == nil {
				if !equalPlatformJSON(backup, before) {
					return 0, ErrConflict
				}
			} else if !errors.Is(e, os.ErrNotExist) {
				return 0, e
			}
			rel, e := filepath.Rel(m.store.dir, path)
			if e != nil {
				return 0, e
			}
			j.Files = append(j.Files, platformFileChange{Path: rel, Before: before, After: after})
		}
	}
	if len(j.Files) == 0 {
		return 0, nil
	}
	// A completed journal is immutable recovery evidence. New legacy files must
	// be handled from a consistent full backup, not overwrite that evidence.
	if _, e := os.Lstat(journal); e == nil {
		return 0, ErrConflict
	} else if !errors.Is(e, os.ErrNotExist) {
		return 0, e
	}
	if err := m.store.save(journal, j, platformUpgradeLimit); err != nil {
		return 0, err
	}
	return len(j.Files), commitLarkNotificationUpgrade(m.store, j)
}
func commitLarkNotificationUpgrade(s *Store, j platformUpgrade) error {
	id, spec, ok := s.catalog.LegacyNotificationUpgrade()
	if !ok {
		return ErrVersion
	}
	return commitLegacyNotificationUpgrade(s, id, *spec, j)
}
func (s *Store) decodeLarkUpgradeState(raw []byte, owner RoomIdentity) (notification.State, error) {
	return s.decodeLegacyNotificationState(legacyConversationSource, 2, raw, owner)
}
