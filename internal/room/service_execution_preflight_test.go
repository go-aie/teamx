//go:build darwin || linux

package room

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
				r := serviceTestRegistration(t)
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
				descriptor := filepath.Join(r.Home, "execution", filepath.Base(filepath.Dir(filepath.Dir(physical)))+".json")
				schema := 2
				if kind == "descriptor" {
					schema = 1
				}
				serviceTestFile(t, descriptor, executionJSON(t, srt.Config{SchemaVersion: schema}), 0600)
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
