package room

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type localSettingsView struct {
	Combined         bool   `json:"combined,omitempty"`
	Browser          bool   `json:"browser"`
	BrowserOnly      bool   `json:"browser_only,omitempty"`
	BrowserDuration  string `json:"browser_duration,omitempty"`
	BrowserConnected bool   `json:"browser_connected,omitempty"`
	BrowserStore     bool   `json:"browser_store,omitempty"`
	BrowserReload    bool   `json:"browser_reload,omitempty"`
	BrowserUpdate    bool   `json:"browser_update,omitempty"`
	Installed        bool   `json:"browser_installed,omitempty"`
	Name             string `json:"name"`
	Enabled          bool   `json:"enabled"`
	Version          uint64 `json:"version"`
	Available        bool   `json:"available"`
	Reason           string `json:"reason"`
	Pending          bool   `json:"pending"`
	Unknown          bool   `json:"outcome_unknown"`
}

type macPermissions struct {
	Accessibility   bool `json:"accessibility"`
	ScreenRecording bool `json:"screen_recording"`
}

type localSettings interface {
	permissions(context.Context, string, uint64) (macPermissions, error)
	view(MemberIdentity) *localSettingsView
	change(context.Context, string, uint64) error
	selected(MemberIdentity, uint64, uint64, string) bool
	grantVersion() (uint64, error)
	reconcile()
}

func (c *computerController) localSettings() localSettings {
	if c.members == nil {
		return nil
	}
	s, _ := c.members.local.(localSettings)
	return s
}

func (c *computerController) serveLocal(w http.ResponseWriter, r *http.Request) {
	s := c.localSettings()
	if s == nil || r.Method != http.MethodPost {
		writeAPIError(w, ErrRequest)
		return
	}
	var in struct {
		ServiceInfo
		Installation string `json:"installation_id"`
		Caller       Caller `json:"caller"`
		Action       string `json:"action"`
		Version      uint64 `json:"expected_version"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	if in.ServiceInfo != c.service || in.Installation != c.owner.InstallationID || in.Caller.Kind != "human" || in.Caller.ID != c.owner.OwnerID || in.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	switch in.Action {
	case "permissions", "request_accessibility", "request_screen_recording":
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(135 * time.Second))
		state, err := s.permissions(r.Context(), in.Action, in.Version)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(state)
		return
	case "enable", "recover":
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(75 * time.Second))
	}
	if err := s.change(r.Context(), in.Action, in.Version); err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(s.view(MemberIdentity{}))
}
