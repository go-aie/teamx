package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/platform"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// All execution bindings follow the selected source declaration. Construction
// neither probes an account nor creates another native runtime/client queue.
func (m *roomManager) notificationExecution(id notification.SourceID) platforms.NotificationExecution {
	return platforms.NotificationExecution{Runtime: m.connectionProviders[id.Provider].Runtime,
		Read: func(ctx context.Context, a platforms.NotificationAccess, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
			if a.Key.Source != id {
				return platforms.SelectionHTTPResponse{}, notification.ErrIdentity
			}
			return m.readNotificationAccount(ctx, a, path, q, h, limit)
		},
		Execute: func(ctx context.Context, a platforms.NotificationAccess, args ...string) ([]byte, error) {
			if a.Key.Source != id {
				return nil, notification.ErrIdentity
			}
			return m.executeNotificationAccount(ctx, a, args...)
		}}
}
func notificationAccountMatches(a registry.Account, b notification.Account, version bool) bool {
	return a.PlatformID == b.PlatformID && a.Generation == b.Generation && (!version || a.PlatformVersion == b.PlatformVersion) && a.CredentialVersion == b.CredentialVersion && a.CredentialFingerprint == b.CredentialFingerprint && (!b.Identity.Valid() || a.Identity == b.Identity) && (b.URL == "" || a.URL == b.URL) && (b.UserID == 0 || a.UserID == b.UserID) && (b.Username == "" || a.Username == b.Username)
}
func (m *roomManager) readNotificationAccount(ctx context.Context, a platforms.NotificationAccess, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
	native := m.connectionProviders[a.Key.Source.Provider].Runtime.NotificationRead
	if native != nil {
		return m.readNativeNotificationAccount(ctx, a, path, q, h, limit)
	}
	if m.connectionProviders[a.Key.Source.Provider].Runtime.AccountHTTP == nil {
		return platforms.SelectionHTTPResponse{}, ErrRequest
	}
	if err := ctx.Err(); err != nil {
		return platforms.SelectionHTTPResponse{}, err
	}
	m.mu.Lock()
	account, secret, err := m.resolvePlatformAccountLocked(a.Key.Owner, a.Account.PlatformID, a.Key.Source.Provider)
	if a.Project != nil {
		r, e := m.resolveProjectPlatformLocked(a.Key.Owner, *a.Project)
		err = e
		account = r.account
	}
	if err == nil && !notificationAccountMatches(account, a.Account, true) {
		if a.Project != nil {
			err = ErrConflict
		} else {
			err = notification.ErrBusy
		}
	}
	m.mu.Unlock()
	if err != nil {
		return platforms.SelectionHTTPResponse{}, err
	}
	r, err := m.sourceAccountRead(a.Key.Owner, account, secret)(ctx, path, q, h, limit)
	m.mu.Lock()
	current, _, check := m.resolvePlatformAccountLocked(a.Key.Owner, a.Account.PlatformID, a.Key.Source.Provider)
	if a.Project != nil {
		r, e := m.resolveProjectPlatformLocked(a.Key.Owner, *a.Project)
		check = e
		current = r.account
	}
	m.mu.Unlock()
	if check != nil {
		return platforms.SelectionHTTPResponse{}, check
	}
	if !notificationAccountMatches(current, a.Account, true) {
		if a.Project != nil {
			return platforms.SelectionHTTPResponse{}, ErrConflict
		}
		return platforms.SelectionHTTPResponse{}, notification.ErrBusy
	}
	return platforms.SelectionHTTPResponse{Data: r.Data, Header: r.Header, Status: r.Status, Bytes: r.Bytes}, err
}

// Native notification reads share the tool grant/refresh owner. Admission is
// checked before and after I/O; StepHost also rechecks at durable commit.
func (m *roomManager) readNativeNotificationAccount(ctx context.Context, a platforms.NotificationAccess, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
	if a.Project != nil || len(h) != 0 || limit <= 0 || limit > 4<<20 {
		return platforms.SelectionHTTPResponse{}, ErrRequest
	}
	check := func() (registry.Account, error) {
		s, ok := m.notifications.StateLocked(a.Key)
		if !ok || s.Metadata().Target != a.Target || !s.Metadata().Enabled || a.Version == 0 || s.Metadata().Version != a.Version {
			return registry.Account{}, notification.ErrConflict
		}
		scope, e := m.admitPlatformNotificationLocked(ctx, s)
		if e != nil {
			return registry.Account{}, e
		}
		if !scope.Current {
			return registry.Account{}, notification.ErrBusy
		}
		account, _, e := m.resolvePlatformAccountLocked(a.Key.Owner, a.Account.PlatformID, a.Key.Source.Provider)
		if e == nil && !notificationAccountMatches(account, a.Account, true) {
			e = notification.ErrConflict
		}
		return account, e
	}
	m.mu.Lock()
	account, e := check()
	transport := m.platformHTTP
	m.mu.Unlock()
	if e != nil {
		return platforms.SelectionHTTPResponse{}, e
	}
	read := m.connectionProviders[a.Key.Source.Provider].Runtime.NotificationRead
	b, e := m.readAdmittedAccount(ctx, a.Key.Owner, account, func(ctx context.Context, c platform.AccessCredential) (json.RawMessage, error) {
		return read(ctx, account, c, transport, path, q)
	})
	m.mu.Lock()
	_, after := check()
	m.mu.Unlock()
	if after != nil {
		return platforms.SelectionHTTPResponse{}, after
	}
	if e != nil {
		return platforms.SelectionHTTPResponse{}, e
	}
	if int64(len(b)) > limit {
		return platforms.SelectionHTTPResponse{}, ErrRequest
	}
	return platforms.SelectionHTTPResponse{Data: b, Status: 200, Bytes: int64(len(b))}, nil
}
