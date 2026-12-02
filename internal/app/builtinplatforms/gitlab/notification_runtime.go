package gitlab

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func BindExecution(source notification.Source, host notification.RuntimeHost, e platforms.NotificationExecution) (notification.Runtime, error) {
	if source == nil || host == nil || e.Read == nil {
		return notification.Runtime{}, notification.ErrRequest
	}
	id := source.ID()
	bind := func(b gitlab.Binding) platforms.NotificationAccess {
		return platforms.NotificationAccess{Key: notification.Key{Owner: platform.RoomIdentity{RoomID: b.RoomID, RoomInstance: b.RoomInstance}, Source: id}, Project: &platform.ProjectBinding{Provider: "gitlab", URL: b.URL, Project: b.Project, ProjectID: b.ProjectID, PlatformID: b.PlatformID, PlatformGeneration: b.PlatformGeneration}, Account: notification.Account{PlatformID: b.PlatformID, Generation: b.PlatformGeneration, PlatformVersion: b.PlatformVersion, CredentialVersion: b.CredentialVersion, CredentialFingerprint: b.CredentialFingerprint}}
	}
	events := func(ctx context.Context, _ string, b gitlab.Binding) (gitlab.EventFetcher, int64, error) {
		read := func(ctx context.Context, path string, q url.Values, h http.Header, limit int64) (gitlab.APIResponse, error) {
			r, err := e.Read(ctx, bind(b), path, q, h, limit)
			return gitlab.APIResponse{Data: r.Data, Header: r.Header, Status: r.Status, Bytes: r.Bytes}, err
		}
		f, err := gitlab.NewEventFetcher(ctx, b, read)
		if err != nil {
			return nil, 0, err
		}
		return f, f.ProjectID(), nil
	}
	todos := func(_ context.Context, _ string, owner platform.RoomIdentity, b gitlab.TodosQueryScope) (gitlab.TodoFetcher, error) {
		access := platforms.NotificationAccess{Key: notification.Key{Owner: owner, Source: id}, Account: notification.Account{PlatformID: b.Binding.PlatformID, Generation: b.Binding.PlatformGeneration, URL: b.Binding.URL, UserID: b.Binding.UserID, Username: b.Binding.Username, PlatformVersion: b.PlatformVersion, CredentialVersion: b.Binding.CredentialVersion, CredentialFingerprint: b.Binding.CredentialFingerprint}}
		read := func(ctx context.Context, path string, q url.Values, h http.Header, limit int64) (gitlab.APIResponse, error) {
			r, err := e.Read(ctx, access, path, q, h, limit)
			return gitlab.APIResponse{Data: r.Data, Header: r.Header, Status: r.Status, Bytes: r.Bytes}, err
		}
		return gitlab.NewTodoFetcher(b.Binding.URL, b.Binding.UserID, read)
	}
	bound, err := BindSource(source, SourceBindings{Events: events, Todos: todos})
	if err != nil {
		return notification.Runtime{}, err
	}
	return notification.Runtime{Source: bound, Admit: func(_ context.Context, state notification.State) (notification.Scope, error) {
		return admitNotification(host, state)
	}, CheckLoaded: func(owner platform.RoomIdentity) error {
		current, ok := host.(platforms.NotificationCurrentHost)
		if !ok {
			return notification.ErrRequest
		}
		for _, state := range host.States(owner) {
			meta := state.Metadata()
			if err := current.CheckCurrent(owner, meta.PlatformID, meta.Target); err != nil {
				return err
			}
		}

		return nil
	}}, nil
}
func admitNotification(host notification.RuntimeHost, state notification.State) (notification.Scope, error) {
	var scope notification.Scope
	switch s := platforms.NotificationNative(state).(type) {
	case gitlab.EventsState:
		if s.Retired {
			return scope, notification.ErrIdentity
		}
		var a notification.Account
		var err error
		if s.UserID > 0 {
			a, err = host.Account(s.RoomIdentity, s.Binding.PlatformID)
			if err == nil && (a.URL != s.Binding.URL || a.Generation != s.Binding.PlatformGeneration || a.UserID != s.UserID) {
				err = notification.ErrConflict
			}
		} else {
			h, ok := host.(platforms.ProjectNotificationHost)
			if !ok {
				return scope, notification.ErrRequest
			}
			a, err = h.ProjectAccount(s.RoomIdentity, s.Binding)
		}
		if err != nil {
			return scope, err
		}
		b := gitlab.Binding{Version: 1, RoomID: s.RoomID, RoomInstance: s.RoomInstance, URL: s.Binding.URL, Project: s.Binding.Project, ProjectID: s.Binding.ProjectID, PlatformID: a.PlatformID, PlatformGeneration: a.Generation, PlatformVersion: a.PlatformVersion, CredentialVersion: a.CredentialVersion, CredentialFingerprint: a.CredentialFingerprint}
		scope.Data, _ = json.Marshal(b)
		stamp := fmt.Sprintf("%s|%d|%s", b.PlatformGeneration, b.CredentialVersion, b.CredentialFingerprint)
		scope.CredentialStamp = stamp
		scope.Revision = fmt.Sprintf("%x", sha256.Sum256(append(append([]byte{}, scope.Data...), []byte(stamp)...)))
		return scope, nil
	case gitlab.TodosState:
		if s.Retired {
			return scope, notification.ErrIdentity
		}
		if s.Status == "credentials_invalid" {
			return scope, platform.ErrCredential
		}
		if s.Status == "binding_changed" {
			return scope, notification.ErrConflict
		}
		a, err := host.Account(s.RoomIdentity, s.Binding.PlatformID)
		if err != nil {
			return scope, err
		}
		b := gitlab.TodosQueryScope{Binding: gitlab.TodosBinding{PlatformID: a.PlatformID, PlatformGeneration: a.Generation, URL: a.URL, UserID: a.UserID, Username: a.Username, CredentialVersion: a.CredentialVersion, CredentialFingerprint: a.CredentialFingerprint}, PlatformVersion: a.PlatformVersion}
		if !b.Binding.SameAccount(s.Binding) || b.Binding.PlatformGeneration != s.Binding.PlatformGeneration {
			return scope, notification.ErrConflict
		}
		if b.Binding.CredentialVersion != s.Binding.CredentialVersion || b.Binding.CredentialFingerprint != s.Binding.CredentialFingerprint {
			return scope, platform.ErrCredential
		}
		scope.Data, _ = json.Marshal(b)
		scope.Revision = fmt.Sprintf("%d|%s|%s|%d|%d|%s", b.PlatformVersion, b.Binding.PlatformID, b.Binding.PlatformGeneration, b.Binding.UserID, b.Binding.CredentialVersion, b.Binding.CredentialFingerprint)
		scope.CredentialStamp = fmt.Sprintf("%s|%s|%d|%d|%s", b.Binding.PlatformID, b.Binding.PlatformGeneration, b.Binding.UserID, b.Binding.CredentialVersion, b.Binding.CredentialFingerprint)
		return scope, nil
	}
	return scope, notification.ErrInvalid
}
