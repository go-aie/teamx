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

var platformDelivery = func() map[string]struct {
	Dependency string    `json:"dependency"`
	Programs   []Program `json:"programs"`
} {
	var policy struct {
		SchemaVersion int `json:"schema_version"`
		Platforms     map[string]struct {
			Dependency string    `json:"dependency"`
			Programs   []Program `json:"programs"`
		} `json:"platforms"`
	}
	if err := json.Unmarshal(platformDeliveryJSON, &policy); err != nil || policy.SchemaVersion != 1 {
		panic("invalid platform delivery description")
	}
	return policy.Platforms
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
