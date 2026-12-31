// Package modelrouting describes a built-in DSH provider selected at composition.
package modelrouting

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const HostedGateway = "https://ai.space.opencsg.com/v1"

// MatchBase also governs reuse of hosted credentials. Allow one trailing slash only.
func MatchBase(base, want string) bool { return strings.TrimSuffix(base, "/") == want }

type Profile struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Plugin is trusted program data. No fields are sourced from a model entry.
type Plugin struct {
	ID, Ready, Source          string
	Protocol, ModelID, BaseURL string
	Profiles                   []Profile
	FailurePrefix              string
}

func (p Plugin) Digest() string {
	if p.Source == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(p.Source))
	return hex.EncodeToString(sum[:])
}
