// Package account declares profile-backed tools and notification sources.
// All callbacks are bound by the selected Catalog; declarations grant no access.
package account

import (
	"context"
	"encoding/json"
	"time"

	"github.com/go-aie/teamx/guidance"
	internal "github.com/go-aie/teamx/internal/app/platforms"
	tools "github.com/go-aie/teamx/internal/app/platformtools"
	registry "github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/platform"
	"github.com/go-aie/teamx/platform/notification"
)

// Declaration covers the profile/tool/source shape exercised by the external
// author sample. It deliberately excludes managers, writers, OAuth, workspaces
// and the full internal platform definition.
type Declaration struct {
	Provider, ToolType          string
	Guidance                    *guidance.Platform
	Connection                  *Connection
	Tool                        *Tool
	Sources                     []Source
	Input                       *notification.InputCapability
	References                  *References
	RecoverNotificationsOnStart bool
}
type Connection struct {
	ProfileSettings    *ProfileSettings
	Normalize          func(string, string) (string, string, error)
	ValidProfile       func(string, platform.CLIProfile) bool
	ValidMemberAccount func(Account) bool
	Bind               func() Runtime
}
type ProfileSettings = internal.ProfileSettings
type Account = registry.Account

// Runtime exposes only bounded account verification and message reads.
type Runtime struct {
	VerifyIdentity func(context.Context, string, platform.CLIProfile) platform.Validation
	Available      func(platform.CLIProfile) bool
	Messages       func(context.Context, platform.CLIProfile, platform.AccountIdentity, MessageReadRequest) (json.RawMessage, error)
	Invalidate     func(error) string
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
	Resolve(context.Context, json.RawMessage) (json.RawMessage, error)
	Execute(context.Context, json.RawMessage) (json.RawMessage, error)
}
type ToolRuntime = tools.Runtime
type MessageReadRequest = tools.MessageReadRequest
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
