package srt

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/execution/command"
)

//go:embed command_supervisor.mjs
var commandSupervisor string

// Commands binds the current deployment, independently of retained DSH factories.
func (f *Factory) Commands(user, space, root, helper string) command.Run {
	return f.commands(user, space, root, helper, "")
}

// WorkspaceCommands binds one frozen, host-admitted member directory. It does
// not grant its parent, siblings or the Space root.
func (f *Factory) WorkspaceCommands(user, space, root, helper, workspace string) command.Run {
	return f.commands(user, space, root, helper, workspace)
}

func (f *Factory) commands(user, space, root, helper, workspace string) command.Run {
	return func(ctx context.Context, r command.Request) command.Result {
		bad := command.Result{ExitCode: -1, Failure: "isolation_policy", Settled: true}
		if user == "" || space == "" || ctx.Err() != nil {
			return bad
		}
		if _, err := f.runtimeIdentity(); err != nil {
			return bad
		}
		p, err := f.workspaceCommandPolicy(root, helper, workspace, r)
		if err != nil {
			return bad
		}
		temp, err := supervisorDirectory()
		if err != nil {
			return bad
		}
		defer os.RemoveAll(temp)
		p.Filesystem.AllowRead = append(p.Filesystem.AllowRead, temp)
		p.Filesystem.DenyWrite = append(p.Filesystem.DenyWrite, temp)
		policy, err := json.Marshal(p)
		if err != nil {
			return bad
		}
		env, err := f.commandEnvironment(r.Environment)
		if err != nil {
			return bad
		}
		recoveryRoot := ""
		if command.Observed(ctx) {
			recoveryRoot = root
		}
		return command.RunSupervised(ctx, command.Launch{RecoveryRoot: recoveryRoot, Helper: helper, Node: f.config.Node.Path, Runtime: f.config.Runtime.Path,
			Supervisor: commandSupervisor, Temp: temp, Policy: policy, Executable: r.Executable, Args: r.Args, Environment: env, Directory: r.Directory}, r)
	}
}

func (f *Factory) commandProgram(path string) bool {
	real, err := physical(path)
	if err != nil || real != path {
		return false
	}
	for _, a := range f.config.ReadOnly {
		if within(a.Path, path) {
			return true
		}
	}
	return false
}

func (f *Factory) commandPolicy(root, helper string, r command.Request) (policy, error) {
	return f.workspaceCommandPolicy(root, helper, "", r)
}

func (f *Factory) workspaceCommandPolicy(root, helper, workspace string, r command.Request) (policy, error) {
	p := f.basePolicy()
	bad := errors.New("command resources outside deployment authority")
	physicalRoot, err := physical(root)
	if err != nil || physicalRoot != root || !f.commandProgram(helper) || !f.commandProgram(r.Executable) {
		return p, bad
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return p, bad
	}
	protected := false
	for _, private := range f.config.PrivateRoots {
		protected = protected || within(private, root)
	}
	if !protected {
		return p, bad
	}
	if workspace != "" {
		valid := false
		for _, private := range f.config.PrivateRoots {
			valid = valid || workspace != private && within(private, workspace)
		}
		if !valid || within(workspace, root) || within(root, workspace) {
			return p, bad
		}
	}
	paths := slices.Concat(r.ReadPaths, r.WritePaths, []string{r.Directory})
	for _, path := range sortedUnique(paths) {
		real, err := physical(path)
		if err != nil || real != path || root == path || !within(root, path) && path != workspace {
			return p, bad
		}
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			return p, bad
		}
		for _, read := range p.Filesystem.AllowRead {
			resolved, e := filepath.EvalSymlinks(read)
			if e == nil && (within(resolved, path) || within(path, resolved)) {
				return p, bad
			}
		}
		if err := checkWorkspaceMounts(path); err != nil {
			return p, bad
		}
		count := 0
		if err := filepath.WalkDir(path, func(file string, entry fs.DirEntry, err error) error {
			count++
			if err != nil || count > 100000 {
				return bad
			}
			info, err := entry.Info()
			if err != nil || entry.Type()&os.ModeSymlink != 0 || info.Mode().IsRegular() && multipleLinks(info) {
				return bad
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				return bad
			}
			return nil
		}); err != nil {
			return p, bad
		}
	}
	if !slices.Contains(r.ReadPaths, r.Directory) && !slices.Contains(r.WritePaths, r.Directory) {
		return p, bad
	}
	p.Filesystem.AllowRead = sortedUnique(append(p.Filesystem.AllowRead, slices.Concat(r.ReadPaths, r.WritePaths)...))
	p.Filesystem.AllowWrite = slices.Clone(r.WritePaths)
	for _, raw := range r.Endpoints {
		u, err := url.Parse(raw)
		if err != nil || u.Path != "" && u.Path != "/" || !slices.Contains(f.config.Endpoints, raw) {
			return p, bad
		}
		target, err := endpoint(raw)
		if err != nil {
			return p, bad
		}
		p.Network.AllowedDomains = append(p.Network.AllowedDomains, target)
	}
	return p, nil
}

func (f *Factory) commandEnvironment(input []string) ([]string, error) {
	// SRT supplies the final HTTP(S) proxy values. Neither inherited proxy
	// overrides nor interpreter/global credential environment crosses this seam.
	env := []string{"PATH=" + filepath.Dir(f.config.Node.Path) + ":/usr/bin:/bin", "LANG=C.UTF-8", "LC_ALL=C.UTF-8"}
	for _, item := range input {
		name, value, ok := strings.Cut(item, "=")
		if !ok || strings.IndexByte(value, 0) >= 0 {
			return nil, errors.New("invalid command environment")
		}
		switch name {
		case "HOME", "XDG_CONFIG_HOME", "TMPDIR", "TZ", "SCION_ENDPOINT", "SCION_HUB", "SCION_CREDENTIALS_FILE", "SCION_CREDENTIALS", "SCION_NO_DAEMON", "SCION_CONFIG_FILE":
			env = append(env, item)
		case "TEAMX_SCN_BIN":
			if value == "" {
				continue
			}
			if !f.commandProgram(value) {
				return nil, errors.New("unapproved command dependency")
			}
			env = append(env, item)
		case "TEAMX_SCION_ISOLATED":
			if value != "1" {
				return nil, errors.New("invalid isolated command marker")
			}
			env = append(env, item)
		case "SSL_CERT_FILE", "SSL_CERT_DIR", "SCION_TLS_CA_FILE":
			if value == "" {
				continue
			}
			// Custom trust material must already belong to the deployment's
			// protected read grants; never grant an inherited host pathname.
			if !f.commandProgram(value) && !within("/etc/ssl/certs", value) {
				return nil, errors.New("unapproved command trust material")
			}
			env = append(env, item)
		}
	}
	return env, nil
}
