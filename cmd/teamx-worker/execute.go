package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

type deviceTurn struct {
	base link.Tree
	dir  string
	send link.Send
}

func (t deviceTurn) call(ctx context.Context, e link.Event) (link.Reply, error) {
	v, err := t.send(ctx, e)
	if err == nil && v.Failure != "" {
		err = errors.New(v.Failure)
	}
	return v, err
}
func (t deviceTurn) cli(ctx context.Context, args []string, input string, check codex.Check) (string, error) {
	if len(args) == 0 || len(args) > 128 || len(input) > 128<<10 {
		return "", link.ErrProtocol
	}
	event := link.Event{Kind: "cli", Args: args, Input: input}
	flags := args
	if i := slices.Index(args, "--"); i >= 0 {
		flags = args[:i]
	}
	if (args[0] != "status" && args[0] != "submit_delivery") || slices.Contains(flags, "--help") || slices.Contains(flags, "-h") {
		v, e := t.call(ctx, event)
		return v.Output, e
	}
	tree, err := link.Scan(t.dir, false)
	if err != nil {
		return "", err
	}
	delta := t.base.Diff(tree)
	if args[0] == "submit_delivery" {
		if _, err = t.call(ctx, link.Event{Kind: "upload", Delta: &delta}); err != nil {
			return "", err
		}
	} else if len(args) > 1 && args[1] == "--check" {
		if len(args) < 4 || args[2] != "--" {
			return "", errors.New("use status --check -- COMMAND [ARGS...]")
		}
		obs, e := t.call(ctx, link.Event{Kind: "observe", Checked: delta.Target})
		if e != nil {
			return "", e
		}
		event.Output, event.Exit, e = check(args[3:])
		if e != nil {
			return "", e
		}
		after, e := link.Scan(t.dir, false)
		if e != nil || link.Digest(after) != delta.Target {
			return "", errors.New("workspace changed during check; repeat after isolating outputs")
		}
		event.Checked, event.Revision = delta.Target, obs.Revision
	}
	v, e := t.call(ctx, event)
	if args[0] == "status" && event.Checked == "" && e == nil {
		var changes []string
		for p := range delta.Put {
			kind := "A"
			if _, ok := t.base[p]; ok {
				kind = "M"
			}
			changes = append(changes, fmt.Sprintf("%s %q", kind, p))
		}
		for _, p := range delta.Remove {
			changes = append(changes, fmt.Sprintf("D %q", p))
		}
		slices.Sort(changes)
		v.Output += "\nDevice changes since server snapshot:\n" + strings.Join(changes, "\n")
	}
	return v.Output, e
}

type receipt struct {
	Operation, Request string
	Done               bool
	Result             agent.TurnResult
	Failed             bool
}

// A server restart can discard the live callback, never the responsibility.
// Only a saved join receipt may settle an already started operation.
func recoverTurn(root, id, assignment string) (agent.TurnResult, error) {
	if assignment != "" {
		root = filepath.Join(root, link.Fingerprint(assignment))
	}
	var r receipt
	err := persistence.ReadJSON(filepath.Join(root, "receipt.json"), &r, 4<<20)
	if err != nil || r.Operation != id || !r.Done {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	if r.Failed {
		return r.Result, errors.New("failed turn")
	}
	return r.Result, nil
}
func executor(root string, current *atomic.Pointer[codex.CheckedRuntime]) link.Executor {
	return func(ctx context.Context, j link.Job, send link.Send) (result agent.TurnResult, err error) {
		checked := current.Load()
		if checked == nil {
			return result, codex.ErrRuntime
		}
		gen := j.Binding.Generation
		if gen == "" || gen == "." || !filepath.IsLocal(gen) || gen != filepath.Base(gen) || strings.ContainsAny(gen, "\\:") || j.Assignment == "" || len(j.Parent) != 64 {
			return result, link.ErrProtocol
		}
		dir := filepath.Join(root, link.Fingerprint(j.Assignment))
		if err = link.PrivateDirectory(dir); err != nil {
			return result, err
		}
		state := filepath.Join(dir, "sessions")
		if err = link.PrivateDirectory(state); err != nil {
			return result, err
		}
		log := filepath.Join(dir, "receipt.json")
		writer := persistence.NewWriter(persistence.DefaultOperations())
		var old receipt
		e := persistence.ReadJSON(log, &old, 4<<20)
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return result, e
		}
		current := receipt{Operation: j.ID, Request: link.Digest(j)}
		if old.Operation == j.ID {
			if !old.Done {
				return result, link.ErrUnsettled
			}
			if old.Request != current.Request || old.Failed {
				return result, link.ErrProtocol
			}
			return old.Result, nil
		}
		if old.Operation != "" && !old.Done {
			return result, link.ErrUnsettled
		}
		if err = writer.Save(log, current, 4<<20); err != nil {
			return result, err
		}
		defer func() {
			if errors.Is(err, codex.ErrPending) {
				err = errors.Join(err, link.ErrUnsettled)
			} else {
				current.Done = true
				current.Result = result
				current.Failed = err != nil
				if e := writer.Save(log, current, 4<<20); e != nil {
					err = errors.Join(err, e, link.ErrUnsettled)
				}
			}
		}()
		t := deviceTurn{dir: filepath.Join(dir, "workspace"), send: send}
		v, e := t.call(ctx, link.Event{Kind: "source"})
		if e != nil || v.Source == nil {
			return result, link.ErrSource
		}
		t.base = v.Source
		manifest := filepath.Join(dir, "baseline.json")
		var prior string
		if e = persistence.ReadJSON(manifest, &prior, 4096); errors.Is(e, os.ErrNotExist) {
			if j.Resume {
				return result, link.ErrSource
			}
			if e = os.Mkdir(t.dir, 0700); e != nil {
				return result, e
			}
			if e = t.base.Materialize(t.dir); e != nil {
				return result, e
			}
		} else if e != nil {
			return result, e
		} else if tree, e := link.Scan(t.dir, false); e != nil || prior != j.Parent && link.Digest(tree) != link.Digest(t.base) {
			return result, link.ErrSource
		}
		if e = writer.Save(manifest, j.Parent, 4096); e != nil {
			return result, e
		}
		l := agent.Launch{ExecutionBinding: j.Binding, Workspace: t.dir, StateDir: filepath.Join(state, gen), Instructions: j.Instructions, TurnTimeout: link.TurnTimeout, ToolEnv: map[string]string{"TEAMX_ASSIGNMENT_ID": j.Assignment}}
		f := checked.Factory(func(agent.Launch) codex.CLI { return t.cli })
		info, e := os.Lstat(l.StateDir)
		if e != nil && (!errors.Is(e, os.ErrNotExist) || j.Resume) || e == nil && !info.IsDir() {
			return result, link.ErrSource
		}
		c, e := f.Open(ctx, l, e == nil)
		if c != nil {
			defer func() { err = errors.Join(err, c.Close(context.Background())) }()
		}
		if e != nil {
			return result, e
		}
		var page *agent.RoomPage
		if j.Call != "" {
			page = &agent.RoomPage{Call: j.Call, Body: j.Body, More: j.More, Confirm: func(ctx context.Context, call, body string) error {
				_, err := t.call(ctx, link.Event{Kind: "proof", Call: call, Body: body})
				return err
			}}
		}
		return c.(agent.PageComponent).RunPage(ctx, j.Prompt, page)
	}
}
