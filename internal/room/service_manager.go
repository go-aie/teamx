//go:build darwin || linux

package room

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"text/template"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/delivery"
)

//go:embed service_templates/*
var serviceTemplates embed.FS

type serviceRegistration struct {
	Profile        string                `json:"profile,omitempty"`
	Composition    *delivery.Composition `json:"composition,omitempty"`
	Execution      string                `json:"execution,omitempty"`
	SRTEndpoints   []string              `json:"srt_endpoints,omitempty"`
	Version        int                   `json:"version"`
	InstallationID string                `json:"installation_id"`
	Root           string                `json:"server_root"`
	Home           string                `json:"home"`
	User           string                `json:"user"`
	UserHome       string                `json:"user_home"`
	UID            int                   `json:"uid"`
	GID            int                   `json:"gid"`
	Platform       string                `json:"platform"`
	Unit           string                `json:"unit"`
	LogRoot        string                `json:"log_root"`
}

// A PATH symlink follows current through upgrades. Resolve it before finding
// the installation, so custom roots work without repeating --server-root.
func installedServiceRoot(executable string) string {
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return ""
	}
	release := filepath.Dir(filepath.Dir(resolved))
	if filepath.Base(filepath.Dir(resolved)) != "bin" || filepath.Base(filepath.Dir(release)) != "releases" {
		return ""
	}
	root := filepath.Dir(filepath.Dir(release))
	if info, err := os.Lstat(filepath.Join(root, "service.json")); err == nil && info.Mode().IsRegular() {
		return root
	}
	return ""
}

// Only the invoked installation selects an implicit access target. A portable
// binary or a broken registration must never fall back to another deployment.
func installedAccessConfig(executable string, uid int) (string, error) {
	root := installedServiceRoot(executable)
	if root == "" {
		return "", errors.New("当前 teamx 命令未关联已安装的服务")
	}
	r, err := readServiceRegistration(root)
	if err != nil {
		return "", err
	}
	if uid != r.UID {
		return "", fmt.Errorf("请以登记的服务账号 %s 运行", r.User)
	}
	path := filepath.Join(r.Home, "config.toml")
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if resolved != path {
		return "", errors.New("配置路径指向登记目录以外的位置或符号链接")
	}
	return path, nil
}

func (app Application) writeServiceInstallResult(r serviceRegistration, status map[string]any, stdout, stderr io.Writer) error {
	c, err := app.readDeployment(filepath.Join(r.Home, "config.toml"), true, false)
	if err != nil {
		return err
	}
	if c.Deployment.Mode == "multi-user" {
		if c.login.Local != nil {
			command := serviceShellQuote(filepath.Join(r.Root, "current", "bin", "teamx"))
			if r.Platform == "linux" {
				command = "sudo -u " + serviceShellQuote(r.User) + " " + command
			}
			fmt.Fprintf(stderr, "\nTeamX 已安装并启动。请选择一种方式管理用户。初始密码和 Web 管理员令牌只显示一次，请妥善保存。\n  本机创建用户    %s access users create --name alice\n  初始化 Web 管理  %s access web-admin init\n管理员登录 %s/admin，普通用户登录 %s 后在本人空间配置模型。\n", command, command, serviceBrowserURL(c), serviceBrowserURL(c))
			return writeJSON(stdout, status)
		}
		fmt.Fprintf(stderr, "\nTeamX 已安装并启动。\n\n1. 打开：%s\n2. 使用部署配置的账号登录；管理令牌仅用于服务机器上的部署管理。\n3. 在本人空间按页面提示配置模型。\n", serviceBrowserURL(c))
		return writeJSON(stdout, status)
	}
	tokenCommand := "cat '" + strings.ReplaceAll(adminTokenPath(c), "'", "'\\''") + "'"
	if r.Platform == "linux" {
		tokenCommand = "sudo " + tokenCommand
	}
	fmt.Fprintf(stderr, "\nTeamX 已安装并启动。\n\n1. 打开：%s\n2. 执行以下命令，将输出的访问密码填入网页登录框：\n   %s\n3. 登录后按页面提示配置模型或接入外部 Agent。\n", serviceBrowserURL(c), tokenCommand)
	if r.Platform == "linux" {
		fmt.Fprintln(stderr, "远程机器可通过 SSH 隧道访问上述地址。")
	}
	return writeJSON(stdout, status)
}

func serviceBrowserURL(c startupConfig) string {
	if configuredAccessMode(c) == accessProxy {
		return c.Server.PublicBaseURL
	}
	listen := "127.0.0.1:8088"
	if c.Server.Listen != nil {
		listen = *c.Server.Listen
	}
	// A wildcard bind address is not a browser destination. Local access also
	// works for LAN services; their reachable private addresses are shown in UI.
	return internalAccessEndpoint(listen)
}

// All external commands use fixed binaries, argument arrays and a clean
// deployment environment; shell rc files and model Key exports are irrelevant.
type serviceRunner func(context.Context, string, ...string) ([]byte, error)

func runServiceCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return out, nil
}

func serviceManagerState(ctx context.Context, r serviceRegistration) (map[string]string, error) {
	state := map[string]string{}
	if r.Platform == "linux" {
		out, err := runServiceCommand(ctx, "/usr/bin/systemctl", "show", "teamx.service", "--property=ActiveState,SubState,UnitFileState,MainPID,ExecMainStatus")
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(out), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				state[k] = v
			}
		}
		return state, nil
	}
	out, err := runServiceCommand(ctx, "/bin/launchctl", "print", r.domain()+"/com.teamx.server")
	if err != nil {
		if _, domainErr := runServiceCommand(ctx, "/bin/launchctl", "print", r.domain()); domainErr != nil {
			return nil, domainErr
		}
		state["state"] = "not loaded"
		return state, nil
	}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), " = "); ok && (k == "state" || k == "pid" || k == "last exit code") {
			state[k] = v
		}
	}
	return state, nil
}

func newServiceRegistration(root, home, account string) (serviceRegistration, error) {
	var u *user.User
	var err error
	if runtime.GOOS == "linux" {
		if os.Geteuid() != 0 {
			return serviceRegistration{}, errors.New("Linux system service installation requires root; use --user with an existing dedicated ordinary account")
		}
		if account == "" {
			account = "teamx"
		}
		u, err = user.Lookup(account)
	} else {
		if os.Geteuid() == 0 {
			return serviceRegistration{}, errors.New("LaunchAgent must be installed by the logged-in ordinary user, without sudo")
		}
		u, err = user.Current()
		if err == nil && account != "" && account != u.Username {
			return serviceRegistration{}, errors.New("LaunchAgent account must be the current user")
		}
	}
	if err != nil {
		return serviceRegistration{}, err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil || uid == 0 {
		return serviceRegistration{}, errors.New("service account must have a nonzero numeric UID")
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return serviceRegistration{}, err
	}
	r := serviceRegistration{Version: 1, Root: root, Home: home, User: u.Username, UserHome: u.HomeDir, UID: uid, GID: gid, Platform: runtime.GOOS}
	if r.Platform == "linux" {
		r.Unit = "/etc/systemd/system/teamx.service"
	} else {
		r.Unit = filepath.Join(u.HomeDir, "Library/LaunchAgents/com.teamx.server.plist")
		r.LogRoot = filepath.Join(u.HomeDir, "Library/Logs/TeamX")
	}
	return r, nil
}

func loadServiceRegistration(root string) (serviceRegistration, error) {
	r, err := readServiceRegistration(root)
	if err == nil && r.Platform == "linux" && os.Geteuid() != 0 {
		return r, errors.New("system service operations require root and the registered system unit")
	}
	return r, err
}

// Reading the installation binding is also needed by the ordinary service
// account. Service lifecycle commands retain their separate privilege check.
func readServiceRegistration(root string) (serviceRegistration, error) {
	var r serviceRegistration
	if err := readSnapshot(filepath.Join(root, "service.json"), &r, 32<<10); err != nil {
		return r, err
	}
	installation, err := readServerInstallation(root)
	if err != nil {
		return r, err
	}
	if r.Version != 1 || r.Root != root || r.Platform != runtime.GOOS || r.Home != installation.Home || r.InstallationID != installation.InstanceID || r.UID <= 0 {
		return r, errors.New("service registration does not match the installation")
	}
	if !delivery.ServiceTarget(recordedServiceProfile(r.Profile), runtime.GOOS+"-"+runtime.GOARCH) {
		return r, errors.New("invalid installed service profile")
	}
	if _, err := recordedServiceComposition(r.Composition); err != nil {
		return r, err
	}
	if r.Platform == "linux" {
		if r.Unit != "/etc/systemd/system/teamx.service" {
			return r, errors.New("unexpected system service unit in installation registration")
		}
	} else if r.UID != os.Getuid() || r.Unit != filepath.Join(r.UserHome, "Library/LaunchAgents/com.teamx.server.plist") {
		return r, errors.New("LaunchAgent does not belong to the current user")
	}
	if pathWithin(root, r.Home) || pathWithin(r.Home, root) {
		return r, errors.New("overlapping service roots")
	}
	return r, nil
}

func serviceTemplate(r serviceRegistration) ([]byte, error) {
	for _, value := range []string{r.Root, r.Home, r.UserHome, r.User} {
		if strings.ContainsAny(value, "\r\n\\") {
			return nil, errors.New("deployment paths and account names cannot contain line breaks or backslashes")
		}
	}
	name := "teamx.service.tmpl"
	if r.Platform == "darwin" {
		name = "com.teamx.server.plist.tmpl"
	}
	b, err := serviceTemplates.ReadFile("service_templates/" + name)
	if err != nil {
		return nil, err
	}
	// systemd specifiers and environment expansions are escaped independently
	// from argument quoting. XML uses its own encoder for LaunchAgent values.
	quote := func(s string) string {
		s = strings.ReplaceAll(s, "%", "%%")
		return strconv.Quote(s)
	}
	execQuote := func(s string) string { return quote(strings.ReplaceAll(s, "$", "$$")) }
	xmlQuote := func(s string) string { var b bytes.Buffer; _ = xml.EscapeText(&b, []byte(s)); return b.String() }
	t, err := template.New(name).Funcs(template.FuncMap{"q": quote, "execq": execQuote, "xml": xmlQuote, "raw": func(s string) string { return strings.ReplaceAll(s, "%", "%%") }}).Parse(string(b))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = t.Execute(&out, r)
	return out.Bytes(), err
}

// The ordinary core verifies the immutable execution selection at startup.
// This record contains installation metadata and endpoint origins, no tokens.
// It remains root-owned and read-only to the service account on Linux.
func writeServiceRegistration(r serviceRegistration) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writeServiceFile(filepath.Join(r.Root, "service.json"), append(data, '\n'), 0644)
}

func serviceEnvironment(r serviceRegistration) []string {
	return []string{"HOME=" + r.UserHome, "USER=" + r.User, "LOGNAME=" + r.User, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8"}
}

func initializeServiceHome(ctx context.Context, r serviceRegistration, release string, initial *serviceInitialConfig, applyExecution func() error) error {
	if err := os.MkdirAll(r.Home, 0700); err != nil {
		return err
	}
	info, err := os.Stat(r.Home)
	if err != nil {
		return err
	}
	// Existing homes must already belong to this account. Never recursively
	// chown someone else's live data or follow links on the deployer's behalf.
	if st := info.Sys().(*syscall.Stat_t); int(st.Uid) != r.UID {
		entries, err := os.ReadDir(r.Home)
		if err != nil || len(entries) != 0 {
			return errors.New("existing home has a different owner")
		}
		if err := os.Chown(r.Home, r.UID, r.GID); err != nil {
			return err
		}
	}
	if err := os.Chmod(r.Home, 0700); err != nil {
		return err
	}
	if initial != nil {
		if err := initializeServiceConfig(r, release, initial); err != nil {
			return err
		}
	}
	// A profile already exists before init. Publish its descriptor first so
	// init can check the same physical binding as serve, including on retry.
	if applyExecution != nil && r.Execution == "srt" {
		c, err := readStartupConfig(filepath.Join(r.Home, "config.toml"), false, false)
		if err != nil {
			return err
		}
		if c.profile {
			// init creates the Home lock as the service user. Reuse it on
			// retry, without creating a root-owned lock on first installation.
			if _, err := os.Lstat(filepath.Join(r.Home, ".bundle.lock")); !errors.Is(err, os.ErrNotExist) {
				lock, err := lockBundleHome(r.Home)
				if err != nil {
					return err
				}
				if err := errors.Join(applyExecution(), unlockDirectory(lock)); err != nil {
					return err
				}
			} else if err := applyExecution(); err != nil {
				return err
			}
			applyExecution = nil
		}
	}
	cmd := exec.CommandContext(ctx, filepath.Join(release, "bin/teamx"), "init", "--bundle-root", release, "--home", r.Home, "--server-root", r.Root)
	cmd.Env = serviceEnvironment(r)
	if os.Geteuid() == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(r.UID), Gid: uint32(r.GID)}}
	}
	// init prepares files and authentication only; it never makes model calls.
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("service account initialization: %w: %s", err, bytes.TrimSpace(out))
	}
	if applyExecution != nil {
		return applyExecution()
	}
	return nil
}

func (r serviceRegistration) domain() string { return "gui/" + strconv.Itoa(r.UID) }

func serviceManager(ctx context.Context, run serviceRunner, r serviceRegistration, action string) error {
	if run == nil {
		run = runServiceCommand
	}
	call := func(name string, args ...string) error { _, err := run(ctx, name, args...); return err }
	if r.Platform == "linux" {
		switch action {
		case "register":
			return call("/usr/bin/systemctl", "daemon-reload")
		case "start":
			// reset-failed is explicit operator intent, not an automatic loop.
			if err := call("/usr/bin/systemctl", "reset-failed", "teamx.service"); err != nil {
				return err
			}
			return call("/usr/bin/systemctl", "start", "teamx.service")
		case "enable", "disable", "stop":
			return call("/usr/bin/systemctl", action, "teamx.service")
		case "unregister":
			if err := call("/usr/bin/systemctl", "disable", "teamx.service"); err != nil {
				return err
			}
			if err := os.Remove(r.Unit); err != nil {
				return err
			}
			return call("/usr/bin/systemctl", "daemon-reload")
		}
	} else {
		switch action {
		case "register":
			return nil // start bootstraps; plist provides login startup.
		case "enable":
			return call("/bin/launchctl", "enable", r.domain()+"/com.teamx.server")
		case "disable":
			return call("/bin/launchctl", "disable", r.domain()+"/com.teamx.server")
		case "start":
			out, err := run(ctx, "/bin/launchctl", "print", r.domain()+"/com.teamx.server")
			if err != nil {
				return call("/bin/launchctl", "bootstrap", r.domain(), r.Unit)
			}
			if !bytes.Contains(out, []byte("state = running")) {
				return call("/bin/launchctl", "kickstart", r.domain()+"/com.teamx.server")
			}
			return nil
		case "stop":
			if _, err := run(ctx, "/bin/launchctl", "print", r.domain()+"/com.teamx.server"); err != nil {
				// A missing job is stopped; verify the GUI domain exists so a
				// permission or login-session failure cannot masquerade as absence.
				return call("/bin/launchctl", "print", r.domain())
			}
			return call("/bin/launchctl", "bootout", r.domain()+"/com.teamx.server")
		case "unregister":
			if err := call("/bin/launchctl", "disable", r.domain()+"/com.teamx.server"); err != nil {
				return err
			}
			return os.Remove(r.Unit)
		}
	}
	return fmt.Errorf("unsupported manager action %s", action)
}

func checkServiceUnit(r serviceRegistration) error {
	want, err := serviceTemplate(r)
	if err != nil {
		return err
	}
	info, err := os.Lstat(r.Unit)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("registered service unit is not a regular file")
	}
	got, err := os.ReadFile(r.Unit)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return errors.New("service unit differs from this installation; refusing to control an unknown job")
	}
	return nil
}

// Inspect proves owner authentication and persistent installation identity. A
// listening port or public health response alone never counts as ready.
func authenticatedServiceStatus(ctx context.Context, r serviceRegistration, catalogs ...*platforms.Catalog) (map[string]any, error) {
	endpoint, err := newServiceEndpoint(r)
	if err != nil {
		return nil, err
	}
	defer endpoint.close()
	if endpoint.config.Deployment.Mode == "multi-user" {
		status, err := endpoint.deploymentStatus(ctx)
		if err == nil {
			status["browser_url"] = serviceBrowserURL(endpoint.config)
		}
		return status, err
	}
	if err := endpoint.authenticate(ctx); err != nil {
		return nil, err
	}
	get := func(route string, result any) error { return endpoint.get(ctx, route, result) }
	status := map[string]any{}
	if err := get("/healthz", &status); err != nil {
		return nil, err
	}
	status["authenticated"] = true
	status["installation_id"] = r.InstallationID
	status["browser_url"] = serviceBrowserURL(endpoint.config)
	if len(catalogs) > 0 && catalogs[0] != nil {
		if caps := catalogs[0].DeploymentCapabilities(r.Platform); len(caps) > 0 {
			status["platform_capabilities"] = caps
		}
	}
	if status["status"] == "running" {
		var models struct {
			ServiceEpoch string `json:"service_epoch"`
			Members      []struct {
				AgentID     string `json:"agent_id"`
				OperationID string `json:"operation_id"`
			} `json:"members"`
			Operations []struct {
				ID        string `json:"id"`
				Status    string `json:"status"`
				Committed bool   `json:"committed"`
			} `json:"operations"`
		}
		if err := get("/v1/models", &models); err != nil {
			return nil, err
		}
		if models.ServiceEpoch == "" {
			return nil, errors.New("business recovery has not reported a service epoch")
		}
		status["ready"], status["service_epoch"] = true, models.ServiceEpoch
		status["member_count"], status["model_operations"] = len(models.Members), models.Operations
	}
	return status, nil
}

func waitServiceStatus(ctx context.Context, r serviceRegistration, catalogs ...*platforms.Catalog) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var last error
	for {
		status, err := authenticatedServiceStatus(ctx, r, catalogs...)
		if err == nil {
			return status, nil
		}
		var permanent *serviceStartupError
		if errors.As(err, &permanent) {
			return nil, fmt.Errorf("服务启动检查失败：%w", err)
		}
		last = err
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("authenticated startup check: %w: %v", ctx.Err(), last)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func decodeServiceJSON(r io.Reader, value any) error {
	return json.NewDecoder(io.LimitReader(r, 4<<20)).Decode(value)
}
