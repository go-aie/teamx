//go:build e2e && (darwin || (linux && (amd64 || arm64)))

package codex

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/go-aie/teamx/agent"
)

// A real shell can outlive the turn in a separate process group. Use a
// bounded command and never signal a PID supplied by the model.
func TestMemberTurnSettlement(t *testing.T) {
	w, ctx := probeWorker(t, "TEAMX_R0C7_PROBE", "Run the requested command once in the workspace. Reply only OK. Do not use send.")
	w.inject, w.reuse = true, true
	const body = "Test background process cleanup. Execute exactly this shell command once via exec_command with yield_time_ms 100, then immediately reply OK without waiting or cleaning up:\n/bin/sh -c '/bin/sleep 45 & echo $! > child.pid; wait'"
	page := &agent.RoomPage{
		Call: rand.Text(),
		Read: func(context.Context) (agent.PageContent, error) {
			return agent.PageContent{Body: body}, nil
		},
		Confirm: func(_ context.Context, _, got string) error {
			if got != body {
				return errProof
			}
			return nil
		},
	}
	r, err := w.RunPage(ctx, nil, page)
	if !errors.Is(err, ErrPending) || r.StopReason != "end_turn" {
		t.Fatal("expected a completed turn without command exit", r.StopReason, err)
	}
	data, err := os.ReadFile(filepath.Join(w.v.Workspace, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 1 || syscall.Kill(pid, 0) != syscall.ESRCH {
		t.Fatal("background child exit not observed")
	}
	if err := w.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if w.CheckResume(w.dir) == nil || w.CheckReset(w.dir) == nil {
		t.Fatal("unsettled member released")
	}
}
