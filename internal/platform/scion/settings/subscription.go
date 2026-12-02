package settings

import (
	"context"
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
	Binding    Binding
	Config     Config
	Repository RepositoryEvidence
}

func (s Subscription) NativeState() notification.State { return s.State }

var WorkitemsSourceID = notification.SourceID{Provider: "scion", Channel: "workitems"}

func (s Subscription) QueryPaused() bool { return s.State.QueryPaused() }

type QueryScope struct {
	Binding         Binding               `json:"binding"`
	Profile         platform.CLIProfile   `json:"profile"`
	PlatformVersion uint64                `json:"platform_version"`
	Owner           platform.RoomIdentity `json:"owner"`
	SubscriptionID  string                `json:"subscription_id"`
	Target          notification.Target   `json:"target"`
}

// NativeExecute is bounded, account-pinned transport supplied by the application.
type NativeExecute func(context.Context, QueryScope, ...string) ([]byte, error)

func (s Subscription) Validate(owner platform.RoomIdentity) error { return s.State.Validate(owner) }
func (s Subscription) InvalidateCredential() (notification.State, error) {
	return s.State.InvalidateCredential()
}
func (s Subscription) ScopeFailed(err error) notification.State { return s.State.ScopeFailed(err) }
