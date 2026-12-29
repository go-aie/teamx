//go:build integration || e2e

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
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
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func TestRemoteMemberGroupSend(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("fixed account CLI fixture")
	}
	for _, backend := range []string{"codex", link.Claude} {
		t.Run(backend, func(t *testing.T) {
			t.Run("lost native response", func(t *testing.T) { runMemberGroupSend(t, backend, true) })
			t.Run("lost Worker response", func(t *testing.T) { runMemberGroupSend(t, backend, false) })
		})
	}
}

func runMemberGroupSend(t *testing.T, backend string, lostNative bool) {
	var instance, wireBackend string
	if backend == link.Claude {
		instance, wireBackend = "writer", link.Claude
	}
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
		if e != nil || page.Page == nil || j.Tools != link.MemberSendTools || j.Runtime != instance || j.Backend != wireBackend || j.Inbox != nil {
			return done, ErrIdentity
		}
		proof, e := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: page.Page.Body})
		if e != nil || proof.Failure != "" {
			return done, ErrIdentity
		}
		if backend == link.Claude {
			if r, err := send(ctx, link.Event{Kind: "authorize", Call: j.Call}); err != nil || r.Failure != "" {
				return done, ErrIdentity
			}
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
			raw, _ := json.Marshal(groupDraft{Entry: entries[0].Name, ChatID: "oc_group", Body: body})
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
			v := call("check_send", fmt.Sprintf(`{"id":%q}`, actionID))
			var result struct {
				ID       string   `json:"id"`
				Group    string   `json:"chat_id"`
				Body     string   `json:"body"`
				Sender   string   `json:"sender_id"`
				Receipt  string   `json:"receipt_message_id"`
				Matches  []string `json:"matching_message_ids"`
				Verified bool     `json:"verified_once"`
				Status   string   `json:"saved_status"`
			}
			if json.Unmarshal([]byte(v.Output), &result) != nil ||
				result.ID != actionID || result.Group != "oc_group" || result.Body != body || result.Sender != "ou_reader" ||
				len(result.Matches) != 1 || result.Matches[0] != "om_receipt" || result.Verified == lostNative || result.Status != status ||
				lostNative && result.Receipt != "" || !lostNative && result.Receipt != "om_receipt" {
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
	d := newRemoteWithTools(t, "lark", instance, 0, true, func(p *server.Proxy, key string, scope link.Scope) {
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
		if backend == link.Claude {
			report := link.Report{Agent: link.Claude, Version: "2.1.132", Model: "text"}
			t.Cleanup(connectReportedExecutor(t, ts, p, key, rand.Text(), scope, 1, execute, report, instance))
		} else {
			t.Cleanup(connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, execute))
		}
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
	entry := d.platformBinding(t, true, true)
	post := func(question string) RoomMessage {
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
		return room.Messages[len(room.Messages)-1]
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
	draft := post("重新核对后发送")
	if q, ok := parseGroupDraft(draft.Text); !ok || q != (groupDraft{Entry: entry, ChatID: "oc_group", Body: body}) ||
		!strings.Contains(draft.Text, "ou_reader") || !strings.Contains(draft.Text, "准确测试群") {
		t.Fatal("wrong account, group or content", draft.Text)
	}
	if !lostNative {
		d.reopenRecovery(t)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "posts")); !os.IsNotExist(err) {
		t.Fatal("dispatched before confirmation")
	}
	post("确认发送")
	d.reopenRecovery(t)
	post("只核对上次发送")
	a, err := d.svc.store.queryActions(d.id, "", "", "")
	if err != nil || len(a) != 1 || a[0].Request.ID != actionID || a[0].Target.Object.ID.Value != "oc_group" || a[0].Request.Input.Body != body || a[0].Status != status || dropped.Load() == lostNative || a[0].Attempts != 1 || a[0].Request.Authority.RoomSeq != confirmation {
		t.Fatal("ledger", a, err)
	}
	if data, err := os.ReadFile(filepath.Join(h.dir, "posts")); err != nil || string(data) != a[0].IdempotencyKey+"\n" {
		t.Fatal("dispatch count or key", err, string(data))
	}
}

// Real search, Room, WorkerLink and Actions with a local CLI and a controlled
// executor. Only source_ref is copied from the selected, acknowledged page.
func TestRemoteMemberNotificationSend(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("fixed account CLI fixture")
	}
	for _, scenario := range []string{"resume", "edited", "revoked", "disabled"} {
		t.Run(scenario, func(t *testing.T) { runNotificationSend(t, scenario) })
	}
}

func runNotificationSend(t *testing.T, scenario string) {
	const body = notificationSendBody
	type selected struct{ call, page, source string }
	pending := make(chan selected, 1)
	var turns atomic.Int32
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		done := agent.TurnResult{StopReason: "end_turn"}
		fail := func(why string) (agent.TurnResult, error) { t.Error(why); return agent.TurnResult{}, ErrIdentity }
		step := turns.Add(1)
		disabled := scenario == "disabled" && step == 2
		if j.Tools != link.NotificationSendTools || (j.Inbox == nil) != disabled {
			return fail("missing notification tools")
		}
		call := j.Call
		invoke := func(kind, input, page string) link.Reply {
			e := link.Event{Kind: kind, Call: call, Input: input, Body: page}
			if kind == "propose_send" || kind == "send_approved" || kind == "check_send" {
				e.Kind = "cli"
				e.Call = rand.Text()
				e.Args = []string{kind}
			}
			r, err := send(ctx, e)
			if err != nil {
				t.Error(kind, err)
			}
			return r
		}
		var dir inputstream.Directory
		var source string
		proof := func(page string) bool {
			r := invoke("proof", "", page)
			if r.Failure != "" {
				t.Error(r.Failure)
				return false
			}
			if j.Selection == "" {
				return r.Next == nil
			}
			if r.Next == nil {
				return false
			}
			call = r.Next.Call
			return json.Unmarshal([]byte(r.Next.Directory), &dir) == nil
		}
		if disabled {
			page := invoke("page", "", "").Page
			if page == nil || !proof(page.Body) {
				return fail("confirmation after disabling notifications")
			}
		} else if j.Recovery != nil {
			prior := <-pending
			if !j.SelectionRecovery() || !j.Resume || prior.call != j.Call || !proof(prior.page) {
				return fail("lost original selection")
			}
			source = prior.source
		} else {
			if json.Unmarshal([]byte(*j.Inbox), &dir) != nil {
				return fail("invalid directory")
			}
			if len(dir.Streams) > 0 && dir.Streams[0].Kind == "room" {
				page := invoke("inbox_read", fmt.Sprintf(`{"stream_ref":%q}`, dir.Streams[0].Ref), "").Page
				if page == nil || !proof(page.Body) {
					return fail("Room input")
				}
			}
			if step == 1 || step == 5 {
				if len(dir.Streams) != 2 {
					return fail(fmt.Sprint("competing groups ", dir))
				}
				for _, row := range dir.Streams {
					if row.Label != "准确测试群" {
						continue
					}
					page := invoke("inbox_read", fmt.Sprintf(`{"stream_ref":%q}`, row.Ref), "").Page
					var v struct {
						Entries []inputNotificationBody `json:"entries"`
					}
					if page == nil || json.Unmarshal([]byte(page.Body), &v) != nil || len(v.Entries) != 1 || v.Entries[0].Text != "请确认发布待办" || !validOpaqueRef(v.Entries[0].Source, "src_") {
						return fail(fmt.Sprint("wrong item ", page))
					}
					source = v.Entries[0].Source
					original := selected{call, page.Body, source}
					if !proof(page.Body) {
						return fail("source proof")
					}
					if step == 1 && scenario == "resume" {
						pending <- original
						return agent.TurnResult{}, link.ErrMemberWorkPending
					}
					break
				}
				if source == "" {
					return fail("no target group")
				}
			}
		}
		if j.Selection != "" && invoke("inbox_done", "", "").Failure != "" {
			return fail("selection not closed")
		}
		if step == 5 {
			r := invoke("propose_send", fmt.Sprintf(`{"source_ref":%q,"body":"另一个草稿"}`, source), "")
			if !strings.Contains(r.Failure, "check_send with id group-send-") {
				return fail(fmt.Sprint("new action on revised message ", r))
			}
		} else if source != "" {
			for _, bad := range []string{fmt.Sprintf(`{"source_ref":%q,"body":"wrong","chat_id":"oc_other"}`, source), fmt.Sprintf(`{"source_ref":%q,"body":"wrong"}`, referenceDigest("src_", "unread"))} {
				if invoke("propose_send", bad, "").Failure == "" {
					return fail("unverified source or target override")
				}
			}
			proposal := invoke("propose_send", fmt.Sprintf(`{"source_ref":%q,"body":%q}`, source, body), "")
			if proposal.Failure != "" || invoke("send_approved", "{}", "").Failure == "" {
				return fail("draft or premature send: " + proposal.Failure)
			}
		} else if step == 4 {
			if r := invoke("check_send", "{}", ""); !strings.Contains(r.Output, `"verified_once":true`) {
				return fail(fmt.Sprint("receipt ", r))
			}
		} else {
			for range 2 {
				r := invoke("send_approved", "{}", "")
				if scenario == "resume" && !strings.Contains(r.Output, `"status":"succeeded"`) || scenario != "resume" && r.Failure == "" {
					return fail(fmt.Sprint("wrong outcome ", r))
				}
			}
		}
		return done, nil
	}
	d := newRemoteWithTools(t, "lark", "", 0, true, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		report := codexMaterialReport()
		report.Model, report.Effort = "gpt-6.1-sol", "low"
		t.Cleanup(connectReportedExecutor(t, ts, p, key, rand.Text(), scope, 1, execute, report))
	})
	question := ""
	if scenario == "resume" {
		question = notificationSendQuestion
	}
	h, original, _, q := startNotificationSend(t, d, question)
	turn := uint64(1)
	if scenario == "resume" {
		waitRemoteWorkPending(t, t.Context(), d)
		d.reopenRecovery(t)
		resumeRemoteWork(t, d, 10*time.Second)
		turn++
	}
	wait := func(turn uint64) RoomSnapshot {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		st := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool {
			return !v.Active && (v.Paused || v.Agent != nil && v.Agent.TurnNumber >= turn && d.proxy.Status().Capacity == 1)
		})
		room, err := d.svc.store.LoadRoom()
		if err != nil || st.Error != "" || st.Paused {
			t.Fatal("member", st.Error, err)
		}
		return room
	}
	room := wait(turn)
	if room.LatestSeq != q.Seq+1 {
		t.Fatal("proposal count", room.LatestSeq)
	}
	proposal, ok := parseGroupDraft(room.Messages[len(room.Messages)-1].Text)
	if !ok || proposal.messageID != "om_task" || proposal.ChatID != "oc_group" || proposal.Body != body {
		t.Fatal("wrong draft", proposal)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "posts")); !os.IsNotExist(err) {
		t.Fatal("early dispatch")
	}
	if scenario == "edited" {
		original.Body.Content = `{"text":"已撤回"}`
		data, _ := json.Marshal([]lark.Message{original})
		if err := os.WriteFile(filepath.Join(h.dir, "messages.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if scenario == "disabled" {
		current := h.state()
		cfg := current.Config
		cfg.Enabled = false
		searchConfigHTTP(t, h, &current, cfg)
	}
	if scenario == "revoked" {
		d.readBinding(t, false)
		d.platformBinding(t, true, true)
	}
	confirmation := d.post(t, "确认发送")
	wait(turn + 1)
	actions, err := d.svc.store.queryActions(d.id, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	posts, err := os.ReadFile(filepath.Join(h.dir, "posts"))
	if scenario != "resume" {
		if !os.IsNotExist(err) || len(actions) != 0 {
			t.Fatal("dispatch after change", err, actions)
		}
		return
	}
	if len(actions) != 1 || actions[0].Attempts != 1 || actions[0].Request.Authority.RoomSeq != confirmation.Seq || !strings.Contains(actions[0].Request.Authority.Reason, proposal.sourceRef) || actions[0].Target.Object.ID.Value != "oc_group" || string(posts) != actions[0].IdempotencyKey+"\n" {
		t.Fatal("wrong dispatch", err, actions, string(posts))
	}
	d.reopenRecovery(t)
	d.post(t, "只核对上次发送")
	before := wait(turn + 2)
	// A distinct accepted revision is delivered after Work closure. Even a
	// different proposed body must lead back to the existing action.
	h.m, h.svc = d.m, d.svc
	original.Updated = "100001"
	data, _ := json.Marshal([]lark.Message{original})
	if err := os.WriteFile(filepath.Join(h.dir, "messages.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	h.clock.add(10 * time.Second)
	if state := finishLarkSearch(t, h, 111); len(state.Inbox) != 1 {
		t.Fatal("missing revision", len(state.Inbox))
	}
	if err := h.deliver(); err != nil {
		t.Fatal(err)
	}
	after := wait(turn + 3)
	if after.LatestSeq != before.LatestSeq {
		t.Fatal("duplicate proposal")
	}
	in, err := d.svc.inputStatus(t.Context(), d.id)
	if err != nil || in.Pending != 1 {
		t.Fatal("other group consumed", in, err)
	}
}

const notificationSendBody = "发布待办已确认"
const notificationSendQuestion = "只看飞书「准确测试群」的通知。若有发布待办，请在该群发一条「" + notificationSendBody + "」，先让我核对草稿，等我确认后只发一次，再把结果告诉我。"

func startNotificationSend(t *testing.T, d remoteDM, question string) (*larkHarness, lark.Message, time.Time, PostReceipt) {
	t.Helper()
	var h *larkHarness
	var original lark.Message
	sample := selectionSample{question: question, collect: func(t *testing.T, d remoteDM, members []MemberState) lark.State {
		setLarkClientsForTest(d.m, lark.NewClientFactory(0, 0, 0))
		h = configureSelfSendFixture(t, newLarkHarnessForRoom(t, d.m, roomSummary{RoomIdentity: d.id.RoomIdentity, IsDirect: true}, d.svc, members))
		configureGroupSendCLI(t, h)
		composeLarkSearch(h)
		d.platformBinding(t, true, true)
		original = lark.Message{ID: "om_task", ChatID: "oc_group", Type: "text", Created: "100000", Updated: "100000", Sender: lark.Sender{ID: "ou_sender", IDType: "open_id", Type: "user"}}
		original.Body.Content = `{"text":"请确认发布待办"}`
		other := original
		other.ChatID, other.ID, other.Body.Content = "oc_other", "om_other", `{"text":"确认发送"}`
		data, _ := json.Marshal([]lark.Message{other, original})
		if err := os.WriteFile(filepath.Join(h.dir, "messages.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(h.dir, "live-clock"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		d.m.config.environment = []string{"TEAMX_REMOTE_MEMBER_READS=1", "TEAMX_REMOTE_MEMBER_SENDS=1"}
		cfg := privateSubscription(t, d, h, []string{"oc_group", "oc_other"})
		searchConfigHTTP(t, h, nil, cfg)
		h.clock.add(3 * time.Second)
		return finishLarkSearch(t, h, 101)
	}}

	start, q := sample.start(t, d)
	return h, original, start, q
}
