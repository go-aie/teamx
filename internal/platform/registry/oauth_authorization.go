package registry

import (
	"github.com/go-aie/teamx/internal/platform"
	"slices"
	"time"
)

// ConfigureOAuthApplication accepts only a selected provider's private protocol
// DTO. Client imports do not save a grant or enable a member.
func (m *Manager) ConfigureOAuthApplication(app OAuthApplication) (OAuthApplication, error) {
	s, ok := m.oauthSchemas[app.Provider]
	if !ok || s.Application == nil || !s.Application(app) || !validScopes(app.Scopes) || m.oauthSpaceID != "" {
		return OAuthApplication{}, ErrRequest
	}
	f, err := m.Load()
	if err != nil {
		return OAuthApplication{}, err
	}
	for _, a := range f.OAuthApplications {
		if a.Provider == app.Provider {
			if a.ClientID == app.ClientID && a.ClientSecret == app.ClientSecret && a.ClientType == app.ClientType && a.Origin == app.Origin && slices.Equal(a.Scopes, app.Scopes) {
				return a, nil
			}
			// Application replacement requires a separate impact acknowledgement.
			return OAuthApplication{}, ErrConflict
		}
	}
	app.ID, err = newOpaqueID()
	if err != nil {
		return OAuthApplication{}, err
	}
	app.Version = 1
	f.OAuthApplications = append(f.OAuthApplications, app)
	if _, err = m.validateSnapshot(f); err != nil {
		return OAuthApplication{}, err
	}
	return app, m.save(f)
}

type AuthorizationTicket struct {
	app                                   OAuthApplication
	target, name, operation, owner, space string
	expected                              *Record
}

func (m *Manager) BeginAuthorization(appID, target string, version uint64, name, operation, owner, space string) (AuthorizationTicket, error) {
	f, err := m.Load()
	if err != nil {
		return AuthorizationTicket{}, err
	}
	t := AuthorizationTicket{target: target, name: name, operation: operation, owner: owner, space: space}
	if !validRestartID(target) || !validRestartID(operation) || m.oauthSpaceID != "" || space != "" && !validRestartID(space) {
		return t, ErrRequest
	}
	for _, a := range f.OAuthApplications {
		if a.ID == appID {
			t.app = a
		}
	}
	if t.app.Provider == "" || m.oauthSchemas[t.app.Provider].Application == nil {
		return t, ErrRequest
	}
	if _, _, err = m.normalize(name, t.app.Provider, t.app.Origin); err != nil {
		return t, err
	}
	for _, c := range f.Platforms {
		if c.ID == target {
			if c.Provider != t.app.Provider || c.Version != version || c.URL != t.app.Origin {
				return t, ErrConflict
			}
			copy := c
			t.expected = &copy
		}
	}
	if t.expected == nil && version != 0 {
		return t, ErrConflict
	}
	return t, nil
}
func (t AuthorizationTicket) Application() OAuthApplication { return t.app }

// CompleteAuthorization is the existing private writer's commit boundary. The
// native adapter can supply protocol evidence but cannot choose another target.
func (m *Manager) CompleteAuthorization(t AuthorizationTicket, v platform.Validation, tokens platform.OAuthTokens) (platform.Platform, error) {
	f, err := m.Load()
	if err != nil {
		return platform.Platform{}, err
	}
	s, ok := m.oauthSchemas[t.app.Provider]
	if !ok || s.Subject == nil || !s.Subject(v.Account.ID) || !validValidation(v) || v.Status != "valid" || v.UserID != 0 || v.Account.Provider != t.app.Provider || v.Account.Instance != t.app.Origin || !platform.ValidCredential(tokens.AccessToken.Reveal()) || !platform.ValidCredential(tokens.RefreshToken.Reveal()) || !tokens.ExpiresAt.After(time.Now()) || !validScopes(tokens.Scopes) {
		return platform.Platform{}, ErrInvalid
	}
	if !slices.ContainsFunc(f.OAuthApplications, func(a OAuthApplication) bool {
		return a.ID == t.app.ID && a.ClientID == t.app.ClientID && a.ClientSecret == t.app.ClientSecret && a.Version == t.app.Version
	}) {
		return platform.Platform{}, ErrConflict
	}
	if s.GrantedScopes == nil || !s.GrantedScopes(tokens.Scopes) {
		return platform.Platform{}, ErrInvalid
	}
	index := -1
	for i, c := range f.Platforms {
		if c.ID == t.target {
			index = i
		}
	}
	if (index >= 0) != (t.expected != nil) {
		return platform.Platform{}, ErrConflict
	}
	var c Record
	if t.expected != nil {
		c = f.Platforms[index]
		old := *t.expected
		if c.Version != old.Version || c.Generation != old.Generation || c.CredentialVersion != old.CredentialVersion || c.CredentialID != old.CredentialID || c.Validation.Account != v.Account {
			return platform.Platform{}, ErrConflict
		}
	} else {
		// First release explicitly supports one Google account per service.
		if slices.ContainsFunc(f.Platforms, func(c Record) bool { return c.Provider == t.app.Provider }) {
			return platform.Platform{}, ErrConflict
		}
		generation, e := newOpaqueID()
		if e != nil {
			return platform.Platform{}, e
		}
		entry, e := m.newToolEntry(t.app.Provider)
		if e != nil {
			return platform.Platform{}, e
		}
		c = Record{Platform: platform.Platform{ID: t.target, Name: t.name, Provider: t.app.Provider, URL: t.app.Origin, ToolEntryID: entry}, Generation: generation}
	}
	var cred OAuthCredential
	if c.CredentialID != "" {
		cred, _, err = OAuthRecord(f, c.CredentialID)
		if err != nil {
			return platform.Platform{}, err
		}
	}
	if cred.ID == "" {
		cred.ID, err = newOpaqueID()
		if err != nil {
			return platform.Platform{}, err
		}
		cred.ApplicationID = t.app.ID
		cred.Provider = t.app.Provider
		cred.Subject = v.Account.ID
	}
	if cred.ApplicationID != t.app.ID || cred.Subject != v.Account.ID || cred.GrantGeneration == ^uint64(0) || cred.TokenRevision == ^uint64(0) || c.Version == ^uint64(0) || c.CredentialVersion == ^uint64(0) {
		return platform.Platform{}, ErrConflict
	}
	if cred.AccessToken != "" && cred.AccessToken != tokens.AccessToken.Reveal() {
		if _, e := addOAuthCleanup(&f, t.app, cred.AccessToken, "manual"); e != nil {
			return platform.Platform{}, e
		}
	}
	cred.OwnerUserID, cred.SpaceID, cred.OperationID = t.owner, t.space, t.operation
	cred.GrantGeneration++
	cred.TokenRevision++
	cred.State = "active"
	cred.RefreshAttemptID = ""
	cred.Scopes = slices.Clone(tokens.Scopes)
	cred.AccessToken = tokens.AccessToken.Reveal()
	cred.RefreshToken = tokens.RefreshToken.Reveal()
	cred.ExpiresAt = tokens.ExpiresAt
	if c.CredentialID == "" {
		f.OAuthCredentials = append(f.OAuthCredentials, cred)
	} else {
		replaceOAuth(&f, cred)
	}
	c.Version++
	c.CredentialVersion++
	c.CredentialKind = "oauth"
	c.CredentialID = cred.ID
	c.CredentialConfigured = true
	c.Validation = v
	c.CLIProfile = nil
	c.IdentityBinding = &IdentityBinding{Generation: c.Generation, CredentialVersion: c.CredentialVersion, CredentialFingerprint: oauthFingerprint(authorization(t.app, cred))}
	if index < 0 {
		f.Platforms = append(f.Platforms, c)
	} else {
		f.Platforms[index] = c
	}
	if _, err = m.validateSnapshot(f); err != nil {
		return platform.Platform{}, err
	}
	return c.Platform, m.save(f)
}

// StopAuthorization stops local use. It intentionally makes no assertion about
// Google-side revocation, which may affect other applications/connections.
func (m *Manager) StopAuthorization(id string) error {
	f, e := m.Load()
	if e != nil {
		return e
	}
	c, a, e := OAuthRecord(f, id)
	if e != nil {
		return e
	}
	if a.Provider == "" || m.oauthSchemas[a.Provider].Application == nil {
		return ErrRequest
	}
	if c.State == "logged_out" {
		return nil
	}
	if c.GrantGeneration == ^uint64(0) {
		return ErrCapacity
	}
	c.State = "logged_out"
	c.AccessToken = ""
	c.RefreshToken = ""
	c.RefreshAttemptID = ""
	c.ExpiresAt = time.Time{}
	c.GrantGeneration++
	replaceOAuth(&f, c)
	for i, p := range f.Platforms {
		if p.CredentialID == id {
			if p.Version == ^uint64(0) || p.CredentialVersion == ^uint64(0) {
				return ErrCapacity
			}
			p.Version++
			p.CredentialVersion++
			p.CredentialConfigured = false
			p.IdentityBinding = &IdentityBinding{Generation: p.Generation, CredentialVersion: p.CredentialVersion, CredentialFingerprint: oauthFingerprint(authorization(a, c))}
			f.Platforms[i] = p
		}
	}
	if _, e = m.validateSnapshot(f); e != nil {
		return e
	}
	return m.save(f)
}

// RecoverNativeRefreshes runs only at startup. Native schemas explicitly opt in
// to reusable refresh grants; historical rotating GitLab grants stay frozen.
func (m *Manager) RecoverNativeRefreshes() error {
	f, e := m.Load()
	if e != nil {
		return e
	}
	changed := false
	for i, c := range f.OAuthCredentials {
		if c.Provider != "" && m.oauthSchemas[c.Provider].ReusableRefresh && c.State == "refresh_pending" {
			c.State = "active"
			c.RefreshAttemptID = ""
			f.OAuthCredentials[i] = c
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return m.save(f)
}

// RequireAuthorization blocks only the exact observed grant. A transient read
// error never enters this writer; intent and stable connection identity remain.
func (m *Manager) RequireAuthorization(expected platform.AuthorizationEvidence) error {
	f, e := m.Load()
	if e != nil {
		return e
	}
	c, a, e := OAuthRecord(f, expected.CredentialID)
	if e != nil {
		return e
	}
	if a.Provider == "" || authorization(a, c) != expected || c.State == "logged_out" {
		return ErrConflict
	}
	c.State = "reauthorization_required"
	replaceOAuth(&f, c)
	return m.save(f)
}

// RejectAccess expires only the rejected token of the still-current grant.
// Concurrent readers observing an older token cannot expire a newly refreshed
// one. The next lease acquisition uses the existing single refresh owner.
func (m *Manager) RejectAccess(expected platform.AuthorizationEvidence, rejected platform.Secret) error {
	f, e := m.Load()
	if e != nil {
		return e
	}
	c, a, e := OAuthRecord(f, expected.CredentialID)
	if e != nil {
		return e
	}
	if a.Provider == "" || authorization(a, c) != expected || (c.State != "active" && c.State != "refresh_pending") {
		return ErrConflict
	}
	if c.State == "refresh_pending" {
		return nil
	}
	if c.AccessToken != rejected.Reveal() {
		return nil
	}
	c.ExpiresAt = time.Now().UTC()
	replaceOAuth(&f, c)
	return m.save(f)
}
