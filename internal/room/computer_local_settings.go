package room

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type localSettingsView struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Version   uint64 `json:"version"`
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
	Pending   bool   `json:"pending"`
	Unknown   bool   `json:"outcome_unknown"`
}

type localSettings interface {
	view(MemberIdentity) *localSettingsView
	change(context.Context, string, uint64) error
	selected(MemberIdentity, uint64, uint64) bool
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
	if in.Action == "recover" {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(75 * time.Second))
	}
	if err := s.change(r.Context(), in.Action, in.Version); err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(s.view(MemberIdentity{}))
}
