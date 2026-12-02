package settings

import (
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// EventsSubscription is a fixed observation for configuration admission, not persisted state.
type EventsSubscription struct {
	notification.State `json:"-"`
	platform.RoomIdentity
	SubscriptionID      string
	SubscriptionVersion uint64
	Baseline            time.Time
	notification.RuntimeState
	Binding   platform.ProjectBinding
	Config    EventsConfig
	UserID    int64
	Username  string
	Retired   bool
	ProjectID int64
}

func (s EventsSubscription) NativeState() notification.State { return s.State }

// TodosSubscription is a fixed observation for configuration admission, not persisted state.
type TodosSubscription struct {
	notification.State `json:"-"`
	platform.RoomIdentity
	SubscriptionID      string
	SubscriptionVersion uint64
	Baseline            time.Time
	notification.RuntimeState
	Binding TodosBinding
	Config  TodosConfig
	Retired bool
}

func (s TodosSubscription) NativeState() notification.State { return s.State }

var EventsSourceID = notification.SourceID{Provider: "gitlab", Channel: "events"}

var TodosSourceID = notification.SourceID{Provider: "gitlab", Channel: "todos"}

type TodosState = TodosSubscription

func (s EventsSubscription) QueryPaused() bool { return s.State.QueryPaused() }

func (s TodosSubscription) QueryPaused() bool { return s.State.QueryPaused() }

func (s EventsSubscription) Validate(owner platform.RoomIdentity) error {
	return s.State.Validate(owner)
}
func (s EventsSubscription) InvalidateCredential() (notification.State, error) {
	return s.State.InvalidateCredential()
}
func (s EventsSubscription) ScopeFailed(err error) notification.State {
	return s.State.ScopeFailed(err)
}

func (s TodosSubscription) Validate(owner platform.RoomIdentity) error {
	return s.State.Validate(owner)
}
func (s TodosSubscription) InvalidateCredential() (notification.State, error) {
	return s.State.InvalidateCredential()
}
func (s TodosSubscription) ScopeFailed(err error) notification.State { return s.State.ScopeFailed(err) }

type TodosQueryScope struct {
	Binding         TodosBinding `json:"binding"`
	PlatformVersion uint64       `json:"platform_version"`
}
