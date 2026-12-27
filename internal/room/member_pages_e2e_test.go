//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/testutil"
)

// Capture the bytes actually returned over WorkerLink. The controlled
// executor echoes them only to advance this isolated fixture.
func TestMemberPageSamples(t *testing.T) {
	dir := os.Getenv("TEAMX_PAGE_SAMPLES")
	if dir == "" {
		t.Skip("set TEAMX_PAGE_SAMPLES to a new directory")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name           string
		texts          []string
		update, active bool
	}{
		{"plain", longRoomTexts("plain"), false, true},
		{"escaped", longRoomTexts("escaped"), false, true},
		{"control", longRoomTexts("control"), false, true},
		{"mixed", longRoomTexts("mixed"), false, true},
		{"batch", longRoomTexts("batch"), false, false},
		{"group", longRoomTexts("batch"), false, true},
		{"late-withdrawal", longRoomTexts("late-withdrawal"), false, true},
		{"update-control", longRoomTexts("control"), true, true},
		{"update-plain", longRoomTexts("plain"), true, true},
		{"update-escaped", longRoomTexts("escaped"), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := tc.name == "group" || tc.name == "mixed" || tc.name == "late-withdrawal"
			blocked := strings.HasSuffix(tc.name, "control")
			var mu sync.Mutex
			var bodies []string
			var lastCall string
			ready, posted := make(chan struct{}), make(chan struct{})
			samples := make(chan testutil.MemberPageSample, 1)
			var d remoteDM
			execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
				mu.Lock()
				defer mu.Unlock()
				event := func(e link.Event) link.Reply {
					v, err := send(ctx, e)
					if err != nil || v.Failure != "" {
						t.Error(e.Kind, err, v.Failure)
					}
					return v
				}
				if j.RunningInput != !group || j.Resume != (len(bodies) > 0) || j.Call == lastCall || (j.Inbox != nil) != (tc.active && !tc.update) {
					t.Error("unexpected delivery mode")
					return agent.TurnResult{}, ErrRequest
				}
				s := testutil.MemberPageSample{Stream: roomStreamRef(j.Binding.MemberIdentity), Active: tc.active, RunningInput: j.RunningInput}
				lastCall = j.Call
				more := false
				capture := func(call string, active bool) string {
					e := link.Event{Kind: "page", Call: call}
					if active {
						e.Kind, e.Input = "inbox_read", fmt.Sprintf(`{"stream_ref":%q}`, s.Stream)
					}
					if blocked && active {
						v, err := send(ctx, e)
						if err != nil || v.Failure == "" || v.Page != nil {
							t.Error("oversized read", err, v.Failure)
						}
						if v, err := send(ctx, link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"history_list"}, Input: "{}"}); err != nil || v.Failure == "" {
							t.Error("work after rejection", err)
						}
						return ""
					}
					p := event(e).Page
					if p == nil || active && len(p.Body) > roomTextPageBytes {
						t.Error("invalid page")
						return ""
					}
					event(link.Event{Kind: "proof", Call: call, Body: p.Body})
					more = p.More
					if more {
						if v, err := send(ctx, link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"history_list"}, Input: "{}"}); err != nil || v.Failure == "" {
							t.Error("work before final receipt", err)
						}
					}
					return p.Body
				}
				body := capture(j.Call, j.Inbox != nil)
				if tc.update {
					event(link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"history_list"}, Input: "{}"})
					close(ready)
					select {
					case <-posted:
					case <-ctx.Done():
						return agent.TurnResult{}, ctx.Err()
					}
					u := event(link.Event{Kind: "input_update", Call: j.Call}).Update
					if u == nil || u.Stream != s.Stream || u.Call == j.Call || u.Through != 2 {
						t.Error("no bound update")
						return agent.TurnResult{}, ErrRequest
					}
					s.Initial, body = body, capture(u.Call, true)
				}
				if blocked {
					samples <- s
					return agent.TurnResult{}, ErrRequest
				}
				bodies = append(bodies, body)
				if !more {
					s.Bodies = bodies
					samples <- s
				}
				return agent.TurnResult{StopReason: "end_turn"}, nil
			}
			d = newRemoteInstance(t, false, "current", func(p *server.Proxy, key string, scope link.Scope) {
				ts := httptest.NewTLSServer(p)
				t.Cleanup(ts.Close)
				connectMixedMember(t, ts, p, key, scope, execute)
			})
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			if group {
				status := d.proxy.Status()
				member := roomMemberTarget{AgentID: "Bob", Device: status.Device, Choice: reportedChoice(status.ForRuntime("current"))}
				room := createTestGroup(t, d.m, roomSelection{CreateID: "discussion", Group: &roomGroupSelection{
					Scheduling: schedulingSerial, Members: []roomMemberTarget{member},
				}})
				d.svc = openRoomOK(t, d.m, room, "open-group")
				d.id = modelMember(t, d.m, room)
			}
			if tc.update {
				d.post(t, "original")
				select {
				case <-ready:
				case <-ctx.Done():
					t.Fatal("history not reached")
				}
			}
			_, last := d.postBatch(t, tc.texts...)
			close(posted)
			select {
			case s := <-samples:
				status := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(m MemberStatus) bool { return !m.Active })
				state, err := d.svc.store.LoadRoom()
				if blocked {
					if err != nil || !status.Paused || !strings.Contains(status.Error, "room_message_too_large") || state.Members[0].ReadThrough != last.Seq-1 {
						t.Fatal("wrong rejection", err, status.Error)
					}
					t.Log("unread", last.Seq, status.Error)
					return
				}
				if err != nil || state.Members[0].ReadThrough != last.Seq || state.LatestSeq != last.Seq {
					t.Fatal("receipt", err)
				}
				seen := 0
				for i, body := range s.Bodies {
					var page struct {
						Entries []struct {
							Text string
							Seq  uint64
						}
						Remaining int `json:"remaining_entries"`
					}
					if json.Unmarshal([]byte(body), &page) != nil || len(page.Entries) == 0 {
						t.Fatal("wrong page")
					}
					for _, e := range page.Entries {
						if seen >= len(tc.texts) || e.Text != tc.texts[seen] || e.Seq != last.Seq-uint64(len(tc.texts)-seen-1) {
							t.Fatal("changed message", seen)
						}
						seen++
					}
					if page.Remaining != len(tc.texts)-seen {
						t.Fatal("wrong remaining", page.Remaining)
					}
					t.Logf("page=%d active=%t update=%t bytes=%d remaining=%d", i+1, s.Active, s.Update(), len(body), page.Remaining)
				}
				if seen != len(tc.texts) {
					t.Fatal("missing input")
				}
				data, err := json.Marshal(s)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, tc.name+".json"), data, 0600); err != nil {
					t.Fatal(err)
				}

			case <-ctx.Done():
				t.Fatal("missing page")
			}
		})
	}
}
