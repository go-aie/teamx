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
		ack := httptest.NewRecorder()
		acknowledge(ack, r)
		out := ack.Result()
		out.Body = io.NopCloser(strings.NewReader(strings.ReplaceAll(ack.Body.String(), "local-receipt", Model)))
		return out, nil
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
				return f.CheckReleased(copyDir, l.Workspace, l.ExecutionBinding, call, got.BodySHA256)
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
