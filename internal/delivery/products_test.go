package delivery

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestProductDefaultsKeepHistoricalComposition(t *testing.T) {
	legacy := DefaultComposition()
	for _, profile := range []string{"core", "standard", "full"} {
		c, err := ProductComposition(profile)
		if err != nil || c.Validate() != nil || !IsProductDefault(profile, c) {
			t.Fatal(profile, c, err)
		}
		if profile == "core" {
			if c.Default || len(c.Platforms) != 0 || c.ResourceVariant != "selected/v1" || c.ID == legacy.ID {
				t.Fatal(c)
			}
			plan, err := Resolve(profile, &c)
			if err != nil || len(plan.Programs) != 0 || len(plan.HostDependencies) != 0 || !reflect.DeepEqual(plan.BundledDependencies, []string{"node", "dsh"}) {
				t.Fatal(plan, err)
			}
		} else if profile == "full" {
			if c.Default || !reflect.DeepEqual(c.Platforms, []string{"gitlab", "gmail", "lark", "scion"}) || c.ResourceVariant != "selected/v1" || c.ID == legacy.ID {
				t.Fatal("full must include Gmail with selected resources", c)
			}
		} else if !reflect.DeepEqual(c, legacy) {
			t.Fatal("standard identity changed", c, legacy)
		}
		historical, err := Resolve(profile, nil)
		if err != nil || len(historical.Platforms) != 3 {
			t.Fatal("missing composition was reinterpreted", historical, err)
		}
	}
	c, _ := ProductComposition("core")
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
	for _, profile := range []string{"core", "standard", "full"} {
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
		{"platforms": []string{"lark", "lark"}}, {"resource_variant": "unknown"}, {"extra": true},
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
