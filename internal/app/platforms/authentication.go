package platforms

import (
	"context"
	"encoding/json"
	"time"

	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Authentication describes fixed human-only native CLI authorization entries.
// A runtime is constructed once per Space by Connection.Bind, never by Compose.
// OAuth callbacks and other providers' grant/login protocols retain their own
// contracts; these actions do not define a universal authorization state machine.
type Authentication struct {
	Actions []string
	New     func() AuthenticationRuntime
}
type AuthenticationRuntime interface {
	Authenticate(context.Context, AuthenticationHost, string, json.RawMessage) (any, error)
	Cleanup(ConnectionEnvironment, any, string, platform.CLIProfile) error
}
type AuthenticationImpact struct {
	ID              string                  `json:"id"`
	Version         uint64                  `json:"version"`
	ReferencedRooms []platform.RoomIdentity `json:"referenced_rooms"`
}

// Host is bound to the admitted human and selected provider. It cannot change
// identity, write credentials, or commit arbitrary platform state.
type AuthenticationHost struct {
	Native      any
	Environment ConnectionEnvironment
	Program     func(*platform.CLIProfile) (tool.Definition, error)
	Register    func(string, context.CancelFunc, <-chan struct{}) error
	Changed     func(time.Time)
	Invalidate  func() (any, error)
	Caller      identity.Caller
}

// AuthenticationFailure is a provider-owned public error, encoded by the host.
type AuthenticationFailure struct{ Code, Message string }

func (e *AuthenticationFailure) Error() string { return e.Message }

func (c *Catalog) AuthenticationRoute(path string) (string, string, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Connection != nil && d.Connection.Authentication != nil {
				for _, action := range d.Connection.Authentication.Actions {
					if path == "/v1/platforms/"+d.Type.Provider+"/"+action {
						return d.Type.Provider, action, true
					}
				}
			}
		}
	}
	return "", "", false
}

// LoginConnect is an explicit opt-in for fresh, human-submitted credentials.
// Prepare reserves native capacity without starting a process. The host must
// release it even when persisting the attempt fails.
type LoginConnect struct {
	InteractionKind string
	InvalidField    func(ConnectionInput) string
	ValidAccount    func(platform.AccountIdentity) bool
	Prepare         func(ConnectionRuntime, ConnectionEnvironment, string, string, string, platform.Secret) (LoginAttempt, error)
	Settle          func(ConnectionEnvironment, string, string, bool) error
}
type LoginAttempt struct {
	Run     func(context.Context) (platform.CLIProfile, platform.Validation, error)
	Release func()
}
