package gitlab

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"io"
	"reflect"
	"sort"
)

type RoomIdentity = platform.RoomIdentity

const groupSettingsSchema = 4

type groupSettingsFile struct {
	RoomIdentity
	Schema    int                              `json:"schema"`
	Platforms map[string][]groupSettingsRecord `json:"platforms"`
}
type groupSettingsRecord struct {
	RoomIdentity
	Schema         int                         `json:"schema"`
	Version        uint64                      `json:"version"`
	Config         settings.NotificationConfig `json:"config"`
	Errors         map[string]string           `json:"errors,omitempty"`
	BackfillLocked bool                        `json:"backfill_locked,omitempty"`
}
type groupSettingsScope struct{ PlatformID, Target string }

func groupSettingsScopeFor(id string, t notification.Target) groupSettingsScope {
	return groupSettingsScope{id, t.ScopeKey()}
}
func decodeNotificationJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return notification.ErrInvalid
	}
	return nil
}
func inspectNativeNotification[T any](s notification.State) (T, bool) {
	var zero T
	v, ok := notificationApplication(s.Metadata().Key.Source).Inspect(platforms.NotificationNative(s))
	if !ok {
		return zero, false
	}
	out, ok := v.(T)
	return out, ok
}
func legacyGroupRecord(owner RoomIdentity, id string, states []notification.State) (groupSettingsRecord, error) {
	cfg := settings.NotificationConfig{Enabled: true, PlatformID: id, IntervalSeconds: settings.DefaultIntervalSeconds}
	found := false
	for _, state := range states {
		meta := state.Metadata()
		if meta.Key.Source.Provider != "gitlab" || meta.PlatformID != id || meta.Retired {
			continue
		}
		var target notification.Target
		var interval, backfill int
		var start = cfg.BackfillStart
		switch meta.Key.Source {
		case settings.EventsSourceID:
			s, ok := inspectNativeNotification[settings.EventsSubscription](state)
			if !ok {
				return groupSettingsRecord{}, inputstream.ErrVersion
			}
			cfg.Events = settings.EventSettingsFrom(s.Config)
			target, interval, backfill, start = meta.Target, s.Config.IntervalSeconds, s.Config.BackfillSeconds, s.Config.BackfillStart
		case settings.TodosSourceID:
			s, ok := inspectNativeNotification[settings.TodosSubscription](state)
			if !ok {
				return groupSettingsRecord{}, inputstream.ErrVersion
			}
			cfg.Todos = settings.TodoSettingsFrom(s.Config)
			target, interval, backfill, start = meta.Target, s.Config.IntervalSeconds, s.Config.BackfillSeconds, s.Config.BackfillStart
		default:
			return groupSettingsRecord{}, notification.ErrInvalid
		}
		if found && (cfg.Target != target || cfg.IntervalSeconds != interval || cfg.BackfillSeconds != backfill || !cfg.BackfillStart.Equal(start)) {
			return groupSettingsRecord{}, fmt.Errorf("%w: Room %s platform %s has incompatible channel target, interval or reception start", notification.ErrConflict, owner.RoomID, id)
		}
		cfg.Target, cfg.IntervalSeconds, cfg.BackfillSeconds, cfg.BackfillStart = target, interval, backfill, start
		found = true
	}
	normalized, err := settings.NormalizeNotificationConfig(cfg)
	if err != nil || !found {
		return groupSettingsRecord{}, notification.ErrInvalid
	}
	return groupSettingsRecord{RoomIdentity: owner, Schema: groupSettingsSchema, Version: 1, Config: normalized, BackfillLocked: true}, nil
}

func upgradeGroupSettings(owner RoomIdentity, before json.RawMessage, states []notification.State) (json.RawMessage, error) {
	next := groupSettingsFile{RoomIdentity: owner, Schema: groupSettingsSchema, Platforms: map[string][]groupSettingsRecord{}}
	var head struct {
		Schema int `json:"schema"`
	}
	absent := string(before) == "null"
	if !absent && json.Unmarshal(before, &head) != nil {
		return nil, notification.ErrInvalid
	}
	switch head.Schema {
	case groupSettingsSchema:
		if decodeNotificationJSON(before, &next) != nil {
			return nil, notification.ErrInvalid
		}
		if err := validateGroupSettingsFile(owner, next); err != nil {
			return nil, err
		}
		return before, nil
	case 3:
		var old struct {
			RoomIdentity
			Schema    int                            `json:"schema"`
			Platforms map[string]groupSettingsRecord `json:"platforms"`
		}
		if decodeNotificationJSON(before, &old) != nil || old.RoomIdentity != owner || old.Platforms == nil {
			return nil, notification.ErrInvalid
		}
		for id, record := range old.Platforms {
			if record.Schema != 3 || record.Config.PlatformID != id {
				return nil, notification.ErrInvalid
			}
			if record.Config.Target.RetiredRoom() {
				continue
			}
			record.Schema = groupSettingsSchema
			next.Platforms[id] = []groupSettingsRecord{record}
		}
	case 2:
		var record groupSettingsRecord
		if decodeNotificationJSON(before, &record) != nil {
			return nil, notification.ErrInvalid
		}
		record.Config.Enabled = true // Schema 2 had category switches only.
		record.Schema = groupSettingsSchema
		if !record.Config.Target.RetiredRoom() {
			next.Platforms[record.Config.PlatformID] = []groupSettingsRecord{record}
		}
	case 0:
		if !absent {
			return nil, inputstream.ErrVersion
		}
	default:
		return nil, inputstream.ErrVersion
	}
	ids := map[string]bool{}
	for _, state := range states {
		meta := state.Metadata()
		if meta.Key.Source.Provider == "gitlab" && !meta.Retired {
			ids[meta.PlatformID] = true
		}
	}
	for id := range ids {
		if _, ok := next.Platforms[id]; ok {
			continue
		}
		if head.Schema == 2 {
			return nil, fmt.Errorf("%w: Room %s pending cross-platform GitLab configuration", notification.ErrConflict, owner.RoomID)
		}
		record, err := legacyGroupRecord(owner, id, states)
		if err != nil {
			return nil, err
		}
		next.Platforms[id] = []groupSettingsRecord{record}
	}
	if absent && len(next.Platforms) == 0 {
		return before, nil
	}
	if err := validateGroupSettingsFile(owner, next); err != nil {
		return nil, err
	}
	// An unfinished destination/account switch cannot be assigned to independent
	// receivers. Frozen historical Routes are intentionally excluded from this check.
	for _, state := range states {
		meta := state.Metadata()
		if meta.Key.Source.Provider != "gitlab" || meta.Retired {
			continue
		}
		records := next.Platforms[meta.PlatformID]
		if len(records) != 1 || records[0].Config.Target != meta.Target {
			return nil, fmt.Errorf("%w: Room %s platform %s subscription %s differs from desired target; finish applying with previous version", notification.ErrConflict, owner.RoomID, meta.PlatformID, meta.Key.SubscriptionID)
		}
	}
	return json.Marshal(next)
}

func indexGroupSettings(owner RoomIdentity, saved groupSettingsFile) (map[groupSettingsScope]groupSettingsRecord, error) {
	if saved.Schema != groupSettingsSchema || saved.RoomIdentity != owner || saved.Platforms == nil {
		return nil, notification.ErrInvalid
	}
	records := map[groupSettingsScope]groupSettingsRecord{}
	agents := map[string]string{}
	for id, entries := range saved.Platforms {
		if len(entries) == 0 {
			return nil, notification.ErrInvalid
		}
		for _, record := range entries {
			if record.Config.PlatformID != id || record.Schema != groupSettingsSchema || record.Version == 0 || record.RoomIdentity != owner {
				return nil, notification.ErrInvalid
			}
			if record.Config.Target.RetiredRoom() {
				continue
			}
			cfg, err := settings.NormalizeNotificationConfig(record.Config)
			if err != nil || !reflect.DeepEqual(cfg, record.Config) {
				return nil, notification.ErrInvalid
			}
			if agent, ok := agents[cfg.Target.MembershipID]; ok && agent != cfg.Target.AgentID {
				return nil, notification.ErrIdentity
			}
			agents[cfg.Target.MembershipID] = cfg.Target.AgentID
			key := groupSettingsScopeFor(id, cfg.Target)
			if prior, exists := records[key]; exists {
				if prior.Config.Target != cfg.Target {
					return nil, notification.ErrIdentity
				}
				return nil, notification.ErrConflict
			}
			records[key] = record
		}
	}
	return records, nil
}
func validateGroupSettingsFile(owner RoomIdentity, saved groupSettingsFile) error {
	_, err := indexGroupSettings(owner, saved)
	return err
}
func groupSettingsFileFor(owner RoomIdentity, records map[groupSettingsScope]groupSettingsRecord) groupSettingsFile {
	saved := groupSettingsFile{RoomIdentity: owner, Schema: groupSettingsSchema, Platforms: map[string][]groupSettingsRecord{}}
	for key, record := range records {
		saved.Platforms[key.PlatformID] = append(saved.Platforms[key.PlatformID], record)
	}
	for id := range saved.Platforms {
		sort.Slice(saved.Platforms[id], func(i, j int) bool {
			return saved.Platforms[id][i].Config.Target.ScopeKey() < saved.Platforms[id][j].Config.Target.ScopeKey()
		})
	}
	return saved
}
