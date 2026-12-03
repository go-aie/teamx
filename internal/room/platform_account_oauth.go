package room

import (
	"context"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"strings"
	"time"
)

func (m *roomManager) nativeOAuthAccountLocked(expected registry.Account) (registry.Account, registry.OAuthCredential, error) {
	if err := m.withOAuthGrantOwnerLocked(expected.Authorization.OwnerUserID, func() error { return nil }); err != nil {
		return registry.Account{}, registry.OAuthCredential{}, err
	}
	if m.closing {
		return registry.Account{}, registry.OAuthCredential{}, ErrClosing
	}
	if err := m.store.check(true); err != nil {
		return registry.Account{}, registry.OAuthCredential{}, err
	}
	auth := m.connectionProviders[expected.Identity.Provider].Authorization
	if auth == nil || m.config.hostTools.restricted || m.config.access != nil && m.config.access.config.Deployment.Mode == "multi-user" {
		return registry.Account{}, registry.OAuthCredential{}, ErrIdentity
	}
	f, err := m.platforms.Load()
	if err != nil {
		return registry.Account{}, registry.OAuthCredential{}, err
	}
	for _, c := range f.Platforms {
		if c.ID == expected.PlatformID {
			a, err := registry.ResolveAuthorization(f, c)
			if err != nil {
				return a, registry.OAuthCredential{}, err
			}
			if a != expected || a.Authorization.Provider != expected.Identity.Provider {
				return a, registry.OAuthCredential{}, ErrConflict
			}
			cred, app, err := registry.OAuthRecord(f, c.CredentialID)
			if err == nil && (!auth.Schema.Application(app) || cred.Subject != a.Identity.ID) {
				err = ErrIdentity
			}
			if err == nil && m.config.access != nil {
				if cred.SpaceID != m.config.access.space.SpaceID || cred.OwnerUserID != m.config.access.subject().UserID {
					err = ErrIdentity
				}
			}
			return a, cred, err
		}
	}
	return registry.Account{}, registry.OAuthCredential{}, ErrConflict
}

// Native consumers use the same Call owner, flight map and private writer.
// Their protocol contribution supplies refresh; the host never selects URLs.
func (m *roomManager) acquireAccountAccess(ctx context.Context, owner RoomIdentity, expected registry.Account, use time.Duration) (context.Context, platform.AccessCredential, func() error, error) {
	if m.connectionProviders[expected.Identity.Provider].Authorization == nil {
		return nil, platform.AccessCredential{}, nil, ErrRequest
	}
	refreshed := false
	for {
		m.mu.Lock()
		a, cred, err := m.nativeOAuthAccountLocked(expected)
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			m.mu.Unlock()
			return nil, platform.AccessCredential{}, nil, err
		}
		id := a.Authorization.CredentialID
		if f := m.oauthFlights[id]; f != nil {
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, platform.AccessCredential{}, nil, ctx.Err()
			case <-f.done:
			}
			if f.err != nil {
				return nil, platform.AccessCredential{}, nil, f.err
			}
			refreshed = true
			continue
		}
		if cred.State != "active" {
			m.mu.Unlock()
			return nil, platform.AccessCredential{}, nil, platform.ErrCredential
		}
		if cred.ExpiresAt.After(time.Now().Add(use + oauthRefreshWindow)) {
			callCtx, cancel := context.WithTimeout(ctx, use)
			call := &platformCall{owner: owner, platformID: a.PlatformID, tool: "oauth-token", account: a}
			call.Call = m.platformCalls.Register(call, cancel)
			lease := &gitlabTokenLease{account: a, ctx: callCtx, call: call, credential: platform.AccessCredential{Kind: "oauth", Token: platform.NewSecret(cred.AccessToken)}}
			if m.oauthLeases == nil {
				m.oauthLeases = map[string]map[*gitlabTokenLease]bool{}
			}
			if m.oauthLeases[id] == nil {
				m.oauthLeases[id] = map[*gitlabTokenLease]bool{}
			}
			m.oauthLeases[id][lease] = true
			m.mu.Unlock()
			return callCtx, lease.credential, func() error {
				m.mu.Lock()
				defer m.mu.Unlock()
				_, _, err := m.nativeOAuthAccountLocked(lease.account)
				if err == nil {
					err = lease.ctx.Err()
				}
				delete(m.oauthLeases[id], lease)
				if len(m.oauthLeases[id]) == 0 {
					delete(m.oauthLeases, id)
				}
				m.finishPlatformCallLocked(call)
				lease.credential = platform.AccessCredential{}
				return err
			}, nil
		}
		if refreshed {
			m.mu.Unlock()
			return nil, platform.AccessCredential{}, nil, platform.ErrCredential
		}
		refreshCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		flight := &oauthRefreshFlight{done: make(chan struct{}), cancel: cancel}
		if m.oauthFlights == nil {
			m.oauthFlights = map[string]*oauthRefreshFlight{}
		}
		m.oauthFlights[id] = flight
		call := &platformCall{owner: owner, platformID: a.PlatformID, tool: "oauth-refresh", account: a}
		call.Call = m.platformCalls.Register(call, cancel)
		ticket, err := m.platforms.BeginOAuthRefresh(a.Authorization)
		auth := m.connectionProviders[a.Identity.Provider].Authorization
		transport := m.platformHTTP
		m.mu.Unlock()
		if err == nil {
			var material platform.OAuthTokens
			// Google's refresh grant does not rotate the refresh token on every use.
			// Transient failures return to active through the original private writer.
			for attempt := 0; attempt < 3; attempt++ {
				material, err = auth.Refresh(refreshCtx, ticket.Application, ticket.RefreshToken, strings.Fields(ticket.Evidence.Scopes), transport)
				if err == nil || auth.RefreshOutcome(err) != "retry" || refreshCtx.Err() != nil {
					break
				}
				select {
				case <-refreshCtx.Done():
				case <-time.After(time.Duration(attempt+1) * 150 * time.Millisecond):
				}
			}
			m.mu.Lock()
			outcome := auth.RefreshOutcome(err)
			if _, _, check := m.nativeOAuthAccountLocked(expected); check != nil {
				outcome = "reauthorization_required"
				if err == nil {
					err = check
				}
			}
			commitErr := m.platforms.CompleteOAuthRefresh(ticket, material, outcome)
			if commitErr != nil {
				err = commitErr
			}
			m.mu.Unlock()
		}
		cancel()
		m.mu.Lock()
		flight.err = err
		delete(m.oauthFlights, id)
		close(flight.done)
		m.finishPlatformCallLocked(call)
		m.mu.Unlock()
		if err != nil {
			return nil, platform.AccessCredential{}, nil, err
		}
		refreshed = true
	}
}

// The user lifecycle and this final grant write share the user directory gate.
// Disabling a user cannot interleave between its final check and activation of
// a grant. No network call or application lookup runs inside this callback.
func (m *roomManager) withOAuthGrantOwnerLocked(owner string, commit func() error) error {
	a := m.config.access
	if a == nil {
		return commit()
	}
	subject := a.subject()
	if owner != "" && owner != subject.UserID {
		return ErrIdentity
	}
	if a.revoked.Load() {
		return ErrIdentity
	}
	users := a.authority().users
	if users == nil {
		if _, err := a.authorizeSpace(subject, a.space.SpaceID); err != nil {
			return err
		}
		return commit()
	}
	users.mu.Lock()
	defer users.mu.Unlock()
	if users.failed || a.revoked.Load() || a.identity == nil || a.identity.Space.Status != "active" || a.identity.Space.ID != a.space.SpaceID || a.space.OwnerUserID != subject.UserID || a.identity.Space.OwnerUserID != subject.UserID {
		return ErrIdentity
	}
	for _, entry := range users.saved.Users {
		if entry.ID == subject.UserID && entry.Status == "active" && entry.AuthVersion == subject.AuthVersion {
			return commit()
		}
	}
	return ErrIdentity
}
