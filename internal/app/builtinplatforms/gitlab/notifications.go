package gitlab

import (
	"encoding/json"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func notificationApplication(id notification.SourceID) *platforms.NotificationApplication {
	return &platforms.NotificationApplication{
		ChannelConfiguration: channelConfiguration(id),
		MemberConfig:         memberGroupConfig,
		NeedsRecovery: func(state notification.State, verified bool) bool {
			switch s := platforms.NotificationNative(state).(type) {
			case gitlab.EventsState:
				return !s.Retired && s.Config.Enabled && s.Status == "credentials_invalid" && (verified || s.ErrorCode == "credential_unavailable")
			case gitlab.TodosState:
				return !s.Retired && s.Config.Enabled && s.Status == "credentials_invalid" && (verified || s.ErrorCode == "credential_unavailable")
			}
			return false
		},
		RecoveryAtomic: true, RecoveryAdmission: true, RecoveryIgnoreCredentialError: true,
		Sync: func(state notification.State) (notification.State, bool, error) {
			s, ok := platforms.NotificationNative(state).(gitlab.EventsState)
			if !ok {
				return nil, false, notification.ErrInvalid
			}
			return gitlab.SyncEvents(s, s.Binding)
		},
		Inspect: func(state notification.State) (any, bool) {
			switch s := platforms.NotificationNative(state).(type) {
			case gitlab.EventsState:
				if id != gitlab.EventsSourceID {
					return nil, false
				}
				return settings.EventsSubscription{State: s, RoomIdentity: s.RoomIdentity, SubscriptionID: s.SubscriptionID, SubscriptionVersion: s.SubscriptionVersion, Baseline: s.Baseline, RuntimeState: s.RuntimeState, Binding: s.Binding, Config: s.Config, UserID: s.UserID, Username: s.Username, Retired: s.Retired, ProjectID: s.ProjectID}, true
			case gitlab.TodosState:
				if id != gitlab.TodosSourceID {
					return nil, false
				}
				return settings.TodosSubscription{State: s, RoomIdentity: s.RoomIdentity, SubscriptionID: s.SubscriptionID, SubscriptionVersion: s.SubscriptionVersion, Baseline: s.Baseline, RuntimeState: s.RuntimeState, Binding: s.Binding, Config: s.Config, Retired: s.Retired}, true
			}
			return nil, false
		},
		Configure: func(owner platform.RoomIdentity, current notification.State, a registry.Account, config, evidence any, now time.Time, _ int) (notification.State, error) {
			if id == gitlab.EventsSourceID {
				cfg, ok := config.(gitlab.EventsConfig)
				if !ok {
					return nil, notification.ErrRequest
				}
				var old *gitlab.EventsState
				if current != nil {
					s, ok := platforms.NotificationNative(current).(gitlab.EventsState)
					if !ok {
						return nil, notification.ErrInvalid
					}
					old = &s
				}
				b, ok := evidence.(platform.ProjectBinding)
				if !ok {
					return nil, notification.ErrInvalid
				}
				n, err := gitlab.ConfigureEvents(owner, old, &b, cfg, now)
				if err == nil && cfg.Enabled && a.UserID > 0 {
					n.UserID, n.Username = a.UserID, a.Username
				}
				return n, err
			}
			cfg, ok := config.(gitlab.TodosConfig)
			if !ok {
				return nil, notification.ErrRequest
			}
			var old *gitlab.TodosState
			if current != nil {
				s, ok := platforms.NotificationNative(current).(gitlab.TodosState)
				if !ok {
					return nil, notification.ErrInvalid
				}
				old = &s
			}
			b, ok := evidence.(gitlab.TodosBinding)
			if !ok {
				b = todosBinding(a)
			}
			return gitlab.ConfigureTodos(owner, old, b, cfg, now)
		},
		Retire: func(state notification.State) (notification.State, error) {
			switch s := platforms.NotificationNative(state).(type) {
			case gitlab.EventsState:
				return gitlab.RetireEvents(s)
			case gitlab.TodosState:
				return gitlab.RetireTodos(s)
			}
			return nil, notification.ErrInvalid
		},
		Recover: func(state notification.State, a registry.Account, now time.Time, verified bool, _ int) (notification.State, error) {
			switch s := platforms.NotificationNative(state).(type) {
			case gitlab.EventsState:
				if s.Retired || !s.Config.Enabled || s.Status != "credentials_invalid" || !verified && s.ErrorCode != "credential_unavailable" || s.UserID <= 0 || s.UserID != a.UserID || s.Binding.URL != a.URL || s.Binding.PlatformGeneration != a.Generation {
					return nil, nil
				}
				return gitlab.ConfigureEvents(s.RoomIdentity, &s, &s.Binding, s.Config, now)
			case gitlab.TodosState:
				if s.Retired || !s.Config.Enabled || s.Status != "credentials_invalid" || !verified && s.ErrorCode != "credential_unavailable" || s.Binding.UserID != a.UserID || s.Binding.URL != a.URL || s.Binding.PlatformGeneration != a.Generation {
					return nil, nil
				}
				return gitlab.ConfigureTodos(s.RoomIdentity, &s, todosBinding(a), s.Config, now)
			}
			return nil, notification.ErrInvalid
		},
		View: func(owner platform.RoomIdentity, state notification.State, now time.Time, expiry notification.ExpiryPolicy, _ int) platforms.NotificationView {
			if id == gitlab.EventsSourceID {
				return eventsNotificationView(owner, state)
			}
			return todosNotificationView(owner, state)
		},
		Summary: func(state notification.State, _ time.Time) platforms.NotificationSummary {
			switch s := platforms.NotificationNative(state).(type) {
			case gitlab.EventsState:
				v := platforms.NotificationBaseSummary(s, s.RuntimeState)
				if s.Gap != nil {
					data, _ := json.Marshal(s.Gap)
					v.Gap = string(data)
				}
				return v
			case gitlab.TodosState:
				return platforms.NotificationBaseSummary(s, s.RuntimeState)
			}
			return platforms.NotificationSummary{}
		},
	}
}
func todosBinding(a registry.Account) gitlab.TodosBinding {
	return gitlab.TodosBinding{PlatformID: a.PlatformID, PlatformGeneration: a.Generation, URL: a.URL, UserID: a.UserID, Username: a.Username, CredentialVersion: a.CredentialVersion, CredentialFingerprint: a.CredentialFingerprint}
}

func eventsNotificationView(owner platform.RoomIdentity, native notification.State) platforms.NotificationView {
	var state *gitlab.EventsState
	if native != nil {
		s := platforms.NotificationNative(native).(gitlab.EventsState)
		state = &s
	}
	v := platforms.NotificationView{RoomIdentity: owner, SourceID: gitlab.EventsSourceID,
		Available: true, Status: "disabled", Config: gitlab.EventsConfig{IntervalSeconds: gitlab.DefaultIntervalSeconds}}
	if state != nil {
		s := *state
		v.Target = s.Config.Target
		v.PlatformID = s.Binding.PlatformID
		v.Baseline = s.Baseline
		v.Instance, v.RecipientID, v.Username, v.Retired = s.Binding.URL, s.UserID, s.Username, s.Retired
		v.Project = &platform.ProjectBinding{Provider: "gitlab", URL: s.Binding.URL, Project: s.Binding.Project, ProjectID: s.Binding.ProjectID, PlatformID: s.Binding.PlatformID}
		if s.ProjectID > 0 {
			v.Project.ProjectID = s.ProjectID
		}
		v.SubscriptionID, v.Version, v.Config, v.Status, v.Pending = s.SubscriptionID, s.SubscriptionVersion, s.Config, s.Status, len(s.Inbox)
		v.LastCheck, v.LastFull, v.RetryAt, v.ErrorCode, v.Metrics, v.DeliveryErrorCode = s.LastCheck, s.LastFull, s.RetryAt, s.ErrorCode, s.Metrics, s.DeliveryErrorCode

		if s.Gap != nil {
			v.Gap = s.Gap
		}
	}
	return v
}

func todosNotificationView(owner platform.RoomIdentity, native notification.State) platforms.NotificationView {
	var state *gitlab.TodosState
	if native != nil {
		s := platforms.NotificationNative(native).(gitlab.TodosState)
		state = &s
	}
	v := platforms.NotificationView{RoomIdentity: owner, SourceID: gitlab.TodosSourceID, Available: true, Status: "disabled", Config: gitlab.TodosConfig{IntervalSeconds: gitlab.DefaultIntervalSeconds}}
	if state != nil {
		s := *state
		v.Target = s.Config.Target
		v.PlatformID = s.Binding.PlatformID
		v.Baseline = s.Baseline
		v.SubscriptionID, v.Version, v.Config, v.Status, v.Pending = s.SubscriptionID, s.SubscriptionVersion, s.Config, s.Status, len(s.Inbox)
		v.LastCheck, v.LastFull, v.RetryAt, v.ErrorCode, v.Metrics, v.DeliveryErrorCode = s.LastCheck, s.LastFull, s.RetryAt, s.ErrorCode, s.Metrics, s.DeliveryErrorCode

		v.RecipientID, v.Username, v.Instance, v.Retired, v.Scan = s.Binding.UserID, s.Binding.Username, s.Binding.URL, s.Retired, s.Scan
		v.Skipped = map[string]int{}
		for _, o := range s.Observed {
			if o.Reason != "accepted" {
				v.Skipped[o.Reason]++
			}
		}
	}
	return v
}
