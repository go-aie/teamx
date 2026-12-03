package recipe

import (
	_ "embed"
	"encoding/json"
	"slices"
)

// This static ownership description is shared with the packaging projections.
// Versions and download sources remain exclusively in the dependency locks.
//
//go:embed platform-delivery.json
var platformDeliveryJSON []byte

type deliveryEntry struct {
	Dependency string    `json:"dependency"`
	Programs   []Program `json:"programs"`
}
type deliveryPolicy struct {
	SchemaVersion    int                      `json:"schema_version"`
	DefaultPlatforms []string                 `json:"default_platforms"`
	Platforms        map[string]deliveryEntry `json:"platforms"`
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
	return p
}

var deliveryDescription = parseDeliveryPolicy(platformDeliveryJSON)
var platformDelivery = deliveryDescription.Platforms
var defaultPlatforms = slices.Clone(deliveryDescription.DefaultPlatforms)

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
