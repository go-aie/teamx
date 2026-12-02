package room

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Native output is discarded on failure; stderr never crosses the diagnostics boundary.
type notificationExecutionError string

func (e notificationExecutionError) Error() string            { return string(e) }
func (e notificationExecutionError) NotificationCode() string { return string(e) }

type notificationOutput struct {
	mu       sync.Mutex
	data     []byte
	limit    int
	cancel   context.CancelFunc
	overflow bool
}

func (b *notificationOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.data)+len(p) > b.limit {
		b.overflow = true
		b.cancel()
		return 0, errors.New("output_limit")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}
func (m *roomManager) executeNotificationAccount(ctx context.Context, access platforms.NotificationAccess, args ...string) ([]byte, error) {
	m.mu.Lock()
	if m.closing || m.roomBusyLocked(access.Key.Owner) {
		m.mu.Unlock()
		return nil, ErrBusy
	}
	a, _, err := m.resolvePlatformAccountLocked(access.Key.Owner, access.Account.PlatformID, access.Key.Source.Provider)
	if err != nil || !notificationAccountMatches(a, access.Account, false) || a.CLIProfile == nil {
		m.mu.Unlock()
		return nil, notification.ErrConflict
	}
	if err = m.checkNotificationTargetLocked(ctx, access.Key.Owner, access.Target); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if access.Key.SubscriptionID != "" {
		key := notification.Key{Owner: access.Key.Owner, Source: access.Key.Source, SubscriptionID: access.Key.SubscriptionID}
		state, ok := m.notifications.StateLocked(key)
		if !ok || !state.Metadata().Enabled || state.Metadata().Target != access.Target {
			m.mu.Unlock()
			return nil, notification.ErrConflict
		}
	}
	reader, ok := m.connectionProviders[access.Key.Source.Provider].Runtime.Native.(interface {
		PrepareCredentials(context.Context, platforms.ConnectionEnvironment, registry.Account, tool.Definition, string) (map[string]string, error)
	})
	app, selected := m.platformCatalog.NotificationApplication(access.Key.Source)
	if !ok || !selected || app.Process == nil || m.connectionProviders[access.Key.Source.Provider].Runtime.Program == nil {
		m.mu.Unlock()
		return nil, ErrRequest
	}
	execution, err := m.connectionProviders[access.Key.Source.Provider].Runtime.Program(m.connectionEnvironment(), a.CLIProfile)
	if err != nil {
		m.mu.Unlock()
		return nil, notificationExecutionError("cli_unavailable")
	}
	use, cancel := notification.QueryContext(ctx, 30*time.Second)
	call := &platformCall{owner: access.Key.Owner, tool: access.Key.Source.Provider, platformID: a.PlatformID, account: a, agentID: access.Target.AgentID, membershipID: access.Target.MembershipID, subscription: notification.Key{Owner: access.Key.Owner, Source: access.Key.Source, SubscriptionID: access.Key.SubscriptionID}}
	call.Call = m.platformCalls.Register(call, cancel)
	environment := m.connectionEnvironment()
	m.mu.Unlock()
	defer m.finishPlatformCall(call)
	defer cancel()
	out := &notificationOutput{limit: app.Process.OutputLimit, cancel: cancel}
	stderr := &notificationOutput{limit: 64 << 10, cancel: cancel}
	var preparation error
	p := tool.Process{TempRoot: m.config.platformTempRoot, Definition: execution, Output: out, Error: stderr, Prepare: func(ctx context.Context, private string) (map[string]string, error) {
		values, e := reader.PrepareCredentials(ctx, environment, a, execution, private)
		preparation = e
		return values, e
	}}
	code := p.Run(use, args)
	if preparation != nil {
		return nil, app.Process.Error(code, out.data, preparation)
	}
	if out.overflow || stderr.overflow {
		return nil, notificationExecutionError("output_limit")
	}
	if use.Err() != nil {
		return nil, use.Err()
	}
	if code != 0 {
		return nil, app.Process.Error(code, out.data, nil)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, _, e := m.resolvePlatformAccountLocked(access.Key.Owner, access.Account.PlatformID, access.Key.Source.Provider)
	if e != nil || !notificationAccountMatches(current, access.Account, true) {
		return nil, notification.ErrConflict
	}
	if e = m.checkNotificationTargetLocked(ctx, access.Key.Owner, access.Target); e != nil {
		return nil, e
	}
	return out.data, nil
}
