package recipe

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	builder "github.com/RussellLuo/gordis/build"
)

func parse(t *testing.T, raw string) Normalized {
	t.Helper()
	n, err := Decode(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRecipeIdentityAndOutputBoundary(t *testing.T) {
	first := parse(t, `{"schema_version":1,"teamx_version":"v1.2.3","platforms":["scion","lark"]}`)
	reordered := parse(t, `{"schema_version":1,"teamx_version":"v1.2.3","platforms":["lark","scion"]}`)
	if !reflect.DeepEqual(first, reordered) {
		t.Fatal("order changed normalized recipe")
	}
	upgraded := parse(t, `{"schema_version":1,"teamx_version":"v2.3.4+incompatible","platforms":["lark","scion"],"profile":"core"}`)
	if first.Composition.ID != upgraded.Composition.ID || digestJSON(first) == digestJSON(upgraded) {
		t.Fatal("version/supply confused with composition identity")
	}
	if upgraded.PlatformProgramSupply != "host" || first.PlatformProgramSupply != "bundled" {
		t.Fatal("incorrect supply")
	}
	defaults := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0"}`)
	explicit := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":["scion","gitlab","lark"]}`)
	none := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":[]}`)
	if !reflect.DeepEqual(defaults, explicit) || !defaults.Composition.Default || none.Composition.Default || len(none.Composition.Platforms) != 0 {
		t.Fatal("default/empty composition lost")
	}
	name := defaults.binaryName("darwin-arm64", "dev-123")
	if name != "teamx-dev-123-darwin-arm64-standard-"+defaults.Composition.ID {
		t.Fatal(name)
	}
	if !strings.HasSuffix(first.binaryName("darwin-arm64", "dev-123"), first.Composition.ID) || first.Composition.ID == none.Composition.ID {
		t.Fatal("custom output collision")
	}
}

func TestModelRoutingIsIndependentOfPlatformsAndSupply(t *testing.T) {
	const autoRouting = "opencsg-auto"
	const autoEntry = "github.com/go-aie/teamx/builtin/modelrouting/opencsg"
	for _, selected := range [][]string{{}, defaultPlatforms} {
		r := Recipe{SchemaVersion: 1, TeamXVersion: "v0.0.0", Profile: "opencsg", Platforms: &selected, ResourceVariant: SelectedResources}
		plain, err := Normalize(r)
		if err != nil {
			t.Fatal(err)
		}
		r.ModelRouting = "opencsg-auto"
		routed, err := Normalize(r)
		if err != nil {
			t.Fatal(err)
		}
		if routed.Composition.ID == plain.Composition.ID || routed.Composition.Default ||
			!slices.Contains(extensionNames(routed), autoRouting) || slices.Contains(extensionNames(plain), autoRouting) ||
			!reflect.DeepEqual(routed.Composition.Entries, append([]string{autoEntry}, plain.Composition.Entries...)) ||
			!reflect.DeepEqual(Programs(plain), Programs(routed)) {
			t.Fatal(plain, routed)
		}
		if _, err := routed.checked(); err != nil {
			t.Fatal(err)
		}
		routed.ModelRouting = ""
		if _, err := routed.checked(); err == nil {
			t.Fatal("route omitted from normalized recipe")
		}
	}
	empty := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","profile":"opencsg","platforms":[],"model_routing":""}`)
	if len(empty.Composition.Entries) != 0 || len(extensionNames(empty)) != 0 {
		t.Fatal(empty)
	}
}

func TestRecipeRejectsAmbiguousRequests(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`, `{"schema_version":1,"SCHEMA_VERSION":2,"teamx_version":"v0.0.0"}`, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":null}`, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":[],"platforms":["lark"]}`, `{"schema_version":2,"teamx_version":"v0.0.0"}`,
		`{"schema_version":1,"teamx_version":"latest"}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","model_routing":"unknown"}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","model_routing":null}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","model_routing":"opencsg-auto","tools":[{"package":"example.com/tool","module":"example.com/tool","version":"v1.2.3","name":"opencsg-auto"}]}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","platforms":["lark","lark"]}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","platforms":["other"]}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","profile":"other"}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","channel":"other"}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","version":"dev-forged"}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","channel":"release","version":"v1.2.3"}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","channel":"release","version":"dev"}`,
		`{"schema_version":1,"teamx_version":"v0.0.0","replace":{}}`,
		`{"schema_version":1,"teamx_version":"v0.0.0"} {}`,
	} {
		if _, err := Decode(strings.NewReader(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestGeneratedPublicEntryChecksMetadataAndKeepsExitStatus(t *testing.T) {
	n := parse(t, `{"schema_version":1,"teamx_version":"v0.0.0","platforms":[]}`)
	r := BuildRecipe{Normalized: n, Source: Source{Directory: "/explicit/teamx"}, Metadata: Metadata{Version: "dev-example", Commit: strings.Repeat("a", 40)}, Target: "darwin-arm64"}
	req, adapter := prepare(t.Context(), r, t.TempDir())
	plan := builder.Plan{}
	for _, p := range req.Packages {
		plan.Packages = append(plan.Packages, builder.ResolvedPackage{Path: p.Path, Module: TeamXModule, RequiredVersion: n.TeamXVersion})
	}
	project, err := adapter.Generate(plan)
	if err != nil {
		t.Fatal(err)
	}
	code := string(project.Files["main.go"])
	for _, part := range []string{"extension.Compose()", "boot.Run", "boot.ExitError", "linked TeamX metadata mismatch", "dev-example", r.Metadata.Commit} {
		if !strings.Contains(code, part) {
			t.Fatalf("missing %s", part)
		}
	}
	if strings.Contains(code, "gordis") || strings.Contains(code, "builtin/platforms") || !reflect.DeepEqual(adapter.Validate.Args, []string{"extensions", "check"}) {
		t.Fatal("unexpected runtime dependency or validation")
	}
	plan.Packages[0].RequiredVersion = "v9.0.0"
	if _, err := adapter.Generate(plan); err == nil {
		t.Fatal("resolved version conflict accepted")
	}
}

func TestSourceReleaseGatesAndActualMetadata(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid", "GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid")
		raw, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, raw)
		}
		return strings.TrimSpace(string(raw))
	}
	git("init", "-q")
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module "+TeamXModule+"\n\ngo 1.27\n")
	write("packaging/dependencies.lock.json", `{"build_tools":{"go":{"version":"1.27.1"}}}`)
	git("add", ".")
	git("commit", "-qm", "fixture")
	s, err := inspectSource(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	n := parse(t, `{"schema_version":1,"teamx_version":"v1.2.3","channel":"release","version":"v1.2.3"}`)
	if _, err := metadata(t.Context(), n, s); err == nil {
		t.Fatal("missing tag accepted")
	}
	git("branch", "v1.2.3")
	if _, err := metadata(t.Context(), n, s); err == nil {
		t.Fatal("branch accepted as tag")
	}
	git("tag", "v1.2.3")
	m, err := metadata(t.Context(), n, s)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "v1.2.3" || m.Dirty || m.Commit != s.Commit {
		t.Fatal(m)
	}
	r := BuildRecipe{Normalized: n, Source: s, Metadata: m, Target: "test-target"}
	_, adapter := prepare(t.Context(), r, t.TempDir())
	facts := builder.Facts{Environment: map[string]string{"GOVERSION": s.GoVersion, "GOOS": "test", "GOARCH": "target"}, BinarySHA256: strings.Repeat("b", 64)}
	records, err := adapter.Record(facts)
	if err != nil {
		t.Fatal(err)
	}
	var link ManifestLink
	if err := json.Unmarshal(records["manifest-link.json"], &link); err != nil {
		t.Fatal(err)
	}
	if link.RecipeSHA256 != digest(records["recipe.json"]) || link.BuildRecordSHA256 != digest(records["record.json"]) || link.BinarySHA256 != facts.BinarySHA256 {
		t.Fatal("record/recipe/binary link mismatch")
	}
	facts.Environment["GOARCH"] = "other"
	if _, err := adapter.Record(facts); err == nil {
		t.Fatal("wrong target accepted")
	}
	facts.Environment["GOARCH"] = "target"
	write("untracked.txt", "dirty")
	if _, err := adapter.Record(facts); err == nil {
		t.Fatal("source identity change accepted at publication")
	}
	dirty, err := inspectSource(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := metadata(t.Context(), n, dirty); err == nil {
		t.Fatal("dirty release accepted")
	}
	n.Channel = "dev"
	n.Version = ""
	m, err = metadata(t.Context(), n, dirty)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "dev-"+s.Commit[:12]+"-dirty" || !m.Dirty {
		t.Fatal(m)
	}
	git("add", ".")
	git("commit", "-qm", "advance")
	advanced, err := inspectSource(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	n.Channel = "release"
	n.Version = "v1.2.3"
	if _, err := metadata(t.Context(), n, advanced); err == nil {
		t.Fatal("tag different from HEAD accepted")
	}
	write("go.mod", "module "+TeamXModule+"\nreplace example.com/other => ../other\n")
	if _, err := inspectSource(context.Background(), dir); err == nil {
		t.Fatal("implicit dependency replace accepted")
	}
}

func TestExternalToolCompositionAndModuleContract(t *testing.T) {
	base := `{"schema_version":1,"teamx_version":"v0.0.0","platforms":["lark"],"tools":[{"package":"example.com/tool","module":"example.com/tool","version":"v1.2.3","name":"external"}]}`
	n := parse(t, base)
	changed := parse(t, strings.Replace(base, "v1.2.3", "v1.2.4", 1))
	if n.Composition.ID != changed.Composition.ID || n.Composition.Default {
		t.Fatal("version changed composition or extension used default identity")
	}
	req, adapter := prepare(t.Context(), BuildRecipe{Normalized: n, Source: Source{Directory: "/explicit/teamx"}}, t.TempDir())
	plan := builder.Plan{}
	for _, p := range req.Packages {
		mod, version := TeamXModule, n.TeamXVersion
		if p.Path == "example.com/tool" {
			mod, version = "example.com/tool", "v1.2.3"
		}
		plan.Packages = append(plan.Packages, builder.ResolvedPackage{Path: p.Path, Module: mod, RequiredVersion: version})
	}
	generated, err := adapter.Generate(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generated.Files["main.go"]), "sort.Strings(actual.Extensions)") {
		t.Fatal("declaration order must not change selection")
	}
	for _, bad := range []string{
		strings.Replace(base, "v1.2.3", "latest", 1),
		strings.Replace(base, `"name":"external"`, `"name":"lark"`, 1),
		strings.Replace(base, `"package":"example.com/tool"`, `"package":"example.com/other"`, 1),
		strings.Replace(base, `"name":"external"`, `"name":"external","source_directory":"../tool"`, 1),
		strings.Replace(base, `"name":"external"`, `"name":"external","unknown":true`, 1),
	} {
		if _, err := Decode(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	// A published source must never become a local replacement in the SDK.
	req, _ = prepare(t.Context(), BuildRecipe{Normalized: n, Source: Source{Directory: "/cache/teamx", ModuleVersion: n.TeamXVersion}}, t.TempDir())
	if len(req.Replacements) != 0 || len(req.Modules) != 2 || !req.Modules[1].Exact {
		t.Fatal(req)
	}
}

func TestApplicationPluginIdentityAndCompilerInputs(t *testing.T) {
	const base = `{"schema_version":1,"teamx_version":"v0.0.0","platforms":["gitlab","lark"],"resource_variant":"selected/v1"`
	legacy := parse(t, base+"}")
	for _, tc := range []struct{ list, id string }{
		{`[]`, "a29554559e5d7f5f961ff7eab14e2efcdbce2f4743c82776d0895227cdd85694"},
		{`["teamx/auth/local"]`, "2af0746dd7b3651dc446407df30660ac1916d76f2d2c32dda2d5bf267e652bb7"},
		{`["teamx/model-gateway/opencsg","teamx/auth/opencsg","teamx/auth/local"]`, "7d1c7b416c792d7915a6345c528da7cf1992d0c532085e05c8a5cac9e63a948a"},
	} {
		n := parse(t, base+`,"application_plugins":`+tc.list+"}")
		if n.Composition.ID != tc.id || n.Composition.SchemaVersion != 2 || n.GeneratorVersion != "teamx.main/v2" ||
			n.Composition.Default || !strings.HasSuffix(n.binaryName("linux-amd64", "dev"), tc.id) || !reflect.DeepEqual(Programs(n), Programs(legacy)) {
			t.Fatal(n)
		}
		var decoded Normalized
		if err := json.Unmarshal(jsonFile(n), &decoded); err != nil {
			t.Fatal(err)
		}
		if _, err := decoded.checked(); err != nil {
			t.Fatal(err)
		}
	}
	for _, list := range []string{`null`, `["auth-local"]`, `["teamx/auth/other"]`, `["teamx/auth/local","teamx/auth/local"]`, `["teamx/auth/local","teamx/model-gateway/opencsg"]`,
		`[],"tools":[{"package":"example.com/tool","module":"example.com/tool","version":"v1.2.3","name":"auth-local"}]`} {
		if _, err := Decode(strings.NewReader(base + `,"application_plugins":` + list + "}")); err == nil {
			t.Fatal("accepted", list)
		}
	}
	c := parse(t, base+`,"application_plugins":["teamx/auth/local"]}`).Composition
	files := map[string]string{"boot/selected/run.go": "", "builtin/application/auth/local/extension.go": ""}
	inputs := []builder.InputRecord{{Module: TeamXModule, Files: files}}
	if err := c.checkApplicationInputs(inputs); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"boot/run.go", "internal/authn/opencsg/oidc.go", "internal/authn/opencsg/gateway/oauth_gateway.go"} {
		files[file] = ""
		if c.checkApplicationInputs(inputs) == nil {
			t.Fatal("accepted", file)
		}
		delete(files, file)
	}
}
