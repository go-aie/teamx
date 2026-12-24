package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/platform"

	"github.com/go-aie/teamx/internal/app/platformtools"
)

// Native bounded reads retain the exact entry/account and the existing Call
// owner. The selected adapter strictly decodes its own request payload.
func (m *roomManager) readToolMessages(ctx context.Context, req toolsRequest, q platformtools.MessageReadRequest) (json.RawMessage, error) {
	if !q.Valid() {
		return nil, ErrRequest
	}
	ctx, err := m.withToolEntry(ctx, req)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	a, call, callCtx, err := m.preparePlatformCallLocked(ctx, req, false)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	defer m.finishPlatformCall(call)
	reads := m.connectionProviders[a.definition.Provider].Runtime.Reads
	q.Access = referenceAccessBase(MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, a.account)
	if req.memberRead != nil {
		if a.account.CLIProfile != nil || reads.AccountMessages == nil || reads.Messages != nil {
			return nil, ErrIdentity
		}
		q.Access.ToolBindingRevision = req.memberRead.revision
	}
	var result json.RawMessage
	var readErr error
	switch {
	case reads.AccountMessages != nil && reads.Messages == nil && a.account.CLIProfile == nil:
		result, readErr = m.readAdmittedAccount(callCtx, req.RoomIdentity, a.account, func(use context.Context, credential platform.AccessCredential) (json.RawMessage, error) {
			return reads.AccountMessages(use, a.account, credential, m.platformHTTP, q)
		})
	case reads.Messages != nil && reads.AccountMessages == nil && a.account.CLIProfile != nil:
		result, readErr = reads.Messages(callCtx, *a.account.CLIProfile, a.account.Identity, q)
	default:
		return nil, invalidField("tool", "selected platform message reader is unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkToolReadLocked(callCtx, req, a.account, a.definition.Name, a.definition.Provider); err != nil {
		return nil, err
	}
	if readErr != nil {
		if auth := m.connectionProviders[a.definition.Provider].Authorization; auth != nil && auth.Diagnostic != nil {
			code := auth.Diagnostic(readErr)
			if code == "reauthorization_required" || code == "identity_mismatch" || code == "scope_required" {
				if err := m.platforms.RequireAuthorization(a.account.Authorization); err != nil {
					return nil, err
				}
			}
		}
		if err := m.recordToolReadFailureLocked(a.account, readErr); err != nil {
			return nil, err
		}
		return nil, readErr
	}
	if len(result) > 4<<20 || !json.Valid(result) {
		return nil, ErrInvalid
	}
	return result, nil
}
