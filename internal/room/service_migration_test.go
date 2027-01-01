//go:build darwin || linux

package room

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	gitlabplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	scionplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/delivery"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
)

func migrationCatalog(t *testing.T, profile string) *platforms.Catalog {
	t.Helper()
	factories := []platforms.Factory{gitlabplatform.Definition, larkplatform.Definition}
	if profile == "opencsg" {
		factories = append(factories, scionplatform.Definition)
	}
	c, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func migrationScionConnection(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, "platform-connections.json")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	reader := offlinePlatformRegistry(migrationCatalog(t, "opencsg"), registry.Store{Path: path, Check: func(bool) error { return nil }, Save: func(name string, v any, _ int64) error { return writeServiceJSON(name, v) }})
	profile := platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("a", 32), Executable: "/absent/scn", CLIVersion: scion.CLIVersion}
	change, err := reader.Plan(registry.Request{ID: strings.Repeat("b", 32), Name: "Scion", Provider: "scion", URL: "https://scion.invalid", CLIProfile: &profile}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reader.Commit(change); err != nil {
		t.Fatal(err)
	}
}

func TestServiceMigrationChecksRecoverableSpacesReadOnly(t *testing.T) {
	r := serviceTestRegistration(t)
	space := SpaceRecord{ID: strings.Repeat("a", 32), Status: "archived"}
	space.Roots = hostedSpaceRoots(r.Home, space.ID)
	serviceTestFile(t, filepath.Join(space.Roots.Home, "config.toml"), "", 0600)
	serviceTestFile(t, filepath.Join(space.Roots.Data, "rooms", "example", "room-config.json"), `{"opening_message":"Scion","instructions":"scion"}`, 0600)
	if err := writeServiceJSON(filepath.Join(r.Home, "spaces.json"), spaceDirectory{Version: 1, Spaces: []SpaceRecord{space}}); err != nil {
		t.Fatal(err)
	}
	check := func(profile string, want string) {
		t.Helper()
		before := savedInputFiles(t, r.Home)
		_, err := checkMigrationSpaces(r, migrationCatalog(t, profile))
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("expected %q, got %v", want, err)
		}
		if !reflect.DeepEqual(before, savedInputFiles(t, r.Home)) {
			t.Fatal("preflight changed saved data")
		}
	}
	check("standard", "")
	for _, pair := range [][2]string{
		{"room-config.json", `{"workspace":{"binding":{"provider":"scion"}}}`},
		{"tool-bindings.json", `{"bindings":[{"tool":"scion"}]}`},
		{"notifications/workitems.json", `{"binding":{"account":{"provider":"scion"}}}`},
		{"agents/retired/followups/items/todo.json", `{"source":{"provider":"scion"}}`},
		{"collaboration/executions/task.json", `{"repository":{"provider":"scion"}}`},
	} {
		name := filepath.Join(space.Roots.Data, "rooms", "saved", pair[0])
		serviceTestFile(t, name, pair[1], 0600)
		check("standard", pair[0])
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	migrationScionConnection(t, space.Roots.Data)
	check("standard", "platform-connections.json")
	check("opencsg", "")
	if os.Geteuid() != 0 {
		if err := os.Chmod(space.Roots.Data, 0000); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(space.Roots.Data, 0700)
		if _, err := checkMigrationSpaces(r, migrationCatalog(t, "opencsg")); !os.IsPermission(err) && (err == nil || !strings.Contains(err.Error(), "permission denied")) {
			t.Fatal(err)
		}
	}
}

func TestServiceMigrationDeliveryBoundary(t *testing.T) {
	r := serviceTestRegistration(t)
	legacy := delivery.DefaultComposition()
	r.Composition = &legacy
	archive, sum := serviceTestArchive(t, deliveryReleaseWithComposition(t, legacy, "standard", "old"))
	old, err := publishServiceArchive(r.Root, archive, sum)
	if err != nil {
		t.Fatal(err)
	}
	if err := selectServiceRelease(r.Root, old); err != nil {
		t.Fatal(err)
	}
	if err := writeServiceRegistration(r); err != nil {
		t.Fatal(err)
	}
	standard, _ := delivery.ProductComposition("standard")
	target := deliveryReleaseWithComposition(t, standard, "standard", "new")
	if err := checkServiceUpgradeTarget(r.Root, target, "standard"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ dir, profile string }{
		{target, ""}, {target, "opencsg"}, {deliveryTestRelease(t, []string{"gitlab"}, "standard", "custom"), "standard"},
		{deliveryReleaseWithComposition(t, standard, "opencsg", "custom"), "opencsg"},
	} {
		if err := checkServiceUpgradeTarget(r.Root, tc.dir, tc.profile); err == nil {
			t.Fatal("accepted incorrect or implicit migration", tc)
		}
	}
	r.Composition = &standard
	if err := writeServiceRegistration(r); err != nil {
		t.Fatal(err)
	}
	if err := checkServiceUpgradeTarget(r.Root, target, "standard"); err == nil {
		t.Fatal("accepted inconsistent registration")
	}
}

// Exercise the stopped transaction with small, fully inventoried archives.
// The native acceptance test covers the actual target CLI and service manager.
func TestServiceMigrationBackupRetentionAndRollback(t *testing.T) {
	for _, profile := range []string{"standard", "opencsg"} {
		t.Run(profile, func(t *testing.T) {
			r := serviceTestRegistration(t)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			archive := func(c delivery.Composition, profile, version, explicit string) string {
				t.Helper()
				file, digest := serviceTestArchive(t, deliveryReleaseWithComposition(t, c, profile, version))
				path, err := publishServiceArchiveForProfile(r.Root, file, digest, explicit)
				must(err)
				return path
			}
			old := delivery.DefaultComposition()
			src := archive(old, "standard", "legacy", "")
			must(selectServiceRelease(r.Root, src))
			r.Composition = &old
			must(writeServiceRegistration(r))
			base := filepath.Dir(r.Home)
			pinned := src
			if profile == "opencsg" {
				// A Space may still use a program registered before composition
				// metadata existed, even though the migration source has it.
				file, digest := serviceTestArchive(t, serviceTestRelease(t, "earlier"))
				var err error
				pinned, err = publishServiceArchive(r.Root, file, digest)
				must(err)
				program, err := installedServiceProgram(r.Root, filepath.Base(pinned))
				must(err)
				program.Composition = nil
				must(storeServiceProgram(t.Context(), r.Root, file, program))
			}
			frozen := filepath.Join(r.Home, "model-operations", "update.json")
			serviceTestFile(t, frozen, `{"status":"interrupted","runtime":{"binary_path":"`+filepath.Join(pinned, "bin/dsh")+`"}}`, 0600)
			prior := filepath.Join(base, "prior")
			must(createServiceBackup(r, prior))
			_, err := pruneServiceDeployment(r, prior, 2, 2)
			must(err)
			target, err := delivery.ProductComposition(profile)
			must(err)
			next := archive(target, profile, "migration", profile)
			p, err := installedServiceProgram(r.Root, filepath.Base(next))
			must(err)
			transaction := serviceMigration{Before: r, Source: filepath.Base(src), Target: p}
			before := filepath.Join(base, "before")
			must(createServiceBackup(r, before))
			must(transaction.selectTarget(t.Context(), before))
			after := transaction.after()
			retained, err := pruneServiceDeployment(after, before, 2, 2)
			must(err)
			if !slices.Equal(retained.RetainedBackups, []string{prior}) {
				t.Fatalf("unexpected managed backups after migration: %+v", retained)
			}
			if _, err := verifyServiceRestoreContext(t.Context(), before, after); err == nil {
				t.Fatal("ordinary restore crossed migration boundary")
			}
			serviceTestFile(t, filepath.Join(r.Home, "new-data"), "after migration", 0600)
			backup := filepath.Join(base, "after")
			must(createServiceBackup(after, backup))
			b, err := verifyServiceRestoreContext(t.Context(), backup, after)
			must(err)
			if len(b.Programs) != 2 {
				t.Fatalf("missing pinned execution program: %+v", b.Programs)
			}
			for _, program := range b.Programs {
				if program.Release != filepath.Base(pinned) {
					continue
				}
				forged := program
				forged.SHA256 = strings.Repeat("0", 64)
				if checkBackupProgramDelivery(b, forged) == nil {
					t.Fatal("unverified old program admitted")
				}
				forgedBackup := b
				forgedBackup.Current = program.Release
				if checkBackupProgramDelivery(forgedBackup, program) == nil {
					t.Fatal("old program admitted as current")
				}
			}
			update := archive(target, profile, "updated", "")
			must(selectServiceRelease(r.Root, update))
			if _, err := testApplication().verifyServiceRecovery(t.Context(), before, after, true); err == nil {
				t.Fatal("rollback from unrelated release")
			}
			result, err := pruneServiceDeployment(after, backup, 2, 1)
			must(err)
			if !slices.Contains(result.RetainedReleases, filepath.Base(pinned)) {
				t.Fatal("lost required original release")
			}
			must(restoreServiceBackup(t.Context(), after, backup))
			if name, err := serviceCurrentName(r.Root); err != nil || name != p.Release {
				t.Fatal(name, err)
			}
			if profile == "opencsg" {
				// Simulate interruption between the two atomic replacements.
				must(writeServiceRegistration(r))
				after = r
			}
			if _, err := testApplication().verifyServiceRecovery(t.Context(), filepath.Join(base, "unrelated"), after, true); err == nil {
				t.Fatal("unrelated rollback admitted")
			}
			must(testApplication().restoreServiceRecovery(t.Context(), after, before, true))
			name, err := serviceCurrentName(r.Root)
			must(err)
			var saved serviceRegistration
			must(readSnapshot(filepath.Join(r.Root, "service.json"), &saved, maxPrivateFileBytes))
			if name != transaction.Source || !reflect.DeepEqual(r, saved) {
				t.Fatalf("rollback identity: %s %+v", name, saved)
			}
			if _, err := os.Stat(filepath.Join(r.Home, "new-data")); !os.IsNotExist(err) {
				t.Fatal("rollback did not recover old Home")
			}
			if _, err := os.Stat(frozen); err != nil {
				t.Fatal("lost pending model operation", err)
			}
		})
	}
}
