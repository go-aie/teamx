package recipe

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"slices"
)

// This static ownership description is shared with the packaging projections.
// Versions and download sources remain exclusively in the dependency locks.
//
//go:embed platform-delivery.json
var platformDeliveryJSON []byte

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

type deliveryEntry struct {
	Dependency string    `json:"dependency"`
	Programs   []Program `json:"programs"`
}
type deliveryPolicy struct {
	SchemaVersion    int                       `json:"schema_version"`
	ProductDefaults  map[string]productDefault `json:"product_defaults,omitempty"`
	DefaultPlatforms []string                  `json:"default_platforms"`
	Platforms        map[string]deliveryEntry  `json:"platforms"`
}

func parseDeliveryPolicy(raw []byte) deliveryPolicy {
	var p deliveryPolicy
	if err := json.Unmarshal(raw, &p); err != nil || (p.SchemaVersion != 1 && p.SchemaVersion != 2) || len(p.Platforms) == 0 {
		panic("invalid platform delivery description")
	}
	if p.SchemaVersion == 1 {
		// The legacy description had only the original selected/full set.
		for name := range p.Platforms {
			p.DefaultPlatforms = append(p.DefaultPlatforms, name)
		}
		slices.Sort(p.DefaultPlatforms)
	}
	if p.DefaultPlatforms == nil || !slices.IsSorted(p.DefaultPlatforms) {
		panic("missing or unsorted default platforms")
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

var deliveryDescription = parseDeliveryPolicy(platformDeliveryJSON)
var platformDelivery = deliveryDescription.Platforms
var defaultPlatforms = slices.Clone(deliveryDescription.DefaultPlatforms)

// Ordinary source builds expose the full product selection. Historical recipes
// and manifests still use defaultPlatforms, independent of product defaults.
var developmentPlatforms = func() []string {
	if full, ok := deliveryDescription.ProductDefaults["full"]; ok {
		return slices.Clone(full.Platforms)
	}
	return slices.Clone(defaultPlatforms)
}()

func platformNames() []string {
	result := make([]string, 0, len(platformDelivery))
	for name := range platformDelivery {
		result = append(result, name)
	}
	slices.Sort(result)
	return result
}

// Programs derives the selected Go helpers regardless of CLI supply mode.
func Programs(n Normalized) []Program {
	result := []Program{}
	for _, platform := range n.Composition.Platforms {
		result = append(result, platformDelivery[platform].Programs...)
	}
	return result
}
