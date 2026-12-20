package scion

import "github.com/go-aie/teamx/internal/app/collaboration/codeapi"

// Fields from scion.cli.review/v1 in the fixed supported CLI/Core/Hub
// combination. Never interpret native diagnostic strings or invent an eligible
// approver from land_by, owner confirmations, verdict authors or TeamX roles.
type nativeReviewDetail struct {
	SourceBranch                      string `json:"source_branch"`
	Schema, Repo, Head, Target, State string
	Number, Revision                  int64
	Draft                             bool
	Readiness                         *struct {
		Ready              *bool
		Draft              bool
		Missing            []string
		MayChange          *bool    `json:"may_change"`
		LockedByOrgs       []string `json:"locked_by_orgs"`
		PushRuleViolations []string `json:"push_rule_violations"`
		SignatureMissing   bool     `json:"signature_missing"`
	}
	Checks       []struct{ Context, State string }
	PolicyStatus *struct {
		MinApprovals         *uint32 `json:"min_approvals"`
		IndependentApprovals *uint32 `json:"independent_approvals"`
	} `json:"policy_status"`
	CandidateVerification *struct{ State string } `json:"candidate_verification"`
}

func nativeReviewGates(v nativeReviewDetail) []codeapi.ReviewGate {
	var gates []codeapi.ReviewGate
	add := func(code, state string) {
		for _, g := range gates {
			if g.Code == code {
				return
			}
		}
		gates = append(gates, codeapi.ReviewGate{Code: code, State: state})
	}
	if v.State != "open" {
		add(codeapi.NativeGateUnknown, "unknown")
		return gates
	}
	if v.Draft || v.Readiness != nil && v.Readiness.Draft {
		add(codeapi.ReviewDraft, "waiting")
	}
	if cv := v.CandidateVerification; cv != nil {
		switch cv.State {
		case "queued", "verifying":
			add(codeapi.NativeChecksPending, "waiting")
		case "not_requested", "landed":
			// No active candidate verification. Readiness remains mandatory.
		default:
			// Rejected/cancelled does not prove a failed check; unknown states
			// must never become permission to land through ready=true.
			add(codeapi.NativeGateUnknown, "unknown")
		}
	}
	r := v.Readiness
	if r == nil || r.Ready == nil {
		add(codeapi.NativeGateUnknown, "unknown")
		return gates
	}
	for _, missing := range r.Missing {
		if missing == "scion/review" {
			p := v.PolicyStatus
			if p != nil && p.MinApprovals != nil && p.IndependentApprovals != nil && *p.IndependentApprovals < *p.MinApprovals {
				add(codeapi.NativeApprovalRequired, "waiting")
			} else {
				// This status also covers requested changes and other review
				// rules. ready=false or approved=false cannot name the cause.
				add(codeapi.NativeGateUnknown, "unknown")
			}
			continue
		}
		state := ""
		found := false
		for _, check := range v.Checks {
			if check.Context == missing {
				if found { // Ambiguous duplicate facts.
					state = "unknown"
					break
				}
				state, found = check.State, true
			}
		}
		switch state {
		case "pending":
			add(codeapi.NativeChecksPending, "waiting")
		case "failure", "error", "canceled":
			add(codeapi.NativeChecksFailed, "failed")
		default:
			add(codeapi.NativeGateUnknown, "unknown")
		}
	}
	if r.MayChange != nil && !*r.MayChange || len(r.LockedByOrgs) != 0 || len(r.PushRuleViolations) != 0 || r.SignatureMissing {
		// Permission, organization, push and signature rules are not Review
		// approval. Preserve an unknown cause even alongside known blockers.
		add(codeapi.NativeGateUnknown, "unknown")
	}
	if !*r.Ready && len(gates) == 0 {
		add(codeapi.NativeGateUnknown, "unknown")
	}
	return gates
}
