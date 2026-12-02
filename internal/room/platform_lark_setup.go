package room

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	lark "github.com/go-aie/teamx/internal/platform/larkauth"
)

// Called with mu held; all returns release it. Setup never accepts a profile
// or an impact acknowledgement: it creates a fresh CLI profile, not a connection.
func (m *roomManager) startLarkSetupLocked(w http.ResponseWriter, req larkAuthRequest) {
	s, ctx, err := m.prepareLarkSetupLocked(req)
	if err != nil {
		m.mu.Unlock()
		m.writeToolReadError(w, err, "lark")
		return
	}
	view := s.larkAuthView
	go m.runLarkSetup(ctx, s, req.Executable, req.Brand)
	m.mu.Unlock()
	_ = json.NewEncoder(w).Encode(view)
}

// Shared admission and reservation for settings and conversation connections.
// Caller holds mu; this helper never releases it or starts external work.
func (m *roomManager) prepareLarkSetupLocked(req larkAuthRequest) (*larkAuthSession, context.Context, error) {
	driver, err := m.larkAuthorization()
	if err != nil {
		return nil, nil, err
	}
	if req.Profile != nil || req.SessionID != "" || len(req.Affected) != 0 || lark.Origin(req.Brand) == "" {
		return nil, nil, ErrRequest
	}
	if req.Brand != "feishu" {
		return nil, nil, &lark.Error{Code: "setup_brand_unverified"}
	}
	if m.busy {
		return nil, nil, ErrBusy
	}
	for id, s := range m.larkAuthSessions {
		select {
		case <-s.done:
			if time.Now().After(s.expires) {
				delete(m.larkAuthSessions, id)
			}
		default:
			// Init and auth both rewrite the shared CLI config. Do not overlap
			// them, including when the same operator clicks setup twice.
			return nil, nil, ErrBusy
		}
	}
	if len(m.larkAuthSessions) >= 32 {
		return nil, nil, ErrCapacity
	}
	id, err := newOpaqueID()
	if err != nil {
		return nil, nil, err
	}
	// Each stage has its own ten-minute budget; both share cancellation and
	// ownership. A long app configuration must not consume the OAuth budget.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	s := &larkAuthSession{driver: driver,
		larkAuthView: larkAuthView{SessionID: id, Status: "starting", Stage: "application"},
		owner:        req.Caller.ID, cancel: cancel, done: make(chan struct{}),
		expires: time.Now().Add(21 * time.Minute), setup: true,
	}
	if m.larkAuthSessions == nil {
		m.larkAuthSessions = map[string]*larkAuthSession{}
	}
	m.larkAuthSessions[id] = s
	m.authorizationChanged(s.owner)
	return s, ctx, nil
}

func (m *roomManager) runLarkSetup(ctx context.Context, s *larkAuthSession, executable, brand string) {
	defer s.cancel()
	result, err := s.driver.ConfigureApplication(ctx, executable, brand, func(progress lark.SetupProgress) {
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
		_, _, s.pause, err = m.invalidateLarkAuthLocked(larkAuthRequest{Profile: &s.profile})
		if err != nil {
			err = &lark.Error{Code: "configuration_changed"}
		}
	}
	if err != nil {
		s.pause.release()
		s.Status, s.ErrorCode = "failed", lark.ErrorCode(err)
		if ctx.Err() == context.Canceled || m.closing {
			s.Status, s.ErrorCode = "cancelled", "cancelled"
		} else if lark.ErrorCode(err) == "timeout" {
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
	m.runLarkAuth(loginCtx, s, "login")
}
