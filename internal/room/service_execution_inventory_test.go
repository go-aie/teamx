//go:build darwin || linux

package room

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/pelletier/go-toml/v2"
)

func executionJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestExecutionDependenciesExcludeAuditAndReportArchivedReceipts(t *testing.T) {
	r := serviceTestRegistration(t)
	r.Execution = "srt"
	var c startupConfig
	raw, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := toml.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	physical, err := filepath.EvalSymlinks(c.Runtime.DSH.BinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	releaseName := filepath.Base(filepath.Dir(filepath.Dir(physical)))
	serviceTestFile(t, filepath.Join(r.Home, "execution", releaseName+".json"), executionJSON(t, srt.Config{SchemaVersion: 2}), 0600)

	catalog := modelTestCatalog()
	entry := catalog.Entries[0]
	c.Models = &catalog
	data, err := toml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Home, "config.toml"), data, 0600); err != nil {
		t.Fatal(err)
	}
	result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: c.Runtime.DSH.BinaryPath})
	result.Identity.Execution = &agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("a", 64)}
	receipt := probedModelValidation(entry, result)
	receipt.ExecutionRuntime.Execution.RuntimeSHA256 = strings.Repeat("b", 64)
	receipt.ExecutionRuntime.Execution.CompatibilitySHA256 = strings.Repeat("c", 64)
	credentials, err := newModelCredentials(r.Home)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveModelValidation(credentials.dir, receipt); err != nil {
		t.Fatal(err)
	}
	// An audit generation has an old execution but no current session reference.
	serviceTestFile(t, filepath.Join(r.Home, "data/agents/retired/session.json.dsh/backend.json"), executionJSON(t, map[string]any{"execution": result.Identity.Execution, "binaryPath": c.Runtime.DSH.BinaryPath}), 0600)
	state := historyRoom(0, "")
	if err := writeServiceJSON(filepath.Join(r.Home, "data/room.json"), state); err != nil {
		t.Fatal(err)
	}
	// Removed memberships have no authority even if their old reference remains.
	serviceTestFile(t, filepath.Join(r.Home, "data/agents/retired/session.json"), `{"obsolete":"audit"}`, 0600)
	inventory, err := serviceExecutionDependencies(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Dependencies) != 0 {
		t.Fatal("audit facts became executable roots", inventory)
	}
	receipt.ExecutionRuntime = nil
	if err := saveModelValidation(credentials.dir, receipt); err != nil {
		t.Fatal(err)
	}
	if err := writeServiceJSON(filepath.Join(r.Home, "spaces.json"), spaceDirectory{Version: 1, Spaces: []SpaceRecord{{ID: "archived", Status: "archived", Roots: spaceRoots{Home: r.Home}}}}); err != nil {
		t.Fatal(err)
	}
	inventory, err = serviceExecutionDependencies(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Dependencies) != 1 || inventory.Dependencies[0].Status != "archived" || inventory.Dependencies[0].RuntimeSHA256 != result.Identity.Execution.RuntimeSHA256 {
		t.Fatal(inventory)
	}
	// Corrupt present data is a blocker, never treated as a missing receipt.
	serviceTestFile(t, filepath.Join(r.Home, "model-validations", entry.executionDigest()+".json"), "{", 0600)
	if _, err := serviceExecutionDependencies(r); err == nil {
		t.Fatal("corrupt reference omitted")
	}
}
