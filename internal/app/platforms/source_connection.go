package platforms

import (
	"encoding/json"
	"flag"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// ConnectionInput is the existing stable operation input envelope. Native
// interpretation belongs to the selected connection application.
type ConnectionInput struct {
	Intent          string `json:"intent,omitempty"`
	Notifications   *bool  `json:"notifications,omitempty"`
	OnlyPlatform    bool   `json:"only_platform,omitempty"`
	Provider        string `json:"provider"`
	Name            string `json:"name"`
	PlatformID      string `json:"platform_id,omitempty"`
	PlatformVersion uint64 `json:"platform_version,omitempty"`
	Origin          string `json:"origin,omitempty"`
	ApplicationID   string `json:"application_id,omitempty"`
	AccountUsername string `json:"account_username,omitempty"`
}

// SourceConnectionState is a frozen projection of the original operation. The
// host applies only source-owned candidate fields through its original writer;
// caller/source identity, operation version and durable delivery remain core.
type SourceConnectionState struct {
	Input                                                       ConnectionInput
	ID, Owner                                                   string
	Schema                                                      int
	ForeignFields                                               bool
	InteractionKind, ConfiguredOrigin, Status, Stage, ErrorCode string
	PlatformID                                                  string
	Account                                                     platform.AccountIdentity
	BoundApplicationID, ApplicationFingerprint                  string
	ApplicationImport, CancelRequested                          bool
	ResultVersion                                               uint64
	ApplicationStatus, AuthorizationStatus, ConnectionStatus    string
	ConnectionVersion                                           uint64
}

func (s SourceConnectionState) Origin() string {
	if s.ConfiguredOrigin != "" {
		return s.ConfiguredOrigin
	}
	return s.Input.Origin
}

type SourceConnectionEnvironment struct {
	Snapshot        registry.Snapshot
	Account         func(registry.Record) (registry.Account, error)
	Source          registry.OAuthApplicationSource
	Redirect        string
	RedirectError   error
	Enabled, Active bool
}
type SourceConnectionApplication struct {
	CLIHelp                      string
	ConfigureFlags               func(*flag.FlagSet) func() json.RawMessage
	OriginMessage, MemberMessage string
	DiscoveryKeys                []string
	Discovery                    func(SourceConnectionEnvironment) any
	ValidInput                   func(ConnectionInput) bool
	ValidState                   func(SourceConnectionState) bool
	ConfigureOrigin              func(SourceConnectionState, string, SourceConnectionEnvironment) (SourceConnectionState, error)
	Start                        func(SourceConnectionState, SourceConnectionEnvironment) (SourceConnectionState, error)
	Setup                        func(SourceConnectionState, SourceConnectionEnvironment) (*SourceApplicationSetup, error)
	Applications                 func(SourceConnectionEnvironment) []SourceApplicationCandidate
	ResolveApplication           func(SourceConnectionState, SourceConnectionEnvironment, string, string) (registry.OAuthApplication, string, error)
	RecordMatches                func(SourceConnectionState, registry.Snapshot, registry.Record) bool
	Fingerprint                  func(registry.OAuthApplication, bool) string
	ValidApplication             func(registry.OAuthApplication, string) bool
	Identity                     func(SourceConnectionState, platform.Validation) (platform.AccountIdentity, bool)
}
type SourceApplicationCandidate struct {
	ID         string `json:"id"`
	Origin     string `json:"origin"`
	Compatible bool   `json:"compatible"`
	Reason     string `json:"reason,omitempty"`
}
type SourceApplicationSetup struct {
	Managed         bool                         `json:"managed_application,omitempty"`
	Origin          string                       `json:"origin"`
	ApplicationsURL string                       `json:"applications_url"`
	RedirectURI     string                       `json:"redirect_uri,omitempty"`
	Scopes          []string                     `json:"scopes"`
	Applications    []SourceApplicationCandidate `json:"applications"`
	ErrorCode       string                       `json:"error_code,omitempty"`
}
