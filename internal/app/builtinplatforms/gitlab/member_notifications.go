package gitlab

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func memberConflict(field, message, hint string) error {
	return &platformtools.Diagnostic{Conflict: true, Field: field, Message: message, Hint: hint}
}
func checkMemberSources(cfg settings.NotificationConfig) error {
	if cfg.Enabled && !cfg.Events.Enabled && !cfg.Todos.Enabled {
		return memberConflict("notifications.enabled", "no reception source is enabled", "Explicitly enable personal todos or valid project activity, or leave notifications disabled.")
	}
	return nil
}
func memberNotificationConfig(q platforms.NotificationMemberRequest) (platforms.NotificationMemberResult, error) {
	in, ok := q.Patch.(settings.MemberPatch)
	if !ok {
		return platforms.NotificationMemberResult{}, notification.ErrRequest
	}
	cfg, ok := q.Config.(settings.NotificationConfig)
	if !ok {
		return platforms.NotificationMemberResult{}, notification.ErrInvalid
	}
	// Draft defaults do not establish saved intent. Only a pure toggle adopts
	// the manual first-use defaults; customization opts into explicit sources.
	if !q.HasConfiguration {
		if q.PureToggle {
			cfg = settings.DefaultNotificationConfig(q.PlatformID)
			cfg.Target = q.Target
		} else {
			cfg = settings.NotificationConfig{PlatformID: q.PlatformID, Target: q.Target, IntervalSeconds: settings.DefaultIntervalSeconds}
		}
	}
	if q.Applying || q.Pending {
		return platforms.NotificationMemberResult{Config: cfg}, memberConflict("notifications", "existing notification configuration has unresolved changes", "Inspect member get and recover through Settings → Platforms before another change.")
	}
	if in.TodosEnabled != nil {
		cfg.Todos.Enabled = *in.TodosEnabled
	}
	if in.EventsEnabled != nil {
		cfg.Events.Enabled = *in.EventsEnabled
	}
	if in.ProjectID != 0 {
		cfg.Events.Project = in.ProjectPath
	}
	if in.EventsFilter != nil {
		cfg.Events.Filter = in.EventsFilter.Clone()
	}
	if in.TodosFilter != nil {
		if in.TodosFilter.Reasons != nil {
			cfg.Todos.Filter.Reasons = in.TodosFilter.Reasons
		}
		if in.TodosFilter.Types != nil {
			cfg.Todos.Filter.Types = in.TodosFilter.Types
		}
	}
	enabling := in.TodosEnabled != nil && *in.TodosEnabled || in.EventsEnabled != nil && *in.EventsEnabled
	wasEnabled := cfg.Enabled
	if enabling {
		cfg.Enabled = true
	}
	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
	} else if !cfg.Events.Enabled && !cfg.Todos.Enabled {
		cfg.Enabled = false
	}
	if enabling && !wasEnabled && cfg.Enabled && (cfg.Events.Enabled && in.EventsEnabled == nil || cfg.Todos.Enabled && in.TodosEnabled == nil) {
		return platforms.NotificationMemberResult{Config: cfg}, memberConflict("notifications.enabled", "enabling a source would also enable another dormant source", "Explicitly choose both sources; omitted source settings are preserved.")
	}
	if cfg.Events.Enabled && cfg.Events.Project == "" {
		return platforms.NotificationMemberResult{Config: cfg}, memberConflict("events.project", "project activity needs an exact project", "Search projects and supply the native project ID and path.")
	}
	// Switching projects must name both the old and new intent explicitly. A
	// native ID and path have already been verified under the original account.
	if in.EventsEnabled != nil && *in.EventsEnabled && in.ProjectID == 0 && !q.Config.(settings.NotificationConfig).Events.Enabled {
		return platforms.NotificationMemberResult{Config: cfg}, memberConflict("events.project", "enabling project activity requires project verification", "Supply the native project ID and path from projects or a selection receipt.")
	}

	if err := checkMemberSources(cfg); err != nil {
		return platforms.NotificationMemberResult{Config: cfg}, err
	}
	next, err := settings.NormalizeNotificationConfig(cfg)
	return platforms.NotificationMemberResult{Config: next}, err
}
