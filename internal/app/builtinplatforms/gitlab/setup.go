package gitlab

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform/registry"
	"io"
	"net/url"
	"slices"
)

type ClientImport struct {
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	RedirectURI  string   `json:"redirect_uri"`
	Scopes       []string `json:"scopes"`
}

func (ClientImport) Format(s fmt.State, _ rune) { fmt.Fprint(s, "[REDACTED GitLab client]") }

type SetupRequest struct {
	ApplicationID   string          `json:"application_id,omitempty"`
	EditApplication bool            `json:"edit_application,omitempty"`
	Scopes          []string        `json:"scopes,omitempty"`
	ServiceEpoch    string          `json:"service_epoch"`
	Caller          identity.Caller `json:"caller"`
	ID              string          `json:"id,omitempty"`
	Origin          string          `json:"origin,omitempty"`
	Version         uint64          `json:"version,omitempty"`
	Client          *ClientImport   `json:"client,omitempty"`
	ClientImportID  string          `json:"client_import_id,omitempty"`
}

func (SetupRequest) Format(s fmt.State, _ rune) {
	fmt.Fprint(s, "[REDACTED GitLab setup]")
}

type ApplicationCandidate struct {
	ApplicationID      string   `json:"application_id"`
	ClientID           string   `json:"client_id"`
	Scopes             []string `json:"scopes"`
	MissingScopes      []string `json:"missing_scopes,omitempty"`
	CallbackCompatible bool     `json:"callback_compatible"`
}
type SetupView struct {
	Managed         bool                             `json:"managed_application,omitempty"`
	Applications    []ApplicationCandidate           `json:"applications,omitempty"`
	ClientID        string                           `json:"client_id,omitempty"`
	Affected        []platforms.AuthenticationImpact `json:"affected,omitempty"`
	Status          string                           `json:"status"`
	ApplicationID   string                           `json:"application_id,omitempty"`
	ClientImportID  string                           `json:"client_import_id,omitempty"`
	RedirectURI     string                           `json:"redirect_uri"`
	Scopes          []string                         `json:"scopes"`
	ApplicationsURL string                           `json:"applications_url"`
}

func oauthSetup() *platforms.OAuthSetup {
	return &platforms.OAuthSetup{UnavailableGuidance: "GitLab is unavailable in this deployment. Ask the service administrator; account authorization cannot enable it.", Prefix: "/v1/platforms/gitlab/", Parse: parseSetup, Apply: applySetup, Impact: authImpact, Redirect: setupRedirect}
}
func parseSetup(raw json.RawMessage) (platforms.OAuthSetupRequest, error) {
	var req SetupRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF {
		return platforms.OAuthSetupRequest{}, registry.ErrRequest
	}
	return platforms.OAuthSetupRequest{ServiceEpoch: req.ServiceEpoch, Caller: req.Caller, Native: req}, nil
}
func setupRedirect(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", registry.ErrRequest
	}
	value := endpoint + "/v1/platforms/gitlab/callback"
	if !registry.ValidOAuthRedirect(value) {
		return "", registry.ErrRequest
	}
	return value, nil
}
func applySetup(action string, input any, h platforms.OAuthSetupHost) (any, error) {
	req, ok := input.(SetupRequest)
	if !ok {
		return nil, h.Request
	}
	if (action == "initialize") != (req.Client != nil) || action == "prepare" && req.ClientImportID != "" {
		return nil, h.Request
	}
	if h.Source.Managed() && (req.Client != nil || req.ClientImportID != "" || req.EditApplication) {
		return nil, h.Unavailable
	}
	authorization := Accounts{}
	redirect, file := h.Redirect, h.Snapshot
	var err error
	origin := req.Origin
	var target registry.Record
	if req.ID != "" {
		if origin != "" {
			return nil, h.Request
		}
		for _, c := range file.Platforms {
			if c.ID == req.ID && c.Version == req.Version && c.Provider == "gitlab" {
				target = c
				origin = c.URL
			}
		}
		if target.ID == "" {
			return nil, h.Conflict
		}
	} else if req.Version != 0 {
		return nil, h.Request
	}
	_, origin, err = registry.Normalize("GitLab", origin)
	if err != nil {
		return nil, h.Request
	}
	var currentApp registry.OAuthApplication
	if target.CredentialID != "" {
		_, currentApp, err = registry.OAuthRecord(file, target.CredentialID)
		if err != nil {
			return nil, err
		}
	}
	discovery := file
	discovery.OAuthApplications, err = h.Source.Applications()
	if err != nil {
		return nil, err
	}
	scopes := req.Scopes
	if scopes == nil {
		scopes = []string{"api"}
		if currentApp.ID != "" {
			scopes = currentApp.Scopes
		}
	}
	if !sourceLoginScopes(scopes) {
		return nil, h.Request
	}
	if req.ApplicationID != "" && (req.Client != nil || req.EditApplication) {
		return nil, h.Request
	}
	view := SetupView{Managed: h.Source.Managed(), Status: "configuration_required", RedirectURI: redirect, ApplicationsURL: origin + "/-/user_settings/applications", Scopes: scopes}
	if view.Managed {
		view.ApplicationsURL = ""
	}
	if req.Client != nil {
		input := req.Client
		if input.RedirectURI != redirect || !slices.Equal(input.Scopes, scopes) {
			return nil, h.Request
		}
		candidate := registry.OAuthClientImport{Origin: origin, ClientID: input.ClientID, ClientSecret: input.ClientSecret, RedirectURI: redirect, Scopes: scopes, ActorID: req.Caller.ID, ReplacesApplicationID: currentApp.ID}
		for _, session := range h.Uses {
			if session.Origin == origin && (session.ImportID == req.ClientImportID && req.ClientImportID != "" || session.ClientID == input.ClientID || currentApp.ID != "" && session.ApplicationID == currentApp.ID) {
				return nil, h.Busy
			}
		}

		if req.ClientImportID != "" {
			view.ClientImportID, err = h.Import(req.ClientImportID, candidate)
		} else {
			view.ClientImportID, err = h.Import("", candidate)
		}
		if err != nil {
			return nil, err
		}
		view.Status = "owner_verification_required"
		view.ClientID = input.ClientID
	} else if req.EditApplication && currentApp.ID != "" {
		view.Scopes = currentApp.Scopes
		view.ClientID = currentApp.ClientID
		for _, v := range file.OAuthClientImports {
			if v.ReplacesApplicationID == currentApp.ID && v.ActorID == req.Caller.ID && v.RedirectURI == redirect {
				view.Status, view.ClientImportID, view.Scopes = "owner_verification_required", v.ID, v.Scopes
				view.ClientID = v.ClientID
			}
		}
	} else {
		var apps []registry.OAuthApplication
		for _, app := range discovery.OAuthApplications {
			if app.Origin != origin || currentApp.ID != "" && app.ID != currentApp.ID {
				continue
			}
			candidate := ApplicationCandidate{ApplicationID: app.ID, ClientID: app.ClientID, Scopes: app.Scopes, CallbackCompatible: app.RedirectURI == redirect, MissingScopes: authorization.MissingScopes(app.Scopes, scopes)}
			view.Applications = append(view.Applications, candidate)
			if candidate.CallbackCompatible && len(candidate.MissingScopes) == 0 && (req.ApplicationID == "" || req.ApplicationID == app.ID) {
				apps = append(apps, app)
			}
		}
		if req.ApplicationID != "" && len(apps) != 1 {
			return nil, h.Request
		}

		if len(apps) == 1 {
			app := apps[0]
			view.Status = "ready"
			view.ApplicationID = app.ID
			view.ClientID = app.ClientID
			view.Scopes = scopes
			records, e := authImpact(file, req.ID, app)
			if e == nil {
				view.Affected, e = h.References(records)
			}
			if e != nil {
				return nil, e
			}
		} else if len(apps) > 1 {
			view.Status = "application_selection_required"
		} else if len(view.Applications) > 0 {
			view.Status = "application_incompatible"
		} else if target.CredentialID == "" {
			for _, v := range file.OAuthClientImports {
				if v.ReplacesApplicationID == "" && v.Origin == origin && v.ActorID == req.Caller.ID && v.RedirectURI == redirect {
					view.Status = "owner_verification_required"
					view.ClientImportID = v.ID
					view.ClientID = v.ClientID
					view.Scopes = v.Scopes
				}
			}
		}
	}
	if currentApp.ID != "" && (req.Client != nil || req.EditApplication) {
		records, e := authImpact(file, target.ID, currentApp, true)
		if e == nil {
			view.Affected, e = h.References(records)
		}
		if e != nil {
			return nil, e
		}
	}
	if view.Managed && view.Status == "configuration_required" {
		view.Status = "administrator_required"
	}
	if view.Managed && currentApp.ID != "" && view.Status != "ready" {
		view.ApplicationID = currentApp.ID
	}
	// A pending existing connection still participates in the authorization fence.
	if len(view.Affected) == 0 && target.ID != "" {
		view.Affected, err = h.References([]registry.Record{target})
		if err != nil {
			return nil, err
		}
	}
	return view, nil
}
func authImpact(file registry.Snapshot, targetID string, app registry.OAuthApplication, allAccounts ...bool) ([]registry.Record, error) {
	credentialID := ""
	for _, c := range file.Platforms {
		if c.ID == targetID {
			credentialID = c.CredentialID
		}
	}
	var records []registry.Record
	for _, c := range file.Platforms {
		shared := credentialID != "" && c.CredentialKind == "oauth" && c.CredentialID == credentialID
		if len(allAccounts) > 0 && allAccounts[0] && c.CredentialKind == "oauth" {
			cred, _, err := registry.OAuthRecord(file, c.CredentialID)
			if err != nil {
				return nil, err
			}
			shared = cred.ApplicationID == app.ID
		}
		if c.ID == targetID || shared {
			records = append(records, c)
		}
	}
	return records, nil
}
