package lark

import (
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
)

type AgentTargetCandidate struct {
	Label   string                 `json:"label"`
	Locator platform.TargetLocator `json:"locator"`
}

type AgentSendCapability struct {
	Operation      platform.Operation  `json:"operation"`
	InputSchema    json.RawMessage     `json:"input_schema"`
	Required       []string            `json:"required"`
	Authority      *AgentSendAuthority `json:"authority,omitempty"`
	Executable     bool                `json:"executable"`
	DisabledReason string              `json:"disabled_reason,omitempty"`
	ReasonCode     string              `json:"reason_code,omitempty"`
	NextAction     string              `json:"next_action,omitempty"`
}

// The account carries provider/instance/tenant once for this send projection.
// The target retains every native object/container ID; full scoped identities
// are available in the unchanged stored action returned by actions read.
type AgentNativeTarget struct {
	Containers []platform.NativeIdentity `json:"containers,omitempty"`
	Object     platform.NativeIdentity   `json:"object"`
	Discussion platform.ExternalID       `json:"discussion,omitzero"`
	Message    platform.ExternalID       `json:"message,omitzero"`
}

func projectNativeTarget(t *platform.TargetIdentity) *AgentNativeTarget {
	if t == nil {
		return nil
	}
	return &AgentNativeTarget{t.Containers, t.Object, t.Discussion, t.Message}
}

func isSend(op platform.Operation) bool {
	return op == platform.OperationMessageSend || op == platform.OperationMessageSendSelf
}

type AgentSendAuthority struct {
	Type     string   `json:"type"`
	Required []string `json:"required"`
}

type AgentSendResolution struct {
	Status                platform.ResolutionStatus `json:"status"`
	Account               platform.AccountIdentity  `json:"account"`
	AccountLabel          string                    `json:"account_label,omitempty"`
	AccountOwnerConfirmed bool                      `json:"account_owner_confirmed,omitempty"`
	Target                *AgentNativeTarget        `json:"target,omitempty"`
	TargetLabel           string                    `json:"target_label,omitempty"`
	Candidates            []AgentTargetCandidate    `json:"candidates,omitempty"`
	CandidatesIncomplete  bool                      `json:"candidates_incomplete,omitempty"`
	Complete              bool                      `json:"complete"`
	ReasonCode            string                    `json:"reason_code,omitempty"`
	Reason                string                    `json:"reason,omitempty"`
}

type AgentSendTargetView struct {
	TargetRef      string                `json:"target_ref,omitempty"`
	Resolution     AgentSendResolution   `json:"resolution"`
	Actions        []AgentSendCapability `json:"actions"`
	DisabledReason string                `json:"disabled_reason,omitempty"`
}

func projectActionTarget(v platforms.ActionTargetView) any {
	r := v.Resolution
	if r.Account.Provider != "lark" || r.Target != nil && (r.Target.Message.Valid() || r.Target.Discussion.Valid() || r.Target.IdentityScope != r.Account.IdentityScope) {
		return nil
	}
	candidates := make([]AgentTargetCandidate, 0, len(r.Candidates))
	for _, c := range r.Candidates {
		target := c.Target
		candidates = append(candidates, AgentTargetCandidate{Label: c.Label, Locator: platform.TargetLocator{Candidate: &target}})
	}
	actions := make([]AgentSendCapability, 0, len(v.Actions))
	for _, a := range v.Actions {
		// Keep unrelated or a future, different authority contract in its original
		// projection rather than describing it as a direct Room send.
		if !isSend(a.Operation) || a.BindingEvidence == "" && !a.DirectRoomInstructionOnly {
			return nil
		}
		c := AgentSendCapability{Operation: a.Operation, InputSchema: a.InputSchema, Executable: a.Executable, DisabledReason: a.DisabledReason, ReasonCode: a.ReasonCode, NextAction: a.NextAction, Required: []string{"target_ref", "turn_number", "id", "operation", "input"}}
		if a.BindingEvidence == "" {
			c.Required = append(c.Required, "policy_token", "authority")
			c.Authority = &AgentSendAuthority{Type: "human_reply", Required: []string{"room_seq", "reason"}}
		}
		actions = append(actions, c)
	}
	return AgentSendTargetView{TargetRef: v.TargetRef, Resolution: AgentSendResolution{
		Status: r.Status, Account: r.Account, AccountLabel: r.AccountLabel, AccountOwnerConfirmed: r.AccountOwnerConfirmed,
		Target: projectNativeTarget(r.Target), TargetLabel: r.TargetLabel, Candidates: candidates, CandidatesIncomplete: r.CandidatesIncomplete,
		Complete: r.Complete, ReasonCode: r.ReasonCode, Reason: r.Reason,
	}, Actions: actions, DisabledReason: v.DisabledReason}
}

type AgentSendResult struct {
	Target     *AgentNativeTarget       `json:"target"`
	Account    platform.AccountIdentity `json:"account"`
	Verified   bool                     `json:"verified"`
	ResultID   platform.ExternalID      `json:"result_id,omitzero"`
	ReasonCode string                   `json:"reason_code,omitempty"`
	Message    string                   `json:"message,omitempty"`
	URL        string                   `json:"url,omitempty"`
}

func projectActionReceipt(r platforms.ActionReceiptProjection) any {
	provider := ""
	if r.Result != nil {
		provider = r.Result.Account.Provider
	} else if r.Account != nil {
		provider = r.Account.Provider
	}
	if provider != "lark" || !isSend(r.Operation) {
		return nil
	}
	if r.Result != nil && r.Result.Target.IdentityScope != r.Result.Account.IdentityScope {
		return nil
	}
	var result *AgentSendResult
	if a := r.Result; a != nil {
		result = &AgentSendResult{projectNativeTarget(&a.Target), a.Account, r.Status == "succeeded" && a.Status == "succeeded", a.ResultID, a.ReasonCode, a.Message, a.URL}
	}
	return AgentSendReceipt{r.ID, r.Status, r.Attempts, r.TargetRef, r.Operation, r.Input, r.Authority, r.Target, r.Account, result, r.UnitVersion, r.PossibleDuplicate}
}

type AgentSendReceipt struct {
	ID                string                    `json:"id"`
	Status            string                    `json:"status"`
	Attempts          int                       `json:"attempts"`
	TargetRef         string                    `json:"target_ref"`
	Operation         platform.Operation        `json:"operation"`
	Input             json.RawMessage           `json:"input"`
	Authority         json.RawMessage           `json:"authority,omitzero"`
	Target            *platform.TargetIdentity  `json:"target,omitempty"`
	Account           *platform.AccountIdentity `json:"account,omitempty"`
	Result            *AgentSendResult          `json:"result,omitempty"`
	UnitVersion       uint64                    `json:"unit_version,omitempty"`
	PossibleDuplicate bool                      `json:"possible_duplicate,omitempty"`
}
