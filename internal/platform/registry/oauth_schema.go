package registry

import "github.com/go-aie/teamx/internal/platform"

// OAuthSchema is pure selected-provider validation. It grants no persistence or
// network authority. Empty-provider historical records retain GitLab rules.
type OAuthSchema struct {
	ReusableRefresh bool
	GrantedScopes   func([]string) bool
	Application     func(OAuthApplication) bool
	Subject         func(platform.ExternalID) bool
}

func (m *Manager) SetOAuthSchemas(schemas map[string]OAuthSchema) {
	m.oauthSchemas = make(map[string]OAuthSchema, len(schemas))
	for p, s := range schemas {
		m.oauthSchemas[p] = s
	}
}
