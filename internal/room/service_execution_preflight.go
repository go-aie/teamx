//go:build darwin || linux

package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

var errExecutionMaintenanceRequired = errors.New("unmigrated execution identities: use the retained transition version in an isolated original-path environment, perform identity maintenance, and create a new consistent backup; see docs/linux-deployment.zh.md")

func checkExecutionInventory(inventory serviceExecutionInventory) error {
	if len(inventory.Dependencies) != 0 || len(inventory.LegacyDescriptors) != 0 {
		return errExecutionMaintenanceRequired
	}
	return nil
}

func checkServiceExecutionReferences(r serviceRegistration) error {
	inventory, err := serviceExecutionDependencies(r)
	if err != nil {
		return err
	}
	return checkExecutionInventory(inventory)
}

// Check executable identities before stopping a working service or replacing
// its Home. Backup format versions alone do not establish runtime compatibility.
// Archive integrity and extraction protections remain owned by the backup reader.
func verifyServiceRestoreContext(ctx context.Context, source string, r serviceRegistration) (serviceBackup, error) {
	if r.Execution != "srt" {
		return verifyServiceBackupContext(ctx, source, r)
	}
	b, err := readServiceBackupMetadata(ctx, source, r)
	if err != nil {
		return b, err
	}
	stagedHome := filepath.Join(source, "home")
	if b.Version >= 2 {
		stage, err := os.MkdirTemp(filepath.Dir(r.Home), ".teamx-restore-preflight-*")
		if err != nil {
			return b, err
		}
		defer os.RemoveAll(stage)
		stage, err = filepath.EvalSymlinks(stage)
		if err != nil {
			return b, err
		}
		if err := readServiceBackupArchiveTo(ctx, source, b, stage, true); err != nil {
			return b, err
		}
		stagedHome = filepath.Join(stage, "home")
	} else if _, err := verifyServiceBackupContext(ctx, source, r); err != nil {
		return b, err
	}
	inventory, err := serviceExecutionDependenciesAt(r, stagedHome, b.Current)
	if err != nil {
		return b, err
	}
	return b, checkExecutionInventory(inventory)
}
