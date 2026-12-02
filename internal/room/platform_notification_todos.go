package room

import (
	"context"
	"errors"

	"github.com/go-aie/teamx/internal/platform/registry"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	gitlab "github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// Personal admission is independent of Workspace/Git authentication. The only
// authority for the recipient is the selected connection's verified /user ID.
type todosAccountScope = gitlab.TodosQueryScope

func (m *roomManager) resolveTodosPlatformLocked(owner RoomIdentity, id string) (todosAccountScope, platform.Secret, error) {
	a, secret, err := m.resolvePlatformAccountLocked(owner, id, "gitlab")
	return todosAccountScope{Binding: gitlab.TodosBinding{PlatformID: a.PlatformID, PlatformGeneration: a.Generation, URL: a.URL, UserID: a.UserID, Username: a.Username, CredentialVersion: a.CredentialVersion, CredentialFingerprint: a.CredentialFingerprint}, PlatformVersion: a.PlatformVersion}, secret, err
}

func (m *roomManager) todosObservationLocked(key notification.Key) (gitlab.TodosSubscription, bool) {
	state, ok := m.notifications.StateLocked(key)
	if !ok {
		return gitlab.TodosSubscription{}, false
	}
	s, ok := notificationInspect[gitlab.TodosSubscription](m, state)
	return s, ok
}
func (m *roomManager) currentTodosObservationLocked(owner RoomIdentity, id string, target notification.Target) (*gitlab.TodosSubscription, error) {
	for _, previous := range m.notifications.StatesLocked(owner) {
		meta := previous.Metadata()
		if meta.Key.Source == gitlab.TodosSourceID && meta.PlatformID == id && meta.Target.ScopeKey() == target.ScopeKey() && meta.Retired && m.attachmentCallsBusyLocked(meta.Key) {
			return nil, ErrBusy
		}
	}
	state, err := m.notifications.CurrentLocked(owner, gitlab.TodosSourceID, id, target)
	if err != nil || state == nil {
		return nil, notificationRoomError(err)
	}
	s, ok := notificationInspect[gitlab.TodosSubscription](m, state)
	if !ok {
		return nil, ErrInvalid
	}
	return &s, nil
}
func (m *roomManager) configureTodosNotification(ctx context.Context, key notification.Key, version uint64, cfg gitlab.TodosConfig) (gitlab.TodosSubscription, error) {
	if _, ok := m.platformCatalog.NotificationApplication(gitlab.TodosSourceID); !ok {
		return gitlab.TodosSubscription{}, ErrRequest
	}

	var targetErr error
	cfg.Target, targetErr = cfg.Target.Normalize()
	if targetErr != nil {
		return gitlab.TodosSubscription{}, notificationRoomError(targetErr)
	}
	if key.Source != gitlab.TodosSourceID {
		return gitlab.TodosSubscription{}, ErrRequest
	}
	m.mu.Lock()
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		m.mu.Unlock()
		return gitlab.TodosSubscription{}, err
	}
	var target todosAccountScope
	if cfg.Enabled && cfg.PlatformID != "" {
		var targetErr error
		target, _, targetErr = m.resolveTodosPlatformLocked(key.Owner, cfg.PlatformID)
		if targetErr != nil {
			m.mu.Unlock()
			return gitlab.TodosSubscription{}, notificationRoomError(targetErr)
		}
	}
	previous, _ := m.currentTodosObservationLocked(key.Owner, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
	next, done, err := m.configureTodosLocked(key, version, cfg)
	var waits []<-chan struct{}
	if err == nil && previous != nil && next.Retired {
		waits = m.cancelAttachmentCallsLocked(previous.Metadata().Key)
	}
	if done != nil {
		waits = append(waits, done)
	}
	m.mu.Unlock()
	if err != nil {
		return next, notificationRoomError(err)
	}
	if err = platforms.WaitCalls(ctx, waits); err != nil {
		return next, err
	}
	// An account switch returns its durably retired predecessor. Only after all
	// old work settles may the replacement be saved. Failures preserve retirement.
	if next.Retired {
		m.mu.Lock()
		if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
			m.mu.Unlock()
			return next, err
		}
		latest, ok := m.todosObservationLocked(next.Metadata().Key)
		if !ok || latest.SubscriptionVersion != next.SubscriptionVersion {
			m.mu.Unlock()
			return next, ErrConflict
		}
		selected, _, selectErr := m.resolveTodosPlatformLocked(key.Owner, cfg.PlatformID)
		if selectErr != nil || selected != target {
			m.mu.Unlock()
			return next, ErrConflict
		}
		if saved, ok := m.gitlabNotifications[key.Owner][notificationScopeFor(cfg.PlatformID, cfg.Target)]; ok && saved.BackfillLocked && saved.Config.BackfillStart.IsZero() {
			cfg.BackfillSeconds, cfg.BackfillStart = 0, next.Baseline
		}
		created, _, createErr := m.configureTodosLocked(notification.Key{Owner: key.Owner, Source: key.Source}, 0, cfg)
		m.mu.Unlock()
		if createErr != nil {
			return next, notificationRoomError(createErr)
		}
		return created, nil
	}
	m.mu.Lock()
	m.notifications.EnsureLocked(next.Metadata().Key)
	m.mu.Unlock()
	return next, nil
}

// Requires the shared gate. A retired predecessor with a live worker prevents
// concurrent replacement creation, including retries of a failed HTTP response.
func (m *roomManager) configureTodosLocked(key notification.Key, version uint64, cfg gitlab.TodosConfig) (gitlab.TodosSubscription, <-chan struct{}, error) {
	var targetErr error
	cfg.Target, targetErr = cfg.Target.Normalize()
	if targetErr != nil {
		return gitlab.TodosSubscription{}, nil, targetErr
	}
	if m.closing {
		return gitlab.TodosSubscription{}, nil, notification.ErrClosing
	}
	if m.roomBusyLocked(key.Owner) {
		return gitlab.TodosSubscription{}, nil, notification.ErrBusy
	}
	entry, err := m.workspaceRoom(key.Owner)
	if err != nil || entry.Status != "ready" {
		return gitlab.TodosSubscription{}, nil, notification.ErrIdentity
	}
	if old, exists := m.notifications.StateLocked(key); exists && (old.Metadata().Target != cfg.Target || old.Metadata().PlatformID != cfg.PlatformID) {
		return gitlab.TodosSubscription{}, nil, notification.ErrIdentity
	}
	current, err := m.currentTodosObservationLocked(key.Owner, m.subscriptionPlatformLocked(key, cfg.PlatformID), cfg.Target)
	if err != nil {
		return gitlab.TodosSubscription{}, nil, err
	}
	if key.SubscriptionID == "" && (version != 0 || current != nil) || key.SubscriptionID != "" && (current == nil || current.SubscriptionID != key.SubscriptionID || current.SubscriptionVersion != version) {
		return gitlab.TodosSubscription{}, nil, notification.ErrConflict
	}
	if current != nil && cfg.PlatformID == "" {
		cfg.PlatformID = current.Binding.PlatformID
	}
	if current == nil {
		if err := m.checkNotificationTargetLocked(context.Background(), key.Owner, cfg.Target); err != nil {
			return gitlab.TodosSubscription{}, nil, roomNotificationError(err)
		}
	}
	if err := m.validateNotificationTargetLocked(context.Background(), key.Owner, cfg.Target, cfg.Enabled); err != nil {
		return gitlab.TodosSubscription{}, nil, roomNotificationError(err)
	}
	cfg, err = gitlab.NormalizeTodosConfig(cfg)
	if err != nil {
		return gitlab.TodosSubscription{}, nil, err
	}
	var b gitlab.TodosBinding
	if current == nil || cfg.Enabled {
		scope, _, e := m.resolveTodosPlatformLocked(key.Owner, cfg.PlatformID)
		if e != nil {
			return gitlab.TodosSubscription{}, nil, e
		}
		b = scope.Binding
	} else {
		b = current.Binding
	}
	if current != nil && cfg.Enabled && !current.Binding.SameAccount(b) {
		retired, e := notificationRetire[gitlab.TodosSubscription](m, gitlab.TodosSourceID, *current)
		if e != nil {
			return retired, nil, e
		}
		if e = m.saveNotificationLocked(retired, current); e != nil {
			return retired, nil, e
		}
		return retired, m.notifications.ChangedLocked(retired.Metadata().Key), nil
	}
	next, err := notificationConfigure[gitlab.TodosSubscription](m, gitlab.TodosSourceID, key.Owner, current, registry.Account{}, cfg, b, m.notifications.Now())
	if err != nil {
		return next, nil, err
	}
	if err = m.saveNotificationLocked(next, current); err != nil {
		return next, nil, err
	}
	return next, m.notifications.ChangedLocked(next.Metadata().Key), nil
}
func (m *roomManager) syncTodosSubscription(ctx context.Context, key notification.Key, version uint64) error {
	m.mu.Lock()
	if m.closing || m.roomBusyLocked(key.Owner) {
		m.mu.Unlock()
		return ErrBusy
	}
	s, ok := m.todosObservationLocked(key)
	if !ok || s.Retired || !s.Config.Enabled || s.SubscriptionVersion != version {
		m.mu.Unlock()
		return ErrIdentity
	}
	if err := m.checkNotificationTargetLocked(ctx, key.Owner, s.Config.Target); err != nil {
		m.mu.Unlock()
		return err
	}
	scope, _, err := m.resolveTodosPlatformLocked(key.Owner, s.Binding.PlatformID)
	if err == nil && (!scope.Binding.SameAccount(s.Binding) || scope.Binding.PlatformGeneration != s.Binding.PlatformGeneration) {
		err = notification.ErrConflict
	}
	if err != nil {
		if errors.Is(err, notification.ErrConflict) || errors.Is(err, platform.ErrCredential) {
			if saveErr := m.saveNotificationLocked(s.ScopeFailed(err), s); saveErr != nil {
				m.mu.Unlock()
				return notificationRoomError(saveErr)
			}
		}
		m.mu.Unlock()
		return notificationRoomError(err)
	}
	next, err := notificationConfigure[gitlab.TodosSubscription](m, gitlab.TodosSourceID, key.Owner, &s, registry.Account{}, s.Config, scope.Binding, m.notifications.Now())
	if err == nil {
		err = m.saveNotificationLocked(next, s)
	}
	var done <-chan struct{}
	if err == nil {
		done = m.notifications.ChangedLocked(key)
	}
	m.mu.Unlock()
	if err != nil {
		return notificationRoomError(err)
	}
	if done != nil {
		if err = notification.Wait(ctx, []<-chan struct{}{done}); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.notifications.WakeLocked(key)
	m.mu.Unlock()
	return nil
}
