package room

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"

	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func accountBinding(a registry.Account) notification.AccountBinding {
	return notification.AccountBinding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
}

// Lifecycle operations follow the registered codec. Production registers only
// search collection after the explicit offline upgrade.
func (m *roomManager) defaultRangeConfig(source notification.SourceID, id string) platforms.NotificationConfig {
	app, ok := m.platformCatalog.NotificationApplication(source)
	if !ok || app.Range == nil || m.notifications.Source(source) == nil {
		return platforms.NotificationConfig{}
	}
	return app.Range.Defaults(id, m.notifications.Source(source).Schema())
}

func (m *roomManager) configureRangeState(source notification.SourceID, owner RoomIdentity, current *platforms.RangeObservation, b notification.AccountBinding, cfg platforms.NotificationConfig) (platforms.RangeObservation, error) {
	app, ok := m.platformCatalog.NotificationApplication(source)
	if !ok || app.Range == nil {
		return platforms.RangeObservation{}, ErrRequest
	}
	next, e := app.Configure(owner, platforms.NotificationNative(current), registry.Account{}, cfg, b, m.notifications.Now(), m.notifications.Source(source).Schema())
	if e != nil {
		return platforms.RangeObservation{}, notificationRoomError(e)
	}
	out, ok := app.Range.Observe(next)
	if !ok {
		return out, ErrInvalid
	}
	return out, nil
}

func (m *roomManager) currentRangeObservationLocked(owner RoomIdentity, source notification.SourceID, id string, target notification.Target) (*platforms.RangeObservation, error) {
	for _, previous := range m.notifications.StatesLocked(owner) {
		meta := previous.Metadata()
		if meta.Key.Source == source && meta.PlatformID == id && meta.Target.ScopeKey() == target.ScopeKey() && meta.Retired && m.attachmentCallsBusyLocked(meta.Key) {
			return nil, ErrBusy
		}
	}
	state, err := m.notifications.CurrentLocked(owner, source, id, target)
	if err != nil || state == nil {
		return nil, notificationRoomError(err)
	}
	app, selected := m.platformCatalog.NotificationApplication(source)
	if !selected || app.Range == nil {
		return nil, ErrRequest
	}
	s, ok := app.Range.Observe(platforms.NotificationNative(state))
	if !ok {
		return nil, ErrInvalid
	}
	return &s, nil
}
func (m *roomManager) configureRangeNotification(ctx context.Context, key notification.Key, version uint64, cfg platforms.NotificationConfig) (platforms.RangeObservation, error) {
	source := key.Source
	app, ok := m.platformCatalog.NotificationApplication(source)
	if !ok || app.Range == nil || m.notifications.Source(source) == nil {
		return platforms.RangeObservation{}, ErrRequest
	}
	var normalizeErr error
	cfg, normalizeErr = app.Range.Normalize(cfg)
	if normalizeErr != nil {
		return platforms.RangeObservation{}, notificationRoomError(normalizeErr)
	}
	if err := ctx.Err(); err != nil {
		return platforms.RangeObservation{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkOnboardingContextLocked(ctx); err != nil {
		return platforms.RangeObservation{}, err
	}
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return platforms.RangeObservation{}, err
	}

	if key.Source != source {
		return platforms.RangeObservation{}, ErrRequest
	}
	if m.closing || m.roomBusyLocked(key.Owner) {
		return platforms.RangeObservation{}, ErrBusy
	}
	entry, err := m.workspaceRoom(key.Owner)
	if err != nil || entry.Status != "ready" {
		return platforms.RangeObservation{}, ErrIdentity
	}
	if old, exists := m.notifications.StateLocked(key); exists && (old.Metadata().Target != cfg.Target || old.Metadata().PlatformID != cfg.PlatformID) {
		return platforms.RangeObservation{}, ErrIdentity
	}
	current, err := m.currentRangeObservationLocked(key.Owner, source, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
	if err != nil {
		return platforms.RangeObservation{}, err
	}
	if key.SubscriptionID == "" && (version != 0 || current != nil) || key.SubscriptionID != "" && (current == nil || current.SubscriptionID != key.SubscriptionID || current.SubscriptionVersion != version) {
		actual := uint64(0)
		if current != nil {
			actual = current.SubscriptionVersion
		}
		return platforms.RangeObservation{}, versionConflict("subscription_version", version, actual, "Read the exact subscription ID/version and reconcile; do not replace the observation automatically.")
	}
	if current != nil && cfg.PlatformID != current.Binding.PlatformID {
		return platforms.RangeObservation{}, ErrConflict
	}
	if current == nil {
		if err := m.checkNotificationTargetLocked(ctx, key.Owner, cfg.Target); err != nil {
			return platforms.RangeObservation{}, err
		}
	}
	if err = m.validateNotificationTargetLocked(ctx, key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return platforms.RangeObservation{}, err
	}
	var b notification.AccountBinding
	if current != nil {
		b = current.Binding
	}
	if cfg.Enabled || current == nil {
		a, _, e := m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, source.Provider)
		if e != nil {
			return platforms.RangeObservation{}, notificationRoomError(e)
		}
		b = accountBinding(a)
	}
	// A different native account is a new opt-in; old evidence remains
	// inspectable in its retired snapshot, with its original frozen destinations.
	if current != nil && cfg.Enabled && (b.PlatformID != current.Binding.PlatformID || b.Generation != current.Binding.Generation || b.Account != current.Binding.Account) {
		retired, e := retireRangeObservation(m, source, *current)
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
		active, e := m.currentRangeObservationLocked(key.Owner, source, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
		a, _, accountErr := m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, source.Provider)
		if m.closing || m.roomBusyLocked(key.Owner) || e != nil || active != nil || accountErr != nil || accountBinding(a) != b {
			return retired, ErrConflict
		}
		current = nil
	}
	if err := ctx.Err(); err != nil {
		return platforms.RangeObservation{}, err
	}
	if err := m.validateNotificationTargetLocked(ctx, key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return platforms.RangeObservation{}, err
	}
	next, err := m.configureRangeState(source, key.Owner, current, b, cfg)
	if err != nil {
		return next, notificationRoomError(err)
	}
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return platforms.RangeObservation{}, err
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
func (m *roomManager) syncRangeSubscription(ctx context.Context, key notification.Key, version uint64, target notification.Target) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.roomBusyLocked(key.Owner) {
		return ErrBusy
	}
	state, ok := m.notifications.StateLocked(key)
	if !ok {
		return ErrIdentity
	}
	source := key.Source
	app, selected := m.platformCatalog.NotificationApplication(source)
	if !selected || app.Range == nil {
		return ErrRequest
	}
	s, ok := app.Range.Observe(platforms.NotificationNative(state))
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
	a, _, err := m.resolvePlatformAccountLocked(key.Owner, s.Binding.PlatformID, source.Provider)
	if err != nil {
		return notificationRoomError(err)
	}
	next, err := m.configureRangeState(source, key.Owner, &s, accountBinding(a), s.Config)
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
	account, _, err := m.resolvePlatformAccountLocked(key.Owner, next.Binding.PlatformID, source.Provider)
	if err != nil || accountBinding(account) != next.Binding {
		return ErrConflict
	}
	m.notifications.WakeLocked(key)
	return nil
}

func retireRangeObservation(m *roomManager, id notification.SourceID, s platforms.RangeObservation) (platforms.RangeObservation, error) {
	app, ok := m.platformCatalog.NotificationApplication(id)
	if !ok || app.Range == nil {
		return platforms.RangeObservation{}, ErrRequest
	}
	next, e := app.Retire(platforms.NotificationNative(s))
	if e != nil {
		return platforms.RangeObservation{}, e
	}
	v, ok := app.Range.Observe(next)
	if !ok {
		return v, ErrInvalid
	}
	return v, nil
}
