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
		{"update-plain", longRoomTexts("plain"), true, true},
		{"update-escaped", longRoomTexts("escaped"), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := tc.name == "group" || tc.name == "mixed"
			ready, posted := make(chan struct{}), make(chan struct{})
			samples := make(chan testutil.MemberPageSample, 1)
			var d remoteDM
			execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
				event := func(e link.Event) link.Reply {
					v, err := send(ctx, e)
					if err != nil || v.Failure != "" {
						t.Error(e.Kind, err, v.Failure)
					}
					return v
				}
				if j.RunningInput != !group || j.Resume || (j.Inbox != nil) != (tc.active && !tc.update) {
					t.Error("unexpected delivery mode")
					return agent.TurnResult{}, ErrRequest
				}
				s := testutil.MemberPageSample{Stream: roomStreamRef(j.Binding.MemberIdentity), Active: tc.active, RunningInput: j.RunningInput}
				capture := func(call string, active bool) string {
					e := link.Event{Kind: "page", Call: call}
					if active {
						e.Kind, e.Input = "inbox_read", fmt.Sprintf(`{"stream_ref":%q}`, s.Stream)
					}
					p := event(e).Page
					if p == nil || p.More {
						t.Error("not a complete page")
						return ""
					}
					event(link.Event{Kind: "proof", Call: call, Body: p.Body})
					return p.Body
				}
				s.Body = capture(j.Call, j.Inbox != nil)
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
					s.Initial, s.Body = s.Body, capture(u.Call, true)
				}
				samples <- s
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
				waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(m MemberStatus) bool { return !m.Active })
				state, err := d.svc.store.LoadRoom()
				if err != nil || state.Members[0].ReadThrough != last.Seq || state.LatestSeq != last.Seq {
					t.Fatal("receipt", err)
				}
				var page struct{ Entries []struct{ Text string } }
				if json.Unmarshal([]byte(s.Body), &page) != nil || len(page.Entries) != len(tc.texts) {
					t.Fatal("wrong page")
				}
				for i, e := range page.Entries {
					if e.Text != tc.texts[i] {
						t.Fatal("changed message", i)
					}
				}
				data, err := json.Marshal(s)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, tc.name+".json"), data, 0600); err != nil {
					t.Fatal(err)
				}
				t.Logf("active=%t update=%t bytes=%d through=%d", s.Active, s.Update(), len(s.Body), last.Seq)
			case <-ctx.Done():
				t.Fatal("missing page")
			}
		})
	}
}
