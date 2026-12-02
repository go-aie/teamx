package room

import (
	"reflect"

	"github.com/go-aie/teamx/internal/app/platforms"

	scion "github.com/go-aie/teamx/internal/platform/scion/settings"
)

// Presence distinguishes an omitted setting from an explicit empty/zero value.
// Scion ranges belong to Scion, rather than GitLab projects or Lark chats.
type platformMemberScionPatch = scion.MemberPatch

func validMemberScionPatch(p platformMemberScionPatch) bool { return scion.ValidMemberPatch(p) }

func (m *roomManager) currentScionObservationLocked(req platformMemberRequest) (*scion.Subscription, error) {
	s, err := m.notifications.CurrentLocked(req.RoomIdentity, scion.WorkitemsSourceID, req.Input.PlatformID, platformMemberTarget(req.member()))
	if err != nil {
		return nil, notificationRoomError(err)
	}
	if s == nil {
		return nil, nil
	}
	n, ok := notificationInspect[scion.Subscription](m, s)
	if !ok {
		return nil, ErrInvalid
	}
	return &n, nil
}

func (m *roomManager) reserveScionMemberNotificationsLocked(v platformMemberView, req platformMemberRequest, op platformMemberOperation) (platformMemberOperation, error) {
	in := *req.Input
	currentBinding := true
	if v.Scion != nil {
		s, err := m.currentScionObservationLocked(req)
		if err != nil {
			return op, err
		}
		if s == nil || s.Binding.Generation != v.account.Generation || s.Binding.Account != v.Account {
			return op, conflictReason("account", "Scion subscription belongs to a different account", "Inspect the exact connection and subscription; the previous account's progress cannot be inherited.")
		}
		currentBinding = s.Binding == scionBinding(v.account)
	}
	if v.Scion == nil && in.pureNotificationToggle() && !*in.Enabled {
		op.Status, op.ResultVersion = "completed", 1
		op.Result = onboardingStep{Status: "preserved"}
		return op, nil
	}
	app, ok := m.platformCatalog.NotificationApplication(scion.WorkitemsSourceID)
	if !ok || app.MemberConfig == nil {
		return op, ErrRequest
	}
	q := platforms.NotificationMemberRequest{PlatformID: v.PlatformID, Target: platformMemberTarget(v.MemberIdentity), Account: v.account, Now: m.notifications.Now(), Patch: in.Scion, NotificationEnabled: in.Enabled}
	if v.Scion != nil {
		q.Config = *v.Scion
	}
	result, err := app.MemberConfig(q)
	if err != nil {
		return op, notificationRoomError(toolRuntimeError(err))
	}
	cfg, ok := result.Config.(scion.Config)
	if !ok {
		return op, ErrInvalid
	}
	if v.Scion != nil && reflect.DeepEqual(cfg, *v.Scion) && currentBinding {
		op.Status, op.ResultVersion = "completed", 1
		op.Result = onboardingStep{Status: "preserved", Version: v.NotificationVersion}
	}
	op.ScionConfig = &cfg
	return op, nil
}

func validMemberScionReceipt(op platformMemberOperation) bool {
	if op.Account.Provider != "scion" {
		return op.ScionConfig == nil && op.Input.Scion == nil
	}
	if op.Schema != 4 || len(op.RequestedActions) != 0 || op.Authorization != nil || op.Capabilities != nil {
		return false
	}
	if op.Kind == "tool" {
		return op.ScionConfig == nil
	}
	if op.ScionConfig == nil {
		return op.Input.pureNotificationToggle() && !*op.Input.Enabled && op.Status == "completed" && op.Result.Status == "preserved" && op.Result.Version == 0
	}
	cfg, err := scion.NormalizeConfig(*op.ScionConfig)
	return err == nil && reflect.DeepEqual(cfg, *op.ScionConfig) && cfg.PlatformID == op.Input.PlatformID && cfg.Target == platformMemberTarget(op.MemberIdentity)
}
