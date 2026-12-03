package delivery

import "testing"

func TestResourceVariantKeepsLegacyDefaultAndUpgradeIdentity(t *testing.T) {
	legacy := DefaultComposition()
	selected := DefaultComposition()
	selected.ResourceVariant = "selected/v1"
	selected.ID = selected.digest()
	for _, c := range []Composition{legacy, selected} {
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		if _, err := Resolve("standard", &c); err != nil {
			t.Fatal(err)
		}
	}
	if legacy.ID == selected.ID || !legacy.Default || !selected.Default {
		t.Fatal("resource variant lost from upgrade identity")
	}
	selected.ResourceVariant = "future/v2"
	selected.ID = selected.digest()
	if err := selected.Validate(); err == nil {
		t.Fatal("unknown resource variant accepted")
	}
}
