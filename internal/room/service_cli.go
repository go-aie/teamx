//go:build darwin || linux

package room

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/go-aie/teamx/internal/delivery"
)

func (app Application) runService(args []string, stdout, stderr io.Writer) error {
	return app.runServiceWithManager(args, stdout, stderr, nil)
}

func (app Application) runServiceWithManager(args []string, stdout, stderr io.Writer, runner serviceRunner) (resultErr error) {
	// Heartbeats and download/installer progress may write concurrently.
	stderr = &spaceLogWriter{output: stderr}
	if len(args) == 0 {
		_, err := io.WriteString(stdout, serviceCLIHelp)
		return err
	}
	if args[0] == "--help" || args[0] == "-h" {
		_, err := io.WriteString(stdout, serviceCLIHelp)
		return err
	}
	action := args[0]
	if (action == "__check-profile" || action == "__check-deployment") && len(args) == 3 {
		c, err := app.readDeployment(args[1], true, false)
		if err != nil {
			return err
		}
		if action == "__check-profile" && (!c.profile || c.profileExecution) {
			return errors.New("expected [profile] without profile.execution")
		}
		if action == "__check-deployment" && c.profile {
			return errors.New("expected legacy deployment settings")
		}
		if c.Deployment.Mode == "multi-user" && (args[2] != "srt" || runtime.GOOS != "linux" || !multiUserDevelopmentBuild(distributionVersion)) {
			return errors.New("managed users require a Linux development build and SRT execution")
		}
		_, err = fmt.Fprintln(stdout, "compatible")
		return err
	}
	if action == "__check-execution" && len(args) == 2 {
		r, err := loadServiceRegistration(args[1])
		if err != nil {
			return err
		}
		if err := app.checkServiceDeployment(r, r.Home); err != nil {
			return err
		}
		if err := checkServiceExecutionReferences(r); err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, "compatible")
		return err
	}
	if action == "__run" {
		return superviseService(args[1:], stdout, stderr)
	}
	switch action {
	case "install", "inspect", "start", "status", "stop", "restart", "enable", "disable", "backup", "restore", "upgrade", "uninstall", "logs", "prune":
	default:
		return fmt.Errorf("未知服务命令 %q；使用 teamx service --help 查看可用命令", action)
	}
	flags := flag.NewFlagSet("service "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { writeServiceCommandHelp(stdout, action, flags) }
	root := flags.String("server-root", "", "安装根目录；默认从当前 teamx 命令发现")
	home, account, archive, digest, backup, source, version := new(string), new(string), new(string), new(string), new(string), new(string), new(string)
	lines, follow := new(int), new(bool)
	execution := new(string)
	executionCompatibility := new(bool)
	var profile string
	var rollback bool
	if action == "inspect" {
		flags.BoolVar(executionCompatibility, "execution-compatibility", false, "按本程序所在发行包只读检查 SRT 执行身份和跟随 current 的模型回执，包含暂停和归档空间")
	}
	initialConfigPath := new(string)
	keepReleases, keepBackups := new(int), new(int)
	var initialConfig *serviceInitialConfig
	var srtEndpoints []string
	if action == "install" {
		flags.StringVar(initialConfigPath, "deployment-config", "", "首次安装的私有 TOML（0600），使用 [profile] 或旧 [deployment]，可附 [server] 访问设置")
		flags.StringVar(execution, "execution", "", "Agent 执行：native（默认）或 Linux amd64 srt")
		flags.Func("srt-endpoint", "SRT 精确端点 origin；重复指定回调及模型上游", func(value string) error { srtEndpoints = append(srtEndpoints, value); return nil })
		flags.StringVar(home, "home", "", "独立的私有配置与数据目录")
		if runtime.GOOS == "linux" {
			flags.StringVar(account, "user", "", "已存在的专用普通服务账号")
		}
	}
	if action == "install" || action == "upgrade" {
		flags.StringVar(archive, "archive", "", "本机 standard 或 opencsg .tar.gz；升级时可省略以联网下载")
		flags.StringVar(digest, "sha256", "", "归档 SHA-256；默认读取 FILE.sha256")
	}
	if action == "upgrade" {
		flags.Func("profile", "离线归档的目标包型 standard 或 opencsg；从旧 standard 迁移时必填", func(value string) error {
			if profile != "" || !delivery.HistoricalMigrationTarget(value) {
				return errors.New("请仅指定一次 standard 或 opencsg")
			}
			profile = value
			return nil
		})
		flags.StringVar(version, "version", "", "正式版本 vX.Y.Z；省略或 latest 使用最新稳定版")
	}
	if action == "backup" || action == "upgrade" || action == "restore" {
		flags.StringVar(backup, "backup-dir", "", "安装根和 home 外的新目录；升级默认自动生成")
	}
	if action == "restore" {
		flags.BoolVar(&rollback, "rollback-migration", false, "仅回退本次定向迁移，须先隔离写入并核对未决操作")
		flags.StringVar(source, "from", "", "同一实例、原路径的一致备份目录")
	}
	if action == "prune" {
		flags.StringVar(source, "from", "", "本次成功部署的升级前备份；仅登记过的备份参与自动清理")
		flags.IntVar(keepReleases, "keep-releases", 2, "成功程序版本保留数，至少 2；被引用版本额外保留")
		flags.IntVar(keepBackups, "keep-backups", 2, "成功部署备份保留数，至少 1；手工和失败部署备份不清理")
	}
	if action == "logs" {
		flags.IntVar(lines, "lines", 100, "显示最近多少行日志（1–10000）")
		flags.BoolVar(follow, "follow", false, "持续查看新日志，Ctrl-C 退出")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("多余的位置参数；使用 teamx service %s --help 查看示例", action)
	}
	if action == "install" {
		if err := validateServiceExecutionSelection(*execution, srtEndpoints); err != nil {
			return err
		}
	}
	if action == "prune" && (*keepReleases < 2 || *keepBackups < 1) {
		return errors.New("keep-releases must be at least 2 and keep-backups at least 1")
	}
	if action == "install" && *archive == "" {
		return errors.New("安装需要 --archive FILE；首次安装请运行官方 install.sh，已有安装请使用 teamx service upgrade")
	}
	if *initialConfigPath != "" {
		var err error
		initialConfig, err = app.readServiceInitialConfig(*initialConfigPath)
		if err != nil {
			return err
		}
		if initialConfig.mode == "multi-user" && *execution != "srt" {
			return errors.New("multi-user initial configuration requires --execution srt")
		}
	}
	if (action == "backup" || action == "restore") && *backup == "" {
		return errors.New("需要 --backup-dir DIR，使用安装根和 home 外尚不存在的目录；父目录须已存在")
	}
	if action == "restore" && *source == "" {
		return errors.New("恢复需要 --from DIR 和 --backup-dir DIR；使用 teamx service restore --help 查看示例")
	}
	if profile != "" && *archive == "" {
		return errors.New("--profile 需要 --archive 指定已校验的离线包")
	}
	if *archive != "" && *version != "" || *digest != "" && *archive == "" {
		return errors.New("--version 与 --archive 不能同时使用；--sha256 需要 --archive")
	}
	if *version != "" && *version != "latest" && !serviceStableVersion.MatchString(*version) {
		return errors.New("--version 需要 latest 或正式版本号，例如 v0.0.3")
	}
	if action == "logs" && (*lines < 1 || *lines > 10000) {
		return errors.New("--lines 必须为 1–10000")
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	defaultRoot, _, err := defaultServerDirectories(runtime.GOOS, userHome)
	if err != nil {
		return err
	}
	if *root == "" {
		*root = defaultRoot
		if executable, err := os.Executable(); err == nil {
			if installed := installedServiceRoot(executable); installed != "" {
				*root = installed
			}
		}
	}
	*root, err = resolveFutureDirectory(*root)
	if err != nil {
		return err
	}
	if action == "install" {
		if err := os.MkdirAll(*root, 0755); err != nil {
			return err
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	// A long-running log reader must not block lifecycle/upgrade commands.
	// Target inspection is read-only and can run inside the parent upgrade's
	// maintenance lock. The caller repeats it with the service stopped.
	if action != "logs" && !*executionCompatibility {
		lock, err := acquireServiceMaintenance(ctx, *root, action == "install" || action == "prune" || action == "upgrade" || action == "backup" || action == "restore", stderr)
		if err != nil {
			return fmt.Errorf("无法锁定安装根 %s；请核对 --server-root、部署账号及是否有其他维护命令运行。首次安装请运行官方 install.sh: %w", *root, err)
		}
		defer unlockDirectory(lock)
	}
	if (action == "install" || action == "upgrade") && *archive != "" {
		if *digest == "" {
			b, err := os.ReadFile(*archive + ".sha256")
			if err != nil {
				return fmt.Errorf("请保留归档旁的 .sha256 文件，或传 --sha256 HEX: %w", err)
			}
			fields := strings.Fields(string(b))
			if len(fields) == 0 {
				return errors.New("empty archive checksum sidecar")
			}
			*digest = fields[0]
		}
	}
	if action == "install" {
		if *home == "" {
			*home, err = selectedServerHome(*root, runtime.GOOS, userHome)
			if err != nil {
				return err
			}
		}
		*home, err = resolveFutureDirectory(*home)
		if err != nil {
			return err
		}
		if pathWithin(*root, *home) || pathWithin(*home, *root) {
			return errors.New("server-root and home must be separate, non-overlapping directories")
		}
		var r serviceRegistration
		existing := false
		if _, err := os.Stat(filepath.Join(*root, "service.json")); err == nil {
			existing = true
			r, err = loadServiceRegistration(*root)
			if err != nil {
				return err
			}
			if r.Home != *home || *account != "" && *account != r.User {
				return errors.New("installation is bound to a different home or account")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		} else {
			r, err = newServiceRegistration(*root, *home, *account)
			if err != nil {
				return err
			}
			if _, err := os.Stat(filepath.Join(*root, "installation.json")); errors.Is(err, os.ErrNotExist) {
				entries, err := os.ReadDir(*home)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
				if len(entries) != 0 {
					return errors.New("new installation requires a new home; importing an existing bundle/developer home is not supported")
				}
			}
		}
		if *execution != "" {
			if existing && (r.Execution != *execution && !(r.Execution == "" && *execution == "native") || !slices.Equal(r.SRTEndpoints, srtEndpoints)) {
				return errors.New("installation execution selection cannot be changed by reinstall")
			}
			r.Execution, r.SRTEndpoints = *execution, srtEndpoints
		}
		configPath := filepath.Join(r.Home, "config.toml")
		current, err := app.readDeployment(configPath, false, false)
		if err != nil {
			return err
		}
		if err := checkDeploymentRootForUID(current, uint32(r.UID)); err != nil {
			return err
		}
		if current.file == nil {
			if err := requireFreshServiceHome(r.Home); err != nil {
				return err
			}
		}
		if current.profileExecution {
			return errors.New("profile.execution cannot override installed execution")
		}
		release, err := publishServiceArchive(*root, *archive, *digest)
		if err != nil {
			return err
		}
		if selected, err := filepath.EvalSymlinks(filepath.Join(*root, "current")); err == nil && selected != release {
			return errors.New("已安装其他版本；尚未切换版本或停止服务。请使用 teamx service upgrade，或查看 teamx service upgrade --help")
		}
		applyExecution, err := prepareServiceExecution(r, release)
		if err != nil {
			return err
		}
		manifest, err := delivery.Read(release)
		if err != nil {
			return err
		}
		composition := manifest.Identity()
		// The installer may have more providers than the target. Older packages
		// have fixed supply and only support the profile form of this check.
		if current.file != nil && (current.profile || composition.SchemaVersion == 2) {
			if err := checkTargetProfile(ctx, release, configPath, r.Execution, current.profile); err != nil {
				return err
			}
		} else if initialConfig != nil && (initialConfig.section == "profile" || composition.SchemaVersion == 2) {
			if err := checkTargetProfile(ctx, release, *initialConfigPath, r.Execution, initialConfig.section == "profile"); err != nil {
				return err
			}
		}
		r.Profile, r.Composition = manifest.Profile, &composition
		if err := selectServiceRelease(*root, release); err != nil {
			return err
		}
		if err := os.MkdirAll(r.Home, 0700); err != nil {
			return err
		}
		layout := serverLayout{Root: *root, Home: r.Home, Release: release}
		if err := registerServerInstallation(layout); err != nil {
			return err
		}
		var i serverInstallation
		if err := readSnapshot(filepath.Join(*root, "installation.json"), &i, 16<<10); err != nil {
			return err
		}
		r.InstallationID = i.InstanceID
		if err := os.Chmod(filepath.Join(*root, "installation.json"), 0644); err != nil {
			return err
		}
		if err := writeServiceRegistration(r); err != nil {
			return err
		}
		if err := initializeServiceHome(ctx, r, release, initialConfig, applyExecution); err != nil {
			if initialConfig != nil {
				return err
			}
			// A repeated install may encounter the live Server's home lock.
			// Attach only after checking the exact registered unit and identity.
			if checkServiceUnit(r) == nil {
				if status, statusErr := authenticatedServiceStatus(ctx, r, app.Platforms); statusErr == nil {
					return app.writeServiceInstallResult(r, status, stdout, stderr)
				}
			}
			return err
		}
		if _, err := serviceDataRoot(r); err != nil {
			return err
		}
		unit, err := serviceTemplate(r)
		if err != nil {
			return err
		}
		if info, err := os.Lstat(r.Unit); err == nil && !info.Mode().IsRegular() {
			return errors.New("existing service unit is not a regular file")
		}
		if got, err := os.ReadFile(r.Unit); err == nil && !bytes.Equal(got, unit) {
			return errors.New("service name is already registered to a different unit; refusing to overwrite")
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(r.Unit), 0755); err != nil {
			return err
		}
		if r.LogRoot != "" {
			if err := os.MkdirAll(r.LogRoot, 0700); err != nil {
				return err
			}
		}
		if err := writeServiceFile(r.Unit, unit, 0644); err != nil {
			return err
		}
		if err := checkServicePort(ctx, r, false); err != nil {
			return err
		}
		if err := serviceManager(ctx, runner, r, "register"); err != nil {
			return err
		}
		if err := serviceManager(ctx, runner, r, "enable"); err != nil {
			return err
		}
		if err := serviceManager(ctx, runner, r, "start"); err != nil {
			return err
		}
		status, err := waitServiceStatus(ctx, r, app.Platforms)
		if err != nil {
			_ = serviceManager(context.Background(), runner, r, "stop")
			return err
		}
		return app.writeServiceInstallResult(r, status, stdout, stderr)
	}
	r, err := loadServiceRegistration(*root)
	if err != nil {
		return fmt.Errorf("无法读取安装登记（%s）；首次安装请运行官方 install.sh，已有安装请核对 --server-root 和部署账号: %w", *root, err)
	}
	if action == "upgrade" || action == "start" || action == "restart" || *executionCompatibility {
		if err := app.checkServiceDeployment(r, r.Home); err != nil {
			return err
		}
	}
	if action == "inspect" {
		if *executionCompatibility {
			inventory, err := serviceExecutionDependencies(r)
			if err != nil {
				return err
			}
			report := serviceCompatibilityReport{Registration: r, Inventory: inventory}
			if historicalStandard(delivery.Manifest{Profile: recordedServiceProfile(r.Profile), Composition: r.Composition}) {
				current, err := serviceCurrentManifest(r.Root)
				if err != nil {
					return err
				}
				if !historicalStandard(current) {
					return errors.New("historical standard registration and current release differ")
				}
				if app.Platforms == nil {
					return errors.New("target platform catalog unavailable")
				}
				report.Platforms, err = checkMigrationSpaces(r, app.Platforms)
				if err != nil {
					return err
				}
			}
			return writeJSON(stdout, report)
		}
		// The bootstrap installer must not infer today's products from the
		// historical composition.default flag.
		online := ""
		if m, err := serviceCurrentManifest(r.Root); err == nil && m.Profile == recordedServiceProfile(r.Profile) && m.OnlineUpgrade() && checkManagedComposition(r.Root, m) == nil {
			online = m.Profile
		}
		return writeJSON(stdout, struct {
			serviceRegistration
			OnlineProfile string `json:"online_profile"`
		}{r, online})
	}
	if action == "logs" {
		return writeServiceLogs(ctx, r, *lines, *follow, stdout, stderr)
	}
	if err := checkServiceUnit(r); err != nil {
		return err
	}
	manager := func(action string) error { return serviceManager(ctx, runner, r, action) }
	switch action {
	case "prune":
		status, err := authenticatedServiceStatus(ctx, r, app.Platforms)
		if err != nil {
			return fmt.Errorf("清理前服务认证检查失败；未清理: %w", err)
		}
		if status["authenticated"] != true || status["ready"] != true {
			return errors.New("服务尚未就绪；未清理")
		}
		if *source != "" {
			*source, err = resolveFutureDirectory(*source)
			if err != nil {
				return err
			}
		}
		result, err := pruneServiceDeploymentContext(ctx, r, *source, *keepReleases, *keepBackups)
		if err != nil {
			return err
		}
		return writeJSON(stdout, result)
	case "status":
		managerState, managerErr := serviceManagerState(ctx, r)
		status, err := authenticatedServiceStatus(ctx, r, app.Platforms)
		if err != nil {
			status = map[string]any{"authenticated": false, "ready": false, "detail": err.Error(), "installation_id": r.InstallationID}
		}
		status["manager"] = managerState
		if managerErr != nil {
			status["manager_error"] = managerErr.Error()
		}
		return writeJSON(stdout, status)
	case "enable", "disable":
		return manager(action)
	case "start", "restart":
		if err := checkServicePort(ctx, r, true); err != nil {
			return err
		}
		if action == "restart" {
			if err := manager("stop"); err != nil {
				return err
			}
			release, err := acquireStoppedHome(ctx, r)
			if err != nil {
				return err
			}
			release()
			if err := checkServicePort(ctx, r, false); err != nil {
				return err
			}
		}
		if err := manager("start"); err != nil {
			return err
		}
		status, err := waitServiceStatus(ctx, r, app.Platforms)
		if err != nil {
			_ = manager("stop")
			return err
		}
		return writeJSON(stdout, status)
	case "stop", "uninstall", "backup", "upgrade", "restore":
		// Validate all input material before taking a working service down.
		var next string
		var migration *serviceMigration
		checkTarget := func() error {
			c, err := app.readDeployment(filepath.Join(r.Home, "config.toml"), true, false)
			if err != nil {
				return err
			}
			if err := checkDeploymentRootForUID(c, uint32(r.UID)); err != nil {
				return err
			}
			if c.profile || r.Composition != nil && r.Composition.SchemaVersion == 2 {
				if err := checkTargetProfile(ctx, next, c.path, r.Execution, c.profile); err != nil {
					return err
				}
			}
			if migration != nil {
				return migration.preflight(ctx)
			}
			return checkUpgradeExecution(ctx, r, next)
		}
		var applyNextExecution func() error
		stopped, backedUp, selected := false, false, false
		defer func() {
			if resultErr == nil || action == "stop" || action == "uninstall" {
				return
			}
			state := "尚未停止服务或切换版本"
			if stopped {
				state = "服务已请求停止，尚未切换版本"
			}
			if selected {
				state = "版本/数据已切换；请先检查日志和服务状态，保留一致备份"
			}
			fmt.Fprintln(stderr, state+"。")
			if backedUp {
				command := serviceRestoreCommand(r, *backup)
				if migration != nil && selected {
					command += " --rollback-migration"
					fmt.Fprintln(stderr, "回退前请先隔离写入，核对未决操作；回退会另存当前状态。")
				}
				fmt.Fprintf(stderr, "一致备份：%s\n恢复命令：%s\n", *backup, command)
			}
			fmt.Fprintf(stderr, "查看状态：%s\n查看日志：%s\n", serviceDisplayCommand(r, "status"), serviceDisplayCommand(r, "logs"))
			if stopped && !selected {
				fmt.Fprintf(stderr, "核对原因后启动原版本：%s\n", serviceDisplayCommand(r, "start"))
			}
		}()
		if action == "upgrade" || action == "restore" {
			if err := checkServicePort(ctx, r, true); err != nil {
				return err
			}
		}
		if *backup != "" {
			*backup, err = resolveFutureDirectory(*backup)
			if err != nil {
				return err
			}
		}
		if *source != "" {
			*source, err = resolveFutureDirectory(*source)
			if err != nil {
				return err
			}
		}
		if action == "restore" {
			if _, err := app.verifyServiceRecovery(ctx, *source, r, rollback); err != nil {
				return err
			}
		}
		if action != "stop" && action != "uninstall" {
			if _, err := serviceDataRoot(r); err != nil {
				return err
			}
			if *backup != "" {
				if err := validateServiceBackupDestination(r, *backup); err != nil {
					return err
				}
			}
		}
		if action == "upgrade" {
			err = serviceOperationStep(stderr, "校验并准备升级包（服务继续运行）", func() error {
				if *archive == "" {
					next, err = prepareServiceOnlineUpgrade(ctx, r, *version, stderr, officialServiceReleases())
				} else {
					fmt.Fprintln(stderr, "正在校验离线升级包…")
					next, err = publishServiceArchiveForProfile(*root, *archive, *digest, profile)
					if err == nil && profile != "" && historicalStandard(delivery.Manifest{Profile: recordedServiceProfile(r.Profile), Composition: r.Composition}) {
						name, err := serviceCurrentName(r.Root)
						if err != nil {
							return err
						}
						target, err := installedServiceProgram(r.Root, filepath.Base(next))
						if err != nil {
							return err
						}
						migration = &serviceMigration{Before: r, Source: name, Target: target}
					}
					if err == nil {
						if current, linkErr := filepath.EvalSymlinks(filepath.Join(r.Root, "current")); linkErr == nil && current == next {
							fmt.Fprintln(stderr, "已选用同一归档，无需升级；未停止服务。")
							next = ""
						}
					}
				}
				return err
			})
			if err != nil {
				return err
			}
			if next == "" {
				return nil
			}
			if err := serviceOperationStep(stderr, "准备执行环境（服务继续运行）", func() error {
				if err := checkTarget(); err != nil {
					return err
				}
				applyNextExecution, err = prepareServiceExecution(r, next)
				return err
			}); err != nil {
				return err
			}
			if *backup == "" {
				*backup, err = defaultServiceUpgradeBackup(r)
				if err != nil {
					return err
				}
			}
			if err := validateServiceBackupDestination(r, *backup); err != nil {
				return err
			}
			fmt.Fprintf(stderr, "升级包已就绪。即将停服并备份至：%s\n", *backup)
		}
		if action == "upgrade" || action == "restore" {
			// Downloads and validation may take time; check again before stop.
			if err := checkServicePort(ctx, r, true); err != nil {
				return err
			}
		}
		if action == "upgrade" || action == "backup" || action == "restore" {
			if err := serviceOperationStep(stderr, "登记备份程序归档（服务继续运行）", func() error {
				_, err := prepareServiceBackupPrograms(ctx, r, *backup)
				return err
			}); err != nil {
				return err
			}
		}
		downtimeStarted := time.Now()
		defer func() {
			fmt.Fprintf(stderr, "[service] 停服流程耗时（含备份、切换及启动检查）：%.2fs\n", time.Since(downtimeStarted).Seconds())
		}()
		stopped = true
		if err := serviceOperationStep(stderr, "停止服务", func() error { return manager("stop") }); err != nil {
			return err
		}
		acquire := acquireStoppedService
		if action == "stop" || action == "uninstall" {
			acquire = acquireStoppedHome
		}
		var release func()
		err = serviceOperationStep(stderr, "等待服务退出并锁定数据", func() error {
			var lockErr error
			release, lockErr = acquire(ctx, r)
			return lockErr
		})
		if err != nil {
			return err
		}
		defer func() {
			if release != nil {
				release()
			}
		}()
		if action == "uninstall" {
			return manager("unregister")
		}
		if action == "stop" {
			return nil
		}
		if action == "upgrade" || action == "restore" {
			if err := checkServicePort(ctx, r, false); err != nil {
				return err
			}
		}
		var checkApplications func() error
		if action == "upgrade" {
			checkApplications, err = preserveServiceApplications(r)
			if err != nil {
				return err
			}
		}
		backupRegistration := r
		if rollback {
			// A crash can leave current on the target with the old registration.
			// Snapshot the actual selected program and preserve the original
			// on-disk registration in the data archive before recovering it.
			m, err := loadServiceMigration(r)
			if err != nil {
				return err
			}
			backupRegistration = m.after()
		}
		if err := createServiceArchiveBackup(ctx, backupRegistration, *backup, stderr); err != nil {
			return fmt.Errorf("service remains stopped; backup: %w", err)
		}
		backedUp = true
		if action == "backup" {
			return writeJSON(stdout, map[string]string{"backup": *backup, "state": "stopped"})
		}
		if action == "restore" {
			selected = true // Restore may partially replace data before returning an error.
			if err := app.restoreServiceRecovery(ctx, r, *source, rollback); err != nil {
				return fmt.Errorf("service remains stopped; restore: %w", err)
			}
		} else {
			if err := checkServicePort(ctx, r, false); err != nil {
				return err
			}

			if err := serviceOperationStep(stderr, "配置执行环境并切换版本", func() error {
				if err := checkTarget(); err != nil {
					return err
				}
				if migration != nil {
					if err := migration.selectTarget(ctx, *backup); err != nil {
						name, linkErr := serviceCurrentName(r.Root)
						selected = linkErr != nil || name != migration.Source
						return err
					}
					selected = true
					return applyNextExecution()
				}
				selected = true // Configuration and release switching can partially succeed.
				if err := applyNextExecution(); err != nil {
					return err
				}
				return selectServiceRelease(r.Root, next)
			}); err != nil {
				return err
			}
		}
		selected = true
		if migration != nil {
			r = migration.after()
		}
		if rollback {
			r, err = loadServiceRegistration(*root)
			if err != nil {
				return err
			}
		}
		release()
		release = nil
		if err := checkServicePort(ctx, r, false); err != nil {
			return err
		}
		if err := serviceOperationStep(stderr, "启动服务", func() error { return manager("start") }); err != nil {
			return fmt.Errorf("backup preserved at %s; startup: %w", *backup, err)
		}
		var status map[string]any
		err = serviceOperationStep(stderr, "等待认证控制面就绪", func() error {
			var statusErr error
			status, statusErr = waitServiceStatus(ctx, r, app.Platforms)
			return statusErr
		})
		if err != nil {
			_ = manager("stop")
			return fmt.Errorf("新版已选用，服务启动失败并已停止；备份保留在 %s: %w", *backup, err)
		}
		if migration != nil {
			if err := checkMigrationSelection(r, migration.Target.Release); err != nil {
				return err
			}
		}
		if rollback {
			m, err := loadServiceMigration(r)
			if err != nil {
				return err
			}
			if err := checkMigrationSelection(m.Before, m.Source); err != nil {
				return err
			}
		}
		if checkApplications != nil {
			if err := serviceOperationStep(stderr, "核对服务应用保留", checkApplications); err != nil {
				return fmt.Errorf("升级配置核对失败；备份保留在 %s: %w", *backup, err)
			}
		}
		status["backup"] = *backup
		status["agent_acceptance"] = "not_run"
		status["recovery_review"] = "Re-login and inspect model operations and member sessions; retry interrupted targets explicitly. No validation or platform action was replayed by the deployment command."
		fmt.Fprintf(stderr, "TeamX %s后控制面已就绪。备份：%s\n尚未验收 Agent 执行。请用测试账号验证新私信回复及工具调用，并单独核对原会话续接与未决操作。\n", map[string]string{"upgrade": "升级", "restore": "恢复"}[action], *backup)
		return writeJSON(stdout, status)
	}
	return ErrRequest
}

// launchd starts one bounded supervisor. A persistent configuration error uses
// at most five attempts per registration, then requires an explicit start.
// KeepAlive is false, so bootout/stop cannot be undone by the supervisor.
func superviseService(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("service __run", flag.ContinueOnError)
	root := flags.String("server-root", "", "installation root")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *root == "" || runtime.GOOS != "darwin" {
		return ErrRequest
	}
	r, err := loadServiceRegistration(*root)
	if err != nil {
		return err
	}
	log := &serviceLog{path: filepath.Join(r.LogRoot, "server.log"), limit: 10 << 20, keep: 5}
	stdout, stderr = log, log
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	for attempt := 0; attempt < 5; attempt++ {
		cmd := exec.Command(filepath.Join(r.Root, "current/bin/teamx"), "serve", "--server-root", r.Root, "--home", r.Home)
		cmd.Env, cmd.Stdout, cmd.Stderr = serviceEnvironment(r), stdout, stderr
		if err := cmd.Start(); err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-ctx.Done():
			_ = cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-done:
				return nil
			case <-time.After(40 * time.Second):
				_ = cmd.Process.Kill()
				<-done
				return errors.New("server exceeded shutdown budget")
			}
		case err := <-done:
			if err == nil {
				return nil
			}
			fmt.Fprintf(stderr, "Server exited (%d/5): %v\n", attempt+1, err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(10 * time.Second):
		}
	}
	return errors.New("service restart budget exhausted; inspect logs and explicitly start")
}
