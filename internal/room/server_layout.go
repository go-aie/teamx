package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/delivery"
)

// Root selects a release; all live resources use Release, never current.
// Archive validation and publication belong to the deployment command.
type serverLayout struct {
	Root, Release, Home string
}

func executionManifest(home, release string) string {
	return filepath.Join(home, "execution", filepath.Base(release)+".json")
}

// Profiles never store the service-owned execution selection. Resolve it
// against the pinned release. Standalone execution remains explicit.
func (c *startupConfig) bindServiceExecution(kind, home, release string) error {
	if !c.profile {
		return nil
	}
	if c.profileExecution {
		return errors.New("profile.execution cannot override installed execution")
	}
	if kind == "" {
		kind = "native"
	}
	switch kind {
	case "native":
		if c.Deployment.Mode == "multi-user" {
			return errors.New("managed users require an SRT installation")
		}
		c.Deployment.Execution = executionConfig{Kind: "native"}
	case "srt":
		if c.externalOnly() {
			return errors.New("external-only setup requires personal native execution")
		}
		c.Deployment.Execution = executionConfig{Kind: "srt", Manifest: executionManifest(home, release)}
	default:
		return errors.New("invalid registered execution kind")
	}
	return nil
}

func checkManagedExecution(c *startupConfig, layout serverLayout) error {
	if layout.Root == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(layout.Root, "service.json"))
	if errors.Is(err, os.ErrNotExist) && !c.profile {
		return nil // legacy diagnostic managed roots
	}
	if err != nil {
		return err
	}
	var registration struct {
		Execution    string   `json:"execution"`
		Endpoints    []string `json:"srt_endpoints"`
		Home         string   `json:"home"`
		Root         string   `json:"server_root"`
		Installation string   `json:"installation_id"`
	}
	if err := json.Unmarshal(data, &registration); err != nil {
		return err
	}
	if c.profile {
		saved, err := readServerInstallation(layout.Root)
		if err != nil || saved.InstanceID != registration.Installation || registration.Root != layout.Root || registration.Home != layout.Home || saved.Home != layout.Home {
			return errors.New("profile requires matching installation and service registrations")
		}
		if err := c.bindServiceExecution(registration.Execution, layout.Home, layout.Release); err != nil {
			return err
		}
	}
	if registration.Execution == "" || registration.Execution == "native" {
		if (c.Deployment.Execution.Kind == "" || c.Deployment.Execution.Kind == "native") && c.Deployment.Execution.Manifest == "" && len(registration.Endpoints) == 0 {
			return nil
		}
		return errors.New("execution configuration differs from native service installation")
	}
	if registration.Execution != "srt" || c.Deployment.Execution.Kind != "srt" ||
		c.Deployment.Execution.Manifest != executionManifest(layout.Home, layout.Release) {
		return errors.New("execution configuration differs from SRT service installation")
	}
	return checkServiceDescriptor(c.Deployment.Execution.Manifest, layout, registration.Endpoints)
}

// For a backup the descriptor file is staged, but all recorded paths must
// still refer to the original Home and physical release.
func checkServiceDescriptor(path string, layout serverLayout, endpoints []string) error {
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 {
		return errors.New("SRT descriptor requires a private physical directory")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return errors.New("SRT descriptor missing or not a private regular file")
	}
	manifest, err := srt.ReadConfig(path)
	if err != nil {
		return err
	}
	if manifest.Node.Path != filepath.Join(layout.Release, "runtime/node/bin/node") ||
		manifest.Runtime.Path != filepath.Join(layout.Release, "runtime/srt") || !slices.Equal(manifest.Endpoints, endpoints) ||
		!slices.Equal(manifest.PrivateRoots, []string{layout.Home}) {
		return errors.New("SRT descriptor differs from selected release or authority")
	}
	return nil
}

func validateManagedListen(address string) error {
	host, port, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	n, numberErr := strconv.Atoi(port)
	if err != nil || ip == nil || !ip.IsLoopback() || numberErr != nil || n < 0 || n > 65535 {
		return errors.New("managed service requires a loopback IP and port; use an HTTPS reverse proxy for remote access")
	}
	return nil
}

func validateManagedAccess(c startupConfig, address string) error {
	if configuredAccessMode(c) == accessLAN {
		return validateAccessListen(c, address)
	}
	return validateManagedListen(address)
}

func defaultServerDirectories(goos, userHome string) (root, home string, err error) {
	switch goos {
	case "linux":
		return "/opt/teamx", "/var/lib/teamx", nil
	case "darwin":
		base := filepath.Join(userHome, "Library", "Application Support", "TeamX")
		return filepath.Join(base, "server"), filepath.Join(userHome, ".teamx"), nil
	default:
		return "", "", fmt.Errorf("server deployment is not supported on %s", goos)
	}
}

func readServerInstallation(root string) (serverInstallation, error) {
	var saved serverInstallation
	if err := readSnapshot(filepath.Join(root, "installation.json"), &saved, 16<<10); err != nil {
		return saved, err
	}
	if saved.Version != 1 || saved.InstanceID == "" || saved.ServerRoot != root || !filepath.IsAbs(saved.Home) {
		return saved, errors.New("invalid installation registration; cannot select home")
	}
	return saved, nil
}

// Registration takes precedence over new defaults, including after uninstall.
func selectedServerHome(root, goos, userHome string) (string, error) {
	if root != "" {
		saved, err := readServerInstallation(root)
		if err == nil {
			return saved.Home, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	_, home, err := defaultServerDirectories(goos, userHome)
	return home, err
}

func resolveServerLayout(root, home string) (layout serverLayout, err error) {
	// Resolve the selected release before creating any user data. A broken
	// current link must not silently become a fresh portable installation.
	if root != "" {
		root, err = filepath.Abs(root)
		if err == nil {
			layout.Root, err = filepath.EvalSymlinks(root)
		}
		if err != nil {
			return layout, fmt.Errorf("server root: %w", err)
		}
		layout.Release, err = filepath.EvalSymlinks(filepath.Join(layout.Root, "current"))
		if err != nil {
			return layout, fmt.Errorf("current release: %w", err)
		}
		if filepath.Dir(layout.Release) != filepath.Join(layout.Root, "releases") {
			return layout, errors.New("current must select a direct version directory under server-root/releases")
		}
		manifest, err := delivery.Read(layout.Release)
		if err != nil {
			return layout, err
		}
		if manifest.SchemaVersion != 1 || manifest.Version == "" || !manifest.ServiceArchive() || manifest.Target != runtime.GOOS+"-"+runtime.GOARCH {
			return layout, errors.New("current requires a standard or opencsg manifest for this server platform")
		}
		if err := checkManagedComposition(layout.Root, manifest); err != nil {
			return layout, err
		}
	}
	if home == "" {
		userHome, e := os.UserHomeDir()
		if e != nil {
			return layout, e
		}
		home, err = selectedServerHome(layout.Root, runtime.GOOS, userHome)
		if err != nil {
			return layout, err
		}
	}
	home, err = resolveFutureDirectory(home)
	if err != nil {
		return layout, err
	}
	if layout.Root != "" && pathWithin(layout.Root, home) {
		return layout, errors.New("server home must be outside the installation root")
	}
	if err = os.MkdirAll(home, 0700); err != nil {
		return layout, err
	}
	layout.Home, err = filepath.EvalSymlinks(home)
	if err == nil && layout.Root != "" && pathWithin(layout.Root, layout.Home) {
		return layout, errors.New("server home must be outside the installation root")
	}
	return layout, err
}

// Resolve existing ancestors before creating a home, including a symlinked
// parent of a directory that does not exist yet.
func resolveFutureDirectory(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	// A dangling link is an invalid path rather than a missing directory.
	if info, statErr := os.Lstat(abs); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("directory is a dangling symlink: %s", abs)
	}
	parent, err := resolveFutureDirectory(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(abs)), nil
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type serverInstallation struct {
	Version    int    `json:"version"`
	InstanceID string `json:"instance_id"`
	ServerRoot string `json:"server_root"`
	Home       string `json:"home"`
}

// Atomic create never replaces registration. Repeated starts verify the same
// roots, including a concurrent first registration from another home.
func registerServerInstallation(layout serverLayout) error {
	id, err := newOpaqueID()
	if err != nil {
		return err
	}
	data, err := json.Marshal(serverInstallation{1, id, layout.Root, layout.Home})
	if err != nil {
		return err
	}
	path := filepath.Join(layout.Root, "installation.json")
	if err := installMissing(path, data); err != nil {
		return err
	}
	var saved serverInstallation
	if err := readSnapshot(path, &saved, 16<<10); err != nil {
		return fmt.Errorf("installation registration: %w", err)
	}
	if saved.Version != 1 || saved.InstanceID == "" || saved.ServerRoot != layout.Root || saved.Home != layout.Home {
		return errors.New("installation registration does not match this server root and home")
	}
	return nil
}

func pinBundledRuntime(config *startupConfig, layout serverLayout) error {
	if config.Runtime == nil || layout.Release == "" || !config.hasBuiltinModel() {
		return nil
	}
	path := config.Runtime.DSH.BinaryPath
	// Only the managed default tracks current. Explicit external runtimes and
	// paths to previous releases keep their existing meaning.
	if path != filepath.Join(layout.Root, "current", "bin", "dsh") {
		return nil
	}
	// A missing launcher blocks DSH execution, not access to historical
	// Rooms. Still reject dangling links and paths outside this release.
	real, err := resolveFutureDirectory(filepath.Join(layout.Release, "bin", "dsh"))
	if err != nil {
		return fmt.Errorf("bundled DSH: %w", err)
	}
	if !pathWithin(layout.Release, real) {
		return errors.New("bundled DSH must remain within the selected release")
	}
	config.Runtime.DSH.BinaryPath = real
	return nil
}
