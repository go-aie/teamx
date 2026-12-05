package recipe

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func webFixture(t *testing.T) map[string][]byte {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, webManifest))
	if err != nil {
		t.Fatal(err)
	}
	m, err := parseWebInventory(raw)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	names := []string{webManifest, webEmbed, contributionTemplate}
	for _, name := range m.Assets {
		names = append(names, "internal/web/"+name)
	}
	for _, name := range names {
		files[name], err = resourceRead(root, name)
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func TestSelectedResourceClosure(t *testing.T) {
	original := webFixture(t)
	m, _ := parseWebInventory(original[webManifest])
	for mask := 0; mask < 1<<len(platforms); mask++ {
		selected := []string{}
		for i, p := range platforms {
			if mask&(1<<i) != 0 {
				selected = append(selected, p)
			}
		}
		t.Run(strings.Join(selected, "+"), func(t *testing.T) {
			derived, view, err := deriveResources(original, "/explicit/view", selected)
			if err != nil {
				t.Fatal(err)
			}
			for provider, names := range m.Platforms {
				for _, name := range names {
					_, ok := derived["internal/web/"+name]
					if ok != slices.Contains(selected, provider) {
						t.Fatalf("ownership %s", name)
					}
				}
			}
			for name, raw := range original {
				if slices.Equal(selected, developmentPlatforms) && !optionalWebAsset(m, strings.TrimPrefix(name, "internal/web/"), developmentPlatforms) && !bytes.Equal(raw, derived[name]) {
					t.Fatalf("default compiler bytes changed: %s", name)
				}
			}
			_, again, err := deriveResources(original, view.Directory, selected)
			if err != nil || !reflect.DeepEqual(view, again) {
				t.Fatal("non-repeatable", err)
			}
			if !bytes.Equal(derived["internal/web/assets/index.html"], original["internal/web/assets/index.html"]) {
				t.Fatal("shared HTML rewritten")
			}
		})
	}
}

func TestSelectedResourceRefusals(t *testing.T) {
	for _, change := range []string{"default-js", "template", "css", "reference", "ownership", "schema"} {
		t.Run(change, func(t *testing.T) {
			original := webFixture(t)
			switch change {
			case "default-js":
				original[contributionAsset] = append(original[contributionAsset], []byte("extra();")...)
			case "template":
				original[contributionTemplate] = []byte("{{.Unexpected}}")
			case "css":
				original["internal/web/assets/style.css"] = []byte("@import 'unknown';")
			case "reference":
				original["internal/web/assets/application.mjs"] = []byte(`import "./features/lark-settings.mjs";`)
			default:
				var m webInventory
				_ = json.Unmarshal(original[webManifest], &m)
				if change == "ownership" {
					m.Platforms["unknown"] = m.Platforms["lark"]
					delete(m.Platforms, "lark")
				} else {
					m.SchemaVersion = 1
				}
				original[webManifest] = jsonFile(m)
			}
			if _, _, err := deriveResources(original, "/view", []string{}); err == nil {
				t.Fatal("accepted " + change)
			}
		})
	}
}

func TestSelectedResourceIdentity(t *testing.T) {
	legacy := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":[]}`)
	selected := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":[],"resource_variant":"selected/v1"}`)
	if legacy.Composition.ID == selected.Composition.ID {
		t.Fatal("resource variant missing from upgrade boundary")
	}
	if _, err := Decode(strings.NewReader(`{"schema_version":1,"teamx_version":"v0.0.0","resource_variant":"future"}`)); err == nil {
		t.Fatal("unknown variant accepted")
	}
}

func TestOptionalResourcesDoNotExpandLegacyOrSourceDefaults(t *testing.T) {
	original := webFixture(t)
	saved, savedNames := platformDelivery, platforms
	t.Cleanup(func() { platformDelivery, platforms = saved, savedNames })
	platformDelivery = map[string]deliveryEntry{}
	for key, value := range saved {
		platformDelivery[key] = value
	}
	platformDelivery["extra-author"] = deliveryEntry{Dependency: "extra-native"}
	platforms = platformNames()
	var inventory webInventory
	if err := json.Unmarshal(original[webManifest], &inventory); err != nil {
		t.Fatal(err)
	}
	owned := []string{"assets/features/extra-author.mjs", "assets/styles/extra-author.css"}
	inventory.Platforms["extra-author"] = owned
	inventory.Assets = append(inventory.Assets, owned...)
	slices.Sort(inventory.Assets)
	original[webManifest] = jsonFile(inventory)
	original["internal/web/"+owned[0]] = []byte("export const marker='EXTRA_AUTHOR_ONLY';\n")
	original["internal/web/"+owned[1]] = []byte("/* EXTRA_AUTHOR_STYLE */\n")
	original[contributionTemplate] = append([]byte(`{{if index .Selected "extra-author"}}import "./features/extra-author.mjs";
{{end}}`), original[contributionTemplate]...)
	var err error
	original[webEmbed], err = defaultWebEmbed(original[webManifest])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(original[webEmbed], []byte("extra-author")) {
		t.Fatal("ordinary default source acquired optional embed")
	}
	for mask := range 1 << len(platforms) {
		selected := []string{}
		for i, p := range platforms {
			if mask&(1<<i) != 0 {
				selected = append(selected, p)
			}
		}
		n, err := Normalize(Recipe{SchemaVersion: 1, TeamXVersion: "v0.0.0", Platforms: &selected, ResourceVariant: SelectedResources})
		if err != nil {
			t.Fatal(err)
		}
		files, _, err := deriveRecipeResources(original, "/explicit/view", BuildRecipe{Normalized: n})
		if err != nil {
			t.Fatal(mask, err)
		}
		_, has := files["internal/web/"+owned[0]]
		if has != slices.Contains(selected, "extra-author") {
			t.Fatal("selected optional bytes mismatch", mask)
		}
	}
	for _, selected := range [][]string{defaultPlatforms, {}, {"scion"}, {"extra-author"}} {
		n, err := Normalize(Recipe{SchemaVersion: 1, TeamXVersion: "v0.0.0", Platforms: &selected})
		if err != nil {
			t.Fatal(err)
		}
		files, _, err := deriveRecipeResources(original, "/explicit/view", BuildRecipe{Normalized: n})
		if err != nil {
			t.Fatal(selected, err)
		}
		_, has := files["internal/web/"+owned[0]]
		if has != slices.Contains(selected, "extra-author") {
			t.Fatal("legacy optional bytes mismatch", selected)
		}
		for _, name := range inventory.Platforms["lark"] {
			if _, ok := files["internal/web/"+name]; !ok {
				t.Fatal("legacy full dropped original platform resources", selected, name)
			}
		}
	}
	// A second optional declaration exercises stable static CSS order. Neither
	// provider adds a default import or a shared native handler.
	platformDelivery["second-author"] = deliveryEntry{Dependency: "second-native"}
	platforms = platformNames()
	second := []string{"assets/features/second-author.mjs", "assets/styles/second-author.css"}
	inventory.Platforms["second-author"] = second
	inventory.Assets = append(inventory.Assets, second...)
	slices.Sort(inventory.Assets)
	original[webManifest] = jsonFile(inventory)
	original["internal/web/"+second[0]] = []byte("export const second='SECOND_AUTHOR_ONLY';\n")
	original["internal/web/"+second[1]] = []byte("/* SECOND_AUTHOR_STYLE */\n")
	original[contributionTemplate] = append([]byte(`{{if index .Selected "second-author"}}import "./features/second-author.mjs";
{{end}}`), original[contributionTemplate]...)
	original[webEmbed], err = defaultWebEmbed(original[webManifest])
	if err != nil {
		t.Fatal(err)
	}
	selected := []string{"second-author", "extra-author"}
	n, err := Normalize(Recipe{SchemaVersion: 1, TeamXVersion: "v0.0.0", Platforms: &selected, ResourceVariant: SelectedResources})
	if err != nil {
		t.Fatal(err)
	}
	first, view, err := deriveRecipeResources(original, "/explicit/view", BuildRecipe{Normalized: n})
	if err != nil {
		t.Fatal(err)
	}
	css := string(first["internal/web/assets/style.css"])
	if strings.Index(css, "./styles/extra-author.css") >= strings.Index(css, "./styles/second-author.css") {
		t.Fatal("optional style order is unstable")
	}
	for range 10 {
		again, next, err := deriveRecipeResources(original, "/explicit/view", BuildRecipe{Normalized: n})
		if err != nil || !reflect.DeepEqual(first, again) || !reflect.DeepEqual(view, next) {
			t.Fatal("multiple optional declarations are not repeatable", err)
		}
	}

}
