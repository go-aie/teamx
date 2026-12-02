package room

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"
	lark "github.com/go-aie/teamx/internal/platform/lark/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func larkBinding(a registry.Account) lark.Binding {
	return lark.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
}

// Lifecycle operations follow the registered codec. Production registers only
// search collection after the explicit offline upgrade.
func (m *roomManager) defaultLarkConfig(id string) lark.Config {
	source := m.notifications.Source(lark.MessagesSourceID)
	app, ok := m.platformCatalog.NotificationApplication(lark.MessagesSourceID)
	if source == nil || !ok || app.View == nil {
		return lark.Config{}
	}
	v := app.View(RoomIdentity{}, nil, m.notifications.Now(), m.config.inboxExpiry.Resolved(), source.Schema())
	cfg, ok := v.Config.(lark.Config)
	if !ok {
		return lark.Config{}
	}
	cfg.PlatformID = id
	return cfg
}

func (m *roomManager) configureLarkState(owner RoomIdentity, current *lark.Subscription, b lark.Binding, cfg lark.Config) (lark.Subscription, error) {
	return notificationConfigure[lark.Subscription](m, lark.MessagesSourceID, owner, current, registry.Account{}, cfg, b, m.notifications.Now())
}

func (m *roomManager) resumeLarkSubscriptionsLocked(id string) error {
	return m.resumeNotificationSubscriptionsLocked(id, "lark", true)
}

func (m *roomManager) currentLarkObservationLocked(owner RoomIdentity, id string, target notification.Target) (*lark.Subscription, error) {
	for _, previous := range m.notifications.StatesLocked(owner) {
		meta := previous.Metadata()
		if meta.Key.Source == lark.MessagesSourceID && meta.PlatformID == id && meta.Target.ScopeKey() == target.ScopeKey() && meta.Retired && m.attachmentCallsBusyLocked(meta.Key) {
			return nil, ErrBusy
		}
	}
	state, err := m.notifications.CurrentLocked(owner, lark.MessagesSourceID, id, target)
	if err != nil || state == nil {
		return nil, notificationRoomError(err)
	}
	s, ok := notificationInspect[lark.Subscription](m, state)
	if !ok {
		return nil, ErrInvalid
	}
	return &s, nil
}
func (m *roomManager) configureLarkNotification(ctx context.Context, key notification.Key, version uint64, cfg lark.Config) (lark.Subscription, error) {
	if _, ok := m.platformCatalog.NotificationApplication(lark.MessagesSourceID); !ok || m.notifications.Source(lark.MessagesSourceID) == nil {
		return lark.Subscription{}, ErrRequest
	}
	var normalizeErr error
	cfg, normalizeErr = lark.NormalizeConfig(cfg)
	if normalizeErr != nil {
		return lark.Subscription{}, notificationRoomError(normalizeErr)
	}
	if err := ctx.Err(); err != nil {
		return lark.Subscription{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkOnboardingContextLocked(ctx); err != nil {
		return lark.Subscription{}, err
	}
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return lark.Subscription{}, err
	}

	if key.Source != lark.MessagesSourceID {
		return lark.Subscription{}, ErrRequest
	}
	if m.closing || m.roomBusyLocked(key.Owner) {
		return lark.Subscription{}, ErrBusy
	}
	entry, err := m.workspaceRoom(key.Owner)
	if err != nil || entry.Status != "ready" {
		return lark.Subscription{}, ErrIdentity
	}
	if old, exists := m.notifications.StateLocked(key); exists && (old.Metadata().Target != cfg.Target || old.Metadata().PlatformID != cfg.PlatformID) {
		return lark.Subscription{}, ErrIdentity
	}
	current, err := m.currentLarkObservationLocked(key.Owner, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
	if err != nil {
		return lark.Subscription{}, err
	}
	if key.SubscriptionID == "" && (version != 0 || current != nil) || key.SubscriptionID != "" && (current == nil || current.SubscriptionID != key.SubscriptionID || current.SubscriptionVersion != version) {
		actual := uint64(0)
		if current != nil {
			actual = current.SubscriptionVersion
		}
		return lark.Subscription{}, versionConflict("subscription_version", version, actual, "Read the exact subscription ID/version and reconcile; do not replace the observation automatically.")
	}
	if current != nil && cfg.PlatformID != current.Binding.PlatformID {
		return lark.Subscription{}, ErrConflict
	}
	if current == nil {
		if err := m.checkNotificationTargetLocked(ctx, key.Owner, cfg.Target); err != nil {
			return lark.Subscription{}, err
		}
	}
	if err = m.validateNotificationTargetLocked(ctx, key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return lark.Subscription{}, err
	}
	var b lark.Binding
	if current != nil {
		b = current.Binding
	}
	if cfg.Enabled || current == nil {
		a, _, e := m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, "lark")
		if e != nil {
			return lark.Subscription{}, notificationRoomError(e)
		}
		b = larkBinding(a)
	}
	// A different native account is a new opt-in; old evidence remains
	// inspectable in its retired snapshot, with its original frozen destinations.
	if current != nil && cfg.Enabled && (b.PlatformID != current.Binding.PlatformID || b.Generation != current.Binding.Generation || b.Account != current.Binding.Account) {
		retired, e := notificationRetire[lark.Subscription](m, lark.MessagesSourceID, *current)
		if e != nil {
			return retired, notificationRoomError(e)
		}
		if e = m.saveNotificationLocked(retired, current); e != nil {
			return retired, notificationRoomError(e)
		}
		done := m.notifications.ChangedLocked(retired.Metadata().Key)
		waits := m.cancelAttachmentCallsLocked(retired.Metadata().Key)
		if done != nil {
			waits = append(waits, done)
		}
		m.mu.Unlock()
		e = platforms.WaitCalls(ctx, waits)
		m.mu.Lock()
		if e != nil {
			return retired, e
		}
		active, e := m.currentLarkObservationLocked(key.Owner, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
		a, _, accountErr := m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, "lark")
		if m.closing || m.roomBusyLocked(key.Owner) || e != nil || active != nil || accountErr != nil || larkBinding(a) != b {
			return retired, ErrConflict
		}
		current = nil
	}
	if err := ctx.Err(); err != nil {
		return lark.Subscription{}, err
	}
	if err := m.validateNotificationTargetLocked(ctx, key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return lark.Subscription{}, err
	}
	next, err := m.configureLarkState(key.Owner, current, b, cfg)
	if err != nil {
		return next, notificationRoomError(err)
	}
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return lark.Subscription{}, err
	}
	if err = m.saveNotificationLocked(next, current); err != nil {
		return next, notificationRoomError(err)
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
func (m *roomManager) syncLarkSubscription(ctx context.Context, key notification.Key, version uint64, target notification.Target) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.roomBusyLocked(key.Owner) {
		return ErrBusy
	}
	state, ok := m.notifications.StateLocked(key)
	if !ok {
		return ErrIdentity
	}
	s, ok := notificationInspect[lark.Subscription](m, state)
	if !ok || s.SubscriptionVersion != version {
		return ErrConflict
	}
	target, err := target.Normalize()
	if err != nil {
		return notificationRoomError(err)
	}
	if s.Config.Target != target {
		return ErrIdentity
	}
	if err := m.validateNotificationTargetLocked(ctx, key.Owner, target, true); err != nil {
		return err
	}
	if s.Retired || !s.Config.Enabled {
		return ErrRequest
	}
	a, _, err := m.resolvePlatformAccountLocked(key.Owner, s.Binding.PlatformID, "lark")
	if err != nil {
		return notificationRoomError(err)
	}
	next, err := m.configureLarkState(key.Owner, &s, larkBinding(a), s.Config)
	if err != nil {
		return notificationRoomError(err)
	}
	if err = m.saveNotificationLocked(next, s); err != nil {
		return notificationRoomError(err)
	}
	done := m.notifications.ChangedLocked(key)
	m.mu.Unlock()
	if done != nil {
		err = notification.Wait(ctx, []<-chan struct{}{done})
	}
	m.mu.Lock()
	if err != nil {
		return err
	}
	latest, ok := m.notifications.StateLocked(key)
	if !ok || latest.Metadata().Version != next.SubscriptionVersion || latest.Metadata().Target != target {
		return ErrConflict
	}
	if err := m.checkNotificationTargetLocked(ctx, key.Owner, target); err != nil {
		return err
	}
	account, _, err := m.resolvePlatformAccountLocked(key.Owner, next.Binding.PlatformID, "lark")
	if err != nil || larkBinding(account) != next.Binding {
		return ErrConflict
	}
	m.notifications.WakeLocked(key)
	return nil
}
