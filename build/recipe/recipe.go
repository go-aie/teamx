// Package recipe owns TeamX build policy, never runtime configuration or permissions.
package recipe

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/mod/module"
)

const (
	TeamXModule            = "github.com/go-aie/teamx"
	SDKVersion             = "v0.0.0-20261202100700-2752aefedf05"
	GeneratorVersion       = "teamx.main/v2"
	legacyGeneratorVersion = "teamx.main/v1"
	ResourceVariant        = "legacy-full/v1"
	SelectedResources      = "selected/v1"
)

var platforms = platformNames()
var releaseVersion = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type Tool struct {
	Package         string `json:"package"`
	Module          string `json:"module"`
	Version         string `json:"version"`
	Name            string `json:"name"`
	SourceDirectory string `json:"source_directory,omitempty"`
}

// Recipe selects built-in platforms, optional model routing and external tools.
// Omitted platforms select the historical default. [] explicitly selects none.
type Recipe struct {
	ApplicationPlugins []string  `json:"application_plugins,omitzero"`
	ModelRouting       string    `json:"model_routing,omitempty"`
	ResourceVariant    string    `json:"resource_variant,omitempty"`
	Tools              []Tool    `json:"tools,omitempty"`
	SchemaVersion      int       `json:"schema_version"`
	TeamXVersion       string    `json:"teamx_version"`
	Platforms          *[]string `json:"platforms,omitempty"`
	Profile            string    `json:"profile,omitempty"`
	Channel            string    `json:"channel,omitempty"`
	Version            string    `json:"version,omitempty"`
}

type Composition struct {
	ApplicationPlugins applicationPlugins `json:"application_plugins,omitzero"`
	SchemaVersion      int                `json:"schema_version"`
	ID                 string             `json:"id"`
	Default            bool               `json:"default"`
	Platforms          []string           `json:"platforms"`
	Entries            []string           `json:"entries"`
	FixedBase          string             `json:"fixed_base"`
	ResourceVariant    string             `json:"resource_variant"`
}

// Normalized is a detached value. Supply does not confer runtime authorization.
type Normalized struct {
	ModelRouting          string      `json:"model_routing,omitempty"`
	Tools                 []Tool      `json:"tools,omitempty"`
	SchemaVersion         int         `json:"schema_version"`
	TeamXVersion          string      `json:"teamx_version"`
	Composition           Composition `json:"composition"`
	Profile               string      `json:"profile"`
	PlatformProgramSupply string      `json:"platform_program_supply"`
	Channel               string      `json:"channel"`
	Version               string      `json:"version,omitempty"`
	SDKVersion            string      `json:"sdk_version"`
	GeneratorVersion      string      `json:"generator_version"`
}

func Decode(r io.Reader) (Normalized, error) {
	d := json.NewDecoder(r)
	opening, err := d.Token()
	if err != nil || opening != json.Delim('{') {
		return Normalized{}, fmt.Errorf("recipe must be a JSON object")
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return Normalized{}, err
		}
		name := key.(string)
		switch name {
		case "schema_version", "teamx_version", "platforms", "profile", "channel", "version", "tools", "resource_variant", "model_routing", "application_plugins":
		default:
			return Normalized{}, fmt.Errorf("unknown recipe field %q", name)
		}
		if _, exists := fields[name]; exists {
			return Normalized{}, fmt.Errorf("duplicate recipe field %q", name)
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return Normalized{}, err
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return Normalized{}, fmt.Errorf("recipe field %q cannot be null", name)
		}
		fields[name] = value
	}
	if _, err := d.Token(); err != nil {
		return Normalized{}, err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return Normalized{}, fmt.Errorf("recipe must contain one JSON object")
	}
	raw, _ := json.Marshal(fields)
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	var value Recipe
	if err := strict.Decode(&value); err != nil {
		return Normalized{}, err
	}
	return Normalize(value)
}

func Normalize(r Recipe) (Normalized, error) {
	if r.SchemaVersion != 1 {
		return Normalized{}, fmt.Errorf("unsupported recipe schema_version %d", r.SchemaVersion)
	}
	if r.TeamXVersion == "" || module.CanonicalVersion(r.TeamXVersion) != r.TeamXVersion || module.Check(TeamXModule, r.TeamXVersion) != nil {
		return Normalized{}, fmt.Errorf("teamx_version must be a fixed canonical Go module version")
	}
	selected := slices.Clone(defaultPlatforms)
	if r.Platforms != nil {
		selected = append([]string{}, (*r.Platforms)...)
	}
	slices.Sort(selected)
	for i, p := range selected {
		if !slices.Contains(platforms, p) {
			return Normalized{}, fmt.Errorf("unknown platform %q", p)
		}
		if i > 0 && selected[i-1] == p {
			return Normalized{}, fmt.Errorf("duplicate platform %q", p)
		}
	}
	if r.Profile == "" {
		r.Profile = "standard"
	}
	product, ok := deliveryDescription.ProductDefaults[r.Profile]
	if !ok {
		return Normalized{}, fmt.Errorf("unknown profile %q", r.Profile)
	}
	if r.Channel == "" {
		r.Channel = "dev"
	}
	switch r.Channel {
	case "dev":
		if r.Version != "" {
			return Normalized{}, fmt.Errorf("dev version is derived from TeamX source; version must be omitted")
		}
	case "release":
		if !releaseVersion.MatchString(r.Version) || r.Version != r.TeamXVersion {
			return Normalized{}, fmt.Errorf("release requires matching version and teamx_version vX.Y.Z")
		}
	default:
		return Normalized{}, fmt.Errorf("unknown channel %q", r.Channel)
	}
	entries := make([]string, 0, len(selected))
	for _, p := range selected {
		entries = append(entries, TeamXModule+"/builtin/platforms/"+p)
	}
	tools := append([]Tool(nil), r.Tools...)
	slices.SortFunc(tools, func(a, b Tool) int { return strings.Compare(a.Package, b.Package) })
	names := map[string]bool{}
	modules := map[string]Tool{}
	for _, p := range selected {
		names[p] = true
	}
	if r.ModelRouting != "" {
		entry, ok := deliveryDescription.ModelRoutingEntries[r.ModelRouting]
		if !ok {
			return Normalized{}, fmt.Errorf("unknown model_routing %q", r.ModelRouting)
		}
		names[r.ModelRouting] = true
		entries = append(entries, entry)
	}
	apps := applicationPlugins(slices.Clone(r.ApplicationPlugins))
	slices.Sort(apps)
	if err := apps.validate(deliveryDescription.ApplicationPluginEntries); err != nil {
		return Normalized{}, err
	}
	for _, id := range apps {
		entries = append(entries, applicationPath(id))
	}
	for _, name := range deliveryDescription.ApplicationPluginEntries {
		names[name] = true
	}
	for i, tool := range tools {
		if module.Check(tool.Module, tool.Version) != nil || module.CanonicalVersion(tool.Version) != tool.Version || tool.Version == "" || tool.Module == TeamXModule || strings.HasPrefix(tool.Module, TeamXModule+"/") {
			return Normalized{}, fmt.Errorf("external tool requires an independent module and fixed version")
		}
		if module.CheckImportPath(tool.Package) != nil || !(tool.Package == tool.Module || strings.HasPrefix(tool.Package, tool.Module+"/")) || (i > 0 && tools[i-1].Package == tool.Package) {
			return Normalized{}, fmt.Errorf("invalid or duplicate tool package %q", tool.Package)
		}
		if !regexp.MustCompile(`^[a-z][a-z0-9-]*$`).MatchString(tool.Name) || names[tool.Name] {
			return Normalized{}, fmt.Errorf("invalid or conflicting extension name %q", tool.Name)
		}
		names[tool.Name] = true
		if previous, ok := modules[tool.Module]; ok && (previous.Version != tool.Version || previous.SourceDirectory != tool.SourceDirectory) {
			return Normalized{}, fmt.Errorf("conflicting external module %s", tool.Module)
		}
		if r.Channel == "release" && tool.SourceDirectory != "" {
			return Normalized{}, fmt.Errorf("release external tools require published modules without source_directory")
		}
		if tool.SourceDirectory != "" && !filepath.IsAbs(tool.SourceDirectory) {
			return Normalized{}, fmt.Errorf("external source_directory must be absolute")
		}
		modules[tool.Module] = tool
		entries = append(entries, tool.Package)
	}
	slices.Sort(entries)
	if r.ResourceVariant == "" {
		r.ResourceVariant = ResourceVariant
	}
	if r.ResourceVariant != ResourceVariant && r.ResourceVariant != SelectedResources {
		return Normalized{}, fmt.Errorf("unknown resource_variant %q", r.ResourceVariant)
	}
	c := Composition{SchemaVersion: 1, Platforms: selected, Entries: entries, FixedBase: "file-dsh/v1", ResourceVariant: r.ResourceVariant}
	generator := legacyGeneratorVersion
	if apps != nil {
		c.SchemaVersion, c.ApplicationPlugins, generator = 2, apps, GeneratorVersion
	}
	// Version updates, supply, paths and metadata do not define an upgrade boundary.
	identity := struct {
		SchemaVersion      int                `json:"schema_version"`
		Entries            []string           `json:"entries"`
		FixedBase          string             `json:"fixed_base"`
		ResourceVariant    string             `json:"resource_variant"`
		ApplicationPlugins applicationPlugins `json:"application_plugins,omitzero"`
	}{c.SchemaVersion, c.Entries, c.FixedBase, c.ResourceVariant, c.ApplicationPlugins}
	c.ID = digestJSON(identity)
	c.Default = apps == nil && slices.Equal(selected, defaultPlatforms) && len(entries) == len(selected)
	return Normalized{
		SchemaVersion: 1, TeamXVersion: r.TeamXVersion, Composition: c, Tools: tools, ModelRouting: r.ModelRouting,
		Profile: r.Profile, PlatformProgramSupply: platformProgramSupply(product.Supply), Channel: r.Channel, Version: r.Version,
		SDKVersion: SDKVersion, GeneratorVersion: generator,
	}, nil
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func digestJSON(v any) string { raw, _ := json.Marshal(v); return digest(raw) }
func jsonFile(v any) []byte   { raw, _ := json.MarshalIndent(v, "", "  "); return append(raw, '\n') }

func (n Normalized) binaryName(target, version string) string {
	name := "teamx-" + version + "-" + target + "-" + n.Profile
	product, ok := deliveryDescription.ProductDefaults[n.Profile]
	if !ok || !slices.Equal(product.Platforms, n.Composition.Platforms) ||
		!reflect.DeepEqual(product.ApplicationPlugins, n.Composition.ApplicationPlugins) || product.ResourceVariant != n.Composition.ResourceVariant || product.ModelRouting != n.ModelRouting || len(n.Tools) != 0 {
		name += "-" + n.Composition.ID
	}
	if strings.HasPrefix(target, "windows-") {
		name += ".exe"
	}
	return name
}
