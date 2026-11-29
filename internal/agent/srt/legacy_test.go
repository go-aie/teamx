package srt

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
)

func TestLegacyInstalledProofRequiresExactComposition(t *testing.T) {
	artifact := func(path, content string) Artifact { return Artifact{path, digest([]byte(content))} }
	current := Config{SchemaVersion: 2, Node: artifact("/release/node", "node"), Bwrap: artifact("/usr/bin/bwrap", "bwrap"), Runtime: artifact("/release/runtime/srt", "srt"), ReadOnly: []Artifact{artifact("/release/bin", "bin"), artifact("/release/runtime/dsh", "dsh")}, HostLibraries: []Artifact{artifact("/usr/lib/a.so", "new a"), artifact("/usr/lib/b.so", "new b")}, Endpoints: []string{"https://model.example"}, PrivateRoots: []string{"/private"}}
	old := current
	old.SchemaVersion = 0
	old.ReadOnly = append(append([]Artifact(nil), current.ReadOnly...), current.HostLibraries...)
	old.HostLibraries = nil
	old.ReadOnly[2].SHA256 = digest([]byte("old a"))
	normalized, proof, err := normalizeInstalled(old, current)
	if err != nil || normalized.SchemaVersion != 2 || proof == "" || proof != LegacyDigest(old) {
		t.Fatal(normalized, proof, err)
	}
	if got, _ := json.Marshal(New(old).basePolicy()); string(got) == "" {
		t.Fatal("missing policy")
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.Node.SHA256 = digest([]byte("changed")) },
		func(c *Config) { c.ReadOnly[0], c.ReadOnly[1] = c.ReadOnly[1], c.ReadOnly[0] },
		func(c *Config) { c.ReadOnly[2].Path = "/other/a.so" },
		func(c *Config) { c.ReadOnly[2].SHA256 = "invalid" },
		func(c *Config) { c.ReadOnly = append(c.ReadOnly, artifact("/usr/lib/unrelated.so", "x")) },
		func(c *Config) { c.HostLibraries = current.HostLibraries },
	} {
		next := old
		next.ReadOnly = append([]Artifact(nil), old.ReadOnly...)
		change(&next)
		if _, _, err := normalizeInstalled(next, current); err == nil {
			t.Fatal("unproved legacy composition accepted", next)
		}
	}
	if normalized, _, err := normalizeInstalledBaselines(current, current, []Config{old}); err != nil || normalized.SchemaVersion != 2 {
		t.Fatal("shared observation rejected exact legacy evidence", err)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.Endpoints = []string{"https://other.example"} },
		func(c *Config) { c.PrivateRoots = []string{"/other-private"} },
		func(c *Config) { c.Node.SHA256 = digest([]byte("foreign program")) },
		func(c *Config) { c.SchemaVersion = 2 },
	} {
		other := old
		change(&other)
		if _, _, err := normalizeInstalledBaselines(current, current, []Config{old, other}); err == nil {
			t.Fatal("batch normalization accepted incompatible additional evidence")
		}
	}
	id := agent.ExecutionIdentity{Kind: "srt", Version: Version, RuntimeSHA256: strings.Repeat("a", 64), CompatibilitySHA256: strings.Repeat("b", 64)}
	f := New(current)
	f.verified.identity = &id
	f.verified.legacy = map[string]bool{proof: true}
	expected := id
	expected.RuntimeSHA256 = proof
	expected.CompatibilitySHA256 = ""
	if err := agent.CheckExecutionCompatibility(&id, &expected, f); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*agent.ExecutionIdentity){func(i *agent.ExecutionIdentity) { i.RuntimeSHA256 = strings.Repeat("c", 64) }, func(i *agent.ExecutionIdentity) { i.PolicySHA256 = strings.Repeat("c", 64) }, func(i *agent.ExecutionIdentity) { i.CompatibilitySHA256 = strings.Repeat("c", 64) }} {
		next := expected
		change(&next)
		if agent.CheckExecutionCompatibility(&id, &next, f) == nil {
			t.Fatal("invalid legacy proof accepted")
		}
	}
	unverified := New(current)
	if agent.CheckExecutionCompatibility(&id, &expected, unverified) == nil {
		t.Fatal("proof used before sandbox verification")
	}
}
