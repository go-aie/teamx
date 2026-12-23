//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func baselineDialogue(t *testing.T) []memberExchange {
	code := os.Getenv("TEAMX_R0C_CODE")
	if !regexp.MustCompile("^[A-Z2-7]{7}$").MatchString(code) {
		t.Fatal("missing baseline code")
	}
	return append(dialogueWithCode(code)[:2], memberExchange{"请用一次 shell 执行 printf 71，不读写文件。只公开回复命令的输出。", "71"})
}

// The direct fixture substitutes only the device and link. The same server
// handler owns page delivery, proof, authorization and publication in B and C.
type localMember struct {
	runtime      codex.CheckedRuntime
	root, thread string
}

func (l *localMember) run(ctx context.Context, j link.Job, handle link.Send) (result agent.TurnResult, err error) {
	call := func(ctx context.Context, e link.Event) (link.Reply, error) {
		e.Operation = j.ID
		start := time.Now()
		defer func() { codex.MeasurePhase(e.Kind, time.Since(start)) }()
		return handle(ctx, e)
	}
	trial := os.Getenv("TEAMX_R0C4_MODE")
	f := l.runtime.MeasuredMemberFactory(trial, "", func(ctx context.Context, id, body string) (string, error) {
		v, e := call(ctx, link.Event{Kind: "cli", Call: id, Args: []string{"send"}, Input: body})
		return v.Output, e
	})
	launch := agent.Launch{
		ExecutionBinding: j.Binding, Instructions: j.Instructions, TurnTimeout: link.TurnTimeout,
		Workspace: filepath.Join(l.root, "workspace"), StateDir: filepath.Join(l.root, j.Binding.Generation),
	}
	c, err := f.Open(ctx, launch, j.Resume)
	if err != nil {
		if c != nil {
			err = errors.Join(err, c.Close(context.Background()))
		}
		return result, err
	}
	var digest string
	page := &agent.RoomPage{Call: j.Call, Read: func(ctx context.Context) (agent.PageContent, error) {
		reply, err := call(ctx, link.Event{Kind: "page", Call: j.Call})
		if err != nil {
			return agent.PageContent{}, err
		}
		if reply.Page == nil {
			return agent.PageContent{}, link.ErrProtocol
		}
		return *reply.Page, nil
	}, Confirm: func(ctx context.Context, id, body string) error {
		digest = link.Fingerprint(body)
		_, err := call(ctx, link.Event{Kind: "proof", Call: id, Body: body})
		return err
	}}
	r, err := c.(agent.PageComponent).RunPage(ctx, j.Prompt, page)
	err = errors.Join(err, c.Close(context.Background()))
	if err != nil {
		return result, err
	}
	thread, err := codex.MemberThread(launch.StateDir, j.Binding, j.Call, digest, r.StopReason == "end_turn", trial == "inject" || trial == "combined")
	if err != nil {
		return result, err
	}
	if j.Resume && thread != l.thread {
		return result, errors.New("local native thread changed")
	}
	l.thread = thread
	return agent.TurnResult{StopReason: r.StopReason}, nil
}

func newLocalMember(t *testing.T) *localMember {
	binary, auth := codex.Paths()
	runtime, err := codex.Preflight(t.Context(), binary, auth)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("runtime local", runtime.Version(), codex.Model)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "workspace"), 0700); err != nil {
		t.Fatal(err)
	}
	return &localMember{runtime: runtime, root: root}
}

// Reopen both stores between interruptions. The original operation supplies
// the call identity, never a new page or a second delivery to the model.
func TestRemoteCodexTrialRecovery(t *testing.T) {
	if os.Getenv("TEAMX_R0C5_PROBE") != "1" {
		t.Skip("isolated recovery with real Codex")
	}
	l := newLocalMember(t)
	code := rand.Text()[:7]
	h, s := newUnifiedReaderFixture(t, historyRoom(1, "只公开回复这个代号 "+code), 3*time.Minute)
	b := agent.ExecutionBinding{UserID: humanCaller.ID, SpaceID: "isolated", MemberIdentity: h.memberID("A", "generation-A"), Generation: "fixture-session"}
	launch := agent.Launch{ExecutionBinding: b, Instructions: memberGuide, Workspace: filepath.Join(l.root, "workspace"), StateDir: filepath.Join(l.root, b.Generation)}
	page := s.workerPage()
	prompt := []agent.ContentBlock{{Type: "text", Text: "Respond to the latest Room request now."}}
	var original agent.PageContent
	var sent PostReceipt
	reads, proofs, sends := 0, 0, 0
	read, confirm := page.Read, page.Confirm
	page.Read = func(ctx context.Context) (agent.PageContent, error) {
		reads++
		var err error
		original, err = read(ctx)
		return original, err
	}
	// A second working installation may start its own sessions but must
	// never take over the original generation.
	var upgrade agent.Factory
	if binary := os.Getenv("TEAMX_R0C_NEXT_BINARY"); binary != "" {
		_, auth := codex.Paths()
		next, err := codex.Preflight(h.ctx, binary, auth)
		if err != nil || next.Version() == l.runtime.Version() {
			t.Fatal("expected a different working installation", err)
		}
		t.Logf("original=%s upgrade=%s", l.runtime.Version(), next.Version())
		upgrade = next.MemberFactory(func(context.Context, string, string) (string, error) {
			return "", ErrIdentity
		})
	}
	lost := errors.New("proof response lost")
	for _, want := range []struct {
		stage         string
		proofs, sends int
		cursor        uint64
	}{
		{"before proof", 0, 0, 0},
		{"proof lost", 1, 0, 1},
		{"after proof", 2, 0, 1},
		{"after publish", 3, 1, 1},
		{"replay refused", 3, 1, 1},
	} {
		stage := want.stage
		resume := l.thread != ""
		if resume {
			h.reload(t, true)
			store, e := h.store.openPlatformInputStorage(b.MemberIdentity, storageAdapters())
			if e != nil {
				t.Fatal(e)
			}
			svc := &service{unifiedInputs: true, inputAdapters: storageAdapters(), store: h.store, info: ServiceInfo{RoomIdentity: h.id, ServiceEpoch: "fixture"}, room: h.addr}
			s, e = newInputSession(h.ctx, svc, store, b.Generation, 1, false, func(ctx context.Context) error { return ctx.Err() })
			if e != nil {
				t.Fatal(stage, e)
			}
			state, e := s.inputState(h.ctx)
			if e != nil || len(state.Calls) != 1 || len(state.Attempts) != 1 {
				t.Fatal("lost original call", e)
			}
			if _, ok := state.Calls[page.Call]; !ok {
				t.Fatal("call changed")
			}
			saved, e := s.readWorkerPage(h.ctx, page.Call)
			if e != nil || saved != original {
				t.Fatal("saved page mismatch", e)
			}
			original = saved
			confirm = func(ctx context.Context, id, body string) error {
				if id != page.Call || body != saved.Body {
					return ErrIdentity
				}
				digest, e := inputBodyDigest([]byte(body))
				if e != nil {
					return e
				}
				return s.receiveGroupBodies(ctx, id, []string{digest})
			}
		}
		ctx, cancel := context.WithCancel(h.ctx)
		page.Confirm = func(ctx context.Context, id, body string) error {
			if stage == "before proof" {
				cancel()
				return ctx.Err()
			}
			if err := confirm(ctx, id, body); err != nil {
				return err
			}
			proofs++
			switch stage {
			case "proof lost":
				return lost
			case "after proof":
				cancel()
			}
			return nil
		}
		f := l.runtime.MemberFactory(func(ctx context.Context, id, body string) (string, error) {
			sends++
			if stage != "after publish" || sends != 1 || body != code || s.check(ctx) != nil || s.confirmationError() != nil {
				return "", ErrIdentity
			}
			msg := h.post(agentCallerIdentity(b.MemberIdentity), link.Digest([]string{page.Call, id}), body)
			var err error
			sent, err = s.service.postMessage(ctx, msg)
			cancel()
			return "", err
		})
		c, err := f.Open(ctx, launch, resume)
		if err != nil {
			cancel()
			t.Fatal(stage, err)
		}
		_, err = c.(agent.PageComponent).RunPage(ctx, prompt, page)
		cancel()
		if e := c.Close(context.Background()); e != nil {
			t.Fatal(stage, e)
		}
		expected := context.Canceled
		switch stage {
		case "proof lost":
			expected = lost
		case "replay refused":
			expected = codex.ErrWorkReleased
		}
		if !errors.Is(err, expected) {
			t.Fatal(stage, "wrong interruption", err)
		}
		thread, e := codex.AuditMemberPage(launch.StateDir, b, page.Call, original.Body, want.sends == 1)
		if e != nil || thread == "" || resume && l.thread != thread {
			t.Fatal(stage, "missing original input", e)
		}
		l.thread = thread
		if stage == "before proof" || stage == "after proof" || stage == "after publish" {
			if upgrade != nil {
				c, err := upgrade.Open(h.ctx, launch, true)
				if c != nil {
					c.Close(context.Background())
					t.Fatal(stage, "different installation opened the session")
				}
				if err == nil || err.Error() != "Codex installation changed, restore the original package to resume" {
					t.Fatal(stage, "expected installation mismatch", err)
				}
				t.Log(stage, "upgrade rejected")
			}
			checkMemberHistoryDamage(t, launch, l.runtime.Version(), page.Call, original.Body, want.sends == 1)
		}
		snapshot, e := h.store.LoadRoom()
		if e != nil || reads != 1 || proofs != want.proofs || sends != want.sends || snapshot.Members[0].ReadThrough != want.cursor || snapshot.LatestSeq != uint64(1+sends) || (s.confirmationError() == nil) != (want.cursor == 1) {
			t.Fatal(stage, "wrong receipts", reads, proofs, sends, e)
		}
		if want.sends == 1 && (sent.Seq != 2 || snapshot.Messages[1].Text != code || snapshot.Messages[1].ClientMessageID != sent.ClientMessageID || snapshot.Messages[1].AuthorMembershipID != b.MembershipID) {
			t.Fatal(stage, "publication mismatch")
		}
		t.Logf("%s reads=%d proofs=%d sends=%d cursor=%d", stage, reads, proofs, sends, snapshot.Members[0].ReadThrough)
	}
}

// Every mutation is limited to the disposable generation. Reopen the same
// checkpoint after each fault without issuing another model request.
func checkMemberHistoryDamage(t *testing.T, l agent.Launch, version, call, body string, released bool) {
	t.Helper()
	paths, _ := filepath.Glob(filepath.Join(l.StateDir, "native/sessions/*/*/*/rollout-*.jsonl"))
	if len(paths) != 1 {
		t.Fatal("expected one native history")
	}
	path := paths[0]
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	audit := func() error {
		_, e := codex.AuditMemberPage(l.StateDir, l.ExecutionBinding, call, body, released)
		return e
	}
	if err = os.Remove(path); err != nil || audit() == nil {
		t.Fatal("missing history", err)
	}
	// A trailing settings record is otherwise allowed by the native reader.
	for name, damaged := range map[string][]byte{
		"version":         bytes.Replace(data, []byte(version), []byte(version+"-changed"), 1),
		"truncated":       data[:len(data)-1],
		"compacted":       append(bytes.Clone(data), []byte(`{"type":"compacted","payload":{}}`+"\n")...),
		"rolled back":     append(bytes.Clone(data), []byte(`{"type":"event_msg","payload":{"type":"thread_rolled_back"}}`+"\n")...),
		"changed history": append(bytes.Clone(data), []byte(`{"type":"event_msg","payload":{"type":"thread_settings_applied"}}`+"\n")...),
	} {
		if err = os.WriteFile(path, damaged, 0600); err != nil || audit() == nil {
			t.Fatal(name, err)
		}
	}
	if err = os.WriteFile(path, data, 0600); err != nil || audit() != nil {
		t.Fatal("original history did not recover", err)
	}
}
