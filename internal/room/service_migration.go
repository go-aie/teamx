//go:build darwin || linux

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/delivery"
)

// The installation, never a supplied backup, records the only permitted
// rollback and the immutable historical programs that may accompany new data.
type serviceMigration struct {
	Before         serviceRegistration `json:"before"`
	Source         string              `json:"source"`
	Target         serviceProgram      `json:"target"`
	Backup         string              `json:"backup"`
	MetadataSHA256 string              `json:"metadata_sha256"`
	Programs       []serviceProgram    `json:"programs"`
}

func (m serviceMigration) after() serviceRegistration {
	r := m.Before
	r.Profile, r.Composition = m.Target.Profile, m.Target.Composition
	return r
}

func migrationPath(root string) string { return filepath.Join(root, "profile-migration.json") }

func loadServiceMigration(r serviceRegistration) (serviceMigration, error) {
	var m serviceMigration
	if err := readIdentitySnapshot(migrationPath(r.Root), &m); err != nil {
		return m, err
	}
	if m.Before.Root != r.Root || m.Before.InstallationID != r.InstallationID || m.Before.Home != r.Home ||
		!historicalStandard(delivery.Manifest{Profile: recordedServiceProfile(m.Before.Profile), Composition: m.Before.Composition}) ||
		!delivery.HistoricalMigrationTarget(m.Target.Profile) || !m.Target.valid() || m.Target.Composition == nil || !delivery.IsProductDefault(m.Target.Profile, *m.Target.Composition) ||
		!serviceProgramRelease.MatchString(m.Source) || !serviceProgramDigest.MatchString(m.MetadataSHA256) {
		return m, errors.New("invalid profile migration record")
	}
	return m, nil
}

func serviceCurrentName(root string) (string, error) {
	path, err := filepath.EvalSymlinks(filepath.Join(root, "current"))
	if err != nil {
		return "", err
	}
	if filepath.Dir(path) != filepath.Join(root, "releases") {
		return "", errors.New("invalid current release")
	}
	return filepath.Base(path), nil
}

func checkMigrationSelection(r serviceRegistration, name string) error {
	// The original registration was authenticated by loadServiceRegistration.
	// Compare every persisted field, including the account and SRT endpoints.
	var actual serviceRegistration
	if err := readSnapshot(filepath.Join(r.Root, "service.json"), &actual, 32<<10); err != nil {
		return err
	}
	current, err := serviceCurrentName(r.Root)
	if err != nil {
		return err
	}
	if current != name || !reflect.DeepEqual(actual, r) {
		return errors.New("installation registration or selected release changed during migration")
	}
	manifest, err := serviceCurrentManifest(r.Root)
	if err != nil {
		return err
	}
	return checkManagedComposition(r.Root, manifest)
}

type serviceCompatibilityReport struct {
	Registration serviceRegistration       `json:"registration"`
	Inventory    serviceExecutionInventory `json:"execution_compatibility"`
	Platforms    []string                  `json:"checked_platforms,omitempty"`
}

func (m serviceMigration) preflight(ctx context.Context) error {
	r := m.Before
	if err := checkMigrationSelection(r, m.Source); err != nil {
		return err
	}
	next := filepath.Join(r.Root, "releases", m.Target.Release)
	if err := checkServiceUpgradeTarget(r.Root, next, m.Target.Profile); err != nil {
		return err
	}
	for _, name := range []string{m.Source, m.Target.Release} {
		id, err := verifyServiceRelease(filepath.Join(r.Root, "releases", name))
		if err != nil {
			return err
		}
		if !strings.HasPrefix(name, id+"-") {
			return fmt.Errorf("release identity mismatch: %s", name)
		}
	}
	p, err := installedServiceProgram(r.Root, m.Target.Release)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(p, m.Target) {
		return errors.New("migration target registration changed")
	}

	cmd := exec.CommandContext(ctx, filepath.Join(next, "bin/teamx"), "service", "inspect", "--server-root", r.Root, "--execution-compatibility")
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("目标版本迁移预检失败，请核对 Space、执行引用和读取权限: %w: %s", err, diagnostics.String())
	}
	var report serviceCompatibilityReport
	if err := json.Unmarshal(out, &report); err != nil {
		return err
	}
	if !reflect.DeepEqual(r, report.Registration) || !slices.Equal(report.Platforms, m.Target.Composition.Platforms) {
		return errors.New("目标程序未确认安装登记和目标平台组合")
	}
	if report.Inventory.Incompatible == nil || report.Inventory.Dependencies == nil || report.Inventory.Descriptors == nil {
		return errors.New("目标程序未提供完整执行兼容性检查结果")
	}
	return checkExecutionInventory(report.Inventory)
}

func migrationBackupDigest(dir string) (string, error) {
	f, err := os.Open(filepath.Join(dir, "backup.json"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	return serviceHash(f)
}

// Record the recovery source durably before changing either side of the
// selection. A crash between renames leaves a detectable, recoverable pair.
func (m *serviceMigration) selectTarget(ctx context.Context, backup string) error {
	r := m.Before
	b, err := readServiceBackupMetadata(ctx, backup, r)
	if err != nil {
		return err
	}
	if b.Current != m.Source || !reflect.DeepEqual(r, b.Registration) {
		return errors.New("migration backup does not match installed source")
	}
	if err := verifyServiceBackupProgramContent(ctx, backup, b, map[string][]os.FileInfo{}); err != nil {
		return err
	}
	m.MetadataSHA256, err = migrationBackupDigest(backup)
	if err != nil {
		return err
	}
	m.Backup, m.Programs = backup, b.Programs
	if err := writeServiceJSON(migrationPath(r.Root), m); err != nil {
		return err
	}
	if err := syncDirectory(r.Root); err != nil {
		return err
	}
	next := filepath.Join(r.Root, "releases", m.Target.Release)
	if err := checkServiceUpgradeTarget(r.Root, next, m.Target.Profile); err != nil {
		return err
	}
	if err := checkMigrationSelection(r, m.Source); err != nil {
		return err
	}
	if err := writeServiceReleaseSelection(r.Root, next); err != nil {
		return err
	}
	if err := syncDirectory(r.Root); err != nil {
		return err
	}
	if err := writeServiceRegistration(m.after()); err != nil {
		return err
	}
	return syncDirectory(r.Root)
}

func (m serviceMigration) rollbackRegistration(r serviceRegistration, source string) (serviceRegistration, error) {
	current, err := serviceCurrentName(r.Root)
	if err != nil {
		return r, err
	}
	if source != m.Backup || current != m.Target.Release || (!reflect.DeepEqual(r, m.after()) && !reflect.DeepEqual(r, m.Before)) {
		return r, errors.New("rollback requires the original migration backup and its selected target")
	}
	digest, err := migrationBackupDigest(source)
	if err != nil {
		return r, err
	}
	if digest != m.MetadataSHA256 {
		return r, errors.New("migration backup metadata changed")
	}
	p, err := installedServiceProgram(r.Root, current)
	if err != nil {
		return r, err
	}
	if !reflect.DeepEqual(p, m.Target) {
		return r, errors.New("migration target changed")
	}
	return m.Before, nil
}

// Only non-current references pinned in the pre-migration backup may cross
// the product boundary. Restore separately authenticates each archive against
// the recorded SHA-256 and compares its physical manifest and inventory.
func checkBackupProgramDelivery(b serviceBackup, p serviceProgram) error {
	expected := delivery.Manifest{Profile: recordedServiceProfile(b.Registration.Profile), Composition: b.Registration.Composition}
	// A pinned dependency can predate composition records. Interpret it like
	// installedServiceProgram, but compare the original record verbatim below.
	composition, err := recordedServiceComposition(p.Composition)
	if err != nil {
		return err
	}
	actual := delivery.Manifest{Profile: recordedServiceProfile(p.Profile), Composition: &composition}
	err = requireSameServiceDelivery(expected, actual)
	if err == nil || b.Current == p.Release || !historicalStandard(actual) {
		return err
	}
	m, loadErr := loadServiceMigration(b.Registration)
	if loadErr != nil || !reflect.DeepEqual(m.after(), b.Registration) {
		return err
	}
	for _, old := range m.Programs {
		if reflect.DeepEqual(old, p) {
			return nil
		}
	}
	return err
}
