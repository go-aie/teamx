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
	"slices"
	"strings"
)

//go:generate node ../../scripts/generate-delivery-policy.mjs
//go:embed policy.json
var policyJSON []byte

const (
	autoRouting = "opencsg-auto"
	autoEntry   = "github.com/go-aie/teamx/builtin/modelrouting/opencsg"
)

type productDefault struct {
	ModelRouting    string   `json:"model_routing,omitempty"`
	Platforms       []string `json:"platforms"`
	ResourceVariant string   `json:"resource_variant"`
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
	SchemaVersion    int                       `json:"schema_version"`
	ProductDefaults  map[string]productDefault `json:"product_defaults,omitempty"`
	DefaultPlatforms []string                  `json:"default_platforms"`
	Platforms        map[string]struct {
		Dependency string    `json:"dependency"`
		Programs   []Program `json:"programs"`
	} `json:"platforms"`
	Profiles map[string][]string `json:"profiles"`
}

func parsePolicy(raw []byte) Policy {
	var p Policy
	if err := json.Unmarshal(raw, &p); err != nil || (p.SchemaVersion != 1 && p.SchemaVersion != 2) {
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

	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	if _, exists := fields["product_defaults"]; exists {
		if p.SchemaVersion != 2 || len(p.ProductDefaults) != 4 {
			panic("invalid product defaults")
		}
		for _, profile := range []string{"core", "standard", "opencsg", "full"} {
			entry, ok := p.ProductDefaults[profile]
			if !ok || (entry.ModelRouting != "" && entry.ModelRouting != autoRouting) || entry.Platforms == nil || !slices.IsSorted(entry.Platforms) ||
				(entry.ResourceVariant != "legacy-full/v1" && entry.ResourceVariant != "selected/v1") {
				panic("invalid product default")
			}
			for i, name := range entry.Platforms {
				if _, ok := p.Platforms[name]; !ok || i > 0 && entry.Platforms[i-1] == name {
					panic("invalid product platform")
				}
			}
		}
	}
	return p
}

var policy = parsePolicy(policyJSON)

type Composition struct {
	SchemaVersion   int      `json:"schema_version"`
	ID              string   `json:"id"`
	Default         bool     `json:"default"`
	Platforms       []string `json:"platforms"`
	Entries         []string `json:"entries"`
	FixedBase       string   `json:"fixed_base"`
	ResourceVariant string   `json:"resource_variant"`
}

func (c Composition) digest() string {
	raw, _ := json.Marshal(struct {
		SchemaVersion   int      `json:"schema_version"`
		Entries         []string `json:"entries"`
		FixedBase       string   `json:"fixed_base"`
		ResourceVariant string   `json:"resource_variant"`
	}{c.SchemaVersion, c.Entries, c.FixedBase, c.ResourceVariant})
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
	if _, ok := policy.Profiles[profile]; !ok {
		return Composition{}, fmt.Errorf("unknown delivery profile %q", profile)
	}
	entry, ok := policy.ProductDefaults[profile]
	if !ok {
		return DefaultComposition(), nil
	}
	c := Composition{SchemaVersion: 1, Platforms: slices.Clone(entry.Platforms), Entries: []string{}, FixedBase: "file-dsh/v1", ResourceVariant: entry.ResourceVariant}
	for _, name := range c.Platforms {
		c.Entries = append(c.Entries, "github.com/go-aie/teamx/builtin/platforms/"+name)
	}
	if entry.ModelRouting == autoRouting {
		c.Entries = append(c.Entries, autoEntry)
		slices.Sort(c.Entries)
	}
	c.Default = slices.Equal(c.Platforms, policy.DefaultPlatforms) && len(c.Entries) == len(c.Platforms)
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
	if c.SchemaVersion != 1 || c.FixedBase != "file-dsh/v1" || (c.ResourceVariant != "legacy-full/v1" && c.ResourceVariant != "selected/v1") || c.Platforms == nil || c.Entries == nil || c.ID != c.digest() {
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
	const prefix = "github.com/go-aie/teamx/builtin/platforms/"
	for i, entry := range c.Entries {
		if entry == "" || strings.ContainsAny(entry, " \\\n\r\t") || i > 0 && c.Entries[i-1] == entry {
			return errors.New("invalid composition entries")
		}
		if strings.HasPrefix(entry, "github.com/go-aie/teamx/builtin/modelrouting/") && entry != autoEntry {
			return errors.New("unknown model routing entry")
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
	if c.Default != (slices.Equal(c.Platforms, d.Platforms) && slices.Equal(c.Entries, d.Entries)) {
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
	supplied, ok := policy.Profiles[profile]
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
