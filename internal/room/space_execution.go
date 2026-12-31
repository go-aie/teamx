package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
)

// Existing Space launchers are pinned to physical releases. An upgrade of the
// host must retain their deployment-owned execution descriptor as well. New
// Spaces use the current descriptor. No request or Space setting can supply a
// manifest or expand the deployment's endpoint/private-root authority.
func retainedSpaceExecutionConfig(deployment, space startupConfig) (*srt.Config, error) {
	if deployment.Deployment.Execution.Kind != "srt" || space.Runtime == nil {
		return nil, nil
	}
	current, err := srt.ReadConfig(deployment.Deployment.Execution.Manifest)
	if err != nil {
		return nil, err
	}
	release := filepath.Dir(filepath.Dir(current.Runtime.Path))
	// Standalone/source SRT compositions keep their explicitly supplied factory;
	// only managed installs have archived release descriptors to select from.
	if filepath.Base(filepath.Dir(release)) != "releases" || current.Runtime.Path != filepath.Join(release, "runtime/srt") {
		return nil, nil
	}
	binary, err := filepath.EvalSymlinks(space.Runtime.DSH.BinaryPath)
	if err != nil {
		return nil, err
	}
	return retainedExecutionConfig(deployment, current, binary)
}

func retainedExecutionConfig(deployment startupConfig, current srt.Config, binary string) (*srt.Config, error) {
	release := filepath.Dir(filepath.Dir(current.Runtime.Path))
	if pathWithin(release, binary) {
		return nil, nil
	}
	previous := filepath.Dir(filepath.Dir(binary))
	if filepath.Dir(previous) != filepath.Dir(release) || binary != filepath.Join(previous, "bin", "dsh") {
		return nil, errors.New("Space DSH is outside installed execution releases")
	}
	path := filepath.Join(filepath.Dir(deployment.Deployment.Execution.Manifest), filepath.Base(previous)+".json")
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return nil, errors.New("retained execution descriptor must be a private regular file")
	}
	retained, err := srt.ReadConfig(path)
	if err != nil {
		return nil, err
	}
	if retained.Node.Path != filepath.Join(previous, "runtime/node/bin/node") || retained.Runtime.Path != filepath.Join(previous, "runtime/srt") ||
		!slices.Equal(retained.Endpoints, current.Endpoints) || !slices.Equal(retained.PrivateRoots, current.PrivateRoots) {
		return nil, errors.New("retained execution descriptor differs from deployment authority")
	}
	// The deployment factory verifies and retains this configuration before
	// Space activation; an unavailable old runtime never falls back.
	protectSRTDeploymentRoots(&retained, deployment)
	return &retained, nil
}

func protectSRTDeploymentRoots(config *srt.Config, deployment startupConfig) {
	config.PrivateRoots = append(config.PrivateRoots, filepath.Dir(deployment.path))
	if deployment.Server.DataDir != nil {
		config.PrivateRoots = append(config.PrivateRoots, *deployment.Server.DataDir)
	}
}

// Only startup can supply proof for a previous physical launcher. Keep failed
// comparisons strict and local to the affected model. Never execute a path
// supplied by a receipt or read deployment files under a catalog lock.
func (r *SpaceRuntime) prepareModelUpgrades(models *modelExecution) {
	factory, ok := r.startup.execution.(*srt.Factory)
	if !ok {
		return
	}
	deployment := r.config.access.authority().config
	current, err := srt.ReadConfig(deployment.Deployment.Execution.Manifest)
	if err != nil {
		return
	}
	models.prepareGenerationRuntime(r.ctx, deployment, current, factory, r.config.cliPath, r.startup.Runtime.DSH.BinaryPath)
	for key, prepared := range models.prepared {
		id := prepared.identity
		if prepared.err != nil || id.Execution == nil || id.Execution.PolicySHA256 != "" || id.BinarySHA256 == "" {
			continue
		}
		for _, receipt := range models.Validations {
			old := receipt.ExecutionRuntime
			if old == nil || old.Execution == nil || old.BinaryPath == id.BinaryPath || old.BinarySHA256 != id.BinarySHA256 {
				continue
			}
			if _, ok := prepared.previous[old.BinaryPath]; ok {
				continue
			}
			retained, err := retainedExecutionConfig(deployment, current, old.BinaryPath)
			if err != nil || retained == nil {
				continue
			}
			proof, err := factory.ProjectModelUpgrade(agent.RuntimeIdentity(id), *retained)
			if err != nil {
				continue
			}
			if prepared.previous == nil {
				prepared.previous = make(map[string]srt.ModelUpgrade)
			}
			prepared.previous[old.BinaryPath] = proof
		}
		models.prepared[key] = prepared
	}
}

// Only a Space following the service symlink can change releases on upgrade.
// Bind the deployment once, but verify a retained release only when needed.
func (e *modelExecution) prepareGenerationRuntime(ctx context.Context, deployment startupConfig, current srt.Config, factory *srt.Factory, cliPath, launcher string) {
	release := filepath.Dir(filepath.Dir(current.Runtime.Path))
	root := filepath.Dir(filepath.Dir(release))
	if filepath.Base(filepath.Dir(release)) != "releases" || current.Runtime.Path != filepath.Join(release, "runtime/srt") || launcher != filepath.Join(root, "current/bin/dsh") {
		return
	}
	e.retained = func(binary string) (agent.ExecutionFactory, error) {
		if binary == filepath.Join(release, "bin/dsh") {
			return nil, nil
		}
		previous, err := retainedExecutionConfig(deployment, current, binary)
		if err != nil {
			return nil, err
		}
		if previous == nil {
			return nil, ErrIdentity
		}
		cli, err := spaceCLIPath(cliPath)
		if err != nil {
			return nil, err
		}
		return factory.WithRetainedRuntime(ctx, *previous, cli)
	}
}

// Bind only the per-open options. Keeping the backend's Space factory intact
// lets a later rotation select the newly verified catalog runtime.
func (e *modelExecution) bindGeneration(target modelSessionSnapshot, opts *dsh.Options) error {
	if e == nil || e.retained == nil || target.Legacy {
		return nil
	}
	id := target.Runtime
	if id.Execution == nil || id.Execution.Kind != "srt" || id.Execution.PolicySHA256 != "" {
		return errModelExecutionUnavailable
	}
	release := filepath.Dir(filepath.Dir(id.BinaryPath))
	root := filepath.Dir(filepath.Dir(release))
	if !filepath.IsAbs(id.BinaryPath) || filepath.Base(filepath.Dir(release)) != "releases" ||
		id.BinaryPath != filepath.Join(release, "bin/dsh") || !slices.Equal(opts.BinaryArgs, id.BinaryArgs) ||
		(opts.BinaryPath != id.BinaryPath && opts.BinaryPath != filepath.Join(root, "current/bin/dsh")) {
		return errModelExecutionUnavailable
	}
	selected, err := e.retained(id.BinaryPath)
	if err != nil {
		return errors.Join(errModelExecutionUnavailable, err)
	}
	if selected != nil {
		opts.Execution = selected
	}
	opts.BinaryPath = id.BinaryPath
	return nil
}
