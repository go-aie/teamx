package room

import (
	"context"
	"encoding/json"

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
	read := m.connectionProviders[a.definition.Provider].Runtime.Reads.Messages
	if read == nil || a.account.CLIProfile == nil {
		return nil, invalidField("tool", "selected platform message reader is unavailable")
	}
	result, readErr := read(callCtx, *a.account.CLIProfile, a.account.Identity, q)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkToolReadLocked(callCtx, req, a.account, a.definition.Name, a.definition.Provider); err != nil {
		return nil, err
	}
	if readErr != nil {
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
