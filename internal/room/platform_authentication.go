package room

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
	"io"
	"net/http"
	"time"
)

type authenticationRun struct {
	authorization *oauthAuthorizationGrant
	cancel        context.CancelFunc
	done          <-chan struct{}
}

func (m *roomManager) serveAuthentication(w http.ResponseWriter, r *http.Request, provider, action string) {
	w.Header().Set("Cache-Control", "no-store")
	if !m.platformEnabled(provider) {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	var id struct {
		ServiceEpoch string                           `json:"service_epoch"`
		Caller       Caller                           `json:"caller"`
		URL          string                           `json:"url"`
		SessionID    string                           `json:"session_id"`
		Profile      *platform.CLIProfile             `json:"cli_profile"`
		Affected     []platforms.AuthenticationImpact `json:"affected"`
	}
	if err != nil || json.Unmarshal(raw, &id) != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	check := func() error {
		if id.ServiceEpoch != m.epoch || id.Caller.Kind != "human" || !validText(id.Caller.ID) || id.Caller.MembershipID != "" {
			return ErrIdentity
		}
		if m.closing {
			return ErrClosing
		}
		return m.store.check(false)
	}
	m.mu.Lock()
	err = check()
	runtime := m.connectionProviders[provider].Runtime
	environment := m.connectionEnvironment()
	m.mu.Unlock()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if runtime.Authentication == nil {
		http.NotFound(w, r)
		return
	}
	h := platforms.AuthenticationHost{Native: runtime.Native, Environment: environment, Caller: id.Caller,
		Program: func(profile *platform.CLIProfile) (tool.Definition, error) {
			return runtime.Program(environment, profile)
		},
		Register: func(key string, cancel context.CancelFunc, done <-chan struct{}) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			if err := check(); err != nil {
				return err
			}
			if m.busy {
				return ErrBusy
			}
			if !tool.OpaqueID(key) || action == "login" && key != id.SessionID {
				return ErrRequest
			}
			if m.authenticationRuns == nil {
				m.authenticationRuns = map[string]authenticationRun{}
			}
			m.collectAuthenticationRunsLocked()
			key = provider + ":" + key
			if _, ok := m.authenticationRuns[key]; ok {
				return ErrConflict
			}
			m.authenticationRuns[key] = authenticationRun{cancel: cancel, done: done}
			return nil
		},
		Changed: func(expires time.Time) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.authorizationChanged(id.Caller.ID)
			if !expires.IsZero() {
				m.updates.atEarliest(uiUpdate{Topic: "authorization", Operator: id.Caller.ID}, expires)
			}
		},
		Invalidate: func() (any, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if err := check(); err != nil {
				return nil, err
			}
			if id.Profile == nil {
				return nil, ErrRequest
			}
			_, origin, err := m.connectionProviders[provider].Normalize(provider, id.URL)
			if err != nil {
				return nil, managedPlatformError(err)
			}
			profile := *id.Profile
			if m.loginReservedLocked(provider, profile.Profile) {
				return nil, ErrBusy
			}
			result, err := m.invalidateAuthenticationLocked(provider, origin, profile, id.Affected)
			if err != nil {
				return nil, err
			}
			if err = runtime.Authentication.Cleanup(environment, runtime.Native, origin, profile); err != nil {
				return nil, err
			}
			return result, nil
		},
	}
	// A synchronous credential cleanup is also owned by shutdown through its real
	// completion handle, including invalidation's unlock/wait/recheck interval.
	var finish chan struct{}
	if action == "logout" {
		finish = make(chan struct{})
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		key, e := newOpaqueID()
		if e == nil {
			e = h.Register(key, cancel, finish)
		}
		if e != nil {
			writeAPIError(w, e)
			return
		}
		defer close(finish)
		r = r.WithContext(ctx)
	}
	result, err := runtime.Authentication.Authenticate(r.Context(), h, action, raw)
	if err != nil {
		var native *platforms.AuthenticationFailure
		if errors.As(err, &native) {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": native.Message, "code": native.Code, "message": native.Message})
			return
		}
		writeAPIError(w, notificationRoomError(managedPlatformError(err)))
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}
func (m *roomManager) invalidateAuthenticationLocked(provider, origin string, profile platform.CLIProfile, affected []platforms.AuthenticationImpact) ([]managedPlatform, error) {
	if m.busy {
		return nil, ErrBusy
	}
	if err := m.store.check(true); err != nil {
		return nil, err
	}
	file, err := m.readPlatforms()
	if err != nil {
		return nil, err
	}
	matching := []managedPlatformRecord{}
	for _, c := range file.Platforms {
		if c.Provider == provider && c.CLIProfile != nil && c.CLIProfile.Profile == profile.Profile {
			if c.URL != origin {
				return nil, ErrConflict
			}
			matching = append(matching, c)
		}
	}
	if len(matching) != len(affected) {
		return nil, ErrConflict
	}
	for _, c := range matching {
		refs, err := m.managedPlatformReferencesLocked(c.ID)
		if err != nil {
			return nil, err
		}
		found := false
		for _, ack := range affected {
			if ack.ID == c.ID && ack.Version == c.Version && samePlatformReferences(refs, ack.ReferencedRooms) {
				found = true
				break
			}
		}
		if !found {
			return nil, ErrConflict
		}
	}
	ids := make([]string, 0, len(matching))
	for _, c := range matching {
		ids = append(ids, c.ID)
	}
	pause, err := m.invalidatePlatformQueriesLocked(ids...)
	defer pause.release()
	if err != nil {
		return nil, err
	}
	result := make([]managedPlatform, 0, len(matching))
	for _, c := range matching {
		ticket, err := m.platforms.BeginVerification(c.ID, c.Version)
		if err != nil {
			return nil, managedPlatformError(err)
		}
		updated, err := m.platforms.CompleteVerification(ticket, platform.Validation{Status: "failed", CheckedAt: time.Now().UTC(), ErrorCode: "credential_unavailable"})
		if err != nil {
			return nil, managedPlatformError(err)
		}
		item, err := m.publicPlatformLocked(updated)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	if err := m.settlePlatformQueriesLocked(pause); err != nil {
		return nil, err
	}
	if m.closing {
		return nil, ErrClosing
	}
	return result, nil
}

func (m *roomManager) collectAuthenticationRunsLocked() {
	for key, run := range m.authenticationRuns {
		select {
		case <-run.done:
			if g := run.authorization; g != nil && g.connectErr != nil {
				if deadline, ok := g.ctx.Deadline(); ok && time.Now().Before(deadline.Add(time.Minute)) {
					continue
				}
			}
			delete(m.authenticationRuns, key)
		default:
		}
	}
}
