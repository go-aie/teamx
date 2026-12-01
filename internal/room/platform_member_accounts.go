package room

import (
	"context"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Provider selection comes from the verified connection, never from a tool
// binding or an Agent-supplied account identity. Human management stays separate.
func (m *roomManager) platformMemberAccountLocked(ctx context.Context, req platformMemberRequest) (registry.Account, error) {
	if err := ctx.Err(); err != nil {
		return registry.Account{}, err
	}
	if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}); err != nil {
		return registry.Account{}, err
	}
	if m.busy || m.roomBusyLocked(req.RoomIdentity) {
		return registry.Account{}, ErrBusy
	}
	file, err := m.platforms.Load()
	if err != nil {
		return registry.Account{}, err
	}
	for _, p := range file.Platforms {
		if p.ID != req.Input.PlatformID {
			continue
		}
		valid := m.connectionProviders[p.Provider].ValidMemberAccount
		if valid == nil {
			return registry.Account{}, ErrRequest
		}
		a, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, p.ID, p.Provider)
		if err == nil && a.PlatformVersion != req.Input.PlatformVersion {
			err = versionConflict("platform_version", req.Input.PlatformVersion, a.PlatformVersion, "The platform account/verification changed; inspect the exact connection before reconciling.")
		}
		if err == nil && !valid(a) {
			err = ErrConflict
		}
		return a, err
	}
	return registry.Account{}, ErrRequest
}
