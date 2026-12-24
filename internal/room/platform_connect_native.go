package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Native holds bounded durable evidence only. Temporary PKCE/state/nonce,
// listener and token candidates never enter the operation or Room history.
type nativeConnectEvidence struct {
	Version                 int    `json:"version"`
	Origin                  string `json:"origin"`
	NotificationOperationID string `json:"notification_operation_id,omitempty"`
	NotificationsComplete   bool   `json:"notifications_complete,omitempty"`
	ToolOperationID         string `json:"tool_operation_id"`
	Attempt                 uint64 `json:"attempt,omitempty"`
	ChildOperationID        string `json:"child_operation_id,omitempty"`
}
type nativeConnectView struct {
	ApplicationReady bool   `json:"application_ready"`
	Email            string `json:"email,omitempty"`
	ToolStatus       string `json:"tool_status"`
	Notifications    string `json:"notifications"`
	NextOperationID  string `json:"next_operation_id,omitempty"`
}
type nativeConnectSession struct {
	url    string
	call   *platformCall
	cancel context.CancelFunc
	done   chan struct{}
}

func validNativeConnectInput(in platformConnectInput) bool {
	return tool.ValidName(in.Provider) && in.Intent == "" && validText(in.Name) && len(in.Name) <= 128 && strings.TrimSpace(in.Name) == in.Name && (in.Origin == "" || strings.HasPrefix(in.Origin, "https://")) && (in.ApplicationID == "" || tool.OpaqueID(in.ApplicationID)) && len(in.AccountUsername) <= 254 && !strings.ContainsAny(in.AccountUsername, "\r\n\t ")
}
func validNativeConnect(op platformConnectOperation) bool {
	return op.Schema == 3 && op.Native != nil && (op.Native.ChildOperationID == "" || tool.OpaqueID(op.Native.ChildOperationID) && op.Native.ChildOperationID != op.ID) && (op.Native.Version == 1 || op.Native.Version == 2 && tool.OpaqueID(op.Native.NotificationOperationID)) && op.Native.Origin != "" && op.ConfiguredOrigin == op.Native.Origin && tool.OpaqueID(op.Native.ToolOperationID) && op.Profile == nil && op.Setup == nil && len(op.AuthorizationTargets) == 0 && len(op.AuthorizationImpact) == 0 && op.Permissions == nil && !op.ApplicationImport && (op.BoundApplicationID == "" || tool.OpaqueID(op.BoundApplicationID)) && (op.ApplicationFingerprint == "" || len(op.ApplicationFingerprint) == 64) && op.Interaction.Kind != ""
}
func (m *roomManager) nativeLocalEndpoint() (*url.URL, error) {
	u, e := url.Parse(m.config.endpoint)
	if e != nil || (m.config.hostTools.restricted || m.config.access != nil && m.config.access.config.Deployment.Mode == "multi-user") || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback() {
		return nil, invalidField("deployment", "Desktop authorization requires a personal local TeamX service")
	}
	return u, nil
}

// The OAuth callback stays on the desktop loopback listener. This URL is only
// the browser's return page after that callback, pinned to a trusted UI origin.
func nativeAuthorizationReturnURL(r *http.Request, endpoint *url.URL) (string, error) {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return endpoint.String(), nil
	}
	u, err := url.Parse(origin)
	if err == nil && u.User == nil && u.Path == "" && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Opaque == "" {
		if u.Scheme == endpoint.Scheme && u.Port() == endpoint.Port() && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()) {
			return origin + "/", nil
		}
		if access, ok := r.Context().Value(accessContextKey{}).(*serverAccess); ok && u.Scheme == "https" && origin == access.authority().public {
			if trusted, allowed := access.requestOrigin(r); allowed && trusted == origin {
				return origin + "/", nil
			}
		}
	}
	return "", &requestDiagnostic{cause: ErrIdentity, Field: "origin", Message: "Authorization page origin is not trusted", Hint: "Open the configured TeamX address or its personal local HTTP page"}
}
func nativeAppFingerprint(a registry.OAuthApplication) string {
	b, _ := json.Marshal(a)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func (m *roomManager) nativeApplicationLocked(provider string) (registry.OAuthApplication, error) {
	file, e := m.platforms.Load()
	if e != nil {
		return registry.OAuthApplication{}, e
	}
	for _, a := range file.OAuthApplications {
		if a.Provider == provider {
			return a, nil
		}
	}
	return registry.OAuthApplication{}, nil
}
func (m *roomManager) startNativeConnectLocked(op platformConnectOperation) (platformConnectOperation, error) {
	auth := m.connectionProviders[op.Input.Provider].Authorization
	if auth == nil {
		return op, ErrRequest
	}
	if _, err := m.nativeLocalEndpoint(); err != nil {
		return op, err
	}
	if _, _, err := m.connectionProviders[op.Input.Provider].Normalize(op.Input.Name, auth.Origin); err != nil {
		return op, err
	}
	if op.Input.Origin != "" && op.Input.Origin != auth.Origin {
		return op, ErrRequest
	}
	op.Schema = 3
	op.ConfiguredOrigin = auth.Origin
	op.Interaction.Kind = auth.InteractionKind
	memberOp, err := newOpaqueID()
	if err != nil {
		return op, err
	}
	op.Native = &nativeConnectEvidence{Version: 1, Origin: auth.Origin, ToolOperationID: memberOp}
	if _, ok := m.selectedMemberSource(op.Input.Provider, &platformMemberInput{}); ok {
		notificationOp, e := newOpaqueID()
		if e != nil {
			return op, e
		}
		op.Native.Version = 2
		op.Native.NotificationOperationID = notificationOp
	} else if op.Input.Notifications != nil {
		return op, ErrRequest
	}
	op.Status = "waiting"
	app, err := m.nativeApplicationLocked(op.Input.Provider)
	if err != nil {
		return op, err
	}
	if app.ID != "" {
		op.BoundApplicationID = app.ID
		op.ApplicationFingerprint = nativeAppFingerprint(app)
		op.Application = onboardingStep{Status: "reused", Version: app.Version}
		op.Stage = "authorization"
	}
	if op.Input.ApplicationID != "" && op.Input.ApplicationID != app.ID {
		return op, ErrConflict
	}
	if op.Input.PlatformID != "" {
		file, err := m.platforms.Load()
		if err != nil {
			return op, err
		}
		found := false
		for _, c := range file.Platforms {
			if c.ID == op.Input.PlatformID && c.Version == op.Input.PlatformVersion && c.Provider == op.Input.Provider {
				if c.Name != op.Input.Name {
					return op, ErrConflict
				}
				found = true
				op.PlatformID = c.ID
				op.Account = c.Validation.Account
				if account, _, e := registry.ResolveAccessAccount(file, c); e == nil {
					if op.Input.AccountUsername != "" && !strings.EqualFold(op.Input.AccountUsername, account.Username) {
						return op, ErrIdentity
					}
					op.Authorization = onboardingStep{Status: "reused", Version: c.CredentialVersion}
					op.Connection = onboardingStep{Status: "connected", Version: c.Version}
					op.Stage = "connection"
					op.Status = "running"
					if op.Input.OnlyPlatform {
						op.Status = "completed"
						op.Stage = "complete"
						op.ResultVersion = 1
					}
					if e = m.savePlatformConnectLocked(&op); e != nil {
						return op, e
					}
					if !op.Input.OnlyPlatform {
						m.startNativeMemberConnectLocked(op, c.Platform)
					}
					return m.publicNativeConnectLocked(op)
				}
			}
		}
		if !found {
			return op, ErrConflict
		}
	}
	if err = m.savePlatformConnectLocked(&op); err != nil {
		return op, err
	}
	return m.publicNativeConnectLocked(op)
}
func (m *roomManager) publicNativeConnectLocked(op platformConnectOperation) (platformConnectOperation, error) {
	app, err := m.nativeApplicationLocked(op.Input.Provider)
	if err != nil {
		return op, err
	}
	view := &nativeConnectView{NextOperationID: op.Native.ChildOperationID, ApplicationReady: app.ID != "", ToolStatus: "pending", Notifications: "unavailable"}
	if op.Connection.Status == "connected" {
		view.ToolStatus = "pending"
		if op.Status == "completed" {
			view.ToolStatus = "enabled"
		}
	}
	file, err := m.platforms.Load()
	if err != nil {
		return op, err
	}
	for _, c := range file.Platforms {
		if c.ID == op.PlatformID {
			view.Email = c.Validation.Username
			if _, _, e := registry.ResolveAccessAccount(file, c); e != nil {
				view.ToolStatus = "unavailable"
			}
		}
	}
	if op.Account.Valid() && view.ToolStatus != "unavailable" {
		view.ToolStatus = "disabled"
		bindings, e := m.readToolBindingsLocked(op.RoomIdentity)
		if e != nil {
			return op, e
		}
		for _, b := range bindings.Bindings {
			if b.PlatformID == op.PlatformID && b.AgentID == op.AgentID && b.MembershipID == op.MembershipID {
				view.ToolStatus = "enabled"
			}
		}
	}
	if id, ok := m.selectedMemberSource(op.Input.Provider, &platformMemberInput{}); ok {
		view.Notifications = "disabled"
		state, e := m.notifications.CurrentLocked(op.RoomIdentity, id, op.PlatformID, platformMemberTarget(op.MemberIdentity))
		if e != nil {
			return op, e
		}
		if state != nil && state.Metadata().Enabled {
			view.Notifications = "enabled"
		}
	}
	op.NativeView = view

	return op, nil
}
func (m *roomManager) configureNativeConnectLocked(op platformConnectOperation, raw json.RawMessage) (platformConnectOperation, error) {
	auth := m.connectionProviders[op.Input.Provider].Authorization
	if auth == nil || op.Native == nil || connectTerminal(op.Status) || op.CancelRequested || m.nativeConnects[op.ID] != nil {
		return op, ErrConflict
	}
	if _, err := m.nativeLocalEndpoint(); err != nil {
		return op, err
	}
	app, err := auth.ParseApplication(raw)
	if err != nil {
		return op, err
	}
	if app.Provider != op.Input.Provider || app.Origin != auth.Origin {
		return op, ErrInvalid
	}
	app, err = m.platforms.ConfigureOAuthApplication(app)
	if err != nil {
		return op, err
	}
	op.BoundApplicationID = app.ID
	op.ApplicationFingerprint = nativeAppFingerprint(app)
	op.Application = onboardingStep{Status: "applied", Version: app.Version}
	op.Stage = "authorization"
	err = m.savePlatformConnectLocked(&op)
	return op, err
}
func (m *roomManager) authorizeNativeConnectLocked(op platformConnectOperation, r *http.Request) (platformConnectOperation, error) {
	auth := m.connectionProviders[op.Input.Provider].Authorization
	if auth == nil || op.Native == nil || op.Status == "cancelling" || op.Status == "unknown" {
		return op, ErrConflict
	}
	if connectTerminal(op.Status) {
		if op.Native.ChildOperationID == "" {
			operations, e := m.platformConnectOperationsLocked()
			if e != nil {
				return op, e
			}
			for _, child := range operations {
				if child.ParentOperationID == op.ID {
					op.Native.ChildOperationID = child.ID
					if e = m.savePlatformConnectLocked(&op); e != nil {
						return op, e
					}
					break
				}
			}
		}
		if op.Native.ChildOperationID != "" {
			child, e := m.readPlatformConnectLocked(op.Native.ChildOperationID)
			if e != nil {
				return op, e
			}
			if child.ParentOperationID != op.ID || child.MemberIdentity != op.MemberIdentity || child.Caller != op.Caller {
				return op, ErrIdentity
			}
			if e = m.ensureNativeChildNotificationLocked(op, child); e != nil {
				return op, e
			}
			if connectTerminal(child.Status) {
				return m.publicNativeConnectLocked(child)
			}
			return m.authorizeNativeConnectLocked(child, r)
		}
		id, e := newOpaqueID()
		if e != nil {
			return op, e
		}
		child := op
		native := *op.Native
		child.Native = &native
		child.ID = id
		child.ParentOperationID = op.ID
		child.Version = 0
		child.ResultVersion = 0
		child.Status = "waiting"
		child.ErrorCode = ""
		child.CancelRequested = false
		child.Interaction = platformConnectInteraction{ID: id, Kind: auth.InteractionKind}
		child.CreatedAt = time.Now().UTC()
		child.UpdatedAt = child.CreatedAt
		child.Native.ChildOperationID = ""
		child.Native.Attempt = 0
		if e = m.savePlatformConnectLocked(&child); e != nil {
			return op, e
		}
		if e = m.ensureNativeChildNotificationLocked(op, child); e != nil {
			return op, e
		}
		op.Native.ChildOperationID = id
		if e = m.savePlatformConnectLocked(&op); e != nil {
			return op, e
		}
		return m.authorizeNativeConnectLocked(child, r)
	}
	endpoint, err := m.nativeLocalEndpoint()
	if err != nil {
		return op, err
	}
	returnURL, err := nativeAuthorizationReturnURL(r, endpoint)
	if err != nil {
		return op, err
	}
	if s := m.nativeConnects[op.ID]; s != nil {
		return m.publicNativeConnectLocked(op)
	}
	app, err := m.nativeApplicationLocked(op.Input.Provider)
	if err != nil {
		return op, err
	}
	if app.ID == "" {
		message := auth.ApplicationRequiredMessage
		if message == "" {
			message = "Configure the authorization application first"
		}
		return op, invalidField("application", message)
	}
	if op.BoundApplicationID != "" && (op.BoundApplicationID != app.ID || op.ApplicationFingerprint != nativeAppFingerprint(app)) {
		return op, ErrConflict
	}
	version := op.Input.PlatformVersion
	if op.Account.Valid() {
		f, e := m.platforms.Load()
		if e != nil {
			return op, e
		}
		found := false
		for _, c := range f.Platforms {
			if c.ID == op.PlatformID && c.Validation.Account == op.Account {
				version = c.Version
				found = true
			}
		}
		if !found {
			return op, ErrConflict
		}
	}
	spaceID := ""
	if m.config.access != nil {
		spaceID = m.config.access.space.SpaceID
	}
	ticket, err := m.platforms.BeginAuthorization(app.ID, op.PlatformID, version, op.Input.Name, op.ID, op.Source.Author.ID, spaceID)
	if err != nil {
		return op, err
	}
	for id, live := range m.nativeConnects {
		if id != op.ID && live.call.tool == "platform-authorization" {
			existing, e := m.readPlatformConnectLocked(id)
			if e != nil {
				return op, e
			}
			if existing.Input.Provider == op.Input.Provider {
				return op, ErrBusy
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	call := &platformCall{owner: op.RoomIdentity, platformID: op.PlatformID, operationID: op.ID, agentID: op.AgentID, membershipID: op.MembershipID, tool: "platform-authorization"}
	call.Call = m.platformCalls.Register(call, cancel)
	live := &nativeConnectSession{call: call, cancel: cancel, done: make(chan struct{})}
	if m.nativeConnects == nil {
		m.nativeConnects = map[string]*nativeConnectSession{}
	}
	m.nativeConnects[op.ID] = live
	op.Stage = "authorization"
	op.Status = "waiting"
	op.CancelRequested = false
	op.ResultVersion = 0
	op.ErrorCode = ""
	op.Native.Attempt++
	op.BoundApplicationID = app.ID
	op.ApplicationFingerprint = nativeAppFingerprint(app)
	op.Application = onboardingStep{Status: "reused", Version: app.Version}
	err = m.savePlatformConnectLocked(&op)
	if err != nil {
		cancel()
		delete(m.nativeConnects, op.ID)
		m.finishPlatformCallLocked(call)
		close(live.done)
		return op, err
	}
	transport := m.platformHTTP
	m.mu.Unlock()
	session, beginErr := auth.Begin(ctx, app, transport, returnURL)
	m.mu.Lock()
	if beginErr != nil {
		current, e := m.readPlatformConnectLocked(op.ID)
		if e == nil {
			if current.CancelRequested {
				_, _ = m.finishConnectCancellationLocked(current)
			} else {
				current.Status = "failed"
				current.ErrorCode = "authorization_unavailable"
				current.ResultVersion = 1
				_ = m.savePlatformConnectLocked(&current)
			}
		}
		cancel()
		delete(m.nativeConnects, op.ID)
		m.finishPlatformCallLocked(call)
		close(live.done)
		return op, beginErr
	}
	live.url = session.URL
	go func() {
		identity, tokens, queryErr := session.Wait()
		m.mu.Lock()
		current, e := m.readPlatformConnectLocked(op.ID)
		if e == nil && queryErr == nil {
			queryErr = ctx.Err()
		}
		if e == nil && queryErr == nil {
			svc, _ := m.runtimeServiceLocked(op.RoomIdentity)
			if svc == nil {
				queryErr = ErrIdentity
			} else {
				_, queryErr = m.toolRosterLocked(ctx, op.RoomIdentity)
				if queryErr == nil {
					snapshot, err := svc.store.LoadRoom()
					if err != nil || !memberEligible(snapshot.Members, op.AgentID, op.MembershipID, canConnectPlatform) {
						queryErr = ErrIdentity
					}
				}
			}
		}
		if e == nil && queryErr == nil && op.Input.AccountUsername != "" && !strings.EqualFold(op.Input.AccountUsername, identity.Username) {
			queryErr = ErrIdentity
		}
		if e == nil && queryErr == nil && op.Account.Valid() && op.Account != identity.Account {
			queryErr = ErrIdentity
		}
		if e == nil && queryErr == nil && op.Account.Valid() {
			pending := m.cancelPlatformCallsLocked(func(c *platformCall) bool { return c.platformID == op.PlatformID && c != call })
			m.mu.Unlock()
			queryErr = platforms.WaitCalls(ctx, pending)
			m.mu.Lock()
			if queryErr == nil {
				current, e = m.readPlatformConnectLocked(op.ID)
				if e == nil {
					queryErr = ctx.Err()
				}
			}
		}
		var saved platform.Platform
		if e == nil && queryErr == nil && !current.CancelRequested {
			queryErr = m.withOAuthGrantOwnerLocked(op.Source.Author.ID, func() error {
				var e error
				saved, e = m.platforms.CompleteAuthorization(ticket, identity, tokens)
				return e
			})
		}
		if (queryErr != nil || e != nil || current.CancelRequested) && tokens.AccessToken.Reveal() != "" {
			_, _ = m.platforms.KeepOAuthCandidate(app, tokens)
		}
		if e == nil {
			if current.CancelRequested {
				_, e = m.finishConnectCancellationLocked(current)
			} else if queryErr != nil {
				current.Status = "failed"
				current.ErrorCode = "authorization_failed"
				if auth.Diagnostic != nil {
					current.ErrorCode = auth.Diagnostic(queryErr)
				}
				if queryErr == ErrIdentity {
					current.ErrorCode = "identity_mismatch"
				}
				current.ResultVersion = 1
				e = m.savePlatformConnectLocked(&current)
			} else {
				current.Account = identity.Account
				current.Authorization = onboardingStep{Status: "applied", Version: saved.CredentialVersion}
				current.Connection = onboardingStep{Status: "connected", Version: saved.Version}
				current.Stage = "connection"
				e = m.savePlatformConnectLocked(&current)
				if e == nil && !op.Account.Valid() && !op.Input.OnlyPlatform {
					m.mu.Unlock()
					memberCode := m.configureNativeMemberFeatures(ctx, current, saved)

					m.mu.Lock()
					current, e = m.readPlatformConnectLocked(op.ID)
					if e == nil && !current.CancelRequested {
						current.ResultVersion = 1
						current.Status = "completed"
						current.Stage = "complete"
						if memberCode != "" {
							current.Status = "failed"
							current.ErrorCode = memberCode
						}
						e = m.savePlatformConnectLocked(&current)
					} else if e == nil {
						_, e = m.finishConnectCancellationLocked(current)
					}
				}
				if e == nil && op.Account.Valid() && !current.CancelRequested {
					if recoveryErr := m.resumeNotificationSubscriptionsLocked(saved.ID, op.Input.Provider, true); recoveryErr != nil {
						current.Status = "failed"
						current.ErrorCode = "member_notifications_incomplete"
						current.ResultVersion = 1
						e = m.savePlatformConnectLocked(&current)
					}
				}
				if e == nil && (op.Account.Valid() || op.Input.OnlyPlatform) && !current.CancelRequested && current.ErrorCode != "member_notifications_incomplete" {
					current.Status = "completed"
					current.Stage = "complete"
					current.ResultVersion = 1
					e = m.savePlatformConnectLocked(&current)
				}
			}
		}
		_ = e // A failed/unknown writer remains frozen; never replay an OAuth exchange.
		cancel()
		delete(m.nativeConnects, op.ID)
		m.finishPlatformCallLocked(call)
		close(live.done)
		m.wakeConnectNotificationsLocked()
		m.mu.Unlock()
	}()
	current, readErr := m.readPlatformConnectLocked(op.ID)
	if readErr != nil {
		return op, readErr
	}
	return m.publicNativeConnectLocked(current)
}

// A retry continues the original human request and its Agent notification
// policy. Copy only policy, never an earlier result, receipt or acknowledgment.
// A persisted child policy wins, including an explicit opt-out. Recover the
// write gap after saving a child without starting another OAuth attempt.
func (m *roomManager) ensureNativeChildNotificationLocked(parent, child platformConnectOperation) error {
	if _, err := os.Lstat(m.connectNotificationPath(child.ID)); err == nil {
		_, err = m.readConnectNotificationLocked(child)
		return err
	} else if !os.IsNotExist(err) {
		return err
	}
	n, err := m.readConnectNotificationLocked(parent)
	if err != nil {
		return err
	}
	return m.setConnectNotificationLocked(child, n.Mode)
}

func (m *roomManager) cancelNativeConnectLocked(ctx context.Context, op platformConnectOperation) (platformConnectOperation, error) {
	if live := m.nativeConnects[op.ID]; live != nil {
		live.cancel()
		m.mu.Unlock()
		select {
		case <-live.done:
		case <-ctx.Done():
		}
		m.mu.Lock()
		return m.readPlatformConnectLocked(op.ID)
	}
	return m.finishConnectCancellationLocked(op)
}

func (m *roomManager) stopNativeConnectLocked(ctx context.Context, op platformConnectOperation) (platformConnectOperation, error) {
	if op.Native == nil || !connectTerminal(op.Status) {
		return op, ErrConflict
	}
	f, e := m.platforms.Load()
	if e != nil {
		return op, e
	}
	id := ""
	for _, c := range f.Platforms {
		if c.ID == op.PlatformID && c.Validation.Account == op.Account {
			id = c.CredentialID
		}
	}
	if id == "" {
		return op, ErrConflict
	}
	if e = m.platforms.StopAuthorization(id); e != nil {
		return op, e
	}
	pending := m.cancelPlatformCallsLocked(func(c *platformCall) bool { return c.platformID == op.PlatformID })
	m.mu.Unlock()
	e = platforms.WaitCalls(ctx, pending)
	m.mu.Lock()
	return op, e
}

// An explicitly observed existing account reuses the connection; it does not
// start OAuth again. Member enablement remains a separate original-writer step.
func (m *roomManager) startNativeMemberConnectLocked(op platformConnectOperation, saved platform.Platform) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	call := &platformCall{owner: op.RoomIdentity, platformID: op.PlatformID, operationID: op.ID, agentID: op.AgentID, membershipID: op.MembershipID, tool: "platform-connection"}
	call.Call = m.platformCalls.Register(call, cancel)
	live := &nativeConnectSession{call: call, cancel: cancel, done: make(chan struct{})}
	if m.nativeConnects == nil {
		m.nativeConnects = map[string]*nativeConnectSession{}
	}
	m.nativeConnects[op.ID] = live
	go func() {
		memberCode := m.configureNativeMemberFeatures(ctx, op, saved)
		m.mu.Lock()
		defer m.mu.Unlock()
		current, e := m.readPlatformConnectLocked(op.ID)
		if e == nil {
			if current.CancelRequested {
				_, _ = m.finishConnectCancellationLocked(current)
			} else {
				current.Status = "completed"
				current.Stage = "complete"
				current.ResultVersion = 1
				if memberCode != "" {
					current.Status = "failed"
					current.ErrorCode = memberCode
				}
				_ = m.savePlatformConnectLocked(&current)
			}
		}
		cancel()
		delete(m.nativeConnects, op.ID)
		m.finishPlatformCallLocked(call)
		close(live.done)
		m.wakeConnectNotificationsLocked()
	}()
}

// Each feature uses the normal exact-member operation writer and an independent
// receipt. Existing configured switches retain the user's last saved intent.
func (m *roomManager) configureNativeMemberFeatures(ctx context.Context, op platformConnectOperation, saved platform.Platform) string {
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(op.RoomIdentity)
	if svc == nil {
		m.mu.Unlock()
		return "member_tool_incomplete"
	}
	req := platformMemberRequest{ServiceInfo: svc.info, Caller: op.Caller, SourceSeq: op.Source.Seq, OperationID: op.Native.ToolOperationID, Input: &platformMemberInput{PlatformID: saved.ID, PlatformVersion: saved.Version, Enabled: new(true)}}
	view, e := m.platformMemberViewLocked(ctx, req)
	m.mu.Unlock()
	if e != nil {
		return "member_tool_incomplete"
	}
	if view.BindingRevision == 0 || op.Native.Version == 1 {
		req.Input.ExpectedBindingRevision = &view.BindingRevision
		result, e := m.configurePlatformMember(ctx, "tool", req)
		if e != nil || result.Status != "completed" {
			return "member_tool_incomplete"
		}
	}
	if op.Native.Version < 2 || op.Input.Notifications != nil && !*op.Input.Notifications {
		return ""
	}
	m.mu.Lock()
	current, e := m.readPlatformConnectLocked(op.ID)
	if e == nil && current.CancelRequested {
		e = ErrConflict
	}
	view, readErr := m.platformMemberViewLocked(ctx, req)
	m.mu.Unlock()
	if e != nil || readErr != nil {
		return "member_notifications_incomplete"
	}
	if view.SubscriptionID != "" {
		return ""
	}
	req.OperationID = op.Native.NotificationOperationID
	req.Input = &platformMemberInput{PlatformID: saved.ID, PlatformVersion: saved.Version, NotificationVersion: view.NotificationVersion, Enabled: new(true)}
	result, e := m.configurePlatformMember(ctx, "notifications", req)
	if e != nil || result.Status != "completed" {
		return "member_notifications_incomplete"
	}
	m.mu.Lock()
	current, e = m.readPlatformConnectLocked(op.ID)
	if e == nil {
		current.Native.NotificationsComplete = true
		e = m.savePlatformConnectLocked(&current)
	}
	m.mu.Unlock()
	if e != nil {
		return "member_notifications_incomplete"
	}
	return ""
}
