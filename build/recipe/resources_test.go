package recipe

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDefaultResourceInventoryMatchesLegacyAndCheckedInEmbed(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	want, err := DefaultWebEmbed(root)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(filepath.Join(root, webEmbed))
	if err != nil || !bytes.Equal(want, actual) {
		t.Fatalf("regenerate default embed: %v", err)
	}
	manifestRaw, err := os.ReadFile(filepath.Join(root, webManifest))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := parseWebInventory(manifestRaw)
	if err != nil {
		t.Fatal(err)
	}
	legacy := map[string]bool{}
	for _, pattern := range strings.Fields(strings.Split(strings.Split(legacyWebEmbed, "//go:embed ")[1], "\n")[0]) {
		files, err := filepath.Glob(filepath.Join(root, "internal/web", pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			rel, _ := filepath.Rel(filepath.Join(root, "internal/web"), name)
			if !optionalWebAsset(inventory, filepath.ToSlash(rel), developmentPlatforms) {
				legacy[filepath.ToSlash(rel)] = true
			}
		}
	}
	generated := map[string]bool{}
	for _, line := range strings.Split(string(want), "\n") {
		if name, ok := strings.CutPrefix(line, "//go:embed "); ok {
			generated[name] = true
		}
	}
	if !reflect.DeepEqual(legacy, generated) {
		t.Fatal("default effective resource set changed")
	}
}

func TestResourceDerivationBoundaries(t *testing.T) {
	manifest := []byte(`{"schema_version":1,"assets":["assets/a.mjs"]}`)
	for _, change := range []string{"none", "traversal", "glob", "duplicate", "extra-go", "missing", "unknown-schema", "extra-json"} {
		t.Run(change, func(t *testing.T) {
			original := map[string][]byte{
				webManifest: manifest, webEmbed: []byte(legacyWebEmbed),
				"internal/web/assets/a.mjs":       []byte("selected"),
				"internal/web/assets/unowned.mjs": []byte("unselected"),
				"boot/main.go":                    []byte("business source stays byte-for-byte"),
			}
			switch change {
			case "traversal":
				original[webManifest] = []byte(`{"schema_version":1,"assets":["assets/../go.mod"]}`)
			case "glob":
				original[webManifest] = []byte(`{"schema_version":1,"assets":["assets/*.mjs"]}`)
			case "duplicate":
				original[webManifest] = []byte(`{"schema_version":1,"assets":["assets/a.mjs","assets/a.mjs"]}`)
			case "extra-go":
				original[webEmbed] = append(original[webEmbed], []byte("var businessState = 1\n")...)
			case "missing":
				delete(original, "internal/web/assets/a.mjs")
			case "unknown-schema":
				original[webManifest] = []byte(`{"schema_version":3,"assets":["assets/a.mjs"]}`)
			case "extra-json":
				original[webManifest] = append(append([]byte{}, manifest...), []byte(` {}`)...)
			}
			derived, view, err := deriveResources(original, "/explicit/view")
			if change != "none" {
				if err == nil {
					t.Fatal("accepted " + change)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, exists := derived["internal/web/assets/unowned.mjs"]; exists {
				t.Fatal("unowned resource exported")
			}
			if !bytes.Equal(derived["boot/main.go"], original["boot/main.go"]) || len(view.Transforms) != 2 {
				t.Fatalf("%+v", view)
			}
			_, repeated, err := deriveResources(original, view.Directory)
			if err != nil || !reflect.DeepEqual(view, repeated) {
				t.Fatal("non-repeatable derivation")
			}
		})
	}
}

func TestResourceReadRejectsSymlinkAndEscapes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "original"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "original"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../original", "link", "/absolute", "bad\\path"} {
		if _, err := resourceRead(root, name); err == nil {
			t.Fatal("accepted unsafe input " + name)
		}
	}
}

func TestResourceViewRejectsOriginalAndDerivedDrift(t *testing.T) {
	for _, change := range []string{"none", "original", "original-extra", "derived", "derived-extra", "rules", "symlink", "collision"} {
		t.Run(change, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			write := func(name, contents string) {
				t.Helper()
				file := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(contents), 0644); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", "module "+TeamXModule+"\n\ngo 1.27\n")
			write("go.sum", "")
			write("packaging/dependencies.lock.json", "{}")
			write("boot/main.go", "package boot\nimport _ \""+TeamXModule+"/internal/web\"\n")
			write("extension/main.go", "package extension\n")
			write(webManifest, `{"schema_version":1,"assets":["assets/a.mjs"]}`)
			embed, err := DefaultWebEmbed(root)
			if err != nil {
				t.Fatal(err)
			}
			write(webEmbed, string(embed))
			write("internal/web/assets/a.mjs", "original")
			write("internal/web/assets/unowned.mjs", "unselected")
			n := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":[]}`)
			r := BuildRecipe{Normalized: n, Source: Source{Directory: root}}
			view, err := createResourceView(t.Context(), r, filepath.Join(t.TempDir(), "source-view"))
			if err != nil {
				t.Fatal(err)
			}
			r.Resources = view
			switch change {
			case "original":
				write("internal/web/assets/a.mjs", "changed outside Git identity")
			case "original-extra":
				write("boot/extra.go", "package boot\nvar extra = 1\n")
			case "derived":
				if err := os.WriteFile(filepath.Join(view.Directory, "internal/web/assets/a.mjs"), []byte("changed"), 0644); err != nil {
					t.Fatal(err)
				}
			case "derived-extra":
				if err := os.WriteFile(filepath.Join(view.Directory, "extra.go"), []byte("package extra\n"), 0644); err != nil {
					t.Fatal(err)
				}
			case "rules":
				view.Generator = "other/v1"
			case "symlink":
				file := filepath.Join(view.Directory, "internal/web/assets/a.mjs")
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(root, "internal/web/assets/a.mjs"), file); err != nil {
					t.Fatal(err)
				}
			case "collision":
				if _, err := createResourceView(t.Context(), r, view.Directory); err == nil {
					t.Fatal("overwrote existing view")
				}
			}
			err = verifyResourceView(t.Context(), r)
			if change == "none" || change == "collision" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("accepted changed " + change)
			}
		})
	}
}
