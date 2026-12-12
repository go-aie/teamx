package collaboration

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCodeMergeModeInputAndFrozenFormat(t *testing.T) {
	d, _ := codePolicyFixture()
	legacy := *d.CodePolicy
	legacy.Version, legacy.SubtaskMergeMode = 1, ""
	for _, tc := range []struct {
		name   string
		policy *CodePolicy
		input  SubtaskMergeMode
		want   SubtaskMergeMode
	}{
		{"default", nil, "", SubtaskMergeAuto},
		{"explicit_auto", nil, SubtaskMergeAuto, SubtaskMergeAuto},
		{"explicit_review", nil, SubtaskMergeLeadReview, SubtaskMergeLeadReview},
		{"unknown_input", nil, "fast", ""},
		{"policy", d.CodePolicy, "", SubtaskMergeLeadReview},
		{"matching", d.CodePolicy, SubtaskMergeLeadReview, SubtaskMergeLeadReview},
		{"conflict", d.CodePolicy, SubtaskMergeAuto, ""},
		{"legacy", &legacy, "", SubtaskMergeLeadReview},
		{"legacy_cannot_auto", &legacy, SubtaskMergeAuto, ""},
		{"missing_frozen_mode", &CodePolicy{Version: 2}, "", ""},
		{"unknown_frozen_mode", &CodePolicy{Version: 2, SubtaskMergeMode: "fast"}, "", ""},
		{"legacy_cannot_embed_mode", &CodePolicy{Version: 1, SubtaskMergeMode: SubtaskMergeAuto}, "", ""},
		{"unknown_version", &CodePolicy{Version: 99, SubtaskMergeMode: SubtaskMergeLeadReview}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode, err := ResolveSubtaskMergeMode(tc.policy, tc.input)
			if mode != tc.want || (err != nil) != (tc.want == "") {
				t.Fatal(mode, err)
			}
		})
	}
	for _, version := range []int{2, LeadFinishDefinitionVersion} {
		d.Version, d.CodePolicy = version, &legacy
		before, _ := json.Marshal(d)
		var restored Definition
		if err := json.Unmarshal(before, &restored); err != nil || restored.Validate() != nil || !reflect.DeepEqual(d, restored) {
			t.Fatal("strict legacy policy no longer readable", version, err)
		}
		if mode, err := restored.EffectiveCodeMergeMode(d.Integration); err != nil || mode != SubtaskMergeLeadReview {
			t.Fatal(mode, err)
		}
		after, _ := json.Marshal(restored)
		if string(before) != string(after) || restored.CodePolicy.SubtaskMergeMode != "" {
			t.Fatal("legacy policy rewritten")
		}
	}
	d, _ = codePolicyFixture()
	d.Version = 2
	if d.Validate() == nil {
		t.Fatal("new policy smuggled into old outer format")
	}
	for _, mode := range []SubtaskMergeMode{"", "fast"} {
		d, _ = codePolicyFixture()
		d.CodePolicy.SubtaskMergeMode = mode
		if d.Validate() == nil {
			t.Fatal("bad saved mode defaulted", mode)
		}
	}
}

func TestCodeMergeModeFinalVerificationAndAdmission(t *testing.T) {
	d, caps := codePolicyFixture()
	subtask := d.Root
	subtask.NativeID = "subtask"
	d.Tasks = append(d.Tasks, subtask)
	for _, mode := range []SubtaskMergeMode{SubtaskMergeLeadReview, SubtaskMergeAuto} {
		d.CodePolicy.SubtaskMergeMode = mode
		if d.Validate() != nil {
			t.Fatal("valid frozen policy refused")
		}
		if actual, err := d.EffectiveCodeMergeMode(subtask); err != nil || actual != mode {
			t.Fatal(actual, err)
		}
		if actual, err := d.EffectiveCodeMergeMode(d.Integration); err != nil || actual != SubtaskMergeLeadReview {
			t.Fatal("final integration lost Lead verification", actual, err)
		}
		if _, err := d.EffectiveCodeMergeMode(taskapi.TaskRef{}); err == nil {
			t.Fatal("mode granted outside frozen scope")
		}
		for _, finalGrant := range []bool{false, true} {
			d.CodePolicy.Authorization.MergeFinal = finalGrant
			report := d.CodePolicy.Preflight(caps)
			if report.Summary.SubtaskMergeMode != mode || !report.Summary.MandatoryReview || !report.Summary.FinalIndependentVerification || report.Summary.IndependentVerification != (mode == SubtaskMergeLeadReview) || report.Summary.FinalAuthorizationRequired == finalGrant || report.Summary.DeploymentIncluded {
				t.Fatal(report)
			}
			if err := report.Check(); err != nil {
				t.Fatal("connected workflow refused", mode, err)
			}
			for _, step := range report.Steps {
				if !step.Available {
					t.Fatal("connected step unavailable", mode, step)
				}
			}
			// Auto must retain the same platform and host admission gates.
			for _, gate := range []struct {
				mutate func(*CodeCapabilities)
				reason string
			}{
				{func(c *CodeCapabilities) { c.ManagedWrites = false }, "managed_code_workflow_unavailable"},
				{func(c *CodeCapabilities) { c.Closure.TargetProtection = false }, string(codeapi.MissingTargetProtection)},
				{func(c *CodeCapabilities) { c.Closure.SafeTaskCompletion = false }, string(codeapi.MissingSafeTaskCompletion)},
			} {
				missing := caps
				gate.mutate(&missing)
				blocked := d.CodePolicy.Preflight(missing)
				if blocked.Check() == nil || !slices.Equal(blocked.Missing, []string{gate.reason}) {
					t.Fatal("merge mode bypassed admission", mode, blocked)
				}
				for _, step := range blocked.Steps {
					if step.Available {
						t.Fatal("blocked workflow exposed a step", mode, step)
					}
				}
			}
		}
	}
}
