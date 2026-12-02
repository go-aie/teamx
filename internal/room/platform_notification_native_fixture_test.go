package room

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	gitlabapp "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Native fixture accessors keep existing business tests observing the actual
// persisted source state, while production consumes selected observations.
func (m *roomManager) configureLarkSubscription(ctx context.Context, key notification.Key, version uint64, cfg lark.Config) (lark.State, error) {
	v, err := m.configureLarkNotification(ctx, key, version, cfg)
	if v.State == nil {
		return lark.State{}, err
	}
	return v.State.(lark.State), err
}
func (m *roomManager) configureScionSubscription(ctx context.Context, key notification.Key, version uint64, cfg scion.Config) (scion.State, error) {
	v, err := m.configureScionNotification(ctx, key, version, cfg)
	if v.State == nil {
		return scion.State{}, err
	}
	return v.State.(scion.State), err
}
func (m *roomManager) configureEventsSubscription(ctx context.Context, key notification.Key, version uint64, cfg gitlab.EventsConfig) (gitlab.EventsState, error) {
	v, err := m.configureEventsNotification(ctx, key, version, cfg)
	if v.State == nil {
		return gitlab.EventsState{}, err
	}
	return v.State.(gitlab.EventsState), err
}
func (m *roomManager) configureTodosSubscription(ctx context.Context, key notification.Key, version uint64, cfg gitlab.TodosConfig) (gitlab.TodosState, error) {
	v, err := m.configureTodosNotification(ctx, key, version, cfg)
	if v.State == nil {
		return gitlab.TodosState{}, err
	}
	return v.State.(gitlab.TodosState), err
}
func (m *roomManager) currentLarkForTargetLocked(owner RoomIdentity, id string, target notification.Target) (*lark.State, error) {
	v, err := m.currentLarkObservationLocked(owner, id, target)
	if v == nil {
		return nil, err
	}
	s := v.State.(lark.State)
	return &s, err
}
func (m *roomManager) currentEventsForTargetLocked(owner RoomIdentity, id string, target notification.Target) (*gitlab.EventsState, error) {
	v, err := m.currentEventsObservationLocked(owner, id, target)
	if v == nil {
		return nil, err
	}
	s := v.State.(gitlab.EventsState)
	return &s, err
}
func (m *roomManager) currentTodosForTargetLocked(owner RoomIdentity, id string, target notification.Target) (*gitlab.TodosState, error) {
	v, err := m.currentTodosObservationLocked(owner, id, target)
	if v == nil {
		return nil, err
	}
	s := v.State.(gitlab.TodosState)
	return &s, err
}
func (m *roomManager) currentScionForMemberLocked(req platformMemberRequest) (*scion.State, error) {
	v, err := m.currentScionObservationLocked(req)
	if v == nil {
		return nil, err
	}
	s := v.State.(scion.State)
	return &s, err
}
func (m *roomManager) eventsSubscriptionLocked(key notification.Key) (gitlab.EventsState, bool) {
	v, ok := m.eventsObservationLocked(key)
	if !ok {
		return gitlab.EventsState{}, false
	}
	return v.State.(gitlab.EventsState), true
}
func (m *roomManager) todosSubscriptionLocked(key notification.Key) (gitlab.TodosState, bool) {
	v, ok := m.todosObservationLocked(key)
	if !ok {
		return gitlab.TodosState{}, false
	}
	return v.State.(gitlab.TodosState), true
}

func (m *roomManager) eventsBindingLocked(s gitlab.EventsState) (gitlab.Binding, error) {
	scope, err := m.notificationAdapters[gitlab.EventsSourceID].Admit(context.Background(), s)
	var b gitlab.Binding
	if err == nil {
		err = json.Unmarshal(scope.Data, &b)
	}
	return b, err
}
func (m *roomManager) admitEventsLocked(s gitlab.EventsState) (notification.Scope, error) {
	return m.notificationAdapters[gitlab.EventsSourceID].Admit(context.Background(), s)
}
func (m *roomManager) admitTodosLocked(s gitlab.TodosState) (notification.Scope, error) {
	return m.notificationAdapters[gitlab.TodosSourceID].Admit(context.Background(), s)
}
func (m *roomManager) preparePlatformEvents(ctx context.Context, directory string, b gitlab.Binding) (gitlab.EventFetcher, int64, error) {
	v, err := gitlabapp.BindExecution(&gitlab.EventsSource{}, notificationRuntimeHost{m, gitlab.EventsSourceID}, m.notificationExecution(gitlab.EventsSourceID))
	if err != nil {
		return nil, 0, err
	}
	return v.Source.(*gitlab.EventsSource).Prepare(ctx, directory, b)
}
func (m *roomManager) preparePlatformTodos(ctx context.Context, directory string, owner RoomIdentity, b gitlab.TodosQueryScope) (gitlab.TodoFetcher, error) {
	v, err := gitlabapp.BindExecution(&gitlab.TodosSource{}, notificationRuntimeHost{m, gitlab.TodosSourceID}, m.notificationExecution(gitlab.TodosSourceID))
	if err != nil {
		return nil, err
	}
	return v.Source.(*gitlab.TodosSource).Prepare(ctx, directory, owner, b)
}
func (m *roomManager) eventsRead(b gitlab.Binding) gitlab.ReadAPI {
	return func(ctx context.Context, path string, q url.Values, h http.Header, limit int64) (gitlab.APIResponse, error) {
		a := platforms.NotificationAccess{Key: notification.Key{Owner: bOwner(b), Source: gitlab.EventsSourceID}, Project: &platform.ProjectBinding{Provider: "gitlab", URL: b.URL, Project: b.Project, ProjectID: b.ProjectID, PlatformID: b.PlatformID, PlatformGeneration: b.PlatformGeneration}, Account: notification.Account{PlatformID: b.PlatformID, Generation: b.PlatformGeneration, PlatformVersion: b.PlatformVersion, CredentialVersion: b.CredentialVersion, CredentialFingerprint: b.CredentialFingerprint}}
		r, err := m.readNotificationAccount(ctx, a, path, q, h, limit)
		return gitlab.APIResponse{Data: r.Data, Header: r.Header, Status: r.Status, Bytes: r.Bytes}, err
	}
}
func (m *roomManager) executeScionNotification(ctx context.Context, q scion.QueryScope, args ...string) ([]byte, error) {
	return m.executeNotificationAccount(ctx, scionNotificationAccess(q), args...)
}

func summarizeNotification(state notification.State, now time.Time) notificationSummary {
	app, ok := defaultPlatformCatalog().NotificationApplication(state.Metadata().Key.Source)
	if !ok || app.Summary == nil {
		return notificationSummary{}
	}
	return app.Summary(state, now)
}
