package room

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSavedCoupledSettingsRequireSelectedDefinition(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gitlab-notifications.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	m := &roomManager{platformCatalog: emptyPlatformCatalog()}
	if err := m.checkSavedNotificationSettings(dir); !errors.Is(err, ErrVersion) {
		t.Fatal("missing native settings codec was ignored", err)
	}
	m.platformCatalog = defaultPlatformCatalog()
	if err := m.checkSavedNotificationSettings(dir); err != nil {
		t.Fatal("selected settings must proceed to strict original loader", err)
	}
}

func TestUnboundGitBackendCannotInterpretPlatformBinding(t *testing.T) {
	w := testGitLabWorkspace()
	if _, err := workspaceRepositoryAdapter(nil, w); err == nil {
		t.Fatal("common unbound backend interpreted a native binding")
	}
}
