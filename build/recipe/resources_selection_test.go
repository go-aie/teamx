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
	for mask := 0; mask < 8; mask++ {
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
				if mask == 7 && !bytes.Equal(raw, derived[name]) {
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
