package platforms

import (
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/url"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/workspace"
)

// NotificationApplication supplies pure native transformations. The original
// subscription owner admits, versions, persists and drains every candidate.
// Inspect returns a provider-owned, nonpersistent observation, never a writer.
type NotificationApplication struct {
	ValidSelectionReceipt func(SelectionEvidence, notification.Target, any, string) bool
	// SelectionConfig is a pure adapter from a confirmed native selection.
	SelectionConfig      func(SelectionEvidence, notification.Target) (NotificationSelectionConfig, error)
	Range                *RangeNotification
	ChannelConfiguration *ChannelConfiguration
	// LegacyMember preserves Scion's existing schema-4 member protocol, including
	// current flags and receipt recovery. New sources use Settings/MemberConfig;
	// they do not acquire this compatibility shape merely by using repositories.
	LegacyMember                      *RepositoryMemberApplication
	Settings                          *NotificationSettings
	MemberConfig                      func(NotificationMemberRequest) (NotificationMemberResult, error)
	NeedsRecovery                     func(notification.State, bool) bool
	RecoveryAtomic, RecoveryAdmission bool
	RecoveryIgnoreCredentialError     bool
	Sync                              func(notification.State) (notification.State, bool, error)
	ReadRepository                    func(context.Context, NotificationExecution, NotificationAccess, string) (any, error)
	Inspect                           func(notification.State) (any, bool)
	Configure                         func(platform.RoomIdentity, notification.State, registry.Account, any, any, time.Time, int) (notification.State, error)
	Retire                            func(notification.State) (notification.State, error)
	Recover                           func(notification.State, registry.Account, time.Time, bool, int) (notification.State, error)
	View                              func(platform.RoomIdentity, notification.State, time.Time, notification.ExpiryPolicy, int) NotificationView
	Summary                           func(notification.State, time.Time) NotificationSummary
}

// RepositoryMemberApplication is the adapter for the existing member wire
// protocol. It is not a general repository notification configuration model.
type RepositoryMemberApplication struct {
	// SelectionPatch only projects a confirmed repository choice into the old
	// patch. It creates no server-side selection binding or application state.
	SelectionPatch func(SelectionEvidence) (*notification.RepositoryPatch, error)
	Schema         int
	ValidPatch     func(notification.RepositoryPatch) bool
	ValidReceipt   func(RepositoryMemberReceipt) bool
	CheckBinding   func(notification.State, registry.Account) (bool, error)
	ConfigureFlags func(*flag.FlagSet) func() *notification.RepositoryPatch
}
type RepositoryMemberReceipt struct {
	Schema               int
	Kind, PlatformID     string
	Target               notification.Target
	Config               *notification.RepositoryConfig
	Patch                *notification.RepositoryPatch
	PureToggle           bool
	Enabled              *bool
	Status, ResultStatus string
	ResultVersion        uint64
	Forbidden            bool
}

// NotificationSettings admits a single independently configured source through
// the normal settings/member routes. Decode is strict and pure; ConfigHeader
// extracts only the common admission fields from the provider's typed value.
// Coupled sources (GitLab) retain their existing configuration authority.
type NotificationSettings struct {
	// Repository configuration preserves native evidence across updates. Only
	// the initial save performs I/O; Prepare is pure and runs under the owner gate.
	Repository *NotificationRepositorySettings

	Decode       func(json.RawMessage) (any, error)
	ConfigHeader func(any) (NotificationConfigHeader, error)
	Defaults     func(string, notification.Target) any
	// Polling is an optional fixed enabled/interval editor, not a form schema.
	Polling *NotificationPollingSettings
}
type NotificationRepositorySettings struct {
	Workspace         *NotificationRepositoryWorkspace
	Prepare           func(notification.State, registry.Account, any) (any, any, error)
	Name              func(any) string
	ReconfigureOnSync bool
}

// The host owns existing intent records and Workspace operations. The selected
// application only interprets repository identity and constructs native targets.
// Lookup uses the admitted SourceID. Each provider owns one intent directory;
// all contributions share the original single Room Workspace operation owner.
// This does not define a shared authorization workflow.
type NotificationRepositoryWorkspace struct {
	Directory, RetryPath, SelectionKind string
	ValidBinding                        func(notification.AccountBinding) bool
	NormalizeRepository                 func(string, string) (string, error)
	Observe                             func(notification.State) (RepositoryWorkspaceObservation, bool)
	SelectionConfig                     func(SelectionInput, SelectionDraft, notification.Target) (notification.RepositoryConfig, error)
	SelectionEvidence                   func(SelectionDraft) any
	Target                              func(registry.Account, string) (workspace.Source, platform.ProjectBinding)
}
type RepositoryWorkspaceObservation struct {
	Binding    notification.AccountBinding
	Config     notification.RepositoryConfig
	Repository any
}
type NotificationConfigHeader struct {
	PlatformID string
	Target     notification.Target
	Enabled    bool
}
type NotificationPollingSettings struct {
	Label                    string `json:"label"`
	Channel                  string `json:"channel"`
	MinInterval, MaxInterval int    `json:"-"`
}

// NotificationExecution is the existing admitted transport. Native scope is
// decoded by its source before requesting an exact account/target access.
type NotificationExecution struct {
	Runtime ConnectionRuntime
	Read    func(context.Context, NotificationAccess, string, url.Values, http.Header, int64) (SelectionHTTPResponse, error)
	Execute func(context.Context, NotificationAccess, ...string) ([]byte, error)
}
type NotificationAccess struct {
	Project *platform.ProjectBinding
	Key     notification.Key
	Version uint64
	Target  notification.Target
	Account notification.Account
}

// NotificationView contains the existing public diagnostics fields. Optional
// provider values are locally constructed by the selected implementation.
type NotificationView struct {
	Workspace       *NotificationWorkspaceLink `json:"workspace,omitempty"`
	PlatformID      string                     `json:"platform_id,omitempty"`
	Target          notification.Target        `json:"target"`
	TargetErrorCode string                     `json:"target_error_code,omitempty"`
	RuntimePaused   bool                       `json:"runtime_paused"`
	Account         platform.AccountIdentity   `json:"account,omitzero"`
	Scion           any                        `json:"scion,omitempty"`
	Lark            any                        `json:"lark,omitempty"`
	platform.RoomIdentity
	notification.SourceID
	SubscriptionID    string                   `json:"subscription_id"`
	Available         bool                     `json:"available"`
	Version           uint64                   `json:"subscription_version"`
	Config            any                      `json:"config"`
	Status            string                   `json:"status"`
	Pending           int                      `json:"pending"`
	LastCheck         time.Time                `json:"last_check,omitzero"`
	LastFull          time.Time                `json:"last_full,omitzero"`
	EffectiveAfter    time.Time                `json:"effective_after,omitzero"`
	Baseline          time.Time                `json:"baseline,omitzero"`
	RetryAt           time.Time                `json:"retry_at,omitzero"`
	ErrorCode         string                   `json:"error_code,omitempty"`
	DeliveryErrorCode string                   `json:"delivery_error_code,omitempty"`
	Gap               any                      `json:"gap,omitempty"`
	Metrics           notification.Metrics     `json:"metrics"`
	RecipientID       int64                    `json:"recipient_id,omitempty"`
	Username          string                   `json:"username,omitempty"`
	Instance          string                   `json:"instance,omitempty"`
	Retired           bool                     `json:"retired,omitempty"`
	Scan              any                      `json:"scan,omitempty"`
	Progress          any                      `json:"progress,omitempty"`
	Skipped           map[string]int           `json:"skipped,omitempty"`
	Project           *platform.ProjectBinding `json:"project,omitempty"`
}

type NotificationSummary struct {
	Target                               notification.Target
	Version                              uint64
	Enabled, Retired                     bool
	PlatformID                           string
	Pending                              int
	Status, Error, DeliveryError         string
	Gap                                  string
	BranchErrors                         [4]string
	FailedChats, UnlistedChats, GapChats int
}

func NotificationBaseSummary(state notification.State, r notification.RuntimeState) NotificationSummary {
	meta := state.Metadata()
	return NotificationSummary{Target: meta.Target, Version: meta.Version, Enabled: meta.Enabled, Retired: meta.Retired, PlatformID: meta.PlatformID, Pending: meta.Pending, DeliveryError: meta.DeliveryError, Status: r.Status, Error: r.ErrorCode}
}

// NotificationNative unwraps an ephemeral observation before the one durable
// state writer is called. Observations must never become a second disk format.
func NotificationNative(s notification.State) notification.State {
	if s == nil || reflect.ValueOf(s).Kind() == reflect.Pointer && reflect.ValueOf(s).IsNil() {
		return nil
	}
	if v, ok := s.(interface{ NativeState() notification.State }); ok {
		return v.NativeState()
	}
	// Existing observation entrypoints also accept pointers to immutable native
	// value states. Keep the provider callback's value representation consistent.
	value := reflect.ValueOf(s)
	if value.Kind() == reflect.Pointer {
		if native, ok := value.Elem().Interface().(notification.State); ok {
			return native
		}
	}
	return s
}
func (c *Catalog) NotificationApplication(id notification.SourceID) (NotificationApplication, bool) {
	if c != nil {
		for _, d := range c.definitions {
			for _, s := range d.Sources {
				if s.ID == id && s.Application != nil {
					return cloneNotificationApplication(*s.Application), true
				}
			}
		}
	}
	return NotificationApplication{}, false
}

type NotificationWorkspaceLink struct {
	OperationID string `json:"operation_id"`
	Status      string `json:"status"`
	ErrorCode   string `json:"error_code,omitempty"`
}

// ProjectNotificationHost resolves an already admitted saved project, including
// legacy subscriptions whose account header predates recipient IDs.
type ProjectNotificationHost interface {
	notification.RuntimeHost
	ProjectAccount(platform.RoomIdentity, platform.ProjectBinding) (notification.Account, error)
}

// NotificationMemberRequest contains the admitted member's current settings and
// a provider-owned typed patch. It carries no repository, writer or manager.
type NotificationSelectionConfig struct {
	Config         any
	SubscriptionID string
	Version        uint64
}

type NotificationMemberRequest struct {
	Selection                                       *SelectionEvidence
	NotificationEnabled                             *bool
	PlatformID                                      string
	Target                                          notification.Target
	Account                                         registry.Account
	Config, Patch                                   any
	Now                                             time.Time
	Schema                                          int
	PureToggle, HasConfiguration, Applying, Pending bool
}
type NotificationMemberResult struct {
	Config any
	// Preserved records the ordinary completed receipt without reconfiguring an
	// existing subscription when the normalized complete configuration is equal.
	Preserved bool
}

type NotificationCurrentHost interface {
	CheckCurrent(platform.RoomIdentity, string, notification.Target) error
}

func cloneNotificationApplication(a NotificationApplication) NotificationApplication {
	if a.Range != nil {
		v := *a.Range
		a.Range = &v
	}
	if a.ChannelConfiguration != nil {
		v := *a.ChannelConfiguration
		a.ChannelConfiguration = &v
	}
	if a.LegacyMember != nil {
		m := *a.LegacyMember
		a.LegacyMember = &m
	}
	if a.Settings != nil {
		s := *a.Settings
		if s.Repository != nil {
			r := *s.Repository
			if r.Workspace != nil {
				w := *r.Workspace
				r.Workspace = &w
			}
			s.Repository = &r
		}
		if s.Polling != nil {
			p := *s.Polling
			s.Polling = &p
		}
		a.Settings = &s
	}
	return a
}

// NotificationWorkspace returns only the contribution belonging to this source.
func (c *Catalog) NotificationWorkspace(id notification.SourceID) (*NotificationRepositoryWorkspace, bool) {
	a, ok := c.NotificationApplication(id)
	if !ok || a.Settings == nil || a.Settings.Repository == nil || a.Settings.Repository.Workspace == nil {
		return nil, false
	}
	return a.Settings.Repository.Workspace, true
}

func (c *Catalog) NotificationWorkspaceSources() []notification.SourceID {
	var out []notification.SourceID
	for _, d := range c.Definitions() {
		for _, s := range d.Sources {
			if _, ok := c.NotificationWorkspace(s.ID); ok {
				out = append(out, s.ID)
			}
		}
	}
	return out
}

// NotificationWorkspaceSource resolves saved provider identity only when unique.
// Old intents have a frozen Account.Provider but no source field.
func (c *Catalog) NotificationWorkspaceSource(provider string) (notification.SourceID, bool) {
	var id notification.SourceID
	for _, source := range c.NotificationWorkspaceSources() {
		if source.Provider == provider {
			if id != (notification.SourceID{}) {
				return notification.SourceID{}, false
			}
			id = source
		}
	}
	return id, id != (notification.SourceID{})
}
