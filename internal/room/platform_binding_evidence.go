package room

import (
	"context"
	"github.com/go-aie/teamx/internal/app/platforms"
	"time"

	"github.com/go-aie/teamx/internal/platform"
)

// Native verification runs outside manager.mu. The final binding mutation checks
// the same connection version and generation, membership and settings revision.
func (m *roomManager) prepareCapabilityBindingEvidence(ctx context.Context, req *toolBindingChange) error {
	if app, ok := m.platformCatalog.ReferenceApplication(req.Binding.Tool); !ok || app.Evidence == nil {
		return ErrRequest
	}
	q := platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{ServiceEpoch: req.ServiceEpoch, RoomIdentity: req.RoomIdentity}, Caller: req.Caller}, PlatformID: req.Binding.PlatformID, PlatformVersion: req.PlatformVersion}
	m.mu.Lock()
	a, err := m.checkAccountQueryLocked(ctx, q, req.Binding.Tool, false, nil)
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
		if app.EvidenceFailure != nil {
			return managedPlatformError(toolRuntimeError(app.EvidenceFailure()))
		}
		return ErrConflict
	}
	m.mu.Lock()
	_, err = m.checkAccountQueryLocked(ctx, q, req.Binding.Tool, false, &a)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	req.Binding.CapabilityEvidence = []platform.CapabilityEvidence{{Kind: app.EvidenceKind, AccountOwnerConfirmed: true, CredentialVersion: a.CredentialVersion, Account: a.Identity, Target: *r.Target, Operator: req.Caller.ID}}
	return nil
}
