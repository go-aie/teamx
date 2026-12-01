package room

import (
	"context"
	"encoding/json"
)

// URL reads use the same exact entry, membership and revocation lifetime as
// message reads, without inventing an Inbox source or saved message reference.
func (m *roomManager) readToolDocument(ctx context.Context, req toolsRequest, url string) (json.RawMessage, error) {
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
	if a.account.CLIProfile == nil {
		return nil, ErrConflict
	}
	read := m.connectionProviders[a.definition.Provider].Runtime.Reads.Document
	if read == nil {
		return nil, invalidField("tool", "selected platform document reader is unavailable")
	}
	result, readErr := read(callCtx, *a.account.CLIProfile, a.account.Identity, url)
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
	return result, nil
}
