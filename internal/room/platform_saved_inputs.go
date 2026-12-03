package room

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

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

// The shared project Inbox uses the same selected codec as private GitLab
// inputs. Holding the immutable capability in its view keeps every local
// reader on the codec that validated that repository.
func (s *Store) sharedInputCapability() (*notification.InputCapability, error) {
	c := s.notificationCapabilities("gitlab").Input
	if c == nil || c.Codec == nil || c.DecodeStoredInput == nil || c.EncodeStoredInput == nil {
		return nil, fmt.Errorf("%w: shared project Inbox requires gitlab/events input codec", inputstream.ErrVersion)
	}
	d := c.Codec.Descriptor()
	if d.Provider != "gitlab" || !slices.Contains(d.Channels, "events") {
		return nil, fmt.Errorf("%w: shared project Inbox requires gitlab/events input codec", inputstream.ErrVersion)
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
