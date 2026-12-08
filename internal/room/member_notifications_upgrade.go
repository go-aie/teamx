package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/go-aie/teamx/internal/inputstream"

	"github.com/go-aie/teamx/internal/platform/notification"
)

const memberNotificationsJournal = "member-notifications-upgrade.json"
const larkSearchUpgradeJournal = "lark-search-upgrade.json"

func (m *roomManager) notificationUpgradeJournal() string {
	for _, d := range m.platformCatalog.Definitions() {
		for _, s := range d.Sources {
			if s.Application != nil && s.Application.Range != nil {
				if adapter, ok := m.notificationAdapters[s.ID]; ok {
					if u := m.platformCatalog.NotificationUpgrade(s.ID); u != nil {
						return u.Journal(adapter.Source.Schema())
					}
				}
			}
		}
	}

	return memberNotificationsJournal
}

type notificationEnvelope struct {
	notification.SourceID
	Schema int             `json:"schema"`
	State  json.RawMessage `json:"state"`
}

func checkMemberNotificationsUpgrade(root string) error {
	names, err := notificationUpgradeJournals(root)
	if err != nil {
		return err
	}
	for _, name := range names {
		var j platformUpgrade
		err := readLarkUpgradeJournal(filepath.Join(root, name), &j)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if j.Version != 1 || !j.Complete {
			return fmt.Errorf("%w: notification scope upgrade incomplete (%s); stop service and run teamx notifications upgrade --rooms-dir ROOT using the version that started the upgrade", ErrVersion, name)
		}
	}
	return nil
}

// Discover source-owned transactions even when that capability is not selected.
func notificationUpgradeJournals(root string) ([]string, error) {
	names := []string{memberNotificationsJournal, larkSearchUpgradeJournal}
	paths, err := filepath.Glob(filepath.Join(root, "*.notifications-upgrade.json"))
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		names = append(names, filepath.Base(path))
	}
	return names, nil
}

func (m *roomManager) sourceUpgradeTransactions() map[string]notification.SourceID {
	transactions := map[string]notification.SourceID{}
	for id, adapter := range m.notificationAdapters {
		if u := m.platformCatalog.NotificationUpgrade(id); u != nil && u.SourceOnly {
			transactions[u.Journal(adapter.Source.Schema())] = id
		}
	}
	return transactions
}

// Always plan and validate the whole tree before selecting the transaction's
// write set. This also checks unselected/invalid sources and cross-file identity.
func (m *roomManager) planNotificationTransaction(overrides map[string]json.RawMessage, source *notification.SourceID) (platformUpgrade, error) {
	j, err := m.planMemberNotificationsUpgrade(overrides)
	if err != nil {
		return j, err
	}
	files := j.Files[:0]
	for _, f := range j.Files {
		var wire notificationEnvelope
		_ = json.Unmarshal(f.Before, &wire)
		u := m.platformCatalog.NotificationUpgrade(wire.SourceID)
		if source != nil && wire.SourceID == *source || source == nil && (u == nil || !u.SourceOnly) {
			files = append(files, f)
		}
	}
	j.Files = files
	return j, nil
}

// Only this offline boundary decodes the old writable formats. Both providers'
// envelope versions advance, including directories containing only Lark.
func (m *roomManager) convertNotificationSource(owner RoomIdentity, path string, before json.RawMessage) (json.RawMessage, notification.State, error) {
	var wire notificationEnvelope
	if err := decodeNotificationJSON(before, &wire); err != nil {
		return nil, nil, err
	}
	adapter, ok := m.notificationAdapters[wire.SourceID]
	if !ok {
		return nil, nil, ErrVersion
	}
	raw, state, err := convertSavedNotification(m.platformCatalog, wire.SourceID, wire.State, wire.Schema, adapter.Source.Schema(), owner)
	if errors.Is(err, ErrVersion) {
		return nil, nil, err
	}
	retiredTarget := errors.Is(err, notification.ErrRetiredRoomTarget)
	if err != nil && !retiredTarget {
		return nil, nil, err
	}
	if state == nil {
		return nil, nil, ErrInvalid
	}
	meta := state.Metadata()
	if meta.Key.Source != wire.SourceID || filepath.Base(path) != wire.Provider+"."+wire.Channel+"."+meta.Key.SubscriptionID+".json" {
		return nil, nil, ErrInvalid
	}
	limits := notification.DefaultLimits()
	if int64(len(before)) > limits.Bytes || meta.Observed > limits.Observed || meta.Pending > limits.Inbox {
		return nil, nil, ErrCapacity
	}
	if retiredTarget {
		state = nil
	} else if !meta.Target.Valid() || state.Validate(owner) != nil {
		return nil, nil, ErrInvalid
	}
	if wire.Schema == adapter.Source.Schema() {
		return before, state, nil
	}
	wire.Schema, wire.State = adapter.Source.Schema(), raw
	after, err := json.Marshal(wire)
	if int64(len(after)) > limits.Bytes {
		return nil, nil, ErrCapacity
	}
	return after, state, err
}

func (m *roomManager) convertNotificationGroupSettings(owner RoomIdentity, before json.RawMessage, states []notification.State) (json.RawMessage, error) {
	g := m.notificationGroup()
	if g == nil {
		return nil, ErrVersion
	}
	after, err := g.Upgrade(owner, before, states)
	if errors.Is(err, inputstream.ErrVersion) {
		return nil, ErrVersion
	}
	return after, notificationRoomError(err)
}

func notificationBackupPath(path string, before json.RawMessage) string {
	var head struct {
		Schema int `json:"schema"`
	}
	_ = json.Unmarshal(before, &head)
	return fmt.Sprintf("%s.v%d.bak", path, head.Schema)
}

// overrides reconstructs the complete pre-upgrade view during interrupted
// commits. All candidates and cross-file identities are revalidated on recovery.
func (m *roomManager) planMemberNotificationsUpgrade(overrides map[string]json.RawMessage) (platformUpgrade, error) {
	j := platformUpgrade{Version: 1}
	platforms, err := m.platforms.Load()
	if err != nil {
		return j, err
	}
	ops, err := m.onboardingOperationsLocked()
	if err != nil {
		return j, err
	}
	for _, op := range ops {
		if !op.Cancelled && (!onboardingFinished(op.Notifications) || !onboardingFinished(op.Tool)) {
			return j, fmt.Errorf("%w: unfinished platform onboarding %s; finish or cancel with previous version", ErrConflict, op.ID)
		}
	}
	read := func(path string) (json.RawMessage, error) {
		rel, err := filepath.Rel(m.store.dir, path)
		if err != nil {
			return nil, err
		}
		if raw, ok := overrides[rel]; ok {
			return raw, nil
		}
		raw, err := readPrivateLarkSnapshot(path)
		if errors.Is(err, os.ErrNotExist) {
			return json.RawMessage("null"), nil
		}
		if err == nil && string(raw) == "null" {
			return nil, ErrInvalid
		}
		return raw, err
	}
	add := func(path string, before, after json.RawMessage) error {
		if equalPlatformJSON(before, after) {
			return nil
		}
		if raw, err := readPrivateLarkSnapshot(notificationBackupPath(path, before)); err == nil {
			if !equalPlatformJSON(raw, before) {
				return ErrConflict
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		rel, err := filepath.Rel(m.store.dir, path)
		if err != nil {
			return err
		}
		j.Files = append(j.Files, platformFileChange{Path: rel, Before: before, After: after})
		return nil
	}
	for _, room := range m.index.Rooms {
		if room.Status != "ready" {
			continue
		}
		owner := room.RoomIdentity
		roomPath := m.roomDir(owner.RoomID)
		// Validate ancestors even for a Room with no source snapshots.
		for _, dir := range []string{filepath.Join(m.store.dir, "rooms"), roomPath} {
			info, e := os.Lstat(dir)
			if e != nil {
				return j, e
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
				return j, ErrInvalid
			}
		}
		dir := filepath.Join(roomPath, "notifications")
		entries, e := os.ReadDir(dir)
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return j, e
		}
		if e == nil {
			if err := validateLarkUpgradeDirectories(m.store.dir, owner.RoomID); err != nil {
				return j, err
			}
		}
		var states []notification.State
		type sourcePlatform struct {
			Source   notification.SourceID
			Platform string
		}
		formats := map[sourcePlatform]struct {
			Count  int
			Legacy bool
		}{}
		scopes := map[struct {
			Source           notification.SourceID
			Platform, Target string
		}]notification.Metadata{}
		// Membership identifies the receiver even across channels and platforms.
		agents := map[string]string{}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			before, err := read(path)
			if err != nil {
				return j, err
			}
			after, state, err := m.convertNotificationSource(owner, path, before)
			if err != nil {
				return j, fmt.Errorf("Room %s %s: %w", owner.RoomID, entry.Name(), err)
			}
			if state == nil {
				if err := add(path, before, after); err != nil {
					return j, err
				}
				continue
			}
			meta := state.Metadata()
			if agent, ok := agents[meta.Target.MembershipID]; ok && agent != meta.Target.AgentID {
				return j, ErrIdentity
			}
			agents[meta.Target.MembershipID] = meta.Target.AgentID
			if !meta.Retired {
				var envelope notificationEnvelope
				if decodeNotificationJSON(before, &envelope) != nil {
					return j, ErrInvalid
				}
				slot := sourcePlatform{meta.Key.Source, meta.PlatformID}
				format := formats[slot]
				format.Count++
				u := m.platformCatalog.NotificationUpgrade(meta.Key.Source)
				format.Legacy = format.Legacy || envelope.Schema < 3 && (u == nil || !u.SourceOnly)
				if format.Legacy && format.Count > 1 {
					return j, fmt.Errorf("%w: Room %s platform %s has duplicate legacy %s subscriptions", ErrConflict, owner.RoomID, meta.PlatformID, meta.Key.Source.Channel)
				}
				formats[slot] = format
				key := struct {
					Source           notification.SourceID
					Platform, Target string
				}{meta.Key.Source, meta.PlatformID, meta.Target.ScopeKey()}
				if _, ok := scopes[key]; ok {
					return j, ErrConflict
				}
				scopes[key] = meta
			}
			states = append(states, state)
			if err := add(path, before, after); err != nil {
				return j, err
			}
		}
		entries, scanErr := os.ReadDir(m.roomDir(owner.RoomID))
		if scanErr != nil {
			return j, scanErr
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), "-notifications.json") {
				continue
			}
			g := m.notificationGroup()
			if g == nil || g.File != entry.Name() {
				return j, fmt.Errorf("%w: saved notification settings capability unavailable", ErrVersion)
			}
		}
		if m.notificationGroup() != nil {
			path := m.notificationGroupPath(owner)
			before, err := read(path)
			if err != nil {
				return j, err
			}
			if int64(len(before)) > maxGroupConfigBytes {
				return j, ErrCapacity
			}

			after, err := m.convertNotificationGroupSettings(owner, before, states)
			if err != nil {
				return j, err
			}
			if int64(len(after)) > maxGroupConfigBytes {
				return j, ErrCapacity
			}
			if string(after) != "null" {
				var settings notificationGroupFile
				if err := decodeNotificationJSON(after, &settings); err != nil {
					return j, err
				}
				for _, records := range settings.Platforms {
					for _, record := range records {
						t := record.Config.Target
						if t.RetiredRoom() {
							continue
						}
						if agent, ok := agents[t.MembershipID]; ok && agent != t.AgentID {
							return j, ErrIdentity
						}
						agents[t.MembershipID] = t.AgentID
					}
				}
			}
			for _, state := range states {
				meta := state.Metadata()
				if meta.Key.Source.Provider != m.notificationGroup().Provider || meta.Retired {
					continue
				}
				generation, generationErr := m.notificationGroup().Generation(state)
				if generationErr != nil {
					return j, notificationRoomError(generationErr)
				}

				for _, platform := range platforms.Platforms {
					if platform.ID == meta.PlatformID && platform.Generation != generation {
						return j, fmt.Errorf("%w: Room %s platform %s subscription %s has an unapplied account generation; finish applying with previous version", ErrConflict, owner.RoomID, meta.PlatformID, meta.Key.SubscriptionID)
					}
				}
			}

			if err := add(path, before, after); err != nil {
				return j, err
			}
		}
	}
	sort.Slice(j.Files, func(i, k int) bool { return j.Files[i].Path < j.Files[k].Path })
	return j, nil
}

func (m *roomManager) upgradeMemberNotificationsLocked() (int, error) {
	transactions := m.sourceUpgradeTransactions()
	names, err := notificationUpgradeJournals(m.store.dir)
	if err != nil {
		return 0, err
	}
	overrides := map[string]json.RawMessage{}
	pending := map[string]platformUpgrade{}
	completed := map[string]platformUpgrade{}
	for _, name := range names {
		var prior platformUpgrade
		err := readLarkUpgradeJournal(filepath.Join(m.store.dir, name), &prior)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if prior.Version != 1 {
			return 0, ErrVersion
		}
		if prior.Complete {
			completed[name] = prior
			continue
		}
		if _, ok := transactions[name]; !ok && name != m.notificationUpgradeJournal() {
			return 0, fmt.Errorf("%w: restore the source capabilities that started %s", ErrVersion, name)
		}
		pending[name] = prior
		for _, f := range prior.Files {
			if _, exists := overrides[f.Path]; exists {
				return 0, ErrInvalid
			}
			overrides[f.Path] = f.Before
		}
	}
	if _, err := m.planMemberNotificationsUpgrade(overrides); err != nil {
		return 0, err
	}
	for name, j := range pending {
		var source *notification.SourceID
		if id, ok := transactions[name]; ok {
			source = &id
		}
		if err := m.validateNotificationTransaction(j, source); err != nil {
			return 0, err
		}
	}
	// Completed journals are immutable recovery evidence. Detect conflicts for
	// every selected transaction before another transaction can write anything.
	selected := map[string]*notification.SourceID{m.notificationUpgradeJournal(): nil}
	for name, id := range transactions {
		selected[name] = &id
	}
	for name, source := range selected {
		if prior, ok := completed[name]; ok {
			next, err := m.planNotificationTransaction(overrides, source)
			if err != nil {
				return 0, err
			}
			if len(next.Files) > 0 && !reflect.DeepEqual(prior.Files, next.Files) {
				return 0, ErrConflict
			}
		}
	}
	// Finish a journal produced by the historical Lark upgrader before
	// constructing the new whole-directory transaction. New upgrades never
	// create a separate schema-2 transaction.
	var legacy platformUpgrade
	if err := readLarkUpgradeJournal(filepath.Join(m.store.dir, larkUpgradeJournal), &legacy); err == nil {
		if legacy.Version != 1 {
			return 0, ErrVersion
		}
		if !legacy.Complete {
			// Missing capabilities elsewhere in the same root must not be
			// discovered after publishing part of the historical transaction.
			if _, err := m.planMemberNotificationsUpgrade(nil); err != nil {
				return 0, err
			}
			id, spec, selected := m.platformCatalog.LegacyNotificationUpgrade()
			if !selected {
				return 0, ErrVersion
			}
			if err := commitLegacyNotificationUpgrade(m.store, id, *spec, legacy); err != nil {
				return 0, err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}

	count, err := m.upgradeNotificationTransaction(m.notificationUpgradeJournal(), nil)
	if err != nil {
		return count, err
	}
	ordered := make([]string, 0, len(transactions))
	for name := range transactions {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	for _, name := range ordered {
		id := transactions[name]
		n, err := m.upgradeNotificationTransaction(name, &id)
		count += n
		if err != nil {
			return count, err
		}
	}
	return count, nil
}

func (m *roomManager) upgradeNotificationTransaction(name string, source *notification.SourceID) (int, error) {
	path := filepath.Join(m.store.dir, name)

	var prior platformUpgrade
	err := readLarkUpgradeJournal(path, &prior)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if err == nil && prior.Version != 1 {
		return 0, ErrVersion
	}
	if err == nil && !prior.Complete {
		return len(prior.Files), m.commitNotificationTransaction(prior, name, source)
	}
	next, err := m.planNotificationTransaction(nil, source)
	if err != nil {
		return 0, err
	}
	if len(next.Files) == 0 {
		return 0, nil
	}
	if prior.Complete && !reflect.DeepEqual(prior.Files, next.Files) {
		return 0, ErrConflict
	}
	if err := m.store.save(path, next, platformUpgradeLimit); err != nil {
		return 0, err
	}
	return len(next.Files), m.commitNotificationTransaction(next, name, source)
}

func (m *roomManager) commitMemberNotificationsUpgrade(j platformUpgrade) error {
	return m.commitNotificationTransaction(j, m.notificationUpgradeJournal(), nil)
}

func (m *roomManager) validateNotificationTransaction(j platformUpgrade, source *notification.SourceID) error {
	if j.Version != 1 || j.Complete || len(j.Files) == 0 {
		return ErrInvalid
	}
	overrides := map[string]json.RawMessage{}
	for _, f := range j.Files {
		parts := strings.Split(filepath.ToSlash(f.Path), "/")
		if len(parts) < 3 || len(parts) > 4 || parts[0] != "rooms" || !safeMembershipID(parts[1]) || filepath.Clean(f.Path) != f.Path {
			return ErrInvalid
		}
		if len(parts) == 3 && (m.notificationGroup() == nil || parts[2] != m.notificationGroup().File) || len(parts) == 4 && (parts[2] != "notifications" || !strings.HasSuffix(parts[3], ".json")) {
			return ErrInvalid
		}
		if _, ok := overrides[f.Path]; ok {
			return ErrInvalid
		}
		overrides[f.Path] = f.Before
		path := filepath.Join(m.store.dir, f.Path)
		raw, err := readPrivateLarkSnapshot(path)
		if errors.Is(err, os.ErrNotExist) && string(f.Before) == "null" {
			raw = f.Before
		} else if err != nil {
			return err
		}
		if !equalPlatformJSON(raw, f.Before) && !equalPlatformJSON(raw, f.After) {
			return ErrConflict
		}
	}
	expected, err := m.planNotificationTransaction(overrides, source)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(j, expected) {
		return ErrInvalid
	}
	return nil
}

func (m *roomManager) commitNotificationTransaction(j platformUpgrade, name string, source *notification.SourceID) error {
	if err := m.validateNotificationTransaction(j, source); err != nil {
		return err
	}
	// Write the entire backup set before replacing any original. The journal is
	// durable already; unknown writes latch the store and startup blocks until resume.
	for _, f := range j.Files {
		path := notificationBackupPath(filepath.Join(m.store.dir, f.Path), f.Before)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			if err := m.store.save(path, f.Before, platformUpgradeLimit); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	for _, f := range j.Files {
		if err := m.store.save(filepath.Join(m.store.dir, f.Path), f.After, platformUpgradeLimit); err != nil {
			return err
		}
	}
	j.Complete = true
	return m.store.save(filepath.Join(m.store.dir, name), j, platformUpgradeLimit)
}
