package recipe

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"

	builder "github.com/RussellLuo/gordis/build"
)

type Program struct {
	Package     string `json:"package"`
	Destination string `json:"destination"`
}

// Acceptance is a checked projection, not another recipe or version authority.
type Acceptance struct {
	Link        ManifestLink `json:"link"`
	Recipe      BuildRecipe  `json:"recipe"`
	Programs    []Program    `json:"programs"`
	BuildInputs []FileInput  `json:"build_inputs"`
}

type FileInput struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

func readJSON(path string, value any) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, value)
	}
	return raw, err
}

func checkFile(path, expected string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(expected) != 64 || digest(raw) != expected {
		return fmt.Errorf("build digest mismatch: %s", path)
	}
	return nil
}

func safeJoin(root, name string) (string, error) {
	if !filepath.IsLocal(name) || strings.Contains(name, "\\") {
		return "", fmt.Errorf("unsafe build input: %s", name)
	}
	return filepath.Join(root, filepath.FromSlash(name)), nil
}

// Verify checks an exact SDK binary and record against the caller's recipe and
// current source. It never compiles or changes the delivered record. The caller
// additionally checks the executable target and runs the static candidate check.
func Verify(ctx context.Context, n Normalized, sourceDir, binary, records string) (Acceptance, error) {
	var out Acceptance
	n, err := n.checked()
	if err != nil {
		return out, err
	}
	var r BuildRecipe
	raw, err := readJSON(filepath.Join(records, "recipe.json"), &r)
	if err != nil {
		return out, err
	}
	var link ManifestLink
	if _, err := readJSON(filepath.Join(records, "manifest-link.json"), &link); err != nil {
		return out, err
	}
	var record builder.Record
	sdk, err := readJSON(filepath.Join(records, "record.json"), &record)
	if err != nil {
		return out, err
	}
	if link.SchemaVersion != 1 || record.APIVersion != "gordis.build-record/v1alpha1" {
		return out, fmt.Errorf("unsupported build record schema")
	}
	if !reflect.DeepEqual(r.Normalized, n) {
		return out, fmt.Errorf("candidate composition/recipe differs from requested recipe")
	}
	if n.Composition.ResourceVariant == SelectedResources && r.Resources == nil {
		return out, fmt.Errorf("selected resources require derived input evidence")
	}
	var source Source
	if sourceDir == "" {
		source, err = inspectPublished(ctx, n)
	} else {
		source, err = inspectSource(ctx, sourceDir)
	}
	if err != nil {
		return out, err
	}
	if source != r.Source {
		return out, fmt.Errorf("candidate source identity changed")
	}
	if err := verifyResourceView(ctx, r); err != nil {
		return out, err
	}
	meta, err := metadata(ctx, n, source)
	if err != nil {
		return out, err
	}
	if meta != r.Metadata || r.Target != runtime.GOOS+"-"+runtime.GOARCH || record.Environment["GOOS"]+"-"+record.Environment["GOARCH"] != r.Target || record.Environment["GOVERSION"] != source.GoVersion {
		return out, fmt.Errorf("candidate target/toolchain/metadata mismatch")
	}
	expected := ManifestLink{1, r.Composition, r.Profile, r.Channel, r.Target, meta, digest(raw), digest(sdk), record.BinarySHA256}
	if !reflect.DeepEqual(link, expected) {
		return out, fmt.Errorf("candidate manifest link/digest mismatch")
	}
	if err := checkFile(binary, link.BinarySHA256); err != nil {
		return out, err
	}
	request, _ := prepare(ctx, r, filepath.Dir(record.Request.Output))
	if !reflect.DeepEqual(request, record.Request) {
		return out, fmt.Errorf("SDK request differs from recipe")
	}
	project, err := generate(r, record.Plan)
	if err != nil {
		return out, err
	}
	for name, content := range project.Files {
		if record.GeneratedSHA256[name] != digest(content) {
			return out, fmt.Errorf("generated entry differs from recipe: %s", name)
		}
	}
	for name, sum := range record.GeneratedSHA256 {
		path, err := safeJoin(filepath.Join(records, "project"), name)
		if err != nil {
			return out, err
		}
		if err := checkFile(path, sum); err != nil {
			return out, err
		}
	}
	if err := n.Composition.checkApplicationInputs(record.Inputs); err != nil {
		return out, err
	}
	if len(record.Inputs) == 0 {
		return out, fmt.Errorf("missing SDK inputs")
	}
	for _, input := range record.Inputs {
		if input.SHA256 != digestJSON(input.Files) || len(input.Files) == 0 {
			return out, fmt.Errorf("SDK input digest mismatch: %s", input.Module)
		}
		for name, sum := range input.Files {
			path, err := safeJoin(input.Directory, name)
			if err != nil {
				return out, err
			}
			if err := checkFile(path, sum); err != nil {
				return out, err
			}
			if input.Module == TeamXModule {
				if input.Directory != r.compilerDirectory() {
					return out, fmt.Errorf("SDK TeamX input source mismatch")
				}
				if r.Resources != nil && r.Resources.DerivedInputs[name] != sum {
					return out, fmt.Errorf("SDK input differs from derived resource evidence: %s", name)
				}
				out.BuildInputs = append(out.BuildInputs, FileInput{name, sum})
			}
		}
	}
	if len(out.BuildInputs) == 0 {
		return out, fmt.Errorf("missing TeamX inputs")
	}
	slices.SortFunc(out.BuildInputs, func(a, b FileInput) int { return strings.Compare(a.Path, b.Path) })
	out.Link, out.Recipe, out.Programs = link, r, Programs(n)
	return out, nil
}

// Compare compiler inputs with the requested plugins. A shared target constant
// is fine for Auto, but importing either protocol or the legacy boot is not.
func (c Composition) checkApplicationInputs(inputs []builder.InputRecord) error {
	if c.SchemaVersion != 2 {
		return nil
	}
	dirs := map[string]bool{}
	for _, input := range inputs {
		if input.Module != TeamXModule {
			continue
		}
		for file := range input.Files {
			if strings.HasSuffix(file, ".go") {
				dirs[filepath.ToSlash(filepath.Dir(file))] = true
			}
		}
	}
	if !dirs["boot/selected"] || dirs["boot"] {
		return fmt.Errorf("wrong application boot package")
	}
	for id := range deliveryDescription.ApplicationPluginEntries {
		dir := strings.TrimPrefix(applicationPath(id), TeamXModule+"/")
		if dirs[dir] != slices.Contains(c.ApplicationPlugins, id) {
			return fmt.Errorf("application compiler inputs differ for %s", id)
		}
	}
	if dirs["internal/authn/opencsg"] != slices.Contains(c.ApplicationPlugins, "teamx/auth/opencsg") ||
		dirs["internal/authn/opencsg/gateway"] != slices.Contains(c.ApplicationPlugins, "teamx/model-gateway/opencsg") {
		return fmt.Errorf("OpenCSG protocol inputs differ from application selection")
	}
	return nil
}
