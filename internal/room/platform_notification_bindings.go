package room

import (
	"context"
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
	if a.Key.Source.Provider != "gitlab" {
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
	r, err := m.gitlabAccountRead(a.Key.Owner, account, secret)(ctx, path, q, h, limit)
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
