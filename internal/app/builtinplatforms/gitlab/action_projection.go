package gitlab

import (
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"strings"
)

type agentNativeTarget struct {
	Containers []platform.NativeIdentity `json:"containers,omitempty"`
	Object     platform.NativeIdentity   `json:"object"`
	Discussion platform.ExternalID       `json:"discussion,omitzero"`
	Message    platform.ExternalID       `json:"message,omitzero"`
}

func projectNativeTarget(t *platform.TargetIdentity) *agentNativeTarget {
	if t == nil {
		return nil
	}
	return &agentNativeTarget{t.Containers, t.Object, t.Discussion, t.Message}
}

type agentSendResult struct {
	Target     *agentNativeTarget       `json:"target"`
	Account    platform.AccountIdentity `json:"account"`
	Verified   bool                     `json:"verified"`
	ResultID   platform.ExternalID      `json:"result_id,omitzero"`
	ReasonCode string                   `json:"reason_code,omitempty"`
	Message    string                   `json:"message,omitempty"`
	URL        string                   `json:"url,omitempty"`
}

// GitLab projection is local to verified project comments/replies. It does not adopt
// Lark self/group grants, and never projects policy repair feedback away.
func isGitlabComment(op platform.Operation) bool {
	return op == platform.OperationObjectComment || op == platform.OperationDiscussionReply
}

type agentGitlabTarget struct {
	agentNativeTarget
	IID platform.ExternalID `json:"iid,omitzero"`
}
type agentGitlabResolution struct {
	Status       platform.ResolutionStatus `json:"status"`
	Account      platform.AccountIdentity  `json:"account"`
	AccountLabel string                    `json:"account_label,omitempty"`
	Target       *agentGitlabTarget        `json:"target,omitempty"`
	URL          string                    `json:"url,omitempty"`
	Complete     bool                      `json:"complete"`
	ReasonCode   string                    `json:"reason_code,omitempty"`
	Reason       string                    `json:"reason,omitempty"`
}
type agentGitlabCapability struct {
	Operation      platform.Operation `json:"operation"`
	InputSchema    json.RawMessage    `json:"input_schema"`
	Required       []string           `json:"required"`
	Authority      string             `json:"authority"`
	Executable     bool               `json:"executable"`
	DisabledReason string             `json:"disabled_reason,omitempty"`
	ReasonCode     string             `json:"reason_code,omitempty"`
	NextAction     string             `json:"next_action,omitempty"`
}
type ActionTargetView struct {
	TargetRef      string                  `json:"target_ref,omitempty"`
	Resolution     agentGitlabResolution   `json:"resolution"`
	Actions        []agentGitlabCapability `json:"actions"`
	DisabledReason string                  `json:"disabled_reason,omitempty"`
}

func projectActionTarget(v platforms.ActionTargetView) any {
	r := v.Resolution
	if r.Target == nil || (r.Target.Object.Type != "MergeRequest" && r.Target.Object.Type != "Issue") || r.Target.IdentityScope != r.Account.IdentityScope || len(r.Candidates) > 0 {
		return nil
	}
	if r.Status != platform.ResolutionResolved || !r.Complete {
		return nil
	}
	target := &agentGitlabTarget{agentNativeTarget: *projectNativeTarget(r.Target)}
	for _, alias := range r.Aliases {
		if alias.Object.ID.Namespace == "gitlab:rest:iid" {
			target.IID = alias.Object.ID
		}
	}
	actions := make([]agentGitlabCapability, 0, len(v.Actions))
	for _, a := range v.Actions {
		if !isGitlabComment(a.Operation) || a.BindingEvidence != "" {
			return nil
		}
		authority := "Text: current policy_token + rule/instruction/human_reply."
		if strings.Contains(string(a.InputSchema), `"images"`) {
			authority += " Images: current policy_token + direct human_reply {room_seq,reason}; no rule/instruction/question grants; one attempt, no unknown retry."
		}
		actions = append(actions, agentGitlabCapability{a.Operation, a.InputSchema, []string{"target_ref", "turn_number", "id", "operation", "input", "policy_token", "authority"}, authority, a.Executable, a.DisabledReason, a.ReasonCode, a.NextAction})
	}
	return ActionTargetView{v.TargetRef, agentGitlabResolution{r.Status, r.Account, r.AccountLabel, target, r.URL, r.Complete, r.ReasonCode, r.Reason}, actions, v.DisabledReason}
}

type ActionReceipt struct {
	ID                string             `json:"id"`
	Status            string             `json:"status"`
	Attempts          int                `json:"attempts"`
	TargetRef         string             `json:"target_ref"`
	Operation         platform.Operation `json:"operation"`
	Input             json.RawMessage    `json:"input"`
	Result            agentSendResult    `json:"result"`
	UnitVersion       uint64             `json:"unit_version,omitempty"`
	PossibleDuplicate bool               `json:"possible_duplicate,omitempty"`
}

func projectActionReceipt(r platforms.ActionReceiptProjection) any {
	a := r.Result
	if r.HasPolicy || a == nil || !isGitlabComment(r.Operation) || a.Target.Provider != "gitlab" || (a.Target.Object.Type != "MergeRequest" && a.Target.Object.Type != "Issue") || a.Target.IdentityScope != a.Account.IdentityScope || (r.Status != "succeeded" && r.Status != "unknown" && r.Status != "not_applied") {
		return nil
	}
	return ActionReceipt{r.ID, r.Status, r.Attempts, r.TargetRef, r.Operation, r.Input, agentSendResult{projectNativeTarget(&a.Target), a.Account, r.Status == "succeeded" && a.Status == "succeeded", a.ResultID, a.ReasonCode, a.Message, a.URL}, r.UnitVersion, r.PossibleDuplicate}
}
