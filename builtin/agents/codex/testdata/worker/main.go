// Standalone smoke test. Runs only with an explicitly selected installation.
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func main() {
	root, e := os.MkdirTemp("", "worker-")
	must(e)
	defer os.RemoveAll(root)
	work := filepath.Join(root, "work")
	must(os.Mkdir(work, 0700))
	ctx := context.Background()
	confirmed, called := false, false
	binary, auth := codex.Paths()
	f := codex.NewFactory(binary, auth, func(agent.Launch) codex.CLI {
		return func(_ context.Context, args []string, _ string, check codex.Check) (string, error) {
			if !confirmed || len(args) != 1 || args[0] != "status" {
				panic("unexpected call")
			}
			if text, code, err := check([]string{"/bin/sh", "-c", "test ! -r ../session/native/auth.json && echo PASS"}); err != nil || code != 0 || text != "PASS\n" {
				panic("sandbox check failed")
			}
			called = true
			return "OK", nil
		}
	})
	l := agent.Launch{Workspace: work, StateDir: filepath.Join(root, "session"), ExecutionBinding: agent.ExecutionBinding{Generation: "session"}, ToolEnv: map[string]string{"TEAMX_ASSIGNMENT_ID": "example"}, Instructions: "On a JSON input acknowledge only, with no tools. Wait until the host explicitly enables work."}
	c, e := f.Open(ctx, l, false)
	must(e)
	must(c.Close(ctx))
	c, e = f.Open(ctx, l, true)
	must(e)
	page := &agent.RoomPage{Call: rand.Text(), Read: func(context.Context) (agent.PageContent, error) {
		return agent.PageContent{Body: `{"entries":[{"text":"中文🙂 test"}]}`}, nil
	}, Confirm: func(context.Context, string, string) error { confirmed = true; return nil }}
	_, e = c.(agent.PageComponent).RunPage(ctx, []agent.ContentBlock{{Type: "text", Text: "Call the collaboration tool with args [\"status\"]. Then write OK to marker in this directory."}}, page)
	must(e)
	must(c.Close(ctx))
	if !confirmed || !called {
		panic("missing confirmation or tool")
	}
	_, e = os.Stat(filepath.Join(work, "marker"))
	must(e)
	fmt.Println("resumed, confirmed, called status and wrote marker")
}
