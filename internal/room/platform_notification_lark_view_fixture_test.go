package room

import (
	"github.com/go-aie/teamx/internal/platform/lark/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
)

type larkDiagnostics = settings.LarkDiagnostics
type larkChatDiagnostic = settings.LarkChatDiagnostic
type larkSearchDiagnostic = settings.LarkSearchDiagnostic
type larkSearchBranchDiagnostic = settings.LarkSearchBranchDiagnostic

func (m *roomManager) larkNotificationViewLocked(owner RoomIdentity, state notification.State) (notificationView, error) {
	return m.notificationViewLocked(owner, settings.MessagesSourceID, state)
}
