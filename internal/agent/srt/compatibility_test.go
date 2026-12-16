package srt

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/agent"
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

func TestNode24SupervisorCompatibility(t *testing.T) {
	c := Config{Node: Artifact{Path: "/release/node", SHA256: node24LinuxSHA256}}
	measure := func() agent.ExecutionIdentity {
		id := agent.ExecutionIdentity{Kind: "srt", Version: Version, RuntimeSHA256: digest([]byte("current"))}
		setCompatibility(&id, c, installedHost{}, nil)
		return id
	}
	actual := measure()
	old := agent.ExecutionIdentity{Kind: "srt", Version: Version, RuntimeSHA256: digest([]byte("old")), CompatibilitySHA256: actual.EquivalentCompatibilitySHA256}
	if old.CompatibilitySHA256 == actual.CompatibilitySHA256 || agent.CheckExecutionCompatibility(&actual, &old) != nil {
		t.Fatal("retained Node 24 did not accept its previous supervisor")
	}
	b, err := json.Marshal(actual)
	if err != nil {
		t.Fatal(err)
	}
	var saved agent.ExecutionIdentity
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.EquivalentCompatibilitySHA256 != "" || agent.CheckExecutionCompatibility(&saved, &old) == nil || agent.CheckExecutionCompatibility(&old, &actual) == nil {
		t.Fatal("a persisted or expected identity granted compatibility")
	}
	old.PolicySHA256 = digest([]byte("different policy"))
	if agent.CheckExecutionCompatibility(&actual, &old) == nil {
		t.Fatal("policy change accepted")
	}
	old.PolicySHA256 = ""
	c.Node.Path = "/other/node"
	changed := measure()
	if agent.CheckExecutionCompatibility(&changed, &old) == nil {
		t.Fatal("program path change accepted")
	}
	c.Node.SHA256 = digest([]byte("other node"))
	if measure().EquivalentCompatibilitySHA256 != "" {
		t.Fatal("unreviewed Node accepted")
	}
}
