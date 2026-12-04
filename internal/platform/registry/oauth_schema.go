package registry

import "github.com/go-aie/teamx/internal/platform"

// OAuthSchema is pure selected-provider validation. It grants no persistence or
// network authority. Historical empty-provider records require the selected legacy codec.
type OAuthSchema struct {
	// Legacy identifies the existing numeric Source/Use wire format. At most one
	// selected provider may interpret it; absence fails closed before recovery.
	Legacy          bool
	Source          *OAuthSourceSchema
	ReusableRefresh bool
	GrantedScopes   func([]string) bool
	Application     func(OAuthApplication) bool
	Subject         func(platform.ExternalID) bool
}

func (m *Manager) SetOAuthSchemas(schemas map[string]OAuthSchema) {
	m.oauthSchemas = make(map[string]OAuthSchema, len(schemas))
	for p, s := range schemas {
		if s.Source != nil {
			native := *s.Source
			s.Source = &native
		}
		m.oauthSchemas[p] = s
	}
}

// OAuthSourceSchema interprets native rules for the original Source/Use grant
// transaction. It is pure: expected-version fences, grant changes, cleanup and
// the sole save remain in Manager.
type OAuthSourceSchema struct {
	LoginScopes       func([]string) bool
	Connected         func(Snapshot, string, string, int64) bool
	OwnsApplication   func(OAuthApplication, platform.Validation) bool
	RevokedScopes     func([]string, []string) []string
	UpgradeCredential func(string) bool
}

func legacyOAuthSchema(schemas map[string]OAuthSchema) (string, OAuthSchema, bool) {
	var provider string
	var schema OAuthSchema
	for p, s := range schemas {
		if s.Legacy {
			if provider != "" {
				return "", OAuthSchema{}, false
			}
			provider, schema = p, s
		}
	}
	return provider, schema, provider != "" && schema.Source != nil
}
