package room

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func (m *roomManager) serveOAuthSetup(w http.ResponseWriter, r *http.Request, provider, action string) {
	setup := m.connectionProviders[provider].OAuthSetup
	if setup == nil {
		http.NotFound(w, r)
		return
	}
	if action == "applications" {
		m.serveOAuthApplicationDirectory(w, r, provider)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if err != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	req, err := setup.Parse(raw)
	if err != nil {
		writeAPIError(w, managedPlatformError(err))
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	if m.closing || m.busy {
		writeAPIError(w, ErrBusy)
		return
	}
	if !m.connectionProviders[provider].Runtime.OAuthAccess.Complete() {
		writeAPIError(w, ErrRequest)
		return
	}
	endpoint := m.config.endpoint
	if m.config.access != nil {
		endpoint = m.config.access.public
	}
	redirect, err := setup.Redirect(endpoint)
	if err != nil {
		writeAPIError(w, managedPlatformError(err))
		return
	}
	file, err := m.platforms.Load()
	if err != nil {
		writeAPIError(w, managedPlatformError(err))
		return
	}
	h := platforms.OAuthSetupHost{Snapshot: oauthPlanningSnapshot(file, provider, req.Caller.ID), Source: m.sourceApplications(provider), Redirect: redirect,
		Request: ErrRequest, Conflict: ErrConflict, Busy: ErrBusy, Unavailable: hostToolUnavailable("application_management"),
		References: func(records []registry.Record) ([]platforms.AuthenticationImpact, error) {
			v, _, err := m.oauthReferencesLocked(records)
			return v, err
		},
		Import: func(id string, candidate registry.OAuthClientImport) (string, error) {
			if candidate.ActorID != req.Caller.ID {
				return "", ErrIdentity
			}
			if id != "" {
				return m.platforms.ReplaceOAuthClientImport(id, candidate)
			}
			return m.platforms.ImportOAuthClient(candidate)
		},
	}
	if runtime := m.connectionProviders[provider].Runtime.BrowserAuthorization; runtime != nil {
		m.mu.Unlock()
		uses := runtime.PendingImports()
		m.mu.Lock()
		if m.closing || m.busy {
			writeAPIError(w, ErrBusy)
			return
		}
		latest, err := m.platforms.Load()
		if err != nil {
			writeAPIError(w, managedPlatformError(err))
			return
		}
		h.Snapshot = oauthPlanningSnapshot(latest, provider, req.Caller.ID)
		h.Uses = uses
	}

	result, err := setup.Apply(action, req.Native, h)
	if err != nil {
		writeAPIError(w, managedPlatformError(err))
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

func (m *roomManager) serveOAuthApplicationDirectory(w http.ResponseWriter, r *http.Request, provider string) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.URL.Query().Get("service_epoch") != m.epoch || !validText(r.URL.Query().Get("caller_id")) {
		writeAPIError(w, ErrIdentity)
		return
	}
	source := m.sourceApplications(provider)
	apps, err := source.Applications()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	view := []map[string]string{}
	for _, app := range apps {
		view = append(view, map[string]string{"application_id": app.ID, "origin": app.Origin})
	}
	_ = writeJSON(w, map[string]any{"managed_application": source.Managed(), "applications": view})
}
