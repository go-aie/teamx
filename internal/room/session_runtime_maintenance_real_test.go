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
	m, err := prepareServiceExecutionMaintenance(t.Context(), r, os.Getenv("TEAMX_INSTALLED_EXECUTION_BASELINE_BACKUP"))
	if err != nil {
		t.Fatal(err)
	}
	if output := os.Getenv("TEAMX_INSTALLED_EXECUTION_PREFLIGHT_REPORT"); output != "" {
		if !filepath.IsAbs(output) || pathWithin(r.Home, output) || pathWithin(r.Root, output) {
			t.Fatal("report must be outside the installed program and Home")
		}
		if err := writeServiceJSON(output, map[string]any{"status": "passed", "installation_id": r.InstallationID,
			"inventory": m.inventory, "prepared_descriptors": len(m.configs), "prepared_baselines": len(m.baselines),
			"committed": false, "model_calls": 0, "session_starts": 0}); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("read-only maintenance preparation: %d descriptors, %d exact baselines, %d legacy dependencies", len(m.configs), len(m.baselines), len(m.inventory.Dependencies))
}
