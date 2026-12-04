package room

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// Preflight all persisted Rooms before manager recovery writes. Reuse the
// Store's pure check without opening a writer or requiring current config
// schema: historical configuration still goes through its original upgrade.
func (m *roomManager) checkSavedPlatformCapabilities(allowUpgrade bool) error {
	if m.index.Version != roomsIndexVersion || m.index.Rooms == nil || len(m.index.Rooms) > maxRooms {
		return ErrVersion
	}
	for _, entry := range m.index.Rooms {
		if entry.Status != "ready" {
			continue
		}
		if !safeMembershipID(entry.RoomID) || !validText(entry.RoomInstance) {
			return ErrIdentity
		}
		dir := m.roomDir(entry.RoomID)
		if err := m.checkSavedNotificationSettings(dir); err != nil {
			return err
		}
		s := &Store{dir: dir, roomID: entry.RoomID, instance: entry.RoomInstance, catalog: m.platformCatalog}
		snapshot, err := readPublishedRoom(dir, entry.RoomIdentity)
		if err != nil {
			// An existing conversion fence is resumed by the original upgrade
			// owner. Ordinary authoritative Rooms are always checked, including
			// startup paths that also enable automatic legacy conversion.
			if allowUpgrade {
				u := inputUpgrade{store: s}
				if _, marker, markerErr := u.readRoomHeader(); markerErr == nil && marker != nil && marker.RoomIdentity == entry.RoomIdentity {
					continue
				}
			}
			return err
		}
		if err := s.checkSavedPlatformCapabilities(snapshot); err != nil {
			return err
		}
	}
	return nil
}

// Shared readers retain the exact selected codec that opened this repository.
func (s *Store) sharedInputCapability() (*notification.InputCapability, error) {
	id, _, ok := s.catalog.SharedProjectInput()
	if !ok {
		return nil, fmt.Errorf("%w: shared project Inbox source unavailable", inputstream.ErrVersion)
	}
	c := s.notificationCapabilities(id.Provider).Input
	if c == nil || c.Codec == nil || c.DecodeStoredInput == nil || c.EncodeStoredInput == nil {
		return nil, fmt.Errorf("%w: shared project Inbox input codec unavailable", inputstream.ErrVersion)
	}
	return c, nil
}

// Run under the original directory lock before cleanup, recovery, actors or
// remote dependencies. Repository owns all format and native evidence checks.
func (s *Store) checkSavedPlatformCapabilities(state RoomSnapshot) error {
	if err := s.checkReferenceRoom(state); err != nil {
		return err
	}
	if state.InputLog == nil {
		return nil // Legacy conversion keeps its existing preflight and journal.
	}
	codecs, err := inputStorageCodecs(notificationAdaptersFor(nil, s.catalog), s.notificationCapabilities)
	if err != nil {
		return err
	}
	// Include retired members and a reserved delivery without a published root.
	members := map[string]bool{}
	for _, name := range []string{"agents", "inboxes"} {
		entries, err := os.ReadDir(filepath.Join(s.dir, name))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		for _, e := range entries {
			if e.IsDir() {
				members[e.Name()] = true
			}
		}
	}
	for member := range members {
		m := inputstream.Member{RoomID: state.RoomID, RoomInstance: state.RoomInstance, MembershipID: member}
		if err := inputstream.CheckRepository(s.dir, m, codecs); err != nil {
			return fmt.Errorf("member %s saved inputs: %w", member, err)
		}
	}
	inbox := sharedInboxIdentity(state.RoomIdentity)
	shared, err := os.ReadDir(filepath.Join(s.dir, "shared-inboxes"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(shared) == 0 {
		return nil
	}
	for _, entry := range shared {
		if !entry.IsDir() || entry.Name() != inbox.ID {
			return fmt.Errorf("%w: unsupported shared Inbox %s", inputstream.ErrVersion, entry.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(s.dir, "shared-inboxes", inbox.ID, "partition.json")); err != nil {
		return fmt.Errorf("%w: shared Inbox partition: %w", inputstream.ErrCorrupt, err)
	}
	c, err := s.sharedInputCapability()
	if err != nil {
		return err
	}
	return inputstream.CheckSharedRepository(s.dir, inbox, "project-events", c.Codec)
}

func (m *roomManager) checkSavedNotificationSettings(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), "-notifications.json") {
			continue
		}
		g := m.notificationGroup()
		if g == nil || g.File != e.Name() {
			return fmt.Errorf("%w: saved notification settings capability unavailable", ErrVersion)
		}
	}
	return nil
}
