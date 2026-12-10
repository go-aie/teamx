package tool

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
)

// Definition registers a reusable executable or a bounded built-in dispatcher.
type Definition struct {
	Execute            command.Run            `json:"-"` // explicit isolated backend; nil preserves native execution
	TempRoot           string                 `json:"-"` // temporary material for internal verification on that backend
	ProcessEnvironment []string               `json:"-"` // nil inherits the host; filtering remains mandatory
	InternalOnly       bool                   `json:"internal_only,omitempty"`
	Name               string                 `json:"name"`
	Description        string                 `json:"description"`
	Version            string                 `json:"version"`
	Provider           string                 `json:"provider,omitempty"`
	Skill              string                 `json:"skill,omitempty"`
	Executable         string                 `json:"-"`
	Environment        map[string]string      `json:"-"` // child variable -> account field
	Dependencies       []ExecutableDependency `json:"-"`
}

// Help requests need no account or credential resolution. No business routing.
func Help(args []string) bool {
	if len(args) == 0 || args[0] == "help" || args[0] == "version" || len(args) == 1 && args[0] == "-v" {
		return true
	}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--help" || arg == "-h" || arg == "--version" {
			return true
		}
	}
	return false
}

type Process struct {
	TempRoot      string   `json:"-"` // trusted Space-private root; never supplied by tool requests
	Args          []string `json:"-"`
	Definition    Definition
	Directory     string
	Input         io.Reader
	Output, Error io.Writer
	Values        map[string]string `json:"-"`
	// Prepare runs inside the tracked call, outside manager locks. Its private
	// directory lasts through execution and is removed even on cancellation.
	Prepare func(context.Context, string) (map[string]string, error) `json:"-"`
}

// ErrIsolation distinguishes backend failure from a native permission exit.
var ErrIsolation = errors.New("tool isolation failed")

func (Process) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, "[REDACTED tool process]") }

// Run uses a small environment allowlist. Model credentials, operator tokens,
// global login config and Room identity never enter a tool process.
func (p Process) Run(ctx context.Context, args []string) int {
	if !DependenciesAvailable(p.Definition) {
		io.WriteString(p.Error, "tool dependency unavailable on TeamX server (exit 127). Operator: repair the registered executable dependencies beside the tool or on the server PATH, or fix the configured dependency override. Agent shell PATH/env changes do not affect server tools.\n")
		return 127
	}
	root := p.TempRoot
	if root == "" && p.Definition.Execute != nil {
		root = p.Definition.TempRoot
	}
	private, err := platform.PrivateTemp(root, "teamx-tool-")
	if err != nil {
		io.WriteString(p.Error, "cannot prepare tool environment\n")
		return 127
	}
	defer os.RemoveAll(private)
	if p.Prepare != nil {
		values, err := p.Prepare(ctx, private)
		if err != nil {
			if ctx.Err() != nil {
				io.WriteString(p.Error, "tool interrupted before execution\n")
				return 130
			}
			if errors.Is(err, ErrIsolation) {
				io.WriteString(p.Error, "tool isolation failed during preparation; remote result unconfirmed; query before retry\n")
				return 125
			}
			fmt.Fprintf(p.Error, "tool preparation failed: %s; operator must verify the connection before retry\n", err)
			return 5
		}
		p.Values = values
	}
	dir := p.Directory
	if dir == "" {
		dir = private
	}
	env := []string{"HOME=" + private, "XDG_CONFIG_HOME=" + private, "TMPDIR=" + private}
	for _, key := range []string{"PATH", "LANG", "LC_ALL", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy", "TEAMX_GLAB_BIN", "TEAMX_SCN_BIN"} {
		if value, ok := dEnvironment(p.Definition, key); ok {
			env = append(env, key+"="+value)
		}
	}
	for key, field := range p.Definition.Environment {
		if value := p.Values[field]; value != "" {
			env = append(env, key+"="+value)
		}
	}
	if p.Args != nil {
		args = p.Args
	}
	if p.Definition.Execute != nil {
		result := p.Definition.Execute(ctx, command.Request{Executable: p.Definition.Executable, Args: args, Directory: dir,
			Environment: env, ReadPaths: []string{private}, WritePaths: []string{private}, Stdin: p.Input, Stdout: p.Output, Stderr: p.Error})
		if !result.Settled {
			// A backend must never return an unconfirmed settlement to a caller
			// whose defers release credentials and the original Call.
			select {}
		}
		if ctx.Err() != nil || result.Signal != "" {
			io.WriteString(p.Error, "tool interrupted; remote result unconfirmed; query before retry\n")
			return 130
		}
		if result.Failure != "" {
			io.WriteString(p.Error, "tool isolation or process I/O failed; remote result unconfirmed; query before retry\n")
			return 125
		}
		return result.ExitCode
	}
	cmd := exec.CommandContext(ctx, p.Definition.Executable, args...)
	cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, env, p.Input, p.Output, p.Error
	configureToolProcess(cmd)
	err = cmd.Run()
	settleToolProcess(cmd)
	if ctx.Err() != nil {
		io.WriteString(p.Error, "tool interrupted; remote result unconfirmed; query before retry\n")
		return 130
	}
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if exit.ExitCode() >= 0 {
			return exit.ExitCode()
		}
		io.WriteString(p.Error, "tool terminated; remote result unconfirmed; query before retry\n")
		return 130
	}
	// Never print exec errors containing paths or environment values.
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		io.WriteString(p.Error, "tool executable unavailable on TeamX server (exit 127). Operator: install the registered executable beside TeamX or on the server PATH, or fix its configured executable override, then restart TeamX. Agent shell PATH/env changes do not affect server tools. Report this error; do not search local files or bypass the launcher.\n")
		return 127
	}
	io.WriteString(p.Error, "tool executable unavailable or process I/O failed\n")
	return 127
}

func OpaqueID(s string) bool { return len(s) == 32 && strings.Trim(s, "0123456789abcdef") == "" }

func ValidName(s string) bool {
	return s != "" && len(s) <= 64 && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}
