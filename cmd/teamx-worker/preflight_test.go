package main

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/builtin/agents/codex"
)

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
