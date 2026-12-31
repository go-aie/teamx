package srt

import (
	"encoding/json"
	"reflect"
	"runtime"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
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

func TestModelUpgradeRequiresSameRuntimeAcrossManagedReleases(t *testing.T) {
	config := func(root string) Config {
		pin := func(path string) Artifact { return Artifact{root + path, digest([]byte(path))} }
		return Config{SchemaVersion: 2, Node: pin("/runtime/node/bin/node"), Runtime: pin("/runtime/srt"),
			Bwrap: Artifact{"/usr/bin/bwrap", digest([]byte("bwrap"))}, Socat: Artifact{"/usr/bin/socat", digest([]byte("socat"))}, Ripgrep: Artifact{"/usr/bin/rg", digest([]byte("rg"))},
			ReadOnly:      []Artifact{{root + "/bin", digest([]byte(root))}, pin("/runtime/dsh")},
			HostLibraries: []Artifact{{"/lib/lib.so", digest([]byte(root))}}}
	}
	current := config("/app/releases/new")
	old := config("/app/releases/old")
	const launcher = "/app/releases/new/bin/dsh"
	if err := checkModelUpgrade(launcher, current, old); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" {
		f := New(current)
		if err := f.verified.check(t.Context(), func() (agent.ExecutionIdentity, error) { return ProjectCompatibility(current) }); err != nil {
			t.Fatal(err)
		}
		original, err := ProjectCompatibility(old)
		if err != nil {
			t.Fatal(err)
		}
		selected, _ := f.runtimeIdentity()
		actual := agent.RuntimeIdentity{BinaryPath: launcher, Execution: &selected}
		proof, err := f.ProjectModelUpgrade(actual, old)
		if err != nil || agent.CheckExecutionCompatibility(&proof.Original, &original) != nil || agent.CheckExecutionCompatibility(&selected, &original) == nil {
			t.Fatal("model upgrade must preserve strict Session compatibility", err)
		}
		selected.PolicySHA256 = digest([]byte("bound Session"))
		if _, err := f.ProjectModelUpgrade(actual, old); err == nil {
			t.Fatal("accepted a policy-bound Session as a probe")
		}
	}
	if !reflect.DeepEqual(current, config("/app/releases/new")) || !reflect.DeepEqual(old, config("/app/releases/old")) {
		t.Fatal("comparison changed the pinned programs")
	}
	if checkModelUpgrade("/app/releases/new/bin/teamx", current, old) == nil || checkModelUpgrade(launcher, current, config("/other/releases/old")) == nil {
		t.Fatal("accepted another binary or service")
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.SchemaVersion = 1 },
		func(c *Config) { c.Node.SHA256 = c.Runtime.SHA256 },
		func(c *Config) { c.Runtime.SHA256 = c.Node.SHA256 },
		func(c *Config) { c.ReadOnly[1].SHA256 = c.Node.SHA256 },
		func(c *Config) { c.ReadOnly[0].Path += "/custom" },
		func(c *Config) { c.ReadOnly = append(c.ReadOnly, c.Node) },
		func(c *Config) { c.Socat.SHA256 = c.Node.SHA256 },
		func(c *Config) { c.HostLibraries[0].Path += ".other" },
	} {
		other := config("/app/releases/old")
		change(&other)
		if checkModelUpgrade(launcher, current, other) == nil {
			t.Fatal("different runtime accepted", other)
		}
	}
}

func TestModelUpgradeOnlyProjectsReviewedCatalogProbe(t *testing.T) {
	previous := agent.ExecutionIdentity{Kind: "srt", Version: Version, RuntimeSHA256: digest([]byte("old")), CompatibilitySHA256: digest([]byte("old programs"))}
	current := agent.ExecutionIdentity{Kind: "srt", Version: Version, RuntimeSHA256: digest([]byte("new")), CompatibilitySHA256: digest([]byte("new programs"))}
	proof := ModelUpgrade{Original: previous, changedDSH: true}
	expected := agent.RuntimeIdentity{BinaryPath: "/app/releases/old/bin/dsh", BinarySHA256: dsh.PackagedLauncherSHA256, Agent: agent.Artifact{Source: "deepseek-harness-acp", Version: "0.0.1"}, Version: "0.2.3-alpha.4", Execution: &previous}
	actual := agent.RuntimeIdentity{BinaryPath: "/app/releases/new/bin/dsh", BinarySHA256: dsh.PackagedLauncherSHA256, Version: "0.4.0-rc.2", Execution: &current}
	if err := proof.Check(actual, expected); err != nil || agent.CheckRuntimeCompatibility(actual, expected) == nil {
		t.Fatal("projection must be specific to the catalog", err)
	}
	for _, change := range []func(*agent.RuntimeIdentity, *agent.RuntimeIdentity){
		func(a, b *agent.RuntimeIdentity) { a.Version, b.Version = b.Version, a.Version },
		func(a, b *agent.RuntimeIdentity) { a.Version = "0.4.0" },
		func(a, b *agent.RuntimeIdentity) {
			a.BinarySHA256 = digest([]byte("custom"))
			b.BinarySHA256 = a.BinarySHA256
		},
		func(a, b *agent.RuntimeIdentity) { a.BinaryArgs = []string{"--custom"}; b.BinaryArgs = a.BinaryArgs },
		func(a, b *agent.RuntimeIdentity) { b.Agent.Version = "other" },
		func(a, b *agent.RuntimeIdentity) {
			id := previous
			id.PolicySHA256 = digest([]byte("policy"))
			b.Execution = &id
		},
	} {
		a, b := actual, expected
		change(&a, &b)
		if proof.Check(a, b) == nil {
			t.Fatalf("unexpected projection %+v / %+v", a, b)
		}
	}
}
