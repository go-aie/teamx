package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	gitlab "github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"path/filepath"
)

const gitlabNotificationSchema = 4
const maxGitLabConfigBytes = 1 << 20

type gitlabNotificationFile struct {
	RoomIdentity
	Schema    int                                   `json:"schema"`
	Platforms map[string][]gitlabNotificationRecord `json:"platforms"`
}

// Desired user settings have one durable owner. Source snapshots keep the
// configuration accepted with their progress and frozen item routes.
type gitlabNotificationRecord struct {
	RoomIdentity
	Schema         int                       `json:"schema"`
	Version        uint64                    `json:"version"`
	Config         gitlab.NotificationConfig `json:"config"`
	Errors         map[string]string         `json:"errors,omitempty"`
	BackfillLocked bool                      `json:"backfill_locked,omitempty"`
}

type gitlabNotificationView struct {
	PlatformID     string                    `json:"platform_id"`
	Version        uint64                    `json:"version"`
	Config         gitlab.NotificationConfig `json:"config"`
	Events         notificationView          `json:"events"`
	Todos          notificationView          `json:"todos"`
	Pending        map[string]bool           `json:"pending"`
	Errors         map[string]string         `json:"errors"`
	Applying       bool                      `json:"applying"`
	BackfillLocked bool                      `json:"backfill_locked"`
}

func nativeGroupConfigForTest(v any) gitlab.NotificationConfig {
	var out gitlab.NotificationConfig
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	if e = json.Unmarshal(b, &out); e != nil {
		panic(e)
	}
	return out
}
func groupConfigForTest(v any) *platforms.NotificationGroupConfig {
	var out platforms.NotificationGroupConfig
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	if e = json.Unmarshal(b, &out); e != nil {
		panic(e)
	}
	return &out
}
func nativeGroupViewForTest(v notificationGroupView) gitlabNotificationView {
	var out gitlabNotificationView
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	if e = json.Unmarshal(b, &out); e != nil {
		panic(e)
	}
	out.Events.Config = v.Channels["events"].Config
	out.Todos.Config = v.Channels["todos"].Config
	return out
}
func groupViewForTest(v gitlabNotificationView) *notificationGroupView {
	return &notificationGroupView{PlatformID: v.PlatformID, Version: v.Version, Config: *groupConfigForTest(v.Config), Channels: map[string]notificationView{"events": v.Events, "todos": v.Todos}, Pending: v.Pending, Errors: v.Errors, Applying: v.Applying, BackfillLocked: v.BackfillLocked}
}
func (m *roomManager) gitlabNotificationPath(owner RoomIdentity) string {
	return filepath.Join(m.roomDir(owner.RoomID), "gitlab-notifications.json")
}
func (m *roomManager) gitlabNotificationViewForTargetLocked(owner RoomIdentity, id string, target notification.Target) (gitlabNotificationView, error) {
	v, e := m.notificationGroupViewForTargetLocked(owner, id, target)
	return nativeGroupViewForTest(v), e
}
func (m *roomManager) configureGitLabNotifications(ctx context.Context, owner RoomIdentity, version uint64, cfg any) (gitlabNotificationView, error) {
	v, e := m.configureNotificationGroup(ctx, owner, version, *groupConfigForTest(cfg))
	return nativeGroupViewForTest(v), e
}
func (m *roomManager) syncGitLabNotifications(ctx context.Context, owner RoomIdentity, version uint64, id string, t notification.Target) (gitlabNotificationView, error) {
	v, e := m.syncNotificationGroup(ctx, owner, version, id, t)
	return nativeGroupViewForTest(v), e
}
func (m *roomManager) loadGitLabNotificationsLocked(owner RoomIdentity) error {
	return m.loadNotificationGroupLocked(owner)
}
func (m *roomManager) configureEventsNotification(ctx context.Context, key notification.Key, version uint64, cfg gitlab.EventsConfig) (gitlab.EventsSubscription, error) {
	v, e := m.configureGroupChannel(ctx, key, version, cfg)
	if v == nil {
		return gitlab.EventsSubscription{}, e
	}
	out, _ := notificationInspect[gitlab.EventsSubscription](m, v)
	return out, e
}
func (m *roomManager) configureTodosNotification(ctx context.Context, key notification.Key, version uint64, cfg gitlab.TodosConfig) (gitlab.TodosSubscription, error) {
	v, e := m.configureGroupChannel(ctx, key, version, cfg)
	if v == nil {
		return gitlab.TodosSubscription{}, e
	}
	out, _ := notificationInspect[gitlab.TodosSubscription](m, v)
	return out, e
}
func (m *roomManager) eventsObservationLocked(key notification.Key) (gitlab.EventsSubscription, bool) {
	s, ok := m.notifications.StateLocked(key)
	if !ok {
		return gitlab.EventsSubscription{}, false
	}
	return notificationInspect[gitlab.EventsSubscription](m, s)
}
func (m *roomManager) todosObservationLocked(key notification.Key) (gitlab.TodosSubscription, bool) {
	s, ok := m.notifications.StateLocked(key)
	if !ok {
		return gitlab.TodosSubscription{}, false
	}
	return notificationInspect[gitlab.TodosSubscription](m, s)
}
func (m *roomManager) currentEventsObservationLocked(o RoomIdentity, id string, t notification.Target) (*gitlab.EventsSubscription, error) {
	s, e := m.currentGroupChannelLocked(o, gitlab.EventsSourceID, id, t)
	if e != nil || s == nil {
		return nil, e
	}
	v, ok := notificationInspect[gitlab.EventsSubscription](m, s)
	if !ok {
		return nil, ErrInvalid
	}
	return &v, nil
}
func (m *roomManager) currentTodosObservationLocked(o RoomIdentity, id string, t notification.Target) (*gitlab.TodosSubscription, error) {
	s, e := m.currentGroupChannelLocked(o, gitlab.TodosSourceID, id, t)
	if e != nil || s == nil {
		return nil, e
	}
	v, ok := notificationInspect[gitlab.TodosSubscription](m, s)
	if !ok {
		return nil, ErrInvalid
	}
	return &v, nil
}
func (m *roomManager) eventsNotificationViewLocked(o RoomIdentity, s notification.State) (notificationView, error) {
	return m.notificationViewLocked(o, gitlab.EventsSourceID, s)
}
func (m *roomManager) todosNotificationViewLocked(o RoomIdentity, s notification.State) (notificationView, error) {
	return m.notificationViewLocked(o, gitlab.TodosSourceID, s)
}
func (m *roomManager) syncEventsSubscription(key notification.Key, v uint64) error {
	return m.syncGroupChannel(context.Background(), key, v)
}
func (m *roomManager) syncTodosSubscription(ctx context.Context, key notification.Key, v uint64) error {
	return m.syncGroupChannel(ctx, key, v)
}
func eventsProjectPath(origin, input string) (string, error) {
	p, e := gitlab.ProjectPath(origin, input)
	return p, notificationRoomError(e)
}
func (m *roomManager) resolveTodosPlatformLocked(o RoomIdentity, id string) (gitlab.TodosQueryScope, platform.Secret, error) {
	a, s, e := m.resolvePlatformAccountLocked(o, id, "gitlab")
	return gitlab.TodosQueryScope{Binding: gitlab.TodosBinding{PlatformID: a.PlatformID, PlatformGeneration: a.Generation, URL: a.URL, UserID: a.UserID, Username: a.Username, CredentialVersion: a.CredentialVersion, CredentialFingerprint: a.CredentialFingerprint}, PlatformVersion: a.PlatformVersion}, s, e
}
func validPlatformMemberInput(kind string, in platformMemberInput) bool {
	return (&roomManager{platformCatalog: defaultPlatformCatalog()}).validPlatformMemberInput(kind, in)
}
func validPlatformMemberOperation(op platformMemberOperation) bool {
	return (&roomManager{platformCatalog: defaultPlatformCatalog()}).validPlatformMemberOperation(op)
}
func validPlatformMemberProviderInput(p, kind string, in platformMemberInput) bool {
	return (&roomManager{platformCatalog: defaultPlatformCatalog()}).validPlatformMemberProviderInput(p, kind, in)
}
func (m *roomManager) gitlabMemberNotificationConfigLocked(v platformMemberView, req platformMemberRequest) (gitlab.NotificationConfig, error) {
	c, e := m.memberGroupNotificationConfigLocked(v, req)
	return nativeGroupConfigForTest(c), e
}
func memberGitLabNotificationUnchanged(v platformMemberView, in platformMemberInput, cfg any) bool {
	return memberGroupNotificationUnchanged(v, in, *groupConfigForTest(cfg))
}
func gitlabMemberHasNotificationConfig(v gitlabNotificationView) bool {
	return groupHasConfiguration(*groupViewForTest(v))
}
func (m *roomManager) convertGitLabSettings(o RoomIdentity, b json.RawMessage, states []notification.State) (json.RawMessage, error) {
	return m.convertNotificationGroupSettings(o, b, states)
}
func validateGitLabNotificationFile(o RoomIdentity, saved gitlabNotificationFile) error {
	b, _ := json.Marshal(saved)
	var v notificationGroupFile
	json.Unmarshal(b, &v)
	return validateNotificationGroupFile(defaultPlatformCatalog().NotificationGroup("gitlab"), o, v)
}
func gitlabNotificationFileFor(o RoomIdentity, records any) gitlabNotificationFile {
	b, _ := json.Marshal(records)
	var v map[notificationScope]notificationGroupRecord
	_ = v
	_ = b
	switch r := records.(type) {
	case map[notificationScope]notificationGroupRecord:
		s := notificationGroupFileFor(o, r)
		raw, _ := json.Marshal(s)
		var out gitlabNotificationFile
		json.Unmarshal(raw, &out)
		return out
	case map[notificationScope]gitlabNotificationRecord:
		out := gitlabNotificationFile{RoomIdentity: o, Schema: 4, Platforms: map[string][]gitlabNotificationRecord{}}
		for k, v := range r {
			out.Platforms[k.PlatformID] = append(out.Platforms[k.PlatformID], v)
		}
		return out
	}
	panic("invalid fixture records")
}

type gitlabMemberViewForTest struct {
	platformMemberView
	GitLab *gitlabNotificationView `json:"gitlab_notifications,omitempty"`
}

func (m *roomManager) resumeGitLabSubscriptionsLocked(id string, verified bool) error {
	return m.resumeNotificationSubscriptionsLocked(id, "gitlab", verified)
}
func normalizeWorkspaceForTest(w workspaceConfig, suggestion bool, catalogs ...*platforms.Catalog) (workspaceConfig, error) {
	if len(catalogs) == 0 {
		catalogs = []*platforms.Catalog{defaultPlatformCatalog()}
	}
	return normalizeWorkspace(w, suggestion, catalogs...)
}
func memberWorkspaceToolEnvForTest(w workspaceConfig, member managedMember) map[string]string {
	return memberWorkspaceToolEnv(w, member, defaultPlatformCatalog())
}
