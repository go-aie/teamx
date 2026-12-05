package room

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// The source decodes native configuration; the existing subscription owner is
// the sole writer. Admission and candidate publication use its original fences.
func (m *roomManager) configureSelectedNotification(ctx context.Context, key notification.Key, version uint64, raw json.RawMessage) (notification.State, error) {
	app, ok := m.platformCatalog.NotificationApplication(key.Source)
	if !ok || app.Settings == nil {
		return nil, ErrRequest
	}
	cfg, err := app.Settings.Decode(raw)
	if err != nil {
		return nil, notificationRoomError(toolRuntimeError(err))
	}
	if app.Range != nil {
		value, ok := cfg.(platforms.NotificationConfig)
		if !ok {
			return nil, ErrRequest
		}
		state, e := m.configureRangeNotification(ctx, key, version, value)
		return state, e
	}
	header, err := app.Settings.ConfigHeader(cfg)
	if err != nil || !header.Target.Valid() || header.PlatformID == "" {
		return nil, ErrRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = m.checkPlatformMemberContextLocked(ctx); err != nil {
		return nil, err
	}
	if err = m.checkOnboardingContextLocked(ctx); err != nil {
		return nil, err
	}
	if m.closing || m.roomBusyLocked(key.Owner) {
		return nil, ErrBusy
	}
	if err = m.validateNotificationTargetLocked(ctx, key.Owner, header.Target, header.Enabled); err != nil {
		return nil, err
	}
	current, err := m.notifications.CurrentLocked(key.Owner, key.Source, header.PlatformID, header.Target)
	if err != nil {
		return nil, notificationRoomError(err)
	}
	if key.SubscriptionID == "" && (version != 0 || current != nil) || key.SubscriptionID != "" && (current == nil || current.Metadata().Key != key || current.Metadata().Version != version || current.Metadata().Target != header.Target) {
		return nil, ErrConflict
	}
	var account registry.Account
	// Even a disabled initial subscription requires an exact verified account.
	// Existing disabled settings can be saved after credential revocation.
	if header.Enabled || current == nil {
		account, _, err = m.resolvePlatformAccountLocked(key.Owner, header.PlatformID, key.Source.Provider)
		if err != nil {
			return nil, notificationRoomError(err)
		}
	}
	source := m.notifications.Source(key.Source)
	if source == nil {
		return nil, ErrRequest
	}

	var evidence any
	if repository := app.Settings.Repository; repository != nil {
		cfg, evidence, err = repository.Prepare(platforms.NotificationNative(current), account, cfg)
		if err != nil {
			return nil, notificationRoomError(err)
		}
		if current == nil {
			if app.ReadRepository == nil {
				return nil, ErrRequest
			}
			access := notificationAccessForAccount(key, header.Target, account)
			m.mu.Unlock()
			evidence, err = app.ReadRepository(ctx, m.notificationExecution(key.Source), access, repository.Name(cfg))
			m.mu.Lock()
			if err != nil {
				return nil, notificationRoomError(err)
			}
			latest, _, e := m.resolvePlatformAccountLocked(key.Owner, header.PlatformID, key.Source.Provider)
			if e != nil || !reflect.DeepEqual(latest, account) {
				return nil, ErrConflict
			}
			active, e := m.notifications.CurrentLocked(key.Owner, key.Source, header.PlatformID, header.Target)
			if e != nil || active != nil {
				return nil, ErrConflict
			}
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if err = m.validateNotificationTargetLocked(ctx, key.Owner, header.Target, header.Enabled); err != nil {
			return nil, err
		}
		if err = m.checkPlatformMemberContextLocked(ctx); err != nil {
			return nil, err
		}
		if err = m.checkOnboardingContextLocked(ctx); err != nil {
			return nil, err
		}
	}
	next, err := app.Configure(key.Owner, platforms.NotificationNative(current), account, cfg, evidence, m.notifications.Now(), source.Schema())
	if err != nil {
		return nil, notificationRoomError(err)
	}
	if next == nil {
		return nil, ErrInvalid
	}
	meta := next.Metadata()
	if meta.Key.Owner != key.Owner || meta.Key.Source != key.Source || meta.PlatformID != header.PlatformID || meta.Target != header.Target || meta.Enabled != header.Enabled || meta.Retired || meta.Version != version+1 || key.SubscriptionID != "" && meta.Key != key {
		return nil, ErrInvalid
	}
	if err = next.Validate(key.Owner); err != nil {
		return nil, notificationRoomError(err)
	}
	if err = m.saveNotificationLocked(next, current); err != nil {
		return nil, notificationRoomError(err)
	}
	waits := m.cancelAttachmentCallsLocked(meta.Key)
	if done := m.notifications.ChangedLocked(meta.Key); done != nil {
		waits = append(waits, done)
	}
	m.mu.Unlock()
	err = notification.Wait(ctx, waits)
	m.mu.Lock()
	if err != nil {
		return next, err
	}
	m.notifications.EnsureLocked(meta.Key)
	return next, nil
}

func (m *roomManager) syncSelectedNotification(ctx context.Context, key notification.Key, version uint64, target notification.Target) error {
	if app, ok := m.platformCatalog.NotificationApplication(key.Source); ok && app.Range != nil {
		return m.syncRangeSubscription(ctx, key, version, target)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.closing || m.roomBusyLocked(key.Owner) {
		return ErrBusy
	}
	state, ok := m.notifications.StateLocked(key)
	if !ok {
		return ErrIdentity
	}
	meta := state.Metadata()
	if meta.Version != version {
		return ErrConflict
	}
	if meta.Target != target {
		return ErrIdentity
	}
	if !meta.Enabled || meta.Retired {
		return ErrRequest
	}
	if app, ok := m.platformCatalog.NotificationApplication(key.Source); ok && app.Settings != nil && app.Settings.Repository != nil && app.Settings.Repository.ReconfigureOnSync {
		view := app.View(key.Owner, platforms.NotificationNative(state), m.notifications.Now(), m.config.inboxExpiry.Resolved(), m.notifications.Source(key.Source).Schema())
		raw, e := json.Marshal(view.Config)
		if e != nil {
			return ErrInvalid
		}
		m.mu.Unlock()
		next, e := m.configureSelectedNotification(ctx, key, version, raw)
		m.mu.Lock()
		if e != nil {
			return e
		}
		m.notifications.WakeLocked(next.Metadata().Key)
		return nil
	}
	if _, err := m.admitPlatformNotificationLocked(ctx, state); err != nil {
		return notificationRoomError(err)
	}
	m.notifications.EnsureLocked(key)
	m.notifications.WakeLocked(key)
	return nil
}

func notificationAccessForAccount(key notification.Key, target notification.Target, a registry.Account) platforms.NotificationAccess {
	return platforms.NotificationAccess{Key: key, Target: target, Account: notification.Account{PlatformID: a.PlatformID, Generation: a.Generation, Identity: a.Identity, CLIProfile: a.CLIProfile, PlatformVersion: a.PlatformVersion, CredentialVersion: a.CredentialVersion, CredentialFingerprint: a.CredentialFingerprint}}
}
func (m *roomManager) verifyNotificationRepository(ctx context.Context, key notification.Key, raw json.RawMessage) (any, error) {
	app, ok := m.platformCatalog.NotificationApplication(key.Source)
	if !ok || app.Settings == nil || app.Settings.Repository == nil || app.ReadRepository == nil {
		return nil, ErrRequest
	}
	cfg, err := app.Settings.Decode(raw)
	if err != nil {
		return nil, notificationRoomError(err)
	}
	h, err := app.Settings.ConfigHeader(cfg)
	if err != nil {
		return nil, ErrRequest
	}
	m.mu.Lock()
	a, _, err := m.resolvePlatformAccountLocked(key.Owner, h.PlatformID, key.Source.Provider)
	if err == nil {
		err = m.validateNotificationTargetLocked(ctx, key.Owner, h.Target, true)
	}
	if err == nil {
		cfg, _, err = app.Settings.Repository.Prepare(nil, a, cfg)
	}
	m.mu.Unlock()
	if err != nil {
		return nil, notificationRoomError(err)
	}
	return app.ReadRepository(ctx, m.notificationExecution(key.Source), notificationAccessForAccount(key, h.Target, a), app.Settings.Repository.Name(cfg))
}
