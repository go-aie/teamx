//go:build darwin || linux

package room

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/pelletier/go-toml/v2"
)

func TestServiceRestoreRejectsUnmigratedContentBeforeStopping(t *testing.T) {
	for _, version := range []int{1, 2, 3} {
		for _, kind := range []string{"prepared", "current-launcher", "receipt", "descriptor"} {
			t.Run(fmt.Sprintf("v%d/%s", version, kind), func(t *testing.T) {
				sourceRelease := serviceTestRelease(t, "dev-old")
				if kind == "current-launcher" {
					serviceTestFile(t, filepath.Join(sourceRelease, "runtime/srt/package-lock.json"), "fixture", 0644)
					serviceTestChecksums(t, sourceRelease)
				}
				r := serviceTestRegistrationForRelease(t, sourceRelease)
				r.Execution = "srt"
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				var c startupConfig
				data, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
				must(err)
				must(toml.Unmarshal(data, &c))
				// Freeze the physical launcher like installed Space configuration. Preflight
				// must inspect the backup even when this live program later disappears.
				physical, err := filepath.EvalSymlinks(c.Runtime.DSH.BinaryPath)
				must(err)
				if kind != "current-launcher" {
					c.Runtime.DSH.BinaryPath = physical
				}
				catalog := modelTestCatalog()
				c.Models = &catalog
				entry := catalog.Entries[0]
				data, err = toml.Marshal(c)
				must(err)
				must(os.WriteFile(filepath.Join(r.Home, "config.toml"), data, 0600))
				release := filepath.Dir(filepath.Dir(physical))
				descriptor := filepath.Join(r.Home, "execution", filepath.Base(release)+".json")
				schema := 2
				if kind == "descriptor" {
					schema = 1
				}
				manifest := srt.Config{SchemaVersion: schema}
				if kind == "current-launcher" {
					data = append(data, []byte("\n"+personalProfile)...)
					must(os.WriteFile(filepath.Join(r.Home, "config.toml"), data, 0600))
					manifest.Node.Path = filepath.Join(release, "runtime/node/bin/node")
					manifest.Runtime.Path = filepath.Join(release, "runtime/srt")
					manifest.PrivateRoots = []string{r.Home}
					must(writeServiceExecutionConfig(r, release, manifest))
				} else {
					serviceTestFile(t, descriptor, executionJSON(t, manifest), 0600)
				}
				result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: physical})
				result.Identity.Execution = &agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("a", 64)}
				receipt := probedModelValidation(entry, result)
				receipt.ExecutionRuntime.Execution.RuntimeSHA256 = strings.Repeat("b", 64)
				receipt.ExecutionRuntime.Execution.CompatibilitySHA256 = strings.Repeat("c", 64)
				if kind == "receipt" {
					receipt.ExecutionRuntime = nil
				}
				credentials, err := newModelCredentials(r.Home)
				must(err)
				must(saveModelValidation(credentials.dir, receipt))

				// Old audit data is intentionally present in an otherwise usable backup.
				serviceTestFile(t, filepath.Join(r.Home, "data/agents/retired/old.model.json"), `{"runtime":{"execution":{"kind":"srt"}}}`, 0600)
				source := filepath.Join(filepath.Dir(r.Home), "backup")
				switch version {
				case 1:
					createLegacyServiceTestBackup(t, r, source)
				case 2:
					must(os.MkdirAll(source, 0700))
					sha, size, e := writeServiceBackupArchive(t.Context(), r, filepath.Join(source, serviceBackupArchive))
					must(e)
					current, e := filepath.EvalSymlinks(filepath.Join(r.Root, "current"))
					must(e)
					must(writeServiceJSON(filepath.Join(source, "backup.json"), serviceBackup{Version: 2, Created: time.Now().UTC(), Registration: r, Current: filepath.Base(current), ArchiveSHA256: sha, ArchiveSize: size}))
				case 3:
					_, err = prepareServiceBackupPrograms(t.Context(), r, source)
					must(err)
					must(createServiceArchiveBackup(t.Context(), r, source, io.Discard))
				}
				original, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
				must(err)
				if kind == "prepared" || kind == "current-launcher" {
					// Modern backup validation does not borrow the live Home or program paths.
					hidden := r.Root + "-hidden"
					must(os.Rename(r.Root, hidden))
					_, err := verifyServiceRestoreContext(t.Context(), source, r)
					must(os.Rename(hidden, r.Root))
					must(err)
					serviceTestFile(t, filepath.Join(r.Home, "after-backup"), "remove on restore", 0600)
					must(restoreServiceBackup(t.Context(), r, source))
					if _, err := os.Stat(filepath.Join(r.Home, "after-backup")); !os.IsNotExist(err) {
						t.Fatal("new backup was not restored", err)
					}
					restored, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
					must(err)
					if !bytes.Equal(original, restored) {
						t.Fatal("restored configuration changed")
					}
					return
				}
				_, err = verifyServiceRestoreContext(t.Context(), source, r)
				if err == nil {
					t.Fatal("unmigrated or corrupt backup accepted")
				}
				if !errors.Is(err, errExecutionMaintenanceRequired) {
					t.Fatal(err)
				}
				// The actual restore function also rejects before replacing data.
				if err := restoreServiceBackup(t.Context(), r, source); err == nil {
					t.Fatal("restore bypassed preflight")
				}
				current, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
				must(err)
				if !bytes.Equal(current, original) {
					t.Fatal("preflight changed live service")
				}
			})
		}
	}
}

func TestServiceExecutionPreflightChecksCurrentReceipt(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SRT host baseline requires Linux")
	}
	r := serviceTestRegistration(t)
	r.Execution = "srt"
	var c startupConfig
	name := filepath.Join(r.Home, "config.toml")
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = toml.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	binary, err := filepath.EvalSymlinks(c.Runtime.DSH.BinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	catalog := modelTestCatalog()
	c.Models = &catalog
	data, err = toml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
	// A receipt may predate the current selection by several releases.
	current := filepath.Dir(filepath.Dir(binary))
	descriptor := func(root, dshDigest string) srt.Config {
		pin := func(name, digest string) srt.Artifact {
			return srt.Artifact{Path: filepath.Join(root, name), SHA256: strings.Repeat(digest, 64)}
		}
		return srt.Config{
			SchemaVersion: 2, Node: pin("runtime/node/bin/node", "a"), Runtime: pin("runtime/srt", "b"),
			ReadOnly:      []srt.Artifact{pin("bin", "c"), pin("runtime/dsh", dshDigest)},
			HostLibraries: []srt.Artifact{{Path: "/lib/example", SHA256: strings.Repeat("a", 64)}},
		}
	}
	serviceTestFile(t, filepath.Join(r.Home, "execution", filepath.Base(current)+".json"), executionJSON(t, descriptor(current, "d")), 0600)
	release := "original"
	old := filepath.Join(r.Root, "releases", release)
	binary = filepath.Join(old, "bin/dsh")
	serviceTestFile(t, binary, "launcher", 0755)
	config := descriptor(old, "d")
	serviceTestFile(t, filepath.Join(r.Home, "execution", release+".json"), executionJSON(t, config), 0600)
	id, err := srt.ProjectCompatibility(config)
	if err != nil {
		t.Fatal(err)
	}
	entry := catalog.Entries[0]
	result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: binary})
	result.Identity.Execution = &id
	result.Identity.BinarySHA256, err = srt.DigestPath(binary)
	if err != nil {
		t.Fatal(err)
	}
	receipt := filepath.Join(r.Home, "model-validations", entry.executionDigest()+".json")
	serviceTestFile(t, receipt, executionJSON(t, probedModelValidation(entry, result)), 0600)
	candidate := filepath.Join(t.TempDir(), "unpacked")
	target := serviceModelTarget{config: descriptor(candidate, "d"), version: result.Identity.Version, launcherSHA256: result.Identity.BinarySHA256}
	room := *c.Runtime
	room.ManagedModels = true
	serviceTestFile(t, filepath.Join(r.Home, "data/room.json"), executionJSON(t, historyRoom(0, "")), 0600)
	roomPath := filepath.Join(r.Home, "data/room-config.json")
	serviceTestFile(t, roomPath, executionJSON(t, managedRoomConfig{Runtime: &room}), 0600)
	target.config.ReadOnly[0].SHA256 = strings.Repeat("1", 64)
	inspect := func() serviceExecutionInventory {
		t.Helper()
		inventory, err := serviceExecutionDependenciesAt(r, r.Home, "", &target)
		if err != nil {
			t.Fatal(err)
		}
		return inventory
	}
	if err := checkExecutionInventory(inspect()); err != nil {
		t.Fatal(err)
	}
	target.launcherSHA256 = strings.Repeat("0", 64)
	if err := checkExecutionInventory(inspect()); err == nil {
		t.Fatal("accepted changed bin/dsh")
	}
	target.launcherSHA256 = result.Identity.BinarySHA256
	// Only the target runtime/dsh changes. The old proof remains valid.
	target.config.ReadOnly[1].SHA256 = strings.Repeat("e", 64)
	before := savedInputFiles(t, r.Home)
	inventory := inspect()
	if inventory.Checked != 1 || len(inventory.Incompatible) != 1 || checkExecutionInventory(inventory) == nil {
		t.Fatalf("upgrade accepted an incompatible DSH for current/bin/dsh: %+v", inventory)
	}
	conflict := inventory.Incompatible[0]
	if inventory.CheckedModelTargets != 1 || inventory.TargetDSH != target.version || conflict.ValidatedDSH != result.Identity.Version ||
		conflict.ModelID != entry.ID || conflict.Release != release || conflict.Object != receipt || !strings.Contains(conflict.Reason, "runtime/dsh") {
		t.Fatal("missing model target diagnosis", inventory)
	}
	if !reflect.DeepEqual(before, savedInputFiles(t, r.Home)) {
		t.Fatal("inspection changed live data")
	}
	// A reviewed change only permits the old catalog proof to be reused.
	// The CLI must reject an unrecognized inventory even with the same versions.
	manifest := func(root, version, sum string) {
		t.Helper()
		serviceTestFile(t, filepath.Join(root, "manifest.json"), fmt.Sprintf(`{"schema_version":1,"target":"linux-amd64","profile":"standard","dependencies":{"dsh":{"version":%q,"expected_version":%q,"runtime_sha256":%q}}}`, version, version, sum), 0644)
	}
	result.Identity.Version = "0.2.3-alpha.4"
	result.Identity.Agent = dsh.Artifact{Source: "deepseek-harness-acp", Version: "0.0.1"}
	result.Identity.BinarySHA256 = dsh.PackagedLauncherSHA256
	target.launcherSHA256, target.version = dsh.PackagedLauncherSHA256, "0.4.0-rc.2"
	serviceTestFile(t, receipt, executionJSON(t, probedModelValidation(entry, result)), 0600)
	manifest(old, result.Identity.Version, "7ba17b33928ffc0a56550ae02010d0b7af3dc4e4bd3aa76e66a6ae05377226d9")
	manifest(candidate, target.version, "5e82fee9b19fdc8f44b50634a6999c04df201d11178b85c1d35e7a86f04d9c5d")
	before = savedInputFiles(t, r.Home)
	if got := inspect(); got.CheckedModelTargets != 1 || checkExecutionInventory(got) != nil || !reflect.DeepEqual(before, savedInputFiles(t, r.Home)) {
		t.Fatal("reviewed transition must preserve the original receipt", got)
	}
	manifest(candidate, target.version, strings.Repeat("a", 64))
	if err := checkExecutionInventory(inspect()); err == nil {
		t.Fatal("accepted unreviewed package with same DSH version")
	}
	c.Runtime.DSH.BinaryPath = filepath.Join(current, "bin/dsh")
	data, err = toml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	serviceTestFile(t, name, string(data), 0600)
	if _, err := serviceExecutionDependenciesAt(r, r.Home, "", &target); err == nil || !strings.Contains(err.Error(), roomPath) {
		t.Fatal("Room would leave the Space's pinned SRT release", err)
	}
	room.DSH.BinaryPath = c.Runtime.DSH.BinaryPath
	serviceTestFile(t, roomPath, executionJSON(t, managedRoomConfig{Runtime: &room}), 0600)
	if err := checkExecutionInventory(inspect()); err != nil {
		t.Fatal("pinned Space must keep its own DSH", err)
	}
	id.CompatibilitySHA256 = strings.Repeat("f", 64)
	serviceTestFile(t, receipt, executionJSON(t, probedModelValidation(entry, result)), 0600)
	inventory = inspect()
	if inventory.Checked != 1 || len(inventory.Incompatible) != 1 || inventory.Incompatible[0].Object != receipt || checkExecutionInventory(inventory) == nil {
		t.Fatal("changed compatibility was not reported and blocked", inventory)
	}
}
