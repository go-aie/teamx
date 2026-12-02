package settings

import (
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// Subscription is a fixed observation for configuration admission, not persisted state.
type Subscription struct {
	notification.State `json:"-"`
	platform.RoomIdentity
	SubscriptionID      string
	SubscriptionVersion uint64
	Baseline            time.Time
	notification.RuntimeState
	Binding Binding
	Config  Config
	Retired bool
}

func (s Subscription) NativeState() notification.State { return s.State }

var MessagesSourceID = notification.SourceID{Provider: "lark", Channel: "messages"}

const SearchSchema = 4

func DefaultSearchConfig(id string) Config {
	c := DefaultConfig(id)
	c.Groups = GroupConfig{Enabled: true, Scope: "all", MessageMode: "mentions", AtMe: true, AtAll: true}
	return c
}

func (s Subscription) QueryPaused() bool { return s.State.QueryPaused() }

func (s Subscription) Validate(owner platform.RoomIdentity) error { return s.State.Validate(owner) }
func (s Subscription) InvalidateCredential() (notification.State, error) {
	return s.State.InvalidateCredential()
}
func (s Subscription) ScopeFailed(err error) notification.State { return s.State.ScopeFailed(err) }
