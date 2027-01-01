package recipe

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	builder "github.com/RussellLuo/gordis/build"
)

// ManifestLink links the immutable SDK delivery to the packaging consumer.
type ManifestLink struct {
	SchemaVersion     int         `json:"schema_version"`
	Composition       Composition `json:"composition"`
	Profile           string      `json:"profile"`
	Channel           string      `json:"channel"`
	Target            string      `json:"target"`
	Metadata          Metadata    `json:"metadata"`
	RecipeSHA256      string      `json:"recipe_sha256"`
	BuildRecordSHA256 string      `json:"build_record_sha256"`
	BinarySHA256      string      `json:"binary_sha256"`
}

type BuildRecipe struct {
	Normalized
	Source    Source        `json:"source"`
	Metadata  Metadata      `json:"metadata"`
	Target    string        `json:"target"`
	Resources *ResourceView `json:"resources,omitempty"`
}

// Build delegates compilation and exclusive output reservation to the fixed SDK.
// An empty sourceDir resolves the fixed published module; a nonempty value is
// an explicit development source mapping. Never infer an adjacent checkout.
func Build(ctx context.Context, n Normalized, sourceDir, outputDir string) (builder.Result, error) {
	return build(ctx, n, sourceDir, outputDir, false)
}

// BuildIsolated uses the same SDK, entry, metadata and candidate validation as
// Build, with a narrowly derived, separately recorded compiler source mapping.
func BuildIsolated(ctx context.Context, n Normalized, sourceDir, outputDir string) (builder.Result, error) {
	return build(ctx, n, sourceDir, outputDir, true)
}

// Rebuild the complete selection at both the build and verification boundaries.
func (n Normalized) checked() (Normalized, error) {
	fixed, err := Normalize(Recipe{
		SchemaVersion: n.SchemaVersion, TeamXVersion: n.TeamXVersion, Platforms: &n.Composition.Platforms,
		ApplicationPlugins: n.Composition.ApplicationPlugins, ResourceVariant: n.Composition.ResourceVariant, Tools: n.Tools, ModelRouting: n.ModelRouting,
		Profile: n.Profile, Channel: n.Channel, Version: n.Version,
	})
	if err != nil {
		return Normalized{}, err
	}
	if !reflect.DeepEqual(fixed, n) {
		return Normalized{}, fmt.Errorf("invalid normalized recipe")
	}
	return fixed, nil
}

func build(ctx context.Context, n Normalized, sourceDir, outputDir string, isolated bool) (builder.Result, error) {
	fixed, err := n.checked()
	if err != nil {
		return builder.Result{}, err
	}
	if err := checkSDK(); err != nil {
		return builder.Result{}, err
	}
	if outputDir == "" {
		return builder.Result{}, fmt.Errorf("output directory must be explicit")
	}
	var source Source
	if sourceDir == "" {
		source, err = inspectPublished(ctx, fixed)
	} else {
		source, err = inspectSource(ctx, sourceDir)
	}
	if err != nil {
		return builder.Result{}, err
	}
	meta, err := metadata(ctx, fixed, source)
	if err != nil {
		return builder.Result{}, err
	}
	target := runtime.GOOS + "-" + runtime.GOARCH
	outputDir, err = filepath.Abs(outputDir)
	if err != nil {
		return builder.Result{}, err
	}
	recipe := BuildRecipe{Normalized: fixed, Source: source, Metadata: meta, Target: target}
	// The checked-in Web assets follow the development entry. Even an
	// omitted legacy selection needs its own view when those sets diverge.
	if isolated || n.Composition.ResourceVariant == SelectedResources ||
		!slices.Equal(developmentPlatforms, defaultPlatforms) || hasOptionalPlatforms(n.Composition.Platforms) {
		recipe.Resources, err = createResourceView(ctx, recipe, outputDir+".resources")
		if err != nil {
			return builder.Result{}, err
		}
	}
	request, adapter := prepare(ctx, recipe, outputDir)
	result, err := builder.Build(ctx, request, adapter)
	if err != nil && recipe.Resources != nil {
		_ = os.RemoveAll(recipe.Resources.Directory)
	}
	return result, err
}

func checkSDK() error {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return fmt.Errorf("missing builder module identity")
	}
	for _, dep := range info.Deps {
		if dep.Path == "github.com/RussellLuo/gordis/build" {
			if dep.Version != SDKVersion || dep.Replace != nil {
				return fmt.Errorf("builder requires published Gordis Build %s without replace", SDKVersion)
			}
			return nil
		}
	}
	return fmt.Errorf("missing Gordis Build module identity")
}

func prepare(ctx context.Context, r BuildRecipe, outputDir string) (builder.Request, builder.Adapter) {
	q := builder.Query{Value: r.TeamXVersion, Explicit: true}
	packages := []builder.Package{{Path: r.Composition.bootPath(), Query: q}, {Path: TeamXModule + "/extension", Query: q}}
	for _, entry := range r.Composition.Entries {
		if !strings.HasPrefix(entry, TeamXModule+"/") {
			continue
		}
		packages = append(packages, builder.Package{Path: entry, Query: q})
	}
	request := builder.Request{
		ModulePath: TeamXModule + "/generated/" + r.Composition.ID,
		Dir:        r.compilerDirectory(), Output: filepath.Join(outputDir, r.Normalized.binaryName(r.Target, r.Metadata.Version)),
		Packages:     packages,
		Modules:      []builder.ModuleRequirement{{Path: TeamXModule, Query: q, Exact: true}},
		Replacements: []builder.Replacement{{Module: TeamXModule, Source: builder.Source{Directory: r.compilerDirectory()}}},
		LinkerVariables: []builder.LinkerVariable{
			{Name: TeamXModule + "/internal/room.distributionVersion", Value: r.Metadata.Version},
			{Name: TeamXModule + "/internal/room.distributionCommit", Value: r.Metadata.Commit},
			{Name: TeamXModule + "/internal/room.distributionDirty", Value: strconv.FormatBool(r.Metadata.Dirty)},
		},
	}
	if r.Source.ModuleVersion != "" && r.Resources == nil {
		request.Replacements = nil
	}
	seen := map[string]bool{}
	for _, tool := range r.Tools {
		query := builder.Query{Value: tool.Version, Explicit: true}
		request.Packages = append(request.Packages, builder.Package{Path: tool.Package, Query: query})
		if !seen[tool.Module] {
			request.Modules = append(request.Modules, builder.ModuleRequirement{Path: tool.Module, Query: query, Exact: true})
			if tool.SourceDirectory != "" {
				request.Replacements = append(request.Replacements, builder.Replacement{Module: tool.Module, Source: builder.Source{Directory: tool.SourceDirectory}})
			}
			seen[tool.Module] = true
		}
	}
	adapter := builder.Adapter{
		Generate: func(plan builder.Plan) (builder.Project, error) { return generate(r, plan) },
		Validate: builder.Validation{Args: []string{"extensions", "check"}, Timeout: 15 * time.Second},
		Record: func(f builder.Facts) (map[string][]byte, error) {
			if err := r.Composition.checkApplicationInputs(f.Inputs); err != nil {
				return nil, err
			}
			var current Source
			var err error
			if r.Source.ModuleVersion != "" {
				current, err = inspectPublished(ctx, r.Normalized)
			} else {
				current, err = inspectSource(ctx, r.Source.Directory)
			}
			if err != nil {
				return nil, err
			}
			if current != r.Source {
				return nil, fmt.Errorf("TeamX source identity changed during build")
			}
			if err := verifyResourceView(ctx, r); err != nil {
				return nil, err
			}
			if _, err := metadata(ctx, r.Normalized, current); err != nil {
				return nil, err
			}
			if f.Environment["GOVERSION"] != r.Source.GoVersion || f.Environment["GOOS"]+"-"+f.Environment["GOARCH"] != r.Target {
				return nil, fmt.Errorf("candidate toolchain/target differs from recipe")
			}
			// Keep the complete, original SDK envelope. Packaging links to it by hash.
			sdk := jsonFile(builder.Record{APIVersion: "gordis.build-record/v1alpha1", Facts: f})
			normalized := jsonFile(r)
			link := ManifestLink{1, r.Composition, r.Profile, r.Channel, r.Target, r.Metadata, digest(normalized), digest(sdk), f.BinarySHA256}
			return map[string][]byte{"record.json": sdk, "recipe.json": normalized, "manifest-link.json": jsonFile(link)}, nil
		},
	}
	return request, adapter
}
