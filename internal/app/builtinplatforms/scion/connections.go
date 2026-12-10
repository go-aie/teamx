package scion

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Accounts has no client/cache/startup resource. Every call retains the trusted
// root and program snapshot supplied by the original service owner.
type Accounts struct{}

func BindConnection() platforms.ConnectionRuntime {
	a := Accounts{}
	return platforms.ConnectionRuntime{VerifyIdentity: a.VerifyIdentity, Native: a, Program: a.Program, AccountProcess: accountProcess()}
}

func environmentValue(e platforms.ConnectionEnvironment, name string) string {
	if e.Environment == nil {
		return os.Getenv(name)
	}
	for _, entry := range e.Environment {
		if v, ok := strings.CutPrefix(entry, name+"="); ok {
			return v
		}
	}
	return ""
}

func (Accounts) Program(e platforms.ConnectionEnvironment, original *platform.CLIProfile) (tool.Definition, error) {
	var executable string
	var err error
	requested := environmentValue(e, "TEAMX_SCION_BIN")
	if !e.ManagedProgram && original != nil {
		requested = original.Executable
		executable, err = tool.ResolveExecutableIn("scn", requested, "", e.Environment)
	} else {
		executable, err = tool.ResolveExecutableIn("teamx-scion", requested, e.BinDir, e.Environment)
		if err != nil && requested == "" && e.BinDir == "" {
			executable, err = tool.ResolveExecutableIn("scn", environmentValue(e, "TEAMX_SCN_BIN"), "", e.Environment)
		}
	}
	d := scion.Definition(executable)
	if err != nil {
		return d, err
	}
	d.ProcessEnvironment = e.Environment
	native := filepath.Base(requested) == "scn" || filepath.Base(executable) == "scn"
	if !native && (e.BinDir != "" || filepath.Base(requested) == "teamx-scion" || filepath.Base(executable) == "teamx-scion") {
		d.Dependencies = []tool.ExecutableDependency{{Name: "scn", OverrideEnvironment: "TEAMX_SCN_BIN"}}
		d = tool.BindProgramDependencies(d, e.BinDir, e.Environment)
	}
	return isolateExecution(e, d)
}

func (a Accounts) VerifyIdentity(ctx context.Context, e platforms.ConnectionEnvironment, origin string, p platform.CLIProfile) platform.Validation {
	execution, err := a.Program(e, &p)
	if err != nil {
		return platform.Validation{Status: "failed", CheckedAt: time.Now().UTC(), ErrorCode: "cli_unavailable"}
	}
	return scion.VerifyProfile(ctx, e.DataRoot, origin, p, execution)
}

func (Accounts) Discover(ctx context.Context, e platforms.ConnectionEnvironment, origin string, execution tool.Definition) (scion.Discovery, error) {
	return scion.Discover(ctx, e.DataRoot, origin, execution)
}

func (Accounts) Login(ctx context.Context, e platforms.ConnectionEnvironment, origin, id string, pat platform.Secret, execution tool.Definition) (platform.CLIProfile, platform.Validation, error) {
	return scion.Login(ctx, e.DataRoot, origin, id, pat, execution)
}
func (Accounts) Logout(e platforms.ConnectionEnvironment, origin string, p platform.CLIProfile) error {
	return scion.Logout(e.DataRoot, origin, p)
}
