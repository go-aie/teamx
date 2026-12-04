package gitlab

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"github.com/go-aie/teamx/internal/workspace"
	workspacegit "github.com/go-aie/teamx/internal/workspace/git"
)

func workspaceApplication() *platforms.WorkspaceApplication {
	return &platforms.WorkspaceApplication{Kind: "git", Normalize: normalizeWorkspace, MemberEnvironment: func(env map[string]string) map[string]string {
		env = maps.Clone(env)
		delete(env, "GIT_ASKPASS")
		delete(env, "TEAMX_GITLAB_TOOLS")
		delete(env, "GIT_TERMINAL_PROMPT")
		return env
	}, ManagedGit: managedGit, Prepare: prepareWorkspace, Execute: executeWorkspace, RepositoryScope: repositoryScope,
		Repository: func(run platform.Execute, s workspace.Source, b *platform.ProjectBinding) workspace.Repository {
			cloneURL := s.URL
			if b != nil {
				cloneURL = b.URL + "/" + b.Project + ".git"
			}
			return workspacegit.Adapter{Source: s, CloneURL: cloneURL, Run: workspace.Execute(run)}
		},
		Verify: func(ctx context.Context, h platforms.WorkspaceHost, q platforms.WorkspaceRequest) (platforms.WorkspaceVerification, error) {
			id, err := h.VerifyProject(ctx, q.Binding.Project)
			if err != nil || id <= 0 {
				return platforms.WorkspaceVerification{}, h.Request
			}
			return platforms.WorkspaceVerification{ProjectID: id}, nil
		},
		Askpass: func(ctx context.Context, path, prompt string, env func(string) string) (string, error) {
			b, err := gitlab.ReadWorkspaceBinding(path)
			if err != nil {
				return "", err
			}
			return gitlab.Askpass(ctx, b, prompt, env, nil)
		},
	}
}

func prepareWorkspace(ctx context.Context, host platforms.WorkspaceHost, q platforms.WorkspaceRequest) (workspace.Access, error) {
	result := workspace.Access{Env: map[string]string{}}
	b := &q.Binding
	{
		ref := gitlab.Binding{Version: 1, RoomID: q.Owner.RoomID, RoomInstance: q.Owner.RoomInstance, URL: b.URL, Project: b.Project}
		if b.PlatformID == "" || host.Account.Generation != b.PlatformGeneration {
			return result, host.Conflict
		}
		ref.PlatformID, ref.PlatformGeneration, ref.ProjectID = b.PlatformID, b.PlatformGeneration, b.ProjectID

		tools := "resources/platforms/gitlab"
		if b.PlatformID != "" {
			tools = filepath.ToSlash(filepath.Join("resources", "platforms", "gitlab-platforms", b.PlatformID, b.PlatformGeneration))
		}
		if q.ToolsVersion > 0 {
			tools += "/git-only"
		}
		path, err := host.Directory(tools)
		if err != nil {
			return result, err
		}

		prepare := gitlab.Prepare
		if q.ToolsVersion > 0 {
			prepare = gitlab.PrepareGit
		}
		workspaceRead := nativeRead(host.Read)
		prepared, err := prepare(ctx, path, ref, q.Initial, host.Write, workspaceRead)
		if err != nil {
			return result, err
		}
		result.Env, result.Instructions = prepared.Env, prepared.Instructions
		// Frozen Room resources retain their original bytes. Update only the
		// supplied Agent guidance; this does not require a resource migration.
		result.Instructions = strings.ReplaceAll(result.Instructions, "tools run gitlab", "tools run ENTRY")
		result.Instructions = strings.ReplaceAll(result.Instructions, "tools skill gitlab", "tools skill ENTRY")
		result.Instructions += "\nENTRY 使用 tools list 返回的准确平台入口，不使用平台类型别名。\n"
		result.ResourceDir = path
		var userName, userEmail string
		result.Author = func(ctx context.Context) (string, string, error) {
			if userName == "" {
				var err error
				userName, userEmail, err = gitlab.User(ctx, workspaceRead)
				if err != nil {
					return "", "", err
				}
			}
			return userName, userEmail, nil
		}
	}
	if host.Account.Authorization.CredentialID != "" {
		result.Instructions += "\nOAuth 仓库网络操作使用 \"$TEAMX_CLI\" workspace-git fetch|push|ls-remote [分支或引用]，由服务限定当前仓库并管理短期凭据。不要使用普通 git fetch/push 的 askpass；本地 diff/commit 继续用 git。需要 write_repository 授权；每次最多运行 5 分钟，中断后先核对远端结果。\n"
	}
	return result, nil
}

func repositoryScope(a registry.Account) error {
	if a.Authorization.CredentialID != "" && !strings.Contains(" "+a.Authorization.Scopes+" ", " write_repository ") {
		return fmt.Errorf("Git over HTTPS requires explicit write_repository authorization; import an application with api and write_repository and log in again")
	}
	return nil
}

func executeWorkspace(ctx context.Context, h platforms.WorkspaceHost, dir string, env map[string]string, executable string, args ...string) (out []byte, err error) {
	env = maps.Clone(env)
	if env == nil {
		env = map[string]string{}
	}
	delete(env, "TEAMX_PLATFORM_TOKEN")
	if !workspacegit.NetworkCommand(executable, args) {
		out, err = h.Run(ctx, dir, env, executable, args...)
		if e := h.Check(); e != nil {
			return nil, e
		}
		return out, err
	}
	if e := repositoryScope(h.Account); e != nil {
		return nil, fmt.Errorf("%w: %s", h.Request, e)
	}
	useCtx, credential, finish, e := h.Acquire(ctx, 5*time.Minute)
	if e != nil {
		return nil, e
	}
	defer func() {
		if e := finish(); e != nil {
			out = nil
			err = e
		}
	}()
	env["TEAMX_PLATFORM_TOKEN"] = credential.Token.Reveal()
	return h.Run(useCtx, dir, env, executable, args...)
}

func managedGit(q platforms.WorkspaceRequest, roomDir, cli string, args []string) (tool.Process, error) {
	tools := filepath.Join("resources", "platforms", "gitlab-platforms", q.Binding.PlatformID, q.Binding.PlatformGeneration)
	if q.ToolsVersion > 0 {
		tools = filepath.Join(tools, "git-only")
	}
	return tool.Process{Definition: tool.Definition{Name: "workspace-git", Executable: "git", Environment: map[string]string{"TEAMX_PLATFORM_TOKEN": "token", "TEAMX_GITLAB_TOOLS": "tools", "GIT_ASKPASS": "askpass", "GIT_TERMINAL_PROMPT": "no_prompt"}},
		Values: map[string]string{"token": "", "tools": filepath.Join(roomDir, tools), "askpass": cli, "no_prompt": "0"},
		Args:   append([]string{"-c", "credential.helper=", "-c", "http.followRedirects=false", args[0], q.Binding.URL + "/" + q.Binding.Project + ".git"}, args[1:]...),
	}, nil
}
