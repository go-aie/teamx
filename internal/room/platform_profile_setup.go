package room

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
)

// Called with mu held; all returns release it. Setup never accepts a profile
// or an impact acknowledgement: it creates a fresh CLI profile, not a connection.
func (m *roomManager) startProfileSetupLocked(w http.ResponseWriter, provider string, req profileAuthRequest) {
	s, ctx, err := m.prepareProfileSetupLocked(provider, req)
	if err != nil {
		m.mu.Unlock()
		m.writeToolReadError(w, err, provider)
		return
	}
	view := s.profileAuthView
	go m.runProfileSetup(ctx, s, req.Executable, req.Brand)
	m.mu.Unlock()
	_ = json.NewEncoder(w).Encode(view)
}

// Shared admission and reservation for settings and conversation connections.
// Caller holds mu; this helper never releases it or starts external work.
func (m *roomManager) prepareProfileSetupLocked(provider string, req profileAuthRequest) (*profileAuthSession, context.Context, error) {
	driver, err := m.profileRuntime(provider)
	if err != nil {
		return nil, nil, err
	}
	app := m.platformCatalog.ProfileAuthorization(provider)
	if err := app.Validate("setup", req); err != nil {
		return nil, nil, managedPlatformError(err)
	}
	if m.busy {
		return nil, nil, ErrBusy
	}
	for id, s := range m.profileAuthSessions {
		if s.provider != provider {
			continue
		}
		select {
		case <-s.done:
			if time.Now().After(s.expires) {
				delete(m.profileAuthSessions, id)
			}
		default:
			// Init and auth both rewrite the shared CLI config. Do not overlap
			// them, including when the same operator clicks setup twice.
			return nil, nil, ErrBusy
		}
	}
	if len(m.profileAuthSessions) >= 32 {
		return nil, nil, ErrCapacity
	}
	id, err := newOpaqueID()
	if err != nil {
		return nil, nil, err
	}
	// Each stage has its own ten-minute budget; both share cancellation and
	// ownership. A long app configuration must not consume the OAuth budget.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	s := &profileAuthSession{provider: provider, driver: driver,
		profileAuthView: profileAuthView{SessionID: id, Status: "starting", Stage: "application"},
		owner:           req.Caller.ID, cancel: cancel, done: make(chan struct{}),
		expires: time.Now().Add(21 * time.Minute), setup: true,
	}
	if m.profileAuthSessions == nil {
		m.profileAuthSessions = map[string]*profileAuthSession{}
	}
	m.profileAuthSessions[id] = s
	m.authorizationChanged(s.owner)
	return s, ctx, nil
}

func (m *roomManager) runProfileSetup(ctx context.Context, s *profileAuthSession, executable, brand string) {
	defer s.cancel()
	result, err := s.driver.ConfigureApplication(ctx, executable, brand, func(progress platforms.ProfileSetupProgress) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if ctx.Err() != nil || m.closing {
			return
		}
		s.profile = progress.Profile
		if progress.URL != "" {
			s.Status, s.URL, s.QRCode = "waiting", progress.URL, progress.QRCode
		}
		m.checkpointPlatformConnectLocked(s)
	})
	m.mu.Lock()
	s.URL, s.QRCode = "", ""
	s.ConfigurationFound, s.AppID, s.AppName = result.Found, result.AppID, result.AppName
	if result.Profile.Profile != "" {
		s.profile = result.Profile
		p := result.Profile
		s.Profile = &p
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil && m.closing {
		err = context.Canceled
	}
	if err == nil {
		// Normally there are no affected platforms for a freshly allocated
		// profile. Recheck at the handoff; never bypass existing impact guards.
		_, _, s.pause, err = m.invalidateProfileAuthLocked(s.provider, profileAuthRequest{Profile: &s.profile})
		if err != nil {
			err = m.platformCatalog.ProfileAuthorization(s.provider).ConfigurationError()
		}
	}
	if err != nil {
		s.pause.release()
		s.Status, s.ErrorCode = "failed", m.platformCatalog.ProfileAuthorization(s.provider).ErrorCode(err)
		if ctx.Err() == context.Canceled || m.closing {
			s.Status, s.ErrorCode = "cancelled", "cancelled"
		} else if m.platformCatalog.ProfileAuthorization(s.provider).ErrorCode(err) == "timeout" {
			s.Status = "expired"
		}
		m.authorizationChanged(s.owner)
		close(s.done)
		m.finishPlatformConnectLocked(s)
		m.mu.Unlock()
		return
	}
	s.Status, s.Stage = "starting", "authorization"
	m.checkpointPlatformConnectLocked(s)
	m.mu.Unlock()
	loginCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	m.runProfileAuth(loginCtx, s, "login")
}
