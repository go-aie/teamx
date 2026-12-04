package room

import (
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/permission"
	"github.com/go-aie/teamx/internal/platform/tool"
	"time"
)

func (m *roomManager) defaultActionGrants(provider string, caps platform.ReferenceCapabilities) []tool.ActionGrant {
	if app, ok := m.platformCatalog.ReferenceApplication(provider); ok && app.DefaultGrants != nil {
		return app.DefaultGrants(caps)
	}
	return nil
}

func (m *roomManager) capabilityMaxAge(provider string) time.Duration {
	if app, ok := m.platformCatalog.AccountCapabilities(provider); ok {
		return app.MaxAge
	}
	return 0
}
func (m *roomManager) capabilityErrorCode(provider string, err error) string {
	if app, ok := m.platformCatalog.AccountCapabilities(provider); ok {
		return app.ErrorCode(err)
	}
	return "capability_unavailable"
}
func (m *roomManager) validCapabilityReceipt(provider string, id MemberIdentity, platformID string, a platform.AccountIdentity, requested []tool.ActionGrant, auth *tool.ActionAuthorization, c *permission.MemberResult) bool {
	app, ok := m.platformCatalog.AccountCapabilities(provider)
	return ok && app.ValidReceipt(id, platformID, a, requested, auth, c)
}
