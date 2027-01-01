//go:build integration && darwin

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Opt-in real launchd acceptance uses a unique test label, isolated account
// HOME and data. It never registers the user's production com.teamx.server.
func TestServiceNativeLaunchAgentArchive(t *testing.T) {
	archive := os.Getenv("TEAMX_TEST_SERVICE_ARCHIVE")
	if archive == "" {
		t.Skip("set TEAMX_TEST_SERVICE_ARCHIVE to a native standard archive")
	}
	output := os.Getenv("TEAMX_TEST_SERVICE_OUTPUT")
	if output == "" {
		t.Fatal("set TEAMX_TEST_SERVICE_OUTPUT to a new private evidence directory")
	}
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	output, _ = filepath.EvalSymlinks(output)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := serviceHash(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	r := serviceRegistration{Version: 1, Root: filepath.Join(output, "server"), Home: filepath.Join(output, "home"), UserHome: filepath.Join(output, "account"), UID: os.Getuid(), GID: os.Getgid(), Platform: "darwin", User: "teamx-native-test", LogRoot: filepath.Join(output, "logs")}
	r.Unit = filepath.Join(r.UserHome, "Library/LaunchAgents/com.teamx.server.plist")
	for _, dir := range []string{r.Root, r.Home, r.LogRoot, filepath.Dir(r.Unit)} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	release, err := publishServiceArchive(r.Root, archive, digest)
	if err != nil {
		t.Fatal(err)
	}
	composition, err := serviceReleaseComposition(release)
	if err != nil {
		t.Fatal(err)
	}
	r.Composition = &composition
	if err := selectServiceRelease(r.Root, release); err != nil {
		t.Fatal(err)
	}
	if err := registerServerInstallation(serverLayout{Root: r.Root, Release: release, Home: r.Home}); err != nil {
		t.Fatal(err)
	}
	var installation serverInstallation
	if err := readSnapshot(filepath.Join(r.Root, "installation.json"), &installation, 16<<10); err != nil {
		t.Fatal(err)
	}
	r.InstallationID = installation.InstanceID
	if err := writeServiceJSON(filepath.Join(r.Root, "service.json"), r); err != nil {
		t.Fatal(err)
	}
	if err := initializeServiceHome(ctx, r, release, nil, nil); err != nil {
		t.Fatal(err)
	}
	config, err := readStartupConfig(filepath.Join(r.Home, "config.toml"), true, false)
	if err != nil {
		t.Fatal(err)
	}
	// Choose a currently free test port. It is fixed in config before launch.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	// Preserve the source version's schema when testing older supervisors.
	raw, err := os.ReadFile(config.path)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := toml.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	document["server"].(map[string]any)["listen"] = address
	data, err := toml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	initialToken, err := os.ReadFile(filepath.Join(r.Home, "auth/admin-token"))
	if err != nil {
		t.Fatal(err)
	}
	unit, err := serviceTemplate(r)
	if err != nil {
		t.Fatal(err)
	}
	label := fmt.Sprintf("com.teamx.server.test.%d.%d", os.Getpid(), time.Now().UnixNano())
	if err := os.WriteFile(r.Unit, unit, 0644); err != nil {
		t.Fatal(err)
	}
	testUnit := filepath.Join(filepath.Dir(r.Unit), label+".plist")
	isolatedUnit := []byte(strings.ReplaceAll(string(unit), "<string>com.teamx.server</string>", "<string>"+label+"</string>"))
	if err := os.WriteFile(testUnit, isolatedUnit, 0644); err != nil {
		t.Fatal(err)
	}
	runner := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		for i, arg := range args {
			if arg == r.Unit {
				args[i] = testUnit
			}
			if strings.HasSuffix(arg, "/com.teamx.server") {
				args[i] = strings.TrimSuffix(arg, "com.teamx.server") + label
			}
		}
		return runServiceCommand(ctx, name, args...)
	}
	manager := func(action string) error { return serviceManager(ctx, runner, r, action) }
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
		defer cancel()
		_ = serviceManager(cleanupCtx, runner, r, "stop")
	})
	checks := []string{}
	relatedArchives := map[string]string{}
	if profile := os.Getenv("TEAMX_TEST_SERVICE_MIGRATION_PROFILE"); profile != "" {
		// Keep the old registration schema. Reinstalling with today's CLI
		// would add fields the historical supervisor does not understand.
		if profile == "opencsg" {
			migrationScionConnection(t, filepath.Join(r.Home, "data"))
		}
		if err := manager("start"); err != nil {
			t.Fatal(err)
		}
		if status, err := waitServiceStatus(ctx, r); err != nil || status["status"] != "setup_required" {
			t.Fatal(status, err)
		}
		next := os.Getenv("TEAMX_TEST_SERVICE_NEXT_ARCHIVE")
		backup := filepath.Join(output, "migration-backup")
		run := func(args ...string) {
			t.Helper()
			if err := runServiceWithManager(append(args, "--server-root", r.Root), io.Discard, os.Stderr, runner); err != nil {
				t.Fatal(err)
			}
			token, err := os.ReadFile(filepath.Join(r.Home, "auth/admin-token"))
			if err != nil || string(token) != string(initialToken) {
				t.Fatal("operator token changed", err)
			}
		}
		run("upgrade", "--archive", next, "--profile", profile, "--backup-dir", backup)
		m, err := loadServiceMigration(r)
		if err != nil || m.Target.Profile != profile || m.Source != filepath.Base(release) {
			t.Fatal("migration record", err)
		}
		run("restart")
		if err := checkMigrationSelection(m.after(), m.Target.Release); err != nil {
			t.Fatal(err)
		}
		run("restore", "--rollback-migration", "--from", backup, "--backup-dir", filepath.Join(output, "delta"))
		run("restart")
		if err := checkMigrationSelection(r, m.Source); err != nil {
			t.Fatal(err)
		}
		if profile == "opencsg" {
			if err := checkMigrationPlatforms(filepath.Join(r.Home, "data"), migrationCatalog(t, "standard")); err == nil || !strings.Contains(err.Error(), "platform-connections.json") {
				t.Fatal("lost Scion connection", err)
			}
		}
		run("stop")
		if err := writeServiceJSON(filepath.Join(output, "report.json"), map[string]any{"status": "passed", "source_sha256": digest, "target_sha256": m.Target.SHA256, "profile": profile, "scope": "isolated launchd migration, restart, rollback and restart; no real models or platforms"}); err != nil {
			t.Fatal(err)
		}
		return
	}
	// Run the supported CLI installation entry against the isolated registered
	// scaffold. Only the OS job label/path is translated by the runner.
	if err := runServiceWithManager([]string{"install", "--server-root", r.Root, "--home", r.Home,
		"--archive", archive, "--sha256", digest}, io.Discard, io.Discard, runner); err != nil {
		t.Fatal(err)
	}
	status, err := waitServiceStatus(ctx, r)
	if err != nil || status["status"] != "setup_required" {
		t.Fatal(status, err)
	}
	checks = append(checks, "service install CLI admits exact archive on isolated registration; real launchd starts without model keys; authenticated setup_required")
	var installedGuidance map[string]any
	if composition.ResourceVariant == "selected/v1" {
		helper, err := filepath.Abs("../../build/installed_resources.py")
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "python3", helper, "--release", release, "--output", output)
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("installed resources: %v: %s", err, data)
		}
		if err := readSnapshot(filepath.Join(output, "installed-resources.json"), &installedGuidance, 1<<20); err != nil {
			t.Fatal(err)
		}
		checks = append(checks, "same installed binary HTTP bytes match SDK inputs; omitted resources return 404; offline ACP reads Skills")
	}
	if other := os.Getenv("TEAMX_TEST_SERVICE_OTHER_ARCHIVE"); other != "" {
		f, err := os.Open(other)
		if err != nil {
			t.Fatal(err)
		}
		sum, err := serviceHash(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		relatedArchives["cross_composition_sha256"] = sum
		before, err := serviceInventory(r.Home)
		if err != nil {
			t.Fatal(err)
		}
		current, err := os.Readlink(filepath.Join(r.Root, "current"))
		if err != nil {
			t.Fatal(err)
		}
		rejectedBackup := filepath.Join(output, "rejected-backup")
		if err := runServiceWithManager([]string{"upgrade", "--server-root", r.Root,
			"--archive", other, "--sha256", sum, "--backup-dir", rejectedBackup}, io.Discard, io.Discard, runner); err == nil || !strings.Contains(err.Error(), "cross-composition") {
			t.Fatalf("cross-composition archive: %v", err)
		}
		if _, err := os.Stat(rejectedBackup); !os.IsNotExist(err) {
			t.Fatal("rejected upgrade created a backup", err)
		}
		after, err := serviceInventory(r.Home)
		if err != nil {
			t.Fatal(err)
		}
		prior, _ := json.Marshal(before)
		next, _ := json.Marshal(after)
		link, _ := os.Readlink(filepath.Join(r.Root, "current"))
		if string(prior) != string(next) || current != link {
			t.Fatal("rejected archive changed live state")
		}
		if _, err := authenticatedServiceStatus(ctx, r); err != nil {
			t.Fatal(err)
		}
		checks = append(checks, "real cross-composition archive rejected before stop/backup; live data and current unchanged")
	}
	if err := manager("stop"); err != nil {
		t.Fatal(err)
	}
	unlock, err := acquireStoppedService(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("TEAMX_TEST_SERVICE_SMOKE_ONLY") != "1" {
		backup := filepath.Join(output, "backup")
		if err := createServiceBackup(r, backup); err != nil {
			unlock()
			t.Fatal(err)
		}
		unlock()
		time.Sleep(1500 * time.Millisecond)
		if _, err := authenticatedServiceStatus(ctx, r); err == nil {
			t.Fatal("explicit stop was undone")
		}
		checks = append(checks, "bootout settles home/data and remains stopped; consistent archive backup verified")
		if next := os.Getenv("TEAMX_TEST_SERVICE_NEXT_ARCHIVE"); next != "" {
			f, err := os.Open(next)
			if err != nil {
				t.Fatal(err)
			}
			sum, err := serviceHash(f)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			relatedArchives["same_composition_next_sha256"] = sum
			if err := manager("start"); err != nil {
				t.Fatal(err)
			}
			if _, err := waitServiceStatus(ctx, r); err != nil {
				t.Fatal(err)
			}
			if err := runServiceWithManager([]string{"upgrade", "--server-root", r.Root, "--archive", next,
				"--sha256", sum, "--backup-dir", filepath.Join(output, "upgrade-backup")}, io.Discard, io.Discard, runner); err != nil {
				t.Fatal(err)
			}
			updated, err := filepath.EvalSymlinks(filepath.Join(r.Root, "current"))
			if err != nil || updated == release {
				t.Fatal("upgrade requires a different real version", err)
			}
			physical, err := filepath.EvalSymlinks(filepath.Join(r.Root, "current/bin/teamx"))
			if err != nil || physical != filepath.Join(updated, "bin/teamx") {
				t.Fatal(physical, err)
			}
			if err := manager("stop"); err != nil {
				t.Fatal(err)
			}
			checks = append(checks, "real same-composition version upgrade starts new installed binary and retains backup")
		}
		serviceTestFile(t, filepath.Join(r.Home, "model-operations/interrupted.json"), `{"committed":true,"status":"interrupted"}`, 0600)
		unlock, err = acquireStoppedService(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		if err := restoreServiceBackup(ctx, r, backup); err != nil {
			unlock()
			t.Fatal(err)
		}
		unlock()
		if err := manager("start"); err != nil {
			t.Fatal(err)
		}
		status, err = waitServiceStatus(ctx, r)
		if err != nil || status["status"] != "setup_required" {
			t.Fatal(status, err)
		}
		token, _ := os.ReadFile(filepath.Join(r.Home, "auth/admin-token"))
		if string(token) != string(initialToken) {
			t.Fatal("restore changed operator token")
		}
		checks = append(checks, "same-path backup restore restarts original archive and preserves authentication")
		if err := manager("stop"); err != nil {
			t.Fatal(err)
		}
		unlock, err = acquireStoppedService(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		unlock()
	} else {
		unlock()
		checks = append(checks, "installation smoke stops launchd and settles home/data")
	}
	if _, err := verifyServiceRelease(release); err != nil {
		t.Fatal(err)
	}
	physical, err := filepath.EvalSymlinks(filepath.Join(r.Root, "current/bin/teamx"))
	if err != nil || physical != filepath.Join(release, "bin/teamx") {
		t.Fatal(physical, err)
	}
	report := map[string]any{"status": "passed", "archive_sha256": digest, "related_archives": relatedArchives, "installed_guidance": installedGuidance, "composition": composition, "profile": "standard", "target": runtime.GOOS + "-" + runtime.GOARCH, "installed_binary": physical, "label": label, "checks": checks, "real_platforms": false, "host_reboot": false, "scope": "isolated native macOS launchd setup/stop/backup/restore; no real model or platform"}
	b, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(filepath.Join(output, "report.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
}
