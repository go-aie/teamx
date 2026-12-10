package room

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func (m *roomManager) executeNotificationAccount(ctx context.Context, access platforms.NotificationAccess, args ...string) ([]byte, error) {
	m.mu.Lock()
	// Notification admission remains with its original owner, including Target
	// and enabled subscription checks. The process mechanism owns no business gate.
	check := func(version bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if m.closing || m.roomBusyLocked(access.Key.Owner) {
			return ErrBusy
		}
		a, _, err := m.resolvePlatformAccountLocked(access.Key.Owner, access.Account.PlatformID, access.Key.Source.Provider)
		if err != nil || !notificationAccountMatches(a, access.Account, version) || a.CLIProfile == nil {
			return notification.ErrConflict
		}
		if err = m.checkNotificationTargetLocked(ctx, access.Key.Owner, access.Target); err != nil {
			return err
		}
		if access.Key.SubscriptionID != "" {
			state, ok := m.notifications.StateLocked(access.Key)
			if !ok || !state.Metadata().Enabled || state.Metadata().Target != access.Target {
				return notification.ErrConflict
			}
		}
		return nil
	}
	if err := check(false); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	a, _, err := m.resolvePlatformAccountLocked(access.Key.Owner, access.Account.PlatformID, access.Key.Source.Provider)
	runtime := m.connectionProviders[access.Key.Source.Provider].Runtime
	_, selected := m.platformCatalog.NotificationApplication(access.Key.Source)
	if err != nil || !selected || runtime.AccountProcess == nil || runtime.Program == nil {
		m.mu.Unlock()
		return nil, ErrRequest
	}
	use, cancel := notification.QueryContext(ctx, 30*time.Second)
	call := &platformCall{owner: access.Key.Owner, tool: access.Key.Source.Provider, platformID: a.PlatformID, account: a, agentID: access.Target.AgentID, membershipID: access.Target.MembershipID, subscription: access.Key}
	call.Call = m.platformCalls.Register(call, cancel)
	environment := m.platformExecutionEnvironment()
	m.mu.Unlock()
	defer m.finishPlatformCall(call)
	defer cancel()
	data, err := m.runAccountProcess(use, a, runtime, environment, args)
	m.mu.Lock()
	defer m.mu.Unlock()
	if checkErr := check(true); checkErr != nil {
		return nil, checkErr
	}
	return data, err
}
