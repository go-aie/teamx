package room

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"reflect"
)

type platformMemberScionPatch = notification.RepositoryPatch

func (m *roomManager) repositoryMemberSource(provider string) (notification.SourceID, platforms.NotificationApplication, bool) {
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider == provider {
			for _, s := range d.Sources {
				if s.Application != nil && s.Application.LegacyMember != nil {
					return s.ID, *s.Application, true
				}
			}
		}
	}
	return notification.SourceID{}, platforms.NotificationApplication{}, false
}
func (m *roomManager) reserveRepositoryMemberNotificationsLocked(v platformMemberView, req platformMemberRequest, op platformMemberOperation) (platformMemberOperation, error) {
	id, app, ok := m.repositoryMemberSource(v.Account.Provider)
	if !ok {
		return op, ErrRequest
	}
	currentBinding := true
	if v.Scion != nil {
		state, err := m.notifications.CurrentLocked(req.RoomIdentity, id, v.PlatformID, platformMemberTarget(v.MemberIdentity))
		if err != nil {
			return op, notificationRoomError(err)
		}
		if state == nil {
			return op, ErrInvalid
		}
		currentBinding, err = app.LegacyMember.CheckBinding(state, v.account)
		if err != nil {
			return op, notificationRoomError(toolRuntimeError(err))
		}
	}
	if v.Scion == nil && req.Input.pureNotificationToggle() && !*req.Input.Enabled {
		op.Status, op.ResultVersion = "completed", 1
		op.Result = onboardingStep{Status: "preserved"}
		return op, nil
	}
	q := platforms.NotificationMemberRequest{PlatformID: v.PlatformID, Target: platformMemberTarget(v.MemberIdentity), Account: v.account, Now: m.notifications.Now(), Patch: req.Input.Scion, NotificationEnabled: req.Input.Enabled}
	if v.Scion != nil {
		q.Config = *v.Scion
	}
	result, err := app.MemberConfig(q)
	if err != nil {
		return op, notificationRoomError(toolRuntimeError(err))
	}
	cfg, ok := result.Config.(notification.RepositoryConfig)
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
func (m *roomManager) repositoryMemberSchema(provider string, fallback int) int {
	if _, a, ok := m.repositoryMemberSource(provider); ok {
		return a.LegacyMember.Schema
	}
	return fallback
}
func (m *roomManager) validRepositoryMemberReceipt(op platformMemberOperation) bool {
	_, app, ok := m.repositoryMemberSource(op.Account.Provider)
	if !ok {
		return op.Schema != 4 && op.ScionConfig == nil && op.Input.Scion == nil
	}
	return m.validSelectedMemberInput(op.Account.Provider, op.Kind, op.Input) && app.LegacyMember.ValidReceipt(platforms.RepositoryMemberReceipt{Schema: op.Schema, Kind: op.Kind, PlatformID: op.Input.PlatformID, Target: platformMemberTarget(op.MemberIdentity), Config: op.ScionConfig, Patch: op.Input.Scion, PureToggle: op.Input.pureNotificationToggle(), Enabled: op.Input.Enabled, Status: op.Status, ResultStatus: op.Result.Status, ResultVersion: op.Result.Version, Forbidden: len(op.RequestedActions) != 0 || op.Authorization != nil || op.Capabilities != nil})
}

func (m *roomManager) validSelectedMemberInput(provider, kind string, in platformMemberInput) bool {
	if !m.validPlatformMemberProviderInput(provider, kind, in) {
		return false
	}
	_, app, ok := m.repositoryMemberSource(provider)
	if in.Scion != nil {
		return ok && app.LegacyMember.ValidPatch(*in.Scion)
	}
	return true
}
