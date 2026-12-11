package scion

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// Protocol fixtures use ReviewDetailOut/ReadinessOut/ReviewPolicyStatusOut
// from official source c1af3615f334d232774c0e9e45cd5004da2aef39a813ca68a9f074b763f605433d.
// They exercise the public adapter Read, not a parallel readiness implementation.
func TestCodeReviewNativeGates(t *testing.T) {
	for _, tc := range []struct {
		name, detail string
		codes        []string
	}{
		{"ready", `"readiness":{"ready":true,"missing":[],"may_change":true}`, nil},
		{"missing readiness", `"approved":false`, []string{codeapi.NativeGateUnknown}},
		{"missing ready", `"readiness":{}`, []string{codeapi.NativeGateUnknown}},
		{"unexplained refusal", `"readiness":{"ready":false}`, []string{codeapi.NativeGateUnknown}},
		{"draft", `"draft":true,"readiness":{"ready":false,"draft":true}`, []string{codeapi.ReviewDraft}},
		{"candidate queued", `"readiness":{"ready":true},"candidate_verification":{"state":"queued"}`, []string{codeapi.NativeChecksPending}},
		{"candidate verifying", `"readiness":{"ready":true},"candidate_verification":{"state":"verifying"}`, []string{codeapi.NativeChecksPending}},
		{"unknown candidate", `"readiness":{"ready":true},"candidate_verification":{"state":"future-state"}`, []string{codeapi.NativeGateUnknown}},
		{"candidate rejected is not failed checks", `"readiness":{"ready":true},"candidate_verification":{"state":"rejected","reason":"private native error"}`, []string{codeapi.NativeGateUnknown}},
		{"required pending", `"readiness":{"ready":false,"missing":["ci"]},"checks":[{"context":"ci","state":"pending"}]`, []string{codeapi.NativeChecksPending}},
		{"required failed", `"readiness":{"ready":false,"missing":["ci"]},"checks":[{"context":"ci","state":"failure","description":"private error"}]`, []string{codeapi.NativeChecksFailed}},
		{"required absent", `"readiness":{"ready":false,"missing":["ci"]},"checks":[]`, []string{codeapi.NativeGateUnknown}},
		{"required unrecognized", `"readiness":{"ready":false,"missing":["ci"]},"checks":[{"context":"ci","state":"future-state"}]`, []string{codeapi.NativeGateUnknown}},
		{"ambiguous duplicate checks", `"readiness":{"ready":false,"missing":["ci"]},"checks":[{"context":"ci"},{"context":"ci","state":"pending"}]`, []string{codeapi.NativeGateUnknown}},
		{"optional failure permits merge", `"readiness":{"ready":true,"missing":[]},"checks":[{"context":"optional","state":"failure"}]`, nil},
		{"review status alone is insufficient", `"approved":false,"readiness":{"ready":false,"missing":["scion/review"]}`, []string{codeapi.NativeGateUnknown}},
		{"approval deficit", `"readiness":{"ready":false,"missing":["scion/review"]},"policy_status":{"min_approvals":2,"independent_approvals":1,"owner_confirmations":["not-an-eligible-approver"]}`, []string{codeapi.NativeApprovalRequired}},
		{"missing approval count", `"readiness":{"ready":false,"missing":["scion/review"]},"policy_status":{"min_approvals":2}`, []string{codeapi.NativeGateUnknown}},
		{"other review rule", `"readiness":{"ready":false,"missing":["scion/review"]},"policy_status":{"min_approvals":1,"independent_approvals":1}`, []string{codeapi.NativeGateUnknown}},
		{"target permission is not review approval", `"readiness":{"ready":false,"may_change":false,"land_by":["not-an-approver"]}`, []string{codeapi.NativeGateUnknown}},
		{"other rules alongside draft", `"draft":true,"readiness":{"ready":false,"push_rule_violations":["private rule diagnostic"]}`, []string{codeapi.ReviewDraft, codeapi.NativeGateUnknown}},
		{"simultaneous blockers", `"draft":true,"readiness":{"ready":false,"missing":["ci","scion/review"]},"checks":[{"context":"ci","state":"failure"}],"policy_status":{"min_approvals":1,"independent_approvals":0}`, []string{codeapi.ReviewDraft, codeapi.NativeChecksFailed, codeapi.NativeApprovalRequired}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newNativeReviewFixture(t)
			f.a.managed = &scionManagedReviews{}
			var gotCommand []string
			f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
				gotCommand = append(gotCommand, strings.Join(args[3:], " "))
				if args[3] == "review" {
					return []byte(`{"schema":"scion.cli.review/v1","repo":"` + f.a.binding.Scope + `","number":23,"revision":1,"head":"` + f.head + `","target":"` + f.target + `","state":"open",` + tc.detail + `}`), nil
				}
				return f.run(ctx, args...)
			}
			o, err := f.a.Read(t.Context(), f.a.ref("23"))
			if err != nil || o.MergeAllowed != (len(tc.codes) == 0) {
				t.Fatal(o, err)
			}
			var codes []string
			for _, gate := range o.Gates {
				codes = append(codes, gate.Code)
				wantState := "waiting"
				if gate.Code == codeapi.NativeGateUnknown {
					wantState = "unknown"
				} else if gate.Code == codeapi.NativeChecksFailed {
					wantState = "failed"
				}
				if gate.State != wantState || len(gate.Approvers) != 0 {
					t.Fatal("invented state or approver", gate)
				}
			}
			if !reflect.DeepEqual(codes, tc.codes) || len(codes) != 0 && o.BlockReason != codes[0] {
				t.Fatal(o, tc.codes)
			}
			body, _ := json.Marshal(o)
			if strings.Contains(string(body), "private") || !reflect.DeepEqual(gotCommand, []string{"review show 23", "branch ls"}) || f.writes != 0 {
				t.Fatal("observation leaked diagnostics or wrote", string(body), gotCommand)
			}
		})
	}
}

func TestCodeReviewNativeGatesDoNotUpgradePartialAdapter(t *testing.T) {
	f := newNativeReviewFixture(t)
	f.revision = 1
	o, err := f.a.Read(t.Context(), f.a.ref("23"))
	if err != nil || o.MergeAllowed || o.BlockReason != string(codeapi.MissingTargetProtection) {
		t.Fatal(o, err)
	}
}
