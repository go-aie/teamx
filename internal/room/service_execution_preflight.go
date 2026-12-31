//go:build darwin || linux

package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

var errExecutionMaintenanceRequired = errors.New("unmigrated execution identities: use the retained transition version in an isolated original-path environment, perform identity maintenance, and create a new consistent backup; see docs/linux-deployment.zh.md")

func checkExecutionInventory(inventory serviceExecutionInventory) error {
	if len(inventory.Dependencies) != 0 || len(inventory.LegacyDescriptors) != 0 {
		return errExecutionMaintenanceRequired
	}
	if len(inventory.Incompatible) > 0 {
		first := inventory.Incompatible[0]
		return fmt.Errorf("SRT 执行环境不兼容，涉及 %d 条引用，首项 Space %s，版本 %s，文件 %q。请用目标版本 service inspect --execution-compatibility 查看完整清单，在隔离副本重新验证受影响的模型并单独核对旧 Session，保留原数据", len(inventory.Incompatible), first.Space, first.Release, first.Object)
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
	return verifyServiceRecovery(ctx, source, r, false)
}

func verifyServiceRecovery(ctx context.Context, source string, r serviceRegistration, rollback bool) (serviceBackup, error) {
	if rollback {
		m, err := loadServiceMigration(r)
		if err != nil {
			return serviceBackup{}, err
		}
		r, err = m.rollbackRegistration(r, source)
		if err != nil {
			return serviceBackup{}, err
		}
	}
	b, err := readServiceBackupMetadata(ctx, source, r)
	if err != nil {
		return b, err
	}
	if rollback {
		if err := verifyServiceBackupProgramContent(ctx, source, b, map[string][]os.FileInfo{}); err != nil {
			return b, err
		}
	} else if err := checkServiceRestoreComposition(r, b); err != nil {
		return b, err
	}
	if r.Execution != "srt" {
		return verifyServiceBackupContext(ctx, source, r)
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

func checkServiceRestoreComposition(r serviceRegistration, b serviceBackup) error {
	current, err := serviceCurrentComposition(r.Root)
	if errors.Is(err, os.ErrNotExist) {
		if _, statErr := os.Stat(filepath.Join(r.Root, "current")); errors.Is(statErr, os.ErrNotExist) {
			current, err = recordedServiceComposition(r.Composition)
		}
	}
	if err != nil {
		return err
	}
	if r.Composition != nil {
		if err := requireSameServiceComposition(current, *r.Composition); err != nil {
			return err
		}
	}
	target, err := recordedServiceComposition(b.Registration.Composition)
	if err != nil {
		return err
	}
	if err := requireSameServiceComposition(current, target); err != nil {
		return err
	}
	// Version 3 programs were checked against the backup registration
	// (including any pinned historical references) by the metadata reader.
	return nil
}

func selectServiceRestoreRelease(r serviceRegistration, release string) error {
	// The caller has revalidated the backup and staged programs before replacing
	// Home. Preserve independent recovery when the old current target is absent.
	current, err := serviceCurrentComposition(r.Root)
	if errors.Is(err, os.ErrNotExist) {
		if _, statErr := os.Stat(filepath.Join(r.Root, "current")); errors.Is(statErr, os.ErrNotExist) {
			current, err = recordedServiceComposition(r.Composition)
		}
	}
	if err != nil {
		return err
	}
	target, err := serviceReleaseComposition(release)
	if err != nil {
		return err
	}
	if err := requireSameServiceComposition(current, target); err != nil {
		return err
	}
	return writeServiceReleaseSelection(r.Root, release)
}

// The installed CLI can be older than the package. Ask the verified target
// binary to compare its embedded supervisor while the caller owns maintenance.
func checkUpgradeExecution(ctx context.Context, r serviceRegistration, next string) error {
	if r.Execution != "srt" {
		return nil
	}
	cmd := exec.CommandContext(ctx, filepath.Join(next, "bin/teamx"), "service", "__check-execution", r.Root)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("目标版本执行兼容性预检失败: %w: %s", err, out)
	}
	if string(out) != "compatible\n" {
		return errors.New("目标版本未确认执行兼容性")
	}
	return nil
}
