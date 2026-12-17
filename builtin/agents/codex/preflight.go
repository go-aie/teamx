package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Preflight starts two independent app-servers. Both must read the account,
// and the first also needs a real model turn before the second can resume it.
const PreflightPhaseTimeout = 35 * time.Second

// Preflight exercises a real, disposable thread without Room data, credentials
// for TeamX or any callable business tools. Empty threads cannot be resumed.
func Preflight(ctx context.Context, binary, auth string) (err error) {
	root, e := os.MkdirTemp("", "teamx-codex-")
	if e != nil {
		return ErrWorkspace
	}
	defer func() {
		if os.RemoveAll(root) != nil {
			err = ErrWorkspace
		}
	}()
	ws := filepath.Join(root, "workspace")
	if os.Mkdir(ws, 0700) != nil {
		return ErrWorkspace
	}
	f := factory{binary, auth, func(agent.Launch) CLI { return nil }}
	l := agent.Launch{Workspace: ws, StateDir: filepath.Join(root, "probe"), ExecutionBinding: agent.ExecutionBinding{Generation: "probe", Probe: true}, ToolEnv: map[string]string{"TEAMX_ASSIGNMENT_ID": "probe"}, Instructions: "Preflight only. Do not use tools."}
	start, cancelStart := context.WithTimeout(ctx, PreflightPhaseTimeout)
	c, e := f.Open(start, l, false)
	cancelStart()
	if c != nil {
		defer func() {
			if c.Close(context.Background()) != nil {
				err = ErrPending
			}
		}()
	}
	if e != nil {
		return e
	}
	w := c.(*worker)
	resume, cancelResume := context.WithTimeout(ctx, PreflightPhaseTimeout)
	defer cancelResume()
	return w.withServer(resume, func(s *server) error {
		if _, e := w.attach(s, "worker"); e != nil {
			return errors.Join(ErrResume, e)
		}
		var result struct{ ExitCode *int }
		if e := s.call("command/exec", object{"command": []string{"/usr/bin/true"}, "permissionProfile": "worker", "timeoutMs": 5000}, &result); e != nil || result.ExitCode == nil || *result.ExitCode != 0 {
			return errors.Join(ErrCommand, e)
		}
		return nil
	})
}

var (
	ErrWorkspace    = errors.New("Codex private probe directory unavailable")
	ErrResume       = errors.New("Codex thread resume or worker permissions unavailable")
	ErrCommand      = errors.New("Codex sandbox command unavailable")
	ErrLogin        = errors.New("local Codex ChatGPT login unavailable")
	ErrCodeModeHost = errors.New("expected executable codex-code-mode-host next to codex from the same 0.178.0 package; keep both files together")
	ErrRuntime      = errors.New("expected executable pinned Codex 0.178.0 for this platform in TEAMX_CODEX_BINARY")
)
