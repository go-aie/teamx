package registry

import (
	"github.com/go-aie/teamx/internal/platform"
	"slices"
)

// The registry tests inject a numeric Source codec. Production has no default
// native rules; selected app tests cover the real provider implementation.
func testSourceSchema() OAuthSchema {
	return OAuthSchema{Legacy: true, Application: func(a OAuthApplication) bool {
		return a.OwnerID > 0 && a.ClientType == "" && validApplicationSecret(a) && validRedirect(a.RedirectURI)
	}, Source: &OAuthSourceSchema{
		LoginScopes: func(s []string) bool {
			return slices.Equal(s, []string{"api"}) || slices.Equal(s, []string{"api", "write_repository"})
		},
		Connected: func(f Snapshot, target, origin string, user int64) bool {
			for _, c := range f.Platforms {
				if c.ID == target && c.CredentialID != "" {
					return false
				}
			}
			for _, c := range f.Platforms {
				if c.ID == target || c.Provider != "gitlab" || c.URL != origin || c.CredentialID == "" {
					continue
				}
				v, _, e := OAuthRecord(f, c.CredentialID)
				if e == nil && v.UserID == user {
					return true
				}
			}
			return false
		},
		OwnsApplication: func(a OAuthApplication, v platform.Validation) bool { return a.OwnerID == v.UserID },
		RevokedScopes: func(s, a []string) []string {
			out := slices.DeleteFunc(slices.Clone(s), func(v string) bool { return !slices.Contains(a, v) })
			if len(out) == 0 {
				out = []string{"api"}
			}
			return out
		},
		UpgradeCredential: func(k string) bool { return k == "pat" || k == "env" },
	}}
}
