package delivery

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

func TestOptionalKnownPlatformKeepsLegacyDefault(t *testing.T) {
	before := DefaultComposition()
	original := policy
	t.Cleanup(func() { policy = original })
	policy.Platforms = maps.Clone(policy.Platforms)
	// Same static schema as an independently contributed platform, without
	// giving its provider any default account/runtime authorization.
	entry := policy.Platforms["lark"]
	entry.Dependency = "author-native"
	entry.Programs = []Program{{Package: "./author", Destination: "bin/author"}}
	policy.Platforms["another-author"] = entry
	if !reflect.DeepEqual(before, DefaultComposition()) {
		t.Fatal("legacy/full identity expanded")
	}
	legacy, err := Resolve("standard", nil)
	if err != nil || slices.Contains(legacy.HostDependencies, "author-native") {
		t.Fatal("legacy manifest acquired optional dependency", err)
	}
	optional := Composition{SchemaVersion: 1, Platforms: []string{"another-author"}, Entries: []string{"github.com/go-aie/teamx/builtin/platforms/another-author"}, FixedBase: before.FixedBase, ResourceVariant: before.ResourceVariant}
	optional.ID = optional.digest()
	if err := optional.Validate(); err != nil {
		t.Fatal(err)
	}
	plan, err := Resolve("core", &optional)
	if err != nil || !slices.Contains(plan.HostDependencies, "author-native") || !reflect.DeepEqual(plan.Programs, entry.Programs) {
		t.Fatal("optional supply lost", plan, err)
	}
	optional.Default = true
	if optional.Validate() == nil {
		t.Fatal("optional platform claimed default channel")
	}
}
