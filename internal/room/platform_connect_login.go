package room

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Schema 4. Pending reserves the private profile until the adapter confirms
// publication or deletion. Only Generation from the pre-commit plan can prove
// that a registry entry belongs to this operation after restart.
type loginEvidence struct {
	ID         string `json:"profile_id"`
	Generation string `json:"generation,omitempty"`
	Pending    bool   `json:"pending"`
}

const (
	loginConnectSchema = 4
	loginLifetime      = 24 * time.Hour
	// A fresh registry record starts at one and is verified exactly once.
	loginSavedVersion    = 1
	loginVerifiedVersion = loginSavedVersion + 1
)

func (m *roomManager) validLoginConnect(op platformConnectOperation, login *platforms.LoginConnect) bool {
	if op.Schema != loginConnectSchema || op.Interaction.Kind != login.InteractionKind || op.Native != nil || op.ApplicationImport || op.BoundApplicationID != "" || op.ApplicationFingerprint != "" || op.AuthorizationImpact != nil || op.AuthorizationTargets != nil || op.Permissions != nil || op.ResultVersion > 1 {
		return false
	}
	if !reflect.DeepEqual(op.Application, onboardingStep{Status: "not_applicable"}) {
		return false
	}
	for _, s := range []onboardingStep{op.Authorization, op.Connection} {
		if !reflect.DeepEqual(s, onboardingStep{Status: s.Status, Version: s.Version}) {
			return false
		}
	}
	origin := m.connectOperationOrigin(op)
	if op.ConfiguredOrigin != "" {
		_, normalized, err := registry.Normalize(op.Input.Name, origin)
		if err != nil || origin != normalized || op.Input.Origin != "" {
			return false
		}
	}
	if op.Authorization.Version != 0 || op.Account != (platform.AccountIdentity{}) && !login.ValidAccount(op.Account) {
		return false
	}
	if op.Input.PlatformID != "" {
		return op.Login == nil && op.Profile == nil && op.Status == "completed" && op.Stage == "complete" &&
			op.Authorization.Status == "reused" && op.Connection.Version == op.Input.PlatformVersion
	}
	if op.Login == nil || op.Login.Generation == "" {
		if op.Profile != nil || op.Account != (platform.AccountIdentity{}) || op.Stage != "authorization" ||
			op.Authorization.Status != "pending" || op.Connection.Status != "pending" || op.Connection.Version != 0 {
			return false
		}
		if op.Login == nil {
			return op.Status == "waiting" || op.Status == "expired" || op.CancelRequested
		}
		if op.Status == "waiting" || op.Status == "expired" {
			return false
		}
	}
	if !tool.OpaqueID(op.Login.ID) || origin == "" || !connectTerminal(op.Status) && !op.Login.Pending {
		return false
	}
	if op.Login.Generation == "" {
		return true
	}
	if !tool.OpaqueID(op.Login.Generation) || op.Profile == nil || op.Profile.Profile != op.Login.ID ||
		!m.connectionProviders[op.Input.Provider].ValidProfile(origin, *op.Profile) || !op.Account.Valid() || op.Authorization.Status != "applied" {
		return false
	}
	if op.Status == "completed" {
		return op.Stage == "complete" && op.Connection.Version == loginVerifiedVersion && !op.Login.Pending
	}
	if op.Stage != "connection" {
		return false
	}
	switch op.Connection.Status {
	case "pending":
		return !connectTerminal(op.Status) && op.Connection.Version == 0
	case "unknown":
		return connectTerminal(op.Status) && op.Connection.Version <= loginVerifiedVersion
	case "applied":
		return connectTerminal(op.Status) && op.Connection.Version == loginSavedVersion
	case "connected":
		return op.Status == "cancelled" && op.Connection.Version == loginVerifiedVersion
	}
	return false
}

func (m *roomManager) startLoginConnectLocked(op platformConnectOperation, login *platforms.LoginConnect) (platformConnectOperation, error) {
	op.Schema, op.Interaction.Kind, op.Stage, op.Status = loginConnectSchema, login.InteractionKind, "authorization", "waiting"
	op.Application.Status = "not_applicable"
	file, err := m.platforms.Load()
	if err != nil {
		return op, err
	}
	if op.Input.PlatformID != "" {
		for _, c := range file.Platforms {
			if c.ID != op.Input.PlatformID || c.Version != op.Input.PlatformVersion || c.Provider != op.Input.Provider || c.Name != op.Input.Name || op.Input.Origin != "" && op.Input.Origin != c.URL {
				continue
			}
			a, _, err := registry.ResolveAccessAccount(file, c)
			if err != nil || !login.ValidAccount(a.Identity) {
				break
			}
			if op.Input.Origin == "" {
				op.ConfiguredOrigin = c.URL
			}
			op.PlatformID, op.Account = c.ID, a.Identity
			op.Status, op.Stage, op.ResultVersion = "completed", "complete", 1
			op.Authorization.Status = "reused"
			op.Connection = onboardingStep{Status: "connected", Version: c.Version}
			break
		}
		if op.Status != "completed" {
			return op, &requestDiagnostic{cause: ErrConflict, Field: "platform_id", Outcome: "not_applied", Message: "No matching verified connection at the requested version.", Hint: "Check platforms list and confirm the exact account."}
		}
	}
	err = m.savePlatformConnectLocked(&op)
	return op, err
}

func (m *roomManager) expireLoginLocked(op platformConnectOperation) error {
	if time.Now().Before(op.CreatedAt.Add(loginLifetime)) {
		return nil
	}
	op.Status, op.ErrorCode, op.ResultVersion = "expired", "expired", 1
	return m.savePlatformConnectLocked(&op)
}

func (m *roomManager) loginReservedLocked(provider, id string) bool {
	if m.connectionProviders[provider].LoginConnect == nil {
		return false
	}
	ops, err := m.platformConnectOperationsLocked()
	if err != nil {
		return true
	}
	for _, op := range ops {
		if op.Input.Provider == provider && op.Login != nil && op.Login.Pending && op.Login.ID == id {
			return true
		}
	}
	return false
}

func (m *roomManager) submitLoginLocked(op platformConnectOperation, origin, pat string) (platformConnectOperation, error) {
	adapter := m.connectionProviders[op.Input.Provider]
	if adapter.LoginConnect == nil || op.Status != "waiting" || !time.Now().Before(op.CreatedAt.Add(loginLifetime)) {
		return op, ErrConflict
	}
	if !platform.ValidCredential(pat) {
		return op, invalidField("pat", "Enter a valid credential. Login has not started.")
	}
	fixed := m.connectOperationOrigin(op)
	if origin == "" {
		origin = fixed
	}
	_, normalized, err := adapter.Normalize(op.Input.Name, origin)
	if err != nil || fixed != "" && normalized != fixed {
		return op, invalidField("origin", "Check the HTTPS instance. Login has not started.")
	}
	if op.Input.Origin == "" {
		op.ConfiguredOrigin = normalized
	}
	id, err := newOpaqueID()
	if err != nil {
		return op, err
	}
	attempt, err := adapter.LoginConnect.Prepare(adapter.Runtime, m.connectionEnvironment(), normalized, id, op.ID, platform.NewSecret(pat))
	if err != nil {
		var failure *platforms.AuthenticationFailure
		if errors.As(err, &failure) {
			return op, &requestDiagnostic{cause: ErrConflict, Field: "provider", Reason: failure.Code, Outcome: "not_applied", Message: "The configured login program is unavailable. Login has not started.", Hint: "Check the service configuration before retrying."}
		}
		return op, managedPlatformError(err)
	}
	op.Login = &loginEvidence{ID: id, Pending: true}
	op.Status, op.ErrorCode = "running", ""
	if err = m.savePlatformConnectLocked(&op); err != nil {
		attempt.Release()
		return op, &requestDiagnostic{cause: err, OperationID: op.ID, Message: "Login was not started. Check this operation before submitting again.", Hint: "Refresh the original card."}
	}
	ctx, cancel := context.WithCancel(context.Background())
	call := &platformCall{operationID: op.ID, owner: op.RoomIdentity, agentID: op.AgentID, membershipID: op.MembershipID, platformID: op.PlatformID, tool: op.Input.Provider}
	call.Call = m.platformCalls.Register(call, cancel)
	go func() {
		defer m.finishPlatformCall(call)
		defer attempt.Release()
		p, v, loginErr := attempt.Run(ctx)
		m.mu.Lock()
		defer m.mu.Unlock()
		current, err := m.readPlatformConnectLocked(op.ID)
		if err != nil || current.Login == nil || current.Login.ID != id || connectTerminal(current.Status) {
			return
		}
		if current.CancelRequested || ctx.Err() != nil || m.closing || m.platformMemberChanges[op.MemberIdentity] {
			current.CancelRequested = true
			_, _ = m.reconcileLoginLocked(current, "cancelled")
			return
		}
		if current.Version != op.Version || current.MemberIdentity != op.MemberIdentity || current.PlatformID != op.PlatformID || m.connectOperationOrigin(current) != normalized {
			return
		}
		svc, rt := m.runtimeServiceLocked(op.RoomIdentity)
		if svc == nil || rt.busy || m.busy || svc.closing.Load() {
			_, _ = m.reconcileLoginLocked(current, "target_unavailable")
			return
		}
		snapshot, err := svc.store.LoadRoom()
		if err != nil || !memberEligible(snapshot.Members, op.AgentID, op.MembershipID, canConnectPlatform) {
			_, _ = m.reconcileLoginLocked(current, "target_unavailable")
			return
		}
		if loginErr != nil {
			code := "login_failed"
			var failure *platforms.AuthenticationFailure
			if errors.As(loginErr, &failure) && failure.Code == "credential_rejected" {
				code = failure.Code
			}
			_, _ = m.reconcileLoginLocked(current, code)
			return
		}
		m.commitLoginLocked(current, p, v)
	}()
	return op, nil
}

func (m *roomManager) commitLoginLocked(op platformConnectOperation, p platform.CLIProfile, v platform.Validation) {
	adapter := m.connectionProviders[op.Input.Provider]
	origin := m.connectOperationOrigin(op)
	if p.Profile != op.Login.ID || !adapter.ValidProfile(origin, p) || v.Status != "valid" || v.Account.Instance != origin || !adapter.LoginConnect.ValidAccount(v.Account) {
		_, _ = m.reconcileLoginLocked(op, "invalid_response")
		return
	}
	file, err := m.platforms.Load()
	if err != nil {
		return
	}
	for _, c := range file.Platforms {
		if c.ID == op.PlatformID || c.Provider == op.Input.Provider && (c.CLIProfile != nil && c.CLIProfile.Profile == p.Profile || c.Validation.Account == v.Account) {
			_, _ = m.reconcileLoginLocked(op, "connection_conflict")
			return
		}
	}
	change, err := m.platforms.Plan(registry.Request{ID: op.PlatformID, Name: op.Input.Name, Provider: op.Input.Provider, URL: origin, CLIProfile: &p}, false)
	if err != nil {
		_, _ = m.reconcileLoginLocked(op, "connection_failed")
		return
	}
	op.Profile, op.Account, op.Stage = &p, v.Account, "connection"
	op.Login.Generation = change.Generation()
	op.Authorization.Status = "applied"
	if err := m.savePlatformConnectLocked(&op); err != nil {
		if !errors.Is(err, ErrCommitUnknown) {
			if prior, e := m.readPlatformConnectLocked(op.ID); e == nil {
				_, _ = m.reconcileLoginLocked(prior, "connection_failed")
			}
		}
		return
	}
	c, err := m.platforms.Commit(change)
	if err == nil {
		var ticket registry.Verification
		ticket, err = m.platforms.BeginVerification(c.ID, c.Version)
		if err == nil {
			_, err = m.platforms.CompleteVerification(ticket, v)
		}
	}
	if errors.Is(err, ErrCommitUnknown) {
		return
	}
	_, _ = m.reconcileLoginLocked(op, "connection_unknown")
}

// Re-read the registry even on the success path. Recovery never runs login,
// commits a candidate, or repeats verification. The store's unknown-write
// latch also fences credential deletion until a new manager owns the Space.
func (m *roomManager) reconcileLoginLocked(op platformConnectOperation, reason string) (platformConnectOperation, error) {
	if err := m.store.check(true); err != nil {
		return op, err
	}
	file, err := m.platforms.Load()
	if err != nil {
		return op, err
	}
	terminal := connectTerminal(op.Status)
	if !terminal {
		op.Status, op.ErrorCode, op.ResultVersion = "unknown", reason, 1
		if op.CancelRequested {
			op.Status, op.ErrorCode = "cancelled", "cancelled"
		} else if op.Login != nil && op.Login.Generation == "" && reason != "service_restarted" {
			op.Status = "failed"
		}
	}
	if op.Login != nil && op.Login.Pending {
		referenced, owned := false, false
		for _, c := range file.Platforms {
			if c.Provider != op.Input.Provider || c.CLIProfile == nil || c.CLIProfile.Profile != op.Login.ID {
				continue
			}
			referenced = true
			if c.ID != op.PlatformID || c.Generation != op.Login.Generation || c.CredentialVersion != 1 || c.Name != op.Input.Name || c.URL != m.connectOperationOrigin(op) || op.Profile == nil || *c.CLIProfile != *op.Profile {
				continue
			}
			owned = true
			a, _, e := registry.ResolveAccessAccount(file, c)
			verified := c.Version == loginVerifiedVersion && e == nil && a.Identity == op.Account
			if !terminal {
				op.Connection = onboardingStep{Status: "unknown"}
				if c.Version == loginSavedVersion {
					op.Connection = onboardingStep{Status: "applied", Version: loginSavedVersion}
				}
				if verified {
					op.Connection = onboardingStep{Status: "connected", Version: loginVerifiedVersion}
					if !op.CancelRequested {
						op.Status, op.Stage, op.ErrorCode = "completed", "complete", ""
					}
				}
			}
		}
		if !terminal && op.Login.Generation != "" && !owned {
			op.Connection.Status = "unknown"
		}
		if owned || !referenced {
			adapter := m.connectionProviders[op.Input.Provider].LoginConnect
			if adapter.Settle(m.connectionEnvironment(), op.Login.ID, op.ID, owned) == nil {
				op.Login.Pending = false
			}
		}
		if !terminal && op.Login.Pending && op.Status == "completed" {
			// The registry alone cannot establish that the private profile
			// survived the interruption and was successfully published.
			op.Status, op.Stage, op.ErrorCode = "unknown", "connection", "profile_unavailable"
			op.Connection.Status = "unknown"
		}
		if terminal && op.Login.Pending {
			return op, nil
		}
		if !terminal && !op.Login.Pending && !referenced && !op.CancelRequested && reason == "credential_rejected" {
			op.Status, op.ResultVersion, op.Login = "waiting", 0, nil
		}
	}
	err = m.savePlatformConnectLocked(&op)
	if err == nil && !terminal {
		m.wakeConnectNotificationsLocked()
	}
	return op, err
}

// An older account picker may have saved a connection independently of
// submitting the choice. Only the original receipt can resolve that intent.
func existingAccountOperation(family, id string) error {
	return conflictReason("source_seq", "Account operation already exists: platforms/"+family+"/"+id,
		"Run teamx platforms "+family+" status --operation-id "+id+". Check the original intent and account before continuing. A separate account action needs a new human request.")
}
