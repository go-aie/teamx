package recipe

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	builder "github.com/RussellLuo/gordis/build"
)

func TestAcceptanceRejectsDifferentIdentityAndChangedInputs(t *testing.T) {
	for _, change := range []string{"none", "selection", "application", "routing", "binary", "record", "recipe", "generated", "input", "source", "target", "schema", "request"} {
		t.Run(change, func(t *testing.T) {
			source, delivery := t.TempDir(), t.TempDir()
			write := func(base, path string, data []byte) {
				t.Helper()
				name := filepath.Join(base, path)
				if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, data, 0644); err != nil {
					t.Fatal(err)
				}
			}
			write(source, "go.mod", []byte("module "+TeamXModule+"\n\ngo 1.27\n"))
			write(source, "packaging/dependencies.lock.json", []byte(`{"build_tools":{"go":{"version":"1.27.1"}}}`))
			write(source, "input.go", []byte("package fixture\n"))
			write(source, ".gitignore", []byte("ignored-input\n"))
			write(source, "ignored-input", []byte("original"))
			for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture"}} {
				c := exec.Command("git", args...)
				c.Dir = source
				c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
				if raw, err := c.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, raw)
				}
			}
			n := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0"}`)
			s, err := inspectSource(t.Context(), source)
			if err != nil {
				t.Fatal(err)
			}
			meta, _ := metadata(t.Context(), n, s)
			r := BuildRecipe{Normalized: n, Source: s, Metadata: meta, Target: runtime.GOOS + "-" + runtime.GOARCH}
			request, adapter := prepare(t.Context(), r, delivery)
			plan := builder.Plan{}
			for _, pkg := range request.Packages {
				plan.Packages = append(plan.Packages, builder.ResolvedPackage{Path: pkg.Path, Module: TeamXModule, RequiredVersion: n.TeamXVersion})
			}
			project, _ := adapter.Generate(plan)
			files := map[string]string{"input.go": digest([]byte("package fixture\n")), "ignored-input": digest([]byte("original"))}
			facts := builder.Facts{Request: request, Plan: plan, BinarySHA256: digest([]byte("binary")),
				Environment:     map[string]string{"GOOS": runtime.GOOS, "GOARCH": runtime.GOARCH, "GOVERSION": s.GoVersion},
				Inputs:          []builder.InputRecord{{Module: TeamXModule, Directory: s.Directory, Files: files, SHA256: digestJSON(files)}},
				GeneratedSHA256: map[string]string{"main.go": digest(project.Files["main.go"])}}
			if change == "target" {
				facts.Environment["GOARCH"] = "other"
			}
			if change == "request" {
				facts.Request.LinkerVariables = nil
			}
			// Encode target changes after the adapter's own delivery gate to
			// exercise the independent packaging gate as well.
			records, err := adapter.Record(builder.Facts{Environment: map[string]string{"GOOS": runtime.GOOS, "GOARCH": runtime.GOARCH, "GOVERSION": s.GoVersion}})
			if err != nil {
				t.Fatal(err)
			}
			sdk := jsonFile(builder.Record{APIVersion: "gordis.build-record/v1alpha1", Facts: facts})
			link := ManifestLink{1, r.Composition, r.Profile, r.Channel, r.Target, meta, digest(records["recipe.json"]), digest(sdk), facts.BinarySHA256}
			if change == "schema" {
				link.SchemaVersion = 2
			}
			write(delivery, "recipe.json", records["recipe.json"])
			write(delivery, "record.json", sdk)
			write(delivery, "manifest-link.json", jsonFile(link))
			write(delivery, "project/main.go", project.Files["main.go"])
			write(delivery, "binary", []byte("binary"))
			switch change {
			case "application":
				n = parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","application_plugins":[]}`)
			case "routing":
				n = parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","model_routing":"opencsg-auto"}`)
			case "selection":
				n = parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":[]}`)
			case "binary", "record", "recipe":
				name := change
				if change != "binary" {
					name += ".json"
				}
				f, _ := os.OpenFile(filepath.Join(delivery, name), os.O_APPEND|os.O_WRONLY, 0)
				f.WriteString(" ")
				f.Close()
			case "generated":
				write(delivery, "project/main.go", []byte("changed"))
			case "input":
				write(source, "ignored-input", []byte("changed"))
			case "source":
				write(source, "new-untracked-file", []byte("changed"))
			}
			accepted, err := Verify(t.Context(), n, source, filepath.Join(delivery, "binary"), delivery)
			if change == "none" {
				if err != nil || len(accepted.Programs) != 2 || len(accepted.BuildInputs) != 2 {
					t.Fatalf("%+v: %v", accepted, err)
				}
			} else if err == nil {
				t.Fatal("accepted changed " + change)
			}
		})
	}
}

func TestSelectedHelperPlan(t *testing.T) {
	n := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":["lark"]}`)
	if len(Programs(n)) != 0 {
		t.Fatal("unselected helpers included")
	}
	n = parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":["scion"]}`)
	if got := Programs(n); len(got) != 1 || !strings.HasSuffix(got[0].Package, "/scion") {
		t.Fatal(got)
	}
}
