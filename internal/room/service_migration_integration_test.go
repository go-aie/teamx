//go:build integration && darwin

package room

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/delivery"
)

// Run the real read-only inspector in a separate process with the standard
// catalog. Only the service manager and the application HTTP handler are fakes.
func TestServiceMigrationFailureRecovery(t *testing.T) {
	if args := flag.Args(); len(args) > 0 && args[0] == "service" {
		if !(len(args) == 5 && args[1] == "inspect" || len(args) == 4 && args[1] == "__check-profile") {
			t.Fatal("unexpected child command")
		}
		if err := runService(args[1:], os.Stdout, os.Stderr, migrationCatalog(t, "standard")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cli := "#!/bin/sh\nexec " + serviceShellQuote(exe) + " -test.run '^TestServiceMigrationFailureRecovery$' -- \"$@\"\n"
	product, _ := delivery.ProductComposition("standard")
	archive, digest := serviceTestArchive(t, deliveryReleaseWithProgram(t, product, "standard", "new", cli))
	for _, scenario := range []string{"existing_dependency", "late_dependency", "startup_failure"} {
		t.Run(scenario, func(t *testing.T) {
			r, server := serviceStartupFixture(t, nil)
			address := server.Listener.Addr().String()
			if scenario == "startup_failure" {
				path := filepath.Join(r.Home, "config.toml")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				serviceTestFile(t, path, string(raw)+"\n"+personalProfile, 0600)
			}
			old := delivery.DefaultComposition()
			src, hash := serviceTestArchive(t, deliveryReleaseWithComposition(t, old, "standard", "legacy"))
			release, err := publishServiceArchive(r.Root, src, hash)
			if err != nil {
				t.Fatal(err)
			}
			if err := selectServiceRelease(r.Root, release); err != nil {
				t.Fatal(err)
			}
			r.Composition = &old
			if err := writeServiceRegistration(r); err != nil {
				t.Fatal(err)
			}
			data := filepath.Join(r.Home, "data")
			if err := os.MkdirAll(data, 0700); err != nil {
				t.Fatal(err)
			}
			if scenario == "existing_dependency" {
				migrationScionConnection(t, data)
			}
			running := true
			stopCount := 0
			manager := func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch args[0] {
				case "print":
					if running {
						return []byte("state = running"), nil
					}
					if strings.HasSuffix(args[1], "/com.teamx.server") {
						return nil, errors.New("stopped")
					}
				case "bootout":
					stopCount++
					server.Close()
					running = false
					if scenario == "late_dependency" {
						migrationScionConnection(t, data)
					}
				case "bootstrap":
					current, _ := serviceCurrentName(r.Root)
					if current != filepath.Base(release) {
						serviceTestFile(t, filepath.Join(r.Home, "after-switch"), "protect", 0600)
						return nil, errors.New("startup failure")
					}
					listener, err := net.Listen("tcp", address)
					if err != nil {
						return nil, err
					}
					recovered := httptest.NewUnstartedServer(server.Config.Handler)
					recovered.Listener = listener
					recovered.Start()
					t.Cleanup(recovered.Close)
					running = true
				}
				return nil, nil
			}
			var log bytes.Buffer
			run := func(args ...string) error {
				return runServiceWithManager(append(args, "--server-root", r.Root), io.Discard, &log, manager)
			}
			backup := filepath.Join(filepath.Dir(r.Home), "before")
			err = run("upgrade", "--profile", "standard", "--archive", archive, "--sha256", digest, "--backup-dir", backup)
			if err == nil {
				t.Fatal("unexpected migration success")
			}
			switch scenario {
			case "existing_dependency", "late_dependency":
				if !strings.Contains(err.Error(), "platform-connections.json") {
					t.Fatal(err, log.String())
				}
				if scenario == "existing_dependency" && (stopCount != 0 || !running) {
					t.Fatal("preflight stopped old service")
				}
				if scenario == "late_dependency" && stopCount != 1 {
					t.Fatal("did not repeat preflight")
				}
				if !running {
					if err := run("start"); err != nil {
						t.Fatal(err)
					}
				}
			case "startup_failure":
				if !strings.Contains(err.Error(), "startup failure") || !strings.Contains(log.String(), "--rollback-migration") {
					t.Fatal(err, log.String())
				}
				delta := backup + "-delta"
				if err := run("restore", "--rollback-migration", "--from", backup, "--backup-dir", delta); err != nil {
					t.Fatal(err, log.String())
				}
				if c, err := readStartupConfig(filepath.Join(r.Home, "config.toml"), true, false); err != nil || !c.profile {
					t.Fatal("rollback did not restore profile", err)
				}
				m, err := loadServiceMigration(r)
				if err != nil {
					t.Fatal(err)
				}
				b, err := verifyServiceBackup(delta, m.after())
				if err != nil {
					t.Fatal(err)
				}
				stage := t.TempDir()
				if err := readServiceBackupArchiveTo(t.Context(), delta, b, stage, true); err != nil {
					t.Fatal(err)
				}
				if data, err := os.ReadFile(filepath.Join(stage, "home", "after-switch")); err != nil || string(data) != "protect" {
					t.Fatal("missing delta", err)
				}
				if _, err := os.Stat(filepath.Join(r.Home, "after-switch")); !os.IsNotExist(err) {
					t.Fatal("original data not restored")
				}
			}
			if err := checkMigrationSelection(r, filepath.Base(release)); err != nil {
				t.Fatal(err)
			}
			if _, err := authenticatedServiceStatus(t.Context(), r); err != nil {
				t.Fatal(err)
			}
		})
	}
}
