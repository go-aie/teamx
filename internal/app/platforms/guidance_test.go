package platforms_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/guidance"
	gitlabplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/platform"
)

func TestPublicToolGuidanceIsValidatedAndOwnedByCatalog(t *testing.T) {
	original := &guidance.Tool{Default: guidance.ToolText{Skill: "Use {{ENTRY}}", Topics: map[string]string{"custom-topic": "Task {{ENTRY}}"}, Workflow: "Run {{ENTRY}}"}, Restricted: &guidance.ToolText{Topics: map[string]string{"remote-only": "Remote {{ENTRY}}"}}}
	declaration := func(g *guidance.Tool) extension.Extension {
		return extension.Extension{Name: "example", Tools: []platform.Tool{{Name: "example", Executable: "missing-program", Guidance: g}}}
	}
	selected, err := extension.Compose(declaration(original))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := extensions.Catalog(selected)
	original.Default.Topics["custom-topic"] = "mutated"
	original.Restricted.Topics["remote-only"] = "mutated"
	snapshot, _ := c.ToolGuidance("example")
	snapshot.Default.Topics["custom-topic"] = "mutated-again"
	snapshot.Restricted.Topics["remote-only"] = "mutated-again"
	for _, tc := range []struct {
		topic      string
		restricted bool
		want       string
	}{{"", false, "Use account-exact"}, {"custom-topic", false, "Task account-exact"}, {"remote-only", true, "Remote account-exact"}} {
		data, err := c.ReadToolSkill("example", "account-exact", tc.topic, tc.restricted)
		if err != nil || string(data) != tc.want {
			t.Fatal(tc, string(data), err)
		}
	}
	for _, tc := range []struct {
		name, topic string
		restricted  bool
	}{{"example", "unknown", false}, {"example", "../custom-topic", false}, {"example", "", true}, {"absent", "custom-topic", false}, {"example", "custom-topic", true}} {
		if _, err := c.ReadToolSkill(tc.name, "account-exact", tc.topic, tc.restricted); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(tc, err)
		}
	}
	// Expansion is bounded too, including a topic-only restricted variant.
	if data, err := c.ReadToolSkill("example", strings.Repeat("x", platforms.GuidanceLimit), "", false); err == nil || data != nil {
		t.Fatal("expanded resource was truncated or accepted", err)
	}
	for _, g := range []*guidance.Tool{
		{}, {Default: guidance.ToolText{Skill: " "}}, {Default: guidance.ToolText{Skill: "{{TOKEN}}"}},
		{Default: guidance.ToolText{Topics: map[string]string{"../file": "text"}}},
		{Default: guidance.ToolText{Topics: map[string]string{"declared": ""}}},
		{Default: guidance.ToolText{Skill: strings.Repeat("x", platforms.GuidanceLimit+1)}},
		{Default: guidance.ToolText{Skill: "valid", ActionHelp: map[string]string{"other": "invalid"}}},
		{Default: guidance.ToolText{Skill: "valid"}, Restricted: &guidance.ToolText{}},
	} {
		if _, err := extension.Compose(declaration(g)); err == nil {
			t.Fatal("invalid declaration accepted", g)
		}
	}
	if _, err := extension.Compose(declaration(original), extension.Extension{Name: "duplicate", Tools: []platform.Tool{{Name: "example", Executable: "other"}}}); err == nil {
		t.Fatal("duplicate tool and guidance owner accepted")
	}
}

func TestPlatformGuidanceSnapshotsAndComposedLimit(t *testing.T) {
	original := gitlabplatform.Definition()
	c, err := platforms.NewCatalog(func() platforms.Definition { return original })
	if err != nil {
		t.Fatal(err)
	}
	original.Guidance.Setup["notifications"] = "MUTATED_RESOURCE_MARKER"
	snapshot, _ := c.PlatformGuidance("gitlab")
	snapshot.Setup["notifications"] = "MUTATED_RESOURCE_MARKER-again"
	defs := c.Definitions()
	defs[0].Guidance.Setup["notifications"] = "MUTATED_RESOURCE_MARKER-definitions"
	text, err := c.ReadPlatformSkill("notifications", nil)
	if err != nil || !strings.Contains(string(text), "GitLab notification prerequisites") || strings.Contains(string(text), "MUTATED_RESOURCE_MARKER") {
		t.Fatal("platform resource snapshot was mutable", err)
	}
	if _, ok := c.PlatformGuidance("lark"); ok {
		t.Fatal("unselected resource was restored")
	}
	tooLarge := gitlabplatform.Definition()
	tooLarge.Guidance.Setup = map[string]string{"notifications": strings.Repeat("x", platforms.GuidanceLimit-1)}
	c, err = platforms.NewCatalog(func() platforms.Definition { return tooLarge })
	if err != nil {
		t.Fatal("individual resource should fit", err)
	}
	if data, err := c.ReadPlatformSkill("notifications", nil); err == nil || data != nil {
		t.Fatal("composed resource was accepted or truncated", err)
	}
}

func TestPlatformGuidanceViewsPreserveSelectionAndOwnership(t *testing.T) {
	d := gitlabplatform.Definition()
	c, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	d.Guidance.Label = "mutated"
	d.Guidance.Onboarding.Request = "mutated"
	views := c.GuidanceViews(nil)
	if len(views) != 1 || views[0].Provider != "gitlab" || views[0].Label != "GitLab" || views[0].Onboarding.Request == "mutated" {
		t.Fatal(views)
	}
	views[0].Onboarding.Request = "mutated again"
	views[0].Tasks[0] = "mutated"
	if c.GuidanceViews(nil)[0].Onboarding.Request == "mutated again" || c.GuidanceViews(nil)[0].Tasks[0] == "mutated" {
		t.Fatal("mutable view escaped Catalog")
	}
	disabled := c.GuidanceViews(map[string]string{"gitlab": "Deployment unavailable"})[0]
	if disabled.Allowed || disabled.Onboarding != nil || disabled.Reason != "Deployment unavailable" || disabled.Summary == "" {
		t.Fatal(disabled)
	}
	empty, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if v := empty.GuidanceViews(nil); v == nil || len(v) != 0 {
		t.Fatal(v)
	}
}

func TestPlatformGuidanceOnboardingRequiresImplementedConnection(t *testing.T) {
	d := gitlabplatform.Definition()
	d.Connection = nil
	if _, err := platforms.NewCatalog(func() platforms.Definition { return d }); err == nil {
		t.Fatal("onboarding without connection accepted")
	}
	for _, bad := range []string{"", "\n", "Connect\nagain", "{{ENTRY}}", strings.Repeat("x", 1025)} {
		d = gitlabplatform.Definition()
		d.Guidance.Onboarding.Request = bad
		if _, err := platforms.NewCatalog(func() platforms.Definition { return d }); err == nil {
			t.Fatal("invalid onboarding accepted", bad)
		}
	}
}

func TestPlatformMemberExamplesPublicCloneAndProviderResources(t *testing.T) {
	d := gitlabplatform.Definition()
	c, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	original := d.Guidance.MemberExamples[0].Args[1]
	d.Guidance.MemberExamples[0].Args[1] = "MUTATED"
	snapshot, _ := c.PlatformGuidance("gitlab")
	snapshot.MemberExamples[0].Args[1] = "MUTATED_AGAIN"
	defs := c.Definitions()
	defs[0].Guidance.MemberExamples[0].Args[1] = "MUTATED_DEFINITION"
	got, _ := c.PlatformGuidance("gitlab")
	if got.MemberExamples[0].Args[1] != original {
		t.Fatal("example argv escaped Catalog")
	}
	data, err := c.ReadPlatformSkillForProvider("configuration", "gitlab", nil)
	if err != nil || !strings.Contains(string(data), got.MemberExamples[0].Command()) || strings.Contains(string(data), "MUTATED") {
		t.Fatal(string(data), err)
	}
	disabled, err := c.ReadPlatformSkillForProvider("configuration", "gitlab", map[string]string{"gitlab": "DISABLED_DEPLOYMENT"})
	if err != nil || !strings.Contains(string(disabled), "DISABLED_DEPLOYMENT") || strings.Contains(string(disabled), got.MemberExamples[0].Command()) {
		t.Fatal(string(disabled), err)
	}
	if _, err := c.ReadPlatformSkillForProvider("configuration", "lark", nil); err == nil {
		t.Fatal("unselected resource exposed")
	}
	d = gitlabplatform.Definition()
	d.Guidance.MemberExamples[0].Action = "invented"
	if _, err := platforms.NewCatalog(func() platforms.Definition { return d }); err == nil {
		t.Fatal("unsupported use accepted")
	}
}
