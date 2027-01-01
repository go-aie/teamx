package room

import (
	"context"
	"errors"
	"os"
	"unicode/utf16"

	"github.com/go-aie/teamx/internal/platform/tool"
)

func (m *roomManager) nativeToolsOnlyLocked(id RoomIdentity, input platformConnectInput) bool {
	if input.OnlyPlatform || input.Notifications != nil || m.connectionProviders[input.Provider].Authorization == nil {
		return false
	}
	if _, ok := m.selectedMemberSource(input.Provider, &platformMemberInput{}); !ok {
		return false
	}
	entry, err := m.workspaceRoom(id)
	return err == nil && entry.assistantGroup()
}

// Settings starts the same native operation as conversational onboarding. The
// explicit human request supplies its own durable source; OAuth, member gates,
// credentials and receipts remain with the existing native connection owner.
// The caller holds m.mu, which is released only for the Room actor write.
func (m *roomManager) startNativeSettingsLocked(ctx context.Context, req platformConnectInteractionRequest, svc *service) (platformConnectOperation, error) {
	var empty platformConnectOperation
	if req.Input == nil || !tool.OpaqueID(req.OperationID) || req.Version != 0 || len(req.ClientJSON) != 0 || req.ApplicationID != "" || req.ClientImportID != "" || req.Origin != "" || req.Input.Intent != "" || m.connectionProviders[req.Input.Provider].Authorization == nil || !validNativeConnectInput(*req.Input) {
		return empty, ErrRequest
	}
	if _, err := m.nativeLocalEndpoint(); err != nil {
		return empty, err
	}
	target := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.AgentID, MembershipID: req.MembershipID}
	if err := m.checkOnboardingTargetLocked(ctx, platformOnboardingSpec{MemberIdentity: target}); err != nil {
		return empty, err
	}
	start := platformConnectRequest{ServiceInfo: req.ServiceInfo, Caller: Caller{Author: Author{Kind: "agent", ID: req.AgentID}, MembershipID: req.MembershipID}, OperationID: req.OperationID, Input: req.Input}
	// Recreate the original source text when an older settings request is retried.
	toolsOnly := req.Input.Notifications != nil && !*req.Input.Notifications
	if m.nativeToolsOnlyLocked(req.RoomIdentity, *req.Input) {
		prior, err := m.readPlatformConnectLocked(req.OperationID)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return empty, err
		}
		toolsOnly = err != nil || prior.Input.Notifications != nil
	}
	prefix := "@" + req.AgentID
	text := prefix + " 连接 " + req.Input.Name
	if req.Input.OnlyPlatform {
		text += "，仅连接账号，不启用成员工具或通知。"
	} else if toolsOnly {
		text += "，启用当前成员的平台工具，不开启通知。"
	} else {
		text += "，启用当前成员的平台工具和通知。"
	}
	// ClientMessageID makes a lost settings response recover the same human
	// message and operation, including a restart between those two commits.
	m.mu.Unlock()
	posted, err := callRoomWrite[PostReceipt](ctx, svc.room, PostMessage{RoomIdentity: req.RoomIdentity, Caller: req.Caller, ClientMessageID: "platform-connect-" + req.OperationID, Text: text, Mentions: []MessageMention{{Start: 0, End: len(utf16.Encode([]rune(prefix))), Kind: "agent", ID: req.AgentID, MembershipID: req.MembershipID}}})
	m.mu.Lock()
	if err != nil {
		return empty, err
	}
	current, rt := m.runtimeServiceLocked(req.RoomIdentity)
	if m.closing || current != svc || svc.info != req.ServiceInfo {
		return empty, ErrIdentity
	}
	if m.busy || rt.busy || rt.status != "ready" {
		return empty, ErrBusy
	}
	if err := m.checkOnboardingTargetLocked(ctx, platformOnboardingSpec{MemberIdentity: target}); err != nil {
		return empty, err
	}
	start.SourceSeq = posted.Seq
	return m.startPlatformConnectLocked(ctx, start)
}
