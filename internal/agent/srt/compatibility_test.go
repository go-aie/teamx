package srt

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCompatibilityDigestAndPolicyPreserveLibraryBoundary(t *testing.T) {
	c := Config{Node: Artifact{Path: "/release/node", SHA256: digest([]byte("node"))}, ReadOnly: []Artifact{{Path: "/release/bin", SHA256: digest([]byte("bin"))}}, HostLibraries: []Artifact{{Path: "/usr/lib/lib.so", SHA256: digest([]byte("old"))}}}
	host := installedHost{}
	host.System.ID = "ubuntu"
	host.System.Version = "22.04"
	host.System.Glibc = "glibc 2.35"
	paths := []string{c.HostLibraries[0].Path}
	before := compatibilityDigest(c, host, paths)
	legacy := c
	legacy.HostLibraries = nil
	legacy.ReadOnly = append(append([]Artifact(nil), c.ReadOnly...), c.HostLibraries...)
	if !reflect.DeepEqual(New(c).basePolicy(), New(legacy).basePolicy()) {
		t.Fatal("classification changed policy serialization")
	}
	c.HostLibraries[0].SHA256 = digest([]byte("new"))
	if compatibilityDigest(c, host, paths) != before {
		t.Fatal("library bytes entered compatibility digest")
	}
	data, _ := json.Marshal(New(c).basePolicy())
	oldData, _ := json.Marshal(New(legacy).basePolicy())
	if string(data) != string(oldData) {
		t.Fatal("policy bytes changed")
	}
	for _, change := range []func(*Config, *installedHost, *[]string){
		func(c *Config, _ *installedHost, _ *[]string) { c.Node.SHA256 = digest([]byte("new node")) },
		func(c *Config, _ *installedHost, _ *[]string) { c.Bwrap.Path = "/other/bwrap" },
		func(_ *Config, h *installedHost, _ *[]string) { h.System.Glibc = "glibc 2.39" },
		func(_ *Config, _ *installedHost, p *[]string) { *p = []string{"/other/lib.so"} },
	} {
		next, h, p := c, host, paths
		change(&next, &h, &p)
		if compatibilityDigest(next, h, p) == before {
			t.Fatal("fixed identity change accepted")
		}
	}
}
