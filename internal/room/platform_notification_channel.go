package room

import (
	"context"
	"errors"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"reflect"
)

func (m *roomManager) currentGroupChannelLocked(owner RoomIdentity, source notification.SourceID, id string, target notification.Target) (notification.State, error) {
	for _, old := range m.notifications.StatesLocked(owner) {
		meta := old.Metadata()
		if meta.Key.Source == source && meta.PlatformID == id && meta.Target.ScopeKey() == target.ScopeKey() && meta.Retired && m.attachmentCallsBusyLocked(meta.Key) {
			return nil, ErrBusy
		}
	}
	state, err := m.notifications.CurrentLocked(owner, source, id, target)
	return state, notificationRoomError(err)
}

// Native plans cannot write. The original owner captures the exact account and
// subscription, performs admitted project verification outside the gate, then
// rechecks both versions before any retirement or replacement is committed.
func (m *roomManager) configureGroupChannel(ctx context.Context, key notification.Key, version uint64, config any) (notification.State, error) {
	app, ok := m.platformCatalog.NotificationApplication(key.Source)
	if !ok || app.ChannelConfiguration == nil || app.Configure == nil {
		return nil, ErrRequest
	}
	native := app.ChannelConfiguration
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return nil, err
	}
	if m.closing || m.roomBusyLocked(key.Owner) {
		return nil, ErrBusy
	}
	entry, err := m.workspaceRoom(key.Owner)
	if err != nil || entry.Status != "ready" {
		return nil, ErrIdentity
	}
	cfg, header, err := native.Normalize(config, nil)
	if err != nil {
		return nil, notificationRoomError(err)
	}
	if old, exists := m.notifications.StateLocked(key); exists && (old.Metadata().Target != header.Target || old.Metadata().PlatformID != header.PlatformID) {
		return nil, ErrIdentity
	}
	current, err := m.currentGroupChannelLocked(key.Owner, key.Source, m.subscriptionPlatformLocked(key, header.PlatformID), header.Target)
	if err != nil {
		return nil, err
	}
	if key.SubscriptionID == "" && (version != 0 || current != nil) || key.SubscriptionID != "" && (current == nil || current.Metadata().Key != key || current.Metadata().Version != version) {
		return nil, ErrConflict
	}
	cfg, header, err = native.Normalize(config, platforms.NotificationNative(current))
	if err != nil {
		return nil, notificationRoomError(err)
	}
	if current == nil {
		if err = m.checkNotificationTargetLocked(context.Background(), key.Owner, header.Target); err != nil {
			return nil, err
		}
	}
	if err = m.validateNotificationTargetLocked(ctx, key.Owner, header.Target, header.Enabled); err != nil {
		return nil, err
	}
	var account registry.Account
	var secret platform.Secret
	if header.Enabled && header.PlatformID != "" || current == nil && native.RequireInitialAccount {
		account, secret, err = m.resolvePlatformAccountLocked(key.Owner, header.PlatformID, key.Source.Provider)
		if err != nil {
			return nil, notificationRoomError(err)
		}
	}
	plan, err := native.Prepare(cfg, platforms.NotificationNative(current), account)
	if err != nil {
		return nil, notificationRoomError(err)
	}
	if plan.VerifyProject {
		if plan.Project == nil {
			return nil, ErrInvalid
		}
		verify := m.platformProject
		project := plan.Project.Project
		m.mu.Unlock()
		projectID, verifyErr := m.verifyAccountProject(ctx, key.Owner, account, secret, project, verify)
		m.mu.Lock()
		if verifyErr != nil || projectID <= 0 {
			return nil, ErrRequest
		}
		selected, _, selectErr := m.resolvePlatformAccountLocked(key.Owner, header.PlatformID, key.Source.Provider)
		latest, readErr := m.currentGroupChannelLocked(key.Owner, key.Source, m.subscriptionPlatformLocked(key, header.PlatformID), header.Target)
		if m.roomBusyLocked(key.Owner) || selectErr != nil || !reflect.DeepEqual(selected, account) || readErr != nil || !sameNotificationRevision(current, latest) {
			return nil, ErrConflict
		}
		plan, err = native.Verified(plan, projectID)
		if err != nil {
			return nil, notificationRoomError(err)
		}

	}
	if a, ok := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission); ok && a.Request.Input.ProjectID != 0 && header.Enabled {
		if plan.Project == nil || plan.Project.ProjectID != a.Request.Input.ProjectID || plan.Project.Project != a.Request.Input.ProjectPath {
			return nil, ErrConflict
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = m.checkPlatformMemberContextLocked(ctx); err != nil {
		return nil, err
	}
	if plan.Replacement {
		retired, e := app.Retire(platforms.NotificationNative(current))
		if e != nil {
			return nil, notificationRoomError(e)
		}
		if e = m.saveNotificationLocked(retired, current); e != nil {
			return retired, e
		}
		waits := m.cancelAttachmentCallsLocked(retired.Metadata().Key)
		if done := m.notifications.ChangedLocked(retired.Metadata().Key); done != nil {
			waits = append(waits, done)
		}
		m.mu.Unlock()
		e = platforms.WaitCalls(ctx, waits)
		m.mu.Lock()
		if e != nil {
			return retired, e
		}
		latest, exists := m.notifications.StateLocked(retired.Metadata().Key)
		active, readErr := m.currentGroupChannelLocked(key.Owner, key.Source, header.PlatformID, header.Target)
		selected, _, selectErr := m.resolvePlatformAccountLocked(key.Owner, header.PlatformID, key.Source.Provider)
		if m.roomBusyLocked(key.Owner) || !exists || latest.Metadata().Version != retired.Metadata().Version || readErr != nil || active != nil || selectErr != nil || !reflect.DeepEqual(selected, account) {
			return retired, ErrConflict
		}
		if saved, ok := m.notificationGroups[key.Owner][notificationScopeFor(header.PlatformID, header.Target)]; ok && saved.BackfillLocked && saved.Config.BackfillStart.IsZero() {
			_, _, baseline := m.notificationGroup().Backfill(platforms.NotificationNative(current))
			cfg = native.WithBackfill(plan.Config, 0, baseline)
		} else {
			cfg = plan.Config
		}
		current = nil
		plan.Config = cfg
		plan.Replacement = false

	}
	if err = m.checkPlatformMemberContextLocked(ctx); err != nil {
		return nil, err
	}
	if err = m.validateNotificationTargetLocked(ctx, key.Owner, header.Target, header.Enabled); err != nil {
		return nil, err
	}
	next, err := app.Configure(key.Owner, platforms.NotificationNative(current), account, plan.Config, plan.Evidence, m.notifications.Now(), m.notifications.Source(key.Source).Schema())
	if err != nil {
		return nil, notificationRoomError(err)
	}
	if next == nil {
		return nil, ErrInvalid
	}
	meta := next.Metadata()
	if meta.Key.Owner != key.Owner || meta.Key.Source != key.Source || meta.PlatformID != header.PlatformID || meta.Target != header.Target || meta.Retired {
		return nil, ErrInvalid
	}
	if err = m.saveNotificationLocked(next, current); err != nil {
		return next, err
	}
	done := m.notifications.ChangedLocked(meta.Key)
	m.mu.Unlock()
	if done != nil {
		err = notification.Wait(ctx, []<-chan struct{}{done})
	}
	m.mu.Lock()
	if err != nil {
		return next, err
	}
	m.notifications.EnsureLocked(meta.Key)
	return next, nil
}
func sameNotificationRevision(a, b notification.State) bool {
	return (a == nil) == (b == nil) && (a == nil || a.Metadata().Key == b.Metadata().Key && a.Metadata().Version == b.Metadata().Version)
}

func (m *roomManager) syncGroupChannel(ctx context.Context, key notification.Key, version uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.roomBusyLocked(key.Owner) {
		return ErrBusy
	}
	state, ok := m.notifications.StateLocked(key)
	if !ok || state.Metadata().Retired || state.Metadata().Version != version {
		return ErrIdentity
	}
	app, ok := m.platformCatalog.NotificationApplication(key.Source)
	if !ok || app.ChannelConfiguration == nil {
		return ErrRequest
	}
	native := app.ChannelConfiguration
	if native.ReconfigureOnSync && !state.Metadata().Enabled {
		return ErrIdentity
	}
	if err := m.checkNotificationTargetLocked(ctx, key.Owner, state.Metadata().Target); err != nil {
		return err
	}
	if !native.ReconfigureOnSync {
		adapter := m.notificationAdapters[key.Source]
		if _, err := adapter.Admit(ctx, platforms.NotificationNative(state)); err != nil {
			return notificationRoomError(err)
		}
		next, changed, err := app.Sync(platforms.NotificationNative(state))
		if err != nil {
			return notificationRoomError(err)
		}
		if err = m.saveNotificationLocked(next, state); err != nil {
			return notificationRoomError(err)
		}
		if changed {
			m.notifications.ChangedLocked(key)
		}
		m.notifications.WakeLocked(key)
		return nil
	}
	account, _, err := m.resolvePlatformAccountLocked(key.Owner, state.Metadata().PlatformID, key.Source.Provider)
	if err == nil && !native.BindingMatches(platforms.NotificationNative(state), account) {
		err = notification.ErrConflict
	}
	if err != nil {
		if errors.Is(err, notification.ErrConflict) || errors.Is(err, platform.ErrCredential) {
			if e := m.saveNotificationLocked(native.ScopeFailed(platforms.NotificationNative(state), err), state); e != nil {
				return notificationRoomError(e)
			}
		}
		return notificationRoomError(err)
	}
	view := app.View(key.Owner, platforms.NotificationNative(state), m.notifications.Now(), m.config.inboxExpiry.Resolved(), m.notifications.Source(key.Source).Schema())
	plan, err := native.Prepare(view.Config, platforms.NotificationNative(state), account)
	if err != nil {
		return notificationRoomError(err)
	}
	next, err := app.Configure(key.Owner, platforms.NotificationNative(state), account, plan.Config, plan.Evidence, m.notifications.Now(), m.notifications.Source(key.Source).Schema())
	if err == nil {
		err = m.saveNotificationLocked(next, state)
	}
	var done <-chan struct{}
	if err == nil {
		done = m.notifications.ChangedLocked(key)
	}
	m.mu.Unlock()
	if err == nil && done != nil {
		err = notification.Wait(ctx, []<-chan struct{}{done})
	}
	m.mu.Lock()
	if err != nil {
		return notificationRoomError(err)
	}
	m.notifications.WakeLocked(key)
	return nil
}
