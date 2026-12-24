//go:build e2e

package codex

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
)

func candidateWorker(t *testing.T) (*worker, context.Context) {
	t.Helper()
	return probeWorker(t, "TEAMX_R0C2_PROBE", "Only reply OK. Never use tools.")
}

func probeWorker(t *testing.T, gate, instructions string) (*worker, context.Context) {
	t.Helper()
	if os.Getenv(gate) != "1" {
		t.Skip("requires explicit isolated Codex probe")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	binary, auth := Paths()
	f := factory{
		binary: binary, auth: auth, measure: MeasurePhase,
		send: func(context.Context, string, string) (string, error) { return "", errProof },
	}
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	l := agent.Launch{
		Workspace: workspace, StateDir: filepath.Join(root, "probe"),
		ExecutionBinding: agent.ExecutionBinding{MemberIdentity: agent.MemberIdentity{MembershipID: "test"}, Generation: "probe"},
		Instructions:     instructions,
	}
	c, err := f.Open(ctx, l, false)
	if err != nil {
		t.Fatal(err)
	}
	w := c.(*worker)
	t.Cleanup(func() {
		if err := w.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	t.Log("version", w.v.Version)
	return w, ctx
}

// Gate both candidates on a new process reading the original thread. Never
// use a successful submission or a queued item as a Room receipt.
func candidateHistory(s *server, id string) (thread, error) {
	start := time.Now()
	var r struct{ Thread thread }
	if err := s.call("thread/read", object{"threadId": id, "includeTurns": true}, &r); err != nil {
		return thread{}, err
	}
	MeasurePhase("history", time.Since(start))
	if r.Thread.ID != id {
		return thread{}, errProof
	}
	return r.Thread, nil
}

func TestMemberCandidateInput(t *testing.T) {
	for _, method := range []string{"thread/inject_items", "thread/queue/add"} {
		t.Run(method, func(t *testing.T) {
			w, ctx := candidateWorker(t)
			call, body := rand.Text(), "test\n消息 "+rand.Text()+"\n"
			err := w.withServer(ctx, func(s *server) error {
				th, err := w.attach(s, "receive")
				if err != nil {
					return err
				}
				w.v.Thread, w.v.AwaitingPage = th.ID, false
				params := object{"threadId": th.ID}
				if method == "thread/inject_items" {
					params["items"] = []object{{"type": "message", "role": "user", "id": call, "content": []object{{"type": "input_text", "text": body}}}}
				} else {
					params["clientUserMessageId"] = call
					params["input"] = []object{{"type": "text", "text": body}}
				}
				var r struct {
					QueuedSubmission struct {
						ID, ClientUserMessageID string
						Input                   []struct{ Type, Text string }
					}
				}
				start := time.Now()
				if err := s.call(method, params, &r); err != nil {
					return err
				}
				MeasurePhase("submit", time.Since(start))
				q := r.QueuedSubmission
				if method == "thread/queue/add" && (q.ID == "" || q.ClientUserMessageID != call || len(q.Input) != 1 || q.Input[0].Type != "text" || q.Input[0].Text != body) {
					return errProof
				}
				return s.unsubscribe(th.ID)
			})
			if err != nil {
				t.Fatal(err)
			}
			err = w.withServer(ctx, func(s *server) error {
				id := w.v.Thread
				th, err := candidateHistory(s, id)
				if err != nil {
					return err
				}
				var turns struct {
					Data       []object
					NextCursor string
				}
				if err := s.call("thread/turns/list", object{"threadId": id, "itemsView": "full"}, &turns); err != nil {
					return err
				}
				if method == "thread/queue/add" {
					var q struct{ Data []object }
					if err := s.call("thread/queue/list", object{"threadId": id}, &q); err != nil {
						return err
					}
					t.Logf("restored_queue=%d", len(q.Data))
				}
				resumed, err := w.attach(s, "receive")
				if err != nil {
					return err
				}
				t.Logf("read=%d list=%d resume=%d", len(th.Turns), len(turns.Data), len(resumed.Turns))
				// Resume may show an interrupted turn missing from the independent
				// reads. Even giving it its own turn ID must not prove this page.
				if n := len(resumed.Turns); n > 0 {
					last := resumed.Turns[n-1]
					exact := resumed.verify(id, last.ID, call, body) == nil
					t.Logf("resume_exact=%t items=%d", exact, len(last.Items))
					if exact || method != "thread/queue/add" {
						return errors.New("resumed history changed, reassess input proof")
					}
				}
				if len(th.Turns) != 0 || len(turns.Data) != 0 || turns.NextCursor != "" {
					return errors.New("independent history changed, reassess input proof")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Compare only through the work permission check. No Room, send, or work
// turn is allowed in this probe. Both paths close the entire process group.
func TestMemberCandidateReuse(t *testing.T) {
	for _, mode := range []string{"fresh", "reuse"} {
		t.Run(mode, func(t *testing.T) {
			w, ctx := candidateWorker(t)
			call, body := rand.Text(), "Reply OK only. "+rand.Text()
			changed := LoginChanged(w.auth)
			check := func() error {
				if changed() {
					return ErrLogin
				}
				return w.v.runtimeID().check(w.binary)
			}
			var turn string
			verify := func(s *server) error {
				th, err := candidateHistory(s, w.v.Thread)
				if err != nil {
					return err
				}
				return th.verify(w.v.Thread, turn, call, body)
			}
			resume := func(s *server) error {
				native, err := w.attach(s, "worker")
				if err != nil {
					return err
				}
				return native.verify(w.v.Thread, turn, call, body)
			}
			err := w.withServer(ctx, func(s *server) error {
				th, err := w.attach(s, "receive")
				if err != nil {
					return err
				}
				w.v.Thread, w.v.AwaitingPage = th.ID, false
				start := time.Now()
				turn, _, err = s.run(ctx, th.ID, "receive", call, body, nil)
				if err != nil {
					return err
				}
				MeasurePhase("receive", time.Since(start))
				if mode == "fresh" {
					return nil
				}
				if err = s.unsubscribe(th.ID); err != nil {
					return err
				}
				// Use the same private home, without replacing the live server's login file.
				if err = check(); err != nil {
					return err
				}
				env := appServerEnv(ctx, w.dir, filepath.Join(w.dir, "native"))
				if err = w.serve(ctx, env, func(reader *server, _ int) error { return verify(reader) }); err != nil {
					return err
				}
				if err = check(); err != nil {
					return err
				}
				return resume(s)
			})
			if err == nil && mode == "fresh" {
				err = w.withServer(ctx, verify)
				if err == nil {
					err = w.withServer(ctx, resume)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Leave the idle thread attached after enqueue. Do not send queue/start
// or turn/start. Check whether the server itself starts a model turn.
func TestMemberCandidateQueue(t *testing.T) {
	w, ctx := candidateWorker(t)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	call, body := rand.Text(), "Reply OK only. "+rand.Text()
	var turn string
	err := w.withServer(ctx, func(s *server) error {
		th, err := w.attach(s, "receive")
		if err != nil {
			return err
		}
		w.v.Thread, w.v.AwaitingPage = th.ID, false
		start := time.Now()
		var reply object
		if err = s.call("thread/queue/add", object{"threadId": th.ID, "clientUserMessageId": call, "input": []object{{"type": "text", "text": body}}}, &reply); err != nil {
			return err
		}
		var stats SendStats
		for {
			m, err := s.next()
			if err != nil {
				return err
			}
			if m.ID != nil {
				return errProof
			}
			if m.Method == "turn/started" || m.Method == "turn/completed" {
				var v struct {
					ThreadID string
					Turn     struct{ ID, Status string }
				}
				if json.Unmarshal(m.Params, &v) != nil || v.ThreadID != th.ID || v.Turn.ID == "" {
					return errProof
				}
				if m.Method == "turn/started" {
					turn = v.Turn.ID
					MeasurePhase("automatic_start", time.Since(start))
					continue
				}
				stats.Report()
				MeasurePhase("automatic_end", time.Since(start))
				if turn != v.Turn.ID || v.Turn.Status != "completed" || stats.Updates == 0 || stats.Invalid || stats.Steps != 0 {
					return errProof
				}
				return nil
			}
			if turn != "" {
				stats.observe(m, th.ID, turn)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.withServer(ctx, func(s *server) error {
		th, err := candidateHistory(s, w.v.Thread)
		if err != nil {
			return err
		}
		return th.verify(w.v.Thread, turn, call, body)
	}); err != nil {
		t.Fatal(err)
	}
}
