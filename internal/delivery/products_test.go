package delivery

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestProductDefaultsKeepHistoricalComposition(t *testing.T) {
	legacy := DefaultComposition()
	// From an archived three-platform standard manifest. Missing compositions
	// must still resolve to exactly the same upgrade identity.
	if legacy.ID != "a9850c0ab578857cef58ecad7966c22cb5880d4e9f39c98380217d3ff3de443c" {
		t.Fatal("historical identity changed", legacy)
	}
	for _, tc := range []struct {
		name                         string
		platforms, bundled, programs []string
		routing                      bool
	}{
		{"core", []string{}, []string{"node", "dsh"}, nil, false},
		{"standard", []string{"gitlab", "lark"}, []string{"node", "dsh", "glab", "lark-cli"}, []string{"bin/teamx-gitlab"}, false},
		{"opencsg", []string{"gitlab", "lark", "scion"}, []string{"node", "dsh", "glab", "lark-cli", "scn"}, []string{"bin/teamx-gitlab", "bin/teamx-scion"}, true},
		{"full", []string{"gitlab", "gmail", "lark", "scion"}, []string{"node", "dsh", "glab", "lark-cli", "scn", "git"}, []string{"bin/teamx-gitlab", "bin/teamx-scion"}, true},
	} {
		profile := tc.name
		c, err := ProductComposition(profile)
		if err != nil || !IsProductDefault(profile, c) || c.Default || c.ResourceVariant != "selected/v1" || IsProductDefault(profile, legacy) ||
			!slices.Equal(c.Platforms, tc.platforms) || slices.Contains(c.Entries, autoEntry) != tc.routing {
			t.Fatal(profile, c, err)
		}
		plan, err := Resolve(profile, &c)
		if err != nil || len(plan.HostDependencies) != 0 || !slices.Equal(plan.BundledDependencies, tc.bundled) ||
			!slices.Equal(programDestinations(plan.Programs), tc.programs) {
			t.Fatal(profile, plan, err)
		}
		historical, err := Resolve(profile, nil)
		if err != nil || len(historical.Platforms) != 3 || profile == "standard" && (!slices.Contains(historical.BundledDependencies, "scn") || len(historical.Programs) != 2) {
			t.Fatal("missing composition was reinterpreted", historical, err)
		}
	}
	c, _ := ProductComposition("opencsg")
	c.Default = true
	if c.Validate() == nil {
		t.Fatal("model routing misidentified as historical default")
	}
	c.Entries[0] = "github.com/go-aie/teamx/builtin/modelrouting/unknown"
	c.Default = false
	c.ID = c.digest()
	if c.Validate() == nil {
		t.Fatal("unknown model routing accepted")
	}
	c, _ = ProductComposition("core")
	c.ResourceVariant = "legacy-full/v1"
	c.ID = c.digest()
	if IsProductDefault("core", c) {
		t.Fatal("wrong resource variant accepted")
	}
	c, _ = ProductComposition("core")
	c.Entries = append(c.Entries, "example.com/author/extension")
	c.ID = c.digest()
	if IsProductDefault("core", c) {
		t.Fatal("custom extension accepted as product")
	}
	if IsProductDefault("invalid", legacy) {
		t.Fatal("unknown profile")
	}
	saved := policy
	t.Cleanup(func() { policy = saved })
	policy.ProductDefaults = nil
	for _, profile := range []string{"core", "standard", "opencsg", "full"} {
		c, err := ProductComposition(profile)
		if err != nil || !reflect.DeepEqual(c, legacy) {
			t.Fatal("old policy changed", c, err)
		}
	}
}

func TestProductPolicyValidation(t *testing.T) {
	for _, value := range []any{nil, []any{}, map[string]any{}, map[string]any{"core": map[string]any{"platforms": []string{}, "resource_variant": "selected/v1"}}} {
		t.Run("invalid-map", func(t *testing.T) {
			var raw map[string]any
			_ = json.Unmarshal(policyJSON, &raw)
			raw["product_defaults"] = value
			data, _ := json.Marshal(raw)
			defer func() {
				if recover() == nil {
					t.Fatal("invalid product defaults accepted")
				}
			}()
			parsePolicy(data)
		})
	}
	for _, change := range []map[string]any{
		{"platforms": nil}, {"platforms": []string{"unknown"}}, {"platforms": []string{"lark", "gitlab"}},
		{"platforms": []string{"lark", "lark"}}, {"resource_variant": "unknown"}, {"model_routing": "unknown"}, {"extra": true},
	} {
		t.Run("invalid-selection", func(t *testing.T) {
			var raw map[string]any
			_ = json.Unmarshal(policyJSON, &raw)
			entry := raw["product_defaults"].(map[string]any)["core"].(map[string]any)
			for key, value := range change {
				entry[key] = value
			}
			data, _ := json.Marshal(raw)
			defer func() {
				if recover() == nil {
					t.Fatal("invalid selection accepted", change)
				}
			}()
			parsePolicy(data)
		})
	}
}
