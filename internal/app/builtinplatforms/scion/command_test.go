package scion

import (
	"context"
	"os"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
)

func TestCommandBackendRequiresExplicitSelectionAndResources(t *testing.T) {
	e := platforms.ConnectionEnvironment{Environment: []string{"PATH=/not-installed", "TEAMX_SCION_BIN=" + os.Args[0]}}
	profile := &platform.CLIProfile{Executable: os.Args[0]}
	e.CommandExecution = func(context.Context, command.Request) command.Result {
		t.Fatal("unexpected execution during selection")
		return command.Result{}
	}
	e.ManagedProgram = true
	d, err := (Accounts{}).Program(e, profile)
	if err != nil || d.Execute != nil || d.TempRoot != "" {
		t.Fatal("managed program selected isolation implicitly", d, err)
	}
	e.RequireIsolation = true
	if _, err := (Accounts{}).Program(e, profile); err == nil {
		t.Fatal("missing private root admitted")
	}
	e.TempRoot = t.TempDir()
	d, err = (Accounts{}).Program(e, profile)
	if err != nil || d.Execute == nil || d.TempRoot != e.TempRoot {
		t.Fatal("selected isolation lost", d, err)
	}
	e.CommandExecution = nil
	if _, err := (Accounts{}).Program(e, profile); err == nil {
		t.Fatal("missing backend admitted native fallback")
	}
}
