package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/claude"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

func TestMemberToolReply(t *testing.T) {
	const args = `{"text":"reply","reply_to":1}`
	for _, tc := range []struct {
		reply link.Reply
		err   error
	}{
		{link.Reply{Output: "published"}, nil},
		{link.Reply{Failure: "not sent"}, nil},
		{link.Reply{Failure: link.PublicationUnknown}, nil},
		{link.Reply{}, io.ErrUnexpectedEOF},
	} {
		calls := 0
		turn := deviceTurn{send: func(_ context.Context, e link.Event) (link.Reply, error) {
			calls++
			if e.Kind != "cli" || e.Call != "native" || len(e.Args) != 1 || e.Args[0] != "send" || e.Input != args {
				t.Fatal("changed member event", e)
			}
			return tc.reply, tc.err
		}}
		got, err := turn.memberTool(t.Context(), "native", "send", args)
		if calls != 1 || got != tc.reply.Output {
			t.Fatal(calls, got)
		}
		if tc.err != nil || tc.reply.Failure == link.PublicationUnknown {
			if !errors.Is(err, codex.ErrMemberChannel) {
				t.Fatal("uncertain send must stop work", err)
			}
		} else if (err != nil) != (tc.reply.Failure != "") || err != nil && err.Error() != tc.reply.Failure {
			t.Fatal("unexpected tool failure", err)
		}
	}
}

func TestDeviceCheckAndUpload(t *testing.T) {
	root := t.TempDir()
	base := link.Tree{"file": {Data: []byte("before")}}
	if e := base.Materialize(root); e != nil {
		t.Fatal(e)
	}
	events := []link.Event{}
	snapshot, err := link.Scan(root, false)
	if err != nil {
		t.Fatal(err)
	}
	var lines bytes.Buffer
	turn := deviceTurn{progress: progress{emit: func(s string) { lines.WriteString(s + "\n") }}.begin("original"), base: snapshot.Files, dir: root, send: func(_ context.Context, e link.Event) (link.Reply, error) {
		events = append(events, e)
		return link.Reply{Revision: 42}, nil
	}}
	check := func(args []string) (string, int, error) {
		return "", 0, os.WriteFile(filepath.Join(root, "file"), []byte("after"), 0600)
	}
	if _, err := turn.cli(t.Context(), []string{"status", "--check", "--", "test"}, "", check); err == nil || len(events) != 1 || events[0].Kind != "observe" {
		t.Fatal("changed inputs were certified")
	}
	if _, err := turn.cli(t.Context(), []string{"submit_delivery", "--id", "original"}, "{}", nil); err != nil || len(events) != 3 || events[1].Kind != "upload" || events[2].Kind != "cli" || string(events[1].Delta.Put["file"].Data) != "after" {
		t.Fatal("upload not bound", err)
	}
	if !strings.Contains(lines.String(), "已提交交付物，涉及 1 个文件") || strings.Count(lines.String(), "\n") != 3 || strings.Contains(lines.String(), "检查通过") || strings.Contains(lines.String(), "original") {
		t.Fatal(lines.String())
	}
}
func TestRecoverOnlyJoinedTurn(t *testing.T) {
	root := t.TempDir()
	writer := persistence.NewWriter(persistence.DefaultOperations())
	dir := filepath.Join(root, link.Fingerprint("author"))
	if err := link.PrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	for _, done := range []bool{false, true} {
		r := receipt{Operation: "original", Done: done, Result: agent.TurnResult{Text: "receipt"}}
		if err := writer.Save(filepath.Join(dir, "receipt.json"), r, 4096); err != nil {
			t.Fatal(err)
		}
		if _, err := recoverAssignment(root, link.Turn{ID: "different", Assignment: "author"}); !errors.Is(err, link.ErrUnsettled) {
			t.Fatal("wrong operation settled")
		}
		if _, err := recoverAssignment(root, link.Turn{ID: "original", Assignment: "peer"}); !errors.Is(err, link.ErrUnsettled) {
			t.Fatal("wrong assignment settled")
		}
		result, err := recoverAssignment(root, link.Turn{ID: "original", Assignment: "author"})
		if done && (err != nil || result.Text != "receipt") || !done && !errors.Is(err, link.ErrUnsettled) {
			t.Fatal(err)
		}
	}
	assignment := link.Turn{Runtime: "work", ID: "original", Assignment: "author", Request: "digest"}
	if err := writer.Save(filepath.Join(dir, "receipt.json"), receipt{Operation: assignment.ID, Runtime: assignment.Runtime, Request: assignment.Request, Done: true}, 4096); err != nil {
		t.Fatal(err)
	}
	if _, err := recoverAssignment(root, assignment); err != nil {
		t.Fatal("lost named receipt", err)
	}
	assignment.Request = "other"
	if _, err := recoverAssignment(root, assignment); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("wrong request settled")
	}
	if _, err := recoverAssignment(root, link.Turn{ID: assignment.ID, Assignment: assignment.Assignment}); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("legacy turn adopted named receipt")
	}
	turn := link.Turn{Member: "author", ID: "original", Request: "request", Generation: "first", Reconcile: true}
	saved := receipt{Member: turn.Member, Operation: turn.ID, Request: turn.Request, Generation: turn.Generation, Done: true}
	if err := writer.Save(filepath.Join(dir, "receipt.json"), saved, 4096); err != nil {
		t.Fatal(err)
	}
	if _, err := recoverAssignment(root, link.Turn{ID: turn.ID, Assignment: "author"}); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("member settled as assignment")
	}
	if _, err := recoverMember(root, "author", turn, ""); err != nil {
		t.Fatal(err)
	}
	// A lost finish after work started must retain the exact page proof.
	// A generic turn failure cannot identify the interrupted work.
	proof := link.WorkExit{Work: rand.Text(), Call: rand.Text(), Body: link.Fingerprint("original page")}
	saved.Failed, saved.Failure, saved.Interrupted = true, link.WorkInterrupted, &proof
	if err := writer.Save(filepath.Join(dir, "receipt.json"), saved, 4096); err != nil {
		t.Fatal(err)
	}
	result, err := recoverMember(root, turn.Member, turn, "")
	exit, ok := err.(*link.WorkExit)
	if !ok || *exit != proof || link.Digest(result) != link.Digest(agent.TurnResult{}) {
		t.Fatal("lost interrupted member receipt", err)
	}
	for _, change := range []func(*link.Turn){
		func(v *link.Turn) { v.ID = "different" },
		func(v *link.Turn) { v.Generation = "second" },
		func(v *link.Turn) { v.Request = "changed" },
		func(v *link.Turn) { v.Member = "another" },
		func(v *link.Turn) { v.Runtime = "work" },
	} {
		other := turn
		change(&other)
		if _, err := recoverMember(root, "author", other, ""); !errors.Is(err, link.ErrUnsettled) {
			t.Fatal("wrong member receipt")
		}
	}
	for _, tc := range []struct {
		err  error
		code string
	}{
		{errors.Join(link.ErrSnapshotDownload, errors.New("private/path")), "worker_snapshot_download"},
		{errors.Join(link.ErrSnapshotDownload, link.ErrSource), "worker_snapshot_invalid"},
		{errors.Join(link.ErrWorkspacePreparation, link.ErrSource), "worker_workspace_failed"},
		{errors.New("private/path"), "worker_turn_failed"},
	} {
		r := receipt{Operation: "original", Done: true, Failed: true, Failure: link.TurnFailure(tc.err)}
		if err := writer.Save(filepath.Join(dir, "receipt.json"), r, 4096); err != nil {
			t.Fatal(err)
		}
		_, err := recoverAssignment(root, link.Turn{ID: "original", Assignment: "author"})
		if err == nil || r.Failure != tc.code || link.TurnFailure(err) != tc.code {
			t.Fatal(r.Failure, err)
		}
	}
}

func TestAssignmentBaseline(t *testing.T) {
	server := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "workspace")
	writer := persistence.NewWriter(persistence.DefaultOperations())
	downloads := 0
	prepare := func(content string, broken bool) (deviceTurn, error) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(server, "file"), []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
		snap, err := link.Scan(server, true)
		if err != nil {
			t.Fatal(err)
		}
		digest := link.Digest(snap.Files)
		turn := deviceTurn{dir: workspace, send: func(ctx context.Context, e link.Event) (link.Reply, error) {
			downloads++
			var b bytes.Buffer
			if err := snap.WriteArchive(ctx, &b); err != nil {
				t.Fatal(err)
			}
			if broken {
				if err := e.Receive(bytes.NewReader(b.Bytes()[:b.Len()-1])); !errors.Is(err, link.ErrSource) {
					t.Fatal("truncated archive accepted", err)
				}
				if paths, err := filepath.Glob(filepath.Join(filepath.Dir(workspace), "source-*")); err != nil || len(paths) != 0 {
					t.Fatal("partial download left on disk", paths, err)
				}
				if data, err := os.ReadFile(filepath.Join(workspace, "file")); err != nil || string(data) != "local" {
					t.Fatal("original lost", err)
				}
				downloads++
			}
			return link.Reply{}, e.Receive(&b)
		}}
		err = turn.prepare(t.Context(), link.Job{Parent: digest, SourceDigest: digest, Resume: downloads > 0}, writer)
		return turn, err
	}
	if _, err := prepare("initial", false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(workspace, "file")
	if err := os.WriteFile(file, []byte("local"), 0700); err != nil {
		t.Fatal(err)
	}
	turn, err := prepare("initial", false)
	if err != nil || downloads != 1 {
		t.Fatal("duplicate download", err)
	}
	current, err := link.Scan(workspace, false)
	if err != nil {
		t.Fatal(err)
	}
	delta, err := turn.base.Diff(current)
	if err != nil || string(delta.Put["file"].Data) != "local" || !delta.Put["file"].Executable {
		t.Fatal("lost local edit", err)
	}
	if _, err = prepare("other", false); !errors.Is(err, link.ErrSource) || downloads != 1 {
		t.Fatal("dirty workspace replaced", err)
	}
	if _, err = prepare("local", false); err != nil || downloads != 1 {
		t.Fatal("delivered version downloaded again", err)
	}
	if _, err = prepare("other", true); err != nil || downloads != 3 {
		t.Fatal("retry failed", err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "other" {
		t.Fatal("wrong version", err)
	}
}

type activityFixture chan agent.TurnResult

func (f activityFixture) Activity() (agent.TurnResult, bool) { return <-f, true }

func TestActivityReporting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f := make(activityFixture, 1)
		snapshot := func(status, second string) agent.TurnResult {
			r := agent.TurnResult{Text: "private", Thought: "private", Events: []agent.ActivityEvent{
				{Seq: 1, Kind: "text", Text: "private"},
				{Seq: 2, Kind: "tool", Tool: &agent.ToolUpdate{ID: "private", Title: "go test", Input: "private", Output: "private", Status: status, ElapsedMS: 1234}},
			}}
			if second != "" {
				r.Events = append(r.Events, agent.ActivityEvent{Seq: 3, Kind: "tool", Tool: &agent.ToolUpdate{Title: "git diff", Status: second}})
			}
			return r
		}
		var sent []link.Event
		go reportActivity(ctx, f, true, func(ctx context.Context, e link.Event) (link.Reply, error) {
			sent = append(sent, e)
			if len(sent) == 2 || len(sent) == 4 {
				return link.Reply{}, nil
			}
			return link.Reply{}, errors.New("offline")
		})
		synctest.Wait()
		advance := func(r agent.TurnResult) { f <- r; time.Sleep(3 * time.Second); synctest.Wait() }
		advance(snapshot("in_progress", ""))
		advance(snapshot("in_progress", ""))
		advance(snapshot("in_progress", ""))
		if len(sent) != 2 || sent[0].Kind != "activity" || len(sent[1].Result.Events) != 1 {
			t.Fatal(sent)
		}
		advance(snapshot("completed", "in_progress"))
		advance(snapshot("completed", "completed"))
		advance(snapshot("completed", "completed"))
		if len(sent) != 4 || len(sent[3].Result.Events) != 2 || sent[3].Result.Events[1].Tool.Status != "completed" {
			t.Fatal(sent)
		}
		for range 5 {
			advance(snapshot("failed", "completed"))
		}
		if len(sent) != 7 || len(sent[6].Result.Events) != 1 || sent[6].Result.Events[0].Seq != 2 {
			t.Fatal(sent)
		}
		b, _ := json.Marshal(sent)
		if bytes.Contains(b, []byte("private")) {
			t.Fatal("private activity crossed the wire")
		}
		final := link.FinishActivity(snapshot("completed", "completed"), true)
		if final.Text != "private" || final.Thought != "" || len(final.Events) != 2 || final.Events[0].Tool.Output != "" || final.Events[0].Tool.ElapsedMS != 1234 {
			t.Fatal(final)
		}
		for _, legacy := range []agent.TurnResult{link.ToolActivity(final, false), link.FinishActivity(final, false)} {
			encoded, err := json.Marshal(legacy)
			if err != nil || len(legacy.Events) != 2 || bytes.Contains(encoded, []byte("elapsedMs")) {
				t.Fatal("timing in legacy payload", err)
			}
		}
		for seq := uint64(4); seq <= link.MaxActivityEvents+4; seq++ {
			final.Events = append(final.Events, agent.ActivityEvent{Seq: seq, Kind: "tool", Tool: &agent.ToolUpdate{Title: "go test", Status: "completed"}})
		}
		if capped := link.FinishActivity(final, true); !capped.EventsTruncated || len(capped.Events) != link.MaxActivityEvents || capped.Events[0].Seq != 5 {
			t.Fatal("activity retention failed")
		}
	})
}

func TestTerminalProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var lines bytes.Buffer
		display, flush := terminalProgress(&lines, false)
		ctx, cancel := context.WithCancel(t.Context())
		a, b := display.begin("private-one"), display.begin("private-two")
		go a.remind(ctx)
		go b.remind(ctx)
		time.Sleep(time.Minute)
		b.line("执行检查", false)
		time.Sleep(90 * time.Second)
		synctest.Wait()
		cancel()
		synctest.Wait()
		a.end(context.Canceled)
		b.end(nil)
		display.receipt(link.Turn{ID: b.id}, true)
		display.receipt(link.Turn{ID: a.id, Reconcile: true}, true)
		flush()
		text := lines.String()
		first, second := link.Fingerprint(a.id)[:6], link.Fingerprint(b.id)[:6]
		if strings.Count(text, first) != 3 || !strings.Contains(text, "已收到补传的回执") || strings.Count(text, second) != 2 || strings.Count(text, "仍在执行") != 1 || !strings.Contains(text, "已取消") || strings.Contains(text, "private") {
			t.Fatal(text)
		}
	})
	var lines bytes.Buffer
	display, flush := terminalProgress(&lines, true)
	a := display.begin("private")
	a.line("执行检查", false)
	a.end(nil)
	display.receipt(link.Turn{ID: a.id}, true)
	a.end(errors.Join(link.ErrSnapshotDownload, errors.New("private")))
	display.receipt(link.Turn{ID: a.id}, false)
	flush()
	text := lines.String()
	if strings.Count(text, "\n") != 2 || !strings.Contains(text, "源码下载失败") || !strings.Contains(text, "未获服务端确认") || strings.Contains(text, "private") {
		t.Fatal(text)
	}
}

func TestSlowTerminalDoesNotBlockWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		display, flush := terminalProgress(writer, false)
		for range 512 {
			display.print("", "执行检查", false)
		}
		flush()
	})
}

// This device loses the proof response before releasing work. It never
// creates a native Session or holds onto the page for the next operation.
type interruptedPageDevice struct {
	agent.PageComponent
	opens            int
	runErr, closeErr error
}

func (d *interruptedPageDevice) Open(context.Context, agent.Launch, bool) (agent.Component, error) {
	d.opens++
	return d, nil
}

func (d *interruptedPageDevice) Close(context.Context) error { return d.closeErr }

func (d *interruptedPageDevice) RunPage(ctx context.Context, _ []agent.ContentBlock, page *agent.RoomPage) (agent.TurnResult, error) {
	content, err := page.Read(ctx)
	if err != nil || content.More || !errors.Is(page.Confirm(ctx, page.Call, content.Body), io.ErrUnexpectedEOF) {
		return agent.TurnResult{}, link.ErrProtocol
	}
	return agent.TurnResult{}, errors.Join(codex.ErrMemberWorkPending, d.runErr)
}

func TestMemberPendingReceiptWithoutSession(t *testing.T) {
	scope := link.Scope{Account: "user", Space: "space", Execution: true, Members: true}
	b := agent.ExecutionBinding{UserID: scope.Account, SpaceID: scope.Space, Generation: "gen",
		MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "agent", MembershipID: "member"}}
	job := link.Job{ID: rand.Text(), Member: link.MemberOwner(b), Binding: b, Call: rand.Text(), Instructions: "role", BriefActivity: true}
	d := &interruptedPageDevice{}
	executor := func(dir string) link.Executor {
		return deviceExecutor(dir, progress{quiet: true, emit: func(string) {}}, scope, func(link.Job) (turnFactory, error) {
			return func(deviceTurn, string) opener { return d }, nil
		})
	}
	root := t.TempDir()
	send := func(_ context.Context, e link.Event) (link.Reply, error) {
		if e.Call == job.Call && e.Kind == "page" {
			return link.Reply{Page: &agent.PageContent{Body: "request"}}, nil
		}
		if e.Call == job.Call && e.Kind == "proof" && e.Body == "request" {
			return link.Reply{}, io.ErrUnexpectedEOF
		}
		return link.Reply{}, link.ErrProtocol
	}
	_, err := executor(root)(t.Context(), job, send)
	if !errors.Is(err, link.ErrMemberWorkPending) {
		t.Fatal("missing work outcome", err)
	}
	turn := link.Turn{ID: job.ID, Member: job.Member, Generation: b.Generation, Request: link.Digest(job)}
	if _, err := recoverMember(root, job.Member, turn, ""); err == nil || link.TurnFailure(err) != "member_work_pending" {
		t.Fatal("lost original exit receipt", err)
	}

	// A new operation writes its own receipt. Preserve the original evidence.
	retry := t.TempDir()
	owner := link.Fingerprint(job.Member)
	if err := link.PrivateDirectory(filepath.Join(retry, owner)); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(owner, "receipt.json")
	data, err := os.ReadFile(filepath.Join(root, log))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(retry, log), data, 0600); err != nil {
		t.Fatal(err)
	}
	// With the new protocol a missing checkpoint cannot stand in for
	// positive evidence that only the original history file is missing.
	bound := job
	bound.ID, bound.Resume = rand.Text(), true
	bound.Recovery = &link.MemberRecovery{Operation: turn.ID, Request: turn.Request, Generation: turn.Generation, Work: rand.Text(), Call: job.Call,
		PreviousFailure: link.ErrMemberWorkPending.Error(), ContextDigest: link.Fingerprint("request"), OriginalBody: link.Fingerprint("request"), OriginalRole: link.Fingerprint(job.Instructions)}
	if !scope.AllowsJob(bound) {
		t.Fatal("invalid bound resume")
	}
	_, err = executor(root)(t.Context(), bound, nil)
	kept, readErr := os.ReadFile(filepath.Join(root, log))
	if !errors.Is(err, link.ErrProtocol) || readErr != nil || !bytes.Equal(kept, data) || d.opens != 1 {
		t.Fatal("unsupported factory replaced original exit", err, readErr)
	}
	resume := job
	resume.ID, resume.Resume = rand.Text(), true
	if _, err := executor(retry)(t.Context(), resume, nil); !errors.Is(err, link.ErrSource) || d.opens != 1 {
		t.Fatal("missing native session must stop before Open", err, d.opens)
	}

	// A page outcome cannot stand in for a missing process exit, whether
	// the component reported it during RunPage or Close.
	for _, device := range []*interruptedPageDevice{
		{runErr: codex.ErrPending}, {runErr: claude.ErrPending}, {closeErr: agent.ErrExitPending},
	} {
		dir := t.TempDir()
		d = device
		if _, err := executor(dir)(t.Context(), job, send); !errors.Is(err, link.ErrUnsettled) || !errors.Is(err, agent.ErrExitPending) {
			t.Fatal("lost pending exit", err)
		}
		if _, err := recoverMember(dir, turn.Member, turn, ""); !errors.Is(err, link.ErrUnsettled) {
			t.Fatal("recorded a completed exit", err)
		}
	}
}

func TestMemberRecoveryRequiresOriginalExit(t *testing.T) {
	scope := link.Scope{Account: "user", Space: "space", Execution: true, Members: true}
	binding := agent.ExecutionBinding{UserID: scope.Account, SpaceID: scope.Space, Generation: "next",
		MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "room", RoomInstance: "one"}, AgentID: "assistant", MembershipID: "member"}}
	r := link.MemberRecovery{Operation: rand.Text(), Request: link.Digest("original"), Generation: "first", Work: rand.Text(), Call: rand.Text(), ContextDigest: link.Fingerprint("confirmed")}
	j := link.Job{Member: link.MemberOwner(binding), Runtime: "writer", BriefActivity: true, Backend: link.Claude, Model: "text", Instructions: "role", Binding: binding, ID: rand.Text(), Call: rand.Text(), Recovery: &r}
	if !scope.AllowsJob(j) {
		t.Fatal("invalid recovery job")
	}
	resume := j
	resume.Resume, resume.Call, resume.Binding.Generation = true, r.Call, r.Generation
	r.PreviousFailure = link.ErrMemberWorkPending.Error()
	if !scope.AllowsJob(resume) {
		t.Fatal("bound reproof rejected")
	}
	r.PreviousFailure = link.ErrMemberHistoryMissing.Error()
	if scope.AllowsJob(resume) {
		t.Fatal("looped back to unavailable thread")
	}
	r.PreviousFailure = "worker_turn_failed"
	if scope.AllowsJob(j) {
		t.Fatal("generic failure cannot transfer work")
	}
	r.PreviousFailure = ""
	for _, mutate := range []func(*link.Job){
		func(v *link.Job) { v.Resume = true }, func(v *link.Job) { v.Binding.Generation = r.Generation },
		func(v *link.Job) { v.Call = r.Call }, func(v *link.Job) { v.Assignment = "assignment" },
		func(v *link.Job) { v.Backend = "" }, func(v *link.Job) { v.Tools = link.MemberReadTools },
	} {
		v := j
		mutate(&v)
		if scope.AllowsJob(v) {
			t.Fatal("mixed work admitted")
		}
	}
	root := t.TempDir()
	device := &interruptedPageDevice{}
	exec := deviceExecutor(root, progress{quiet: true, emit: func(string) {}}, scope, func(link.Job) (turnFactory, error) {
		return func(deviceTurn, string) opener { return device }, nil
	})
	dir := filepath.Join(root, link.Fingerprint(j.Member))
	if err := link.PrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "receipt.json")
	prior := receipt{Member: j.Member, Runtime: j.Runtime, Backend: j.Backend, Operation: r.Operation, Request: r.Request, Generation: r.Generation, Done: true, Failed: true, Failure: link.ErrMemberWorkPending.Error()}
	for _, change := range []func(*receipt){
		func(v *receipt) { v.Request = link.Digest("other") }, func(v *receipt) { v.Operation = rand.Text() }, func(v *receipt) { v.Generation = "another" },
		func(v *receipt) { v.Failure = link.ErrMemberHistoryMissing.Error() },
		func(v *receipt) { v.Interrupted = &link.WorkExit{Work: r.Work, Call: r.Call, Body: r.ContextDigest} },
		func(v *receipt) { v.Failure = "worker_turn_failed" }, func(v *receipt) { v.Result.StopReason = "end_turn" }, func(v *receipt) { v.Done = false },
	} {
		bad := prior
		change(&bad)
		data, _ := json.Marshal(bad)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		_, err := exec(t.Context(), j, nil)
		kept, e := os.ReadFile(path)
		if err == nil || device.opens != 0 || e != nil || !bytes.Equal(kept, data) {
			t.Fatal("replaced unverified receipt", err, e)
		}
	}
	data, _ := json.Marshal(prior)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	_, err := exec(t.Context(), j, func(_ context.Context, e link.Event) (link.Reply, error) {
		if e.Kind != "page" || e.Call != j.Call {
			t.Error("unexpected proof")
		}
		return link.Reply{Page: &agent.PageContent{Body: "different"}}, nil
	})
	if !errors.Is(err, link.ErrProtocol) || device.opens != 1 {
		t.Fatal("accepted changed context", err)
	}
}

func TestAssignmentTakeover(t *testing.T) {
	root := t.TempDir()
	turn := link.Turn{ID: rand.Text(), Assignment: "author", Runtime: "current", Reconcile: true, Request: link.Fingerprint("original")}
	dir := filepath.Join(root, link.Fingerprint(turn.Assignment))
	workspace := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(dir, "receipt.json")
	r := receipt{ClaimSession: rand.Text(), Operation: turn.ID, Runtime: turn.Runtime, Request: turn.Request, Generation: "original"}
	if err := persistence.NewWriter(persistence.DefaultOperations()).Save(receiptPath, r, 4<<20); err != nil {
		t.Fatal(err)
	}
	session := rand.Text()
	if _, err := reconcileExecution(root, turn, r.ClaimSession); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("same Worker", err)
	}
	wrong := turn
	wrong.Request = link.Fingerprint("changed")
	if _, err := reconcileExecution(root, wrong, session); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("changed request", err)
	}
	for range 2 {
		_, err := reconcileExecution(root, turn, session)
		var isolated *link.Isolation
		if !errors.As(err, &isolated) || isolated.Request != r.Request {
			t.Fatal("missing durable isolation", err)
		}
	}
	if _, err := recoverAssignment(root, turn); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("reported exit", err)
	}
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "file"), []byte("clean"), 0600); err != nil {
		t.Fatal(err)
	}
	snap, err := link.Scan(source, true)
	if err != nil {
		t.Fatal(err)
	}
	var opened string
	exec := deviceExecutor(root, progress{quiet: true, emit: func(string) {}}, link.Scope{Execution: true, Repository: "repo", Space: "space", Account: "owner"}, func(link.Job) (turnFactory, error) {
		return func(d deviceTurn, _ string) opener { opened = d.dir; return &interruptedPageDevice{} }, nil
	})
	send := func(ctx context.Context, e link.Event) (link.Reply, error) {
		switch e.Kind {
		case "source":
			var b bytes.Buffer
			if err := snap.WriteArchive(ctx, &b); err != nil {
				return link.Reply{}, err
			}
			return link.Reply{}, e.Receive(&b)
		case "page":
			return link.Reply{Page: &agent.PageContent{Body: "body"}}, nil
		case "proof":
			return link.Reply{}, io.ErrUnexpectedEOF
		}
		return link.Reply{}, link.ErrProtocol
	}
	j := link.Job{ID: rand.Text(), Assignment: turn.Assignment, Runtime: turn.Runtime, ClaimSession: session, Parent: link.Fingerprint("base"), Call: rand.Text(), SourceDigest: link.Digest(snap.Files), Binding: agent.ExecutionBinding{Generation: r.Generation}}
	if _, err = exec(t.Context(), j, send); !errors.Is(err, link.ErrUnsettled) || opened != "" {
		t.Fatal("old generation reopened", err)
	}
	j.Binding.Generation = "replacement"
	if _, err = exec(t.Context(), j, send); !errors.Is(err, codex.ErrMemberWorkPending) || opened == "" || opened == workspace {
		t.Fatal("replacement", opened, err)
	}
	if err = os.WriteFile(filepath.Join(workspace, "file"), []byte("late"), 0600); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(opened, "file")); err != nil || string(data) != "clean" {
		t.Fatal("old writer affected replacement", string(data), err)
	}
}
