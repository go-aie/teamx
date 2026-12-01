package lark

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func TestConnectionCatalogDoesNotBindOrStartResources(t *testing.T) {
	bound := false
	_, err := platforms.NewCatalog(func() platforms.Definition {
		d := Definition()
		d.Connection.Bind = func() platforms.ConnectionRuntime {
			bound = true
			return BindAccounts(NewConnectionRuntime(nil))
		}
		return d
	})
	if err != nil || bound {
		t.Fatal("static catalog bound runtime resources", err)
	}
	// Native binding alone also leaves environment/program/storage untouched.
	t.Setenv("TEAMX_LARK_BIN", "invalid-relative-path")
	r := Definition().Connection.Bind().Native.(*ConnectionRuntime)
	if r.Clients().ManagedProgram() {
		t.Fatal("pure binding selected a program")
	}
	if err := r.Start(platforms.ConnectionEnvironment{BinDir: t.TempDir()}); err == nil {
		t.Fatal("startup ignored inherited explicit override")
	}
}

func TestConnectionStartupUsesFrozenEnvironmentWithoutInvokingCLI(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	marker, executable := filepath.Join(dir, "invoked"), filepath.Join(dir, "lark-cli")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n: > \""+marker+"\"\nexit 99\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEAMX_LARK_BIN", "invalid-relative-path")
	r := NewConnectionRuntime(lark.NewClientFactory(0, 0, 0))
	err = r.Start(platforms.ConnectionEnvironment{BinDir: dir, Environment: []string{}, Directory: func(string) (string, error) { t.Fatal("personal runtime acquired private storage"); return "", nil }})
	if err != nil || r.Clients().Executable(platform.CLIProfile{}) != executable {
		t.Fatal("startup did not respect frozen empty environment", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("startup ran CLI", err)
	}
}
