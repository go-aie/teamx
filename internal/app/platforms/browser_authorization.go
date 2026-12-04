package platforms

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// BrowserAuthorization is the selected application's fixed browser protocol.
// Its callback is a separate access class; declarations cannot bypass arbitrary
// host authentication. New creates Space-private native sessions without I/O.
type BrowserAuthorization struct {
	Schema               registry.OAuthSchema
	Connection           *SourceConnectionApplication
	Prefix, CookiePrefix string
	Decode               func(json.RawMessage) (BrowserAuthorizationRequest, error)
	New                  func(ConnectionRuntime) BrowserAuthorizationRuntime
}
type BrowserAuthorizationRequest struct {
	ServiceEpoch string
	Caller       identity.Caller
	Native       any
}
type BrowserAuthorizationCall struct {
	Action, Query string
	Native        any
	Cookies       map[string]string
}
type BrowserAuthorizationResponse struct {
	View           any
	Cookie         *http.Cookie
	Location, HTML string
}
type BrowserAuthorizationRuntime interface {
	Run(context.Context, BrowserAuthorizationHost, BrowserAuthorizationCall) (BrowserAuthorizationResponse, error)
	OpenOperation(context.Context, BrowserAuthorizationHost, OAuthLoginInput, map[string]string) (BrowserAuthorizationResponse, error)
	CancelOperation(string) error
	PendingImports() []OAuthSetupUse
	Observe(string, string) (BrowserAuthorizationObservation, bool)
}

// A host is bound to the original admitted human/provider/operation. Prepare
// returns capabilities for that one grant; candidates cannot replace identity,
// expected versions, references or the writer by passing a new request at commit.
type BrowserAuthorizationHost struct {
	CompletionPrefix                                     string
	OperationID                                          string
	Transport                                            http.RoundTripper
	Caller                                               identity.Caller
	Canonical                                            bool
	SpaceID                                              string
	Prepare                                              func(context.Context, string, string, OAuthLoginInput, string) (*OAuthAuthorizationGrant, error)
	Request, Identity, Busy, Conflict, Capacity, Closing error
}

type BrowserAuthorizationFailure struct {
	Cause                error
	Field, Message, Hint string
}

func (e *BrowserAuthorizationFailure) Error() string { return e.Message }
func (e *BrowserAuthorizationFailure) Unwrap() error { return e.Cause }

// Native sessions own PKCE, state, browser binding, expiry and protocol phases.
// The grant owner publishes only its common commit/settlement phase atomically;
// reading it never reenters a manager gate or a native session mutex.
type AuthorizationProgress struct{ Stage string }
type AuthorizationFollowup struct {
	ConnectionView   string   `json:"connection_view,omitempty"`
	Notifications    string   `json:"notifications"`
	PendingPlatforms []string `json:"pending_platforms,omitempty"`
	Onboarding       string   `json:"onboarding,omitempty"`
}
type OAuthAuthorizationOutcome struct{ Status, ErrorCode string }
type OAuthAuthorizationResult struct {
	Platforms []json.RawMessage
	Followup  *AuthorizationFollowup
	ErrorCode string
}
type OAuthAuthorizationLogout struct {
	Platforms  []json.RawMessage
	CleanupIDs []string
	ErrorCode  string
}
type OAuthAuthorizationGrant struct {
	Plan                                                 OAuthLoginPlan
	Owner, SessionID, OperationID, OnboardingID, SpaceID string
	Progress                                             *atomic.Pointer[AuthorizationProgress]
	Register                                             func(string, context.CancelFunc, <-chan struct{}) (registry.OAuthApplicationUse, error)
	Check                                                func() error
	Consume                                              func()
	Commit                                               func(platform.OAuthTokens, platform.Validation) (OAuthAuthorizationResult, error)
	KeepCandidate                                        func(platform.OAuthTokens) (string, error)
	Revoke                                               func(string) string
	Logout                                               func() (OAuthAuthorizationLogout, error)
	ObserveLogout                                        func() ([]json.RawMessage, bool)
	Finish                                               func(OAuthAuthorizationOutcome) error
	CompletionReference                                  func() string
	Changed                                              func()
}

// Only fixed native authorization and completion paths use the browser access
// class. Human-only actions still pass the normal same-origin/body admission.
func (c *Catalog) BrowserAuthorizationRoute(path string) (string, string, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Connection == nil || d.Connection.BrowserAuthorization == nil {
				continue
			}
			for _, action := range []string{"login", "logout", "status", "cancel", "callback", "complete"} {
				if path == d.Connection.BrowserAuthorization.Prefix+action {
					return d.Type.Provider, action, true
				}
			}
		}
	}
	return "", "", false
}

// Useful only to consumers of frozen observations; it carries no native object.
type BrowserAuthorizationObservation struct {
	View                                any
	SessionID, OperationID, Status, URL string
	ExpiresAt                           time.Time
	Error                               error
}
