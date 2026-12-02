package room

import (
	"context"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"

	gitlab "github.com/go-aie/teamx/internal/platform/gitlab/settings"
)

func gitlabMemberHasNotificationConfig(n gitlabNotificationView) bool {
	return n.Version != 0 || n.Events.SubscriptionID != "" || n.Todos.SubscriptionID != "" || n.BackfillLocked
}

func memberGitLabNotificationUnchanged(v platformMemberView, in platformMemberInput, cfg gitlab.NotificationConfig) bool {
	n := *v.GitLab
	if n.Applying || len(n.Errors) != 0 || n.Pending["events"] || n.Pending["todos"] {
		return false
	}
	if !gitlabMemberHasNotificationConfig(n) {
		return in.pureNotificationToggle() && !*in.Enabled
	}
	return reflect.DeepEqual(cfg, n.Config)
}

// Used only for a legacy view whose absolute baseline lives in its collectors.
func (m *roomManager) gitlabMemberBaselineLocked(req platformMemberRequest) time.Time {
	var start time.Time
	for _, state := range m.notifications.StatesLocked(req.RoomIdentity) {
		meta := state.Metadata()
		if meta.PlatformID != req.Input.PlatformID || meta.Target != platformMemberTarget(req.member()) || gitlabRetired(state) {
			continue
		}
		var baseline time.Time
		switch s := m.gitlabNotificationObservation(state).(type) {
		case gitlab.EventsSubscription:
			baseline = s.Baseline
		case gitlab.TodosSubscription:
			baseline = s.Baseline
		}
		if !baseline.IsZero() && (start.IsZero() || baseline.Before(start)) {
			start = baseline
		}
	}
	return start
}

func (m *roomManager) gitlabMemberNotificationConfigLocked(v platformMemberView, req platformMemberRequest) (gitlab.NotificationConfig, error) {
	app, ok := m.platformCatalog.NotificationApplication(gitlab.EventsSourceID)
	if !ok || app.MemberConfig == nil {
		return gitlab.NotificationConfig{}, ErrRequest
	}
	in := req.Input
	n := v.GitLab
	q := platforms.NotificationMemberRequest{PlatformID: v.PlatformID, Target: platformMemberTarget(v.MemberIdentity), Account: v.account, Config: n.Config, Now: m.notifications.Now(), PureToggle: in.pureNotificationToggle(), HasConfiguration: gitlabMemberHasNotificationConfig(*n), Applying: n.Applying, Pending: len(n.Errors) != 0 || n.Pending["events"] || n.Pending["todos"], Patch: gitlab.MemberPatch{Enabled: in.Enabled, TodosEnabled: in.TodosEnabled, EventsEnabled: in.EventsEnabled, ProjectID: in.ProjectID, ProjectPath: in.ProjectPath, EventsFilter: in.EventsFilter, TodosFilter: in.TodosFilter}}
	result, err := app.MemberConfig(q)
	if err != nil {
		return gitlab.NotificationConfig{}, notificationRoomError(toolRuntimeError(err))
	}
	cfg, ok := result.Config.(gitlab.NotificationConfig)
	if !ok {
		return cfg, ErrInvalid
	}
	return cfg, nil
}

// After desired settings are saved, subsequent collector writes must check the
// newly accepted version, while retaining the original member/account admission.
func platformMemberNotificationContext(ctx context.Context, version uint64) context.Context {
	a, ok := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission)
	if !ok {
		return ctx
	}
	in := *a.Request.Input
	in.NotificationVersion = version
	a.Request.Input = &in
	return context.WithValue(ctx, platformMemberContextKey{}, a)
}
