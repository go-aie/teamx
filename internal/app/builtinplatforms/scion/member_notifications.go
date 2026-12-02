package scion

import (
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/scion/settings"
)

func memberInvalid(field, message string) error {
	return &platformtools.Diagnostic{Field: field, Message: message}
}
func memberNotificationConfig(q platforms.NotificationMemberRequest) (platforms.NotificationMemberResult, error) {
	patch, ok := q.Patch.(*settings.MemberPatch)
	if !ok && q.Patch != nil {
		return platforms.NotificationMemberResult{}, notification.ErrRequest
	}
	var current *settings.Config
	if q.Config != nil {
		v, ok := q.Config.(settings.Config)
		if !ok {
			return platforms.NotificationMemberResult{}, notification.ErrInvalid
		}
		current = &v
	}
	cfg := settings.DefaultConfig(q.PlatformID)
	cfg.Target = q.Target
	if current != nil {
		cfg = *current
	}
	if p := patch; p != nil {
		if p.Repository != nil {
			name, err := settings.NormalizeRepository(q.Account.Identity.Instance, *p.Repository)
			if err != nil {
				return platforms.NotificationMemberResult{}, memberInvalid("scion.repository", "use a repository name or a link on this Scion instance")
			}
			cfg.Repository = name
		}
		if p.ObjectTypes != nil {
			cfg.ObjectTypes = slices.Clone(*p.ObjectTypes)
		}
		if p.IntervalSeconds != nil {
			cfg.IntervalSeconds = *p.IntervalSeconds
		}
		if p.BackfillSeconds != nil {
			cfg.BackfillSeconds = *p.BackfillSeconds
			cfg.BackfillStart = time.Time{}
		}
		if p.BackfillStart != nil {
			cfg.BackfillStart = *p.BackfillStart
			cfg.BackfillSeconds = 0
		}
	}
	if q.NotificationEnabled != nil {
		cfg.Enabled = *q.NotificationEnabled
	}
	if cfg.Repository == "" {
		return platforms.NotificationMemberResult{}, memberInvalid("scion.repository", "请选择仓库；Scion 通知首次开启需要明确仓库，不会自动使用 Workspace")
	}
	var err error
	cfg, err = settings.NormalizeConfig(cfg)
	if err != nil {
		return platforms.NotificationMemberResult{}, memberInvalid("scion", "Scion currently supports open Issue creation notices, a 3–3600 second interval and a valid reception start")
	}
	now := q.Now
	if cfg.BackfillStart.After(now) {
		return platforms.NotificationMemberResult{}, memberInvalid("scion.backfill_start", "reception start cannot be in the future")
	}
	if current != nil {
		old := *current
		if cfg.Repository != old.Repository || !slices.Equal(cfg.ObjectTypes, old.ObjectTypes) || cfg.BackfillSeconds != old.BackfillSeconds || !cfg.BackfillStart.Equal(old.BackfillStart) {
			return platforms.NotificationMemberResult{}, memberInvalid("scion", "仓库、类型和开始时间保存后固定；本期仅支持通知开关和间隔修改")
		}

	} else {
		// Freeze relative and default starts with the admitted input, before any
		// remote repository read or durable unknown receipt.
		cfg.BackfillStart, err = notification.BackfillBaseline(cfg.BackfillSeconds, cfg.BackfillStart, now)
		if err != nil {
			return platforms.NotificationMemberResult{}, err
		}
		cfg.BackfillStart = cfg.BackfillStart.UTC().Truncate(time.Second)
		cfg.BackfillSeconds = 0
	}
	return platforms.NotificationMemberResult{Config: cfg}, nil
}
