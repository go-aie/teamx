package room

import (
	"context"
	"encoding/json"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// Recover classification through the source's selected implementation, retaining
// the original immutable account and the owner's locked post-read recheck.
func (m *roomManager) resolvePlatformInboxAdmission(ctx context.Context, svc *service, source platform.SourceRef) (json.RawMessage, error) {
	app, ok := m.platformCatalog.ReferenceApplication(source.Provider)
	if !ok || app.Inbox == nil {
		return nil, ErrBusy
	}
	m.mu.Lock()
	current, _ := m.runtimeServiceLocked(svc.info.RoomIdentity)
	if m.closing || current != svc || svc.closing.Load() {
		m.mu.Unlock()
		return nil, ErrClosing
	}
	var all []notification.State
	for _, room := range m.index.Rooms {
		all = append(all, m.notifications.StatesLocked(room.RoomIdentity)...)
	}
	snapshot, err := app.Inbox.Inspect(m.notifications.StatesLocked(svc.info.RoomIdentity), all, source)
	if err != nil {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	if snapshot.Evidence != nil {
		m.mu.Unlock()
		return snapshot.Evidence, nil
	}
	a, _, err := m.resolvePlatformAccountLocked(svc.info.RoomIdentity, snapshot.PlatformID, source.Provider)
	if err != nil || a.CLIProfile == nil || a.Generation != snapshot.Generation || a.Identity != snapshot.Account {
		m.mu.Unlock()
		return nil, ErrConflict
	}
	m.mu.Unlock()
	queryCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(svc.ctx, cancel)
	defer stop()
	evidence, err := app.Inbox.Read(queryCtx, m.connectionProviders[source.Provider].Runtime, a, source)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, _ = m.runtimeServiceLocked(svc.info.RoomIdentity)
	after, _, err := m.resolvePlatformAccountLocked(svc.info.RoomIdentity, a.PlatformID, source.Provider)
	if err != nil || m.closing || current != svc || queryCtx.Err() != nil || after.PlatformVersion != a.PlatformVersion || after.Generation != a.Generation || after.Identity != a.Identity || after.CredentialVersion != a.CredentialVersion || after.CredentialFingerprint != a.CredentialFingerprint {
		return nil, ErrConflict
	}
	return evidence, nil
}
