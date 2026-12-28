//go:build integration || e2e

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func TestRemoteMemberGroupSend(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("fixed account CLI fixture")
	}
	t.Run("lost native response", func(t *testing.T) { runMemberGroupSend(t, true) })
	t.Run("lost Worker response", func(t *testing.T) { runMemberGroupSend(t, false) })
}

func runMemberGroupSend(t *testing.T, lostNative bool) {
	status, actionID := "succeeded", "group-send-2"
	var confirmation uint64 = 3
	if lostNative {
		status, actionID, confirmation = "unknown", "group-send-10", 11
	}
	const body = "待办已确认。\n仅此一条。"
	var turn atomic.Int32
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		done := agent.TurnResult{StopReason: "end_turn"}
		page, e := send(ctx, link.Event{Kind: "page", Call: j.Call})
		if e != nil || page.Page == nil || j.Tools != link.MemberSendTools {
			return done, ErrIdentity
		}
		proof, e := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: page.Page.Body})
		if e != nil || proof.Failure != "" {
			return done, ErrIdentity
		}
		call := func(name, input string) link.Reply {
			v, e := send(ctx, link.Event{Kind: "cli", Call: rand.Text(), Args: []string{name}, Input: input})
			if e != nil {
				t.Error("transport", e)
			}
			return v
		}
		step := turn.Add(1)
		if !lostNative {
			step += 4
		}
		switch step {
		case 1, 3, 5:
			list := call("tools_list", "{}")
			var entries []agentToolEntry
			if json.Unmarshal([]byte(list.Output), &entries) != nil || len(entries) != 1 || !strings.Contains(list.Output, "group_send") {
				t.Error("discovery", list)
				return done, ErrIdentity
			}
			raw, _ := json.Marshal(groupDraft{entries[0].Name, "oc_group", body})
			if v := call("propose_send", string(raw)); v.Failure != "" {
				t.Error("proposal", v)
				return done, ErrIdentity
			}
			if v := call("send_approved", "{}"); v.Failure == "" {
				t.Error("sent before confirmation", v)
			}
			return done, nil
		case 2, 4:
			if v := call("send_approved", "{}"); v.Failure == "" {
				t.Error("rejected or revoked send", v)
			}
		case 6:
			if v := call("send_approved", `{"body":"replacement"}`); v.Failure == "" {
				t.Error("accepted arbitrary content")
			}
			for range 2 {
				v := call("send_approved", "{}")
				if !strings.Contains(v.Output, `"status":"`+status+`"`) || !strings.Contains(v.Output, `"id":"`+actionID+`"`) {
					t.Error("original or replay", v)
				}
			}
		case 7:
			v := call("check_send", "{}")
			var result struct {
				Matches  []string `json:"matching_message_ids"`
				Verified bool     `json:"verified_once"`
				Status   string   `json:"saved_status"`
			}
			if json.Unmarshal([]byte(v.Output), &result) != nil || len(result.Matches) != 1 || result.Matches[0] != "om_receipt" || result.Verified == lostNative || result.Status != status {
				t.Error("restart observation", v)
			}
			if v := call("send_approved", "{}"); v.Failure == "" {
				t.Error("reused stale confirmation")
			}
		}
		call("send", `{"text":"已核对"}`)
		return done, nil
	}
	var dropped atomic.Bool
	d := newRemoteWithTools(t, "lark", "", 0, true, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if lostNative || !strings.HasSuffix(r.URL.Path, "/operation") {
				p.ServeHTTP(w, r)
				return
			}
			out := httptest.NewRecorder()
			p.ServeHTTP(out, r)
			var reply link.Reply
			if json.Unmarshal(out.Body.Bytes(), &reply) == nil && strings.Contains(reply.Output, `"status":"succeeded"`) && dropped.CompareAndSwap(false, true) {
				// The action is durable. Force Connector to repeat the original call.
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.WriteHeader(out.Code)
			_, _ = w.Write(out.Body.Bytes())
		}))
		t.Cleanup(ts.Close)
		t.Cleanup(connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, execute))
	})
	setLarkClientsForTest(d.m, lark.NewClientFactory(0, 0, 0))
	h := configureSelfSendFixture(t, newLarkHarnessForRoom(t, d.m, roomSummary{RoomIdentity: d.id.RoomIdentity, IsDirect: true}, d.svc, nil))
	configureGroupSendCLI(t, h)
	if err := os.WriteFile(filepath.Join(h.dir, "live-clock"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if lostNative {
		if err := os.WriteFile(filepath.Join(h.dir, "lose-response"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	d.platformBinding(t, true, true)
	post := func(question string) {
		t.Helper()
		q := d.post(t, question)
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		status := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
			return !s.Active && (s.Paused || s.Agent != nil && s.Agent.TurnNumber >= (q.Seq+1)/2 && d.proxy.Status().Capacity == 1)
		})
		room, err := d.svc.store.LoadRoom()
		if err != nil || status.Paused || room.LatestSeq != q.Seq+1 {
			t.Fatal("missing reply", err, status.Error, room.LatestSeq, q.Seq)
		}
	}
	if lostNative {
		post("请发总结")
		post("不要发送")
		post("请重新提议")
		d.readBinding(t, false)
		d.platformBinding(t, true, true)
		post("确认发送")
		if _, err := os.Stat(filepath.Join(h.dir, "posts")); !os.IsNotExist(err) {
			t.Fatal("dispatched after denial or revocation")
		}
	}
	post("重新核对后发送")
	post("确认发送")
	d.reopenRecovery(t)
	post("只核对上次发送")
	a, err := d.svc.store.queryActions(d.id, "", "", "")
	if err != nil || len(a) != 1 || a[0].Request.Input.Body != body || a[0].Status != status || dropped.Load() == lostNative || a[0].Attempts != 1 || a[0].Request.Authority.RoomSeq != confirmation {
		t.Fatal("ledger", a, err)
	}
	if data, err := os.ReadFile(filepath.Join(h.dir, "posts")); err != nil || string(data) != a[0].IdempotencyKey+"\n" {
		t.Fatal("dispatch count or key", err, string(data))
	}
}
