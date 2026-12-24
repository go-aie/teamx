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

func TestConnectPreferences(t *testing.T) {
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
