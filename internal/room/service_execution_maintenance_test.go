//go:build darwin || linux

package room

import (
	"archive/tar"
	"bytes"
	"context"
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

func TestExecutionBaselineBackupReadsOnlyBoundedOriginalDescriptors(t *testing.T) {
	r := serviceTestRegistration(t)
	descriptor := srt.Config{Node: srt.Artifact{Path: filepath.Join(r.Root, "releases/dev-old/runtime/node/bin/node"), SHA256: strings.Repeat("a", 64)}}
	serviceTestFile(t, filepath.Join(r.Home, "execution/dev-old.json"), executionJSON(t, descriptor), 0600)
	backup := filepath.Join(filepath.Dir(r.Root), "original-backup")
	createLegacyServiceTestBackup(t, r, backup)
	b, err := verifyServiceBackupContext(t.Context(), backup, r)
	if err != nil {
		t.Fatal(err)
	}
	needed := map[string]bool{"home/execution/dev-old.json": true}
	result, err := readServiceExecutionBaselines(t.Context(), backup, b, needed)
	if err != nil || result["home/execution/dev-old.json"].Node != descriptor.Node {
		t.Fatal(result, err)
	}
	wrong := r
	wrong.InstallationID = "another-instance"
	if _, err := verifyServiceBackupContext(t.Context(), backup, wrong); err == nil {
		t.Fatal("cross-instance evidence accepted")
	}
	for _, header := range []*tar.Header{
		{Name: "home/execution/dev-old.json", Typeflag: tar.TypeSymlink, Linkname: "../../config.toml", Mode: 0600},
		{Name: "home/execution/dev-old.json", Typeflag: tar.TypeReg, Size: 65 << 10, Mode: 0600},
		{Name: "home/execution/dev-old.json", Typeflag: tar.TypeReg, Mode: 0644},
	} {
		var payload bytes.Buffer
		tw := tar.NewWriter(&payload)
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Size > 0 {
			_, _ = tw.Write(make([]byte, header.Size))
		}
		_ = tw.Close()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, serviceBackupArchive), payload.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readServiceExecutionBaselines(context.Background(), dir, serviceBackup{Version: 2}, needed); err == nil {
			t.Fatal("unsafe descriptor accepted", header)
		}
	}
}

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

func TestExecutionMaintenanceCommitRechecksInputsAndConflicts(t *testing.T) {
	r := serviceTestRegistration(t)
	r.Execution = "srt"
	var c startupConfig
	data, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := toml.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	binary, err := filepath.EvalSymlinks(c.Runtime.DSH.BinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	release := filepath.Base(filepath.Dir(filepath.Dir(binary)))
	descriptor := filepath.Join(r.Home, "execution", release+".json")
	if err := os.MkdirAll(filepath.Dir(descriptor), 0700); err != nil {
		t.Fatal(err)
	}
	old := srt.Config{SchemaVersion: 1, Node: srt.Artifact{Path: binary, SHA256: strings.Repeat("a", 64)}}
	serviceTestFile(t, descriptor, executionJSON(t, old), 0600)
	inventory, err := serviceExecutionDependencies(r)
	if err != nil {
		t.Fatal(err)
	}
	next := old
	next.SchemaVersion = 2
	baseline := filepath.Join(r.Home, "execution/baselines", release, srt.LegacyDigest(old)+".json")
	m := serviceExecutionMaintenance{inventory: inventory, originals: map[string]srt.Config{descriptor: old}, configs: map[string]srt.Config{descriptor: next}, baselines: map[string]srt.Config{baseline: old}}
	changed := old
	changed.Node.SHA256 = strings.Repeat("b", 64)
	if err := writeServiceJSON(descriptor, changed); err != nil {
		t.Fatal(err)
	}
	if err := m.commit(r); err == nil {
		t.Fatal("changed descriptor was overwritten")
	}
	if _, err := os.Stat(baseline); !os.IsNotExist(err) {
		t.Fatal("failed precommit published evidence", err)
	}
	if err := writeServiceJSON(descriptor, old); err != nil {
		t.Fatal(err)
	}
	if err := m.commit(r); err != nil {
		t.Fatal(err)
	}
	saved, err := srt.ReadConfig(descriptor)
	if err != nil || saved.SchemaVersion != 2 {
		t.Fatal(saved, err)
	}
	m.inventory, err = serviceExecutionDependencies(r)
	if err != nil {
		t.Fatal(err)
	}
	m.originals[descriptor] = next
	if err := m.commit(r); err != nil {
		t.Fatal("same content retry failed", err)
	}
	if err := writeServiceJSON(baseline, changed); err != nil {
		t.Fatal(err)
	}
	if err := m.commit(r); err == nil {
		t.Fatal("conflicting baseline was overwritten")
	}
}
