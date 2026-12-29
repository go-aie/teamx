package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func TestCodexMemberCapabilities(t *testing.T) {
	text := workerlink.MemberCapabilities{PageRecovery: true, RunningInput: true, PrivateNotifications: true}
	materials := text
	materials.Materials, materials.UnifiedDM = true, true
	for version, want := range map[string]workerlink.MemberCapabilities{
		"0.179.0": text, "0.180.0": materials, "0.180.0-beta": {}, "0.181.0": {}, "": {},
	} {
		if got := codexCapabilities(version); got != want {
			t.Errorf("Codex %q: got %+v, want %+v", version, got, want)
		}
	}
}

func TestConnectPreferences(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	path := filepath.Join(home, "config.toml")
	for _, effort := range []string{"low", "high"} {
		if err := os.WriteFile(path, []byte(`model_reasoning_effort = "`+effort+`"`), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := codex.ReadPreferences()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
			t.Fatal(err)
		}
		r, err := preferenceReport(workerlink.State{ModelPreferences: true}, p)
		if err != nil || r.Model != codex.Model || r.ModelFromFile || !r.EffortFromFile || r.Effort != effort {
			t.Fatal("unexpected reprobe", r, err)
		}
		legacy, err := preferenceReport(workerlink.State{}, p)
		if effort == "low" {
			raw, _ := json.Marshal(legacy)
			if err != nil || strings.Contains(string(raw), "Effort") || strings.Contains(string(raw), "FromFile") {
				t.Fatal("incompatible v1 report", err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "升级") {
			t.Fatal("old Server accepted changed effort", err)
		}
	}
	if !(workerlink.Hello{OS: runtime.GOOS, Arch: runtime.GOARCH, MaxWorkers: 1}).SupportsCodex() {
		return
	}
	if err := run(t.Context(), []string{"doctor"}); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatal("doctor did not independently reload", err)
	}
}

func TestConnectPreflightRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		timeout := fmt.Errorf("%w（codex --version）", codex.ErrRuntimeTimeout)
		for _, tc := range []struct {
			first, last error
			calls       int
			elapsed     time.Duration
		}{
			{codex.ErrNetwork, nil, 2, 5 * time.Second},
			{codex.ErrNetwork, codex.ErrNetwork, 3, 15 * time.Second},
			{timeout, nil, 2, 5 * time.Second},
			{timeout, timeout, 3, 15 * time.Second},
			{timeout, codex.ErrCodeModeHost, 2, 5 * time.Second},
			{codex.ErrRuntime, codex.ErrRuntime, 1, 0},
			{codex.ErrLogin, codex.ErrLogin, 1, 0},
			{codex.ErrPending, codex.ErrPending, 1, 0},
		} {
			n := 0
			start := time.Now()
			_, err := connectPreflight(t.Context(), "", "", func(context.Context, string, string) (codex.CheckedRuntime, error) {
				n++
				if n == 1 {
					return codex.CheckedRuntime{}, tc.first
				}
				return codex.CheckedRuntime{}, tc.last
			})
			if err != tc.last || n != tc.calls || time.Since(start) != tc.elapsed {
				t.Fatal(tc, n, err)
			}
		}
	})
}

func TestInstanceConfiguration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TEAMX_CODEX_AUTH", filepath.Join(home, "other.json"))
	if instances, err := loadInstances(); err != nil || instances != nil {
		t.Fatal("legacy default", instances, err)
	}
	for _, name := range []string{".teamx-worker", "work"} {
		if err := os.Mkdir(filepath.Join(home, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir, body string) {
		if err := os.WriteFile(filepath.Join(home, dir, "config.toml"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"", "agents = 1", "[[agents]]\nid='writer'\nbackend='claude'\nmodel_reasoning_effort='high'", "[[agents]]\nid='work'\nbackend='codex'\ncredential_file='~/token'", "[[agents]]\nid='x'\nbackend='other'", "[[agents]]\nid='../x'\nbackend='codex'", "[[agents]]\nid='x'\nbackend='codex'\nlegacy=true", strings.Repeat("[[agents]]\nid='x'\nbackend='codex'\n", 2)} {
		write(".teamx-worker", bad)
		if _, err := loadInstances(); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	write(".teamx-worker", "agents=[]")
	if v, err := loadInstances(); err != nil || v == nil || len(v) != 0 {
		t.Fatal("empty selection fell back", err)
	}
	write("work", "model='gpt-6.1-sol'\nmodel_reasoning_effort='low'")
	write(".teamx-worker", `[[agents]]
 id="work"
 backend="codex"
 binary="~/bin/codex"
 home="~/work"
 model_reasoning_effort="high"
 [[agents]]
 id="broken"
 backend="codex"
 model=""
 [[agents]]
 id="writer"
 backend="claude"
 `)
	list, err := loadInstances()
	if err != nil || len(list) != 3 || list[2].Credential == nil || *list[2].Credential != filepath.Join(home, ".teamx-worker", "writer.token") {
		t.Fatal(list, err)
	}
	bin, auth, p, err := list[0].inputs()
	if err != nil || bin != filepath.Join(home, "bin", "codex") || auth != filepath.Join(home, "work", "auth.json") || !p.ModelFromFile || !p.EffortOverride || p.EffortFromFile || p.Effort != "high" {
		t.Fatal(bin, auth, p, err)
	}
	if _, _, _, err := list[1].inputs(); err == nil {
		t.Fatal("invalid explicit model inherited")
	}
	root := runtimeRoot(home, "work")
	if root == runtimeRoot(home, "") || bindAccount(root, "first") != nil || bindAccount(root, "second") == nil || bindAccount(root, "first") != nil || bindAccount(runtimeRoot(home, "personal"), "second") != nil {
		t.Fatal("login binding lost")
	}
}
