package room

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	lark "github.com/go-aie/teamx/internal/platform/larkauth"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func larkConnectOrigin() string { return lark.Origin("feishu") }
func validLarkConnectInput(in platformConnectInput) bool {
	return in.Origin == "" && in.ApplicationID == "" && in.AccountUsername == "" && (connectIntent(in) != "authorize" || tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0)
}
func validLarkConnect(op platformConnectOperation) bool {
	return op.Interaction.Kind == "lark_authorization" && op.ApplicationFingerprint == "" && op.BoundApplicationID == "" && !op.ApplicationImport && validLarkAuthorizationTargets(op) && (op.Profile == nil || lark.ValidProfile(*op.Profile) && op.Profile.Brand == "feishu")
}
func (m *roomManager) publicLarkConnectLocked(op platformConnectOperation) (platformConnectOperation, error) {
	if s := m.connectSessionLocked(op.ID); s != nil {
		if s.connectErr != nil {
			return op, s.connectErr
		}
		if !connectTerminal(op.Status) && !op.CancelRequested {
			v := m.publicLarkAuthView(s)
			op.Interaction.URL, op.Interaction.QRCodeURL = v.URL, v.QRCodeURL
		}
	}
	return op, nil
}
func (m *roomManager) connectSessionLocked(id string) *larkAuthSession {
	for _, s := range m.larkAuthSessions {
		if s.operationID == id {
			return s
		}
	}
	return nil
}
func (m *roomManager) checkpointPlatformConnectLocked(s *larkAuthSession) {
	m.authorizationChanged(s.owner)
	if s.operationID == "" {
		return
	}
	op, err := m.readPlatformConnectLocked(s.operationID)
	if err != nil {
		s.connectErr = err
		s.cancel()
		return
	}
	if connectTerminal(op.Status) || op.CancelRequested {
		return
	}
	op.Stage = s.Stage
	op.Status = "running"
	if s.Status == "waiting" {
		op.Status = "waiting"
	}
	if s.ConfigurationFound {
		if connectIntent(op.Input) != "authorize" {
			op.Application = onboardingStep{Status: "applied"}
		}
		p := s.profile
		op.Profile = &p
	}
	if err = m.savePlatformConnectLocked(&op); err != nil {
		s.connectErr = err
		s.cancel()
	}
}

// Called under mu after the native process has settled. The session reservation
// and the operation's cancellation fence cover the entire connection commit.
func (m *roomManager) finishPlatformConnectLocked(s *larkAuthSession) {
	m.authorizationChanged(s.owner)
	if s.operationID == "" {
		return
	}
	op, err := m.readPlatformConnectLocked(s.operationID)
	if err != nil {
		s.connectErr = err
		return
	}
	if connectTerminal(op.Status) {
		return
	}
	if s.ConfigurationFound {
		if connectIntent(op.Input) != "authorize" {
			op.Application = onboardingStep{Status: "applied"}
		}
		p := s.profile
		op.Profile = &p
	}
	cancelled := op.CancelRequested
	if cancelled {
		op.Status, op.ErrorCode = "cancelled", "cancelled"
	}
	if !cancelled {
		op.Status, op.ErrorCode = s.Status, s.ErrorCode
		switch s.Status {
		case "succeeded":
			op.Status = "running"
		case "failed", "cancelled", "expired":
		default:
			op.Status = "unknown"
		}
	}
	if s.validation.Status == "valid" && (connectIntent(op.Input) != "authorize" || s.validation.Account == op.Account) {
		op.Authorization = onboardingStep{Status: "applied"}
		if connectIntent(op.Input) != "authorize" {
			op.Account = s.validation.Account
		}
	}
	if op.Schema == 2 && s.Permissions != nil && s.Permissions.Account == op.Account {
		op.Permissions = s.Permissions
	}
	if op.Status == "running" {
		// Check the original membership again after the long authorization wait.
		checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = m.checkOnboardingTargetLocked(checkCtx, platformOnboardingSpec{MemberIdentity: op.MemberIdentity})
		cancel()
		if m.closing {
			err = ErrClosing
		}
		if err != nil {
			op.Status, op.ErrorCode = "failed", "target_changed"
		} else {
			op.Stage = "connection"
			// Persist exact account/profile evidence before touching connection state.
			err = m.savePlatformConnectLocked(&op)
			if err == nil {
				if connectIntent(op.Input) == "authorize" {
					err = m.commitLarkAuthorizeLocked(&op, s.validation)
				} else {
					err = m.commitPlatformConnectLocked(&op, s.validation)
				}
			}
			if err != nil {
				op.Status, op.ErrorCode = "unknown", "connection_unconfirmed"
			} else {
				op.Status, op.Stage, op.ErrorCode = "completed", "complete", ""
			}
		}
	}
	if op.Status == "failed" || op.Status == "expired" {
		if s.Stage == "application" && op.Application.Status == "pending" {
			op.Application = onboardingStep{Status: "failed", ErrorCode: op.ErrorCode}
		}
		if s.Stage == "authorization" && op.Authorization.Status == "pending" {
			op.Authorization = onboardingStep{Status: "failed", ErrorCode: op.ErrorCode}
		}
	}
	if op.Status == "unknown" && op.Stage == "connection" {
		op.Connection = onboardingStep{Status: "unknown", ErrorCode: op.ErrorCode}
	}
	op.ResultVersion++
	if saveErr := m.savePlatformConnectLocked(&op); saveErr != nil {
		s.connectErr = saveErr
	}
	m.wakeConnectNotificationsLocked()
}
func (m *roomManager) commitPlatformConnectLocked(op *platformConnectOperation, validation platform.Validation) error {
	// New-only target and fresh profile have no shared references to rotate.
	file, err := m.platforms.Load()
	if err != nil {
		return err
	}
	for _, c := range file.Platforms {
		if c.ID == op.PlatformID || c.Provider == "lark" && c.CLIProfile != nil && op.Profile != nil && c.CLIProfile.Profile == op.Profile.Profile {
			return ErrConflict
		}
	}
	change, err := m.platforms.Plan(registry.Request{ID: op.PlatformID, Name: op.Input.Name, Provider: "lark", URL: lark.Origin("feishu"), CLIProfile: op.Profile}, false)
	if err != nil {
		return managedPlatformError(err)
	}
	c, err := m.platforms.Commit(change)
	if err != nil {
		return err
	}
	ticket, err := m.platforms.BeginVerification(c.ID, c.Version)
	if err != nil {
		return err
	}
	c, err = m.platforms.CompleteVerification(ticket, validation)
	if err != nil {
		return err
	}
	op.Connection = onboardingStep{Status: "connected", Version: c.Version}
	return m.applyLarkAccountCheckLocked(*op.Profile, validation.Account, op.Permissions)
}
func (m *roomManager) startLarkConnectLocked(ctx context.Context, op platformConnectOperation) (platformConnectOperation, error) {
	op.Interaction.Kind = "lark_authorization"
	op.Schema = 2
	if connectIntent(op.Input) == "authorize" {
		return m.startLarkAuthorizeLocked(ctx, op)
	}
	if op.Input.PlatformID != "" {
		file, e := m.platforms.Load()
		if e != nil {
			return op, e
		}
		for _, c := range file.Platforms {
			if c.ID == op.Input.PlatformID && c.Version == op.Input.PlatformVersion && c.Provider == "lark" && c.Name == op.Input.Name {
				a, _, e := registry.ResolveAccessAccount(file, c)
				if e != nil {
					return op, ErrConflict
				}
				op.PlatformID = c.ID
				op.Account = a.Identity
				op.Stage = "authorization"
				op.Application.Status, op.Authorization.Status = "reused", "reused"
				op.Connection = onboardingStep{Status: "connected", Version: c.Version}
				if err := m.savePlatformConnectLocked(&op); err != nil {
					return op, err
				}
				checkCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				call := &platformCall{operationID: op.ID, owner: op.RoomIdentity, platformID: c.ID, agentID: op.AgentID, membershipID: op.MembershipID, tool: "lark"}
				call.Call = m.platformCalls.Register(call, cancel)
				go m.checkReusedLarkConnection(checkCtx, op, c, call)
				return op, nil
			}
		}
		return op, ErrConflict
	}
	if op.Input.PlatformVersion != 0 {
		return op, ErrRequest
	}
	// Resolve the official executable server-side. Agent input cannot choose code
	// to execute, an existing profile to overwrite, or credentials.
	s, runCtx, err := m.prepareLarkSetupLocked(larkAuthRequest{Caller: Caller{Kind: "human", ID: op.Source.Author.ID}, Brand: "feishu"})
	if err != nil {
		return op, err
	}
	s.operationID = op.ID
	if err = m.savePlatformConnectLocked(&op); err != nil {
		s.cancel()
		close(s.done)
		delete(m.larkAuthSessions, s.SessionID)
		return op, err
	}
	go m.runLarkSetup(runCtx, s, "", "feishu")
	return op, nil
}
func (m *roomManager) cancelLarkConnectLocked(ctx context.Context, op platformConnectOperation) (platformConnectOperation, error) {
	if s := m.connectSessionLocked(op.ID); s != nil {
		s.cancel()
		m.mu.Unlock()
		timer := time.NewTimer(3 * time.Second)
		select {
		case <-s.done:
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
		m.mu.Lock()
		return m.readPlatformConnectLocked(op.ID)
	}
	pending := m.cancelPlatformCallsLocked(func(c *platformCall) bool { return c.operationID == op.ID })
	if err := m.settlePlatformCallsLocked(pending); err != nil {
		return op, err
	}
	return m.finishConnectCancellationLocked(op)
}

func larkConnectResultSummary(op platformConnectOperation) string {
	return connectionOutcomeSummary(op, "飞书")
}
