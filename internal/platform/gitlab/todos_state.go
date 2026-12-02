package gitlab

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/go-aie/teamx/internal/platform/gitlab/settings"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// TodosBinding is account evidence, never a token. The credential stamp remains
// durable so a restart cannot silently adopt a rotated or re-resolved credential.
type TodosBinding = settings.TodosBinding

// Scope adds the current metadata revision without persisting it as identity.
type TodosQueryScope = settings.TodosQueryScope

type TodosFilter = settings.TodosFilter
type TodosConfig = settings.TodosConfig

func NormalizeTodosConfig(c TodosConfig) (TodosConfig, error) {
	return settings.NormalizeTodosConfig(c)
}
func NormalizeTodosFilter(f TodosFilter) (TodosFilter, error) {
	return settings.NormalizeTodosFilter(f)
}

type TodosFilterRevision struct {
	Since  time.Time   `json:"since"`
	Filter TodosFilter `json:"filter"`
}
type TodosObservation struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Reason    string    `json:"reason"`
}
type TodosInboxEntry struct {
	Route notification.Route `json:"route,omitzero"`
	platform.RoomIdentity
	SubscriptionID string    `json:"subscription_id"`
	DeliveryID     string    `json:"delivery_id"`
	Todo           Todo      `json:"todo"`
	ReceivedAt     time.Time `json:"received_at"`
}

// These are diagnostic offset checkpoints, not stable cursors. A new runner,
// a failed request or an explicit sync restarts pending and done from page one.
type TodosScan = settings.TodosScan
type TodosState struct {
	platform.RoomIdentity
	SubscriptionID      string                      `json:"subscription_id"`
	SubscriptionVersion uint64                      `json:"subscription_version"`
	Retired             bool                        `json:"retired"`
	Binding             TodosBinding                `json:"binding"`
	Config              TodosConfig                 `json:"config"`
	Baseline            time.Time                   `json:"baseline"`
	Filters             []TodosFilterRevision       `json:"filters"`
	Observed            map[string]TodosObservation `json:"observed"`
	Inbox               map[string]TodosInboxEntry  `json:"inbox"`
	DeliveredObjects    map[string]Todo             `json:"delivered_objects,omitempty"`
	Scan                *TodosScan                  `json:"scan,omitempty"`
	LastCheck           time.Time                   `json:"last_check"`
	LastFull            time.Time                   `json:"last_full"`
	notification.RuntimeState
}

func TodosKey(b TodosBinding, id int64) string {
	return b.URL + "|" + strconv.FormatInt(b.UserID, 10) + "|" + strconv.FormatInt(id, 10)
}
func cloneTodosFilter(f TodosFilter) TodosFilter {
	return TodosFilter{Reasons: slices.Clone(f.Reasons), Types: slices.Clone(f.Types)}
}
func (s TodosState) Clone() TodosState {
	next := s
	next.Config.Filter = cloneTodosFilter(s.Config.Filter)
	next.Filters = append([]TodosFilterRevision(nil), s.Filters...)
	for i := range next.Filters {
		next.Filters[i].Filter = cloneTodosFilter(next.Filters[i].Filter)
	}
	if s.Scan != nil {
		scan := *s.Scan
		next.Scan = &scan
	}
	next.Observed = maps.Clone(s.Observed)
	next.Inbox = maps.Clone(s.Inbox)
	next.DeliveredObjects = maps.Clone(s.DeliveredObjects)
	for key, t := range next.DeliveredObjects {
		if t.Actor != nil {
			v := *t.Actor
			t.Actor = &v
		}
		if t.TargetAuthor != nil {
			v := *t.TargetAuthor
			t.TargetAuthor = &v
		}
		next.DeliveredObjects[key] = t
	}
	for key, entry := range next.Inbox {
		if entry.Todo.Actor != nil {
			actor := *entry.Todo.Actor
			entry.Todo.Actor = &actor
		}
		if entry.Todo.TargetAuthor != nil {
			author := *entry.Todo.TargetAuthor
			entry.Todo.TargetAuthor = &author
		}
		next.Inbox[key] = entry
	}
	return next
}
func (s TodosState) Validate(owner platform.RoomIdentity) error {
	if !s.Config.BackfillStart.IsZero() && !s.Baseline.Equal(s.Config.BackfillStart) {
		return notification.ErrInvalid
	}
	cfg, err := NormalizeTodosConfig(s.Config)
	if err != nil || !reflect.DeepEqual(cfg, s.Config) || s.RoomIdentity != owner || !validRestartID(s.SubscriptionID) || s.SubscriptionVersion == 0 || !s.Binding.Valid() || cfg.PlatformID != s.Binding.PlatformID || s.Baseline.IsZero() || s.Retired && cfg.Enabled || s.RuntimeState.Validate(cfg.Enabled) != nil || s.Observed == nil || s.Inbox == nil || len(s.Observed) > 100000 || len(s.Inbox) > 10000 || len(s.Filters) == 0 || len(s.Filters) > 256 || !s.Filters[0].Since.Equal(s.Baseline) {
		return notification.ErrInvalid
	}
	for i, f := range s.Filters {
		c, e := NormalizeTodosFilter(f.Filter)
		if e != nil || !reflect.DeepEqual(c, f.Filter) || i > 0 && f.Since.Before(s.Filters[i-1].Since) {
			return notification.ErrInvalid
		}
	}
	last := s.Filters[len(s.Filters)-1]
	if !reflect.DeepEqual(last.Filter, cfg.Filter) {
		return notification.ErrInvalid
	}
	if !s.LastCheck.IsZero() && s.LastCheck.Before(s.Baseline) || !s.LastFull.IsZero() && (s.LastFull.Before(s.Baseline) || s.LastCheck.Before(s.LastFull)) {
		return notification.ErrInvalid
	}
	if s.Scan != nil && (s.Scan.StartedAt.Before(s.Baseline) || (s.Scan.State != "pending" && s.Scan.State != "done") || s.Scan.NextPage < 1 || s.Scan.NextPage > 10000 || s.Scan.Pages < 0 || s.Scan.Pages > 20000 || s.Scan.Bytes < 0 || s.Scan.Bytes > 20000*int64(maxTodoOutput) || s.LastFull.After(s.Scan.StartedAt)) {
		return notification.ErrInvalid
	}
	for key, o := range s.Observed {
		if key != TodosKey(s.Binding, o.ID) || o.ID <= 0 || o.CreatedAt.Before(s.Baseline) || !slices.Contains([]string{"accepted", "reason", "type", "no_project", "unsupported_target", "target_unavailable", "untrusted_url"}, o.Reason) {
			return notification.ErrInvalid
		}
	}
	for key, e := range s.Inbox {
		o, ok := s.Observed[key]
		if !ok || !e.Route.Valid(s.SubscriptionVersion) || o.Reason != "accepted" || e.RoomIdentity != owner || e.SubscriptionID != s.SubscriptionID || e.DeliveryID != notification.DeliveryID(s.Metadata().Key, key) || e.Todo.ID != o.ID || !e.Todo.CreatedAt.Equal(o.CreatedAt) || e.ReceivedAt.Before(s.Baseline) || (e.Todo.State != "pending" && e.Todo.State != "done") || e.Todo.SkipReason != "" || !validTodo(e.Todo, s.Binding.URL, s.Binding.UserID, TodoQuery{State: e.Todo.State}) {
			return notification.ErrInvalid
		}
	}
	if len(s.DeliveredObjects) > 100000 {
		return notification.ErrInvalid
	}
	for key, t := range s.DeliveredObjects {
		o, ok := s.Observed[key]
		if !ok || o.Reason != "accepted" || key != TodosKey(s.Binding, t.ID) || o.ID != t.ID || !t.CreatedAt.Equal(o.CreatedAt) || !validTodo(t, s.Binding.URL, s.Binding.UserID, TodoQuery{State: t.State}) {
			return notification.ErrInvalid
		}
	}
	return nil
}
func (s TodosState) Reason(t Todo) string {
	if t.CreatedAt.Before(s.Baseline) {
		return "before_baseline"
	}
	if t.SkipReason != "" {
		return t.SkipReason
	}
	f := s.Filters[0]
	for _, r := range s.Filters {
		if r.Since.After(t.CreatedAt) {
			break
		}
		f = r
	}
	if !slices.Contains(f.Filter.Reasons, t.Reason) {
		return "reason"
	}
	if !slices.Contains(f.Filter.Types, t.Kind) {
		return "type"
	}
	return "accepted"
}
func (s *TodosState) Accept(todos []Todo, now time.Time) {
	for _, todo := range todos {
		if notification.Expired(todo.CreatedAt, s.ExpiredBefore) {
			continue
		}
		key := TodosKey(s.Binding, todo.ID)
		if _, known := s.Observed[key]; known || todo.CreatedAt.Before(s.Baseline) {
			continue
		}
		reason := s.Reason(todo)
		s.Observed[key] = TodosObservation{todo.ID, todo.CreatedAt, reason}
		s.Metrics.NewItems++
		if reason == "accepted" {
			s.Inbox[key] = TodosInboxEntry{Route: notification.Route{Target: s.Config.Target, Version: s.SubscriptionVersion}, RoomIdentity: s.RoomIdentity, SubscriptionID: s.SubscriptionID, DeliveryID: notification.DeliveryID(s.Metadata().Key, key), Todo: todo, ReceivedAt: now}
		}
	}
}
func (s TodosState) Metadata() notification.Metadata {
	return notification.Metadata{Target: s.Config.Target, Key: notification.Key{Owner: s.RoomIdentity, Source: TodosSourceID, SubscriptionID: s.SubscriptionID}, Version: s.SubscriptionVersion, Enabled: s.Config.Enabled, Retired: s.Retired, PlatformID: s.Binding.PlatformID, Observed: len(s.Observed), Pending: len(s.Inbox), DeliveryError: s.DeliveryErrorCode}
}
func (s TodosState) CloneState() notification.State { return s.Clone() }
func (s TodosState) PendingItems() []notification.Item {
	items := make([]notification.Item, 0, len(s.Inbox))
	for key, e := range s.Inbox {
		items = append(items, notification.Item{Route: e.Route, Key: key, DeliveryID: e.Route.DeliveryID(e.DeliveryID), CreatedAt: e.Todo.CreatedAt, Order: fmt.Sprintf("%020d", e.Todo.ID)})
	}
	return items
}
func (s TodosState) Notification(key string) (notification.Item, bool) {
	e, ok := s.Inbox[key]
	if !ok {
		return notification.Item{}, false
	}
	return TodosMessage(s, e), true
}
func (s TodosState) Acknowledge(key string) notification.State {
	next := s.Clone()
	if entry, ok := next.Inbox[key]; ok {
		if next.DeliveredObjects == nil {
			next.DeliveredObjects = map[string]Todo{}
		}
		next.DeliveredObjects[key] = entry.Todo
	}
	delete(next.Inbox, key)
	next.RuntimeState.ResumeCapacity()
	next.DeliveryErrorCode = ""
	return next
}
func (s TodosState) WithDeliveryError(code string) notification.State {
	next := s.Clone()
	next.DeliveryErrorCode = code
	return next
}
func (s TodosState) InvalidateCredential() (notification.State, error) {
	next := s.Clone()
	if next.SubscriptionVersion == ^uint64(0) {
		return nil, notification.ErrCapacity
	}
	next.SubscriptionVersion++
	next.RuntimeState.InvalidateCredential(next.Config.Enabled)
	next.Scan = nil
	return next, nil
}
func (s TodosState) ScopeFailed(err error) notification.State {
	next := s.Clone()
	if next.Config.Enabled {
		next.RuntimeState.ScopeFailed(err)
	}
	return next
}

func (s TodosState) NotificationOwner() platform.RoomIdentity { return s.RoomIdentity }
