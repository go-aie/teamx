package platform

import (
	"fmt"
	"io"
)

// AccountSnapshot is immutable admitted account evidence. It contains no token
// material and depends on neither a registry writer nor a tool implementation.
type AccountSnapshot struct {
	Authorization         AuthorizationEvidence
	Identity              AccountIdentity
	CLIProfile            *CLIProfile
	PlatformID            string
	Generation            string
	URL                   string
	UserID                int64
	Username              string
	PlatformVersion       uint64
	CredentialVersion     uint64
	CredentialFingerprint string
}

func (AccountSnapshot) Format(s fmt.State, _ rune) { fmt.Fprint(s, "[REDACTED platform account]") }

// OAuthApplication is private application protocol configuration. The registry
// owns persistence; adapters receive only this value, never the writer.
type OAuthApplication struct {
	Provider     string   `json:"provider,omitempty"`
	ClientType   string   `json:"client_type,omitempty"`
	Source       string   `json:"source,omitempty"`
	Version      uint64   `json:"application_version,omitempty"`
	ID           string   `json:"id"`
	Origin       string   `json:"origin"`
	OwnerID      int64    `json:"owner_id"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret,omitempty"`
	RedirectURI  string   `json:"redirect_uri"`
	Scopes       []string `json:"scopes"`
}

func (OAuthApplication) Format(s fmt.State, _ rune) {
	_, _ = io.WriteString(s, "[REDACTED OAuth application]")
}
