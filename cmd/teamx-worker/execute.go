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
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/claude"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/hostboot"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/persistence"
)

type deviceTurn struct {
	updates  agent.CheckRoomUpdate
	tools    string
	progress *turnProgress
	base     link.Manifest
	dir      string
	send     link.Send
}

func (t deviceTurn) call(ctx context.Context, e link.Event) (link.Reply, error) {
	v, err := t.send(ctx, e)
	if err == nil && v.Failure != "" {
		err = errors.New(v.Failure)
	}
	return v, err
}
func (t deviceTurn) cli(ctx context.Context, args []string, input string, check codex.Check) (output string, err error) {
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
	submitting := args[0] == "submit_delivery"
	checking := args[0] == "status" && len(args) > 1 && args[1] == "--check"
	var changedFiles int
	if submitting || checking {
		start := time.Now()
		defer func() {
			switch {
			case submitting && err != nil:
				t.progress.line("交付未获确认", true)
			case submitting:
				t.progress.line(fmt.Sprintf("已提交交付物，涉及 %d 个文件", changedFiles), false)
			case err != nil || event.Exit != 0:
				t.progress.line("检查未通过或结果未获确认", true)
			default:
				t.progress.line(fmt.Sprintf("检查通过，耗时 %s", time.Since(start).Round(time.Millisecond)), false)
			}
		}()
	}
	tree, err := link.Scan(t.dir, false)
	if err != nil {
		return "", err
	}
	if submitting {
		delta, err := t.base.Diff(tree)
		if err != nil {
			return "", err
		}
		changedFiles = len(delta.Put) + len(delta.Remove)
		if _, err = t.call(ctx, link.Event{Kind: "upload", Delta: &delta}); err != nil {
			return "", err
		}
	} else if checking {
		if len(args) < 4 || args[2] != "--" {
			return "", errors.New("use status --check -- COMMAND [ARGS...]")
		}
		digest := link.Digest(tree.Files)
		obs, e := t.call(ctx, link.Event{Kind: "observe", Checked: digest})
		if e != nil {
			return "", e
		}
		t.progress.line("执行检查", false)
		event.Output, event.Exit, e = check(args[3:])
		if e != nil {
			return "", e
		}
		after, e := link.Scan(t.dir, false)
		if e != nil || link.Digest(after.Files) != digest {
			return "", errors.New("workspace changed during check; repeat after isolating outputs")
		}
		event.Checked, event.Revision = digest, obs.Revision
	}
	v, e := t.call(ctx, event)
	if args[0] == "status" && event.Checked == "" && e == nil {
		var changes []string
		put, remove := t.base.Changes(tree.Files)
		for _, p := range put {
			kind := "A"
			if _, ok := t.base[p]; ok {
				kind = "M"
			}
			changes = append(changes, fmt.Sprintf("%s %q", kind, p))
		}
		for _, p := range remove {
			changes = append(changes, fmt.Sprintf("D %q", p))
		}
		slices.Sort(changes)
		v.Output += "\nDevice changes since server snapshot:\n" + strings.Join(changes, "\n")
	}
	return v.Output, e
}

type receipt struct {
	ClaimSession       string         `json:",omitempty"`
	Isolated           bool           `json:",omitempty"`
	WorkspaceID        string         `json:",omitempty"`
	Interrupted        *link.WorkExit `json:",omitempty"`
	Backend            string         `json:",omitempty"`
	Runtime            string         `json:",omitempty"`
	Member             string         `json:",omitempty"`
	Operation, Request string
	Generation         string             `json:",omitempty"`
	Boot               *hostboot.Identity `json:",omitempty"`
	Done               bool
	Result             agent.TurnResult
	Failed             bool
	Failure            string `json:",omitempty"`
}

func (r receipt) outcome() (agent.TurnResult, error) {
	if !r.Failed {
		return r.Result, nil
	}
	if r.Failure == link.WorkInterrupted && r.Interrupted != nil {
		return r.Result, r.Interrupted
	}
	if r.Failure == link.ErrMemberHistoryMissing.Error() {
		return r.Result, link.ErrMemberHistoryMissing
	}
	// Older devices saved only Failed. Never infer a more specific cause.
	if code := link.FailureCode(r.Failure); code != "" {
		return r.Result, errors.New(code)
	}
	return r.Result, errors.New("worker_turn_failed")
}

// Prefer a joined receipt, including native member evidence. Only another
// holder of the same device lock may isolate an unfinished claim. A network
// reconnect within the original Worker process is not a takeover.
func reconcileExecution(root string, t link.Turn, session string) (agent.TurnResult, error) {
	var result agent.TurnResult
	var err error
	if t.Member != "" {
		result, err = recoverMember(root, t.Member, t, "")
	} else {
		result, err = recoverAssignment(root, t)
	}
	if !errors.Is(err, link.ErrUnsettled) || !t.Reconcile || t.Owner() == "" || len(session) != 26 {
		return result, err
	}
	path := filepath.Join(root, link.Fingerprint(t.Owner()), "receipt.json")
	var r receipt
	if persistence.ReadJSON(path, &r, 4<<20) != nil || r.Done || r.Backend != "" || len(r.ClaimSession) != 26 ||
		r.Operation != t.ID || r.Runtime != t.Runtime || r.Member != t.Member || r.Generation == "" || len(r.Request) != 64 ||
		(t.Member != "" || t.Runtime != "") && r.Request != t.Request || t.Member != "" && r.Generation != t.Generation ||
		r.Failed || r.Failure != "" || r.Interrupted != nil || link.Digest(r.Result) != link.Digest(agent.TurnResult{}) {
		return result, err
	}
	if !r.Isolated {
		if session == r.ClaimSession {
			return result, err
		}
		r.Isolated = true
		if persistence.NewWriter(persistence.DefaultOperations()).Save(path, r, 4<<20) != nil {
			return result, err
		}
	}
	return result, &link.Isolation{Request: r.Request}
}

// A server restart can discard the live callback, never the responsibility.
// Only a saved join receipt may settle an already started operation.
func recoverAssignment(root string, t link.Turn) (agent.TurnResult, error) {
	if t.Assignment != "" {
		root = filepath.Join(root, link.Fingerprint(t.Assignment))
	}
	var r receipt
	err := persistence.ReadJSON(filepath.Join(root, "receipt.json"), &r, 4<<20)
	if err != nil || r.Member != "" || r.Operation != t.ID || r.Runtime != t.Runtime || t.Runtime != "" && r.Request != t.Request || !r.Done {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	return r.outcome()
}
func executor(root string, current *atomic.Pointer[codex.CheckedRuntime], display progress) link.Executor {
	return scopedExecutor(root, current, display, link.Scope{}, nil)
}

type memberFactory func(*codex.CheckedRuntime, deviceTurn, string) agent.Factory

func scopedExecutor(root string, current *atomic.Pointer[codex.CheckedRuntime], display progress, scope link.Scope, factory memberFactory) link.Executor {
	return deviceExecutor(root, display, scope, func(j link.Job) (turnFactory, error) {
		checked := current.Load()
		if checked == nil {
			return nil, codex.ErrRuntime
		}
		if j.Backend != "" || j.Member != "" && factory == nil || j.RunningInput && !codex.SupportsRunningInput(checked.Version()) {
			return nil, link.ErrProtocol
		}
		target := codex.Selection{Model: j.Model, Effort: j.Effort}
		if target == (codex.Selection{}) {
			target = codex.DefaultSelection()
		}
		if !target.Valid() {
			return nil, link.ErrProtocol
		}
		bound := checked.ForSession(target)
		return func(t deviceTurn, request string) opener {
			if j.Member != "" {
				return factory(&bound, t, request)
			}
			return bound.Factory(func(agent.Launch) codex.CLI { return t.cli })
		}, nil
	})
}

// Device execution needs only the component constructor. The server owns
// the Session, Host, and Room-side recovery checks.
type opener interface {
	Open(context.Context, agent.Launch, bool) (agent.Component, error)
}
type turnFactory func(deviceTurn, string) opener

func deviceExecutor(root string, display progress, scope link.Scope, selectRuntime func(link.Job) (turnFactory, error)) link.Executor {
	return func(ctx context.Context, j link.Job, send link.Send) (result agent.TurnResult, err error) {
		progress := display.begin(j.ID)
		defer func() { progress.end(err) }()
		factory, err := selectRuntime(j)
		if err != nil {
			return result, err
		}
		gen := j.Binding.Generation
		if gen == "" || gen == "." || !filepath.IsLocal(gen) || gen != filepath.Base(gen) || strings.ContainsAny(gen, "\\:") || !scope.AllowsJob(j) {
			return result, link.ErrProtocol
		}
		member := j.Member != ""
		owner := j.Assignment
		if member {
			owner = j.Member
		} else if owner == "" || len(j.Parent) != 64 {
			return result, link.ErrProtocol
		}
		dir := filepath.Join(root, link.Fingerprint(owner))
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
		current := receipt{Backend: j.Backend, Runtime: j.Runtime, Operation: j.ID, Request: link.Digest(j)}
		if j.ClaimSession != "" && j.Backend == "" {
			current.Generation, current.ClaimSession = gen, j.ClaimSession
		}
		if scope.Members && j.Member != "" {
			current.Member = j.Member
		}
		if member && (!j.BriefActivity || scope.Members) {
			current.Generation = gen
			current.Boot = hostboot.Current()
		}
		if (old.Backend != current.Backend || old.Runtime != current.Runtime || old.Member != current.Member) && old.Operation != "" {
			return result, link.ErrUnsettled
		}
		if old.Operation == j.ID {
			if !old.Done {
				return result, link.ErrUnsettled
			}
			if old.Request != current.Request {
				return result, link.ErrProtocol
			}
			progress.line("复用已保存的本轮回执", false)
			return old.outcome()
		}
		current.WorkspaceID = old.WorkspaceID
		if old.Operation != "" && !old.Done {
			if !old.Isolated || current.ClaimSession == "" || gen == old.Generation || j.Resume || j.Recovery != nil {
				return result, link.ErrUnsettled
			}
			if _, e := os.Lstat(filepath.Join(state, gen)); !errors.Is(e, os.ErrNotExist) {
				return result, link.ErrUnsettled
			}
			if err = writer.Save(filepath.Join(dir, "isolated-"+link.Fingerprint(old.Operation)+".json"), old, 4<<20); err != nil {
				return result, link.ErrUnsettled
			}
			if !member {
				current.WorkspaceID = j.ID
			}
		}
		// Keep the baseline and backup with the new workspace. Never rename
		// or clean a directory that a detached command might still use.
		baseDir := dir
		if current.WorkspaceID != "" {
			baseDir = filepath.Join(dir, "run-"+link.Fingerprint(current.WorkspaceID))
			if err = link.PrivateDirectory(baseDir); err != nil {
				return result, err
			}
		}
		t := deviceTurn{tools: j.Tools, progress: progress, dir: filepath.Join(baseDir, "workspace"), send: send}
		if j.RunningInput {
			t.updates = t.roomUpdates(j)
		}
		if current.Member != "" {
			t.dir = filepath.Join(dir, "workspace-"+link.Fingerprint(gen))
		}
		var recovered agent.Factory
		var missing bool
		if r := j.Recovery; r != nil {
			// Reject mismatches before replacing the only local exit receipt.
			if old.Operation != r.Operation || old.Request != r.Request || old.Generation != r.Generation ||
				!old.Done || !old.Failed || old.Failure != r.ExitFailure() || link.Digest(old.Result) != link.Digest(agent.TurnResult{}) {
				return result, link.ErrProtocol
			}
			if r.Released && (old.Interrupted == nil || *old.Interrupted != *r.WorkExit()) || !r.Released && old.Interrupted != nil {
				return result, link.ErrProtocol
			}
			if r.Released && j.Backend == link.Claude {
				previous := j.Binding
				previous.Generation = r.Generation
				f, ok := factory(t, current.Request).(claude.Factory)
				if !ok {
					return result, link.ErrProtocol
				}
				missing, err = f.CheckReleased(filepath.Join(state, r.Generation), filepath.Join(dir, "workspace-"+link.Fingerprint(r.Generation)), previous, r.Call, r.OriginalBody, r.Supplemental)
				if err != nil {
					return result, err
				}
			}
			if j.CodexPageRecovery() {
				recovered, missing, err = t.recoverCodexPage(factory(t, current.Request), j, dir)
				if err != nil {
					return result, err
				}
			}
			if (j.CodexPageRecovery() || r.Released) && !j.Resume && missing != (r.ExitFailure() == link.ErrMemberHistoryMissing.Error()) {
				return result, link.ErrProtocol
			}
		}
		if current.Member != "" && gen != old.Generation {
			// A generation with an existing directory cannot be revived after
			// rotation. Reject it before replacing the current owner's receipt.
			if _, err := os.Lstat(filepath.Join(state, gen)); !errors.Is(err, os.ErrNotExist) || j.Resume {
				return result, link.ErrProtocol
			}
		}
		if err = writer.Save(log, current, 4<<20); err != nil {
			return result, err
		}
		defer func() {
			if errors.Is(err, agent.ErrExitPending) {
				err = errors.Join(err, link.ErrUnsettled)
			} else if current.ClaimSession != "" && errors.Is(err, codex.ErrServerLost) && ctx.Err() == nil {
				current.Isolated = true
				result, err = agent.TurnResult{}, &link.Isolation{Request: current.Request}
				if writer.Save(log, current, 4<<20) != nil {
					err = link.ErrUnsettled
				}
			} else {
				current.Done = true
				current.Boot = nil
				current.Result = result
				current.Failed = err != nil
				if err != nil {
					current.Failure = link.TurnFailure(err)
					if x, ok := err.(*link.WorkExit); ok {
						current.Interrupted = x
					}
					if err == link.ErrMemberHistoryMissing {
						current.Interrupted = old.Interrupted
					}
				}
				if e := writer.Save(log, current, 4<<20); e != nil {
					err = errors.Join(err, e, link.ErrUnsettled)
				}
			}
		}()
		if missing && j.Resume {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			return result, link.ErrMemberHistoryMissing
		}
		progress.line("收到任务，准备工作区", false)
		if !display.quiet {
			watching, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); progress.remind(watching) }()
			defer func() { cancel(); <-done }()
		}
		l := agent.Launch{ExecutionBinding: j.Binding, Workspace: t.dir, StateDir: filepath.Join(state, gen), Instructions: j.Instructions, TurnTimeout: link.TurnTimeout}
		request := ""
		if member {
			if err = link.PrivateDirectory(t.dir); err != nil {
				return result, err
			}
			if !j.BriefActivity || scope.Members {
				request = current.Request
			}
		} else {
			if e = t.prepare(ctx, j, writer); e != nil {
				return result, errors.Join(e, link.ErrWorkspacePreparation)
			}
			l.ToolEnv = map[string]string{"TEAMX_ASSIGNMENT_ID": j.Assignment}
		}
		var f opener = recovered
		if f == nil {
			f = factory(t, request)
		}
		info, e := os.Lstat(l.StateDir)
		if e != nil && (!errors.Is(e, os.ErrNotExist) || j.Resume) || e == nil && !info.IsDir() {
			return result, link.ErrSource
		}
		if e == nil {
			progress.line("恢复会话", false)
		} else {
			progress.line("启动会话", false)
		}
		c, e := f.Open(ctx, l, e == nil)
		if c != nil {
			defer func() {
				if closeErr := c.Close(context.Background()); closeErr != nil {
					err = errors.Join(err, closeErr)
				}
			}()
		}
		if e != nil {
			if missing, ok := e.(*claude.MissingHistory); ok && c == nil && ctx.Err() == nil && j.Resume && j.Recovery != nil &&
				!j.Recovery.Released && !j.SelectionRecovery() && missing.Call == j.Call && missing.Body == j.Recovery.ContextDigest {
				return result, link.ErrMemberHistoryMissing
			}
			return result, e
		}
		var page *agent.RoomPage
		if j.Call != "" {
			page = t.memberPage(j, j.Call, j.Inbox, j.Selection)
			page.Previous = j.Previous
			if j.Resume && j.Recovery != nil && j.Recovery.Released {
				page.Previous = &agent.ClosedPage{Call: j.Recovery.Call, BodySHA256: j.Recovery.OriginalBody}
			}
		}
		if reader, ok := c.(agent.ActivityReader); ok && (!member || j.BriefActivity) {
			reporting, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); reportActivity(reporting, reader, j.ToolTiming, send) }()
			defer func() { cancel(); <-done }()
		}
		r, err := c.(agent.PageComponent).RunPage(ctx, j.Prompt, page)
		// No work outcome can replace the missing exit receipt.
		exitPending := errors.Is(err, agent.ErrExitPending)
		if j.Work != "" && err != nil && !exitPending {
			// The component verifies its own settled native history. An arbitrary
			// turn failure, an old page or a work grant by itself proves nothing.
			if reader, ok := c.(interface {
				InterruptedPage() (agent.ClosedPage, bool)
			}); ok {
				page, supplemental := reader.InterruptedPage()
				interrupted := ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, codex.ErrMemberChannel) || errors.Is(err, membertools.ErrChannel)
				if page.Call != "" && (supplemental && j.RunningInput && page.Call != j.Call || !supplemental && page.Call == j.Call && interrupted) {
					return agent.TurnResult{}, &link.WorkExit{Work: j.Work, Call: page.Call, Body: page.BodySHA256, Supplemental: supplemental}
				}
			}
		}
		if !exitPending && scope.Members && j.Member != "" && (errors.Is(err, codex.ErrMemberWorkPending) || errors.Is(err, claude.ErrWorkPending)) {
			err = link.ErrMemberWorkPending
		}
		if member {
			out := agent.TurnResult{StopReason: r.StopReason}
			if j.BriefActivity {
				out = link.ToolActivity(r, j.ToolTiming)
				out.StopReason = r.StopReason
			}
			return out, err
		}
		return link.FinishActivity(r, j.ToolTiming), err
	}
}

func (t deviceTurn) memberPage(j link.Job, call string, directory *string, selection string) *agent.RoomPage {
	page := &agent.RoomPage{Call: call}
	if j.Tools == link.MemberMaterials && j.Recovery == nil {
		page.Authorize = func(ctx context.Context) error {
			_, err := t.call(ctx, link.Event{Kind: "authorize", Call: call})
			return err
		}
	}
	page.Read = func(ctx context.Context) (agent.PageContent, error) {
		kind := "page"
		if directory != nil {
			if selection != link.AdvanceRoom {
				return agent.PageContent{}, link.ErrProtocol
			}
			kind = "inbox_page"
		}
		v, err := t.call(ctx, link.Event{Kind: kind, Call: call})
		if err != nil {
			return agent.PageContent{}, err
		}
		if v.Page == nil || v.Page.PNG != "" && (j.Tools != link.MemberMaterials || j.Recovery != nil) || j.Recovery != nil && call == j.Call && (v.Page.More || link.Fingerprint(v.Page.Body) != j.Recovery.ContextDigest) {
			return agent.PageContent{}, link.ErrProtocol
		}
		return *v.Page, nil
	}
	page.Confirm = func(ctx context.Context, id, body string) error {
		if id != call || call == j.Call && j.Recovery != nil && link.Fingerprint(body) != j.Recovery.ContextDigest {
			return link.ErrProtocol
		}
		v, err := t.call(ctx, link.Event{Kind: "proof", Call: call, Body: body})
		if err != nil {
			return err
		}
		if n := v.Next; n != nil {
			if selection == "" || len(n.Call) != 26 || n.Call == call || n.Directory == "" || len(n.Directory) > 32<<10 || n.Selection != link.RequiredRoom && n.Selection != link.OptionalInput {
				return link.ErrProtocol
			}
			page.Next = t.memberPage(j, n.Call, &n.Directory, n.Selection)
		} else if selection != "" {
			return link.ErrProtocol
		}
		return nil
	}
	if directory == nil {
		return page
	}
	page.Inbox = &agent.RoomInbox{Advance: selection == link.AdvanceRoom, Directory: *directory, Call: func(ctx context.Context, name, args string) (agent.PageContent, error) {
		if *directory == "" || selection == link.AdvanceRoom {
			return agent.PageContent{}, link.ErrProtocol
		}
		id := call
		switch name {
		case "inbox_list", "inbox_read":
			if j.RunningInput && call != j.Call && name == "inbox_list" {
				q, err := inputstream.DecodeList([]byte(args))
				if err != nil || q.Cursor != "" {
					return agent.PageContent{}, link.ErrProtocol
				}
				v, err := t.call(ctx, link.Event{Kind: "input_update", Call: j.Call})
				if err != nil || v.Update == nil || v.Update.Call != call {
					return agent.PageContent{}, link.ErrAuthorization
				}
				return agent.PageContent{Body: *directory}, nil
			}
		case "inbox_authorize":
			id = j.Call
		default:
			return agent.PageContent{}, link.ErrProtocol
		}
		v, err := t.call(ctx, link.Event{Kind: name, Call: id, Input: args})
		if err != nil {
			return agent.PageContent{}, err
		}
		if name == "inbox_read" {
			if v.Page == nil || v.Page.PNG != "" || v.Page.Body == "" {
				return agent.PageContent{}, link.ErrProtocol
			}
			return *v.Page, nil
		}
		return agent.PageContent{Body: v.Output}, nil
	}}
	if selection == link.OptionalInput {
		page.Inbox.End = func(ctx context.Context) error {
			_, err := t.call(ctx, link.Event{Kind: "inbox_done", Call: call})
			return err
		}
	}
	return page
}
