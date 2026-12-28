//go:build e2e && (darwin || linux)

package claude

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
)

type localGateway func(*http.Request) (*http.Response, error)

func (g localGateway) RoundTrip(r *http.Request) (*http.Response, error) { return g(r) }

// Real CLI, synthetic model, no network or account. The final response is
// deliberately private. Only an MCP call could publish anything.
func TestClaudeReceiptLifecycle(t *testing.T) {
	binary := os.Getenv("TEAMX_A8A_CLAUDE")
	if binary == "" {
		t.Skip("requires Claude Code " + Version)
	}
	root := t.TempDir()
	token := filepath.Join(root, "token")
	if err := os.WriteFile(token, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(token, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(t.Context(), binary, token, false); !errors.Is(err, ErrLogin) {
		t.Fatal("accepted shared credential file", err)
	}
	if err := os.Chmod(token, 0600); err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	var requests atomic.Int32
	var grants atomic.Int32
	http.DefaultTransport = localGateway(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != gateway || r.Header.Get("Authorization") != "Bearer private" || grants.Load() != 2 {
			t.Error("unexpected forwarding")
		}
		requests.Add(1)
		return privateReply(r), nil
	})
	runtime, err := Check(t.Context(), binary, token, false)
	if err != nil {
		t.Fatal(err)
	}
	f := Factory{Runtime: runtime, Tools: membertools.RoomTextV1(), Call: func(context.Context, string, string, string) (string, error) {
		t.Error("unexpected tool")
		return "", errProof
	}, Authorize: func(ctx context.Context) error { grants.Add(1); return ctx.Err() }}
	l := agent.Launch{ExecutionBinding: agent.ExecutionBinding{Generation: "gen"}, Workspace: t.TempDir(), StateDir: filepath.Join(root, "gen"), Instructions: "Only reply privately.", TurnTimeout: 30 * time.Second}
	read := 0
	var call string
	for i := range 3 {
		if i < 2 {
			call = rand.Text()
		}
		f.Request = digest(rand.Text())
		c, err := f.Open(t.Context(), l, i > 0)
		if err != nil {
			t.Fatal(err)
		}
		p := &agent.RoomPage{Call: call, Read: func(context.Context) (agent.PageContent, error) {
			read++
			return agent.PageContent{Body: call, More: i == 0}, nil
		}, Confirm: func(_ context.Context, id, body string) error {
			if id != call || body != call || requests.Load() != 0 {
				t.Error("premature work or wrong page")
			}
			if i == 1 {
				return errors.New("lost acknowledgement")
			}
			return nil
		}}
		r, err := c.(agent.PageComponent).RunPage(t.Context(), nil, p)
		_, exit := MemberExit(l.StateDir, f.Request)
		if i == 1 {
			if !errors.Is(err, ErrWorkPending) || exit == nil {
				t.Fatal("lost pending work", err, exit)
			}
			// The adapter checkpoint alone cannot restore the original thread.
			// Keep the complete session untouched for the next iteration.
			checkpoint, err := os.ReadFile(filepath.Join(l.StateDir, "claude.json"))
			if err != nil {
				t.Fatal(err)
			}
			partial := l
			partial.StateDir = t.TempDir()
			if err := os.WriteFile(filepath.Join(partial.StateDir, "claude.json"), checkpoint, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := f.Open(t.Context(), partial, true); !errors.Is(err, errProof) {
				t.Fatal("resumed without native history", err)
			}
		} else if err != nil || r.StopReason != "end_turn" || r.Text != "" || exit != nil {
			t.Fatal(r, err, exit)
		}
		if i == 2 {
			s := c.(*session)
			if got, _ := s.InterruptedPage(); got.Call != "" {
				t.Fatal("successful exit marked interrupted")
			}
			// Keep the actual CLI history. Model only a missing terminal
			// checkpoint on a separate copy, without rerunning the work.
			copyDir := t.TempDir()
			if err := os.CopyFS(copyDir, os.DirFS(l.StateDir)); err != nil {
				t.Fatal(err)
			}
			pending := session{home: copyDir, checkpoint: s.checkpoint}
			pending.ExitedRequest = ""
			if err := pending.save(); err != nil {
				t.Fatal(err)
			}
			got, extra := pending.InterruptedPage()
			if got.Call != call || got.BodySHA256 != digest(call) || extra {
				t.Fatal("wrong interrupted page")
			}
			check := func(call string) (bool, error) {
				return f.CheckReleased(copyDir, l.Workspace, l.ExecutionBinding, call, got.BodySHA256, false)
			}
			if missing, err := check(call); err != nil || missing {
				t.Fatal(missing, err)
			}
			if _, err := check("other"); err == nil {
				t.Fatal("unrelated page accepted")
			}
			if _, e := c.(agent.PageComponent).RunPage(t.Context(), nil, p); e == nil {
				t.Fatal("same page released twice")
			}
		}
	}
	if requests.Load() != 1 || read != 2 {
		t.Fatal(requests.Load(), read)
	}
	l.ExecutionBinding.Generation = "other"
	if _, err := f.Open(t.Context(), l, true); err == nil {
		t.Fatal("wrong generation")
	}
	if err := os.WriteFile(token, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Open(t.Context(), l, true); !errors.Is(err, ErrLogin) {
		t.Fatal("changed account", err)
	}
	if _, err := MemberExit(l.StateDir, digest("other")); err == nil {
		t.Fatal("wrong request")
	}
}

func privateReply(r *http.Request) *http.Response {
	ack := httptest.NewRecorder()
	acknowledge(ack, r)
	out := ack.Result()
	out.Body = io.NopCloser(strings.NewReader(strings.ReplaceAll(ack.Body.String(), "local-receipt", Model)))
	return out
}

func localClaudeRuntime(t *testing.T) Runtime {
	t.Helper()
	binary := os.Getenv("TEAMX_A8A_CLAUDE")
	if binary == "" {
		t.Skip("requires Claude Code " + Version)
	}
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	runtime, err := Check(t.Context(), binary, token, false)
	if err != nil {
		t.Fatal(err)
	}
	return runtime
}

// The model may ignore a reminder. Once it actually takes a page, losing
// confirmation must instead leave a durable, post-release interruption.
func TestClaudeRunningInput(t *testing.T) {
	runtime := localClaudeRuntime(t)
	for _, mode := range []string{"unread", "lost-proof"} {
		t.Run(mode, func(t *testing.T) {
			old := http.DefaultTransport
			defer func() { http.DefaultTransport = old }()
			var requests, checks, reads atomic.Int32
			http.DefaultTransport = localGateway(func(r *http.Request) (*http.Response, error) {
				switch requests.Add(1) {
				case 1:
					return toolReply("history", "history_list", "{}"), nil
				case 2:
					if mode == "unread" {
						return privateReply(r), nil
					}
					return inboxReply("read", false), nil
				default:
					t.Error("forwarded before confirmation")
					return nil, errProof
				}
			})
			lost := errors.New("lost proof")
			next := &agent.RoomPage{Call: rand.Text(), Inbox: &agent.RoomInbox{Directory: "room",
				Call: func(_ context.Context, name, args string) (agent.PageContent, error) {
					if name != "inbox_read" || args != `{"stream_ref":"room"}` {
						return agent.PageContent{}, errProof
					}
					reads.Add(1)
					return agent.PageContent{Body: "NEW"}, nil
				}}, Confirm: func(context.Context, string, string) error { return lost }}
			f := Factory{Runtime: runtime, Request: digest(rand.Text()), Tools: membertools.RoomTextV1(),
				Authorize: func(ctx context.Context) error { return ctx.Err() },
				Call: func(_ context.Context, id, name, args string) (string, error) {
					if id != "history" || name != "history_list" {
						t.Error("unexpected working tool")
					}
					return "[]", nil
				}, Updates: func(context.Context) (*agent.RoomUpdate, error) {
					checks.Add(1)
					return &agent.RoomUpdate{Page: next, Stream: "room", Through: 2}, nil
				}}
			l := agent.Launch{StateDir: filepath.Join(t.TempDir(), "session"), Workspace: t.TempDir(), Instructions: "Work privately.", TurnTimeout: 30 * time.Second}
			c, err := f.Open(t.Context(), l, false)
			if err != nil {
				t.Fatal(err)
			}
			s := c.(*session)
			_, err = s.RunPage(t.Context(), nil, &agent.RoomPage{Call: rand.Text(), Read: func(context.Context) (agent.PageContent, error) {
				return agent.PageContent{Body: "OLD"}, nil
			}, Confirm: func(context.Context, string, string) error { return nil }})
			if requests.Load() != 2 || checks.Load() != 1 || !s.Released {
				t.Fatal("wrong step boundary", err)
			}
			got, extra := s.InterruptedPage()
			_, exit := MemberExit(l.StateDir, f.Request)
			if mode == "unread" {
				if err != nil || reads.Load() != 0 || exit != nil || got.Call != "" || len(s.Pages) != 1 {
					t.Fatal("unread reminder became a receipt", err, exit)
				}
				return
			}
			if !errors.Is(err, lost) || errors.Is(err, ErrWorkPending) || exit == nil || !extra || got.Call != next.Call || got.BodySHA256 != digest("NEW") || reads.Load() != 1 {
				t.Fatal("wrong interrupted receipt", err, exit)
			}
			if _, err := f.CheckReleased(l.StateDir, l.Workspace, l.ExecutionBinding, got.Call, got.BodySHA256, false); err == nil {
				t.Fatal("accepted as ordinary work")
			}
		})
	}
}

// Exercise the CLI's actual MCP registration and native tool_use IDs across
// a resume. The model responses and all business results stay local.
func TestClaudeManualSendTools(t *testing.T) {
	runtime := localClaudeRuntime(t)
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	l := agent.Launch{StateDir: filepath.Join(t.TempDir(), "session"), Workspace: t.TempDir(), Instructions: "Use the approved group tools.", TurnTimeout: 30 * time.Second}
	var previous *agent.ClosedPage
	type call struct{ name, args string }
	for _, turn := range []struct {
		body  string
		tools []call
	}{
		{"请发一条群消息", []call{{"propose_send", `{"body":"正文","chat_id":"oc_group","entry":"account"}`}}},
		{"确认发送", []call{{"send_approved", "{}"}, {"check_send", "{}"}}},
	} {
		var requests, calls atomic.Int32
		var confirmed atomic.Bool
		http.DefaultTransport = localGateway(func(r *http.Request) (*http.Response, error) {
			i := int(requests.Add(1)) - 1
			if i >= len(turn.tools) {
				return privateReply(r), nil
			}
			v := turn.tools[i]
			return toolReply("toolu_"+v.name, v.name, v.args), nil
		})
		f := Factory{Runtime: runtime, Request: digest(rand.Text()), Tools: membertools.RoomSendV1(),
			Authorize: func(context.Context) error {
				if !confirmed.Load() {
					return errProof
				}
				return nil
			},
			Call: func(_ context.Context, id, name, args string) (string, error) {
				i := int(calls.Add(1)) - 1
				if !confirmed.Load() || i >= len(turn.tools) || id != "toolu_"+name || turn.tools[i] != (call{name, args}) {
					t.Error("unexpected MCP call", id, name, args)
					return "", errProof
				}
				return "ok", nil
			}}
		c, err := f.Open(t.Context(), l, previous != nil)
		if err != nil {
			t.Fatal(err)
		}
		callID := rand.Text()
		p := &agent.RoomPage{Call: callID, Previous: previous, Read: func(context.Context) (agent.PageContent, error) {
			return agent.PageContent{Body: turn.body}, nil
		}, Confirm: func(_ context.Context, id, body string) error {
			if id != callID || body != turn.body {
				return errProof
			}
			confirmed.Store(true)
			return nil
		}}
		_, err = c.(agent.PageComponent).RunPage(t.Context(), nil, p)
		_, exit := MemberExit(l.StateDir, f.Request)
		if err != nil || exit != nil || int(calls.Load()) != len(turn.tools) || requests.Load() != calls.Load()+1 {
			t.Fatal("manual send tools", err, exit, requests.Load(), calls.Load())
		}
		previous = &agent.ClosedPage{Call: p.Call, BodySHA256: digest(turn.body)}
	}
}
