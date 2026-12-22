//go:build e2e

package codex

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
)

// An injected message can survive process exit without any native Turn.
// Only synthetic inputs in the private probe home are inspected.
func TestMemberStorage(t *testing.T) {
	w, ctx := probeWorker(t, "TEAMX_R0C4_PROBE", "Do not use tools. Answer only with the code in the previous user message.")
	call, code := rand.Text(), rand.Text()[:8]
	body := "The code is " + code + ".\n中文\n"
	err := w.withServer(ctx, func(s *server) error {
		th, e := w.attach(s, "receive")
		if e != nil {
			return e
		}
		w.v.Thread, w.v.AwaitingPage = th.ID, false
		return injectMessage(s, th.ID, call, body)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.injected(call, body); err != nil {
		t.Fatal(err)
	}
	err = w.withServer(ctx, func(s *server) error {
		read, e := candidateHistory(s, w.v.Thread)
		if e != nil {
			return e
		}
		var timeline struct{ Data []object }
		if e = s.call("thread/timeline/list", object{"threadId": w.v.Thread}, &timeline); e != nil {
			return e
		}
		th, e := w.attach(s, "worker")
		if e != nil {
			return e
		}
		t.Logf("read=%d timeline=%d resume=%d", len(read.Turns), len(timeline.Data), len(th.Turns))
		if e = w.injected(call, body); e != nil {
			return e
		}
		_, r, e := s.run(ctx, w.v.Thread, "worker", rand.Text(), "What is the code?", nil)
		if e != nil {
			return e
		}
		if strings.TrimSpace(r.Text) != code {
			return errProof
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A cached successful account/read must never mask a local credential
// change. The original login is read only, and the copy has no refresh token.
func TestMemberTrialLoginChange(t *testing.T) {
	for _, tc := range []struct{ mode, change string }{
		{"reuse", "removed"}, {"combined", "removed"}, {"combined", "switched"}, {"combined", "expired"},
	} {
		mode := tc.mode
		t.Run(mode+"/"+tc.change, func(t *testing.T) {
			w, ctx := probeWorker(t, "TEAMX_R0C4_PROBE", "Only reply OK. Do not use tools.")
			data, _, err := w.login()
			if err != nil {
				t.Fatal(err)
			}
			w.auth = filepath.Join(t.TempDir(), "auth.json")
			if err = os.WriteFile(w.auth, data, 0600); err != nil {
				t.Fatal(err)
			}
			confirmed, work := false, false
			w.measure = func(name string, d time.Duration) {
				if name == "thread" && confirmed && tc.change == "expired" {
					if e := os.WriteFile(w.auth, []byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"fixture","access_token":"x.eyJleHAiOjF9.x"}}`), 0600); e != nil {
						t.Fatal(e)
					}
				}
				if name == "work" {
					work = true
				}
			}
			page := &agent.RoomPage{Call: rand.Text(), Read: func(context.Context) (agent.PageContent, error) { return agent.PageContent{Body: "Reply OK."}, nil }}
			page.Confirm = func(_ context.Context, id, body string) error {
				if id != page.Call || body != "Reply OK." {
					return errProof
				}
				confirmed = true
				switch tc.change {
				case "expired":
					return nil // Change during the second attach.
				case "switched":
					return os.WriteFile(w.auth, []byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"another","access_token":"fixture"}}`), 0600)
				default:
					return os.Remove(w.auth)
				}
			}
			w.inject, w.reuse = mode == "combined", true
			_, err = w.RunPage(ctx, []agent.ContentBlock{{Type: "text", Text: "Do not proceed."}}, page)
			if !errors.Is(err, ErrLogin) || !confirmed || work {
				t.Fatal("credential loss did not stop work", err)
			}
			if err = w.Close(ctx); err != nil {
				t.Fatal(err)
			}
			if mode == "combined" && w.injected(page.Call, "Reply OK.") != nil {
				t.Fatal("lost injected message after process exit")
			}
			v, err := settledState(w.dir)
			if err != nil || v.Ready || !v.PendingWork || v.Call != page.Call || v.BodySHA256 != hashText("Reply OK.") {
				t.Fatal("lost confirmed input", err)
			}
		})
	}
}

func (w *worker) injected(call, body string) error {
	actual, err := w.rolloutBody(call, false)
	if err != nil || actual != body {
		return errProof
	}
	return nil
}
