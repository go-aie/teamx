package srt

import (
	"strings"
	"testing"
)

func TestInstalledCompositionRejectsOldDescriptorsAndChangedPrograms(t *testing.T) {
	artifact := func(p string) Artifact { return Artifact{p, strings.Repeat("a", 64)} }
	c := Config{SchemaVersion: 2, Node: artifact("/release/node"), ReadOnly: []Artifact{artifact("/release/bin")}, HostLibraries: []Artifact{artifact("/lib/a.so")}}
	observed := c
	observed.HostLibraries = append([]Artifact(nil), c.HostLibraries...)
	observed.HostLibraries[0].SHA256 = strings.Repeat("b", 64)
	if err := checkInstalledComposition(c, observed); err != nil {
		t.Fatal("library bytes should remain compatible", err)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.SchemaVersion = 0 }, func(c *Config) { c.SchemaVersion = 1 },
		func(c *Config) { c.Node.SHA256 = strings.Repeat("c", 64) },
		func(c *Config) { c.ReadOnly = nil }, func(c *Config) { c.HostLibraries = nil },
		func(c *Config) { c.HostLibraries = []Artifact{artifact("/lib/other.so")} },
		func(c *Config) { c.HostLibraries = []Artifact{{"/lib/a.so", "invalid"}} },
	} {
		next := c
		change(&next)
		if checkInstalledComposition(next, observed) == nil {
			t.Fatal("unsupported composition accepted", next)
		}
	}
}
