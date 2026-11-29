package agent

import (
	"strings"
	"testing"
)

func TestExecutionCompatibility(t *testing.T) {
	hash := func(s string) string { return strings.Repeat(s, 64) }
	base := ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: hash("a"), CompatibilitySHA256: hash("b"), PolicySHA256: hash("c")}
	for _, tc := range []struct {
		name   string
		change func(*ExecutionIdentity)
		accept bool
	}{
		{"same", func(*ExecutionIdentity) {}, true},
		{"library bytes", func(id *ExecutionIdentity) { id.RuntimeSHA256 = hash("d") }, true},
		{"program or baseline", func(id *ExecutionIdentity) { id.CompatibilitySHA256 = hash("d") }, false},
		{"policy", func(id *ExecutionIdentity) { id.PolicySHA256 = hash("d") }, false},
		{"version", func(id *ExecutionIdentity) { id.Version = "2" }, false},
		{"kind", func(id *ExecutionIdentity) { id.Kind = "other" }, false},
		{"malformed", func(id *ExecutionIdentity) { id.RuntimeSHA256 = "invalid" }, false},
		{"missing compatibility exact", func(id *ExecutionIdentity) { id.CompatibilitySHA256 = "" }, false},
		{"missing compatibility changed", func(id *ExecutionIdentity) { id.CompatibilitySHA256 = ""; id.RuntimeSHA256 = hash("d") }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actual := base
			tc.change(&actual)
			if err := CheckExecutionCompatibility(&actual, &base); (err == nil) != tc.accept {
				t.Fatal(err)
			}
			if err := CheckExecutionCompatibility(&base, &actual); (err == nil) != tc.accept {
				t.Fatal("asymmetric", err)
			}
		})
	}
	if err := CheckExecutionCompatibility(nil, &base); err == nil {
		t.Fatal("native became wildcard")
	}
	if err := CheckExecutionCompatibility(nil, &ExecutionIdentity{}); err != nil {
		t.Fatal(err)
	}
	custom := base
	custom.Kind = "custom"
	custom.CompatibilitySHA256 = ""
	other := custom
	other.RuntimeSHA256 = hash("d")
	if CheckExecutionCompatibility(&custom, &other) == nil {
		t.Fatal("custom execution became compatible")
	}
}

func TestRuntimeCompatibilityKeepsObservedProgramFields(t *testing.T) {
	base := RuntimeIdentity{BinaryPath: "/release/node", BinarySHA256: strings.Repeat("a", 64), BinaryArgs: []string{"/release/dsh.js"}, ScriptSHA256: []string{strings.Repeat("b", 64)}, Version: "1", Agent: Artifact{Source: "dsh", Version: "1"}}
	actual := base
	actual.Agent = Artifact{}
	if err := CheckRuntimeCompatibility(actual, base); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*RuntimeIdentity){
		func(id *RuntimeIdentity) { id.BinaryPath = "/other/node" }, func(id *RuntimeIdentity) { id.BinarySHA256 = "changed" }, func(id *RuntimeIdentity) { id.BinaryArgs = []string{"other"} }, func(id *RuntimeIdentity) { id.ScriptSHA256 = []string{"changed"} }, func(id *RuntimeIdentity) { id.Version = "2" }, func(id *RuntimeIdentity) { id.Agent = Artifact{Source: "other", Version: "1"} },
	} {
		next := actual
		change(&next)
		if CheckRuntimeCompatibility(next, base) == nil {
			t.Fatal("changed observed field accepted", next)
		}
	}
}
