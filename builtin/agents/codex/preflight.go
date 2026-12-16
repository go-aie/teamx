package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Preflight exercises a real, disposable thread without Room data, credentials
// for TeamX or any callable business tools. Empty threads cannot be resumed.
func Preflight(ctx context.Context, binary, auth string) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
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
	c, e := f.Open(ctx, l, false)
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
	return w.withServer(ctx, func(s *server) error {
		if _, e := w.attach(s, "worker"); e != nil {
			return ErrResume
		}
		var result struct{ ExitCode *int }
		if e := s.call("command/exec", object{"command": []string{"/usr/bin/true"}, "permissionProfile": "worker", "timeoutMs": 5000}, &result); e != nil || result.ExitCode == nil || *result.ExitCode != 0 {
			return ErrCommand
		}
		return nil
	})
}

var (
	ErrWorkspace = errors.New("Codex private probe directory unavailable")
	ErrResume    = errors.New("Codex thread resume or worker permissions unavailable")
	ErrCommand   = errors.New("Codex sandbox command unavailable")
	ErrLogin     = errors.New("local Codex ChatGPT login unavailable")
	ErrRuntime   = errors.New("expected executable pinned Codex 0.178.0 on macOS arm64")
)
