// Package larkauth owns Lark authorization values and pure validation, without a CLI runtime.
package larkauth

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
)

const CLIVersion = "1.0.99"

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func validExecutable(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsAny(path, "\x00\r\n")
}

func ValidProfile(p platform.CLIProfile) bool {
	return p.Version == 1 && validExecutable(p.Executable) && namePattern.MatchString(p.Profile) && p.Profile != "." && p.Profile != ".." && (p.Brand == "feishu" || p.Brand == "lark") && p.CLIVersion == CLIVersion
}
func Origin(brand string) string {
	if brand == "feishu" {
		return "https://open.feishu.cn"
	}
	if brand == "lark" {
		return "https://open.larksuite.com"
	}
	return ""
}
func ValidAccount(a platform.AccountIdentity, p platform.CLIProfile) bool {
	return a.Valid() && a.Provider == "lark" && a.Instance == Origin(p.Brand) && strings.HasPrefix(a.ID.Namespace, "lark:open_id:cli_") && strings.HasPrefix(a.ID.Value, "ou_") && a.Tenant.Namespace == "lark:tenant_key" && a.Tenant.Value != ""
}

type Error struct {
	Code       string
	NativeCode int // Structured upstream evidence; never include remote text.
}

func (e *Error) Error() string { return "lark read: " + e.Code }
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	return "query_failed"
}

// These closed sets describe today's supported features, never CLI domains or
// every action in the registry. Login requests the app-supported intersection.
const (
	ReaderScopes       = "offline_access im:chat:read im:message:readonly im:message.p2p_msg:get_as_user im:message.group_msg:get_as_user contact:user.basic_profile:readonly"
	SendScopes         = "im:message.send_as_user im:message"
	SendTargetScopes   = "im:chat.members:read"
	PeopleSearchScopes = "contact:user:search"
	ImageUploadScopes  = "im:resource"
	DocumentReadScopes = "docx:document:readonly"
)

func DefaultScopes() []string {
	s := strings.Fields(ReaderScopes + " " + SendScopes + " " + SendTargetScopes + " " + PeopleSearchScopes + " " + ImageUploadScopes + " " + DocumentReadScopes)
	slices.Sort(s)
	return slices.Compact(s)
}

type CapabilityDependency struct {
	Name        string   `json:"name"`
	Scopes      []string `json:"scopes"`
	RequiresPin bool     `json:"requires_pin"`
	Evidence    string   `json:"evidence,omitempty"`
}

// Each read branch is independent: missing names/search/renewal must not hide
// messages. Target access and speaking restrictions are checked at resolution.
func CapabilityDependencies() []CapabilityDependency {
	return []CapabilityDependency{
		{Name: "chat.read", Scopes: []string{"im:chat:read"}},
		{Name: "message.read", Scopes: []string{"im:message:readonly"}},
		{Name: "document.read", Scopes: strings.Fields(DocumentReadScopes)},
		{Name: "notification.private", Scopes: []string{"im:message.p2p_msg:get_as_user"}},
		{Name: "notification.group", Scopes: []string{"im:message.group_msg:get_as_user"}},
		{Name: "token.renew", Scopes: []string{"offline_access"}},
		{Name: "sender.name", Scopes: []string{"contact:user.basic_profile:readonly"}},
		{Name: "people.search", Scopes: strings.Fields(PeopleSearchScopes)},
		{Name: "image.upload", Scopes: strings.Fields(ImageUploadScopes), RequiresPin: true},
		{Name: "message.reply", Scopes: strings.Fields(SendScopes), RequiresPin: true},
		{Name: "message.send", Scopes: strings.Fields(SendScopes + " " + SendTargetScopes), RequiresPin: true},
		{Name: "message.send_self", Scopes: strings.Fields(SendScopes + " " + SendTargetScopes), RequiresPin: true, Evidence: "self_delivery"},
	}
}

// ScopeCheck has no credential material. An unsuccessful probe is unchecked,
// never an empty granted set (which would falsely mean all permissions absent).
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

// RequestScopes keeps OAuth controls independent of app business permissions.
// Unknown app permissions must be retried, not treated as an empty scope list.
func (p PermissionCheck) RequestScopes() ([]string, error) {
	if p.Application.State != "granted" && p.Application.State != "missing" {
		return nil, &Error{Code: "application_scopes_unchecked"}
	}
	s := []string{}
	for _, scope := range DefaultScopes() {
		if scope == "offline_access" || slices.Contains(p.Application.Granted, scope) {
			s = append(s, scope)
		}
	}
	return s, nil
}

// ProfileOption contains display metadata only, never CLI credentials.
type ProfileOption struct {
	CLIProfile  *platform.CLIProfile `json:"cli_profile,omitempty"`
	Name        string               `json:"name"`
	Brand       string               `json:"brand"`
	AppID       string               `json:"appId,omitempty"`
	User        string               `json:"user,omitempty"`
	TokenStatus string               `json:"tokenStatus,omitempty"`
}

type Discovery struct {
	ManagedProgram bool            `json:"managed_program,omitempty"`
	ManagedStorage bool            `json:"managed_storage,omitempty"`
	Executable     string          `json:"executable"`
	Profiles       []ProfileOption `json:"profiles"`
	SetupProfile   string          `json:"setup_profile"`
}

type LoginResult struct {
	Validation         platform.Validation
	Permissions        *PermissionCheck
	RenewalUnavailable bool
	ExpiresAt          time.Time
}

// SetupResult contains public metadata only. Found does not mean OAuth succeeded.
// A failed/cancelled CLI may already have saved a configuration; callers must
// offer rediscovery instead of automatically starting another registration.
type SetupResult struct {
	Profile platform.CLIProfile
	AppID   string
	AppName string
	Found   bool
}

type SetupProgress struct {
	Profile platform.CLIProfile
	URL     string
	QRCode  string
}
