package room

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
)

func (m *roomManager) readToolTarget(ctx context.Context, req toolsRequest, targetRequest platformtools.ReadRequest) (json.RawMessage, error) {
	ctx, err := m.withToolEntry(ctx, req)
	if err != nil {
		return nil, err
	}
	return m.readSavedToolTarget(ctx, req, targetRequest)
}

// The legacy provider endpoint also uses this owner after its own exact-entry
// validation. Private type admission still requires immutable source evidence.
func (m *roomManager) readSavedToolTarget(ctx context.Context, req toolsRequest, targetRequest platformtools.ReadRequest) (json.RawMessage, error) {

	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	if svc == nil {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	if err := m.checkToolMemberLocked(ctx, req); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	id := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	// Recover the original platform even when captured notification evidence has
	// no live access stamp. Explicit entry constraints are checked on admission.
	svc.store.mu.Lock()
	err := svc.store.visitFollowupEventsLocked(id, func(e followupEvent) error {
		if e.TargetRef != targetRequest.TargetRef && e.ObjectRef != targetRequest.TargetRef {
			return nil
		}
		p := e.Access.PlatformID
		if p == "" {
			var err error
			p, err = m.sourcePlatformLocked(req.RoomIdentity, e.Source)
			if err != nil {
				return err
			}
		}
		if req.platformID != "" && req.platformID != p {
			return ErrIdentity
		}
		req.platformID = p
		return nil
	})
	svc.store.mu.Unlock()
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	if req.platformID == "" {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	a, call, callCtx, err := m.preparePlatformCallLocked(ctx, req, false)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	defer m.finishPlatformCall(call)
	svc.store.mu.Lock()
	target, err := svc.store.loadTargetLocked(id, targetRequest.ObjectRef, targetRequest.TargetRef)
	svc.store.mu.Unlock()
	if err != nil {
		return nil, err
	}
	reads := m.connectionProviders[a.definition.Provider].Runtime.Reads
	if reads.Target == nil && reads.AccountTarget == nil {
		return nil, invalidField("tool", "selected platform saved-target reader is unavailable")
	}
	access := platform.AccessContext{RoomIdentity: id.RoomIdentity, AgentID: id.AgentID, MembershipID: id.MembershipID,
		Account: a.account.Identity, PlatformID: a.account.PlatformID, Generation: a.account.Generation,
		PlatformVersion: a.account.PlatformVersion, CredentialVersion: a.account.CredentialVersion}
	q := platform.ReadTargetRequest{Target: target.Target, Scope: targetRequest.Scope, Limits: platform.ReadLimits{Items: 25, Bytes: 64 << 10, BodyBytes: 8 << 10}}
	if targetRequest.Cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(targetRequest.Cursor)
		if e != nil || len(b) > 16384 {
			return nil, ErrRequest
		}
		var c platform.ReadCursor
		if strictToolJSON(b, &c) != nil {
			return nil, ErrRequest
		}
		q.Cursor = &c
	}
	var page json.RawMessage
	if reads.AccountTarget != nil && reads.Target == nil && a.account.CLIProfile == nil {
		page, err = m.readAdmittedAccount(callCtx, req.RoomIdentity, a.account, func(use context.Context, credential platform.AccessCredential) (json.RawMessage, error) {
			return reads.AccountTarget(use, a.account, credential, m.platformHTTP, q, access)
		})
	} else if reads.Target != nil && reads.AccountTarget == nil && a.account.CLIProfile != nil {
		page, err = reads.Target(callCtx, *a.account.CLIProfile, q, access)
	} else {
		return nil, ErrConflict
	}
	m.mu.Lock()
	check := m.checkToolReadLocked(callCtx, req, a.account, a.definition.Name, a.definition.Provider)
	m.mu.Unlock()
	if check != nil {
		return nil, check
	}
	if err != nil {
		return nil, err
	}
	if len(page) > 1<<20 || !json.Valid(page) {
		return nil, ErrInvalid
	}
	return page, nil
}
