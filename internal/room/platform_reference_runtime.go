package room

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func referenceAccessBase(id MemberIdentity, a registry.Account) platform.AccessContext {
	return platform.AccessContext{RoomIdentity: id.RoomIdentity, AgentID: id.AgentID, MembershipID: id.MembershipID, Account: a.Identity, PlatformID: a.PlatformID, Generation: a.Generation, PlatformVersion: a.PlatformVersion, CredentialVersion: a.CredentialVersion}
}

func (m *roomManager) referenceAccess(provider string, id MemberIdentity, a registry.Account, receiver platform.AccountIdentity) (platform.AccessContext, error) {
	app, ok := m.platformCatalog.ReferenceApplication(provider)
	if !ok {
		return platform.AccessContext{}, platform.ErrReference
	}
	return app.Access(referenceAccessBase(id, a), a, receiver), nil
}

func (m *roomManager) checkReferenceAccessLocked(ctx context.Context, req toolsRequest, access platform.AccessContext) error {
	if req.platformID != "" && req.platformID != access.PlatformID {
		return ErrIdentity
	}
	req.platformID = access.PlatformID
	var err error
	req, err = constrainToolRequest(ctx, req)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = m.checkToolMemberLocked(ctx, req); err != nil {
		return err
	}
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return err
	}
	b, d, err := m.resolveToolBindingLocked(f, req)
	if err != nil || d.Provider != access.Account.Provider {
		return ErrConflict
	}
	a, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, b.PlatformID, d.Provider)
	if err != nil {
		return err
	}
	current, err := m.referenceAccess(d.Provider, MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, a, access.Receiver)
	// Authorization revision is checked by the existing action owner separately.
	current.ActionAuthorizationVersion = access.ActionAuthorizationVersion
	if err != nil || current != access {
		return ErrConflict
	}
	return nil
}

func (m *roomManager) prepareReferenceAction(ctx context.Context, id MemberIdentity, old platform.AccessContext, provider string, standalone bool) (referenceActionSession, error) {
	app, ok := m.platformCatalog.ReferenceApplication(provider)
	if !ok {
		return referenceActionSession{}, platform.ErrReference
	}
	return m.prepareReferenceActionWithBinding(ctx, id, old, provider, standalone, app.Bind)
}

func (m *roomManager) prepareReferenceActionWithBinding(ctx context.Context, id MemberIdentity, old platform.AccessContext, provider string, standalone bool, bind func(platforms.ReferenceHost) (platformtools.ActionSession, error)) (referenceActionSession, error) {
	app, ok := m.platformCatalog.ReferenceApplication(provider)
	if !ok {
		return referenceActionSession{}, platform.ErrReference
	}

	input := ""
	if call, ok := ctx.Value(roomActionContextKey{}).(roomActionContext); ok {
		input = call.Input
	}
	images := false
	var err error
	decodeInput := func(raw json.RawMessage, v any) error {
		return prefixDiagnostic(decodeRequestJSON(string(raw), v), "input.")
	}
	if app.PrepareInput != nil {
		images, err = app.PrepareInput(input, decodeInput)
		if err != nil {
			return referenceActionSession{}, toolRuntimeError(err)
		}
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(id.RoomIdentity)
	if svc == nil {
		m.mu.Unlock()
		return referenceActionSession{}, ErrIdentity
	}
	req := toolsRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(id), Tool: m.platformToolType(provider), platformID: old.PlatformID}
	admission, call, callCtx, err := m.preparePlatformCallLocked(ctx, req, false)
	m.mu.Unlock()
	if err != nil {
		return referenceActionSession{}, err
	}
	cancel := func() {}
	if images {
		callCtx, cancel = context.WithTimeout(callCtx, app.Timeout)
	}
	var closeOnce sync.Once
	closeCall := func() { closeOnce.Do(func() { cancel(); m.finishPlatformCall(call) }) }
	a := admission.account
	if old.Account.Valid() && (old.Account != a.Identity || old.PlatformID != a.PlatformID || old.Generation != a.Generation) {
		closeCall()
		return referenceActionSession{}, ErrIdentity
	}
	receiver := old.Receiver
	if standalone {
		receiver = a.Identity
	}
	access := app.Access(referenceAccessBase(id, a), a, receiver)
	m.mu.Lock()
	bindings, err := m.readToolBindingsLocked(id.RoomIdentity)
	if err == nil {
		for _, b := range bindings.Bindings {
			if b.Tool == m.platformToolType(provider) && b.AgentID == id.AgentID && b.MembershipID == id.MembershipID && b.PlatformID == access.PlatformID && b.PlatformGeneration == access.Generation && b.ActionAuthorization != nil {
				access.ActionAuthorizationVersion = b.ActionAuthorization.Revision
			}
		}
	}
	m.mu.Unlock()
	if err != nil {
		closeCall()
		return referenceActionSession{}, err
	}
	commitCheck := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return m.checkReferenceAccessLocked(callCtx, req, access)
	}
	check := func(ctx context.Context) error {
		if scope, ok := callCtx.Value(memberSendKey{}).(*memberSendScope); ok {
			if access.ActionAuthorizationVersion != scope.grant.action || scope.check(ctx) != nil {
				return ErrIdentity
			}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		return commitCheck(ctx)
	}
	host := platforms.ReferenceHost{Context: callCtx, Runtime: m.connectionProviders[provider].Runtime, Access: access, Account: a, Input: input, Standalone: standalone, Transport: m.platformHTTP, Check: check, CommitCheck: commitCheck, Close: closeCall, Request: ErrRequest, Conflict: ErrConflict, Identity: ErrIdentity,
		Read: m.sourceAccountRead(id.RoomIdentity, a),
		Acquire: func(ctx context.Context, d time.Duration) (context.Context, platform.AccessCredential, func() error, error) {
			if m.connectionProviders[provider].Authorization != nil {
				return m.acquireAccountAccess(ctx, id.RoomIdentity, a, d)
			}
			return m.acquireSourceAccess(ctx, id.RoomIdentity, a, d)
		},
		Images: func(ctx context.Context, refs []platformtools.ImageRef, guard func(context.Context) error) (platformtools.ImageLease, error) {
			return svc.prepareRoomActionImageLease(ctx, refs, guard)
		},
		ValidateInput: decodeInput,
		CheckSelf: func(ctx context.Context, target platform.TargetIdentity) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.checkActionAuthorizationLocked(req, access, platform.ActionSpec{Operation: platform.OperationMessageSendSelf, TargetKind: "object", BindingEvidence: "self_delivery"}, target)
		},
	}
	session, err := bind(host)
	if err != nil {
		closeCall()
	} else if scope, ok := ctx.Value(memberSendKey{}).(*memberSendScope); ok && scope.source != nil {
		// Resolve and execute each open a freshly pinned session. Re-read the
		// selected revision before either operation, never on receipt replay.
		if session.CheckGroupSource == nil || check(ctx) != nil || session.CheckGroupSource(ctx, scope.target, *scope.source) != nil || check(ctx) != nil {
			session.Close()
			return referenceActionSession{}, errGroupSourceChanged
		}
	}
	return session, toolRuntimeError(err)
}

func (m *roomManager) resolveReferenceActionTarget(ctx context.Context, id MemberIdentity, l platform.TargetLocator, provider string) (platform.TargetResolution, referenceActionSession, error) {
	app, ok := m.platformCatalog.ReferenceApplication(provider)
	if !ok {
		return platform.TargetResolution{}, referenceActionSession{}, platform.ErrReference
	}
	if app.ValidateLocator != nil {
		if err := app.ValidateLocator(l); err != nil {
			return platform.TargetResolution{}, referenceActionSession{}, toolRuntimeError(err)
		}
	}
	old := platform.AccessContext{}
	if !app.LocalFollowup || l.Source == nil {
		if _, ok := ctx.Value(toolEntryContextKey{}).(toolEntryContext); !ok {
			return platform.TargetResolution{}, referenceActionSession{}, invalidField("tool", "select an exact entry from teamx tools list")
		}
	}
	if app.LocalFollowup && l.Source != nil {
		m.mu.Lock()
		var err error
		old.PlatformID, err = m.sourcePlatformLocked(id.RoomIdentity, *l.Source)
		m.mu.Unlock()
		if err != nil {
			return platform.TargetResolution{}, referenceActionSession{}, err
		}
		if l.Source.Reference.RecipientID.Valid() {
			old.Receiver = platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: provider, Instance: l.Source.Instance, Tenant: l.Source.Reference.AccountTenant}, ID: l.Source.Reference.RecipientID}
		}
	}
	session, err := m.prepareReferenceAction(ctx, id, old, provider, !app.LocalFollowup)
	if err != nil {
		return platform.TargetResolution{}, session, err
	}
	r, err := session.Capabilities.Resolve(ctx, l, session.Access)
	return r, session, err
}

func (m *roomManager) resolveReferenceFollowup(ctx context.Context, id MemberIdentity, source platform.SourceRef) (platform.TargetResolution, platform.AccessContext, error) {
	app, ok := m.platformCatalog.ReferenceApplication(source.Provider)
	if !ok {
		return platform.TargetResolution{}, platform.AccessContext{}, platform.ErrReference
	}
	if app.LocalFollowup {
		r, e := app.Followup(ctx, source, platform.AccessContext{}, nil)
		return r, platform.AccessContext{}, e
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(id.RoomIdentity)
	if svc == nil {
		m.mu.Unlock()
		return platform.TargetResolution{}, platform.AccessContext{}, ErrIdentity
	}
	req := toolsRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(id), Tool: m.platformToolType(source.Provider)}
	var err error
	req.platformID, err = m.sourcePlatformLocked(id.RoomIdentity, source)
	if err != nil {
		m.mu.Unlock()
		return platform.TargetResolution{}, platform.AccessContext{}, err
	}
	admission, call, callCtx, err := m.preparePlatformCallLocked(ctx, req, false)
	m.mu.Unlock()
	if err != nil {
		return platform.TargetResolution{}, platform.AccessContext{}, err
	}
	if scope, _ := ctx.Value(referenceResolutionScopeKey{}).(*referenceResolutionScope); scope != nil {
		scope.ctx, scope.finish = callCtx, func() { m.finishPlatformCall(call) }
	} else {
		defer m.finishPlatformCall(call)
	}
	receiver := platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: source.Provider, Instance: source.Instance, Tenant: source.Reference.AccountTenant}, ID: source.Reference.RecipientID}
	access := app.Access(referenceAccessBase(id, admission.account), admission.account, receiver)
	check := func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.checkReferenceAccessLocked(callCtx, req, access)
	}
	read := m.sourceAccountRead(id.RoomIdentity, admission.account)
	guarded := func(ctx context.Context, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
		if e := check(); e != nil {
			return platforms.SelectionHTTPResponse{}, e
		}
		r, e := read(ctx, path, q, h, limit)
		if e := check(); e != nil {
			return platforms.SelectionHTTPResponse{}, e
		}
		return r, e
	}
	r, err := app.Followup(callCtx, source, access, guarded)
	if e := check(); e != nil {
		return platform.TargetResolution{}, access, e
	}
	return r, access, err
}
