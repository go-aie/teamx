package room

import (
	"context"
	"errors"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"net/http"
	"time"
)

type sourceConnectionSetup = platforms.SourceApplicationSetup

func (m *roomManager) sourceConnectionApplication(provider string) *platforms.SourceConnectionApplication {
	declaration := m.connectionProviders[provider].BrowserAuthorization
	if declaration == nil {
		return nil
	}
	return declaration.Connection
}
func sourceConnectionState(op platformConnectOperation) platforms.SourceConnectionState {
	return platforms.SourceConnectionState{Input: op.Input, ID: op.ID, Owner: op.Source.Author.ID, Schema: op.Schema,
		ForeignFields:   op.Profile != nil || len(op.AuthorizationTargets) != 0 || len(op.AuthorizationImpact) != 0 || op.Permissions != nil,
		InteractionKind: op.Interaction.Kind, ConfiguredOrigin: op.ConfiguredOrigin, Status: op.Status, Stage: op.Stage, ErrorCode: op.ErrorCode, PlatformID: op.PlatformID, Account: op.Account,
		BoundApplicationID: op.BoundApplicationID, ApplicationFingerprint: op.ApplicationFingerprint, ApplicationImport: op.ApplicationImport, CancelRequested: op.CancelRequested, ResultVersion: op.ResultVersion,
		ApplicationStatus: op.Application.Status, AuthorizationStatus: op.Authorization.Status, ConnectionStatus: op.Connection.Status, ConnectionVersion: op.Connection.Version}
}
func applySourceConnectionState(op platformConnectOperation, s platforms.SourceConnectionState) platformConnectOperation {
	op.Interaction.Kind, op.ConfiguredOrigin, op.Status, op.Stage, op.ErrorCode = s.InteractionKind, s.ConfiguredOrigin, s.Status, s.Stage, s.ErrorCode
	op.PlatformID, op.Account, op.BoundApplicationID, op.ApplicationFingerprint, op.ApplicationImport, op.ResultVersion = s.PlatformID, s.Account, s.BoundApplicationID, s.ApplicationFingerprint, s.ApplicationImport, s.ResultVersion
	op.Application.Status, op.Authorization.Status, op.Connection.Status, op.Connection.Version = s.ApplicationStatus, s.AuthorizationStatus, s.ConnectionStatus, s.ConnectionVersion
	return op
}
func (m *roomManager) sourceEnabled(provider string) bool {
	_, disabled := m.sourceApplications(provider).(registry.UnavailableOAuthApplications)
	return !disabled
}
func (m *roomManager) sourceDiscoveryLocked(provider string, file registry.Snapshot) (registry.Snapshot, error) {
	apps, err := m.sourceApplications(provider).Applications()
	file.OAuthApplications = apps
	return file, err
}
func (m *roomManager) sourceConnectionEnvironmentLocked(op platformConnectOperation) (platforms.SourceConnectionEnvironment, error) {
	file, err := m.platforms.Load()
	if err != nil {
		return platforms.SourceConnectionEnvironment{}, err
	}
	redirect, redirectErr := m.sourceRedirectLocked(op.Input.Provider)
	return platforms.SourceConnectionEnvironment{Snapshot: oauthPlanningSnapshot(file, op.Input.Provider, op.Source.Author.ID), Account: func(c registry.Record) (registry.Account, error) {
		if c.Provider != op.Input.Provider {
			return registry.Account{}, ErrIdentity
		}
		for _, saved := range file.Platforms {
			if saved.ID == c.ID && saved.Version == c.Version {
				a, _, e := m.sourceAccount(file, saved)
				return a, e
			}
		}
		return registry.Account{}, ErrIdentity
	}, Source: m.sourceApplications(op.Input.Provider), Redirect: redirect, RedirectError: redirectErr, Enabled: m.sourceEnabled(op.Input.Provider), Active: m.sourceConnectGrantLocked(op.ID) != nil}, nil
}
func (m *roomManager) startSourceConnectLocked(op platformConnectOperation) (platformConnectOperation, error) {
	app := m.sourceConnectionApplication(op.Input.Provider)
	if app == nil {
		return op, ErrRequest
	}
	if !m.sourceEnabled(op.Input.Provider) {
		return op, hostToolUnavailable("managed_" + op.Input.Provider)
	}
	env, err := m.sourceConnectionEnvironmentLocked(op)
	if err != nil {
		return op, err
	}
	state, err := app.Start(sourceConnectionState(op), env)
	if err != nil {
		return op, toolRuntimeError(managedPlatformError(err))
	}
	op = applySourceConnectionState(op, state)
	return op, m.savePlatformConnectLocked(&op)
}
func (m *roomManager) configureSourceConnectLocked(op platformConnectOperation, origin string) (platformConnectOperation, error) {
	app := m.sourceConnectionApplication(op.Input.Provider)
	if app == nil {
		return op, ErrConflict
	}
	env, err := m.sourceConnectionEnvironmentLocked(op)
	if err != nil {
		return op, err
	}
	state, err := app.ConfigureOrigin(sourceConnectionState(op), origin, env)
	if err != nil {
		return op, managedPlatformError(err)
	}
	if state.ConfiguredOrigin == op.ConfiguredOrigin {
		return op, nil
	}
	op = applySourceConnectionState(op, state)
	return op, m.savePlatformConnectLocked(&op)
}
func (m *roomManager) sourceConnectSetupLocked(op platformConnectOperation) (*sourceConnectionSetup, error) {
	app := m.sourceConnectionApplication(op.Input.Provider)
	if app == nil {
		return nil, ErrRequest
	}
	env, err := m.sourceConnectionEnvironmentLocked(op)
	if err != nil {
		return nil, err
	}
	return app.Setup(sourceConnectionState(op), env)
}
func (m *roomManager) resolveSourceConnectionApplicationLocked(file registry.Snapshot, op platformConnectOperation, applicationID, importID string) (registry.OAuthApplication, string, error) {
	app := m.sourceConnectionApplication(op.Input.Provider)
	if app == nil {
		return registry.OAuthApplication{}, "", ErrRequest
	}
	env, err := m.sourceConnectionEnvironmentLocked(op)
	if err != nil {
		return registry.OAuthApplication{}, "", err
	}
	env.Snapshot = file
	selected, id, err := app.ResolveApplication(sourceConnectionState(op), env, applicationID, importID)
	return selected, id, managedPlatformError(err)
}
func connectApplicationID(op platformConnectOperation) string {
	if op.BoundApplicationID != "" {
		return op.BoundApplicationID
	}
	return op.Input.ApplicationID
}
func (m *roomManager) publicSourceConnectLocked(op platformConnectOperation) (platformConnectOperation, error) {
	if op.ApplicationFingerprint == "" && !connectTerminal(op.Status) {
		var err error
		op.Setup, err = m.sourceConnectSetupLocked(op)
		if err != nil {
			return op, err
		}
	}
	if runtime := m.connectionProviders[op.Input.Provider].Runtime.BrowserAuthorization; runtime != nil {
		m.mu.Unlock()
		view, exists := runtime.Observe("", op.ID)
		m.mu.Lock()
		latest, err := m.readPlatformConnectLocked(op.ID)
		if err != nil {
			return op, err
		}
		if latest.Version != op.Version {
			return m.publicPlatformConnectLocked(latest)
		}
		if exists && view.Error != nil {
			return op, view.Error
		}
	}
	return op, nil
}
func (m *roomManager) cancelSourceConnectLocked(op platformConnectOperation) (platformConnectOperation, error) {
	if s := m.sourceConnectGrantLocked(op.ID); s != nil {
		runtime := m.connectionProviders[op.Input.Provider].Runtime.BrowserAuthorization
		if runtime == nil {
			return op, ErrRequest
		}
		m.mu.Unlock()
		err := runtime.CancelOperation(op.ID)
		m.mu.Lock()
		if err != nil {
			return op, err
		}
	} else {
		if _, err := m.finishConnectCancellationLocked(op); err != nil {
			return op, err
		}
	}
	return m.readPlatformConnectLocked(op.ID)
}

// Only the original human's canonical browser can establish the temporary OAuth
// session. Agent start/status never creates or receives browser authorization data.
func (m *roomManager) authorizeSourceConnectLocked(w http.ResponseWriter, r *http.Request, op platformConnectOperation, req platformConnectInteractionRequest) error {
	if m.sourceConnectionApplication(op.Input.Provider) == nil || connectTerminal(op.Status) || op.CancelRequested {
		return ErrConflict
	}
	if !m.canonicalBrowserAuthorizationLocked(op.Input.Provider, r) {
		return &requestDiagnostic{cause: ErrIdentity, Field: "service_origin", Message: m.sourceConnectionApplication(op.Input.Provider).OriginMessage, Hint: "Open the service at its configured address and refresh before retrying."}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	err := m.checkOnboardingTargetLocked(ctx, platformOnboardingSpec{MemberIdentity: op.MemberIdentity})
	cancel()
	if err != nil {
		if errors.Is(err, ErrIdentity) {
			return &requestDiagnostic{cause: ErrIdentity, Field: "membership_id", Message: m.sourceConnectionApplication(op.Input.Provider).MemberMessage, Hint: "Refresh the conversation and inspect its original member before starting another operation."}
		}
		return err
	}
	if req.ApplicationID != "" && req.ClientImportID != "" {
		return ErrRequest
	}
	reference := req.ApplicationID
	if req.ClientImportID != "" {
		reference = req.ClientImportID
	}
	if op.ApplicationFingerprint != "" && reference != "" && (reference != connectApplicationID(op) || (req.ClientImportID != "") != op.ApplicationImport) {
		return ErrConflict
	}
	runtime := m.connectionProviders[op.Input.Provider].Runtime.BrowserAuthorization
	declaration := m.connectionProviders[op.Input.Provider].BrowserAuthorization
	if runtime == nil || declaration == nil {
		return ErrRequest
	}
	input := platforms.OAuthLoginInput{Owner: op.Source.Author.ID, Name: op.Input.Name, Origin: m.connectOperationOrigin(op)}
	if g := m.sourceConnectGrantLocked(op.ID); g != nil {
		if g.connectErr != nil {
			return g.connectErr
		}
	} else {
		file, err := m.platforms.Load()
		if err != nil {
			return err
		}
		file, err = m.sourceDiscoveryLocked(op.Input.Provider, file)
		if err != nil {
			return err
		}
		app, importID, err := m.resolveSourceConnectionApplicationLocked(file, op, req.ApplicationID, req.ClientImportID)
		if err != nil {
			return err
		}
		redirect, err := m.sourceRedirectLocked(op.Input.Provider)
		if err != nil || app.RedirectURI != redirect || !m.sourceConnectionApplication(op.Input.Provider).ValidApplication(app, redirect) {
			return ErrConflict
		}
		if op.ApplicationFingerprint == "" {
			op.BoundApplicationID, op.ApplicationImport = app.ID, importID != ""
			op.ApplicationFingerprint = m.sourceConnectionApplication(op.Input.Provider).Fingerprint(app, op.ApplicationImport)
			op.Stage, op.Status = "authorization", "waiting"
			if importID == "" {
				op.Application.Status = "reused"
			}
			if err := m.savePlatformConnectLocked(&op); err != nil {
				return err
			}
		}
		input.ClientImportID = importID
		if importID == "" {
			input.ApplicationID = app.ID
		}
	}
	host := m.browserAuthorizationHost(op.Input.Provider, Caller{Kind: "human", ID: op.Source.Author.ID}, true, op.ID, requestInstallationID(r))
	cookies := browserAuthorizationCookies(r, declaration.CookiePrefix)
	m.mu.Unlock()
	result, err := runtime.OpenOperation(r.Context(), host, input, cookies)
	m.mu.Lock()
	if err != nil {
		return browserAuthorizationError(managedPlatformError(err))
	}
	writeBrowserAuthorizationResponse(w, r, result)
	return nil
}

// Fence callback settlement with the original operation and membership. This
// runs before the one existing OAuth commit path, never through onboarding.
func (m *roomManager) checkSourceConnectLocked(s *oauthAuthorizationGrant) error {
	if s.operationID == "" {
		return nil
	}
	op, err := m.readPlatformConnectLocked(s.operationID)
	if err != nil {
		return err
	}
	if op.CancelRequested || connectTerminal(op.Status) || op.PlatformID != s.targetID || connectApplicationID(op) != s.app.ID || m.connectOperationOrigin(op) != s.app.Origin || op.ApplicationFingerprint != m.sourceConnectionApplication(op.Input.Provider).Fingerprint(s.app, op.ApplicationImport) {
		return ErrConflict
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return m.checkOnboardingTargetLocked(ctx, platformOnboardingSpec{MemberIdentity: op.MemberIdentity})
}
func (m *roomManager) checkpointSourceConnectLocked(s *oauthAuthorizationGrant, identity platform.Validation) error {
	if s.operationID == "" {
		return nil
	}
	op, err := m.readPlatformConnectLocked(s.operationID)
	if err != nil {
		return err
	}
	app := m.sourceConnectionApplication(op.Input.Provider)
	if app == nil {
		return ErrRequest
	}
	account, valid := app.Identity(sourceConnectionState(op), identity)
	if !valid {
		return ErrIdentity
	}
	op.Account = account
	if op.ApplicationImport {
		op.Application.Status = "applied"
	}
	op.Authorization.Status = "applied"
	op.Stage, op.Status = "connection", "running"
	return m.savePlatformConnectLocked(&op)
}
func (m *roomManager) finishSourceConnectLocked(s *oauthAuthorizationGrant) {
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
	op.Status, op.ErrorCode = s.outcome.Status, s.outcome.ErrorCode
	if op.CancelRequested {
		op.Status, op.ErrorCode = "cancelled", "cancelled"
	}
	if !op.CancelRequested && (s.outcome.Status == "succeeded" || s.outcome.ErrorCode == "switch_unconfirmed") {
		// Read the exact callback target, application and verified account. A saved
		// connection is an applied effect even when later public projection failed.
		file, e := m.platforms.Load()
		if e == nil {
			for _, c := range file.Platforms {
				if !m.sourceConnectionApplication(op.Input.Provider).RecordMatches(sourceConnectionState(op), file, c) {
					continue
				}
				a, _, ae := m.sourceAccount(file, c)
				if ae == nil && a.Identity == op.Account {
					op.Status, op.Stage, op.ErrorCode = "completed", "complete", ""
					op.Connection = onboardingStep{Status: "connected", Version: c.Version}
				}
			}
		}
		if op.Status != "completed" {
			op.Status, op.ErrorCode = "unknown", "connection_unconfirmed"
			op.Connection = onboardingStep{Status: "unknown", ErrorCode: op.ErrorCode}
		}
	}
	switch op.Status {
	case "completed", "cancelled", "expired", "failed", "unknown":
	default:
		op.Status, op.ErrorCode = "unknown", "connection_unconfirmed"
	}
	if op.Authorization.Status == "pending" && (op.Status == "failed" || op.Status == "expired") {
		op.Authorization = onboardingStep{Status: "failed", ErrorCode: op.ErrorCode}
	}
	op.ResultVersion++
	s.connectErr = m.savePlatformConnectLocked(&op)
	m.wakeConnectNotificationsLocked()
}
