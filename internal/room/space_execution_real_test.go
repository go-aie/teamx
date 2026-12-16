//go:build e2e

package room

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
)

// Explicit installed acceptance only. This inspects pinned executables without
// loading a model credential, sending a prompt or changing business state.
func TestInstalledSpaceExecutionRetainsModelRuntime(t *testing.T) {
	home := os.Getenv("TEAMX_INSTALLED_EXECUTION_HOME")
	if home == "" {
		t.Skip("set TEAMX_INSTALLED_EXECUTION_HOME for installed acceptance")
	}
	deployment, err := readStartupConfig(filepath.Join(home, "config.toml"), true, false)
	if err != nil {
		t.Fatal(err)
	}
	var directory spaceDirectory
	if err := readSnapshot(filepath.Join(home, "spaces.json"), &directory, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	current, err := srt.ReadConfig(deployment.Deployment.Execution.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	protectSRTDeploymentRoots(&current, deployment)
	host := srt.New(current)
	if err := host.Check(t.Context()); err != nil {
		t.Fatal("current execution prerequisites", err)
	}
	cli := filepath.Join(filepath.Dir(filepath.Dir(current.Runtime.Path)), "bin/teamx")
	checked := 0
	for _, record := range directory.Spaces {
		space, err := readStartupConfig(filepath.Join(record.Roots.Home, "config.toml"), true, false)
		if err != nil {
			t.Fatal(err)
		}
		retained, err := retainedSpaceExecutionConfig(deployment, space)
		if err != nil {
			t.Fatal(err)
		}
		factory := host
		if retained != nil {
			factory, err = host.WithRetainedRuntime(t.Context(), *retained, cli)
			if err != nil {
				t.Fatal("retained execution prerequisites", err)
			}
		}
		paths, err := filepath.Glob(filepath.Join(record.Roots.Data, "rooms/*/agents/*/session.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, referencePath := range paths {
			var ref sessionReference
			if err := readSnapshot(referencePath, &ref, maxPrivateFileBytes); err != nil {
				t.Fatal(err)
			}
			if !ref.ManagedModel {
				continue
			}
			path := filepath.Join(filepath.Dir(referencePath), ref.Directory+".model.json")
			var frozen modelSessionSnapshot
			if err := readSnapshot(path, &frozen, maxPrivateFileBytes); err != nil {
				t.Fatal(err)
			}
			if frozen.Legacy {
				continue
			}
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			actual, err := dsh.InspectRuntime(ctx, dsh.Options{BinaryPath: frozen.Profile.BinaryPath, BinaryArgs: frozen.Profile.BinaryArgs, Execution: factory.ForSpace(record.OwnerUserID, record.ID), ExecutionBinding: agent.ExecutionBinding{UserID: record.OwnerUserID, SpaceID: record.ID}})
			cancel()
			if err != nil {
				t.Fatal("retained runtime could not start", err)
			}
			expected := frozen.Runtime
			if err := agent.CheckRuntimeCompatibility(agent.RuntimeIdentity(actual), agent.RuntimeIdentity(expected)); err != nil {
				t.Fatalf("model runtime %s: %v", path, err)
			}
			if actual.BinaryPath != expected.BinaryPath || actual.BinarySHA256 != expected.BinarySHA256 || actual.Execution != nil && actual.Execution.PolicySHA256 != "" {
				t.Fatal("fixed program or model inspection policy differs")
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no retained installed model runtime was checked")
	}
	t.Logf("verified %d existing model runtime identities with the current service CLI after host upgrade", checked)
}
