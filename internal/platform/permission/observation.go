// Package permission contains immutable permission observations and their version
// keys. Native scope, grant and readiness algorithms remain in selected providers.
package permission

import (
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"time"
)

type ScopeCheck struct {
	State      string   `json:"state"` // granted | missing | unchecked
	Granted    []string `json:"granted,omitempty"`
	Missing    []string `json:"missing,omitempty"`
	ReasonCode string   `json:"reason_code,omitempty"`
}

type Capability struct {
	Name                     string   `json:"name"`
	Configured               *bool    `json:"configured,omitempty"` // absent in platform-only checks
	State                    string   `json:"state"`                // ready | blocked | unchecked | unsupported
	ReasonCode               string   `json:"reason_code,omitempty"`
	MissingApplicationScopes []string `json:"missing_application_scopes,omitempty"`
	MissingUserScopes        []string `json:"missing_user_scopes,omitempty"`
	EvidenceState            string   `json:"evidence_state"`        // not_required | current | missing | stale
	NextAction               string   `json:"next_action,omitempty"` // closed recovery type; never shell text
}

type PermissionCheck struct {
	Account      platform.AccountIdentity `json:"account"`
	CheckedAt    time.Time                `json:"checked_at"`
	Application  ScopeCheck               `json:"application"`
	User         ScopeCheck               `json:"user"`
	Renewal      ScopeCheck               `json:"renewal"`
	AccountFixed bool                     `json:"account_fixed"`
	Capabilities []Capability             `json:"capabilities"`
}

type PlatformResult struct {
	PlatformID        string `json:"platform_id"`
	PlatformVersion   uint64 `json:"platform_version"`
	Generation        string `json:"generation"`
	CredentialVersion uint64 `json:"credential_version"`
	PermissionCheck
}
type MemberResult struct {
	identity.MemberIdentity
	PlatformResult
	ToolEnabled    bool     `json:"tool_enabled"`
	ToolRevision   uint64   `json:"tool_revision"`
	ActionRevision uint64   `json:"action_revision"`
	ImageActions   []string `json:"image_actions"`
}

func (p PlatformResult) Current(a platform.AccessContext, now time.Time, maxAge time.Duration) bool {
	return a.Valid() && p.PlatformID == a.PlatformID && p.PlatformVersion == a.PlatformVersion && p.Generation == a.Generation && p.CredentialVersion == a.CredentialVersion && p.Account == a.Account && !p.CheckedAt.IsZero() && !now.Before(p.CheckedAt) && now.Sub(p.CheckedAt) < maxAge
}
