package gitlab

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func prepareLogin(req platforms.OAuthLoginInput, action string, h platforms.OAuthLoginHost) (platforms.OAuthLoginPlan, error) {
	if h.Source.Managed() && req.ClientImportID != "" {
		return platforms.OAuthLoginPlan{}, registry.ErrRequest
	}
	file := h.Snapshot
	var err error
	var target registry.Record
	for _, c := range file.Platforms {
		if c.ID == req.ID && c.Version == req.Version {
			target = c
		}
	}
	if h.Onboarding.ID != "" {
		if target.ID != "" {
			if target.URL != h.Onboarding.Origin || h.Onboarding.Generation != "" && target.Generation != h.Onboarding.Generation {
				return platforms.OAuthLoginPlan{}, registry.ErrConflict
			}
		} else {
			_, origin, e := registry.Normalize(req.Name, req.Origin)
			if e != nil || origin != h.Onboarding.Origin {
				return platforms.OAuthLoginPlan{}, registry.ErrConflict
			}
			if req.ID == h.Onboarding.PlatformID {
				req.ID = ""
			}
		}
	}
	if req.ID != "" && (target.ID == "" || target.Provider != "gitlab") {
		return platforms.OAuthLoginPlan{}, registry.ErrConflict
	}
	discovery, err := loginDiscovery(h.Source, file)
	if err != nil {
		return platforms.OAuthLoginPlan{}, err
	}
	var app registry.OAuthApplication
	var previousApp registry.OAuthApplication
	importID := ""
	if target.ID != "" {
		if req.Name != "" || req.Origin != "" {
			return platforms.OAuthLoginPlan{}, registry.ErrRequest
		}
		if target.CredentialID != "" {
			_, app, err = registry.OAuthRecord(file, target.CredentialID)
		}
	} else {
		if action == "logout" || req.Version != 0 {
			return platforms.OAuthLoginPlan{}, registry.ErrRequest
		}
		name, origin, e := registry.Normalize(req.Name, req.Origin)
		if e != nil {
			return platforms.OAuthLoginPlan{}, e
		}
		req.Name = name
		for _, v := range discovery.OAuthApplications {
			if v.ID == req.ApplicationID && v.Origin == origin {
				app = v
			}
		}
		if req.ClientImportID != "" && req.ApplicationID == "" {
			for _, v := range file.OAuthClientImports {
				if v.ReplacesApplicationID == "" && v.ID == req.ClientImportID && v.ActorID == req.Owner && v.Origin == origin {
					app = registry.OAuthApplication{ID: v.ID, Origin: v.Origin, ClientID: v.ClientID, ClientSecret: v.ClientSecret, RedirectURI: v.RedirectURI, Scopes: v.Scopes}
					importID = v.ID
				}
			}
		}
		req.ID, err = h.NewID()
		if h.Onboarding.ID != "" {
			req.ID = h.Onboarding.PlatformID
		}
		if err != nil {
			return platforms.OAuthLoginPlan{}, err
		}
	}
	if target.ID != "" && target.CredentialID == "" && action == "login" {
		for _, v := range discovery.OAuthApplications {
			if v.ID == req.ApplicationID && v.Origin == target.URL {
				app = v
			}
		}
		for _, v := range file.OAuthClientImports {
			if v.ReplacesApplicationID == "" && req.ApplicationID == "" && v.ID == req.ClientImportID && v.ActorID == req.Owner && v.Origin == target.URL {
				app = registry.OAuthApplication{ID: v.ID, Origin: v.Origin, ClientID: v.ClientID, ClientSecret: v.ClientSecret, RedirectURI: v.RedirectURI, Scopes: v.Scopes}
				importID = v.ID
			}
		}
	}
	if target.CredentialID != "" && req.ClientImportID != "" {
		if action != "login" || req.ApplicationID != "" {
			return platforms.OAuthLoginPlan{}, registry.ErrRequest
		}
		previousApp = app
		found := false
		for _, v := range file.OAuthClientImports {
			if v.ID == req.ClientImportID && v.ActorID == req.Owner && v.Origin == target.URL && v.ReplacesApplicationID == app.ID {
				app = registry.OAuthApplication{ID: app.ID, OwnerID: app.OwnerID, Origin: v.Origin, ClientID: v.ClientID, ClientSecret: v.ClientSecret, RedirectURI: v.RedirectURI, Scopes: v.Scopes}
				importID, found = v.ID, true
				break
			}
		}
		if !found {
			return platforms.OAuthLoginPlan{}, registry.ErrConflict
		}
	}
	if err != nil {
		return platforms.OAuthLoginPlan{}, err
	}
	if app.Source != "" && action != "logout" {
		app, err = (Accounts{}).CurrentApplication(h.Source, app)
		if err != nil {
			return platforms.OAuthLoginPlan{}, err
		}
	}
	redirect := h.Redirect
	if app.ID == "" || app.RedirectURI != redirect || !sourceLoginScopes(app.Scopes) || req.ApplicationID != "" && req.ApplicationID != app.ID {
		return platforms.OAuthLoginPlan{}, registry.ErrRequest
	}
	scopes := req.Scopes
	if scopes == nil {
		scopes = app.Scopes
	}
	if !sourceLoginScopes(scopes) || len((Accounts{}).MissingScopes(app.Scopes, scopes)) != 0 {
		return platforms.OAuthLoginPlan{}, registry.ErrRequest
	}
	if action == "logout" && target.CredentialKind != "oauth" {
		return platforms.OAuthLoginPlan{}, registry.ErrRequest
	}
	records, err := authImpact(file, req.ID, app, previousApp.ID != "")
	if target.ID == "" && previousApp.ID == "" && len(req.Affected) > 0 {
		for _, want := range req.Affected {
			for _, c := range file.Platforms {
				if c.ID == want.ID && c.CredentialKind == "oauth" {
					cred, _, e := registry.OAuthRecord(file, c.CredentialID)
					if e != nil {
						return platforms.OAuthLoginPlan{}, e
					}
					if cred.ApplicationID == app.ID {
						records = append(records, c)
					}
				}
			}
		}
	}
	if err != nil {
		return platforms.OAuthLoginPlan{}, err
	}

	return platforms.OAuthLoginPlan{Input: req, Target: target, Application: app, PreviousApplication: previousApp, ImportID: importID, Records: records, Scopes: scopes}, nil
}
func loginDiscovery(source registry.OAuthApplicationSource, file registry.Snapshot) (registry.Snapshot, error) {
	apps, err := source.Applications()
	file.OAuthApplications = apps
	return file, err
}
