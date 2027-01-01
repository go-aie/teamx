// Package modelrouting describes a built-in DSH provider selected at composition.
package modelrouting

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// MatchBase also governs reuse of hosted credentials. Allow one trailing slash only.
func MatchBase(base, want string) bool { return strings.TrimSuffix(base, "/") == want }

type Profile struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Plugin is trusted program data. No fields are sourced from a model entry.
type Plugin struct {
	ID, Ready, Source          string
	Protocol, ModelID, BaseURL string
	Profiles                   []Profile
	FailurePrefix              string

	// InitialProfile applies only when a user chooses this preset in the form.
	DisplayName, Description, InitialProfile string
}

func (p Plugin) Digest() string {
	if p.Source == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(p.Source))
	return hex.EncodeToString(sum[:])
}
