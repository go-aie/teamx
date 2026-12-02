package settings

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/go-aie/teamx/internal/platform"

	"github.com/go-aie/teamx/internal/platform/notification"
)

const (
	DefaultIntervalSeconds  = 10
	MinIntervalSeconds      = 3
	InactiveIntervalSeconds = 120
)

func NormalizeInterval(seconds int) (int, error) {
	if seconds == 0 {
		seconds = DefaultIntervalSeconds
	}
	if seconds < MinIntervalSeconds || seconds > InactiveIntervalSeconds {
		return 0, notification.ErrRequest
	}
	return seconds, nil
}

// NotificationConfig is the user configuration for one Room's GitLab platform.
// The concrete source configs below are derived runtime snapshots, not settings.
type NotificationConfig struct {
	Enabled         bool                `json:"enabled"`
	BackfillSeconds int                 `json:"backfill_seconds,omitempty"`
	BackfillStart   time.Time           `json:"backfill_start,omitzero"`
	PlatformID      string              `json:"platform_id"`
	Target          notification.Target `json:"target"`
	IntervalSeconds int                 `json:"interval_seconds"`
	Events          EventSettings       `json:"events"`
	Todos           TodoSettings        `json:"todos"`
}

type EventSettings struct {
	Enabled      bool         `json:"enabled"`
	Project      string       `json:"project"`
	Filter       EventsFilter `json:"filter"`
	ETagVerified bool         `json:"etag_verified,omitempty"`
}

type TodoSettings struct {
	Enabled bool        `json:"enabled"`
	Filter  TodosFilter `json:"filter"`
}

func (c NotificationConfig) EventConfig() EventsConfig {
	return EventsConfig{BackfillSeconds: c.BackfillSeconds, BackfillStart: c.BackfillStart, PlatformID: c.PlatformID, Target: c.Target, Enabled: c.Enabled && c.Events.Enabled, Project: c.Events.Project, IntervalSeconds: c.IntervalSeconds, Filter: c.Events.Filter, ETagVerified: c.Events.ETagVerified}
}
func (c NotificationConfig) TodoConfig() TodosConfig {
	return TodosConfig{BackfillSeconds: c.BackfillSeconds, BackfillStart: c.BackfillStart, PlatformID: c.PlatformID, Target: c.Target, Enabled: c.Enabled && c.Todos.Enabled, IntervalSeconds: c.IntervalSeconds, Filter: c.Todos.Filter}
}
func EventSettingsFrom(c EventsConfig) EventSettings {
	return EventSettings{Enabled: c.Enabled, Project: c.Project, Filter: c.Filter, ETagVerified: c.ETagVerified}
}
func TodoSettingsFrom(c TodosConfig) TodoSettings {
	return TodoSettings{Enabled: c.Enabled, Filter: c.Filter}
}

func NormalizeNotificationConfig(c NotificationConfig) (NotificationConfig, error) {
	if c.Target.Mode == "shared_inbox" && c.Todos.Enabled {
		return c, notification.ErrRequest
	}
	interval, err := NormalizeInterval(c.IntervalSeconds)
	if err != nil {
		return c, err
	}
	c.IntervalSeconds = interval
	start, err := notification.NormalizeBackfill(c.BackfillSeconds, c.BackfillStart)
	if err != nil {
		return c, err
	}
	c.BackfillStart = start
	if !ValidRestartID(c.PlatformID) {
		return c, notification.ErrRequest
	}
	events, err := NormalizeEventsConfig(c.EventConfig())
	if err != nil {
		return c, err
	}
	todos, err := normalizeTodosConfig(c.TodoConfig(), c.PlatformID != "" || c.Todos.Enabled)
	if err != nil {
		return c, err
	}
	c.Events.Filter, c.Todos.Filter = events.Filter, todos.Filter
	return c, nil
}

// DefaultNotificationConfig is only a first-use draft. Reading it never enables
// collection, and persisted settings are never merged with these defaults.
func DefaultNotificationConfig(platformID string) NotificationConfig {
	return NotificationConfig{Enabled: true, PlatformID: platformID, IntervalSeconds: DefaultIntervalSeconds, Todos: TodoSettings{Enabled: true}}
}

type EventsFilter struct {
	Types []string `json:"types,omitempty"`
}

func (f EventsFilter) Clone() EventsFilter {
	f.Types = append([]string(nil), f.Types...)
	return f
}

type EventsConfig struct {
	BackfillSeconds int                 `json:"backfill_seconds,omitempty"`
	BackfillStart   time.Time           `json:"backfill_start,omitzero"`
	Target          notification.Target `json:"target,omitzero"`
	PlatformID      string              `json:"platform_id,omitempty"`
	Project         string              `json:"project,omitempty"`
	Enabled         bool                `json:"enabled"`
	IntervalSeconds int                 `json:"interval_seconds"`
	Filter          EventsFilter        `json:"filter"`
	// Opt-in only after verification on the target Events endpoint. First query
	// after process/worker restart is always unconditional, even with disk cache.
	ETagVerified bool `json:"etag_verified,omitempty"`
}

type TodosFilter struct {
	Reasons []string `json:"reasons"`
	Types   []string `json:"types"`
}
type TodosConfig struct {
	BackfillSeconds int                 `json:"backfill_seconds,omitempty"`
	BackfillStart   time.Time           `json:"backfill_start,omitzero"`
	Target          notification.Target `json:"target,omitzero"`
	Enabled         bool                `json:"enabled"`
	PlatformID      string              `json:"platform_id"`
	IntervalSeconds int                 `json:"interval_seconds"`
	Filter          TodosFilter         `json:"filter"`
}

func NormalizeTodosConfig(c TodosConfig) (TodosConfig, error) {
	return normalizeTodosConfig(c, true)
}
func normalizeTodosConfig(c TodosConfig, requirePlatform bool) (TodosConfig, error) {
	if !c.Target.Valid() || c.Target.Mode == "shared_inbox" && c.Enabled {
		return c, notification.ErrRequest
	}
	interval, err := NormalizeInterval(c.IntervalSeconds)
	if err != nil || requirePlatform && !ValidRestartID(c.PlatformID) {
		return c, notification.ErrRequest
	}
	c.IntervalSeconds = interval
	start, err := notification.NormalizeBackfill(c.BackfillSeconds, c.BackfillStart)
	if err != nil {
		return c, err
	}
	c.BackfillStart = start
	c.Filter, err = NormalizeTodosFilter(c.Filter)
	return c, err
}

func NormalizeTodosFilter(f TodosFilter) (TodosFilter, error) {
	f.Reasons = slices.Clone(f.Reasons)
	f.Types = slices.Clone(f.Types)
	if f.Reasons == nil {
		f.Reasons = []string{"mentioned", "assigned", "review_requested", "other"}
	}
	if f.Types == nil {
		f.Types = []string{"merge_request", "work_item"}
	}
	if len(f.Reasons) > 4 || len(f.Types) > 2 {
		return f, notification.ErrRequest
	}
	for _, v := range f.Reasons {
		if !slices.Contains([]string{"mentioned", "assigned", "review_requested", "other"}, v) {
			return f, notification.ErrRequest
		}
	}
	for _, v := range f.Types {
		if !slices.Contains([]string{"merge_request", "work_item"}, v) {
			return f, notification.ErrRequest
		}
	}
	slices.Sort(f.Reasons)
	f.Reasons = slices.Compact(f.Reasons)
	slices.Sort(f.Types)
	f.Types = slices.Compact(f.Types)
	return f, nil
}

func NormalizeEventsConfig(c EventsConfig) (EventsConfig, error) {
	if !c.Target.Valid() {
		return c, notification.ErrRequest
	}
	if c.PlatformID != "" && !ValidRestartID(c.PlatformID) || c.Project != "" && !ValidEventsProjectPath(c.Project) {
		return c, notification.ErrRequest
	}
	interval, err := NormalizeInterval(c.IntervalSeconds)
	if err != nil {
		return c, err
	}
	c.IntervalSeconds = interval
	start, err := notification.NormalizeBackfill(c.BackfillSeconds, c.BackfillStart)
	if err != nil {
		return c, err
	}
	c.BackfillStart = start
	c.Filter, err = NormalizeEventsFilter(c.Filter)
	return c, err
}
func NormalizeEventsFilter(f EventsFilter) (EventsFilter, error) {
	f.Types = append([]string(nil), f.Types...)
	for _, typ := range f.Types {
		if !slices.Contains([]string{"merge_request.opened", "merge_request.merged", "merge_request.closed", "note", "push"}, typ) {
			return f, notification.ErrRequest
		}
	}
	if len(f.Types) > 64 {
		return f, notification.ErrRequest
	}
	slices.Sort(f.Types)
	f.Types = slices.Compact(f.Types)
	return f, nil
}
func ValidRestartID(id string) bool {
	return len(id) == 32 && strings.Trim(id, "0123456789abcdef") == ""
}
func ValidEventsProjectPath(project string) bool {
	if len(project) > 2048 || !regexp.MustCompile(`^[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+$`).MatchString(project) {
		return false
	}
	for _, part := range strings.Split(project, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

type TodosBinding struct {
	PlatformID            string `json:"platform_id"`
	PlatformGeneration    string `json:"platform_generation"`
	URL                   string `json:"url"`
	UserID                int64  `json:"user_id"`
	Username              string `json:"username"`
	CredentialVersion     uint64 `json:"credential_version"`
	CredentialFingerprint string `json:"credential_fingerprint"`
}

func (b TodosBinding) SameAccount(other TodosBinding) bool {
	return b.URL == other.URL && b.UserID == other.UserID
}
func (b TodosBinding) Valid() bool {
	u, err := url.Parse(b.URL)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.RawPath == "" && len(b.URL) <= 2048 && !strings.ContainsAny(b.URL, "# \t\r\n") && ValidRestartID(b.PlatformID) && ValidRestartID(b.PlatformGeneration) && b.UserID > 0 && platform.ValidUsername(b.Username) && b.CredentialVersion > 0 && len(b.CredentialFingerprint) == 64 && strings.Trim(b.CredentialFingerprint, "0123456789abcdef") == ""
}

// ProjectPath accepts the same path/HTTPS URL forms as notification settings.
func ProjectPath(origin, input string) (string, error) {
	project := strings.TrimSpace(input)
	if strings.Contains(project, "://") {
		u, err := url.Parse(project)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || len(project) > 4096 || strings.IndexFunc(project, unicode.IsSpace) >= 0 || strings.IndexFunc(project, unicode.IsControl) >= 0 {
			return "", notification.ErrRequest
		}
		u.Host = strings.ToLower(u.Host)
		u.Path = strings.TrimSuffix(u.Path, "/")
		if u.Scheme+"://"+u.Host != origin {
			return "", notification.ErrRequest
		}
		project = strings.TrimPrefix(u.Path, "/")
	}
	project = strings.TrimSuffix(project, ".git")
	if !ValidEventsProjectPath(project) {
		return "", notification.ErrRequest
	}
	return project, nil
}
