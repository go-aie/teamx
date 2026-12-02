package room

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/platform"
)

// Native verification runs outside manager.mu. The final binding mutation checks
// the same connection version and generation, membership and settings revision.
func (m *roomManager) prepareLarkBindingEvidence(ctx context.Context, req *toolBindingChange) error {
	if app, ok := m.platformCatalog.ReferenceApplication(req.Binding.Tool); !ok || app.Evidence == nil {
		return ErrRequest
	}
	q := larkChatsRequest{ServiceEpoch: req.ServiceEpoch, RoomIdentity: req.RoomIdentity, Caller: req.Caller, PlatformID: req.Binding.PlatformID, PlatformVersion: req.PlatformVersion}
	m.mu.Lock()
	a, err := m.checkLarkChatsLocked(ctx, q, nil)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	call := &platformCall{owner: req.RoomIdentity, platformID: a.PlatformID}
	call.Call = m.platformCalls.Register(call, cancel)
	m.mu.Unlock()
	defer m.finishPlatformCall(call)
	ctx = callCtx
	app, ok := m.platformCatalog.ReferenceApplication(req.Binding.Tool)
	if !ok || app.Evidence == nil {
		return ErrIdentity
	}
	access, err := m.referenceAccess(req.Binding.Tool, MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Binding.AgentID, MembershipID: req.Binding.MembershipID}, a, platform.AccountIdentity{})
	if err != nil {
		return err
	}
	r, err := app.Evidence(ctx, m.connectionProviders[req.Binding.Tool].Runtime, a, access)
	if err != nil {
		return err
	}
	if r.Status != platform.ResolutionResolved || r.Target == nil {
		return conflictReason("self_delivery", "本人自聊关系待核验，未启用投递", "Verify native self membership and target permissions.")
	}
	m.mu.Lock()
	_, err = m.checkLarkChatsLocked(ctx, q, &a)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	req.Binding.CapabilityEvidence = []platform.CapabilityEvidence{{Kind: "self_delivery", AccountOwnerConfirmed: true, CredentialVersion: a.CredentialVersion, Account: a.Identity, Target: *r.Target, Operator: req.Caller.ID}}
	return nil
}
