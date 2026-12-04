package lark

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	lark "github.com/go-aie/teamx/internal/platform/larkauth"
	"github.com/go-aie/teamx/internal/platform/permission"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"slices"
	"time"
)

const capabilityMaxAge = time.Minute

func capabilityApplication() *platforms.AccountCapabilities {
	return &platforms.AccountCapabilities{DeploymentStatus: map[string]map[string]string{"linux": {"lark_send": "account_pinning_unavailable"}}, MaxAge: capabilityMaxAge, ProjectMember: projectMemberCapabilities,
		ErrorCode: lark.ErrorCode, AuthorizationRequired: lark.ToolAuthorizationRequired,
		Empty: func(c registry.Record, reason string, now time.Time, pin bool) permission.PlatformResult {
			p := permission.PlatformResult{PlatformID: c.ID, PlatformVersion: c.Version, Generation: c.Generation, CredentialVersion: c.CredentialVersion, PermissionCheck: permission.PermissionCheck{Account: c.Validation.Account, Application: permission.ScopeCheck{State: "unchecked"}, User: permission.ScopeCheck{State: "unchecked"}, Renewal: permission.ScopeCheck{State: "unchecked"}}}
			if reason == "check_not_run_for_revocation" {
				p.CheckedAt = now.UTC()
			}
			for _, d := range lark.CapabilityDependencies() {
				v := permission.Capability{Name: d.Name, State: "unchecked", ReasonCode: reason, NextAction: "retry_check", EvidenceState: "not_required"}
				if reason == "check_not_run_for_revocation" && d.RequiresPin && !pin {
					v.State, v.ReasonCode, v.NextAction = "unsupported", "account_pinning_unavailable", ""
				}
				p.Capabilities = append(p.Capabilities, v)
			}
			return p
		},
		Bind: func(r platforms.ConnectionRuntime) platforms.CapabilityRuntime {
			accounts, ok := r.Native.(interface {
				CheckPermissions(context.Context, platform.CLIProfile, platform.AccountIdentity) (lark.PermissionCheck, error)
			})
			run := platforms.CapabilityRuntime{}
			if ok {
				run.Check = accounts.CheckPermissions
			}
			if v, ok := r.Native.(interface{ SupportsPin() bool }); ok {
				run.SupportsPin = v.SupportsPin
			}
			return run
		},
		ValidReceipt: validConfigurationReceipt,
	}
}
func projectMemberCapabilities(a platform.AccessContext, operator string, binding *tool.Binding, toolRevision uint64, p permission.PlatformResult, caps platform.ReferenceCapabilities, defaults []tool.ActionGrant, now time.Time) permission.MemberResult {
	r := permission.MemberResult{MemberIdentity: identity.MemberIdentity{RoomIdentity: a.RoomIdentity, AgentID: a.AgentID, MembershipID: a.MembershipID}, PlatformResult: p, ToolRevision: toolRevision}
	r.ImageActions = []string{}
	for _, op := range []platform.Operation{platform.OperationMessageSendSelf, platform.OperationMessageSend} {
		cap, ok := caps.Actions[op]
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if ok && cap.Spec.DisabledReason == "" && json.Unmarshal(cap.Spec.InputSchema, &schema) == nil && len(schema.Properties["images"]) > 0 {
			r.ImageActions = append(r.ImageActions, string(op))
		}
	}
	r.Capabilities = []lark.Capability{}
	for _, d := range lark.CapabilityDependencies() {
		v := lark.Capability{Name: d.Name, State: "unchecked", ReasonCode: "check_missing", NextAction: "retry_check", EvidenceState: "not_required"}
		for _, checked := range p.Capabilities {
			if checked.Name == d.Name {
				v = checked
				break
			}
		}
		r.Capabilities = append(r.Capabilities, v)
	}
	current := p.Current(a, now, capabilityMaxAge)
	r.ToolEnabled = binding != nil && binding.Tool == "lark" && binding.AgentID == a.AgentID && binding.MembershipID == a.MembershipID && binding.PlatformID == a.PlatformID && binding.PlatformGeneration == a.Generation
	if r.ToolEnabled && binding.ActionAuthorization != nil {
		r.ActionRevision = binding.ActionAuthorization.Revision
	}
	for i := range r.Capabilities {
		v := &r.Capabilities[i]
		if !current {
			v.State, v.ReasonCode, v.NextAction = "unchecked", "check_expired", "retry_check"
		}
		// Platform reads, renewal and notification dependencies are independent
		// of member action grants. ToolEnabled is reported separately; notification
		// subscription choices cannot be inferred from a tool binding.
		if v.Name != "message.reply" && v.Name != "message.send" && v.Name != "message.send_self" {
			continue
		}
		var g *tool.ActionGrant
		for _, candidate := range defaults {
			if candidate.Operation == v.Name {
				c := candidate
				g = &c
				break
			}
		}
		configured := false
		if g != nil && r.ToolEnabled && binding.ActionAuthorization != nil && binding.ActionAuthorization.Valid() {
			configured = slices.Contains(binding.ActionAuthorization.Grants, *g)
		}
		v.Configured = &configured
		if !configured && v.State != "unsupported" {
			v.State, v.ReasonCode, v.NextAction = "blocked", "member_tool_disabled", "enable_member_tool"
			if r.ToolEnabled {
				v.ReasonCode = "member_action_not_configured"
			}
		}
		// An absent/disabled adapter must never be mistaken for a read branch.
		if g == nil {
			v.State, v.ReasonCode, v.NextAction = "unsupported", "action_unavailable", ""
			v.Configured = new(bool)
		}
		cap := caps.Actions[platform.Operation(v.Name)]
		if cap.Spec.BindingEvidence == "" {
			continue
		}
		v.EvidenceState = "missing"
		if r.ToolEnabled {
			if e := binding.Evidence(cap.Spec.BindingEvidence); e != nil {
				v.EvidenceState = "stale"
				if e.Operator != "" && (operator == "" || e.Operator == operator) && e.AccountOwnerConfirmed && e.Current(cap.Spec.BindingEvidence, a, e.Target) && cap.Spec.Applicable(e.Target) && (cap.AppliesTo == nil || cap.AppliesTo(e.Target, a.Account)) {
					v.EvidenceState = "current"
				}
			}
		}
		if v.State == "ready" && v.EvidenceState != "current" {
			v.State, v.ReasonCode, v.NextAction = "blocked", "self_evidence_"+v.EvidenceState, "verify_self"
		}
	}
	return r
}

func validConfigurationReceipt(id identity.MemberIdentity, platformID string, account platform.AccountIdentity, requested []tool.ActionGrant, auth *tool.ActionAuthorization, c *permission.MemberResult) bool {
	if auth == nil || !auth.Valid() || c == nil || c.MemberIdentity != id || c.PlatformID != platformID || c.Account != account || c.PlatformVersion == 0 || c.CredentialVersion == 0 || !tool.OpaqueID(c.Generation) || c.CheckedAt.IsZero() {
		return false
	}
	request := &tool.ActionAuthorization{Version: 1, Revision: 1, Grants: requested}
	if !request.Valid() || !slices.Equal(normalizeGrants(requested), requested) || !slices.Equal(normalizeGrants(auth.Grants), auth.Grants) {
		return false
	}
	for _, g := range requested {
		if !slices.Contains(auth.Grants, g) {
			return false
		}
	}
	return true
}
