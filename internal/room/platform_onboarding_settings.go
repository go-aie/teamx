package room

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

const selectedOnboardingSchema = 5

// Extend the existing durable onboarding owner with the selected source's
// codec and member defaults. Native configuration never enters the coordinator.
func (m *roomManager) prepareSelectedOnboardingLocked(op *platformOnboarding, file registry.Snapshot) error {
	id, ok := m.selectedMemberSource(op.Input.Provider, &platformMemberInput{})
	if !ok || onboardingFinished(op.Notifications) {
		return nil
	}
	app, ok := m.platformCatalog.NotificationApplication(id)
	if !ok || app.Settings == nil || app.MemberConfig == nil {
		return nil
	}
	var account registry.Account
	for _, record := range file.Platforms {
		if record.ID == op.PlatformID {
			var err error
			account, _, err = registry.ResolveAccessAccount(file, record)
			if err != nil {
				return err
			}
		}
	}
	if account.PlatformID == "" {
		return ErrRequest
	}
	current, err := m.notifications.CurrentLocked(op.Input.RoomIdentity, id, op.PlatformID, op.notificationTarget())
	if err != nil {
		return notificationRoomError(err)
	}
	enabled := onboardingEnabled(op.Input.Notifications)
	q := platforms.NotificationMemberRequest{PlatformID: op.PlatformID, Target: op.notificationTarget(), Account: account, Now: m.notifications.Now(), NotificationEnabled: &enabled}
	if current != nil {
		meta := current.Metadata()
		op.BeforeNotificationVersion, op.BeforeNotificationSubscription = meta.Version, meta.Key.SubscriptionID
		view, err := m.notificationViewLocked(op.Input.RoomIdentity, id, current)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(view.Config)
		if err != nil {
			return ErrInvalid
		}
		q.Config, err = app.Settings.Decode(raw)
		if err != nil {
			return ErrInvalid
		}
		if op.Input.PreserveExisting || op.Input.Notifications == nil {
			op.Notifications.Status = "preserved"
			q.NotificationEnabled = nil
		}
	}
	result, err := app.MemberConfig(q)
	if err != nil {
		return notificationRoomError(toolRuntimeError(err))
	}
	raw, err := json.Marshal(result.Config)
	if err != nil {
		return ErrInvalid
	}
	op.Schema = selectedOnboardingSchema
	op.Notification = &memberNotificationSettings{Channel: id.Channel, Config: raw}
	return nil
}

func (m *roomManager) validSelectedOnboarding(op platformOnboarding) bool {
	if op.Schema != selectedOnboardingSchema {
		return op.Notification == nil && op.BeforeNotificationSubscription == ""
	}
	if op.Notification == nil || op.Input.OnlyPlatform || op.Input.SkipNotifications || op.Input.Backfill != nil || op.Group != nil || op.Lark != nil || (op.BeforeNotificationVersion == 0) != (op.BeforeNotificationSubscription == "") {
		return false
	}
	if op.BeforeNotificationSubscription != "" && !tool.OpaqueID(op.BeforeNotificationSubscription) {
		return false
	}
	id, ok := m.selectedMemberSource(op.Input.Provider, &platformMemberInput{Notification: op.Notification})
	if !ok || id.Channel != op.Notification.Channel {
		return false
	}
	app, ok := m.platformCatalog.NotificationApplication(id)
	if !ok || app.Settings == nil || app.MemberConfig == nil {
		return false
	}
	cfg, err := app.Settings.Decode(op.Notification.Config)
	if err != nil {
		return false
	}
	h, err := app.Settings.ConfigHeader(cfg)
	if err != nil || h.PlatformID != op.PlatformID || h.Target != op.notificationTarget() {
		return false
	}
	return equalOnboardingSettings(cfg, op.Notification.Config)
}

func equalOnboardingSettings(cfg any, frozen json.RawMessage) bool {
	raw, err := json.Marshal(cfg)
	var a, b any
	return err == nil && json.Unmarshal(raw, &a) == nil && json.Unmarshal(frozen, &b) == nil && reflect.DeepEqual(a, b)
}

func (m *roomManager) applySelectedOnboardingNotifications(ctx context.Context, op platformOnboarding) onboardingStep {
	result := onboardingStep{Status: "failed"}
	key := notification.Key{Owner: op.Input.RoomIdentity, Source: notification.SourceID{Provider: op.Input.Provider, Channel: op.Notification.Channel}, SubscriptionID: op.BeforeNotificationSubscription}
	m.mu.Lock()
	err := m.checkOnboardingContextLocked(ctx)
	if err == nil {
		var state notification.State
		state, err = m.notifications.CurrentLocked(key.Owner, key.Source, op.PlatformID, op.notificationTarget())
		if err == nil && state != nil {
			meta := state.Metadata()
			view, e := m.notificationViewLocked(key.Owner, key.Source, state)
			err = e
			// A lost receipt recovers only the exact frozen commit, never a new
			// default or another member/account's configuration.
			if err == nil && meta.Version == op.BeforeNotificationVersion+1 && (key.SubscriptionID == "" || meta.Key == key) && equalOnboardingSettings(view.Config, op.Notification.Config) {
				m.mu.Unlock()
				return onboardingStep{Status: "applied", Version: meta.Version}
			}
			if meta.Version != op.BeforeNotificationVersion || meta.Key != key {
				err = ErrConflict
			}
		} else if err == nil && op.BeforeNotificationVersion != 0 {
			err = ErrConflict
		}
	}
	m.mu.Unlock()
	if err == nil {
		var state notification.State
		state, err = m.configureSelectedNotification(ctx, key, op.BeforeNotificationVersion, op.Notification.Config)
		if state != nil {
			result.Version = state.Metadata().Version
		}
	}
	if err == nil {
		result.Status = "applied"
	} else {
		result.ErrorCode = onboardingFailure(err)
	}
	return result
}
