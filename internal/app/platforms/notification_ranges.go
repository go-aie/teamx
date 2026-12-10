package platforms

import (
	"encoding/json"
	"flag"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"time"
)

// RangeNotification preserves the existing conversation-range configuration
// family and its legacy member grammar. Native schema and evidence never become
// a general form language or a second notification writer.
type RangeNotification struct {
	// SelectionPatch projects a confirmed group choice into the existing member
	// patch. The CLI supplies an explicit add/replace intent; no binding is saved.
	SelectionPatch func(SelectionEvidence, string) (json.RawMessage, error)
	ConfigKey      string
	Normalize      func(NotificationConfig) (NotificationConfig, error)
	Defaults       func(string, int) NotificationConfig
	Observe        func(notification.State) (RangeObservation, bool)
	MemberPatch    func(json.RawMessage) (any, error)
	ValidPatch     func(json.RawMessage) bool
	ValidInput     func(string, json.RawMessage) bool
	Verifications  func(json.RawMessage) []DirectoryVerification
	Unchanged      func(*NotificationConfig, json.RawMessage, NotificationConfig) bool
	ConfigureFlags func(*flag.FlagSet) func() json.RawMessage
}
type RangeObservation struct {
	notification.State `json:"-"`
	platform.RoomIdentity
	SubscriptionID      string
	SubscriptionVersion uint64
	Baseline            time.Time
	notification.RuntimeState
	Binding notification.AccountBinding
	Config  NotificationConfig
	Retired bool
}

func (s RangeObservation) NativeState() notification.State        { return s.State }
func (s RangeObservation) QueryPaused() bool                      { return s.State.QueryPaused() }
func (s RangeObservation) Validate(o platform.RoomIdentity) error { return s.State.Validate(o) }
func (s RangeObservation) InvalidateCredential() (notification.State, error) {
	return s.State.InvalidateCredential()
}
func (s RangeObservation) ScopeFailed(e error) notification.State { return s.State.ScopeFailed(e) }
