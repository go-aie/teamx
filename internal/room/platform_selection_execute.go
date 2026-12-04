package room

import (
	"context"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func (m *roomManager) selectionAccountExecute(owner RoomIdentity, target notification.Target, account registry.Account) func(context.Context, ...string) ([]byte, error) {
	selection, ok := m.platformCatalog.Selection(account.Identity.Provider)
	if !ok || selection.ExecuteSource.Provider == "" || account.CLIProfile == nil {
		return nil
	}
	access := platforms.NotificationAccess{Key: notification.Key{Owner: owner, Source: selection.ExecuteSource}, Target: target, Account: notification.Account{PlatformID: account.PlatformID, Generation: account.Generation, Identity: account.Identity, CLIProfile: account.CLIProfile, PlatformVersion: account.PlatformVersion, CredentialVersion: account.CredentialVersion, CredentialFingerprint: account.CredentialFingerprint}}
	return func(ctx context.Context, args ...string) ([]byte, error) {
		return m.executeNotificationAccount(ctx, access, args...)
	}
}
