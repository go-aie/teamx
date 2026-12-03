package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/app/platforms"

	gitlab "github.com/go-aie/teamx/internal/platform/gitlab/settings"
	lark "github.com/go-aie/teamx/internal/platform/lark/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	scion "github.com/go-aie/teamx/internal/platform/scion/settings"
)

type notificationView struct {
	platforms.NotificationView
	Lark  *lark.LarkDiagnostics    `json:"lark,omitempty"`
	Scion *scion.DiscoveryProgress `json:"scion,omitempty"`
	Scan  *gitlab.TodosScan        `json:"scan,omitempty"`
}

func (m *roomManager) eventsNotificationViewLocked(owner RoomIdentity, state notification.State) (notificationView, error) {
	return m.notificationViewLocked(owner, gitlab.EventsSourceID, state)
}
func (m *roomManager) todosNotificationViewLocked(owner RoomIdentity, state notification.State) (notificationView, error) {
	return m.notificationViewLocked(owner, gitlab.TodosSourceID, state)
}
func (m *roomManager) notificationViewsLocked(owner RoomIdentity) ([]notificationView, error) {
	// Only saved subscriptions belong in the summary; new settings are selected
	// explicitly by platform and target. Keep source order stable.
	entry, err := m.workspaceRoom(owner)
	if err != nil || entry.Status != "ready" {
		return nil, ErrIdentity
	}
	out := []notificationView{}
	for _, definition := range m.platformCatalog.Definitions() {
		for _, source := range definition.Sources {
			for _, state := range m.notifications.StatesLocked(owner) {
				meta := state.Metadata()
				if meta.Key.Source != source.ID || meta.Retired {
					continue
				}
				v, err := m.notificationViewLocked(owner, source.ID, state)
				if err != nil {
					return nil, err
				}
				if source.ID == scion.WorkitemsSourceID {
					if sub, ok := notificationInspect[scion.Subscription](m, state); ok {
						v.Workspace = m.scionSubscriptionWorkspaceLocked(owner, sub)
					}
				}
				out = append(out, v)
			}
		}
	}

	return out, nil
}
func (m *roomManager) retiredNotificationViewsLocked(owner RoomIdentity) ([]notificationView, error) {
	out := []notificationView{}
	for _, state := range m.notifications.StatesLocked(owner) {
		meta := state.Metadata()
		if !meta.Retired {
			continue
		}
		v, err := m.notificationViewLocked(owner, meta.Key.Source, state)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (m *roomManager) servePlatformNotifications(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/platform/notifications" {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		m.mu.Lock()
		defer m.mu.Unlock()
		if q.Get("service_epoch") != m.epoch || !validText(q.Get("caller_id")) {
			writeAPIError(w, ErrIdentity)
			return
		}
		if err := m.store.check(false); err != nil {
			writeAPIError(w, err)
			return
		}
		views, err := m.notificationViewsLocked(RoomIdentity{RoomID: q.Get("room_id"), RoomInstance: q.Get("room_instance")})
		if err != nil {
			writeAPIError(w, err)
			return
		}
		retired, err := m.retiredNotificationViewsLocked(RoomIdentity{RoomID: q.Get("room_id"), RoomInstance: q.Get("room_instance")})
		if err != nil {
			writeAPIError(w, err)
			return
		}
		owner := RoomIdentity{RoomID: q.Get("room_id"), RoomInstance: q.Get("room_instance")}
		target, err := notificationQueryTarget(q, false)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		// A saved message can locate its original (including retired) source
		// by the full physical key. Never navigate by provider alone.
		sourceSelected := q.Has("subscription_id") || q.Has("provider") || q.Has("channel")
		if sourceSelected && (!validText(q.Get("subscription_id")) || !validText(q.Get("provider")) || !validText(q.Get("channel"))) {
			writeAPIError(w, ErrRequest)
			return
		}
		id := q.Get("platform_id")
		if target != nil {
			for _, v := range append(append([]notificationView{}, views...), retired...) {
				if (id == "" || v.PlatformID == id) && v.Target.ScopeKey() == target.ScopeKey() && v.Target != *target {
					writeAPIError(w, ErrIdentity)
					return
				}
			}
		}
		matches := func(v notificationView) bool {
			return (id == "" || v.PlatformID == id) && (target == nil || v.Target == *target) &&
				(!sourceSelected || v.SubscriptionID == q.Get("subscription_id") && v.Provider == q.Get("provider") && v.Channel == q.Get("channel"))
		}
		views = filterNotificationViews(views, matches)
		retired = filterNotificationViews(retired, matches)
		if sourceSelected && len(views)+len(retired) != 1 {
			writeAPIError(w, ErrIdentity)
			return
		}
		platformViews := []gitlabNotificationView{}
		for _, scope := range m.gitlabNotificationScopesLocked(owner) {
			if sourceSelected && (len(views) != 1 || views[0].PlatformID != scope.PlatformID || views[0].Target.ScopeKey() != scope.Target) {
				continue
			}
			if id != "" && scope.PlatformID != id || target != nil && scope.Target != target.ScopeKey() {
				continue
			}
			t := m.gitlabNotificationScopeTargetLocked(owner, scope)
			if target != nil && t != *target {
				writeAPIError(w, ErrIdentity)
				return
			}
			v, err := m.gitlabNotificationViewForTargetLocked(owner, scope.PlatformID, t)
			if err != nil {
				writeAPIError(w, err)
				return
			}
			platformViews = append(platformViews, v)
		}
		var single *gitlabNotificationView
		if len(platformViews) == 1 {
			single = &platformViews[0]
		}
		_ = json.NewEncoder(w).Encode(struct {
			Subscriptions   []notificationView       `json:"subscriptions"`
			Retired         []notificationView       `json:"retired_subscriptions"`
			GitLab          *gitlabNotificationView  `json:"gitlab,omitempty"`
			GitLabPlatforms []gitlabNotificationView `json:"gitlab_platforms"`
			LarkDefaults    lark.Config              `json:"lark_defaults"`
		}{views, retired, single, platformViews, m.defaultLarkConfig("")})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Workspace *struct {
			scionWorkspaceChoice
			OperationID string `json:"operation_id"`
		} `json:"workspace,omitempty"`
		ServiceEpoch string `json:"service_epoch"`
		RoomIdentity
		notification.SourceID
		SubscriptionID string               `json:"subscription_id"`
		Caller         Caller               `json:"caller"`
		Version        *uint64              `json:"subscription_version"`
		Target         *notification.Target `json:"target,omitempty"`
		Config         json.RawMessage      `json:"config,omitempty"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	if req.Version == nil {
		writeAPIError(w, configurationNotApplied(invalidField("subscription_version", "required observed subscription version; explicit 0 means absent")))
		return
	}
	// GitLab configuration and sync have one provider-level authority, including
	// before the first save. Per-source writes cannot split the common interval.
	selectedApp, selected := m.platformCatalog.NotificationApplication(req.SourceID)
	selectedSettings := selected && selectedApp.Settings != nil
	if !selectedSettings && req.SourceID != lark.MessagesSourceID && req.SourceID != scion.WorkitemsSourceID {
		writeAPIError(w, ErrRequest)
		return
	}
	key := notification.Key{Owner: req.RoomIdentity, Source: req.SourceID, SubscriptionID: req.SubscriptionID}
	if req.Workspace != nil && (req.SourceID != scion.WorkitemsSourceID || r.URL.Path != "/v1/platform/notifications/configure" || req.SubscriptionID != "" || *req.Version != 0 || !req.Workspace.Enabled) {
		writeAPIError(w, ErrRequest)
		return
	}
	var err error
	if r.URL.Path == "/v1/platform/notifications/configure" || r.URL.Path == "/v1/platform/notifications/verify" {
		if req.Target != nil || !notificationConfigHasTarget(req.Config) {
			writeAPIError(w, ErrRequest)
			return
		}
		if selectedSettings {
			if r.URL.Path != "/v1/platform/notifications/configure" {
				writeAPIError(w, ErrRequest)
				return
			}
			var next notification.State
			next, err = m.configureSelectedNotification(r.Context(), key, *req.Version, req.Config)
			if err == nil {
				key = next.Metadata().Key
			}
		} else if req.SourceID == scion.WorkitemsSourceID {
			var cfg scion.Config
			decoder := json.NewDecoder(bytes.NewReader(req.Config))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&cfg) != nil || decoder.Decode(new(any)) != io.EOF {
				writeAPIError(w, ErrRequest)
				return
			}
			if r.URL.Path == "/v1/platform/notifications/verify" {
				repo, e := m.verifyScionNotificationRepository(r.Context(), req.RoomIdentity, cfg)
				if e != nil {
					writeAPIError(w, e)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"repository": repo})
				return
			}
			if req.Workspace != nil {
				m.mu.Lock()
				e := m.reserveScionWorkspaceLocked(r.Context(), req.Workspace.OperationID, "", req.RoomIdentity, req.Caller.Author, cfg, req.Workspace.scionWorkspaceChoice)
				m.mu.Unlock()
				if e != nil {
					writeAPIError(w, e)
					return
				}
			}
			next, e := m.configureScionNotification(r.Context(), key, *req.Version, cfg)
			err = e
			if e == nil {
				key = next.Metadata().Key
				m.mu.Lock()
				m.startConnectNotificationsLocked()
				m.wakeConnectNotificationsLocked()
				m.mu.Unlock()
			} else if req.Workspace != nil {
				m.mu.Lock()
				if in, readErr := m.readScionWorkspaceIntentLocked(req.Workspace.OperationID); readErr == nil {
					in.Status, in.ErrorCode = "failed", "notification_unconfirmed"
					_ = m.saveScionWorkspaceIntentLocked(in)
				}
				m.mu.Unlock()
			}
		} else {
			if r.URL.Path != "/v1/platform/notifications/configure" {
				writeAPIError(w, ErrRequest)
				return
			}
			var cfg lark.Config
			decoder := json.NewDecoder(bytes.NewReader(req.Config))
			decoder.DisallowUnknownFields()
			if bytes.Equal(bytes.TrimSpace(req.Config), []byte("null")) || decoder.Decode(&cfg) != nil || decoder.Decode(new(any)) != io.EOF {
				writeAPIError(w, ErrRequest)
				return
			}
			var next lark.Subscription
			next, err = m.configureLarkNotification(r.Context(), key, *req.Version, cfg)
			if err == nil {
				key = next.Metadata().Key
			}
		}
	} else {
		if r.URL.Path != "/v1/platform/notifications/sync" {
			writeAPIError(w, ErrRequest)
			return
		}
		if len(req.Config) != 0 || req.SubscriptionID == "" {
			writeAPIError(w, ErrRequest)
			return
		}
		if req.Target == nil || req.Target.Mode == "" {
			writeAPIError(w, ErrRequest)
			return
		}
		if selectedSettings {
			err = m.syncSelectedNotification(r.Context(), key, *req.Version, *req.Target)
		} else if req.SourceID == scion.WorkitemsSourceID {
			err = m.syncScionSubscription(r.Context(), key, *req.Version, *req.Target)
		} else {
			err = m.syncLarkSubscription(r.Context(), key, *req.Version, *req.Target)
		}
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.notifications.StateLocked(key)
	if !ok {
		writeAPIError(w, ErrIdentity)
		return
	}
	view, err := m.notificationViewLocked(req.RoomIdentity, key.Source, state)
	if key.Source == scion.WorkitemsSourceID {
		if sub, ok := notificationInspect[scion.Subscription](m, state); ok {
			view.Workspace = m.scionSubscriptionWorkspaceLocked(req.RoomIdentity, sub)
		}
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(view)
}

// A single-settings request must explicitly select a destination. Only the
// summary endpoint permits an absent target, meaning all saved scopes.
func notificationQueryTarget(q url.Values, required bool) (*notification.Target, error) {
	mode, present := q["target_mode"]
	if !present {
		if required || q.Has("agent_id") || q.Has("membership_id") || q.Has("inbox_id") {
			return nil, ErrRequest
		}
		return nil, nil
	}
	if len(mode) != 1 || mode[0] == "" || len(q["agent_id"]) > 1 || len(q["membership_id"]) > 1 || len(q["inbox_id"]) > 1 {
		return nil, ErrRequest
	}
	target, err := (notification.Target{Mode: mode[0], InboxID: q.Get("inbox_id"), AgentID: q.Get("agent_id"), MembershipID: q.Get("membership_id")}).Normalize()
	if err != nil {
		return nil, notificationRoomError(err)
	}
	return &target, nil
}
func notificationConfigHasTarget(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	var target notification.Target
	data, ok := fields["target"]
	return ok && !bytes.Equal(bytes.TrimSpace(data), []byte("null")) && json.Unmarshal(data, &target) == nil && target.Mode != "" && target.Valid()
}
func filterNotificationViews(views []notificationView, matches func(notificationView) bool) []notificationView {
	out := []notificationView{}
	for _, v := range views {
		if matches(v) {
			out = append(out, v)
		}
	}
	return out
}
func (m *roomManager) setNotificationTargetViewLocked(v *notificationView, target notification.Target) {
	v.Target = target
	if target.Mode == "shared_inbox" {
		svc, _ := m.runtimeServiceLocked(v.RoomIdentity)
		active := false
		if svc == nil || svc.closing.Load() || svc.restarting.Load() {
			v.TargetErrorCode = "target_unavailable"
			v.RuntimePaused = true
			return
		}
		if svc != nil {
			if p := svc.store.sharedHandle.Load(); p != nil {
				for _, g := range p.view.Load().root.Grants {
					if g.Status == "active" {
						active = true
					}
				}
			}
		}
		if !active {
			v.TargetErrorCode = "no_recipients"
			v.RuntimePaused = true
			return
		}
	}
	if err := m.checkNotificationTargetLocked(context.Background(), v.RoomIdentity, target); err != nil {
		v.TargetErrorCode = "target_unavailable"
		if errors.Is(err, ErrIdentity) {
			v.TargetErrorCode = "target_removed"
		}
		v.RuntimePaused = true
	}
}
