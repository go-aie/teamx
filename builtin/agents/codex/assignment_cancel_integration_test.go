//go:build integration && (darwin || (linux && (amd64 || arm64)))

package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAssignmentCancellationClosesServerInput(t *testing.T) {
	for _, tc := range []struct {
		name, action string
	}{
		{"cleanup", "exit 0"},
		{"stuck", "exec /bin/sleep 10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			binary := filepath.Join(dir, "server")
			const script = `#!/bin/sh
read -r init
echo '{"id":1,"result":{}}'
read -r initialized
echo '{"method":"ready"}'
if read -r extra; then exit 1; fi
echo closed > cleanup
`
			if err := os.WriteFile(binary, []byte(script+tc.action+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			w := worker{factory: factory{binary: binary}, v: state{Workspace: dir, Assignment: "author", PendingWork: true}}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var start time.Time
			err := w.serve(ctx, []string{"PATH=/usr/bin:/bin"}, func(s *server, _ int) error {
				if m, err := s.next(); err != nil || m.Method != "ready" {
					t.Fatal("server not ready", err)
				}
				start = time.Now()
				cancel()
				_, err := s.next()
				return err
			})
			data, readErr := os.ReadFile(filepath.Join(dir, "cleanup"))
			if !errors.Is(err, context.Canceled) || errors.Is(err, ErrPending) || readErr != nil || string(data) != "closed\n" || time.Since(start) >= 5*time.Second {
				t.Fatal("server cleanup or bounded group termination failed", err, readErr, time.Since(start))
			}
		})
	}
}
