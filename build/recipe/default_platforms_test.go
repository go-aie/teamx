package recipe

import (
	"encoding/json"
	"maps"
	"reflect"
	"testing"
)

func TestKnownPlatformDoesNotExpandDefaultIdentity(t *testing.T) {
	before := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0"}`)
	saved, savedNames := platformDelivery, platforms
	t.Cleanup(func() { platformDelivery, platforms = saved, savedNames })
	platformDelivery = maps.Clone(platformDelivery)
	platformDelivery["another-author"] = deliveryEntry{Dependency: "author-native", Programs: []Program{{Package: "./author", Destination: "bin/author"}}}
	platforms = platformNames()
	after := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0"}`)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("known platform expanded default identity")
	}
	selected := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":["another-author"],"resource_variant":"selected/v1"}`)
	if selected.Composition.Default || len(Programs(selected)) != 1 {
		t.Fatal("optional platform cannot be selected independently")
	}
	none := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":[]}`)
	if len(Programs(none)) != 0 {
		t.Fatal("empty selection supplies optional helper")
	}
	// Existing static descriptions retain their original complete set.
	var legacy map[string]any
	if err := json.Unmarshal(platformDeliveryJSON, &legacy); err != nil {
		t.Fatal(err)
	}
	// A legacy description contains the original full/default set, never
	// later optional keys introduced by schema 2.
	legacyEntries := map[string]deliveryEntry{}
	for _, name := range defaultPlatforms {
		legacyEntries[name] = saved[name]
	}
	legacy["platforms"] = legacyEntries
	legacy["schema_version"] = 1
	delete(legacy, "default_platforms")
	delete(legacy, "product_defaults")
	raw, _ := json.Marshal(legacy)
	if !reflect.DeepEqual(parseDeliveryPolicy(raw).DefaultPlatforms, defaultPlatforms) {
		t.Fatal("legacy description changed meaning")
	}
}

func TestProductPolicyDoesNotChangeExplicitRecipes(t *testing.T) {
	for _, profile := range []string{"core", "standard", "opencsg", "full"} {
		explicit := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","profile":"`+profile+`"}`)
		if explicit.ModelRouting != "" || !explicit.Composition.Default || explicit.Composition.ResourceVariant != ResourceVariant || len(explicit.Composition.Platforms) != 3 {
			t.Fatal(explicit)
		}
	}
	for _, selection := range []string{`null`, `{}`, `{"core":{"platforms":[],"resource_variant":"selected/v1"}}`,
		`{"custom":{"platforms":[],"resource_variant":"selected/v1","supply":"missing","service_targets":[]}}`,
		`{"../custom":{"platforms":[],"resource_variant":"selected/v1","supply":"core","service_targets":[]}}`,
		`{"custom":{"platforms":[],"resource_variant":"selected/v1","supply":"core","service_targets":["bogus"]}}`} {
		t.Run(selection, func(t *testing.T) {
			var raw map[string]json.RawMessage
			_ = json.Unmarshal(platformDeliveryJSON, &raw)
			raw["product_defaults"] = json.RawMessage(selection)
			data, _ := json.Marshal(raw)
			defer func() {
				if recover() == nil {
					t.Fatal("invalid product defaults accepted")
				}
			}()
			parseDeliveryPolicy(data)
		})
	}
}

func TestProductHostSupplyKeepsSelectedHelpers(t *testing.T) {
	saved := deliveryDescription
	t.Cleanup(func() { deliveryDescription = saved })
	deliveryDescription = parseDeliveryPolicy(platformDeliveryJSON)
	product := deliveryDescription.ProductDefaults["standard"]
	product.Supply = "core"
	deliveryDescription.ProductDefaults["custom"] = product
	n := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","profile":"custom","platforms":["gitlab","lark"],"resource_variant":"selected/v1"}`)
	if n.PlatformProgramSupply != "host" || n.binaryName("linux-amd64", "dev") != "teamx-dev-linux-amd64-custom" ||
		!reflect.DeepEqual(Programs(n), []Program{{Package: "./tools/gitlab", Destination: "bin/teamx-gitlab"}}) {
		t.Fatal(n)
	}
}
