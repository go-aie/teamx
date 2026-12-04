package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/platform/notification"
)

const larkUpgradeJournal = "lark-notifications-upgrade.json"

func checkLarkNotificationUpgrade(root string) error {
	var j platformUpgrade
	err := readLarkUpgradeJournal(filepath.Join(root, larkUpgradeJournal), &j)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if j.Version != 1 || !j.Complete {
		return fmt.Errorf("%w: Lark notification upgrade incomplete; stop service and run teamx notifications upgrade-lark --rooms-dir ROOT", ErrVersion)
	}
	return nil
}

func readLarkUpgradeJournal(path string, j *platformUpgrade) error {
	raw, err := readPrivateLarkSnapshot(path)
	if err != nil {
		return err
	}
	return decodeNotificationJSON(raw, j)
}
func readPrivateLarkSnapshot(path string) (json.RawMessage, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > platformUpgradeLimit {
		return nil, ErrInvalid
	}
	var b json.RawMessage
	err = readSnapshot(path, &b, platformUpgradeLimit)
	return b, err
}
func commitLegacyNotificationUpgrade(s *Store, source notification.SourceID, spec platforms.LegacyNotificationUpgrade, j platformUpgrade) error {
	// Preflight every path and preimage before writing any backup or candidate.
	if j.Version != 1 || j.Complete || len(j.Files) == 0 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, f := range j.Files {
		parts := strings.Split(filepath.ToSlash(f.Path), "/")
		if len(parts) != 4 || parts[0] != "rooms" || !safeMembershipID(parts[1]) || parts[2] != "notifications" || !strings.HasPrefix(parts[3], source.Provider+"."+source.Channel+".") || !strings.HasSuffix(parts[3], ".json") || seen[f.Path] {
			return ErrInvalid
		}
		// Recovery evidence must describe an actual, deterministic schema-1
		// conversion, rather than arbitrary replacement JSON.
		var before, after struct {
			notification.SourceID
			Schema int             `json:"schema"`
			State  json.RawMessage `json:"state"`
		}
		if decodeNotificationJSON(f.Before, &before) != nil || decodeNotificationJSON(f.After, &after) != nil || before.SourceID != source || after.SourceID != source || before.Schema != spec.From || after.Schema != spec.To {
			return ErrInvalid
		}
		var owner RoomIdentity
		if json.Unmarshal(after.State, &owner) != nil || owner.RoomID != parts[1] {
			return ErrInvalid
		}
		state, err := s.decodeLegacyNotificationState(source, spec.To, after.State, owner)
		if err != nil {
			return err
		}
		if parts[3] != source.Provider+"."+source.Channel+"."+state.Metadata().Key.SubscriptionID+".json" {
			return ErrInvalid
		}
		candidate, _, err := convertSavedNotification(s.catalog, source, before.State, spec.From, spec.To, owner)
		if err != nil || !equalPlatformJSON(candidate, after.State) {
			return ErrInvalid
		}
		seen[f.Path] = true
		path := filepath.Join(s.dir, f.Path)
		if err := validateLarkUpgradeDirectories(s.dir, parts[1]); err != nil {
			return err
		}
		b, e := readPrivateLarkSnapshot(path)
		if e != nil {
			return e
		}
		if !equalPlatformJSON(b, f.Before) && !equalPlatformJSON(b, f.After) {
			return ErrConflict
		}
		if b, e := readPrivateLarkSnapshot(path + fmt.Sprintf(".v%d.bak", spec.From)); e == nil {
			if !equalPlatformJSON(b, f.Before) {
				return ErrConflict
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	for _, f := range j.Files {
		path := filepath.Join(s.dir, f.Path)
		if _, e := os.Lstat(path + fmt.Sprintf(".v%d.bak", spec.From)); errors.Is(e, os.ErrNotExist) {
			if e = s.save(path+fmt.Sprintf(".v%d.bak", spec.From), f.Before, platformUpgradeLimit); e != nil {
				return e
			}
		} else if e != nil {
			return e
		}
	}
	for _, f := range j.Files {
		if err := s.save(filepath.Join(s.dir, f.Path), f.After, platformUpgradeLimit); err != nil {
			return err
		}
	}
	j.Complete = true
	return s.save(filepath.Join(s.dir, spec.Journal), j, platformUpgradeLimit)
}

func validateLarkUpgradeDirectories(root, roomID string) error {
	room := filepath.Join(root, "rooms", roomID)
	for _, dir := range []string{filepath.Join(root, "rooms"), room, filepath.Join(room, "notifications")} {
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return ErrInvalid
		}
	}
	return nil
}

func (s *Store) decodeLegacyNotificationState(source notification.SourceID, schema int, raw []byte, owner RoomIdentity) (notification.State, error) {
	_, state, err := convertSavedNotification(s.catalog, source, raw, schema, schema, owner)
	if err != nil {
		return nil, err
	}
	limits := notification.DefaultLimits()
	meta := state.Metadata()
	if int64(len(raw)) > limits.Bytes || meta.Observed > limits.Observed || meta.Pending > limits.Inbox {
		return nil, ErrCapacity
	}
	return state, nil
}
