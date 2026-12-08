package room

import (
	"encoding/json"
	"reflect"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func (m *roomManager) selectedMemberSource(provider string, in *platformMemberInput) (notification.SourceID, bool) {
	var found notification.SourceID
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider != provider {
			continue
		}
		for _, source := range d.Sources {
			if source.Application == nil || source.Application.Settings == nil || source.Application.LegacyMember != nil || source.Application.Range != nil || in.Notification != nil && source.ID.Channel != in.Notification.Channel {
				continue
			}
			if found.Provider != "" {
				return notification.SourceID{}, false
			}
			found = source.ID
		}
	}
	return found, found.Provider != ""
}

func (m *roomManager) reserveSelectedMemberNotificationsLocked(v platformMemberView, req platformMemberRequest, op platformMemberOperation) (platformMemberOperation, error) {
	id := v.Notification.SourceID
	app, ok := m.platformCatalog.NotificationApplication(id)
	if !ok || app.Settings == nil || app.MemberConfig == nil {
		return op, ErrRequest
	}
	q := platforms.NotificationMemberRequest{PlatformID: v.PlatformID, Target: platformMemberTarget(v.MemberIdentity), Account: v.account, Now: m.notifications.Now(), NotificationEnabled: req.Input.Enabled}
	if req.Input.Selection != nil {
		s, _, err := m.selectionMemberConfigLocked(req)
		if err != nil {
			return op, err
		}
		e := s.evidence()
		q.Selection = &e
	}
	if v.SubscriptionID != "" {
		cfg, err := json.Marshal(v.Notification.Config)
		if err != nil {
			return op, ErrInvalid
		}
		q.Config, err = app.Settings.Decode(cfg)
		if err != nil {
			return op, ErrInvalid
		}
	}
	if req.Input.Notification != nil && len(req.Input.Notification.Config) > 0 {
		var err error
		q.Patch, err = app.Settings.Decode(req.Input.Notification.Config)
		if err != nil {
			return op, notificationRoomError(toolRuntimeError(err))
		}
	}
	result, err := app.MemberConfig(q)
	if err != nil {
		return op, notificationRoomError(toolRuntimeError(err))
	}
	header, err := app.Settings.ConfigHeader(result.Config)
	if err != nil || header.PlatformID != v.PlatformID || header.Target != q.Target {
		return op, ErrInvalid
	}
	raw, err := json.Marshal(result.Config)
	if err != nil {
		return op, ErrInvalid
	}
	op.Schema = 5
	if req.Input.Selection != nil {
		op.Schema = 6
	}
	op.Notification = &memberNotificationSettings{Channel: id.Channel, Config: raw}
	if result.Preserved {
		op.Status, op.ResultVersion = "completed", 1
		op.Result = onboardingStep{Status: "preserved", Version: v.NotificationVersion}
	}
	return op, m.savePlatformMemberLocked(op)
}

// Read-only recovery validates the frozen provider payload with the selected
// strict codec before returning a receipt. No replay or default reconstruction.
func (m *roomManager) validSelectedMemberReceipt(op platformMemberOperation) bool {
	if !m.validRepositoryMemberReceipt(op) {
		return false
	}
	if op.Schema != 5 && op.Schema != 6 {
		return op.Notification == nil
	}
	app, ok := m.platformCatalog.NotificationApplication(notification.SourceID{Provider: op.Account.Provider, Channel: op.Notification.Channel})
	if !ok || app.Settings == nil {
		return false
	}
	if n := op.Input.Notification; n != nil {
		if n.Channel != op.Notification.Channel {
			return false
		}
		if len(n.Config) > 0 {
			cfg, err := app.Settings.Decode(n.Config)
			if err != nil {
				return false
			}
			h, err := app.Settings.ConfigHeader(cfg)
			if err != nil || h.PlatformID != op.Input.PlatformID || h.Target != platformMemberTarget(op.MemberIdentity) {
				return false
			}
		}
	}
	cfg, err := app.Settings.Decode(op.Notification.Config)
	if err != nil {
		return false
	}
	h, err := app.Settings.ConfigHeader(cfg)
	if err != nil || h.PlatformID != op.Input.PlatformID || h.Target != platformMemberTarget(op.MemberIdentity) {
		return false
	}
	raw, err := json.Marshal(cfg)
	var frozen, canonical any
	return err == nil && json.Unmarshal(raw, &canonical) == nil && json.Unmarshal(op.Notification.Config, &frozen) == nil && reflect.DeepEqual(canonical, frozen)
}
