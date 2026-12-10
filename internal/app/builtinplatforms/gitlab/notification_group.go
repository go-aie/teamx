package gitlab

import (
	"bytes"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"io"
	"reflect"
	"time"
)

func groupConfig(c platforms.NotificationGroupConfig) (settings.NotificationConfig, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return settings.NotificationConfig{}, err
	}
	return decodeGroupConfig(b)
}
func decodeGroupConfig(b []byte) (settings.NotificationConfig, error) {
	var c settings.NotificationConfig
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF {
		return c, notification.ErrRequest
	}
	return c, nil
}
func notificationGroup() *platforms.NotificationGroup {
	return &platforms.NotificationGroup{Provider: "gitlab", SelectionPatch: projectSelectionPatch, Upgrade: upgradeGroupSettings, File: "gitlab-notifications.json", Path: "/v1/platform/gitlab/notifications", ViewKey: "gitlab", ListKey: "gitlab_platforms", MemberKey: "gitlab_notifications", Schema: 4, MemberPatch: decodeMemberPatch, Generation: groupGeneration, ValidateMemberInput: validGroupMemberInput, ValidateMemberProject: validGroupMemberProject, ConfigureMemberFlags: configureGroupMemberFlags, Channels: []string{"events", "todos"},
		Decode: func(b json.RawMessage) (platforms.NotificationGroupConfig, error) {
			c, e := decodeGroupConfig(b)
			if e != nil {
				return platforms.NotificationGroupConfig{}, e
			}
			return platforms.ProjectNotificationGroupConfig(c)
		},
		Normalize: func(c platforms.NotificationGroupConfig) (platforms.NotificationGroupConfig, error) {
			v, e := groupConfig(c)
			if e == nil {
				v, e = settings.NormalizeNotificationConfig(v)
			}
			if e != nil {
				return c, e
			}
			return platforms.ProjectNotificationGroupConfig(v)
		},
		Defaults: func(id string, t notification.Target) platforms.NotificationGroupConfig {
			c := settings.DefaultNotificationConfig(id)
			c.Target = t
			if t.Mode == "shared_inbox" {
				c.Todos.Enabled = false
			}
			v, _ := platforms.ProjectNotificationGroupConfig(c)
			return v
		},
		ValidateSources: func(c platforms.NotificationGroupConfig) error {
			v, e := groupConfig(c)
			if e != nil {
				return e
			}
			if v.Enabled && !v.Events.Enabled && !v.Todos.Enabled {
				return &platformtools.Diagnostic{Cause: notification.ErrConflict, Field: "notifications.enabled", Message: "no reception source is enabled", Hint: "Explicitly enable personal todos or valid project activity, or leave notifications disabled."}
			}
			return nil
		},
		Prepare: func(c platforms.NotificationGroupConfig, origin string) (platforms.NotificationGroupConfig, error) {
			v, e := groupConfig(c)
			if e == nil && v.Enabled && v.Events.Enabled {
				v.Events.Project, e = settings.ProjectPath(origin, v.Events.Project)
			}
			if e != nil {
				return c, e
			}
			return platforms.ProjectNotificationGroupConfig(v)
		},
		Channel: func(c platforms.NotificationGroupConfig, ch string) (any, error) {
			v, e := groupConfig(c)
			if e != nil {
				return nil, e
			}
			switch ch {
			case "events":
				return v.EventConfig(), nil
			case "todos":
				return v.TodoConfig(), nil
			}
			return nil, notification.ErrRequest
		},
		ChannelEnabled: func(c platforms.NotificationGroupConfig, ch string) bool {
			v, e := groupConfig(c)
			return e == nil && (ch == "events" && v.EventConfig().Enabled || ch == "todos" && v.TodoConfig().Enabled)
		},
		ConfigApplied: groupConfigApplied, AccountApplied: channelAccountApplied, Legacy: legacyGroupConfig, Backfill: channelBackfill,
	}
}
func channelBackfill(s notification.State) (int, time.Time, time.Time) {
	switch v := platforms.NotificationNative(s).(type) {
	case gitlab.EventsState:
		return v.Config.BackfillSeconds, v.Config.BackfillStart, v.Baseline
	case gitlab.TodosState:
		return v.Config.BackfillSeconds, v.Config.BackfillStart, v.Baseline
	}
	return 0, time.Time{}, time.Time{}
}
func groupConfigApplied(c platforms.NotificationGroupConfig, s notification.State) bool {
	if s == nil {
		return false
	}
	meta := s.Metadata()
	if meta.Retired || meta.Key.Source.Provider != "gitlab" || meta.PlatformID != c.PlatformID || meta.Target != c.Target {
		return false
	}
	v, e := groupConfig(c)
	if e != nil {
		return false
	}
	switch s := platforms.NotificationNative(s).(type) {
	case gitlab.EventsState:
		if !v.EventConfig().Enabled {
			return !s.Config.Enabled
		}
		expected := v.EventConfig()
		if v.BackfillStart.IsZero() {
			expected.BackfillSeconds, expected.BackfillStart = s.Config.BackfillSeconds, s.Config.BackfillStart
		}
		return reflect.DeepEqual(s.Config, expected)
	case gitlab.TodosState:
		if !v.TodoConfig().Enabled {
			return !s.Config.Enabled
		}
		expected := v.TodoConfig()
		if v.BackfillStart.IsZero() {
			expected.BackfillSeconds, expected.BackfillStart = s.Config.BackfillSeconds, s.Config.BackfillStart
		}
		return reflect.DeepEqual(s.Config, expected)
	}
	return false
}
func channelAccountApplied(state notification.State, a registry.Account) bool {
	switch s := platforms.NotificationNative(state).(type) {
	case gitlab.EventsState:
		return a.UserID == s.UserID && a.Generation == s.Binding.PlatformGeneration && a.URL == s.Binding.URL
	case gitlab.TodosState:
		return a.UserID == s.Binding.UserID && a.Generation == s.Binding.PlatformGeneration && a.URL == s.Binding.URL
	}
	return false
}
func legacyGroupConfig(id string, target notification.Target, states []notification.State) (platforms.NotificationGroupConfig, bool, error) {
	c := settings.NotificationConfig{Enabled: true, PlatformID: id, IntervalSeconds: settings.DefaultIntervalSeconds}
	found := false
	mismatch := false
	for _, state := range states {
		if state == nil || state.Metadata().Retired || state.Metadata().PlatformID != id || state.Metadata().Target != target {
			continue
		}
		switch s := platforms.NotificationNative(state).(type) {
		case gitlab.EventsState:
			c.Events = settings.EventSettingsFrom(s.Config)
			c.Target, c.IntervalSeconds, c.BackfillSeconds, c.BackfillStart = s.Config.Target, s.Config.IntervalSeconds, s.Config.BackfillSeconds, s.Config.BackfillStart
			found = true
		}
	}
	for _, state := range states {
		if state == nil || state.Metadata().Retired || state.Metadata().PlatformID != id || state.Metadata().Target != target {
			continue
		}
		switch s := platforms.NotificationNative(state).(type) {
		case gitlab.TodosState:
			c.Todos = settings.TodoSettingsFrom(s.Config)
			if !found {
				c.Target, c.IntervalSeconds, c.BackfillSeconds, c.BackfillStart = s.Config.Target, s.Config.IntervalSeconds, s.Config.BackfillSeconds, s.Config.BackfillStart
			} else {
				mismatch = c.Target != s.Config.Target || c.IntervalSeconds != s.Config.IntervalSeconds || c.BackfillSeconds != s.Config.BackfillSeconds || !c.BackfillStart.Equal(s.Config.BackfillStart)
			}
			found = true
		}
	}
	if !found {
		c = settings.DefaultNotificationConfig(id)
		c.Target = target
		if target.Mode == "shared_inbox" {
			c.Todos.Enabled = false
		}
	} else if normalized, e := settings.NormalizeNotificationConfig(c); e == nil {
		c = normalized
	}
	out, e := platforms.ProjectNotificationGroupConfig(c)
	if e != nil {
		return out, found, e
	}
	if mismatch {
		return out, found, notification.ErrConflict
	}
	return out, found, nil
}

type memberPatchWire struct {
	Enabled       *bool                  `json:"enabled,omitempty"`
	TodosEnabled  *bool                  `json:"todos_enabled,omitempty"`
	EventsEnabled *bool                  `json:"events_enabled,omitempty"`
	ProjectID     int64                  `json:"project_id,omitempty"`
	ProjectPath   string                 `json:"project_path,omitempty"`
	EventsFilter  *settings.EventsFilter `json:"events_filter,omitempty"`
	TodosFilter   *settings.TodosFilter  `json:"todos_filter,omitempty"`
}

func decodeMemberPatch(b json.RawMessage) (any, error) {
	var p memberPatchWire
	if e := json.Unmarshal(b, &p); e != nil {
		return nil, notification.ErrRequest
	}
	var fields struct {
		EventsFilter *json.RawMessage `json:"events_filter"`
		TodosFilter  *json.RawMessage `json:"todos_filter"`
	}
	if json.Unmarshal(b, &fields) != nil {
		return nil, notification.ErrRequest
	}
	if p.EventsFilter != nil && (fields.EventsFilter == nil || !platforms.DecodeSelectionValue(*fields.EventsFilter, p.EventsFilter)) {
		return nil, notification.ErrRequest
	}
	if p.TodosFilter != nil && (fields.TodosFilter == nil || !platforms.DecodeSelectionValue(*fields.TodosFilter, p.TodosFilter)) {
		return nil, notification.ErrRequest
	}
	return settings.MemberPatch{Enabled: p.Enabled, TodosEnabled: p.TodosEnabled, EventsEnabled: p.EventsEnabled, ProjectID: p.ProjectID, ProjectPath: p.ProjectPath, EventsFilter: p.EventsFilter, TodosFilter: p.TodosFilter}, nil
}
func validGroupMemberInput(b json.RawMessage) bool {
	value, e := decodeMemberPatch(b)
	if e != nil {
		return false
	}
	p := value.(settings.MemberPatch)
	if (p.ProjectID == 0) != (p.ProjectPath == "") || p.ProjectID < 0 || p.ProjectPath != "" && !settings.ValidEventsProjectPath(p.ProjectPath) {
		return false
	}
	if p.EventsFilter != nil {
		if _, e := settings.NormalizeEventsFilter(*p.EventsFilter); e != nil {
			return false
		}
	}
	if p.TodosFilter != nil {
		if _, e := settings.NormalizeTodosFilter(*p.TodosFilter); e != nil {
			return false
		}
	}
	return true
}
func groupGeneration(s notification.State) (string, error) {
	switch v := platforms.NotificationNative(s).(type) {
	case gitlab.EventsState:
		return v.Binding.PlatformGeneration, nil
	case gitlab.TodosState:
		return v.Binding.PlatformGeneration, nil
	}
	return "", notification.ErrInvalid
}
func validGroupMemberProject(b *json.RawMessage, id int64, path string) bool {
	if b == nil {
		return id == 0
	}
	var p struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Path string `json:"path_with_namespace"`
	}
	return platforms.DecodeSelectionValue(*b, &p) && p.ID == id && p.Path == path && p.Name != ""
}
func memberGroupConfig(q platforms.NotificationMemberRequest) (platforms.NotificationMemberResult, error) {
	if c, ok := q.Config.(platforms.NotificationGroupConfig); ok {
		v, e := groupConfig(c)
		if e != nil {
			return platforms.NotificationMemberResult{}, e
		}
		q.Config = v
	}
	result, e := memberNotificationConfig(q)
	if v, ok := result.Config.(settings.NotificationConfig); ok {
		c, ce := platforms.ProjectNotificationGroupConfig(v)
		if e == nil {
			e = ce
		}
		result.Config = c
	}
	return result, e
}
