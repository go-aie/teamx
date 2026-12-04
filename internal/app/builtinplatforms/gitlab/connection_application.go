package gitlab

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"strings"
	"unicode"
	"unicode/utf8"
)

func sourceConnection() *platforms.SourceConnectionApplication {
	return &platforms.SourceConnectionApplication{
		CLIHelp: "GitLab connect flags: --application-id ID chooses a verified compatible OAuth application; --account-username USER checks the expected GitLab account. A mismatch is rejected.\n",
		ConfigureFlags: func(f *flag.FlagSet) func() json.RawMessage {
			var in struct {
				ApplicationID   string `json:"application_id,omitempty"`
				AccountUsername string `json:"account_username,omitempty"`
			}
			f.StringVar(&in.ApplicationID, "application-id", "", "verified compatible GitLab OAuth application ID")
			f.StringVar(&in.AccountUsername, "account-username", "", "expected GitLab username; mismatch is rejected")
			return func() json.RawMessage { b, _ := json.Marshal(in); return b }
		},
		OriginMessage: "GitLab authorization requires the configured service origin", MemberMessage: "Original GitLab connection member is no longer available",
		DiscoveryKeys: []string{"gitlab_applications", "gitlab_managed", "gitlab_enabled"},
		Discovery: func(env platforms.SourceConnectionEnvironment) any {
			return struct {
				Applications []platforms.SourceApplicationCandidate `json:"gitlab_applications"`
				Managed      bool                                   `json:"gitlab_managed"`
				Enabled      bool                                   `json:"gitlab_enabled"`
			}{connectionApplications(env), env.Source.Managed(), env.Enabled}
		},
		ValidInput: validConnectionInput, ValidState: validConnectionState, ConfigureOrigin: configureConnectionOrigin, Start: startConnection, Setup: connectionSetup, Applications: connectionApplications, ResolveApplication: resolveConnectionApplication, RecordMatches: connectionRecordMatches, Fingerprint: applicationFingerprint,
		ValidApplication: func(app registry.OAuthApplication, redirect string) bool {
			return app.RedirectURI == redirect && sourceLoginScopes(app.Scopes)
		},
		Identity: func(op platforms.SourceConnectionState, v platform.Validation) (platform.AccountIdentity, bool) {
			if op.Input.AccountUsername != "" && !strings.EqualFold(op.Input.AccountUsername, v.Username) {
				return platform.AccountIdentity{}, false
			}
			return gitlab.LegacyAccountIdentity(op.Origin(), v)
		},
	}
}
func validConnectionText(value string) bool {
	return strings.TrimSpace(value) != "" && utf8.ValidString(value)
}
func connectionRedirect(env platforms.SourceConnectionEnvironment) (string, error) {
	return env.Redirect, env.RedirectError
}
func connectionConflict(field, message, hint string) error {
	return &platformtools.Diagnostic{Field: field, Message: message, Hint: hint, Conflict: true}
}
func validConnectionInput(in platforms.ConnectionInput) bool {
	if in.Intent != "" {
		return false
	}
	if in.Origin == "" {
		return in.ApplicationID == "" && in.PlatformID == "" && in.PlatformVersion == 0 && validConnectionText(in.Name) &&
			strings.TrimSpace(in.Name) == in.Name && len(in.Name) <= 128 && strings.IndexFunc(in.Name, unicode.IsControl) < 0 && validConnectionUsername(in.AccountUsername)
	}
	_, origin, err := registry.Normalize(in.Name, in.Origin)
	return err == nil && origin == in.Origin && (in.ApplicationID == "" || tool.OpaqueID(in.ApplicationID)) && validConnectionUsername(in.AccountUsername)
}
func validConnectionUsername(username string) bool {
	return username == "" || validConnectionText(username) && len(username) <= 255 && !strings.ContainsAny(username, " /\\\t\n")
}

func configureConnectionOrigin(op platforms.SourceConnectionState, origin string, env platforms.SourceConnectionEnvironment) (platforms.SourceConnectionState, error) {
	if op.Input.Provider != "gitlab" || env.Source.Managed() || !env.Enabled || op.Status != "waiting" || op.Stage != "application" || op.CancelRequested || op.Input.PlatformID != "" || op.Input.ApplicationID != "" || op.ApplicationFingerprint != "" || env.Active {
		return op, registry.ErrConflict
	}
	_, normalized, err := registry.Normalize(op.Input.Name, strings.TrimSpace(origin))
	if err != nil {
		return op, registry.ErrRequest
	}
	if normalized == op.Origin() {
		return op, nil
	}
	op.ConfiguredOrigin = normalized
	err = nil
	return op, err
}

func validConnectionState(op platforms.SourceConnectionState) bool {
	if op.ConfiguredOrigin != "" {
		_, origin, err := registry.Normalize(op.Input.Name, op.ConfiguredOrigin)
		if err != nil || origin != op.ConfiguredOrigin || op.Input.ApplicationID != "" || op.Input.PlatformID != "" {
			return false
		}
	}
	if op.Schema != 1 || op.InteractionKind != "gitlab_authorization" || op.ForeignFields {
		return false
	}
	if op.BoundApplicationID != "" && (!tool.OpaqueID(op.BoundApplicationID) || op.Input.ApplicationID != "" || op.Input.PlatformID != "") || op.ApplicationImport && op.BoundApplicationID == "" {
		return false
	}
	if op.ApplicationFingerprint == "" {
		return op.Input.ApplicationID == "" && op.Input.PlatformID == "" && op.BoundApplicationID == "" && op.Stage == "application" && (op.Status == "waiting" || op.CancelRequested)
	}
	return op.Origin() != "" && len(op.ApplicationFingerprint) == 64 && (op.Input.ApplicationID != "" || op.Input.PlatformID != "" || op.BoundApplicationID != "")
}
func connectionApplications(env platforms.SourceConnectionEnvironment) []platforms.SourceApplicationCandidate {
	apps := []platforms.SourceApplicationCandidate{}
	file, err := loginDiscovery(env.Source, env.Snapshot)
	if err != nil {
		return apps
	}
	redirect, err := env.Redirect, env.RedirectError
	for _, a := range file.OAuthApplications {
		v := platforms.SourceApplicationCandidate{ID: a.ID, Origin: a.Origin, Compatible: true}
		switch {
		case err != nil:
			v.Compatible, v.Reason = false, "service_address_unavailable"
		case a.RedirectURI != redirect:
			v.Compatible, v.Reason = false, "redirect_mismatch"
		case !sourceLoginScopes(a.Scopes):
			v.Compatible, v.Reason = false, "invalid_scope"
		}
		apps = append(apps, v)
	}
	return apps
}
func connectionFingerprint(app registry.OAuthApplication) string {
	data, _ := json.Marshal(app)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func connectionRecordMatches(op platforms.SourceConnectionState, file registry.Snapshot, c registry.Record) bool {
	if c.Provider != "gitlab" || c.URL != op.Origin() || c.Name != op.Input.Name || c.ID != op.PlatformID {
		return false
	}
	cred, app, err := registry.OAuthRecord(file, c.CredentialID)
	return err == nil && cred.State == "active" && app.ID == connectApplicationID(op) && applicationFingerprint(app, op.ApplicationImport) == op.ApplicationFingerprint
}
func startConnection(op platforms.SourceConnectionState, env platforms.SourceConnectionEnvironment) (platforms.SourceConnectionState, error) {
	if !env.Enabled {
		return op, registry.ErrRequest
	}
	if env.Source.Managed() && op.Input.Origin == "" {
		return op, registry.ErrRequest
	}
	file, err := loginDiscovery(env.Source, env.Snapshot)
	if err != nil {
		return op, err
	}
	op.InteractionKind = "gitlab_authorization"
	if op.Input.PlatformID == "" && op.Input.ApplicationID == "" {
		op.Status, op.Stage = "waiting", "application"
		return op, nil
	}
	if op.Input.PlatformID != "" {
		for _, c := range file.Platforms {
			if c.ID != op.Input.PlatformID || c.Version != op.Input.PlatformVersion || c.Provider != "gitlab" || c.URL != op.Origin() || c.Name != op.Input.Name {
				continue
			}
			a, e := env.Account(c)
			cred, app, ce := registry.OAuthRecord(file, c.CredentialID)
			if e != nil || ce != nil || cred.State != "active" || op.Input.ApplicationID != "" && op.Input.ApplicationID != app.ID || op.Input.AccountUsername != "" && !strings.EqualFold(c.Validation.Username, op.Input.AccountUsername) {
				return op, registry.ErrConflict
			}
			// Keep fixed input intact. Reuse does not need a new compatible callback.
			op.PlatformID, op.Account, op.ApplicationFingerprint = c.ID, a.Identity, connectionFingerprint(app)
			op.Status, op.Stage, op.ResultVersion = "completed", "complete", 1
			op.ApplicationStatus, op.AuthorizationStatus = "reused", "reused"
			op.ConnectionStatus, op.ConnectionVersion = "connected", c.Version
			return op, nil
		}
		return op, registry.ErrConflict
	}
	if op.Input.PlatformVersion != 0 {
		return op, registry.ErrRequest
	}
	for _, a := range file.OAuthApplications {
		if a.ID != op.Input.ApplicationID || a.Origin != op.Origin() {
			continue
		}
		redirect, e := connectionRedirect(env)
		if e != nil || a.RedirectURI != redirect || !sourceLoginScopes(a.Scopes) {
			return op, connectionConflict("application_id", "GitLab OAuth application is incompatible", "Open Settings → Platforms to check the service callback and required scopes.")
		}
		op.ApplicationFingerprint = connectionFingerprint(a)
		op.ApplicationStatus = "reused"
		op.Status, op.Stage = "waiting", "authorization"
		return op, nil
	}
	return op, connectionConflict("application_id", "No compatible verified GitLab OAuth application", "Configure and verify the application in Settings → Platforms, then use its exact application ID. Never submit credentials through chat.")
}

func connectApplicationID(op platforms.SourceConnectionState) string {
	if op.BoundApplicationID != "" {
		return op.BoundApplicationID
	}
	return op.Input.ApplicationID
}
func applicationFingerprint(app registry.OAuthApplication, imported bool) string {
	if imported {
		// Ownership is verified by the native callback after the import is bound.
		app.OwnerID = 0
	}
	return connectionFingerprint(app)
}
func resolveConnectionApplication(op platforms.SourceConnectionState, env platforms.SourceConnectionEnvironment, applicationID, clientImportID string) (registry.OAuthApplication, string, error) {
	file, err := loginDiscovery(env.Source, env.Snapshot)
	if err != nil {
		return registry.OAuthApplication{}, "", err
	}

	id, imported := connectApplicationID(op), op.ApplicationImport
	if op.ApplicationFingerprint == "" {
		id, imported = applicationID, clientImportID != ""
		if imported {
			id = clientImportID
		}
	}
	var app registry.OAuthApplication
	if imported {
		for _, v := range file.OAuthClientImports {
			if v.ID == id && v.ActorID == op.Owner && v.Origin == op.Origin() && v.ReplacesApplicationID == "" {
				app = registry.OAuthApplication{ID: v.ID, Origin: v.Origin, ClientID: v.ClientID, ClientSecret: v.ClientSecret, RedirectURI: v.RedirectURI, Scopes: v.Scopes}
			}
		}
	} else {
		for _, v := range file.OAuthApplications {
			if v.ID == id && v.Origin == op.Origin() {
				app = v
			}
		}
	}
	if app.ID == "" || op.ApplicationFingerprint != "" && applicationFingerprint(app, imported) != op.ApplicationFingerprint {
		return app, "", registry.ErrConflict
	}
	if imported {
		return app, id, nil
	}
	return app, "", nil
}

func connectionSetup(op platforms.SourceConnectionState, env platforms.SourceConnectionEnvironment) (*platforms.SourceApplicationSetup, error) {
	var err error
	setup := &platforms.SourceApplicationSetup{Managed: env.Source.Managed(), Origin: op.Origin(), ApplicationsURL: op.Origin() + "/-/user_settings/applications", Scopes: []string{"api"}, Applications: []platforms.SourceApplicationCandidate{}}
	if setup.Managed || setup.Origin == "" {
		setup.ApplicationsURL = ""
	}
	setup.RedirectURI, err = connectionRedirect(env)
	if err != nil {
		setup.ErrorCode = "service_address_unavailable"
	}
	for _, a := range connectionApplications(env) {
		if a.Origin == op.Origin() {
			setup.Applications = append(setup.Applications, a)
		}
	}
	return setup, nil
}
