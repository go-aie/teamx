//go:build darwin || linux

package room

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/delivery"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// The inspector uses the target executable's catalog. This also runs for
// archived Spaces, before any manager can recover journals or open writers.
func checkMigrationSpaces(r serviceRegistration, catalog *platforms.Catalog) ([]string, error) {
	if catalog == nil {
		return nil, errors.New("missing target platform catalog")
	}
	var providers []string
	for _, d := range catalog.Types().Types() {
		providers = append(providers, d.Provider)
	}
	slices.Sort(providers)
	_, err := inspectServiceReleases(r, func(home, data string, space SpaceRecord) error {
		if err := servicePhysicalDirectory(home); err != nil {
			return err
		}
		if space.ID != "" && space.Roots.Data != data {
			return fmt.Errorf("Space %s: registered data directory differs from %s", space.ID, data)
		}
		if err := servicePhysicalDirectory(data); err != nil {
			if errors.Is(err, os.ErrNotExist) && space.ID == "" && home == r.Home {
				return nil // A multi-user deployment need not have a personal Room store.
			}
			return err
		}
		if err := checkMigrationPlatforms(data, catalog); err != nil {
			return fmt.Errorf("Space %s (%s) %s: %w；请核对读取权限、平台连接和成员授权，仍需 Scion 时选择 --profile opencsg，保留原数据", space.ID, space.Status, data, err)
		}
		return nil
	})
	return providers, err
}

func checkMigrationPlatforms(root string, catalog *platforms.Catalog) error {
	if err := checkPlatformUpgrade(root); err != nil {
		return err
	}
	// Registry.Load owns schema, credential and authorization validation.
	path := filepath.Join(root, "platform-connections.json")
	reader := offlinePlatformRegistry(catalog, registry.Store{Path: path, Check: func(write bool) error {
		if write {
			return ErrInvalid
		}
		return nil
	}})
	if _, err := reader.Load(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	m := &roomManager{store: &Store{dir: root, catalog: catalog}, platformCatalog: catalog}
	if err := readSnapshot(m.indexPath(), &m.index, maxRoomsFileBytes); err == nil {
		if err := m.checkSavedPlatformCapabilities(false); err != nil {
			return fmt.Errorf("rooms.json: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// A standalone Room has no index. Its input partitions require the same
	// checks as those of published Rooms in a multi-Room store.
	var single RoomSnapshot
	if err := readSnapshot(filepath.Join(root, "room.json"), &single, maxRoomFileBytes); err == nil {
		if err := single.validateRoomHeader(); err != nil {
			return err
		}
		if err := m.checkSavedNotificationSettings(root); err != nil {
			return err
		}
		s := &Store{dir: root, roomID: single.RoomID, instance: single.RoomInstance, catalog: catalog}
		if err := s.checkSavedPlatformCapabilities(single); err != nil {
			return fmt.Errorf("room.json: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Inspect only TeamX-owned snapshots. Never walk repositories, uploaded
	// resources, DSH histories or arbitrary JSON in a workspace.
	var missing []string
	for _, provider := range delivery.DefaultComposition().Platforms {
		if _, ok := catalog.Types().LookupType(provider); !ok {
			missing = append(missing, provider)
		}
	}
	return filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		p := strings.Split(filepath.ToSlash(rel), "/")
		switch p[0] {
		case "room.json", "room-config.json", "tool-bindings.json", "agents", "notifications", "inboxes", "collaboration", "collaboration.json":
			rel = filepath.Join("rooms", "standalone", rel)
			p = strings.Split(filepath.ToSlash(rel), "/")
		}
		managed := platformSnapshotDirectory(rel)
		switch p[0] {
		case "platform-member", "platform-onboarding", "platform-connect", "platform-connect-notifications", "platform-selections", "platform-selection-notifications", "collaboration-startups":
			managed = true
		case "rooms":
			if len(p) >= 3 && p[2] == "collaboration" {
				managed = true
			}
		}
		snapshot := platformSnapshotPath(rel, catalog) || managed && strings.HasSuffix(name, ".json") ||
			len(p) == 3 && p[0] == "rooms" && (p[2] == "collaboration.json" || strings.HasSuffix(name, "-notifications.json"))
		if d.Type()&os.ModeSymlink != 0 && (managed || snapshot) {
			return fmt.Errorf("cannot inspect linked platform metadata %s", name)
		}
		if d.IsDir() {
			if !managed {
				return fs.SkipDir
			}
			return nil
		}
		if !snapshot {
			return nil
		}
		// The saved-input reader owns action receipts. Completed actions and
		// their targets remain readable without an execution capability.
		if len(p) > 5 && p[0] == "rooms" && p[2] == "agents" && p[4] == "actions" {
			return nil
		}
		limit := maxRoomsFileBytes
		if d.Name() == "room.json" {
			limit = maxRoomFileBytes
		}
		var state any
		if err := readSnapshot(name, &state, limit); err != nil {
			return err
		}
		if provider := unavailablePlatformReference(state, missing); provider != "" {
			return fmt.Errorf("%s requires unavailable platform %s", name, provider)
		}
		return nil
	})
}

// Match structured identities and grants, never free text or serialized
// message payloads. Local tasks and other non-platform providers are unrelated.
func unavailablePlatformReference(v any, missing []string) string {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			switch k {
			case "body", "text", "content", "tool_env", "resources", "instructions", "message", "opening_message":
				continue
			case "provider", "tool", "kind":
				if value, ok := child.(string); ok && slices.Contains(missing, value) {
					return value
				}
			case "scion_notification_config":
				if child != nil && slices.Contains(missing, "scion") {
					return "scion"
				}
			}
			if value := unavailablePlatformReference(child, missing); value != "" {
				return value
			}
		}
	case []any:
		for _, child := range x {
			if value := unavailablePlatformReference(child, missing); value != "" {
				return value
			}
		}
	}
	return ""
}
