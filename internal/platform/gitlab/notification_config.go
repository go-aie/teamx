package gitlab

import "github.com/go-aie/teamx/internal/platform/gitlab/settings"

const (
	DefaultIntervalSeconds  = settings.DefaultIntervalSeconds
	MinIntervalSeconds      = settings.MinIntervalSeconds
	InactiveIntervalSeconds = settings.InactiveIntervalSeconds
)

type NotificationConfig = settings.NotificationConfig
type EventSettings = settings.EventSettings
type TodoSettings = settings.TodoSettings

func NormalizeNotificationConfig(c NotificationConfig) (NotificationConfig, error) {
	return settings.NormalizeNotificationConfig(c)
}
func DefaultNotificationConfig(id string) NotificationConfig {
	return settings.DefaultNotificationConfig(id)
}
func EventSettingsFrom(c EventsConfig) EventSettings { return settings.EventSettingsFrom(c) }
func TodoSettingsFrom(c TodosConfig) TodoSettings    { return settings.TodoSettingsFrom(c) }
func normalizeInterval(seconds int) (int, error)     { return settings.NormalizeInterval(seconds) }
