package room

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/delivery"
	"github.com/pelletier/go-toml/v2"
)

// Existing portable homes retain their paths; fresh bundles share the personal home.
func (app Application) runBundle(command string, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("bundle-root", "", "distribution directory")
	serverRoot := flags.String("server-root", "", "managed installation root (init only)")
	home := flags.String("home", "", "private configuration, teams and data directory")
	config := flags.String("config", "", "configuration to diagnose")
	listen := flags.String("listen", "", "loopback address override (start only)")
	setupModel := flags.Bool("setup-model", false, "configure or repair the built-in Agent (start only)")
	nonInteractive := flags.Bool("non-interactive", false, "prepare files and authentication (compatibility flag; init only)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return ErrRequest
	}
	if *serverRoot != "" && command != "init" {
		return fmt.Errorf("--server-root is only supported by init")
	}
	if *setupModel && command != "launch" {
		return fmt.Errorf("--setup-model is only supported by start")
	}
	if *listen != "" && command != "launch" {
		return fmt.Errorf("--listen is only supported by start")
	}
	if *nonInteractive && command != "init" {
		return fmt.Errorf("--non-interactive is only supported by init")
	}
	if *root == "" {
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		*root = filepath.Dir(filepath.Dir(executable))
	}
	var err error
	*root, err = filepath.Abs(*root)
	if err != nil {
		return err
	}
	*root, err = filepath.EvalSymlinks(*root)
	if err != nil {
		return err
	}
	if *home == "" && command == "doctor" && *config != "" {
		*home = filepath.Dir(*config)
	}
	if *home == "" {
		*home, err = defaultBundleHome(*root)
		if err != nil {
			return err
		}
	}
	*home, err = filepath.Abs(*home)
	if err != nil {
		return err
	}
	if command != "doctor" && *config != "" {
		return fmt.Errorf("--config is only supported by doctor; use --home for init/start")
	}
	if *config == "" {
		*config = filepath.Join(*home, "config.toml")
	}
	*config, err = filepath.Abs(*config)
	if err != nil {
		return err
	}
	if command == "doctor" {
		return app.bundleDoctor(*root, *config, stdout)
	}
	if err = os.MkdirAll(*home, 0700); err != nil {
		return err
	}
	*home, err = filepath.EvalSymlinks(*home)
	if err != nil {
		return err
	}
	*config = filepath.Join(*home, "config.toml")
	lock, err := lockBundleHome(*home)
	if err != nil {
		return err
	}
	defer func() {
		if lock != nil {
			_ = unlockDirectory(lock)
		}
	}()
	var layout serverLayout
	managedBinary := ""
	if *serverRoot != "" {
		layout, err = resolveServerLayout(*serverRoot, *home)
		if err != nil {
			return err
		}
		if layout.Release != *root {
			return fmt.Errorf("bundle-root must match server-root/current")
		}
		managedBinary = filepath.Join(layout.Root, "current", "bin", "dsh")
	}
	startup, err := app.readDeployment(*config, false, false)
	if err != nil {
		return err
	}
	if err := checkDeploymentRoot(startup); err != nil {
		return err
	}
	if startup.profile && layout.Root != "" {
		if err := checkManagedExecution(&startup, layout); err != nil {
			return err
		}
	}
	pending, err := homeHasPendingReset(*home)
	if err != nil {
		return err
	}
	if pending && command == "init" {
		return rejectPendingSpaceReset(*home)
	}
	if pending {
		if err = refreshTeamDefaults(filepath.Join(*root, "share", "teamx", "teams"), *home, app.Platforms); err != nil {
			return err
		}
	}
	if !pending {
		if err = initializeBundleRuntime(*root, *home, managedBinary, app.Platforms); err != nil {
			return err
		}
	}
	if startup.file == nil {
		startup, err = app.readDeployment(*config, true, false)
		if err != nil {
			return err
		}
	}
	if err = prepareFirstAccess(startup); err != nil {
		return err
	}
	// Hosted Spaces prepare their own data roots when activated. SRT also
	// protects the deployment's configured data root, so explicit bootstrap
	// must prepare that directory even though no personal runtime uses it.
	if startup.Deployment.Mode == "multi-user" {
		if err = makeDurableDir(*startup.Server.DataDir); err != nil {
			return err
		}
	}
	if command == "init" {
		_, err = fmt.Fprintln(stdout, "基础文件已准备。运行 ./start，在网页中配置模型或接入外部 Agent。访问与安全设置位于设置 → 安全。")
		return err
	}
	// The service takes the same home lock before reading configuration and
	// keeps it through shutdown. Init and launch cannot write it concurrently.
	if err := unlockDirectory(lock); err != nil {
		return err
	}
	lock = nil
	args = []string{"--home", *home}
	if *setupModel {
		args = append(args, "--setup-model")
	}
	if *listen != "" {
		args = append(args, "--listen", *listen)
	}
	return app.serve(args, stdout, stderr, nil)
}

func defaultBundleHome(root string) (string, error) {
	legacy := filepath.Join(root, ".teamx")
	// Any existing home, including incomplete initialization, must remain visible.
	// Lstat also prevents silently switching away from a broken symlink.
	if _, err := os.Lstat(legacy); err == nil {
		return legacy, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	config, err := defaultStartupConfigPath()
	if err != nil {
		return "", err
	}
	return filepath.Dir(config), nil
}

func initializeBundle(root, home string) error {
	return initializeBundleRuntime(root, home, "")
}

func bundleStartupConfig(root, home, managedBinary string) map[string]any {
	config := map[string]any{
		"server":  map[string]any{"listen": "127.0.0.1:8088", "data_dir": "./data", "teams_dir": "./teams", "session_max_turns": 16, "dsh_turn_timeout": "15m"},
		"runtime": map[string]any{"dsh": map[string]any{"binary_path": filepath.Join(root, "bin", "dsh")}},
		"models":  modelCatalog{SchemaVersion: 1},
	}
	// Portable homes use a config-relative path; explicit external homes bind this bundle.
	if home == filepath.Join(root, ".teamx") {
		config["runtime"].(map[string]any)["dsh"].(map[string]any)["binary_path"] = "../bin/dsh"
	}
	if managedBinary != "" {
		config["runtime"].(map[string]any)["dsh"].(map[string]any)["binary_path"] = managedBinary
		config["access"] = map[string]any{"login_enabled": true}
	}
	return config
}

func initializeBundleRuntime(root, home, managedBinary string, catalogs ...*platforms.Catalog) error {
	var err error
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	config := bundleStartupConfig(root, home, managedBinary)
	data, err := toml.Marshal(config)
	if err != nil {
		return err
	}
	path := filepath.Join(home, "config.toml")
	_, err = os.Lstat(path)
	fresh := errors.Is(err, os.ErrNotExist)
	if err != nil && !fresh {
		return err
	}
	if err := refreshTeamDefaults(filepath.Join(root, "share", "teamx", "teams"), home, catalogs...); err != nil {
		return err
	}
	// Config publication completes initialization. Existing homes keep all user
	// template changes, including deliberately removed files, across upgrades.
	if fresh {
		if err := initializeTeamTemplates(teamDefaultsPath(path), filepath.Join(home, "teams"), catalogs...); err != nil {
			return err
		}
	}
	return installMissing(path, data)
}

// A temporary complete file is published with link(2), which cannot replace an
// existing user file. A crash leaves either the previous file or a complete new one.
func installMissing(path string, data []byte) error {
	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".init-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Link(f.Name(), path); errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}

type doctorCheck struct {
	Name     string `json:"name"`
	Path     string `json:"path,omitempty"`
	Status   string `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Required bool   `json:"required"`
}

func (app Application) bundleDoctor(root, config string, out io.Writer) error {
	checks := []doctorCheck{}
	failed := false
	add := func(name, path, status, detail string, required bool) {
		checks = append(checks, doctorCheck{name, path, status, detail, required})
		if required && status != "ok" {
			failed = true
		}
	}
	c, err := app.readDeployment(config, true, false)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("configuration %s: %w; run start init", config, err)
	}
	if err != nil {
		return err
	}
	if err := checkDeploymentRoot(c); err != nil {
		return err
	}
	missing := []string{}
	if c.externalOnly() {
		if c.Models.validate() != nil || c.hasBuiltinModel() {
			missing = append(missing, "外部 Agent 设置与模型配置冲突")
		}
	} else if c.Models != nil {
		if c.Models.validate() != nil || len(c.Models.Entries) == 0 {
			missing = append(missing, "请在网页完成验证并保存模型，或在首次设置时接入外部 Agent")
		} else {
			credentials, err := newModelCredentials(filepath.Dir(config))
			if err != nil {
				missing = append(missing, "私有密钥目录不可用")
			} else {
				for _, entry := range c.Models.Entries {
					if _, err := credentials.get(entry.CredentialRef); err != nil {
						missing = append(missing, "模型密钥缺失，请修复托管密钥")
					}
				}
			}
		}
		if c.Runtime == nil || c.Runtime.DSH.BinaryPath == "" {
			missing = append(missing, "runtime.dsh.binary_path")
		}
	} else if c.Runtime == nil {
		missing = append(missing, "runtime")
	} else {
		m := c.Runtime.Model
		if m.Protocol == "" {
			missing = append(missing, "runtime.model.protocol")
		}
		if (m.BaseURL == "" && m.Protocol != "deepseek-messages") || strings.Contains(m.BaseURL, "model.example") {
			missing = append(missing, "runtime.model.base_url")
		}
		if m.ModelID == "" || m.ModelID == "your-model" {
			missing = append(missing, "runtime.model.model_id")
		}
		key, exported := os.LookupEnv(m.APIKeyEnv)
		if !exported {
			key = c.Env[m.APIKeyEnv]
		}
		if m.APIKeyEnv == "" || key == "" {
			missing = append(missing, "credential environment "+m.APIKeyEnv)
		}
	}
	status := "ok"
	if len(missing) > 0 {
		status = "missing"
	}
	add("configuration", config, status, strings.Join(missing, ", "), true)
	if len(missing) == 0 {
		loaded, e := loadStartupConfig(config, true)
		if e != nil {
			add("configuration validation", config, "invalid", e.Error(), true)
		} else if loaded.externalOnly() {
			if err := checkExternalRooms(loaded); err != nil {
				add("rooms", *loaded.Server.DataDir, "invalid", err.Error(), true)
			}
		} else {
			if loaded.Models != nil && loaded.Runtime != nil {
				loaded.Runtime.ManagedModels = true
			}
			teams, e := loadTeams(*loaded.Server.TeamsDir, loaded.Runtime, app.Platforms)
			if e != nil {
				add("teams", *loaded.Server.TeamsDir, "invalid", e.Error(), true)
			} else if len(teams) == 0 {
				add("teams", *loaded.Server.TeamsDir, "missing", "no teams found", true)
			} else {
				add("teams", *loaded.Server.TeamsDir, "ok", fmt.Sprintf("%d teams", len(teams)), true)
			}
		}
	}
	manifest, e := delivery.Read(root)
	plan, planErr := delivery.Resolve(manifest.Profile, manifest.Composition)
	if e == nil {
		e = planErr
	}
	if e == nil {
		e = manifest.CheckDependencies(plan)
	}
	if e == nil && (manifest.Dependencies["node"].ExpectedVersion == "" || manifest.Dependencies["dsh"].ExpectedVersion == "") {
		e = errors.New("incomplete manifest")
	}
	if e != nil {
		add("manifest", filepath.Join(root, "manifest.json"), "invalid", e.Error(), true)
	}
	if e == nil && manifest.Composition != nil {
		status, detail := "ok", "selected helper digests and executables match"
		if err := manifest.CheckHelpers(root); err != nil {
			status, detail = "invalid", err.Error()
		}
		add("helpers", filepath.Join(root, "bin"), status, detail, true)
	}
	commands := []struct {
		name, path string
		args       []string
		required   bool
	}{
		{"node", filepath.Join(root, "runtime/node/bin/node"), []string{"--version"}, true},
		{"dsh", filepath.Join(root, "bin/dsh"), []string{"--version"}, true},
		{"glab", filepath.Join(root, "bin/glab"), []string{"version"}, false},
		{"lark-cli", filepath.Join(root, "bin/lark-cli"), []string{"--version"}, false},
		{"scn", filepath.Join(root, "bin/scn"), []string{"--version"}, false},
		{"git", filepath.Join(root, "bin/git"), []string{"--version"}, false},
	}
	if c.Runtime != nil && c.Runtime.DSH.BinaryPath != "" {
		commands[1].path = configPath(filepath.Dir(config), c.Runtime.DSH.BinaryPath)
	}
	for _, tool := range commands {
		if tool.name == "dsh" && !c.hasBuiltinModel() {
			add(tool.name, "", "skipped", "未配置内置 Agent，未检查 DSH", false)
			continue
		}
		// Never stat, resolve on PATH, or execute an unselected platform tool.
		if tool.name != "node" && tool.name != "dsh" && tool.name != "git" &&
			(e != nil || !slices.Contains(plan.BundledDependencies, tool.name) && !slices.Contains(plan.HostDependencies, tool.name)) {
			continue
		}
		if _, declared := manifest.Dependencies[tool.name]; declared {
			tool.required = true
		}
		path := tool.path
		if !tool.required {
			if _, e := os.Stat(path); e != nil {
				if p, e := exec.LookPath(tool.name); e == nil {
					path = p
				}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		cmd := exec.CommandContext(ctx, path, tool.args...)
		cmd.WaitDelay = time.Second
		b, e := cmd.Output()
		cancel()
		status, detail := "ok", strings.TrimSpace(string(b))
		if e != nil {
			status = "missing"
			detail = "unavailable; optional unless this capability is used"
			if tool.required {
				detail = "required runtime unavailable"
			}
		} else {
			dep := manifest.Dependencies[tool.name]
			if dep.ExpectedVersion != "" && detail != dep.ExpectedVersion || dep.ExpectedVersionPrefix != "" && !strings.HasPrefix(detail, dep.ExpectedVersionPrefix+" ") && detail != dep.ExpectedVersionPrefix {
				status = "mismatch"
				detail = "expected " + dep.Version
			}
		}
		add(tool.name, path, status, detail, tool.required)
	}
	if err = json.NewEncoder(out).Encode(struct {
		Checks []doctorCheck `json:"checks"`
		Ready  bool          `json:"ready"`
	}{checks, !failed}); err != nil {
		return err
	}
	if failed {
		return fmt.Errorf("bundle not ready; configuration: %s; resolve required checks above", config)
	}
	return nil
}

// start delegates argument handling to Go and holds the home lock through shutdown.
func (app Application) bundleEntry(args []string, stdout, stderr io.Writer) error {
	command := "launch"
	filtered := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "init" || arg == "doctor" {
			if command != "launch" {
				return ErrRequest
			}
			command = arg
			continue
		}
		filtered = append(filtered, arg)
		if arg == "--bundle-root" || arg == "--home" || arg == "--config" || arg == "--listen" {
			if i+1 >= len(args) {
				return ErrRequest
			}
			i++
			filtered = append(filtered, args[i])
		}
	}

	return app.runBundle(command, filtered, stdout, stderr)
}

// Populated by the distribution build; ordinary source builds remain identifiable.
var distributionVersion = "dev"
var distributionCommit = "unknown"
var distributionDirty = "unknown"
