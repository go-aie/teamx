package room

import (
	"context"
	"encoding/json"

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
	next, err := app.Configure(key.Owner, platforms.NotificationNative(current), account, cfg, nil, m.notifications.Now(), source.Schema())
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
	if _, err := m.admitPlatformNotificationLocked(ctx, state); err != nil {
		return notificationRoomError(err)
	}
	m.notifications.EnsureLocked(key)
	m.notifications.WakeLocked(key)
	return nil
}
