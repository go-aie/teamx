package room

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/permission"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Apply a successful, revision-checked native account observation. Permission
// gaps remain visible in the cached result; restoring a credential-paused
// subscription only resumes its existing collector, not its member actions.
// Callers must verify the account outside the manager lock before entering here.
func (m *roomManager) applyAccountCheckLocked(provider string, profile platform.CLIProfile, account platform.AccountIdentity, check *permission.PermissionCheck) error {
	return m.applyAccountCheckWithRecoveryLocked(provider, profile, account, check, func(id string) error { return m.resumeNotificationSubscriptionsLocked(id, provider, true) })
}

func (m *roomManager) applyAccountCheckWithRecoveryLocked(provider string, profile platform.CLIProfile, account platform.AccountIdentity, check *permission.PermissionCheck, restore func(string) error) error {
	if !account.Valid() || account.Provider != provider || check != nil && check.Account != account {
		return ErrIdentity
	}
	file, err := m.platforms.Load()
	if err != nil {
		return err
	}
	if check != nil && m.capabilityChecks == nil {
		m.capabilityChecks = map[string]platformCapabilityResult{}
	}
	for _, c := range file.Platforms {
		if c.CLIProfile == nil || c.CLIProfile.Profile != profile.Profile || c.Provider != provider {
			continue
		}
		a, _, err := registry.ResolveAccessAccount(file, c)
		if err != nil || a.Identity != account {
			continue
		}
		if check != nil {
			m.capabilityChecks[c.ID] = platformCapabilityResult{PlatformID: c.ID, PlatformVersion: c.Version, Generation: c.Generation, CredentialVersion: c.CredentialVersion, PermissionCheck: *check}
			m.updates.mark(uiUpdate{Topic: "platforms"})
			m.updates.markSubscribedRooms("tools")
		}
		if err := restore(c.ID); err != nil {
			return err
		}
	}
	return nil
}

// A list/get never probes a provider or repairs intent. Expired observations
// retain configured intent while readiness becomes explicitly unchecked.
func (m *roomManager) platformCapabilityResultLocked(c registry.Record) platformCapabilityResult {
	app, ok := m.platformCatalog.AccountCapabilities(c.Provider)
	if !ok {
		return platformCapabilityResult{}
	}
	p, ok := m.capabilityChecks[c.ID]
	if ok && p.PlatformVersion == c.Version && p.Generation == c.Generation && p.CredentialVersion == c.CredentialVersion && p.Account == c.Validation.Account && !time.Now().Before(p.CheckedAt) && time.Since(p.CheckedAt) < app.MaxAge {
		m.updates.atEarliest(uiUpdate{Topic: "platforms"}, p.CheckedAt.Add(app.MaxAge))
		return p
	}
	return app.Empty(c, "check_expired", time.Now(), false)
}

func (m *roomManager) memberCapabilityResultLocked(owner MemberIdentity, operator string, a registry.Account, f toolBindingsFile) memberCapabilityResult {
	var b *tool.Binding
	for i := range f.Bindings {
		v := &f.Bindings[i]
		if v.AgentID == owner.AgentID && v.MembershipID == owner.MembershipID && v.PlatformID == a.PlatformID {
			b = v
			break
		}
	}
	p := platformCapabilityResult{}
	if file, err := m.platforms.Load(); err == nil {
		for _, c := range file.Platforms {
			if c.ID == a.PlatformID {
				p = m.platformCapabilityResultLocked(c)
			}
		}
	}
	provider := a.Identity.Provider
	app, ok := m.platformCatalog.AccountCapabilities(provider)
	if !ok {
		return memberCapabilityResult{}
	}
	caps, _ := m.referenceCapabilities(provider)
	if svc, _ := m.runtimeServiceLocked(owner.RoomIdentity); svc != nil && !p.CheckedAt.IsZero() {
		u := roomUIUpdate("tools", svc.info)
		u.AgentID, u.MembershipID = owner.AgentID, owner.MembershipID
		m.updates.atEarliest(u, p.CheckedAt.Add(app.MaxAge))
	}
	access := platform.AccessContext{RoomIdentity: owner.RoomIdentity, AgentID: owner.AgentID, MembershipID: owner.MembershipID, Account: a.Identity, PlatformID: a.PlatformID, Generation: a.Generation, PlatformVersion: a.PlatformVersion, CredentialVersion: a.CredentialVersion}
	return app.ProjectMember(access, operator, b, f.Revision, p, caps, m.defaultActionGrants(provider, caps), time.Now())
}

func (m *roomManager) checkReusedProfileConnection(ctx context.Context, op platformConnectOperation, c registry.Record, call *platformCall) {
	defer m.finishPlatformCall(call)
	accounts, checkErr := m.profileAccounts(op.Input.Provider)
	var check permission.PermissionCheck
	if checkErr == nil {
		check, checkErr = accounts.CheckPermissions(ctx, *c.CLIProfile, op.Account)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, err := m.readPlatformConnectLocked(op.ID)
	if err != nil || connectTerminal(current.Status) || current.CancelRequested {
		return
	}
	op = current
	file, err := m.platforms.Load()
	valid := false
	if err == nil {
		for _, now := range file.Platforms {
			if now.ID == c.ID && now.Version == c.Version && now.Generation == c.Generation && now.CredentialVersion == c.CredentialVersion {
				valid = true
			}
		}
	}
	if !valid || m.closing || m.checkOnboardingTargetLocked(ctx, platformOnboardingSpec{MemberIdentity: op.MemberIdentity}) != nil {
		op.Status, op.ErrorCode = "failed", "target_changed"
	} else if accounts.CheckPermissions == nil {
		op.Status, op.ErrorCode = "failed", "capability_unavailable"
	} else if checkErr != nil && m.capabilityErrorCode(op.Input.Provider, checkErr) == "identity_mismatch" {
		op.Status, op.ErrorCode = "failed", "identity_mismatch"
	} else {
		op.Status, op.Stage = "completed", "complete"
		if checkErr == nil {
			op.Permissions = &check
			if err := m.applyAccountCheckLocked(c.Provider, *c.CLIProfile, check.Account, &check); err != nil {
				op.Status, op.ErrorCode = "failed", onboardingFailure(err)
			}
		}
	}
	op.ResultVersion++
	_ = m.savePlatformConnectLocked(&op)
	m.wakeConnectNotificationsLocked()
}

func sameProfileRevisions(provider string, a, b registry.Snapshot, p platform.CLIProfile) bool {
	selected := func(f registry.Snapshot) map[string]profileAuthorizationTarget {
		result := map[string]profileAuthorizationTarget{}
		for _, c := range f.Platforms {
			if c.Provider == provider && c.CLIProfile != nil && c.CLIProfile.Profile == p.Profile {
				result[c.ID] = profileAuthorizationTarget{ID: c.ID, Version: c.Version, Generation: c.Generation, CredentialVersion: c.CredentialVersion, Profile: *c.CLIProfile, Account: c.Validation.Account}
			}
		}
		return result
	}
	x, y := selected(a), selected(b)
	if len(x) != len(y) {
		return false
	}
	for id, t := range x {
		if y[id] != t {
			return false
		}
	}
	return true
}
