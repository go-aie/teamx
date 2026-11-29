//go:build e2e && linux

package srt

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Explicit credential-free measurement against an installed, protected release.
// Run separate processes on the same descriptor to compare preserved identity
// and work; this neither opens an ACP Session nor calls a model.
func TestInstalledRuntimeVerificationMeasurement(t *testing.T) {
	path := os.Getenv("TEAMX_SRT_MEASURE_DESCRIPTOR")
	if path == "" {
		t.Skip("explicit installed verification measurement required")
	}
	c, err := ReadDeploymentConfig(path)
	if os.Getenv("TEAMX_SRT_MEASURE_DIRECT_LEGACY") == "1" {
		c, err = ReadConfig(path)
	}
	if err != nil {
		t.Fatal(err)
	}
	f := New(c)
	started := time.Now()
	if err := f.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	duration := time.Since(started)
	id, err := f.runtimeIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if receipt := os.Getenv("TEAMX_SRT_MEASURE_RECEIPT"); receipt != "" {
		var expected struct {
			Runtime struct {
				Execution *agent.ExecutionIdentity `json:"execution"`
			} `json:"execution_runtime"`
			Result struct {
				Identity struct {
					Execution *agent.ExecutionIdentity `json:"execution"`
				} `json:"identity"`
			} `json:"result"`
		}
		data, err := os.ReadFile(receipt)
		if err != nil || json.Unmarshal(data, &expected) != nil || expected.Runtime.Execution == nil {
			t.Fatal("missing prepared execution identity", err)
		}
		if err := agent.CheckExecutionCompatibility(&id, expected.Runtime.Execution, f); err != nil || id.RuntimeSHA256 != expected.Runtime.Execution.RuntimeSHA256 || id.CompatibilitySHA256 != expected.Runtime.Execution.CompatibilitySHA256 {
			t.Fatal("installed observation changed identity", err)
		}
		if expected.Result.Identity.Execution == nil {
			t.Fatal("missing original model execution fact")
		}
		if err := agent.CheckExecutionCompatibility(&id, expected.Result.Identity.Execution, f); err != nil {
			t.Fatal("original execution proof changed", err)
		}
	}
	if output := os.Getenv("TEAMX_SRT_MEASURE_REPORT"); output != "" {
		data, err := json.MarshalIndent(map[string]any{"status": "passed", "duration_ms": duration.Milliseconds(), "identity": id, "uid": os.Geteuid(), "model_calls": 0, "session_starts": 0}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(output, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("verified installed identity in %s without a model or ACP Session", duration)
}
