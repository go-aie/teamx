package platforms

import (
	"encoding/json"
	"flag"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"time"
)

// NotificationGroup preserves the existing coupled desired-settings transaction.
// Native configuration is opaque to its one Room writer. Channels still publish
// through the existing notification.Manager, and share this accepted revision.
// It is optional; independent sources keep their existing Settings path.
type NotificationGroup struct {
	// SelectionPatch is a pure CLI adapter to the original member request.
	SelectionPatch                                    func(SelectionEvidence) (json.RawMessage, error)
	ConfigureMemberFlags                              func(*flag.FlagSet) func() json.RawMessage
	Provider, File, Path, ViewKey, ListKey, MemberKey string
	Upgrade                                           func(platform.RoomIdentity, json.RawMessage, []notification.State) (json.RawMessage, error)
	Generation                                        func(notification.State) (string, error)
	ValidateMemberInput                               func(json.RawMessage) bool
	ValidateMemberProject                             func(*json.RawMessage, int64, string) bool

	Schema          int
	Channels        []string
	Decode          func(json.RawMessage) (NotificationGroupConfig, error)
	Normalize       func(NotificationGroupConfig) (NotificationGroupConfig, error)
	Defaults        func(string, notification.Target) NotificationGroupConfig
	ValidateSources func(NotificationGroupConfig) error
	Prepare         func(NotificationGroupConfig, string) (NotificationGroupConfig, error)
	Channel         func(NotificationGroupConfig, string) (any, error)
	ChannelEnabled  func(NotificationGroupConfig, string) bool
	ConfigApplied   func(NotificationGroupConfig, notification.State) bool
	AccountApplied  func(notification.State, registry.Account) bool
	Legacy          func(string, notification.Target, []notification.State) (NotificationGroupConfig, bool, error)
	Backfill        func(notification.State) (int, time.Time, time.Time)
	MemberPatch     func(json.RawMessage) (any, error)
}

type NotificationGroupConfig = NotificationConfig

type NotificationConfig struct {
	Enabled         bool                `json:"enabled"`
	PlatformID      string              `json:"platform_id"`
	Target          notification.Target `json:"target"`
	BackfillSeconds int                 `json:"backfill_seconds,omitempty"`
	BackfillStart   time.Time           `json:"backfill_start,omitzero"`
	// Native holds only the selected codec's JSON. Common fields are projected
	// above for the original owner gates and overlaid when native code decodes it.
	Native json.RawMessage `json:"-"`
}

func (c NotificationConfig) MarshalJSON() ([]byte, error) {
	type header NotificationConfig
	b, err := json.Marshal(header(c))
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if len(c.Native) != 0 {
		if err = json.Unmarshal(c.Native, &fields); err != nil {
			return nil, err
		}
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	// Delete omitted history fields too; otherwise a frozen relative baseline
	// could survive an explicit transition to an absolute reception start.
	for _, key := range []string{"enabled", "platform_id", "target", "backfill_seconds", "backfill_start"} {
		delete(fields, key)
	}
	var common map[string]json.RawMessage
	if err = json.Unmarshal(b, &common); err != nil {
		return nil, err
	}
	for k, v := range common {
		fields[k] = v
	}
	return json.Marshal(fields)
}
func (c *NotificationConfig) UnmarshalJSON(b []byte) error {
	type header NotificationConfig
	var h header
	if err := json.Unmarshal(b, &h); err != nil {
		return err
	}
	*c = NotificationConfig(h)
	// Native contains only provider-owned fields. Common fields may be updated
	// by the original writer before saving; retaining a second copy here would
	// make the returned observation differ from its saved/reopened receipt.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	for _, key := range []string{"enabled", "platform_id", "target", "backfill_seconds", "backfill_start"} {
		delete(fields, key)
	}
	native, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	c.Native = native
	return nil
}
func ProjectNotificationGroupConfig(value any) (NotificationGroupConfig, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return NotificationGroupConfig{}, err
	}
	var c NotificationGroupConfig
	err = json.Unmarshal(b, &c)
	return c, err
}

// ChannelConfiguration supplies native planning around the same account and
// subscription owner. Prepare performs no I/O. Project verification is an
// existing admitted Call requested by a concrete native plan, never raw HTTP.
type ChannelConfiguration struct {
	Defaults              func(notification.Target) any
	RequireInitialAccount bool
	Normalize             func(any, notification.State) (any, NotificationConfigHeader, error)
	Prepare               func(any, notification.State, registry.Account) (ChannelPlan, error)
	Verified              func(ChannelPlan, int64) (ChannelPlan, error)
	WithBackfill          func(any, int, time.Time) any
	BindingMatches        func(notification.State, registry.Account) bool
	ScopeFailed           func(notification.State, error) notification.State
	ReconfigureOnSync     bool
}
type ChannelPlan struct {
	Config, Evidence           any
	Project                    *platform.ProjectBinding
	VerifyProject, Replacement bool
}

func (c *Catalog) NotificationGroup(provider string) *NotificationGroup {
	for _, d := range c.Definitions() {
		if d.Type.Provider == provider {
			return d.NotificationGroup
		}
	}
	return nil
}
func (c *Catalog) NotificationGroupRoute(path string) *NotificationGroup {
	for _, d := range c.Definitions() {
		if g := d.NotificationGroup; g != nil && (path == g.Path || path == g.Path+"/configure" || path == g.Path+"/sync") {
			return g
		}
	}
	return nil
}
