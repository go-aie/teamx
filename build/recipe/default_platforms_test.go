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
	raw, _ := json.Marshal(legacy)
	if !reflect.DeepEqual(parseDeliveryPolicy(raw).DefaultPlatforms, defaultPlatforms) {
		t.Fatal("legacy description changed meaning")
	}
}
