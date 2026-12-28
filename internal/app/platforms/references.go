package platforms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// ReferenceApplication binds native rules to one admitted account. The host
// supplies existing owners' operations, never a manager, Store or grant writer.
type ReferenceApplication struct {
	// MemberGroupTarget opts an adapter into individually confirmed text sends.
	MemberGroupTarget func(platform.AccountIdentity, string) (platform.TargetIdentity, error)
	EvidenceKind      string
	EvidenceFailure   func() error
	IndependentOfTool bool
	ProjectTarget     func(ActionTargetView) any
	ProjectReceipt    func(ActionReceiptProjection) any
	DefaultGrants     func(platform.ReferenceCapabilities) []tool.ActionGrant
	GrantPlan         func(platform.ReferenceCapabilities, tool.Binding, []string, *tool.Binding) ([]tool.ActionGrant, []tool.ActionGrant, error)
	Inbox             *ReferenceInbox
	Evidence          func(context.Context, ConnectionRuntime, registry.Account, platform.AccessContext) (platform.TargetResolution, error)
	Access            func(platform.AccessContext, registry.Account, platform.AccountIdentity) platform.AccessContext
	ValidateLocator   func(platform.TargetLocator) error
	PrepareInput      func(string, func(json.RawMessage, any) error) (bool, error)
	Bind              func(ReferenceHost) (platformtools.ActionSession, error)
	Followup          func(context.Context, platform.SourceRef, platform.AccessContext, AccountRead) (platform.TargetResolution, error)
	LocalFollowup     bool
	Timeout           time.Duration
}

// These are immutable transport projections. Returning nil preserves the full
// original receipt, including policy repair feedback and unknown outcomes.
type ActionTargetCapability struct {
	platform.ActionSpec
	ReasonCode     string `json:"reason_code,omitempty"`
	NextAction     string `json:"next_action,omitempty"`
	Executable     bool   `json:"executable"`
	DisabledReason string `json:"disabled_reason,omitempty"`
}
type ActionTargetView struct {
	TargetRef      string                    `json:"target_ref,omitempty"`
	Resolution     platform.TargetResolution `json:"resolution"`
	Actions        []ActionTargetCapability  `json:"actions"`
	DisabledReason string                    `json:"disabled_reason,omitempty"`
}
type ActionReceiptProjection struct {
	ID, Status, TargetRef string
	Attempts              int
	Operation             platform.Operation
	Input                 json.RawMessage
	Authority             json.RawMessage
	Target                *platform.TargetIdentity
	Account               *platform.AccountIdentity
	Result                *platform.TargetActionResult
	HasPolicy             bool
	UnitVersion           uint64
	PossibleDuplicate     bool
}

type AccountRead func(context.Context, string, url.Values, http.Header, int64) (SelectionHTTPResponse, error)
type ReferenceHost struct {
	Context                     context.Context
	Runtime                     ConnectionRuntime
	Access                      platform.AccessContext
	Account                     registry.Account
	Standalone                  bool
	Input                       string
	Read                        AccountRead
	Acquire                     func(context.Context, time.Duration) (context.Context, platform.AccessCredential, func() error, error)
	Transport                   http.RoundTripper
	Check, CommitCheck          func(context.Context) error
	CheckSelf                   func(context.Context, platform.TargetIdentity) error
	Images                      func(context.Context, []platformtools.ImageRef, func(context.Context) error) (platformtools.ImageLease, error)
	ValidateInput               func(json.RawMessage, any) error
	Request, Conflict, Identity error
	Close                       func()
}

func (c *Catalog) ReferenceApplication(provider string) (ReferenceApplication, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.ReferenceApplication != nil {
				v := *d.ReferenceApplication
				if v.Inbox != nil {
					inbox := *v.Inbox
					v.Inbox = &inbox
				}
				return v, true
			}
		}
	}
	return ReferenceApplication{}, false
}

// Inbox classification uses immutable subscription identity, including retired
// sources. Evidence is provider JSON, validated before durable publication.
type ReferenceInbox struct {
	Inspect func([]notification.State, []notification.State, platform.SourceRef) (ReferenceInboxSnapshot, error)
	Read    func(context.Context, ConnectionRuntime, registry.Account, platform.SourceRef) (json.RawMessage, error)
}

type ReferenceInboxSnapshot struct {
	PlatformID, Generation string
	Account                platform.AccountIdentity
	Evidence               json.RawMessage
}
