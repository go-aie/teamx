// Package delivery reads the static distribution contract. It does not decide
// runtime platform capability, authorization or business recovery.
package delivery

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

//go:generate node ../../scripts/generate-delivery-policy.mjs
//go:embed policy.json
var policyJSON []byte

const routingPrefix = "github.com/go-aie/teamx/builtin/modelrouting/"

var deliveryName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// The module path follows the trusted type ID. Short extension names are
// checked separately and never accepted as plugin IDs.
const applicationPrefix = "github.com/go-aie/teamx/builtin/application/"

func applicationPath(id string) string { return applicationPrefix + strings.TrimPrefix(id, "teamx/") }

type applicationPlugins []string

func (ids *applicationPlugins) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("application_plugins cannot be null")
	}
	return json.Unmarshal(raw, (*[]string)(ids))
}

func (ids applicationPlugins) validate(entries map[string]string) error {
	for i, id := range ids {
		if entries[id] == "" || i > 0 && ids[i-1] >= id {
			return fmt.Errorf("unknown, duplicate or unsorted application plugin %q", id)
		}
		if provider, ok := strings.CutPrefix(id, "teamx/model-gateway/"); ok && !slices.Contains(ids, "teamx/auth/"+provider) {
			return fmt.Errorf("%s requires a matching login provider", id)
		}
	}
	return nil
}

type productDefault struct {
	ApplicationPlugins applicationPlugins `json:"application_plugins,omitzero"`
	Supply             string             `json:"supply"`
	ServiceTargets     []string           `json:"service_targets"`
	ModelRouting       string             `json:"model_routing,omitempty"`
	Platforms          []string           `json:"platforms"`
	ResourceVariant    string             `json:"resource_variant"`
}

func (p *productDefault) UnmarshalJSON(raw []byte) error {
	type value productDefault
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode((*value)(p))
}

type Program struct {
	Package     string `json:"package"`
	Destination string `json:"destination"`
}
type Policy struct {
	ApplicationPluginEntries map[string]string         `json:"application_plugin_entries"`
	ModelRoutingEntries      map[string]string         `json:"model_routing_entries"`
	SchemaVersion            int                       `json:"schema_version"`
	ProductDefaults          map[string]productDefault `json:"product_defaults,omitempty"`
	DefaultPlatforms         []string                  `json:"default_platforms"`
	Platforms                map[string]struct {
		Dependency string    `json:"dependency"`
		Programs   []Program `json:"programs"`
	} `json:"platforms"`
	Targets  []string            `json:"targets"`
	Profiles map[string][]string `json:"profiles"`
}

func parsePolicy(raw []byte) Policy {
	var p Policy
	if err := json.Unmarshal(raw, &p); err != nil || (p.SchemaVersion < 1 || p.SchemaVersion > 3) {
		panic("invalid generated delivery policy")
	}
	if p.SchemaVersion == 1 {
		for name := range p.Platforms {
			p.DefaultPlatforms = append(p.DefaultPlatforms, name)
		}
		slices.Sort(p.DefaultPlatforms)
	}
	if p.DefaultPlatforms == nil || !slices.IsSorted(p.DefaultPlatforms) {
		panic("invalid default platforms")
	}
	for i, name := range p.DefaultPlatforms {
		if _, ok := p.Platforms[name]; !ok || i > 0 && p.DefaultPlatforms[i-1] == name {
			panic("invalid default platform")
		}
	}

	if p.SchemaVersion == 3 && (p.ModelRoutingEntries == nil || len(p.ProductDefaults) == 0) {
		panic("missing product defaults or routing entries")
	}
	routes := make(map[string]bool)
	for id, path := range p.ModelRoutingEntries {
		_, platform := p.Platforms[id]
		if !deliveryName.MatchString(id) || platform || routes[path] || !strings.HasPrefix(path, routingPrefix) || !deliveryName.MatchString(strings.TrimPrefix(path, routingPrefix)) {
			panic("invalid model routing entry")
		}
		routes[path] = true
	}
	for id, name := range p.ApplicationPluginEntries {
		kind, provider, ok := strings.Cut(strings.TrimPrefix(id, "teamx/"), "/")
		if !ok || !strings.HasPrefix(id, "teamx/") || (kind != "auth" && kind != "model-gateway") || !deliveryName.MatchString(provider) || name != kind+"-"+provider || p.ModelRoutingEntries[name] != "" {
			panic("invalid application plugin entry")
		}
		if _, ok := p.Platforms[name]; ok {
			panic("conflicting application plugin entry")
		}
	}
	for profile, entry := range p.ProductDefaults {
		if entry.ApplicationPlugins != nil {
			slices.Sort(entry.ApplicationPlugins)
			if err := entry.ApplicationPlugins.validate(p.ApplicationPluginEntries); err != nil {
				panic(err)
			}
		}
		if p.SchemaVersion < 3 {
			entry.Supply = profile
			p.ProductDefaults[profile] = entry
		}
		if !deliveryName.MatchString(profile) || p.Profiles[entry.Supply] == nil ||
			(p.SchemaVersion == 3 && (entry.ServiceTargets == nil || entry.ModelRouting != "" && p.ModelRoutingEntries[entry.ModelRouting] == "")) ||
			entry.Platforms == nil || !slices.IsSorted(entry.Platforms) ||
			(entry.ResourceVariant != "legacy-full/v1" && entry.ResourceVariant != "selected/v1") {
			panic("invalid product default: " + profile)
		}
		for i, target := range entry.ServiceTargets {
			if !slices.Contains(p.Targets, target) || slices.Contains(entry.ServiceTargets[:i], target) {
				panic("invalid service target: " + profile)
			}
		}
		for i, name := range entry.Platforms {
			if _, ok := p.Platforms[name]; !ok || i > 0 && entry.Platforms[i-1] == name {
				panic("invalid product platform: " + profile)
			}
		}
	}
	return p
}

var policy = parsePolicy(policyJSON)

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

func (c Composition) digest() string {
	raw, _ := json.Marshal(struct {
		SchemaVersion      int                `json:"schema_version"`
		Entries            []string           `json:"entries"`
		FixedBase          string             `json:"fixed_base"`
		ResourceVariant    string             `json:"resource_variant"`
		ApplicationPlugins applicationPlugins `json:"application_plugins,omitzero"`
	}{c.SchemaVersion, c.Entries, c.FixedBase, c.ResourceVariant, c.ApplicationPlugins})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func DefaultComposition() Composition {
	c := Composition{SchemaVersion: 1, Platforms: []string{}, Entries: []string{}, FixedBase: "file-dsh/v1", ResourceVariant: "legacy-full/v1", Default: true}
	c.Platforms = slices.Clone(policy.DefaultPlatforms)
	slices.Sort(c.Platforms)
	for _, name := range c.Platforms {
		c.Entries = append(c.Entries, "github.com/go-aie/teamx/builtin/platforms/"+name)
	}
	c.ID = c.digest()
	return c
}

// ProductComposition is only for new implicit product builds. DefaultComposition
// remains the interpretation of historical manifests without composition.
func ProductComposition(profile string) (Composition, error) {
	if _, ok := policy.Profiles[profile]; policy.ProductDefaults == nil && ok {
		return DefaultComposition(), nil
	}
	entry, ok := policy.ProductDefaults[profile]
	if !ok {
		return Composition{}, fmt.Errorf("unknown delivery profile %q", profile)
	}
	c := Composition{SchemaVersion: 1, Platforms: slices.Clone(entry.Platforms), Entries: []string{}, FixedBase: "file-dsh/v1", ResourceVariant: entry.ResourceVariant}
	for _, name := range c.Platforms {
		c.Entries = append(c.Entries, "github.com/go-aie/teamx/builtin/platforms/"+name)
	}
	if entry.ModelRouting != "" {
		c.Entries = append(c.Entries, policy.ModelRoutingEntries[entry.ModelRouting])
		slices.Sort(c.Entries)
	}
	if entry.ApplicationPlugins != nil {
		c.SchemaVersion, c.ApplicationPlugins = 2, slices.Clone(entry.ApplicationPlugins)
		for _, id := range c.ApplicationPlugins {
			c.Entries = append(c.Entries, applicationPath(id))
		}
		slices.Sort(c.Entries)
	}
	c.Default = c.SchemaVersion == 1 && slices.Equal(c.Platforms, policy.DefaultPlatforms) && len(c.Entries) == len(c.Platforms)
	c.ID = c.digest()
	return c, nil
}

// IsProductDefault compares the complete identity, including resource variant
// and extension entries; it never changes Composition.Default's old meaning.
func IsProductDefault(profile string, c Composition) bool {
	if c.Validate() != nil {
		return false
	}
	product, err := ProductComposition(profile)
	return err == nil && c.ID == product.ID
}

func (c Composition) Validate() error {
	if (c.SchemaVersion != 1 && c.SchemaVersion != 2) || (c.SchemaVersion == 2) != (c.ApplicationPlugins != nil) || c.FixedBase != "file-dsh/v1" || (c.ResourceVariant != "legacy-full/v1" && c.ResourceVariant != "selected/v1") || c.Platforms == nil || c.Entries == nil || c.ID != c.digest() {
		return errors.New("unknown or invalid composition identity")
	}
	if !slices.IsSorted(c.Platforms) || !slices.IsSorted(c.Entries) {
		return errors.New("composition must be normalized")
	}
	for i, name := range c.Platforms {
		if _, ok := policy.Platforms[name]; !ok || i > 0 && c.Platforms[i-1] == name {
			return errors.New("invalid composition platforms")
		}
	}
	if err := c.ApplicationPlugins.validate(policy.ApplicationPluginEntries); err != nil {
		return err
	}
	for _, id := range c.ApplicationPlugins {
		if !slices.Contains(c.Entries, applicationPath(id)) {
			return errors.New("missing application plugin entry")
		}
	}
	const prefix = "github.com/go-aie/teamx/builtin/platforms/"
	routed := false
	for i, entry := range c.Entries {
		if entry == "" || strings.ContainsAny(entry, " \\\n\r\t") || i > 0 && c.Entries[i-1] == entry {
			return errors.New("invalid composition entries")
		}
		if suffix, ok := strings.CutPrefix(entry, applicationPrefix); ok && !slices.Contains(c.ApplicationPlugins, "teamx/"+suffix) {
			return errors.New("unexpected application plugin entry")
		}
		if strings.HasPrefix(entry, routingPrefix) {
			if routed || !slices.Contains(slices.Collect(maps.Values(policy.ModelRoutingEntries)), entry) {
				return errors.New("unknown or duplicate model routing entry")
			}
			routed = true
		}
		if strings.HasPrefix(entry, prefix) && !slices.Contains(c.Platforms, strings.TrimPrefix(entry, prefix)) {
			return errors.New("composition entry/platform mismatch")
		}
	}
	for _, name := range c.Platforms {
		if !slices.Contains(c.Entries, prefix+name) {
			return errors.New("missing composition platform entry")
		}
	}
	d := DefaultComposition()
	if c.Default != (c.SchemaVersion == 1 && slices.Equal(c.Platforms, d.Platforms) && slices.Equal(c.Entries, d.Entries)) {
		return errors.New("composition default mismatch")
	}
	return nil
}

type Plan struct {
	SchemaVersion       int       `json:"schema_version"`
	Profile             string    `json:"profile"`
	Platforms           []string  `json:"platforms"`
	BundledDependencies []string  `json:"bundled_dependencies"`
	HostDependencies    []string  `json:"host_dependencies"`
	Programs            []Program `json:"programs"`
}

func Resolve(profile string, c *Composition) (Plan, error) {
	if c == nil {
		d := DefaultComposition()
		c = &d
	} else if err := c.Validate(); err != nil {
		return Plan{}, err
	}
	supply := profile
	if policy.ProductDefaults != nil {
		supply = policy.ProductDefaults[profile].Supply
	}
	supplied, ok := policy.Profiles[supply]
	if !ok {
		return Plan{}, fmt.Errorf("unknown delivery profile %q", profile)
	}
	p := Plan{1, profile, slices.Clone(c.Platforms), []string{}, []string{}, []Program{}}
	platformDeps, selectedDeps := []string{}, []string{}
	for _, entry := range policy.Platforms {
		if entry.Dependency != "" {
			platformDeps = append(platformDeps, entry.Dependency)
		}
	}
	for _, name := range c.Platforms {
		entry := policy.Platforms[name]
		p.Programs = append(p.Programs, entry.Programs...)
		if entry.Dependency == "" {
			continue // Native API platforms have no host or bundled CLI.
		}
		selectedDeps = append(selectedDeps, entry.Dependency)
		if !slices.Contains(supplied, entry.Dependency) {
			p.HostDependencies = append(p.HostDependencies, entry.Dependency)
		}
	}
	for _, dep := range supplied {
		if !slices.Contains(platformDeps, dep) || slices.Contains(selectedDeps, dep) {
			p.BundledDependencies = append(p.BundledDependencies, dep)
		}
	}
	return p, nil
}
