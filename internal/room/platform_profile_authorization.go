package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/permission"
)

type profileAuthPlatform = platforms.AuthenticationImpact
type profileAuthRequest = platforms.ProfileAuthRequest

type profileAuthView struct {
	Followup           *platformAuthFollowup       `json:"followup,omitempty"`
	SessionID          string                      `json:"session_id"`
	Status             string                      `json:"status"`
	URL                string                      `json:"verification_url,omitempty"`
	QRCode             string                      `json:"-"`
	QRCodeURL          string                      `json:"qrcode_url,omitempty"`
	Username           string                      `json:"username,omitempty"`
	RenewalUnavailable bool                        `json:"renewal_unavailable,omitempty"`
	ExpiresAt          time.Time                   `json:"expires_at,omitempty"`
	ErrorCode          string                      `json:"error_code,omitempty"`
	Platforms          []managedPlatform           `json:"platforms,omitempty"`
	Stage              string                      `json:"stage,omitempty"`
	Profile            *platform.CLIProfile        `json:"cli_profile,omitempty"`
	AppID              string                      `json:"app_id,omitempty"`
	AppName            string                      `json:"app_name,omitempty"`
	Permissions        *permission.PermissionCheck `json:"permissions,omitempty"`
	ConfigurationFound bool                        `json:"configuration_found,omitempty"`
}

// Sessions are service-local, bounded and owned by the initiating operator.
// Authorization links remain service-local; connection status can expose them
// to the initiating member without persisting temporary authorization material.
type profileAuthSession struct {
	provider string
	driver   platforms.ProfileRuntime
	profileAuthView
	owner       string
	profile     platform.CLIProfile
	cancel      context.CancelFunc
	done        chan struct{}
	expires     time.Time
	setup       bool
	operationID string
	validation  platform.Validation
	connectErr  error
	targets     []profileAuthorizationTarget
	pause       *platformQueryPause
}

func (m *roomManager) profileAuthBusyLocked(provider string, p *platform.CLIProfile) bool {
	if p == nil {
		return false
	}
	if m.loginReservedLocked(provider, p.Profile) {
		return true
	}
	for _, s := range m.profileAuthSessions {
		if s.provider == provider && (s.setup || s.profile.Profile == p.Profile) {
			select {
			case <-s.done:
			default:
				return true
			}
		}
	}
	return false
}

func (m *roomManager) serveProfileAuth(w http.ResponseWriter, r *http.Request, provider, action string) {
	app := m.platformCatalog.ProfileAuthorization(provider)
	if app == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if action == "qrcode" {
		m.serveProfileAuthQRCode(w, r, provider)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	raw, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	req, err := app.Decode(raw)
	if readErr != nil || err != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	m.mu.Lock()
	if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		m.mu.Unlock()
		writeAPIError(w, ErrIdentity)
		return
	}
	if m.closing {
		m.mu.Unlock()
		writeAPIError(w, ErrClosing)
		return
	}
	if action == "status" || action == "cancel" {
		s := m.profileAuthSessions[req.SessionID]
		if s == nil || s.provider != provider || s.operationID != "" || s.owner != req.Caller.ID || time.Now().After(s.expires) || req.Profile != nil || req.Executable != "" || req.Brand != "" || len(req.Affected) != 0 {
			m.mu.Unlock()
			writeAPIError(w, ErrConflict)
			return
		}
		if action == "cancel" {
			s.cancel()
			m.mu.Unlock()
			select {
			case <-s.done:
			case <-r.Context().Done():
				writeAPIError(w, ErrBusy)
				return
			case <-time.After(8 * time.Second):
				writeAPIError(w, ErrBusy)
				return
			}
			m.mu.Lock()
		}
		view := m.publicProfileAuthView(s)
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(view)
		return
	}
	accounts, accountErr := m.profileAccounts(provider)
	if accountErr != nil {
		m.mu.Unlock()
		writeAPIError(w, accountErr)
		return
	}
	if action == "discover" {
		if req.Profile != nil || req.SessionID != "" || len(req.Affected) != 0 {
			m.mu.Unlock()
			writeAPIError(w, ErrRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
		call := &platformCall{tool: provider}
		call.Call = m.platformCalls.Register(call, cancel)
		m.mu.Unlock()
		defer m.finishPlatformCall(call)
		result, err := accounts.Discover(ctx, req.Executable, req.Brand)
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			m.writeToolReadError(w, err, provider)
			return
		}
		_ = json.NewEncoder(w).Encode(result)
		return
	}
	var driver platforms.ProfileRuntime
	if action != "permissions" {
		var err error
		driver, err = m.profileRuntime(provider)
		if err != nil {
			m.mu.Unlock()
			writeAPIError(w, err)
			return
		}
	}
	if action == "setup" {
		m.startProfileSetupLocked(w, provider, req)
		return
	}
	if err := app.Validate(action, req); err != nil {
		m.mu.Unlock()
		m.writeToolReadError(w, err, provider)
		return
	}
	if m.busy || m.profileAuthBusyLocked(provider, req.Profile) {
		m.mu.Unlock()
		writeAPIError(w, ErrBusy)
		return
	}
	if action == "permissions" {
		if len(req.Affected) != 0 {
			m.mu.Unlock()
			writeAPIError(w, ErrRequest)
			return
		}
		before, loadErr := m.platforms.Load()
		if loadErr != nil {
			m.mu.Unlock()
			writeAPIError(w, loadErr)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		call := &platformCall{tool: provider}
		call.Call = m.platformCalls.Register(call, cancel)
		m.mu.Unlock()
		defer m.finishPlatformCall(call)
		validation, err := accounts.Verify(ctx, *req.Profile)
		if err != nil {
			m.writeToolReadError(w, err, provider)
			return
		}
		for _, c := range before.Platforms {
			if c.Provider == provider && c.CLIProfile != nil && c.CLIProfile.Profile == req.Profile.Profile && c.Validation.Account.Valid() && c.Validation.Account != validation.Account {
				m.writeToolReadError(w, app.IdentityError(), provider)
				return
			}
		}
		check, err := accounts.CheckPermissions(ctx, *req.Profile, validation.Account)
		if err != nil {
			m.writeToolReadError(w, err, provider)
			return
		}
		m.mu.Lock()
		current, loadErr := m.platforms.Load()
		if loadErr != nil || m.closing || m.busy || ctx.Err() != nil || !sameProfileRevisions(provider, before, current, *req.Profile) || m.profileAuthBusyLocked(provider, req.Profile) {
			m.mu.Unlock()
			writeAPIError(w, ErrConflict)
			return
		}
		err = m.applyAccountCheckLocked(provider, *req.Profile, validation.Account, &check)
		m.mu.Unlock()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(check)
		return
	}

	m.pruneProfileAuthSessionsLocked()
	if len(m.profileAuthSessions) >= 32 {
		m.mu.Unlock()
		writeAPIError(w, ErrCapacity)
		return
	}
	id, err := newOpaqueID()
	if err != nil {
		m.mu.Unlock()
		writeAPIError(w, err)
		return
	}
	// Reserve before settling old reads, since settlement temporarily releases mu.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	s := &profileAuthSession{provider: provider, driver: driver, profileAuthView: profileAuthView{SessionID: id, Status: "starting"}, owner: req.Caller.ID, profile: *req.Profile, cancel: cancel, done: make(chan struct{}), expires: time.Now().Add(11 * time.Minute)}
	if m.profileAuthSessions == nil {
		m.profileAuthSessions = map[string]*profileAuthSession{}
	}
	m.profileAuthSessions[id] = s
	m.authorizationChanged(s.owner)
	affected, targets, pause, err := m.invalidateProfileAuthLocked(provider, req)
	s.targets = targets
	s.pause = pause
	if err != nil || m.closing {
		pause.release()
		cancel()
		m.authorizationChanged(s.owner)
		close(s.done)
		delete(m.profileAuthSessions, id)
		m.mu.Unlock()
		if err == nil {
			err = ErrClosing
		}
		writeAPIError(w, err)
		return
	}
	view := s.profileAuthView
	view.Platforms = affected
	go m.runProfileAuth(ctx, s, action)
	m.mu.Unlock()
	_ = json.NewEncoder(w).Encode(view)
}

func (m *roomManager) pruneProfileAuthSessionsLocked() {
	for id, s := range m.profileAuthSessions {
		select {
		case <-s.done:
			if time.Now().After(s.expires) {
				delete(m.profileAuthSessions, id)
			}
		default:
		}
	}
}

func (m *roomManager) publicProfileAuthView(s *profileAuthSession) profileAuthView {
	m.updates.atEarliest(uiUpdate{Topic: "authorization", Operator: s.owner}, s.expires)
	view := s.profileAuthView
	if s.Status == "waiting" && s.QRCode != "" {
		q := url.Values{"service_epoch": {m.epoch}, "caller_id": {s.owner}, "session_id": {s.SessionID}}
		view.QRCodeURL = "/v1/platforms/" + s.provider + "/qrcode?" + q.Encode()
	}
	return view
}

// Serve the generated image from this origin, so the existing img-src 'self'
// policy remains intact. The opaque flow is checked on every image request.
func (m *roomManager) serveProfileAuthQRCode(w http.ResponseWriter, r *http.Request, provider string) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	m.mu.Lock()
	s := m.profileAuthSessions[r.URL.Query().Get("session_id")]
	if m.closing || r.URL.Query().Get("service_epoch") != m.epoch || s == nil || s.provider != provider || r.URL.Query().Get("caller_id") != s.owner || s.Status != "waiting" || time.Now().After(s.expires) {
		m.mu.Unlock()
		writeAPIError(w, ErrIdentity)
		return
	}
	if s.operationID != "" {
		op, err := m.readPlatformConnectLocked(s.operationID)
		if err != nil || connectTerminal(op.Status) || op.CancelRequested || m.checkOnboardingTargetLocked(r.Context(), platformOnboardingSpec{MemberIdentity: op.MemberIdentity}) != nil {
			m.mu.Unlock()
			writeAPIError(w, ErrIdentity)
			return
		}
	}
	qr := s.QRCode
	m.mu.Unlock()
	data, err := m.platformCatalog.ProfileAuthorization(provider).Image(qr)
	if err != nil {
		writeAPIError(w, ErrInvalid)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (m *roomManager) invalidateProfileAuthLocked(provider string, req profileAuthRequest) ([]managedPlatform, []profileAuthorizationTarget, *platformQueryPause, error) {
	file, err := m.readPlatforms()
	if err != nil {
		return nil, nil, nil, err
	}
	var matching []managedPlatformRecord
	for _, c := range file.Platforms {
		// A profile name identifies the shared CLI account even when platforms
		// use different paths to the same CLI executable.
		if c.Provider == provider && c.CLIProfile != nil && c.CLIProfile.Profile == req.Profile.Profile {
			matching = append(matching, c)
		}
	}
	if len(matching) != len(req.Affected) {
		return nil, nil, nil, ErrConflict
	}
	for _, c := range matching {
		refs, err := m.managedPlatformReferencesLocked(c.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		found := false
		for _, ack := range req.Affected {
			if ack.ID == c.ID && ack.Version == c.Version && samePlatformReferences(refs, ack.ReferencedRooms) {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, nil, ErrConflict
		}
	}
	// Validate the complete impact snapshot before pausing anything or touching
	// CLI credentials. A failure never starts the external authentication action.
	ids := make([]string, 0, len(matching))
	for _, c := range matching {
		ids = append(ids, c.ID)
	}
	pause, err := m.invalidatePlatformQueriesLocked(ids...)
	if err != nil {
		pause.release()
		return nil, nil, nil, err
	}
	// Transfer the hold to the auth session only after every preflight succeeds.
	transferred := false
	defer func() {
		if !transferred {
			pause.release()
		}
	}()
	if err := m.settlePlatformQueriesLocked(pause); err != nil {
		return nil, nil, nil, err
	}
	// Settlement yields the manager gate. Recheck the acknowledged room impact
	// before native credential changes, alongside registry revision preflight.
	for _, c := range matching {
		refs, err := m.managedPlatformReferencesLocked(c.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, ack := range req.Affected {
			if ack.ID == c.ID && !samePlatformReferences(refs, ack.ReferencedRooms) {
				return nil, nil, nil, ErrConflict
			}
		}
	}
	var result []managedPlatform
	targets := []profileAuthorizationTarget{}
	if len(matching) == 0 {
		transferred = true
		return result, targets, pause, nil
	}
	updated, err := m.platforms.InvalidateCLIProfile(matching)
	if err != nil {
		return nil, nil, nil, managedPlatformError(err)
	}
	for _, c := range updated {
		for _, before := range matching {
			if before.ID == c.ID {
				targets = append(targets, profileAuthorizationTarget{ID: c.ID, Version: c.Version, Generation: c.Generation, CredentialVersion: c.CredentialVersion, Profile: *c.CLIProfile, Account: before.Validation.Account})
			}
		}
		delete(m.capabilityChecks, c.ID)
		item, err := m.publicPlatformLocked(c.Platform)
		if err != nil {
			return nil, nil, nil, err
		}
		result = append(result, item)
	}
	transferred = true
	return result, targets, pause, nil
}

func (m *roomManager) runProfileAuth(ctx context.Context, s *profileAuthSession, action string) {
	defer s.cancel()
	defer func() { s.pause.release() }()
	var login platforms.ProfileLoginResult
	runtime := s.driver
	var err error
	if action == "logout" {
		err = runtime.Logout(ctx, s.profile)
	} else {
		loginFn := runtime.Login
		login, err = loginFn(ctx, s.profile, func(link, qr string) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if ctx.Err() == nil {
				s.Status, s.URL, s.QRCode = "waiting", link, qr
				m.checkpointPlatformConnectLocked(s)
			}
		})
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	s.URL, s.QRCode = "", ""
	// Verification/recovery may yield manager.mu. Keep a nonterminal status
	// until all connection and subscription commits are observable together.
	s.Status, s.Username = "starting", login.Validation.Username
	s.RenewalUnavailable, s.ExpiresAt = login.RenewalUnavailable, login.ExpiresAt
	s.Permissions = login.Permissions
	// A late success must never revive an explicitly cancelled setup session.
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		s.Status, s.ErrorCode = "failed", m.platformCatalog.ProfileAuthorization(s.provider).ErrorCode(err)
		s.Username = ""
		if ctx.Err() == context.Canceled {
			s.Status = "cancelled"
		}
		if s.setup && m.platformCatalog.ProfileAuthorization(s.provider).ErrorCode(err) == "timeout" {
			s.Status = "expired"
		}
	} else if s.setup {
		s.Stage = "complete"
	}
	s.validation = login.Validation
	if err == nil && action != "logout" && len(s.targets) > 0 {
		if commitErr := m.completeProfileAuthorizationLocked(s); commitErr != nil {
			s.Status, s.ErrorCode = "failed", "connection_save_failed"
			if errors.Is(commitErr, ErrConflict) {
				s.ErrorCode = "identity_or_version_changed"
			}
			if errors.Is(commitErr, ErrIdentity) {
				s.ErrorCode = "identity_mismatch"
			}
			if errors.Is(commitErr, ErrCommitUnknown) {
				s.Status, s.Stage, s.ErrorCode = "unknown", "connection", "connection_unconfirmed"
			}
		}
	}
	for _, target := range s.targets {
		file, loadErr := m.platforms.Load()
		if loadErr != nil {
			if s.Followup != nil {
				s.Followup.ConnectionView = "pending"
			}
			break
		}
		for _, c := range file.Platforms {
			if c.ID == target.ID {
				if item, e := m.publicPlatformLocked(c.Platform); e == nil {
					s.Platforms = append(s.Platforms, item)
				} else if s.Followup != nil {
					s.Followup.ConnectionView = "pending"
				}
			}
		}
	}
	s.pause.release()
	if s.Status == "starting" {
		s.Status = "succeeded"
	}
	m.authorizationChanged(s.owner)
	close(s.done)
	m.finishPlatformConnectLocked(s)
}
