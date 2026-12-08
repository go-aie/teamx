package room

import (
	"context"
	"encoding/json"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// One read and at most one rejected-token refresh, under the original Call and
// authorization owner. No provider reader can write or replace credentials.
func (m *roomManager) readAdmittedAccount(ctx context.Context, owner RoomIdentity, a registry.Account, read func(context.Context, platform.AccessCredential) (json.RawMessage, error)) (json.RawMessage, error) {
	var result json.RawMessage
	err := m.withAdmittedAccountRead(ctx, owner, a, func(use context.Context, c platform.AccessCredential) error {
		var err error
		result, err = read(use, c)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// withAdmittedAccountRead shares the bounded rejected-token recovery between
// mail tools and native account metadata queries. The original owner still
// acquires, rejects, refreshes, persists and settles every credential lease.
func (m *roomManager) withAdmittedAccountRead(ctx context.Context, owner RoomIdentity, a registry.Account, read func(context.Context, platform.AccessCredential) error) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		use, c, done, e := m.acquireAccountAccess(ctx, owner, a, 30*time.Second)
		if e != nil {
			return e
		}
		e = read(use, c)
		if settled := done(); settled != nil {
			return settled
		}
		auth := m.connectionProviders[a.Identity.Provider].Authorization
		if e == nil || attempt == 1 || auth == nil || auth.Diagnostic(e) != "reauthorization_required" {
			return e
		}
		m.mu.Lock()
		_, _, check := m.nativeOAuthAccountLocked(a)
		if check == nil {
			check = m.platforms.RejectAccess(a.Authorization, c.Token)
		}
		m.mu.Unlock()
		if check != nil {
			return check
		}
	}
	return ErrRequest
}
