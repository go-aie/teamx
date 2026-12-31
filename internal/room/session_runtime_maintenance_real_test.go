//go:build e2e && linux

package room

import (
	"os"
	"path/filepath"
	"testing"
)

// Verifies an installed instance's complete maintenance preparation without
// stopping the service, committing descriptors or opening business sessions.
func TestInstalledExecutionMaintenancePreflight(t *testing.T) {
	root := os.Getenv("TEAMX_INSTALLED_EXECUTION_SERVER_ROOT")
	if root == "" {
		t.Skip("explicit installed maintenance inspection required")
	}
	r, err := loadServiceRegistration(root)
	if err != nil {
		t.Fatal(err)
	}
	release, err := filepath.EvalSymlinks(filepath.Join(root, "current"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := inspectServiceRelease(r, release)
	if err == nil {
		err = checkExecutionInventory(inventory)
	}
	if err != nil {
		t.Fatal(err)
	}
	if output := os.Getenv("TEAMX_INSTALLED_EXECUTION_PREFLIGHT_REPORT"); output != "" {
		if !filepath.IsAbs(output) || pathWithin(r.Home, output) || pathWithin(r.Root, output) {
			t.Fatal("report must be outside installation and Home")
		}
		if err := writeServiceJSON(output, map[string]any{"status": "passed", "inventory": inventory, "committed": false, "model_calls": 0, "session_starts": 0}); err != nil {
			t.Fatal(err)
		}
	}
}
