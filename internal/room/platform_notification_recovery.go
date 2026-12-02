package room

import (
	"context"
	"errors"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Recovery shares the original subscription writer. Providers decide which
// native pause/account can recover; the core retains admission and publication.
func (m *roomManager) resumeNotificationSubscriptionsLocked(id, provider string, verified bool) error {
	for _, room := range m.index.Rooms {
		if room.Status != "ready" || m.roomBusyLocked(room.RoomIdentity) {
			continue
		}
		for _, state := range m.notifications.StatesLocked(room.RoomIdentity) {
			meta := state.Metadata()
			if meta.Key.Source.Provider != provider || meta.PlatformID != id || meta.Retired || !meta.Enabled {
				continue
			}
			app, ok := m.platformCatalog.NotificationApplication(meta.Key.Source)
			if !ok || app.Recover == nil || app.NeedsRecovery == nil || !app.NeedsRecovery(state, verified) {
				continue
			}
			a, _, err := m.resolvePlatformAccountLocked(room.RoomIdentity, id, provider)
			if app.RecoveryIgnoreCredentialError && errors.Is(err, platform.ErrCredential) {
				continue
			}
			if err != nil {
				return notificationRoomError(err)
			}
			source := m.notifications.Source(meta.Key.Source)
			if source == nil {
				return ErrRequest
			}
			next, err := app.Recover(state, a, m.notifications.Now(), verified, source.Schema())
			if err != nil {
				return notificationRoomError(err)
			}
			if next == nil {
				continue
			}
			if app.RecoveryAdmission {
				if _, err = m.admitPlatformNotificationLocked(context.Background(), next); err != nil {
					if errors.Is(err, notification.ErrBusy) || errors.Is(err, notification.ErrIdentity) || errors.Is(err, notification.ErrConflict) || errors.Is(err, platform.ErrCredential) {
						continue
					}
					return notificationRoomError(err)
				}
			}
			if app.RecoveryAtomic {
				now := m.notifications.Now()
				m.mu.Unlock()
				_, err = m.notifications.Configure(meta.Key, meta.Version, func(current notification.State) (notification.State, error) {
					next, err := app.Recover(current, a, now, verified, source.Schema())
					if next == nil && err == nil {
						return current, nil
					}
					return next, err
				})
				m.mu.Lock()
			} else {
				err = m.saveNotificationLocked(next, state)
			}
			if err != nil {
				return notificationRoomError(err)
			}
			if done := m.notifications.ChangedLocked(meta.Key); done == nil {
				m.notifications.WakeLocked(meta.Key)
			}
			if !app.RecoveryAtomic {
				m.notifications.EnsureLocked(meta.Key)
			}
		}
	}
	return nil
}
func (m *roomManager) resumeGitLabSubscriptionsLocked(id string, verified bool) error {
	return m.resumeNotificationSubscriptionsLocked(id, "gitlab", verified)
}
func (m *roomManager) startPlatformNotifications() error {
	m.mu.Lock()
	file, err := m.platforms.Load()
	if err == nil {
		for _, c := range file.Platforms {
			if c.Validation.Status != "valid" {
				continue
			}
			for _, d := range m.platformCatalog.Definitions() {
				if d.Type.Provider != c.Provider || !d.RecoverNotificationsOnStart {
					continue
				}
				if c.CredentialKind == "oauth" {
					cred, _, e := registry.OAuthRecord(file, c.CredentialID)
					if e != nil || cred.State != "active" {
						continue
					}
				}
				if err = m.resumeNotificationSubscriptionsLocked(c.ID, c.Provider, false); err != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	return m.notifications.Start()
}
