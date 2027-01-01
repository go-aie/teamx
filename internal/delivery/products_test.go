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
		name, id                     string
		platforms, bundled, programs []string
		routing                      bool
	}{
		{"core", "1e328d1ea02e844427da05ac3870c6086d167372fb291b5c170043232c9e06ca", []string{}, []string{"node", "dsh"}, nil, false},
		{"standard", "9a9d8d55433aa86fad96c63d77e59f2919b12b6b94bec1560687881dfbd267e5", []string{"gitlab", "lark"}, []string{"node", "dsh", "glab", "lark-cli"}, []string{"bin/teamx-gitlab"}, false},
		{"opencsg", "b724e9adb87634d1f77ee6fa41329eee40bb5048e213bfdfd7ba7f696e20ddb1", []string{"gitlab", "lark", "scion"}, []string{"node", "dsh", "glab", "lark-cli", "scn"}, []string{"bin/teamx-gitlab", "bin/teamx-scion"}, true},
		{"full", "ff0119a607cb3c16bd1df86d3a4c724c2781fbb01986092b770e54c0ae1b314b", []string{"gitlab", "gmail", "lark", "scion"}, []string{"node", "dsh", "glab", "lark-cli", "scn", "git"}, []string{"bin/teamx-gitlab", "bin/teamx-scion"}, true},
	} {
		profile := tc.name
		c, err := ProductComposition(profile)
		if err != nil || c.ID != tc.id || !IsProductDefault(profile, c) || c.Default || c.ResourceVariant != "selected/v1" || IsProductDefault(profile, legacy) ||
			!slices.Equal(c.Platforms, tc.platforms) || slices.Contains(c.Entries, "github.com/go-aie/teamx/builtin/modelrouting/opencsg") != tc.routing {
			t.Fatal(profile, c, err)
		}
		for _, target := range []string{"darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64"} {
			archive := Manifest{Profile: profile, Target: target, Composition: &c}
			service := profile == "standard" || profile == "opencsg"
			if archive.ServiceArchive() != service || archive.OnlineUpgrade() != service {
				t.Fatal("service target changed", profile, target)
			}
			archive.Composition = nil
			if archive.ServiceArchive() != (profile == "standard") || archive.OnlineUpgrade() {
				t.Fatal("historical archive eligibility changed", profile, target)
			}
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
		{"application_plugins": nil}, {"application_plugins": []string{"unknown"}}, {"application_plugins": []string{"teamx/model-gateway/opencsg"}},
		{"supply": "unknown"}, {"service_targets": nil}, {"service_targets": []string{"windows-arm64"}},
		{"service_targets": []string{"linux-amd64", "linux-amd64"}},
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

func TestProductSupplyDoesNotGrantServiceOrChannelAccess(t *testing.T) {
	saved := policy
	t.Cleanup(func() { policy = saved })
	policy = parsePolicy(policyJSON)
	// An independent name may even have the same composition as standard.
	product := policy.ProductDefaults["standard"]
	product.ServiceTargets = []string{}
	policy.ProductDefaults["custom"] = product
	c, err := ProductComposition("custom")
	if err != nil || !IsProductDefault("standard", c) {
		t.Fatal(c, err)
	}
	plan, err := Resolve("custom", &c)
	if err != nil || plan.Profile != "custom" || !slices.Equal(plan.BundledDependencies, []string{"node", "dsh", "glab", "lark-cli"}) {
		t.Fatal(plan, err)
	}
	archive := Manifest{Profile: "custom", Target: "linux-amd64", Composition: &c}
	if ServiceProfile(archive.Profile) || archive.ServiceArchive() {
		t.Fatal("service inherited from supply")
	}
	product.ServiceTargets = []string{archive.Target}
	policy.ProductDefaults["custom"] = product
	if !archive.ServiceArchive() || archive.OnlineUpgrade() || HistoricalMigrationTarget(archive.Profile) {
		t.Fatal("service access changed download or migration scope")
	}
	archive.Target = "darwin-arm64"
	if archive.ServiceArchive() {
		t.Fatal("unlisted service target")
	}
	archive.Target, archive.Composition = "linux-amd64", nil
	if archive.ServiceArchive() {
		t.Fatal("missing composition for new product")
	}
}

func TestApplicationProductAndManifestIdentity(t *testing.T) {
	saved := policy
	t.Cleanup(func() { policy = saved })
	policy = parsePolicy(policyJSON)
	standard, _ := ProductComposition("standard")
	product := policy.ProductDefaults["standard"]
	product.ApplicationPlugins = applicationPlugins{"teamx/auth/local"}
	policy.ProductDefaults["custom"] = product
	local, err := ProductComposition("custom")
	if err != nil || local.ID != "2af0746dd7b3651dc446407df30660ac1916d76f2d2c32dda2d5bf267e652bb7" ||
		!IsProductDefault("custom", local) || IsProductDefault("standard", local) {
		t.Fatal(local, err)
	}
	product.ApplicationPlugins = applicationPlugins{}
	policy.ProductDefaults["custom"] = product
	empty, err := ProductComposition("custom")
	if err != nil || !slices.Equal(empty.Entries, standard.Entries) || empty.ID == standard.ID || empty.Validate() != nil {
		t.Fatal(empty, err)
	}
	for _, c := range []Composition{standard, empty, local} {
		if c.ID == local.ID {
			c.Entries = standard.Entries
		} else {
			c.ApplicationPlugins = local.ApplicationPlugins
		}
		c.ID = c.digest()
		if c.Validate() == nil {
			t.Fatal("accepted unbound plugin list", c)
		}
	}
}
