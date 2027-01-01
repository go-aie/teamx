//go:build darwin || linux

package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/delivery"
)

var errExecutionMaintenanceRequired = errors.New("unmigrated execution identities: use the retained transition version in an isolated original-path environment, perform identity maintenance, and create a new consistent backup; see docs/linux-deployment.zh.md")

func checkExecutionInventory(inventory serviceExecutionInventory) error {
	if len(inventory.Dependencies) != 0 || len(inventory.LegacyDescriptors) != 0 {
		return errExecutionMaintenanceRequired
	}
	if len(inventory.Incompatible) > 0 {
		first := inventory.Incompatible[0]
		if first.ModelID != "" {
			return fmt.Errorf("Space %s 的模型 %s 在 %s 上验证时使用 DSH %s，current/bin/dsh 将使用 DSH %s，无法沿用回执 %q（%s）。请保留原版本，在隔离副本核对目标运行时和模型验证，详见 docs/linux-deployment.zh.md", first.Space, first.ModelID, first.Release, first.ValidatedDSH, inventory.TargetDSH, first.Object, first.Reason)
		}
		return fmt.Errorf("SRT 执行环境不兼容，涉及 %d 条引用，首项 Space %s，版本 %s，文件 %q。请用目标版本 service inspect --execution-compatibility 查看完整清单，在隔离副本重新验证受影响的模型并单独核对旧 Session，保留原数据", len(inventory.Incompatible), first.Space, first.Release, first.Object)
	}
	return nil
}

type serviceModelTarget struct {
	config                  srt.Config
	version, launcherSHA256 string
}

type serviceModelProbe struct {
	id      string
	runtime agent.RuntimeIdentity
	args    []string
}

// Both upgrade entry points invoke the candidate's own bin/teamx. The manual
// inspector can also run from an unpacked bundle outside the installation.
func serviceExecutionDependencies(r serviceRegistration) (serviceExecutionInventory, error) {
	if r.Execution != "srt" {
		return serviceExecutionDependenciesAt(r, r.Home, "", nil)
	}
	exe, err := os.Executable()
	if err != nil {
		return serviceExecutionInventory{}, err
	}
	return inspectServiceRelease(r, filepath.Dir(filepath.Dir(exe)))
}

func inspectServiceRelease(r serviceRegistration, release string) (serviceExecutionInventory, error) {
	config, err := serviceExecutionConfig(r, release)
	if err != nil {
		return serviceExecutionInventory{}, err
	}
	manifest, err := delivery.Read(release)
	if err != nil {
		return serviceExecutionInventory{}, err
	}
	launcher, err := srt.DigestPath(filepath.Join(release, "bin/dsh"))
	if err != nil {
		return serviceExecutionInventory{}, err
	}
	version := manifest.Dependencies["dsh"].ExpectedVersion
	if version == "" {
		return serviceExecutionInventory{}, errors.New("candidate manifest is missing the DSH version")
	}
	target := serviceModelTarget{config: config, version: version, launcherSHA256: launcher}
	return serviceExecutionDependenciesAt(r, r.Home, "", &target)
}

// A new generation uses the Room launcher under the Space's SRT factory.
// Paths that resolve to the same binary today can diverge when current moves.
func (t serviceModelTarget) matchesRoom(current string, space, room *teamRuntime) bool {
	if space == nil || room == nil || !room.ManagedModels || (space.DSH.BinaryPath != current && room.DSH.BinaryPath != current) {
		return true
	}
	selected := func(binary string) string {
		if binary == current {
			return filepath.Join(filepath.Dir(filepath.Dir(t.config.Runtime.Path)), "bin/dsh")
		}
		return binary
	}
	return selected(room.DSH.BinaryPath) == selected(space.DSH.BinaryPath) && slices.Equal(room.DSH.BinaryArgs, space.DSH.BinaryArgs)
}

// The original descriptor must reproduce the probe first. Compare the
// candidate at that original location just as prepareModelUpgrades does.
// No program or script named by a receipt is executed during maintenance.
func (t serviceModelTarget) check(probe serviceModelProbe, previous srt.Config, projected agent.ExecutionIdentity, original string) error {
	if probe.runtime.BinaryPath != filepath.Join(original, "bin/dsh") || previous.Runtime.Path != filepath.Join(original, "runtime/srt") ||
		!slices.Equal(previous.Endpoints, t.config.Endpoints) || !slices.Equal(previous.PrivateRoots, t.config.PrivateRoots) {
		return errors.New("model receipt differs from the managed release or deployment authority")
	}
	actual := agent.RuntimeIdentity{BinaryPath: probe.runtime.BinaryPath, BinarySHA256: t.launcherSHA256,
		BinaryArgs: append([]string(nil), probe.args...), Version: t.version}
	return srt.CheckModelUpgrade(t.config, previous, projected, actual, probe.runtime)
}

func checkServiceExecutionReferences(r serviceRegistration) error {
	inventory, err := serviceExecutionDependencies(r)
	if err != nil {
		return err
	}
	return checkExecutionInventory(inventory)
}

// Maintenance may run as root. Live identities belong to the registered
// service account. A verified backup is staged by the maintenance process,
// and its original absolute data path must never consult the running Home.
func (app Application) checkServiceDeployment(r serviceRegistration, home string) error {
	return app.checkServiceSnapshot(r, home, "")
}

func (app Application) checkServiceSnapshot(r serviceRegistration, home, release string) error {
	c, err := app.readDeployment(filepath.Join(home, "config.toml"), true, false)
	if err != nil {
		return err
	}
	if c.profile {
		if home == r.Home && r.Execution == "srt" {
			release, err = serviceCurrentName(r.Root)
			if err != nil {
				return err
			}
		}
		layout := serverLayout{Root: r.Root, Home: r.Home, Release: filepath.Join(r.Root, "releases", release)}
		if err := c.bindServiceExecution(r.Execution, r.Home, layout.Release); err != nil {
			return err
		}
		if r.Execution == "srt" {
			if err := checkServiceDescriptor(executionManifest(home, release), layout, r.SRTEndpoints); err != nil {
				return err
			}
		}
	}
	if home == r.Home {
		return checkDeploymentRootForUID(c, uint32(r.UID))
	}
	if c.Deployment.Mode == "multi-user" && !pathWithin(home, *c.Server.DataDir) {
		rel, err := filepath.Rel(r.Home, *c.Server.DataDir)
		if err != nil || !filepath.IsLocal(rel) {
			return errors.New("backup deployment data outside original Home")
		}
		*c.Server.DataDir = filepath.Join(home, rel)
	}
	return checkDeploymentRoot(c)
}

// Check executable identities before stopping a working service or replacing
// its Home. Backup format versions alone do not establish runtime compatibility.
// Archive integrity and extraction protections remain owned by the backup reader.
func (app Application) verifyServiceRecovery(ctx context.Context, source string, r serviceRegistration, rollback bool) (serviceBackup, error) {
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
	if err := app.checkServiceSnapshot(r, stagedHome, b.Current); err != nil {
		return b, err
	}
	inventory, err := serviceExecutionDependenciesAt(r, stagedHome, b.Current, nil)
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

// An older binary may understand execution inventory but not application
// profiles. Ask the target itself before publishing a Home or stopping service.
func checkTargetProfile(ctx context.Context, release, path, execution string, profile bool) error {
	action := "__check-profile"
	if !profile {
		action = "__check-deployment"
	}
	cmd := exec.CommandContext(ctx, filepath.Join(release, "bin/teamx"), "service", action, path, execution)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("target profile preflight failed: %w: %s", err, out)
	}
	if string(out) != "compatible\n" {
		return errors.New("target did not confirm application profile compatibility")
	}
	return nil
}
