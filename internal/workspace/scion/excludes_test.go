package scion

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/workspace"
)

func TestExecutionExcludesPreserveLocalRulesAndTrackedPaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".scion"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".scion/dirstate.json"), []byte(`{"files":{"README.md":{},".gitconfig":{},".vscode/settings.json":{}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".scionignore")
	const original = "# Existing local rules\n/build/\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	a := Adapter{}
	access := workspace.Access{RootIgnorePaths: []string{".gitconfig", ".bashrc", ".vscode", ".claude/agents"}}
	if err := a.Configure(t.Context(), dir, true, access); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), original) || !strings.Contains(string(data), "\n/.bashrc\n") || !strings.Contains(string(data), "\n/.claude/agents\n") || !strings.Contains(string(data), "\n/.scionignore\n") || strings.Contains(string(data), "\n/.gitconfig\n") || strings.Contains(string(data), "\n/.vscode\n") {
		t.Fatal("exclusions lost user rules or hid tracked content", string(data))
	}
	for _, initial := range []bool{true, false} {
		if err := a.Configure(t.Context(), dir, initial, access); err != nil {
			t.Fatal(err)
		}
		after, _ := os.ReadFile(path)
		if string(after) != string(data) {
			t.Fatal("retry/revisit rewrote the original rules")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.Configure(t.Context(), dir, false, access); err != nil {
		t.Fatal("retained pre-R4 copy requires migration", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("revisit silently reconfigured retained copy", err)
	}
}

func TestExecutionExcludesRejectVersionedFileAndSymlink(t *testing.T) {
	for _, mode := range []string{"versioned", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, ".scion"), 0700); err != nil {
				t.Fatal(err)
			}
			index := `{"files":{}}`
			path := filepath.Join(dir, ".scionignore")
			if mode == "versioned" {
				index = `{"files":{".scionignore":{}}}`
			} else {
				path = filepath.Join(t.TempDir(), "outside")
				if err := os.Symlink(path, filepath.Join(dir, ".scionignore")); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte("preserve\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ".scion/dirstate.json"), []byte(index), 0600); err != nil {
				t.Fatal(err)
			}
			if err := (Adapter{}).Configure(t.Context(), dir, true, workspace.Access{RootIgnorePaths: []string{".bashrc"}}); err == nil {
				t.Fatal("unsafe local ignore update accepted")
			}
			data, _ := os.ReadFile(path)
			if string(data) != "preserve\n" {
				t.Fatal("original file changed")
			}
		})
	}
}
