package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// This is the original grant owner's immutable admission and completion evidence,
// attached to the existing authentication run. Native session state stays in the
// selected runtime: no PKCE verifier, browser cookie, live URL or session table.
type oauthAuthorizationGrant struct {
	provider, owner, operationID, onboardingID, sessionID string
	app, previousApp                                      registry.OAuthApplication
	importID, targetID, name                              string
	records                                               []registry.Record
	references                                            map[string]string
	plan                                                  platforms.OAuthLoginPlan
	ctx                                                   context.Context
	applicationUse                                        registry.OAuthApplicationUse
	disconnect                                            bool
	routeState                                            string
	progress                                              *atomic.Pointer[platforms.AuthorizationProgress]
	outcome                                               platforms.OAuthAuthorizationOutcome
	connectErr                                            error
	savedLogout                                           []platform.Platform
}

func (m *roomManager) sourceRedirectLocked(provider string) (string, error) {
	endpoint := m.config.endpoint
	if m.config.access != nil {
		endpoint = m.config.access.public
	}
	setup := m.connectionProviders[provider].OAuthSetup
	if setup == nil {
		return "", ErrRequest
	}
	return setup.Redirect(endpoint)
}
func oauthReferencesFingerprint(refs []managedPlatformReference) string {
	data, _ := json.Marshal(refs)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func (m *roomManager) oauthReferencesLocked(records []registry.Record) ([]platforms.AuthenticationImpact, map[string]string, error) {
	affected := []platforms.AuthenticationImpact{}
	fingerprints := map[string]string{}
	for _, record := range records {
		refs, err := m.managedPlatformReferencesLocked(record.ID)
		if err != nil {
			return nil, nil, err
		}
		rooms := []RoomIdentity{}
		for _, ref := range refs {
			rooms = append(rooms, ref.RoomIdentity)
		}
		affected = append(affected, platforms.AuthenticationImpact{ID: record.ID, Version: record.Version, ReferencedRooms: rooms})
		fingerprints[record.ID] = oauthReferencesFingerprint(refs)
	}
	return affected, fingerprints, nil
}

func (m *roomManager) browserAuthorizationHost(provider string, caller Caller, canonical bool, operationID, installationID string) platforms.BrowserAuthorizationHost {
	spaceID, completionPrefix := "", ""
	if m.config.access != nil {
		spaceID = m.config.access.space.SpaceID
		if m.config.access.spaces != nil {
			completionPrefix = spaceRoute(spaceID)
		}
	}
	return platforms.BrowserAuthorizationHost{CompletionPrefix: completionPrefix, Caller: caller, Canonical: canonical, SpaceID: spaceID, OperationID: operationID, Transport: m.platformHTTP,
		Request: ErrRequest, Identity: ErrIdentity, Busy: ErrBusy, Conflict: ErrConflict, Capacity: ErrCapacity, Closing: ErrClosing,
		Prepare: func(ctx context.Context, sessionID, onboardingID string, input platforms.OAuthLoginInput, action string) (*platforms.OAuthAuthorizationGrant, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.prepareBrowserGrantLocked(ctx, provider, caller, operationID, installationID, sessionID, onboardingID, input, action)
		},
	}
}

func (m *roomManager) prepareBrowserGrantLocked(ctx context.Context, provider string, caller Caller, operationID, installationID, sessionID, onboardingID string, input platforms.OAuthLoginInput, action string) (*platforms.OAuthAuthorizationGrant, error) {
	if caller.Kind != "human" || !validText(caller.ID) || caller.MembershipID != "" || input.Owner != caller.ID {
		return nil, ErrIdentity
	}
	if m.closing {
		return nil, ErrClosing
	}
	if m.busy {
		return nil, ErrBusy
	}
	if err := m.store.check(true); err != nil {
		return nil, err
	}
	access := m.connectionProviders[provider].Runtime.OAuthAccess
	if !access.Complete() || access.PrepareLogin == nil || access.ValidateLogin == nil || access.Connected == nil {
		return nil, ErrRequest
	}
	source := m.sourceApplications(provider)
	if source.Managed() && input.ClientImportID != "" {
		return nil, ErrRequest
	}
	var onboarding platformOnboarding
	if onboardingID != "" {
		if action != "login" {
			return nil, ErrRequest
		}
		var err error
		onboarding, err = m.readOnboardingLocked(onboardingID, caller.ID)
		if err != nil {
			return nil, err
		}
		if onboarding.Cancelled || onboarding.Input.Provider != provider || input.ID != "" && input.ID != onboarding.PlatformID {
			return nil, ErrConflict
		}
	}
	file, err := m.platforms.Load()
	if err != nil {
		return nil, err
	}
	redirect, err := m.sourceRedirectLocked(provider)
	if err != nil {
		return nil, managedPlatformError(err)
	}
	plan, err := access.PrepareLogin(input, action, platforms.OAuthLoginHost{Snapshot: oauthPlanningSnapshot(file, provider, caller.ID), Source: source, Redirect: redirect, NewID: newOpaqueID, Onboarding: platforms.OAuthLoginOnboarding{ID: onboarding.ID, PlatformID: onboarding.PlatformID, Origin: onboarding.Input.Origin, Generation: onboarding.Generation}})
	if err != nil {
		return nil, managedPlatformError(err)
	}
	affected, refs, err := m.oauthReferencesLocked(plan.Records)
	if err != nil {
		return nil, err
	}
	if len(affected) != len(input.Affected) {
		return nil, ErrConflict
	}
	for _, v := range affected {
		if !slices.ContainsFunc(input.Affected, func(a platforms.AuthenticationImpact) bool {
			return a.ID == v.ID && a.Version == v.Version && slices.Equal(a.ReferencedRooms, v.ReferencedRooms)
		}) {
			return nil, ErrConflict
		}
	}
	if operationID != "" {
		op, err := m.readPlatformConnectLocked(operationID)
		if err != nil {
			return nil, err
		}
		if op.Source.Author.ID != caller.ID || op.Input.Provider != provider {
			return nil, ErrIdentity
		}
		plan.Input.ID = op.PlatformID
	}
	g := &oauthAuthorizationGrant{progress: new(atomic.Pointer[platforms.AuthorizationProgress]), provider: provider, owner: caller.ID, operationID: operationID, onboardingID: onboardingID, sessionID: sessionID, app: plan.Application, previousApp: plan.PreviousApplication, importID: plan.ImportID, targetID: plan.Input.ID, name: plan.Input.Name, records: plan.Records, references: refs, plan: plan, ctx: ctx, disconnect: action == "logout"}
	caps := &platforms.OAuthAuthorizationGrant{Plan: plan, Owner: g.owner, SessionID: sessionID, OperationID: operationID, OnboardingID: onboardingID, Progress: g.progress}
	if m.config.access != nil {
		caps.SpaceID = m.config.access.space.SpaceID
	}
	caps.Register = func(state string, cancel context.CancelFunc, done <-chan struct{}) (registry.OAuthApplicationUse, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if err := m.checkBrowserGrantLocked(g); err != nil {
			return nil, err
		}
		key := "browser:" + provider + ":" + sessionID
		if m.authenticationRuns == nil {
			m.authenticationRuns = map[string]authenticationRun{}
		}
		m.collectAuthenticationRunsLocked()
		if _, exists := m.authenticationRuns[key]; exists {
			return nil, ErrConflict
		}
		if !g.disconnect {
			use, err := source.Begin(ctx, g.app, sessionID)
			if err != nil {
				return nil, err
			}
			g.applicationUse, g.ctx = use, use.Context()
			if routes := m.authorizationCallbackRoutes(); routes != nil {
				if err := routes.register(provider, state, m.config.access.space, g.ctx); err != nil {
					use.Close()
					return nil, err
				}
			}
			g.routeState = state
		}
		m.authenticationRuns[key] = authenticationRun{cancel: cancel, done: done, authorization: g}
		return g.applicationUse, nil
	}
	caps.Consume = func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if routes := m.authorizationCallbackRoutes(); routes != nil {
			routes.remove(provider, g.routeState)
		}
		g.routeState = ""
	}
	caps.Check = func() error { m.mu.Lock(); defer m.mu.Unlock(); return m.checkBrowserGrantLocked(g) }
	caps.Commit = func(tokens platform.OAuthTokens, identity platform.Validation) (platforms.OAuthAuthorizationResult, error) {
		return m.commitBrowserGrant(g, tokens, identity)
	}
	caps.KeepCandidate = func(tokens platform.OAuthTokens) (string, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.platforms.KeepOAuthCandidate(g.app, tokens)
	}
	caps.Revoke = func(id string) string { return m.revokeBrowserCandidate(g, id) }
	caps.Logout = func() (platforms.OAuthAuthorizationLogout, error) { return m.logoutBrowserGrant(g) }
	caps.ObserveLogout = func() ([]json.RawMessage, bool) {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.observeBrowserLogoutLocked(g)
	}
	caps.Finish = func(out platforms.OAuthAuthorizationOutcome) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if routes := m.authorizationCallbackRoutes(); routes != nil {
			routes.remove(provider, g.routeState)
		}
		g.outcome = out
		m.finishSourceConnectLocked(g)
		return g.connectErr
	}
	caps.CompletionReference = func() string {
		m.mu.Lock()
		defer m.mu.Unlock()
		if g.operationID == "" {
			return "/#platform-settings"
		}
		op, err := m.readPlatformConnectLocked(g.operationID)
		if err != nil {
			return "/#platform-settings"
		}
		ref := map[string]any{"installation_id": installationID, "operator": g.owner, "room_id": op.RoomID, "room_instance": op.RoomInstance, "agent_id": op.AgentID, "membership_id": op.MembershipID, "operation_id": op.ID, "source_seq": op.Source.Seq}
		if m.config.access != nil && m.config.access.spaces != nil {
			ref["space_id"] = m.config.access.space.SpaceID
		}
		raw, _ := json.Marshal(ref)
		return "/#platform-connection=" + url.PathEscape(string(raw))
	}
	caps.Changed = func() { m.mu.Lock(); defer m.mu.Unlock(); m.authorizationChanged(g.owner) }
	return caps, nil
}
func (m *roomManager) checkBrowserGrantLocked(g *oauthAuthorizationGrant) error {
	if err := m.withOAuthGrantOwnerLocked(g.owner, func() error { return nil }); err != nil {
		return err
	}
	if m.closing {
		return ErrClosing
	}
	if err := m.checkSourceConnectLocked(g); err != nil {
		return err
	}
	if m.busy {
		return ErrBusy
	}
	if err := g.ctx.Err(); err != nil {
		return err
	}
	if err := m.store.check(true); err != nil {
		return err
	}
	redirect, err := m.sourceRedirectLocked(g.provider)
	if err != nil || redirect != g.app.RedirectURI {
		return ErrConflict
	}
	file, err := m.platforms.Load()
	if err != nil {
		return err
	}
	access := m.connectionProviders[g.provider].Runtime.OAuthAccess
	if !access.Complete() || access.ValidateLogin == nil {
		return ErrRequest
	}
	current, err := access.ValidateLogin(file, g.plan, g.owner, g.disconnect, m.sourceApplications(g.provider))
	if err != nil {
		return managedPlatformError(err)
	}
	if len(current) != len(g.records) {
		return ErrConflict
	}
	for _, want := range g.records {
		if !slices.ContainsFunc(current, func(c registry.Record) bool {
			return c.ID == want.ID && c.Generation == want.Generation && c.Version == want.Version && c.CredentialVersion == want.CredentialVersion && c.CredentialID == want.CredentialID
		}) {
			return ErrConflict
		}
		refs, err := m.managedPlatformReferencesLocked(want.ID)
		if err != nil {
			return err
		}
		if oauthReferencesFingerprint(refs) != g.references[want.ID] {
			return ErrConflict
		}
	}
	return nil
}
func (m *roomManager) browserGrantPhaseLocked(g *oauthAuthorizationGrant, stage string) {
	g.progress.Store(&platforms.AuthorizationProgress{Stage: stage})
	m.authorizationChanged(g.owner)
}
func (m *roomManager) settleBrowserGrantLocked(g *oauthAuthorizationGrant, pause *platformQueryPause) error {
	pending := append([]<-chan struct{}(nil), pause.pending...)
	seen := map[string]bool{}
	for _, record := range g.records {
		if !seen[record.CredentialID] {
			seen[record.CredentialID] = true
			if f := m.oauthFlights[record.CredentialID]; f != nil {
				f.cancel()
				pending = append(pending, f.done)
			}
		}
	}
	return m.settlePlatformQueryReceiptsLocked(pending)
}
func (m *roomManager) commitBrowserGrant(g *oauthAuthorizationGrant, tokens platform.OAuthTokens, identity platform.Validation) (out platforms.OAuthAuthorizationResult, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out.ErrorCode = "source_changed"
	if err = m.checkBrowserGrantLocked(g); err != nil {
		return
	}
	file, e := m.platforms.Load()
	if e != nil {
		err = e
		return
	}
	access := m.connectionProviders[g.provider].Runtime.OAuthAccess
	if access.Connected(file, g.targetID, g.app.Origin, identity.UserID) {
		err = registry.ErrAccountConnected
		out.ErrorCode = "account_already_connected"
		return
	}
	if err = m.checkpointSourceConnectLocked(g, identity); err != nil {
		out.ErrorCode = "account_mismatch"
		return
	}
	m.browserGrantPhaseLocked(g, "settling")
	ids := make([]string, 0, len(g.records))
	for _, c := range g.records {
		ids = append(ids, c.ID)
	}
	pause, pauseErr := m.invalidatePlatformQueriesLocked(ids...)
	defer pause.release()
	err = pauseErr
	if err == nil {
		err = m.settleBrowserGrantLocked(g, pause)
	}
	if err == nil {
		err = m.checkBrowserGrantLocked(g)
	}
	out.ErrorCode = "switch_unconfirmed"
	if err != nil {
		if errors.Is(err, errPlatformSettlement) {
			out.ErrorCode = "notification_settlement_pending"
		}
		return
	}
	m.browserGrantPhaseLocked(g, "committing")
	app := g.app
	if g.importID != "" {
		app.OwnerID = identity.UserID
	}
	var adopted []platform.Platform
	err = g.applicationUse.Commit(func() error {
		return m.withOAuthGrantOwnerLocked(g.owner, func() error {
			var e error
			adopted, e = m.platforms.CommitOAuthLogin(g.records, g.targetID, g.name, app, g.importID, g.owner, tokens, identity, g.sessionID)
			return e
		})
	})
	if err != nil {
		return
	}
	viewPending := false
	for _, c := range adopted {
		v, e := m.publicPlatformLocked(c)
		if e != nil {
			viewPending = true
			continue
		}
		raw, _ := json.Marshal(v)
		out.Platforms = append(out.Platforms, raw)
	}
	m.browserGrantPhaseLocked(g, "continuing")
	ids = nil
	recoveryErrors := map[string]error{}
	for _, c := range adopted {
		ids = append(ids, c.ID)
		recoveryErrors[c.ID] = m.resumeNotificationSubscriptionsLocked(c.ID, g.provider, true)
	}
	out.Followup = m.authorizationFollowupLocked(ids, recoveryErrors)
	if viewPending {
		out.Followup.ConnectionView = "pending"
	}
	pause.release()
	if g.onboardingID != "" {
		m.mu.Unlock()
		op, applyErr := m.applyOnboarding(g.ctx, g.onboardingID, g.owner)
		m.mu.Lock()
		out.Followup.Onboarding = "pending"
		if applyErr == nil && !op.Cancelled && op.Connection.Status == "connected" && onboardingFinished(op.Notifications) && onboardingFinished(op.Tool) {
			out.Followup.Onboarding = "completed"
		}
	}
	out.ErrorCode = ""
	return
}
func (m *roomManager) logoutBrowserGrant(g *oauthAuthorizationGrant) (out platforms.OAuthAuthorizationLogout, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out.ErrorCode = "logout_unconfirmed"
	if err = m.checkBrowserGrantLocked(g); err != nil {
		return
	}
	g.savedLogout, out.CleanupIDs, err = m.platforms.LogoutOAuth(g.records[0].CredentialID)
	if err != nil {
		return
	}
	for _, c := range g.savedLogout {
		v, e := m.publicPlatformLocked(c)
		if e != nil {
			err = e
			break
		}
		raw, _ := json.Marshal(v)
		out.Platforms = append(out.Platforms, raw)
	}
	ids := make([]string, 0, len(g.records))
	for _, c := range g.records {
		ids = append(ids, c.ID)
	}
	pause, pauseErr := m.invalidatePlatformQueriesLocked(ids...)
	defer pause.release()
	if pauseErr != nil {
		err = pauseErr
	}
	if e := m.settleBrowserGrantLocked(g, pause); e != nil {
		err = e
	}
	if err != nil {
		out.ErrorCode = "settlement_unconfirmed"
		return
	}
	file, e := m.platforms.Load()
	if e != nil {
		err = e
		out.ErrorCode = "revocation_unconfirmed"
		return
	}
	for _, c := range file.OAuthCleanup {
		if c.Origin == g.app.Origin && c.ClientID == g.app.ClientID && c.State == "pending" && !slices.Contains(out.CleanupIDs, c.ID) {
			out.CleanupIDs = append(out.CleanupIDs, c.ID)
		}
	}
	out.ErrorCode = ""
	return
}
func (m *roomManager) observeBrowserLogoutLocked(g *oauthAuthorizationGrant) ([]json.RawMessage, bool) {
	out := []json.RawMessage{}
	confirmed := true
	for _, c := range g.savedLogout {
		v, e := m.publicPlatformLocked(c)
		if e != nil {
			confirmed = false
			continue
		}
		raw, _ := json.Marshal(v)
		out = append(out, raw)
		if v.RevocationStatus != "confirmed" {
			confirmed = false
		}
	}
	return out, confirmed
}

func (m *roomManager) revokeBrowserCandidate(g *oauthAuthorizationGrant, id string) (status string) {
	status = "pending"

	m.mu.Lock()
	file, err := m.platforms.Load()
	if err == nil {
		for _, c := range file.OAuthCleanup {
			if c.ID == id && c.State == "manual" {
				status = "manual_required"
				m.mu.Unlock()
				return
			}
		}
	}
	if m.closing {
		m.mu.Unlock()
		return
	}
	for _, app := range file.OAuthApplications {
		if app.Origin == g.app.Origin && app.ClientID == g.app.ClientID {
			for _, cred := range file.OAuthCredentials {
				if cred.ApplicationID == app.ID && cred.State != "logged_out" {
					status = "manual_required"
					m.mu.Unlock()
					return
				}
			}
		}
	}
	var candidate registry.OAuthCleanup
	for _, v := range file.OAuthCleanup {
		if v.ID == id {
			candidate = v
		}
	}
	app := registry.OAuthApplication{Origin: candidate.Origin, ClientID: candidate.ClientID, ClientSecret: candidate.ClientSecret}
	if candidate.Source != "" {
		for _, a := range file.OAuthApplications {
			if a.ID == candidate.ApplicationID {
				app = a
			}
		}
		app, err = m.currentSourceApplicationLocked(g.provider, app)
		if err != nil || app.Origin != candidate.Origin || app.ClientID != candidate.ClientID {
			status = "manual_required"
			m.mu.Unlock()
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	appUse, err := m.sourceApplications(g.provider).BeginRevoke(ctx, app, "revoke-"+id, candidate.NativeUserID)
	if err != nil {
		status = "manual_required"
		m.mu.Unlock()
		return
	}
	defer appUse.Close()
	item, err := m.platforms.BeginOAuthCleanup(id)
	transport := m.platformHTTP
	if err != nil {
		m.mu.Unlock()
		return
	}
	call := &platformCall{tool: g.provider + "-revoke"}
	call.Call = m.platformCalls.Register(call, cancel)
	m.mu.Unlock()
	err = appUse.Revoke(platform.NewSecret(item.Token), transport)
	m.mu.Lock()
	defer m.mu.Unlock()
	saved := m.platforms.FinishOAuthCleanup(id, err == nil)
	status = "unconfirmed"
	if err == nil && saved == nil {
		status = "revoked"
	}
	m.finishPlatformCallLocked(call)

	return
}
