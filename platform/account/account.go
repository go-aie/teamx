// Package account declares admitted account tools and notification sources.
// All callbacks are bound by the selected Catalog; declarations grant no access.
package account

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-aie/teamx/guidance"
	internal "github.com/go-aie/teamx/internal/app/platforms"
	tools "github.com/go-aie/teamx/internal/app/platformtools"
	native "github.com/go-aie/teamx/internal/platform"
	registry "github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/platform"
	"github.com/go-aie/teamx/platform/notification"
)

// Declaration covers profile tools and the admitted OAuth account reader.
// It excludes managers, writers, workspaces and the full internal definition.
type Declaration struct {
	Provider, ToolType          string
	Guidance                    *guidance.Platform
	Connection                  *Connection
	Tool                        *Tool
	Sources                     []Source
	Input                       *notification.InputCapability
	Queries                     *AccountQueries
	References                  *References
	RecoverNotificationsOnStart bool
}
type Connection struct {
	Authorization      *Authorization
	ProfileSettings    *ProfileSettings
	Normalize          func(string, string) (string, string, error)
	ValidProfile       func(string, platform.CLIProfile) bool
	ValidMemberAccount func(Account) bool
	Bind               func() Runtime
}
type Authorization = internal.Authorization
type AuthorizationSession = internal.AuthorizationSession
type OAuthApplication = registry.OAuthApplication
type OAuthSchema = registry.OAuthSchema
type ProfileSettings = internal.ProfileSettings
type Account = registry.Account
type AccessCredential = native.AccessCredential
type OAuthTokens = native.OAuthTokens
type Secret = native.Secret

// Runtime exposes bounded account verification, reads and selected processes.
type Runtime struct {
	AccountHTTP     AccountHTTP
	Process         *Process
	AccountMessages func(context.Context, Account, AccessCredential, http.RoundTripper, MessageReadRequest) (json.RawMessage, error)
	AccountTarget   func(context.Context, Account, AccessCredential, http.RoundTripper, platform.ReadTargetRequest, platform.AccessContext) (json.RawMessage, error)
	VerifyIdentity  func(context.Context, string, platform.CLIProfile) platform.Validation
	Available       func(platform.CLIProfile) bool
	Messages        func(context.Context, platform.CLIProfile, platform.AccountIdentity, MessageReadRequest) (json.RawMessage, error)
	Invalidate      func(error) string
}
type Tool struct {
	Name, Description string
	Guidance          *guidance.Tool
	Bind              func(Host) ToolRuntime
}

// Host is scoped to one authenticated invocation. Requests still pass the
// original account/member owner, and replies are checked before publication.
type Host interface {
	Messages(context.Context, MessageReadRequest) (json.RawMessage, error)
	Read(context.Context, ReadRequest) (json.RawMessage, error)
	Resolve(context.Context, json.RawMessage) (json.RawMessage, error)
	Execute(context.Context, json.RawMessage) (json.RawMessage, error)
}
type ToolRuntime = tools.Runtime
type MessageReadRequest = tools.MessageReadRequest
type ReadRequest = tools.ReadRequest
type Diagnostic = tools.Diagnostic

type Source struct {
	ID          notification.SourceID
	New         func() notification.Source
	Bind        notification.Bind
	Application *NotificationApplication
}

// Pure native transformations are shared with the original subscription owner.
type NotificationApplication struct {
	Settings      *NotificationSettings
	MemberConfig  func(NotificationMemberRequest) (NotificationMemberResult, error)
	Inspect       func(notification.State) (any, bool)
	Configure     func(platform.RoomIdentity, notification.State, Account, any, any, time.Time, int) (notification.State, error)
	NeedsRecovery func(notification.State, bool) bool
	Recover       func(notification.State, Account, time.Time, bool, int) (notification.State, error)
	View          func(platform.RoomIdentity, notification.State, time.Time, notification.ExpiryPolicy, int) NotificationView
	Summary       func(notification.State, time.Time) NotificationSummary
}
type NotificationSettings = internal.NotificationSettings
type NotificationConfigHeader = internal.NotificationConfigHeader
type NotificationPollingSettings = internal.NotificationPollingSettings
type NotificationMemberRequest = internal.NotificationMemberRequest
type NotificationMemberResult = internal.NotificationMemberResult
type NotificationView = internal.NotificationView
type NotificationSummary = internal.NotificationSummary

// ReferenceHost contains one admitted immutable account and bounded validation.
// Commit checks, final dispatch checks and lease settlement stay in the bridge.
type ReferenceHost struct {
	Context       context.Context
	Account       Account
	Access        platform.AccessContext
	Check         func(context.Context) error
	ValidateInput func(json.RawMessage, any) error
	Acquire       func(context.Context, time.Duration) (context.Context, AccessCredential, func() error, error)
	Transport     http.RoundTripper
}
type References struct {
	Capabilities  platform.ReferenceCapabilities
	Timeout       time.Duration
	LocalFollowup bool
	Access        func(platform.AccessContext, Account, platform.AccountIdentity) platform.AccessContext
	Followup      func(context.Context, platform.SourceRef, platform.AccessContext) (platform.TargetResolution, error)
	Bind          func(ReferenceHost) (platform.ReferenceCapabilities, error)
}

// NormalizeOrigin reuses the service's existing connection URL normalization.
func NormalizeOrigin(provider, origin string) (string, string, error) {
	return registry.Normalize(provider, origin)
}

// NewSecret constructs in-memory protocol material; declarations grant no storage.
func NewSecret(value string) Secret { return native.NewSecret(value) }

// Account queries list metadata through admitted account access. Query contains
// only search and pagination; QueryResult contains candidates. Selection drafts,
// submissions and exact object verification are outside this contribution.
type AccountQueries struct {
	Operations []AccountQuery
	Routes     []QueryRoute
	Commands   []QueryCommand
}

// Bind returns a pure query adapter; only the invocation receives admitted access.
type AccountQuery struct {
	HumanReadDiagnostics bool
	Target               bool
	OperationID          string
	Timeout              time.Duration
	Decode               func(json.RawMessage) (AccountQueryRequest, error)
	MemberQuery          func(string, string) (Query, error)
	MemberResult         func(Account, QueryResult) any
	Bind                 func() QueryFunc
}
type AccountQueryRequest = internal.AccountQueryRequest
type QueryIdentity = internal.QueryIdentity
type QueryRoute = internal.QueryRoute
type QueryCommand = internal.QueryCommand
type QueryAudience = internal.QueryAudience
type Query = internal.AccountQueryInput
type QueryResult = internal.AccountQueryResult
type QueryAccess = internal.SelectionAccess
type QueryFunc = internal.AccountQueryFunc

const QueryHuman = internal.QueryHuman
const QueryMember = internal.QueryMember

// AccountHTTP validates native read shapes and uses a host-owned credential lease.
// No callback receives a credential store or refresh/commit authority.
type AccountHTTP = internal.AccountHTTP
type HTTPResponse = internal.SelectionHTTPResponse

// Process declares one trusted program and its account preparation. Query
// requests pass native arguments only through the selected query adapter, never
// an arbitrary executable or environment. The private directory is host-owned
// and removed after physical process completion, including cancellation.
type Process struct {
	Program     func(platform.CLIProfile) (Program, error)
	Prepare     func(context.Context, Account, string) (map[string]string, error)
	OutputLimit int
	Error       func(exit int, stdout []byte, preparation error) error
}
type Program struct {
	Executable  string
	Environment map[string]string // child variable -> prepared account value
}
