//go:build e2e && (darwin || linux)

package claude

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/persistence"
	"github.com/go-aie/teamx/internal/testutil"
)

func TestClaudeMemberPages(t *testing.T) {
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
	testutil.MemberPageSamples(t, func(t *testing.T, s testutil.MemberPageSample) {
		var requests atomic.Int32
		id := "toolu_" + rand.Text()
		var reject error
		if s.ExpectLoss {
			reject = errProof
		}
		old := http.DefaultTransport
		defer func() { http.DefaultTransport = old }()
		http.DefaultTransport = localGateway(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != gateway || r.Header.Get("Authorization") != "Bearer fixture" {
				return nil, errWork
			}
			n := requests.Add(1)
			if s.Update() {
				if n == 1 {
					return toolReply("history", "history_list", "{}"), nil
				}
				n--
			}
			if s.Active {
				if n == 1 {
					return toolReply(id, "inbox_read", fmt.Sprintf(`{"stream_ref":%q}`, s.Stream)), nil
				}
				n--
			}
			var q struct {
				Messages []struct {
					Role    string
					Content json.RawMessage
				}
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil || reject != nil || n > 2 {
				t.Error("unexpected work request")
				return nil, errProof
			}
			found := 0
			for _, m := range q.Messages {
				if m.Role != "user" {
					continue
				}
				var text string
				if !s.Active && json.Unmarshal(m.Content, &text) == nil && text == s.Body {
					found++
				}
				var parts []block
				if json.Unmarshal(m.Content, &parts) == nil {
					for _, b := range parts {
						if s.Active && b.Type == "tool_result" && b.ToolID == id && b.resultText() == s.Body || !s.Active && b.Type == "text" && b.Text == s.Body {
							found++
						}
					}
				}
			}
			if found != 1 {
				t.Error("missing or duplicate page in work request", n)
			}
			t.Logf("work=%d request_bytes=%d exact=%t", n, len(s.Body), found == 1)
			return privateReply(r), nil
		})
		home := s.Replay(t, func(check agent.CheckRoomUpdate) testutil.MemberOpener {
			return Factory{Runtime: runtime, Request: digest(rand.Text()), Updates: check, Tools: membertools.RoomTextV1(),
				Authorize: func(ctx context.Context) error { return ctx.Err() },
				Call: func(_ context.Context, call, name, args string) (string, error) {
					if !s.Update() || call != "history" || name != "history_list" {
						t.Error("unexpected work tool", name)
						return "", errProof
					}
					return "[]", nil
				}}
		}, reject)
		want := int32(0)
		if s.Active {
			want++
		}
		if s.Update() {
			want++
		}
		if reject == nil {
			want += 2
		}
		if requests.Load() != want {
			t.Fatal("wrong request count", requests.Load())
		}
		if reject == nil {
			return
		}
		saved := session{home: home}
		if err := persistence.ReadJSON(filepath.Join(home, "claude.json"), &saved.checkpoint, 4<<20); err != nil {
			t.Fatal(err)
		}
		rows, _, err := saved.history()
		if err != nil {
			t.Fatal(err)
		}
		if len(saved.Pages) != int(want) || saved.History != "" || saved.Released != s.Update() || saved.PendingUpdate != s.Update() {
			t.Fatal("wrong receipt state")
		}
		last := saved.Pages[len(saved.Pages)-1]
		if last.Read == nil || last.Read.ID != id || last.Body != digest(s.Body) {
			t.Fatal("lost binding")
		}
		for _, row := range rows {
			b := row.singleBlock()
			if b.Type == "tool_result" && b.ToolID == id {
				text := b.resultText()
				if !strings.HasPrefix(text, "<persisted-output>") || strings.Contains(text, testutil.Withdrawal) {
					t.Fatal("expected file reference without withdrawal")
				}
				t.Logf("page_bytes=%d native_reference_bytes=%d confirmed=false work_requests_after_read=0", len(s.Body), len(text))
				return
			}
		}
		t.Fatal("missing native tool result")
	})
}
