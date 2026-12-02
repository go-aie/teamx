package room

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	scion "github.com/go-aie/teamx/internal/platform/scion/settings"
)

func (m *roomManager) configureScionNotification(ctx context.Context, key notification.Key, version uint64, cfg scion.Config) (scion.Subscription, error) {
	if _, ok := m.platformCatalog.NotificationApplication(scion.WorkitemsSourceID); !ok {
		return scion.Subscription{}, ErrRequest
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return scion.Subscription{}, err
	}
	if key.Source != scion.WorkitemsSourceID || m.notifications.Source(scion.WorkitemsSourceID) == nil {
		return scion.Subscription{}, ErrRequest
	}
	if m.closing || m.roomBusyLocked(key.Owner) {
		return scion.Subscription{}, ErrBusy
	}
	if err := m.validateNotificationTargetLocked(ctx, key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return scion.Subscription{}, err
	}
	currentState, err := m.notifications.CurrentLocked(key.Owner, scion.WorkitemsSourceID, cfg.PlatformID, cfg.Target)
	if err != nil {
		return scion.Subscription{}, notificationRoomError(err)
	}
	var current *scion.Subscription
	if currentState != nil {
		s, ok := notificationInspect[scion.Subscription](m, currentState)
		if !ok {
			return scion.Subscription{}, ErrInvalid
		}
		current = &s
	}
	checkVersion := func() error {
		if key.SubscriptionID == "" {
			if version != 0 || current != nil {
				return ErrConflict
			}
		} else if current == nil || current.SubscriptionID != key.SubscriptionID || current.SubscriptionVersion != version {
			return ErrConflict
		}
		return nil
	}
	if err = checkVersion(); err != nil {
		return scion.Subscription{}, err
	}
	var a registry.Account
	var b scion.Binding
	origin := ""
	if current != nil {
		b = current.Binding
		origin = b.Account.Instance
	}
	if cfg.Enabled || current == nil {
		var err error
		a, _, err = m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, "scion")
		if err != nil {
			return scion.Subscription{}, notificationRoomError(err)
		}
		b = scionBinding(a)
		origin = a.URL
	}
	cfg.Repository, err = scion.NormalizeRepository(origin, cfg.Repository)
	if err != nil {
		return scion.Subscription{}, notificationRoomError(err)
	}
	cfg, err = scion.NormalizeConfig(cfg)
	if err != nil {
		return scion.Subscription{}, notificationRoomError(err)
	}
	var repo scion.RepositoryEvidence
	if current != nil {
		repo = current.Repository
		if _, err = notificationConfigure[scion.Subscription](m, scion.WorkitemsSourceID, key.Owner, current, scionConfigurationAccount(b), cfg, repo, m.notifications.Now()); err != nil {
			return scion.Subscription{}, notificationRoomError(err)
		}
	} else {
		q := scion.QueryScope{Owner: key.Owner, Binding: b, Profile: *a.CLIProfile, PlatformVersion: a.PlatformVersion, Target: cfg.Target}
		m.mu.Unlock()
		repo, err = m.readScionNotificationRepository(ctx, q, cfg.Repository)
		m.mu.Lock()
		if err != nil {
			return scion.Subscription{}, notificationRoomError(err)
		}
		latest, _, e := m.resolvePlatformAccountLocked(key.Owner, cfg.PlatformID, "scion")
		if e != nil || scionBinding(latest) != b || latest.PlatformVersion != a.PlatformVersion {
			return scion.Subscription{}, ErrConflict
		}
		active, e := m.notifications.CurrentLocked(key.Owner, scion.WorkitemsSourceID, cfg.PlatformID, cfg.Target)
		if e != nil || active != nil {
			return scion.Subscription{}, ErrConflict
		}
	}
	if err = ctx.Err(); err != nil {
		return scion.Subscription{}, err
	}
	if err = m.validateNotificationTargetLocked(ctx, key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return scion.Subscription{}, err
	}
	if err = m.checkPlatformMemberContextLocked(ctx); err != nil {
		return scion.Subscription{}, err
	}
	next, err := notificationConfigure[scion.Subscription](m, scion.WorkitemsSourceID, key.Owner, current, scionConfigurationAccount(b), cfg, repo, m.notifications.Now())
	if err != nil {
		return next, notificationRoomError(err)
	}
	if err = m.saveNotificationLocked(next, current); err != nil {
		return next, notificationRoomError(err)
	}
	done := m.notifications.ChangedLocked(next.Metadata().Key)
	waits := m.cancelAttachmentCallsLocked(next.Metadata().Key)
	if done != nil {
		waits = append(waits, done)
	}
	m.mu.Unlock()
	err = notification.Wait(ctx, waits)
	m.mu.Lock()
	if err != nil {
		return next, err
	}
	m.notifications.EnsureLocked(next.Metadata().Key)
	return next, nil
}
func (m *roomManager) syncScionSubscription(ctx context.Context, key notification.Key, version uint64, target notification.Target) error {
	m.mu.Lock()
	state, ok := m.notifications.StateLocked(key)
	m.mu.Unlock()
	if !ok {
		return ErrIdentity
	}
	s, ok := notificationInspect[scion.Subscription](m, state)
	if !ok || s.SubscriptionVersion != version {
		return ErrConflict
	}
	if s.Config.Target != target {
		return ErrIdentity
	}
	if !s.Config.Enabled {
		return ErrRequest
	}
	next, e := m.configureScionNotification(ctx, key, version, s.Config)
	if e != nil {
		return e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notifications.WakeLocked(next.Metadata().Key)
	return nil
}
func (m *roomManager) verifyScionNotificationRepository(ctx context.Context, owner RoomIdentity, cfg scion.Config) (scion.RepositoryEvidence, error) {
	m.mu.Lock()
	a, _, e := m.resolvePlatformAccountLocked(owner, cfg.PlatformID, "scion")
	if e != nil {
		m.mu.Unlock()
		return scion.RepositoryEvidence{}, e
	}
	if m.notifications.Source(scion.WorkitemsSourceID) == nil {
		m.mu.Unlock()
		return scion.RepositoryEvidence{}, ErrRequest
	}
	if e = m.validateNotificationTargetLocked(ctx, owner, cfg.Target, true); e != nil {
		m.mu.Unlock()
		return scion.RepositoryEvidence{}, e
	}
	name, e := scion.NormalizeRepository(a.URL, cfg.Repository)
	if e != nil {
		m.mu.Unlock()
		return scion.RepositoryEvidence{}, notificationRoomError(e)
	}
	q := scion.QueryScope{Owner: owner, Target: cfg.Target, Binding: scionBinding(a), Profile: *a.CLIProfile, PlatformVersion: a.PlatformVersion}
	m.mu.Unlock()
	return m.readScionNotificationRepository(ctx, q, name)
}
func (m *roomManager) resumeScionSubscriptionsLocked(id string) error {
	return m.resumeNotificationSubscriptionsLocked(id, "scion", true)
}
func (m *roomManager) scionNotificationViewLocked(owner RoomIdentity, s notification.State) (notificationView, error) {
	v, err := m.notificationViewLocked(owner, scion.WorkitemsSourceID, s)
	if s != nil {
		if sub, ok := notificationInspect[scion.Subscription](m, s); ok {
			v.Workspace = m.scionSubscriptionWorkspaceLocked(owner, sub)
		}
	}
	return v, err
}

func (m *roomManager) selectionAccountExecute(owner RoomIdentity, target notification.Target, account registry.Account) func(context.Context, ...string) ([]byte, error) {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		if account.Identity.Provider != "scion" || account.CLIProfile == nil {
			return nil, ErrRequest
		}
		scope := scion.QueryScope{Owner: owner, Target: target, Binding: scionBinding(account), Profile: *account.CLIProfile, PlatformVersion: account.PlatformVersion}
		return m.executeNotificationAccount(ctx, scionNotificationAccess(scope), args...)
	}
}

func scionBinding(a registry.Account) scion.Binding {
	return scion.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
}

func scionConfigurationAccount(b scion.Binding) registry.Account {
	return registry.Account{PlatformID: b.PlatformID, Generation: b.Generation, Identity: b.Account, CredentialVersion: b.CredentialVersion, CredentialFingerprint: b.Fingerprint}
}
func scionNotificationAccess(q scion.QueryScope) platforms.NotificationAccess {
	return platforms.NotificationAccess{Key: notification.Key{Owner: q.Owner, Source: scion.WorkitemsSourceID, SubscriptionID: q.SubscriptionID}, Target: q.Target, Account: notification.Account{PlatformID: q.Binding.PlatformID, Generation: q.Binding.Generation, Identity: q.Binding.Account, CLIProfile: &q.Profile, PlatformVersion: q.PlatformVersion, CredentialVersion: q.Binding.CredentialVersion, CredentialFingerprint: q.Binding.Fingerprint}}
}

func (m *roomManager) readScionNotificationRepository(ctx context.Context, q scion.QueryScope, name string) (scion.RepositoryEvidence, error) {
	app, ok := m.platformCatalog.NotificationApplication(scion.WorkitemsSourceID)
	if !ok || app.ReadRepository == nil {
		return scion.RepositoryEvidence{}, ErrRequest
	}
	v, err := app.ReadRepository(ctx, m.notificationExecution(scion.WorkitemsSourceID), scionNotificationAccess(q), name)
	if err != nil {
		return scion.RepositoryEvidence{}, err
	}
	repo, ok := v.(scion.RepositoryEvidence)
	if !ok {
		return repo, ErrInvalid
	}
	return repo, nil
}
