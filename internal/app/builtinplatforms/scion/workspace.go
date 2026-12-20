package scion

import (
	"context"
	"fmt"
	"github.com/go-aie/teamx/internal/platform/notification"
	scionconfig "github.com/go-aie/teamx/internal/workspace/scion/config"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
	"github.com/go-aie/teamx/internal/workspace"
	workspacescion "github.com/go-aie/teamx/internal/workspace/scion"
)

func workspaceApplication() *platforms.WorkspaceApplication {
	return &platforms.WorkspaceApplication{
		InstructionPrefix: "当前 Workspace 是原生 Scion 工作副本。",
		Normalize:         normalizeWorkspace,
		Kind:              "scion", TrackCall: true, Isolated: true,
		Repository: func(run platform.Execute, s workspace.Source, _ *platform.ProjectBinding) workspace.Repository {
			return workspacescion.Adapter{Source: s, Run: workspace.Execute(run)}
		},
		Verify: func(ctx context.Context, h platforms.WorkspaceHost, q platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
			baseline, err := scion.InspectRepository(ctx, h.Run, q.Binding.Project, q.Source.Branch)
			if err != nil {
				return platforms.WorkspaceVerification{}, err
			}
			return platforms.WorkspaceVerification{Branch: baseline.Branch, Changeset: baseline.Changeset}, nil
		},
		Prepare: func(ctx context.Context, h platforms.WorkspaceHost, q platforms.WorkspaceRequest) (workspace.Access, error) {
			if q.Initial {
				branch, err := scion.VerifyRepository(ctx, h.Run, q.Binding.Project, q.Source.Branch)
				if err != nil {
					return workspace.Access{}, err
				}
				if branch != q.Source.Branch {
					return workspace.Access{}, h.Conflict
				}
			}
			return workspace.Access{Env: map[string]string{}, Instructions: "当前 Workspace 是原生 Scion 工作副本。不要用 git 探测工作区，它可能命中外层仓库。查状态用 \"$TEAMX_CLI\" tools run ENTRY status（替换为已绑定入口），无需搜索环境变量或 .scion 配置。复用已知的准确平台入口；缺少入口时才运行 tools list。显式 code_policy 协作直接读取 tools skill ENTRY --topic managed-code，普通 Room 使用 tools skill ENTRY；已读指导可复用。日常命令使用成员显式启用的 Scion 平台。提交时显式提供 --author 'Name <email>'；提交作者与平台操作账号分别核对。"}, nil
		},
		Execute: executeWorkspace,
	}
}

func executeWorkspace(ctx context.Context, host platforms.WorkspaceHost, dir string, _ map[string]string, _ string, args ...string) ([]byte, error) {
	return runWorkspace(ctx, host, dir, nil, args...)
}

func runWorkspace(ctx context.Context, host platforms.WorkspaceHost, dir string, verified *operationVerification, args ...string) ([]byte, error) {
	root := ""
	if host.Environment.RequireIsolation {
		root = host.Environment.TempRoot
		if root == "" || host.RunCommand == nil {
			return nil, tool.ErrIsolation
		}
	}
	private, err := platform.PrivateTemp(root, "teamx-scion-workspace-")
	if err != nil {
		return nil, host.Invalid
	}
	defer os.RemoveAll(private)
	profile := host.Account.CLIProfile
	if profile == nil {
		return nil, host.Identity
	}
	execution, err := host.Runtime.Program(host.Environment, profile)
	if err != nil {
		return nil, err
	}
	path, err := scion.Snapshot(host.Environment.DataRoot, host.Account.URL, *profile, private)
	if err != nil {
		return nil, err
	}
	env := map[string]string{"HOME": private, "XDG_CONFIG_HOME": private, "XDG_CACHE_HOME": private, "TMPDIR": private, "SCION_ENDPOINT": host.Account.URL, "SCION_HUB": host.Account.URL, "SCION_CREDENTIALS_FILE": path, "SCION_CREDENTIALS": "file", "SCION_NO_DAEMON": "1", "SCION_CONFIG_FILE": filepath.Join(private, "config.json")}
	values := scion.ProgramValues(host.Account.URL, path, execution)
	for _, key := range []string{"SCION_TLS_CA_FILE", "TEAMX_SCION_ISOLATED"} {
		if value := values[execution.Environment[key]]; value != "" {
			env[key] = value
		}
	}
	// Override every inherited allowlisted key, including absent keys, with
	// the service-captured inputs. Agent/process environment changes cannot
	// select another native binary or proxy midway through preparation.
	for _, key := range []string{"PATH", "LANG", "LC_ALL", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy", "TEAMX_SCN_BIN"} {
		env[key] = workspaceEnvironmentValue(execution.ProcessEnvironment, key)
	}
	for _, dep := range execution.Dependencies {
		env[dep.OverrideEnvironment] = workspaceEnvironmentValue(execution.ProcessEnvironment, dep.OverrideEnvironment)
	}
	if !tool.ExecutableAvailable(execution.Executable) || !tool.DependenciesAvailable(execution) {
		return nil, fmt.Errorf("cli_unavailable: %w", exec.ErrNotFound)
	}
	run := host.Run
	if host.Environment.RequireIsolation {
		if execution.Execute == nil {
			return nil, tool.ErrIsolation
		}
		run = func(ctx context.Context, _ string, env map[string]string, _ string, args ...string) ([]byte, error) {
			cwd := private
			verification := len(args) == 1 && args[0] == "--version" || len(args) > 1 && args[0] == "--json" && args[1] == "whoami"
			if dir != "" && !verification {
				cwd = dir
			}
			return host.RunCommand(ctx, execution, cwd, env, args...)
		}
	}
	if err := verified.check(ctx, host.Account, execution, path, func() error {
		// Track version/identity processes as well as clone. All commands see the
		// same pinned credentials; a profile replaced mid-call cannot switch users.
		var verificationErr error
		validation := scion.VerifyWithRun(ctx, host.Account.URL, *host.Account.CLIProfile, path, execution, func(ctx context.Context, args ...string) ([]byte, error) {
			out, err := run(ctx, dir, env, execution.Executable, args...)
			if err != nil {
				verificationErr = err
			}
			return out, err
		})
		// The profile deadline is shorter than the enclosing workspace call.
		// A killed process alone cannot distinguish timeout from a CLI exit.
		switch validation.ErrorCode {
		case "timeout":
			return context.DeadlineExceeded
		case "cancelled":
			return context.Canceled
		case "credential_rejected":
			return platform.ErrCredential
		}
		if verificationErr != nil {
			return verificationErr
		}
		if validation.Status != "valid" || validation.Account != host.Account.Identity {
			return host.Identity
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if verified != nil {
		if err := host.Check(); err != nil {
			return nil, err
		}
	}
	if err := scion.ValidateArguments(host.Account.URL, args); err != nil {
		return nil, err
	}
	out, err := run(ctx, dir, env, execution.Executable, args...)
	if checkErr := host.Check(); checkErr != nil {
		return nil, checkErr
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

func workspaceEnvironmentValue(env []string, key string) string {
	if env == nil {
		return os.Getenv(key)
	}
	for _, entry := range env {
		if v, ok := strings.CutPrefix(entry, key+"="); ok {
			return v
		}
	}
	return ""
}

func normalizeWorkspace(source workspace.Source, binding *platform.ProjectBinding, suggestion bool) (workspace.Source, *platform.ProjectBinding, error) {
	source, err := scionconfig.Normalize(source)
	if err != nil {
		return source, nil, notification.ErrRequest
	}
	if binding == nil {
		return source, nil, fmt.Errorf("%w: Scion requires a platform connection", notification.ErrRequest)
	}
	b := *binding
	u, err := url.Parse(b.URL)
	repo, _ := url.Parse(source.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || len(b.URL) > 4096 || strings.IndexFunc(b.URL, unicode.IsSpace) >= 0 || strings.IndexFunc(b.URL, unicode.IsControl) >= 0 {
		return source, nil, notification.ErrRequest
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(u.Path, "/")
	if u.Path != "" || b.Provider != "scion" || !validBindingProject(b.Project) || repo.Scheme+"://"+repo.Host != u.String() || strings.TrimPrefix(repo.Path, "/") != b.Project || b.ProjectID != 0 {
		return source, nil, fmt.Errorf("%w: Scion repository and binding must match", notification.ErrRequest)
	}
	b.URL = u.String()
	if !tool.OpaqueID(b.PlatformID) || b.PlatformGeneration != "" && !tool.OpaqueID(b.PlatformGeneration) || !suggestion && (b.PlatformGeneration == "" || source.Branch == "") {
		return source, nil, notification.ErrRequest
	}
	return source, &b, nil
}
func validBindingProject(value string) bool {
	if value == "" || len(value) > 2048 {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return false
			}
		}
	}
	return true
}
