package srt

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/delivery"
)

// One startup observation validates protected paths while hashing the actual
// programs and library closure. Composition checks and identity construction reuse
// these bytes; they must not independently rescan the published program trees.
func measureInstalled(c Config) (Config, installedHost, error) {
	release := filepath.Dir(filepath.Dir(c.Runtime.Path))
	if _, err := protectedDigest(filepath.Join(release, "share/teamx/srt-runtime.json")); err != nil {
		return Config{}, installedHost{}, err
	}
	var baseline installedHost
	current, err := installedConfigWithDigest(release, c.PrivateRoots, c.Endpoints, func(contract *installedContract) ([]string, error) {
		paths, err := checkInstalledHost(contract)
		baseline = contract.installedHost
		return paths, err
	}, protectedDigest)
	return current, baseline, err
}

// Format 2 is exclusively the published installation composition. Re-derive
// the actual closure from its pinned tools and Node, never from file suffixes.
func (f *Factory) verifyInstalledLibraries() ([]Artifact, string, error) {
	c := f.config
	current, baseline, err := measureInstalled(c)
	if err != nil {
		return nil, "", err
	}
	if c.Node != current.Node || c.Bwrap != current.Bwrap || c.Socat != current.Socat || c.Ripgrep != current.Ripgrep || c.Runtime != current.Runtime || !reflect.DeepEqual(c.ReadOnly, current.ReadOnly) {
		return nil, "", errors.New("SRT format 2 fixed programs differ from the physical release")
	}
	if len(c.HostLibraries) == 0 || len(c.HostLibraries) != len(current.HostLibraries) {
		return nil, "", errors.New("SRT host library closure changed")
	}
	paths := make([]string, len(c.HostLibraries))
	for i, original := range c.HostLibraries {
		decoded, err := hex.DecodeString(original.SHA256)
		if err != nil || len(decoded) != 32 || original.Path != current.HostLibraries[i].Path {
			return nil, "", errors.New("SRT host library paths changed")
		}
		resolved, err := physical(original.Path)
		if err != nil || resolved != original.Path {
			return nil, "", errors.New("SRT host library must retain its physical path")
		}
		sha, err := protectedDigest(original.Path)
		if err != nil {
			return nil, "", err
		}
		current.HostLibraries[i].SHA256 = sha
		paths[i] = original.Path
	}
	return current.HostLibraries, compatibilityDigest(c, baseline, paths), nil
}

func compatibilityDigest(c Config, baseline installedHost, paths []string) string {
	return supervisorDigest(c, baseline, paths, supervisor)
}

// The Linux x64 Node 24.22.2 package was already pinned when d7b0ce7
// extended the supervisor's allowlist to Node 26. Reconstruct only that
// exact earlier script. Any other script change invalidates this equivalence.
const node24LinuxSHA256 = "904a6d3484241d466989f9df9ba3aab822b1496191bdb28230eb491a55c32a52"

func setCompatibility(id *agent.ExecutionIdentity, c Config, baseline installedHost, paths []string) {
	id.CompatibilitySHA256 = compatibilityDigest(c, baseline, paths)
	if c.Node.SHA256 != node24LinuxSHA256 {
		return
	}
	old := strings.Replace(supervisor, "!['24.22.2', '26.13.1'].includes(process.versions.node)", "process.versions.node !== '24.22.2'", 1)
	if digest([]byte(old)) == "77919e32bcbb0c38e185b3b2f712a50a8cb4d96a43280e377fd0b94a66298e78" {
		id.EquivalentCompatibilitySHA256 = supervisorDigest(c, baseline, paths, old)
	}
}

func supervisorDigest(c Config, baseline installedHost, paths []string, script string) string {
	data, _ := json.Marshal(struct {
		Domain, Version string
		Programs        []Artifact
		Supervisor      string
		Baseline        any
		Libraries       []string
	}{"srt-session-compat-v1", Version, append([]Artifact{c.Node, c.Bwrap, c.Socat, c.Ripgrep, c.Runtime}, c.ReadOnly...), script, baseline.System, paths})
	return digest(data)
}

// ProjectCompatibility predicts the Session fingerprint for a retained
// descriptor under this binary. Never run programs named by Home metadata.
// Startup still measures the physical release and every library.
func ProjectCompatibility(c Config) (agent.ExecutionIdentity, error) {
	var id agent.ExecutionIdentity
	if c.SchemaVersion != 2 || len(c.HostLibraries) == 0 {
		return id, errors.New("expected a managed SRT format 2 descriptor with host libraries")
	}
	host, err := currentHost()
	if err != nil {
		return id, err
	}
	paths := make([]string, len(c.HostLibraries))
	for i, lib := range c.HostLibraries {
		paths[i] = lib.Path
	}
	id.Kind, id.Version = "srt", Version
	artifacts := append([]Artifact{c.Node, c.Bwrap, c.Socat, c.Ripgrep, c.Runtime}, c.ReadOnly...)
	id.RuntimeSHA256 = runtimeDigest(append(artifacts, c.HostLibraries...))
	setCompatibility(&id, c, host, paths)
	return id, nil
}

// ModelUpgrade is only a projection for catalog probes. It cannot be used as
// an execution identity for a frozen generation or an existing backend.
type ModelUpgrade struct {
	Original   agent.ExecutionIdentity
	changedDSH bool
}

// Check compares the launcher at the original location. Only the reviewed
// transition may differ in CLI version. ACP is checked again at session open.
func (p ModelUpgrade) Check(actual, expected agent.RuntimeIdentity) error {
	actual.BinaryPath, actual.Execution = expected.BinaryPath, &p.Original
	if p.changedDSH {
		if expected.Version != priorDSH || actual.Version != nextDSH ||
			actual.BinarySHA256 != dsh.PackagedLauncherSHA256 || len(actual.BinaryArgs) != 0 || len(actual.ScriptSHA256) != 0 ||
			expected.Agent != (agent.Artifact{Source: "deepseek-harness-acp", Version: "0.0.1"}) {
			return errors.New("unsupported DSH model validation transition")
		}
		actual.Version = expected.Version
	}
	return agent.CheckRuntimeCompatibility(actual, expected)
}

// ProjectModelUpgrade is called only after verifying the selected release.
// Session resume still requires the original program tree and bound policy.
func (f *Factory) ProjectModelUpgrade(launcher agent.RuntimeIdentity, previous Config) (ModelUpgrade, error) {
	verified, err := f.runtimeIdentity()
	if err != nil {
		return ModelUpgrade{}, err
	}
	if launcher.Execution == nil || *launcher.Execution != verified || verified.PolicySHA256 != "" {
		return ModelUpgrade{}, errors.New("model launcher differs from the verified SRT runtime")
	}
	if err := checkModelUpgrade(launcher.BinaryPath, f.config, previous); err != nil {
		return ModelUpgrade{}, err
	}
	original, err := ProjectCompatibility(previous)
	if err != nil {
		return ModelUpgrade{}, err
	}
	return ModelUpgrade{Original: original, changedDSH: f.config.ReadOnly[1].SHA256 != previous.ReadOnly[1].SHA256}, nil
}

func checkModelUpgrade(binary string, current, previous Config) error {
	release := filepath.Dir(filepath.Dir(current.Runtime.Path))
	old := filepath.Dir(filepath.Dir(previous.Runtime.Path))
	if filepath.Base(filepath.Dir(release)) != "releases" || filepath.Dir(old) != filepath.Dir(release) || old == release ||
		binary != filepath.Join(release, "bin/dsh") {
		return errors.New("expected two managed SRT releases")
	}
	return checkModelPrograms(current, previous)
}

// CheckModelUpgrade also works for an unpacked candidate outside releases/.
// Its result is diagnostic only and cannot publish a launcher proof.
func CheckModelUpgrade(current, previous Config, projected agent.ExecutionIdentity, actual, expected agent.RuntimeIdentity) error {
	if err := checkModelPrograms(current, previous); err != nil {
		return err
	}
	p := ModelUpgrade{Original: projected, changedDSH: current.ReadOnly[1].SHA256 != previous.ReadOnly[1].SHA256}
	return p.Check(actual, expected)
}

// Directional and deliberately independent of ProbeVersion. New releases
// need their own validation of ACP, text, tool receipts and cleanup.
const (
	priorDSH = "0.2.3-alpha.4"
	nextDSH  = "0.4.0-rc.2"
)

// The installer verifies runtime_sha256 over the package inventory. This
// digest is portable across filesystems, unlike the live SRT tree digest.
func packagedDSH(release, version, inventory string) bool {
	m, err := delivery.Read(release)
	d := m.Dependencies["dsh"]
	return err == nil && m.SchemaVersion == 1 && m.Target == "linux-amd64" && m.ServiceArchive() &&
		d.Version == version && d.ExpectedVersion == version && d.RuntimeSHA256 == inventory
}

func checkModelPrograms(current, previous Config) error {
	release := filepath.Dir(filepath.Dir(current.Runtime.Path))
	old := filepath.Dir(filepath.Dir(previous.Runtime.Path))
	if current.SchemaVersion != 2 ||
		current.Runtime.Path != filepath.Join(release, "runtime/srt") || current.Node.Path != filepath.Join(release, "runtime/node/bin/node") ||
		len(current.ReadOnly) != 2 || len(previous.ReadOnly) != 2 ||
		current.ReadOnly[0].Path != filepath.Join(release, "bin") || current.ReadOnly[1].Path != filepath.Join(release, "runtime/dsh") {
		return errors.New("expected two managed SRT releases")
	}
	if previous.ReadOnly[1].SHA256 != current.ReadOnly[1].SHA256 {
		if !packagedDSH(old, priorDSH, "7ba17b33928ffc0a56550ae02010d0b7af3dc4e4bd3aa76e66a6ae05377226d9") ||
			!packagedDSH(release, nextDSH, "5e82fee9b19fdc8f44b50634a6999c04df201d11178b85c1d35e7a86f04d9c5d") {
			return errors.New("DSH runtime/dsh changed without a reviewed model validation transition")
		}
	}
	// Installer and startup verify the actual candidate tree. Reconstruct
	// the original descriptor for the receipt only. bin/dsh is checked
	// separately, so unrelated programs under bin may change.
	current.Node.Path = filepath.Join(old, "runtime/node/bin/node")
	current.Runtime.Path = filepath.Join(old, "runtime/srt")
	current.ReadOnly = []Artifact{
		{Path: filepath.Join(old, "bin"), SHA256: previous.ReadOnly[0].SHA256},
		{Path: filepath.Join(old, "runtime/dsh"), SHA256: previous.ReadOnly[1].SHA256},
	}
	return checkInstalledComposition(previous, current)
}
