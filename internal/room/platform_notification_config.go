package room

import (
	"context"
	"errors"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	gitlab "github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func (m *roomManager) eventsObservationLocked(key notification.Key) (gitlab.EventsSubscription, bool) {
	state, ok := m.notifications.StateLocked(key)
	if !ok {
		return gitlab.EventsSubscription{}, false
	}
	s, ok := notificationInspect[gitlab.EventsSubscription](m, state)
	return s, ok
}

// Exactly one non-retired Events subscription is allowed per Room/platform/target. A retired
// worker must settle before a replacement can be admitted, including on retry.
func (m *roomManager) currentEventsObservationLocked(owner RoomIdentity, id string, target notification.Target) (*gitlab.EventsSubscription, error) {
	for _, previous := range m.notifications.StatesLocked(owner) {
		meta := previous.Metadata()
		if meta.Key.Source == gitlab.EventsSourceID && meta.PlatformID == id && meta.Target.ScopeKey() == target.ScopeKey() && meta.Retired && m.attachmentCallsBusyLocked(meta.Key) {
			return nil, ErrBusy
		}
	}
	state, err := m.notifications.CurrentLocked(owner, gitlab.EventsSourceID, id, target)
	if err != nil || state == nil {
		return nil, notificationRoomError(err)
	}
	s, ok := notificationInspect[gitlab.EventsSubscription](m, state)
	if !ok {
		return nil, ErrInvalid
	}
	return &s, nil
}

// Project URLs and namespace paths are accepted only against the selected
// connection's HTTPS origin. This parses configuration; it performs no Git work.
func eventsProjectPath(origin, input string) (string, error) {
	p, err := gitlab.ProjectPath(origin, input)
	return p, notificationRoomError(err)
}

func (m *roomManager) configureEventsNotification(ctx context.Context, key notification.Key, version uint64, cfg gitlab.EventsConfig) (gitlab.EventsSubscription, error) {
	if _, ok := m.platformCatalog.NotificationApplication(gitlab.EventsSourceID); !ok {
		return gitlab.EventsSubscription{}, ErrRequest
	}

	var targetErr error
	cfg.Target, targetErr = cfg.Target.Normalize()
	if targetErr != nil {
		return gitlab.EventsSubscription{}, notificationRoomError(targetErr)
	}
	if key.Source != gitlab.EventsSourceID {
		return gitlab.EventsSubscription{}, ErrRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return gitlab.EventsSubscription{}, err
	}
	if m.closing || m.roomBusyLocked(key.Owner) {
		return gitlab.EventsSubscription{}, ErrBusy
	}
	entry, err := m.workspaceRoom(key.Owner)
	if err != nil || entry.Status != "ready" {
		return gitlab.EventsSubscription{}, ErrIdentity
	}
	if old, exists := m.notifications.StateLocked(key); exists && (old.Metadata().Target != cfg.Target || old.Metadata().PlatformID != cfg.PlatformID) {
		return gitlab.EventsSubscription{}, ErrIdentity
	}
	current, err := m.currentEventsObservationLocked(key.Owner, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
	if err != nil {
		return gitlab.EventsSubscription{}, err
	}
	if key.SubscriptionID == "" && (version != 0 || current != nil) || key.SubscriptionID != "" && (current == nil || current.SubscriptionID != key.SubscriptionID || current.SubscriptionVersion != version) {
		return gitlab.EventsSubscription{}, ErrConflict
	}
	if current == nil {
		if err := m.checkNotificationTargetLocked(context.Background(), key.Owner, cfg.Target); err != nil {
			return gitlab.EventsSubscription{}, err
		}
	}
	if err := m.validateNotificationTargetLocked(ctx, key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return gitlab.EventsSubscription{}, err
	}
	var binding platform.ProjectBinding
	var account registry.Account
	if current != nil {
		binding = current.Binding
		if cfg.PlatformID == "" {
			cfg.PlatformID = current.Config.PlatformID
		}
		if cfg.Project == "" {
			cfg.Project = current.Config.Project
		}
	}
	if cfg.Enabled {
		if cfg.PlatformID != "" {
			var secret platform.Secret
			account, secret, err = m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, "gitlab")
			if err != nil {
				return gitlab.EventsSubscription{}, notificationRoomError(err)
			}
			cfg.Project, err = eventsProjectPath(account.URL, cfg.Project)
			if err != nil {
				return gitlab.EventsSubscription{}, err
			}
			binding = platform.ProjectBinding{Provider: "gitlab", URL: account.URL, Project: cfg.Project, PlatformID: account.PlatformID, PlatformGeneration: account.Generation}
			// Only a new target needs remote verification. Existing snapshots have
			// already verified the stable project ID; credential resolution stays live.
			if current != nil && current.Binding == (platform.ProjectBinding{Provider: "gitlab", URL: binding.URL, Project: binding.Project, PlatformID: binding.PlatformID, PlatformGeneration: binding.PlatformGeneration, ProjectID: current.Binding.ProjectID}) && current.UserID == account.UserID {
				binding.ProjectID = current.Binding.ProjectID
			} else {
				verify := m.platformProject

				m.mu.Unlock()
				projectID, verifyErr := m.verifyGitlabAccountProject(ctx, key.Owner, account, secret, cfg.Project, verify)
				m.mu.Lock()
				if verifyErr != nil || projectID <= 0 {
					return gitlab.EventsSubscription{}, ErrRequest
				}
				selected, _, selectErr := m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, "gitlab")
				latest, readErr := m.currentEventsObservationLocked(key.Owner, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
				if m.roomBusyLocked(key.Owner) || selectErr != nil || selected != account || readErr != nil || (current == nil) != (latest == nil) || current != nil && (latest.SubscriptionID != current.SubscriptionID || latest.SubscriptionVersion != current.SubscriptionVersion) {
					return gitlab.EventsSubscription{}, ErrConflict
				}
				binding.ProjectID = projectID
			}
		} else if current == nil || current.Config.PlatformID != "" {
			return gitlab.EventsSubscription{}, ErrRequest
		}
	} else if current != nil {
		cfg.PlatformID, cfg.Project = current.Config.PlatformID, current.Config.Project
	}
	if a, ok := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission); ok && a.Request.Input.ProjectID != 0 && cfg.Enabled && (binding.ProjectID != a.Request.Input.ProjectID || binding.Project != a.Request.Input.ProjectPath) {
		return gitlab.EventsSubscription{}, ErrConflict
	}
	cfg, err = gitlab.NormalizeEventsConfig(cfg)
	if err != nil {
		return gitlab.EventsSubscription{}, notificationRoomError(err)
	}
	if err := ctx.Err(); err != nil {
		return gitlab.EventsSubscription{}, err
	}
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return gitlab.EventsSubscription{}, err
	}
	// Changing project, instance, connection or account starts a fresh identity.
	replacement := current != nil && cfg.Enabled && (binding != current.Binding || account.UserID != current.UserID)
	if replacement {
		retired, retireErr := notificationRetire[gitlab.EventsSubscription](m, gitlab.EventsSourceID, *current)
		if retireErr != nil {
			return retired, notificationRoomError(retireErr)
		}
		if err = m.saveNotificationLocked(retired, current); err != nil {
			return retired, err
		}
		done := m.notifications.ChangedLocked(retired.Metadata().Key)
		waits := m.cancelAttachmentCallsLocked(retired.Metadata().Key)
		if done != nil {
			waits = append(waits, done)
		}
		m.mu.Unlock()
		err = platforms.WaitCalls(ctx, waits)
		m.mu.Lock()
		if err != nil {
			return retired, err
		}
		latest, ok := m.eventsObservationLocked(retired.Metadata().Key)
		active, readErr := m.currentEventsObservationLocked(key.Owner, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
		selected, _, selectErr := m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, "gitlab")
		if m.roomBusyLocked(key.Owner) || !ok || latest.SubscriptionVersion != retired.SubscriptionVersion || readErr != nil || active != nil || selectErr != nil || selected != account {
			return retired, ErrConflict
		}
		if saved, ok := m.gitlabNotifications[key.Owner][notificationScopeFor(cfg.PlatformID, cfg.Target)]; ok && saved.BackfillLocked && saved.Config.BackfillStart.IsZero() {
			cfg.BackfillSeconds, cfg.BackfillStart = 0, current.Baseline
		}
		current = nil
	}
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return gitlab.EventsSubscription{}, err
	}
	if err := m.validateNotificationTargetLocked(ctx, key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return gitlab.EventsSubscription{}, err
	}
	next, err := notificationConfigure[gitlab.EventsSubscription](m, gitlab.EventsSourceID, key.Owner, current, account, cfg, binding, m.notifications.Now())
	if err != nil {
		return next, notificationRoomError(err)
	}

	if err = m.saveNotificationLocked(next, current); err != nil {
		return next, err
	}
	done := m.notifications.ChangedLocked(next.Metadata().Key)
	m.mu.Unlock()
	if done != nil {
		err = notification.Wait(ctx, []<-chan struct{}{done})
	}
	m.mu.Lock()
	if err != nil {
		return next, err
	}
	m.notifications.EnsureLocked(next.Metadata().Key)
	return next, nil
}

func (m *roomManager) syncEventsSubscription(key notification.Key, version uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing {
		return ErrClosing
	}
	if m.roomBusyLocked(key.Owner) {
		return ErrBusy
	}
	s, ok := m.eventsObservationLocked(key)
	if !ok || s.Retired || s.SubscriptionVersion != version {
		return ErrIdentity
	}
	if err := m.checkNotificationTargetLocked(context.Background(), key.Owner, s.Config.Target); err != nil {
		return err
	}
	if err := m.eventsBindingCheckLocked(s); err != nil {
		return notificationRoomError(err)
	}
	next, changed, err := m.syncEventsCandidate(s)
	if err != nil {
		return notificationRoomError(err)
	}
	if err = m.saveNotificationLocked(next, s); err != nil {
		return notificationRoomError(err)
	}
	if changed {
		m.notifications.ChangedLocked(next.Metadata().Key)
	}
	m.notifications.WakeLocked(next.Metadata().Key)
	return nil
}

func (m *roomManager) eventsBindingCheckLocked(s gitlab.EventsSubscription) error {
	app, ok := m.notificationAdapters[gitlab.EventsSourceID]
	if !ok {
		return ErrRequest
	}
	_, err := app.Admit(context.Background(), s.State)
	return err
}
func (m *roomManager) syncEventsCandidate(s gitlab.EventsSubscription) (gitlab.EventsSubscription, bool, error) {
	app, ok := m.platformCatalog.NotificationApplication(gitlab.EventsSourceID)
	if !ok || app.Sync == nil {
		return gitlab.EventsSubscription{}, false, ErrRequest
	}
	native, changed, err := app.Sync(s.State)
	if err != nil {
		return gitlab.EventsSubscription{}, false, err
	}
	out, ok := notificationInspect[gitlab.EventsSubscription](m, native)
	if !ok {
		return out, false, ErrInvalid
	}
	return out, changed, nil
}

// Keep HTTP error mapping at the Room boundary. Unknown storage errors retain
// their identity (including the shared commit-unknown latch).
func notificationRoomError(err error) error {
	for _, pair := range [][2]error{{platform.ErrCredential, ErrRequest}, {notification.ErrRequest, ErrRequest}, {notification.ErrInvalid, ErrInvalid}, {notification.ErrIdentity, ErrIdentity}, {notification.ErrConflict, ErrConflict}, {notification.ErrBusy, ErrBusy}, {notification.ErrClosing, ErrClosing}, {notification.ErrCapacity, ErrCapacity}} {
		if errors.Is(err, pair[0]) {
			return pair[1]
		}
	}
	return err
}
func roomNotificationError(err error) error {
	for _, pair := range [][2]error{{inputstream.ErrCapacity, notification.ErrCapacity}, {inputstream.ErrIdentity, notification.ErrIdentity}, {inputstream.ErrConflict, notification.ErrConflict}, {inputstream.ErrBlocked, notification.ErrBusy}, {inputstream.ErrBusy, notification.ErrBusy}, {inputstream.ErrInvalid, notification.ErrInvalid}, {ErrRequest, notification.ErrRequest}, {ErrInvalid, notification.ErrInvalid}, {ErrIdentity, notification.ErrIdentity}, {ErrConflict, notification.ErrConflict}, {ErrBusy, notification.ErrBusy}, {ErrClosing, notification.ErrClosing}, {ErrCapacity, notification.ErrCapacity}} {
		if errors.Is(err, pair[0]) {
			return pair[1]
		}
	}
	return err
}
