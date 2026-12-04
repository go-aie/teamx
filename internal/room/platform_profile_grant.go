package room

import (
	"context"
	"errors"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Frozen public identity and revisions, never native credential material.
type profileAuthorizationTarget = platforms.ProfileAuthorizationTarget

func (m *roomManager) startProfileAuthorizeLocked(ctx context.Context, op platformConnectOperation) (platformConnectOperation, error) {
	driver, err := m.profileRuntime(op.Input.Provider)
	if err != nil {
		return op, err
	}
	file, err := m.platforms.Load()
	if err != nil {
		return op, err
	}
	var selected *registry.Record
	for i := range file.Platforms {
		c := &file.Platforms[i]
		if c.ID == op.Input.PlatformID && c.Version == op.Input.PlatformVersion && c.Name == op.Input.Name && c.Provider == op.Input.Provider && c.CLIProfile != nil && c.CLIProfile.Brand == m.platformCatalog.ProfileAuthorization(op.Input.Provider).SetupBrand {
			selected = c
		}
	}
	if selected == nil {
		return op, ErrConflict
	}
	a, _, err := registry.ResolveAccessAccount(file, *selected)
	if err != nil {
		return op, ErrConflict
	}
	if m.busy || m.profileAuthBusyLocked(op.Input.Provider, selected.CLIProfile) {
		return op, ErrBusy
	}
	m.pruneProfileAuthSessionsLocked()
	if len(m.profileAuthSessions) >= 32 {
		return op, ErrCapacity
	}
	id, err := newOpaqueID()
	if err != nil {
		return op, err
	}
	runCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	s := &profileAuthSession{provider: op.Input.Provider, driver: driver, profileAuthView: profileAuthView{SessionID: id, Status: "starting", Stage: "authorization", ConfigurationFound: true}, owner: op.Source.Author.ID, profile: *selected.CLIProfile, operationID: op.ID, cancel: cancel, done: make(chan struct{}), expires: time.Now().Add(11 * time.Minute)}
	if m.profileAuthSessions == nil {
		m.profileAuthSessions = map[string]*profileAuthSession{}
	}
	m.profileAuthSessions[id] = s
	fail := func(err error) (platformConnectOperation, error) {
		cancel()
		close(s.done)
		delete(m.profileAuthSessions, id)
		return op, err
	}
	req := profileAuthRequest{Profile: selected.CLIProfile}
	for _, c := range file.Platforms {
		if c.Provider != op.Input.Provider || c.CLIProfile == nil || c.CLIProfile.Profile != selected.CLIProfile.Profile {
			continue
		}
		refs, err := m.managedPlatformReferencesLocked(c.ID)
		if err != nil {
			return fail(err)
		}
		rooms := []RoomIdentity{}
		for _, ref := range refs {
			rooms = append(rooms, ref.RoomIdentity)
		}
		req.Affected = append(req.Affected, profileAuthPlatform{ID: c.ID, Version: c.Version, ReferencedRooms: rooms})
	}
	// Persist the operation before credential side effects. Targets are the exact
	// post-invalidation revisions; startup never infers completion from old state.
	op.Schema, op.PlatformID, op.Account, op.Profile = 2, selected.ID, a.Identity, selected.CLIProfile
	op.Stage, op.Application.Status = "authorization", "reused"
	op.AuthorizationImpact = req.Affected
	for _, c := range file.Platforms {
		if c.Provider == op.Input.Provider && c.CLIProfile != nil && c.CLIProfile.Profile == s.profile.Profile {
			op.AuthorizationTargets = append(op.AuthorizationTargets, profileAuthorizationTarget{ID: c.ID, Version: c.Version + 1, Generation: c.Generation, CredentialVersion: c.CredentialVersion + 1, Profile: *c.CLIProfile, Account: c.Validation.Account})
		}
	}
	if err := m.savePlatformConnectLocked(&op); err != nil {
		return fail(err)
	}
	_, targets, pause, err := m.invalidateProfileAuthLocked(op.Input.Provider, req)
	s.pause = pause
	if err == nil {
		err = m.checkOnboardingTargetLocked(ctx, platformOnboardingSpec{MemberIdentity: op.MemberIdentity})
	}
	if err != nil {
		pause.release()
		op.Status, op.ErrorCode, op.ResultVersion = "failed", "target_changed", 1
		if errors.Is(err, errPlatformSettlement) {
			op.ErrorCode = "notification_settlement_pending"
		}
		if saveErr := m.savePlatformConnectLocked(&op); saveErr != nil {
			return fail(saveErr)
		}
		cancel()
		close(s.done)
		delete(m.profileAuthSessions, id)
		return op, nil
	}
	s.targets = targets
	go m.runProfileAuth(runCtx, s, "login")
	return op, nil
}

// Preserve every known native account and preflight all shared revisions before
// committing the independently verified login. Failed/unverified connections
// have no current identity to compare, but still need the new verification saved.
// Member grants and binding evidence are never rewritten here.
func (m *roomManager) completeProfileAuthorizationLocked(s *profileAuthSession) error {
	if m.closing {
		return ErrClosing
	}
	if s.operationID != "" {
		op, err := m.readPlatformConnectLocked(s.operationID)
		if err != nil {
			return err
		}
		if op.CancelRequested || connectTerminal(op.Status) {
			return ErrConflict
		}
		checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = m.checkOnboardingTargetLocked(checkCtx, platformOnboardingSpec{MemberIdentity: op.MemberIdentity})
		cancel()
		if err != nil {
			return err
		}
	}
	file, err := m.platforms.Load()
	if err != nil {
		return err
	}
	for _, c := range file.Platforms {
		if c.Provider != s.provider || c.CLIProfile == nil || c.CLIProfile.Profile != s.profile.Profile {
			continue
		}
		found := false
		for _, t := range s.targets {
			if t.ID == c.ID {
				found = true
			}
		}
		if !found {
			return ErrConflict
		}
	}
	tickets := []registry.Verification{}
	for _, t := range s.targets {
		found := false
		for _, c := range file.Platforms {
			if c.ID != t.ID {
				continue
			}
			if c.Version != t.Version || c.Generation != t.Generation || c.CredentialVersion != t.CredentialVersion || c.CLIProfile == nil || *c.CLIProfile != t.Profile {
				return ErrConflict
			}
			found = true
		}
		if !found {
			return ErrConflict
		}
		if t.Account.Valid() && t.Account != s.validation.Account {
			return ErrIdentity
		}
		ticket, err := m.platforms.BeginVerification(t.ID, t.Version)
		if err != nil {
			return managedPlatformError(err)
		}
		tickets = append(tickets, ticket)
	}
	if _, err := m.platforms.CompleteVerifications(tickets, s.validation); err != nil {
		return err
	}
	ids := make([]string, 0, len(s.targets))
	recoveryErrors := map[string]error{}
	for _, target := range s.targets {
		ids = append(ids, target.ID)
	}
	// The registry commit has succeeded. Recovery failures must not turn the
	// adopted account into a failed authorization or trigger a second login.
	err = m.applyAccountCheckWithRecoveryLocked(s.provider, s.profile, s.validation.Account, s.Permissions, func(id string) error {
		recoveryErrors[id] = m.resumeNotificationSubscriptionsLocked(id, s.provider, true)
		return nil
	})
	if err != nil {
		for _, id := range ids {
			recoveryErrors[id] = err
		}
	}
	s.Followup = m.authorizationFollowupLocked(ids, recoveryErrors)
	return nil
}

func (m *roomManager) commitProfileAuthorizeLocked(op *platformConnectOperation, validation platform.Validation) error {
	file, err := m.platforms.Load()
	if err != nil {
		return err
	}
	if validation.Account != op.Account {
		return ErrIdentity
	}
	for _, c := range file.Platforms {
		if c.ID != op.PlatformID {
			continue
		}
		for _, t := range op.AuthorizationTargets {
			if t.ID == c.ID && c.Version == t.Version+1 && c.Generation == t.Generation && c.CredentialVersion == t.CredentialVersion && c.CLIProfile != nil && *c.CLIProfile == t.Profile {
				if a, _, e := registry.ResolveAccessAccount(file, c); e == nil && a.Identity == op.Account {
					op.Connection = onboardingStep{Status: "connected", Version: c.Version}
					return nil
				}
			}
		}
	}
	return ErrConflict
}
