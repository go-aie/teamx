package gitlab

import (
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlabauth"
	"github.com/go-aie/teamx/internal/platform/registry"
	"slices"
)

// New platforms bind a distinct native account. Existing shared grants remain
// readable and can still be reauthorized together.
func sourceAccountConnected(file registry.Snapshot, targetID, origin string, userID int64) bool {
	for _, c := range file.Platforms {
		if c.ID == targetID && c.CredentialID != "" {
			return false
		}
	}
	for _, c := range file.Platforms {
		if c.ID == targetID || c.Provider != "gitlab" || c.URL != origin || c.CredentialID == "" {
			continue
		}
		cred, _, err := registry.OAuthRecord(file, c.CredentialID)
		if err == nil && cred.UserID == userID {
			return true
		}
	}
	return false
}

var sourceLoginScopes = gitlabauth.ValidLoginScopes

func sourceOAuthSchema() registry.OAuthSchema {
	return registry.OAuthSchema{Legacy: true, Application: func(a registry.OAuthApplication) bool {
		secret := a.Source == "" && a.Version == 0 && platform.ValidCredential(a.ClientSecret) || a.Source == "service" && a.Version > 0 && a.ClientSecret == ""
		return a.Provider == "" && a.OwnerID > 0 && a.ClientType == "" && secret && registry.ValidOAuthRedirect(a.RedirectURI)
	}, Source: &registry.OAuthSourceSchema{LoginScopes: sourceLoginScopes, Connected: sourceAccountConnected, OwnsApplication: func(a registry.OAuthApplication, v platform.Validation) bool { return a.OwnerID == v.UserID }, RevokedScopes: func(old, allowed []string) []string {
		scopes := slices.DeleteFunc(slices.Clone(old), func(v string) bool { return !slices.Contains(allowed, v) })
		if len(scopes) == 0 {
			scopes = []string{"api"}
		}
		return scopes
	}, UpgradeCredential: func(kind string) bool { return kind == "pat" || kind == "env" }}}
}
