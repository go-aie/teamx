//go:build e2e && linux

package srt

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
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
	c, err := ReadConfig(path)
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
		}
		data, err := os.ReadFile(receipt)
		if err != nil || json.Unmarshal(data, &expected) != nil || expected.Runtime.Execution == nil {
			t.Fatal("missing prepared execution identity", err)
		}
		if err := agent.CheckExecutionCompatibility(&id, expected.Runtime.Execution); err != nil || id.RuntimeSHA256 != expected.Runtime.Execution.RuntimeSHA256 || id.CompatibilitySHA256 != expected.Runtime.Execution.CompatibilitySHA256 {
			t.Fatal("installed observation changed identity", err)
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

// Exercise two installed releases without loading a model or contacting the service.
func TestInstalledRetainedRuntimeServiceCLI(t *testing.T) {
	current, old := os.Getenv("TEAMX_SRT_CURRENT_DESCRIPTOR"), os.Getenv("TEAMX_SRT_RETAINED_DESCRIPTOR")
	if current == "" || old == "" {
		t.Skip("requires two installed SRT descriptors")
	}
	read := func(path string) Config {
		c, err := ReadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c, archived := read(current), read(old)
	f := New(c)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := f.Check(ctx); err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(filepath.Dir(filepath.Dir(c.Runtime.Path)), "bin/teamx")
	scoped := f.ForSpace("user", "space").(*Factory)
	retained, err := scoped.WithRetainedRuntime(ctx, archived, cli)
	if err != nil {
		t.Fatal(err)
	}
	_, request := policyFixture(t)
	request.BinaryPath = archived.Node.Path
	request.Environment = []string{"TEAMX_CLI=" + cli}
	request.Endpoints = archived.Endpoints[:1]
	request.Args = []string{"-e", `
		const cli = process.env.TEAMX_CLI
		if (require('fs').existsSync(require('path').join(require('path').dirname(cli), 'dsh'))) throw Error('sibling exposed')
		process.stdout.write(require('child_process').execFileSync(cli, ['platforms', 'skill', '--help']))
	`}
	proc, err := retained.Start(ctx, request, func(error) { cancel() })
	if proc != nil {
		defer proc.Stop(time.Second)
	}
	if err != nil {
		t.Fatal(err)
	}
	proc.Stdin().Close()
	out, err := io.ReadAll(proc.Stdout())
	proc.Stop(time.Second)
	if err != nil || proc.Result() != nil || !bytes.Contains(out, []byte("--provider PROVIDER")) {
		detail, _ := proc.Diagnostic()
		t.Fatalf("CLI unavailable in retained runtime: %v %v %s %s", err, proc.Result(), detail, out)
	}
}
