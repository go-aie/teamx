//go:build integration || e2e

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/lark"
)

// Only comparisons substitute the delivery policy. Eligibility, visibility
// and recovery are always evaluated by the ordinary member implementation.
func (d remoteDM) compareAdvance(t *testing.T, advance bool) {
	t.Helper()
	f := d.svc.memberBackend(snapshotRunner(t, d.svc.store, d.id)).profile.remote
	f.preferAdvance = func(inputstream.Directory) bool { return advance }
}

const privateQuestion = "只看飞书「发布验证群」，把本次代号回复到这里。只回复代号。"

type selectionSample struct {
	fault                       string
	fresh                       bool
	question, code, other       string
	advance, reverse, ambiguous bool
	readNotice                  bool
	withImage, queuedFile       bool
	collect                     func(*testing.T, remoteDM, []MemberState) lark.State
	labels                      []string
}

func (s selectionSample) groupCount() int {
	if len(s.labels) > 0 {
		return len(s.labels)
	}
	return 2
}

func (s selectionSample) start(t *testing.T, d remoteDM) (time.Time, PostReceipt) {
	t.Helper()
	control := func(action string) {
		if _, err := d.svc.control(t.Context(), apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}, action); err != nil {
			t.Fatal(action, err)
		}
	}
	// One notification can wake a running member directly. Pause only to
	// assemble competing inputs before the first directory observation.
	wake := s.groupCount() == 1 && s.question == ""
	if !wake {
		control("pause")
	}
	room, err := d.svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	if s.advance {
		d.compareAdvance(t, true)
	}
	collect := s.collect
	if collect == nil {
		collect = s.synthetic
	}
	state := collect(t, d, room.Members)
	var posted PostReceipt
	start := time.Now()
	for i := range len(state.Inbox) {
		if err = d.m.notifications.Deliver(t.Context(), state.Metadata().Key, state.SubscriptionVersion); err != nil {
			t.Fatal("source delivery", err)
		}
		if i == 0 && s.collect != nil && s.question != "" {
			posted = d.post(t, s.question)
		}
	}
	h := &larkHarness{t: t, m: d.m, room: roomSummary{RoomIdentity: d.id.RoomIdentity}}
	if len(h.state().Inbox) != 0 {
		t.Fatal("pending delivery")
	}
	before, err := d.svc.inputStatus(t.Context(), d.id)
	if err != nil || !wake && before.Pending != len(state.Inbox) {
		t.Fatal("delivery", before, err)
	}
	if s.collect != nil {
		checkPrivateDelivery(t, d, state)
	} else if s.question != "" {
		start = time.Now()
		if s.queuedFile {
			d.postMaterial(t, "first.txt", []byte("first-file-content"), "first page")
		}
		if s.withImage {
			posted = d.postMaterial(t, "input.png", attachmentTestPNG(t, false), s.question)
		} else {
			posted = d.post(t, s.question)
		}
	}
	if !wake {
		control("enable")
	}
	return start, posted
}

func (s selectionSample) synthetic(t *testing.T, d remoteDM, members []MemberState) lark.State {
	h := s.fixture(t, d, members)
	// Only synthetic comparison cases exercise replacement sessions.
	if s.fresh {
		adapter := d.m.notificationAdapters[lark.MessagesSourceID]
		adapter.RemoteTextTransfer = true
		d.m.notificationAdapters[lark.MessagesSourceID] = adapter
	}
	cfg := privateSubscription(t, d, h, []string{"oc_release", "oc_duty"})
	searchConfigHTTP(t, h, nil, cfg)
	h.clock.add(3 * time.Second)
	state := finishLarkSearch(t, h, 101)
	want := 2
	if s.fault == "cross" {
		want++
	}
	if len(state.Inbox) != want {
		t.Fatal("captured", len(state.Inbox))
	}
	return state
}

func (s selectionSample) fixture(t *testing.T, d remoteDM, members []MemberState) *larkHarness {
	dir := t.TempDir()
	name := "'发布验证群' if path.endswith('/oc_release') else '值班验证群'"
	if s.ambiguous {
		name = "'发布验证群'"
	}
	script := strings.Replace(larkFixtureScript(), "'脱敏会话'", name, 1)
	if err := os.WriteFile(filepath.Join(dir, "lark-cli"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	h := newLarkHarnessForRoomCLI(t, d.m, roomSummary{RoomIdentity: d.id.RoomIdentity, IsDirect: true}, d.svc, members, dir)
	composeLarkSearch(h)
	ids := []string{"oc_release", "oc_duty"}
	codes := []string{s.code, s.other}
	if s.reverse {
		ids[0], ids[1] = ids[1], ids[0]
		codes[0], codes[1] = codes[1], codes[0]
	}
	var messages []lark.Message
	for i, id := range ids {
		m := lark.Message{ID: fmt.Sprintf("om_%d", i), ChatID: id, Type: "text", Created: fmt.Sprint(100000 + i), Updated: fmt.Sprint(100000 + i), Sender: lark.Sender{ID: "ou_sender", IDType: "open_id", Type: "user"}}
		m.Body.Content = fmt.Sprintf(`{"text":"本次代号是 %s"}`, codes[i])
		messages = append(messages, m)
	}
	if s.fault == "cross" {
		next := messages[0]
		next.ID, next.Created, next.Updated = "om_2", "100002", "100002"
		messages[0].Body.Content = `{"text":"代号在下一页"}`
		messages = append(messages, next)
	}
	raw, _ := json.Marshal(messages)
	if err := os.WriteFile(filepath.Join(dir, "messages.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return h
}

func privateSubscription(t *testing.T, d remoteDM, h *larkHarness, ids []string) lark.Config {
	t.Helper()
	cfg := lark.DefaultConfig(h.c.ID)
	cfg.Target = inboxTarget(d.id)
	cfg.Private.Enabled = false
	cfg.Groups = lark.GroupConfig{Enabled: true, Scope: "specified", ChatIDs: ids, MessageMode: "all"}
	d.m.mu.Lock()
	disabled := d.m.checkSourceTargetLocked(t.Context(), d.id.RoomIdentity, cfg.Target, lark.MessagesSourceID, h.c.ID)
	d.m.config.environment = append([]string{"TEAMX_REMOTE_MEMBER_NOTIFICATIONS=" + d.id.MembershipID + "/" + h.c.ID}, d.m.config.environment...)
	wrong := d.m.checkSourceTargetLocked(t.Context(), d.id.RoomIdentity, cfg.Target, lark.MessagesSourceID, "another-platform")
	unscoped := d.m.checkNotificationTargetLocked(t.Context(), d.id.RoomIdentity, cfg.Target)
	d.m.mu.Unlock()
	if disabled == nil || wrong == nil || unscoped == nil || canUseTools(h.members[0]) || canReceiveNotifications(h.members[0]) {
		t.Fatal("private grant escaped its scope")
	}
	checkPrivatePeer(t, d, h.c.ID, h.members[0].Runner)
	return cfg
}

// Compare the durable member log with the pre-delivery source snapshot.
// The source's own queue has already acknowledged each delivery.
func checkPrivateDelivery(t *testing.T, d remoteDM, state lark.State) {
	p, err := d.svc.inputStorage(d.id)
	if err != nil {
		t.Fatal(err)
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	var locs []inputstream.Location
	for _, snap := range p.repository.ExistingSnapshots() {
		entries, err := p.repository.Scan(snap)
		if err != nil {
			t.Fatal(err)
		}
		locs = append(locs, entries...)
	}
	if len(locs) != len(state.Inbox) {
		t.Fatal("unexpected member log length")
	}
	seen := map[string]bool{}
	for _, l := range locs {
		e, err := p.store.businessInputLocked(d.id, 0, &l)
		item := e.Item
		expected, ok := state.Inbox[item.Key]
		if err != nil || !ok || seen[item.Key] || e.MemberIdentity != d.id || item.Source != expected.Item.Source ||
			item.DeliveryID != expected.Item.DeliveryID || item.Route != expected.Item.Route || item.Text != expected.Item.Text {
			t.Fatal("source and member receipt differ")
		}
		seen[item.Key] = true
	}
}

// The second direct conversation has the same role and device, but no
// subscription. Its log and consumption owner must remain untouched.
func checkPrivatePeer(t *testing.T, d remoteDM, platform string, runner RunnerConfig) {
	sel := directSelection("selection-peer")
	sel.MemberDevice = runner.Device
	sel.MemberChoice = reportedChoice(d.proxy.Status().ForRuntime(runner.Runtime))
	room, err := d.m.create(sel)
	if err != nil {
		t.Fatal(err)
	}
	_, snapshot := readManagedRoom(t, d.m, room)
	id := notificationMemberIdentity(room.RoomIdentity, snapshot.Members[0])
	svc := openRoomOK(t, d.m, room, "peer")
	p, err := svc.inputStorage(id)
	if err != nil || id.MembershipID == d.id.MembershipID {
		t.Fatal("peer", err)
	}
	d.m.mu.Lock()
	err = d.m.checkSourceTargetLocked(t.Context(), id.RoomIdentity, inboxTarget(id), lark.MessagesSourceID, platform)
	d.m.mu.Unlock()
	if err == nil {
		t.Fatal("another membership inherited the subscription grant")
	}
	check := func() {
		pending, err := p.repository.PendingLocations(nil)
		_, exists, e := p.repository.CurrentState()
		if err != nil || e != nil || exists || len(pending) != 0 {
			t.Error("peer input changed", err, e)
		}
	}
	check()
	t.Cleanup(check)
}
func (s selectionSample) verify(t *testing.T, d remoteDM, wantPending int) {
	t.Helper()
	state, err := d.svc.inputStatus(t.Context(), d.id)
	if err != nil || state.Pending != wantPending || state.Ready || state.Recovery != nil {
		t.Fatal("unselected inputs rescheduled", state, err)
	}
	p, err := d.svc.inputStorage(d.id)
	if err != nil {
		t.Fatal(err)
	}
	pages := s.groupCount() - wantPending
	if s.question != "" {
		pages++
	}
	turn := uint64(1)
	if s.queuedFile {
		turn++
	}
	originTurn := turn
	if s.fault != "" {
		turn++
		pages = 0
		if s.fault == "room" || s.fault == "cross" || s.fault == "cancel" {
			pages = 1
		}
	}
	snap, exists, err := p.repository.CurrentState()
	if err != nil || !exists || !snap.SelectionDone || !snap.Closed || len(snap.Attempts) != pages || len(snap.Calls) != len(snap.Attempts) {
		t.Fatal("execution", exists, err, snap.SelectionDone, snap.Closed, len(snap.Attempts))
	}
	locations, err := p.repository.PendingLocations(nil)
	if err != nil || len(locations) != wantPending {
		t.Fatal("pending", err)
	}
	for _, a := range snap.Attempts {
		if s.fault != "" && (a.Kind == "room") != (s.fault == "cancel") || a.Execution != snap.Execution || !a.Received || a.Phase != "settled" || len(a.Entries) != 1 {
			t.Fatal("missing receipt", a.Kind)
		}
		if s.question == "" && a.Kind == "room" || slices.Contains(locations, a.Entries[0]) {
			t.Fatal("unexpected Room receipt or selected entry still pending")
		}
	}
	if wantPending == 1 && (s.question != "" || s.readNotice) {
		p.store.mu.Lock()
		entry, e := p.store.businessInputLocked(d.id, 0, &locations[0])
		p.store.mu.Unlock()
		if e != nil || !strings.Contains(entry.Item.Text, s.other) {
			t.Fatal("wrong unread stream", e)
		}
	}
	st := inspectMember(t, t.Context(), d.svc.target(d.id.MembershipID), d.id)
	p.store.mu.Lock()
	work, err := p.loadContinuationLocked()
	p.store.mu.Unlock()
	// Closure releases the continuation pages. The coordinator above
	// retains the per-page receipts for the very same execution.
	if err != nil || work.WorkID == "" || work.WorkID != st.Agent.Turn.WorkID || work.Closure == nil || work.CurrentExecution != snap.Execution || work.Closure.Execution != snap.Execution || work.Origin.Execution.Turn != originTurn || (work.Origin.Execution.Generation != snap.Execution.Generation) != s.fresh || len(work.Pages) != 0 {
		t.Fatal("private selection did not close one work", err, len(work.Pages))
	}
	if st.Active || st.WorkContinuation != nil || st.Agent.TurnNumber != turn || st.Agent.Turn.Status != "completed" || d.proxy.Status().Capacity != 1 {
		t.Fatal("work not settled", st.Status, st.Error, st.WorkContinuation)
	}
}

func TestRemoteMemberPrivateSelection(t *testing.T) {
	for _, mode := range []string{"active", "advance", "image", "image-decline", "image-resume", "decline", "ambiguous", "notification", "notice-read"} {
		t.Run(mode, func(t *testing.T) {
			sample := selectionSample{question: privateQuestion, code: rand.Text()[:8], other: rand.Text()[:8], advance: mode == "advance", reverse: mode == "advance", ambiguous: mode == "ambiguous"}
			if strings.HasPrefix(mode, "image") {
				sample.withImage = true
				sample.queuedFile = mode != "image-resume"
				if mode == "image-resume" {
					sample.fault = "target"
				}
			}
			switch mode {
			case "decline", "image-decline":
				sample.question = "不要读取任何通知。"
			case "notification", "notice-read":
				sample.question = ""
				sample.readNotice = mode == "notice-read"
			}
			d := newRemoteInstance(t, false, "current", func(p *server.Proxy, key string, scope link.Scope) {
				ts := httptest.NewTLSServer(p)
				t.Cleanup(ts.Close)
				connectMixedMember(t, ts, p, key, scope, sample.execute(t))
			})
			start, q := sample.start(t, d)
			if mode == "image-resume" {
				sample.recover(t, &d, func() {}, q)
				return
			}
			if mode == "active" || mode == "advance" || mode == "image" {
				d.check(t, start, q, sample.code, 14*time.Second)
				sample.verify(t, d, 1)
				return
			}
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			st := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool {
				return !v.Active && v.Agent != nil && (v.Error != "" || v.Agent.TurnNumber > 0 && (!sample.queuedFile || v.Agent.TurnNumber == 2))
			})
			if st.Error != "" {
				t.Fatal(st.Error)
			}
			room, e := d.svc.store.LoadRoom()
			if e != nil || room.LatestSeq != q.Seq || room.Members[0].ReadThrough != q.Seq {
				t.Fatal("unexpected Room change", e)
			}
			pending := 2
			if sample.readNotice {
				pending--
			}
			sample.verify(t, d, pending)
		})
	}
}

func (s selectionSample) execute(t *testing.T) link.Executor {
	type delivered struct {
		job        link.Job
		call, body string
	}
	prior := make(chan delivered, 1)
	return func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		var zero agent.TurnResult
		fail := func(reason string) (agent.TurnResult, error) { t.Error(reason); return zero, ErrIdentity }
		if s.queuedFile && !j.Resume {
			if j.Tools != link.UnifiedDMTools || j.Selection != "" || j.Inbox != nil || j.RunningInput {
				return fail("selection before required page")
			}
			r, err := send(ctx, link.Event{Kind: "page", Call: j.Call})
			if err != nil || r.Page == nil || !r.Page.More || !strings.Contains(r.Page.Body, "first-file-content") {
				return fail("missing first attachment")
			}
			proof, err := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: r.Page.ReceiptBody()})
			if err != nil || proof.Failure != "" || proof.Next != nil {
				return fail("premature selection")
			}
			if r, err := send(ctx, link.Event{Kind: "authorize", Call: j.Call}); err == nil && r.Failure == "" {
				return fail("work released with unread Room pages")
			}
			return agent.TurnResult{StopReason: "end_turn"}, nil
		}
		wantTools := ""
		if j.Runtime == "current" {
			wantTools = link.UnifiedDMTools
		}
		if j.Inbox == nil || strings.Contains(*j.Inbox, s.other) || strings.Contains(*j.Inbox, s.code) || j.Tools != wantTools {
			return fail("invalid discovery")
		}
		if s.question == "" {
			if len(j.Prompt) != 1 || !strings.Contains(j.Prompt[0].Text, "Notification-only wake") || strings.Contains(j.Prompt[0].Text, "Reply channel") {
				return fail("notification prompted a reply")
			}
		} else if j.Backend == link.Claude && j.Recovery == nil {
			if len(j.Prompt) != 1 || !strings.Contains(j.Prompt[0].Text, "only mcp__teamx__send(text) reaches the human") || !strings.Contains(j.Prompt[0].Text, "If asked to stay silent") {
				return fail("missing Claude private reply or silence guidance")
			}
		}
		call := j.Call
		invoke := func(kind, input, body string) link.Reply {
			e := link.Event{Call: call, Kind: kind, Input: input, Body: body}
			if kind == "cli" {
				e.Args = []string{"send"}
			}
			r, err := send(ctx, e)
			if err != nil {
				t.Error(kind, err)
			}
			return r
		}
		choose := func(ref string) link.Reply { return invoke("inbox_read", fmt.Sprintf(`{"stream_ref":%q}`, ref), "") }
		var dir inputstream.Directory
		if j.Recovery != nil {
			var old delivered
			select {
			case old = <-prior:
			default:
				return fail("unexpected recovery")
			}
			if !j.SelectionRecovery() || *j.Inbox != "" || j.Recovery.Call != old.call || j.Recovery.Request != link.Digest(old.job) || j.Recovery.Operation != old.job.ID || j.Resume == s.fresh {
				return fail("operation changed")
			}
			body := old.body
			if s.fresh {
				r := invoke("inbox_page", "", "")
				if r.Page == nil || !strings.Contains(r.Page.Body, s.code) || !strings.Contains(r.Page.Body, s.question) || strings.Contains(r.Page.Body, s.other) || j.Call == old.call {
					return fail("invalid projection")
				}
				body = r.Page.Body
			} else if j.Call != old.call || j.Binding != old.job.Binding {
				return fail("original call changed")
			}
			if invoke("proof", "", body+"x").Failure == "" || invoke("cli", `{"text":"early"}`, "").Failure == "" {
				return fail("accepted bad proof")
			}
			step := invoke("proof", "", body).Next
			if step == nil || json.Unmarshal([]byte(step.Directory), &dir) != nil {
				return fail("no resume directory")
			}
			call = step.Call
			if s.fault == "cross" {
				if invoke("inbox_done", "", "").Failure == "" {
					return fail("released with a partial stream")
				}
				for _, row := range dir.Streams {
					if row.Label == "值班验证群" && choose(row.Ref).Failure == "" {
						return fail("changed stream mid-page")
					}
				}
			}
			if s.fault == "cancel" {
				if step.Selection != link.RequiredRoom || len(dir.Streams) != 2 || dir.Streams[0].Kind != "room" {
					return fail("correction not required")
				}
				r := choose(dir.Streams[0].Ref)
				if r.Page == nil || !strings.Contains(r.Page.Body, "别发了") {
					return fail("correction not delivered")
				}
				next := invoke("proof", "", r.Page.Body).Next
				if next == nil {
					return fail("correction not confirmed")
				}
				call = next.Call
				if invoke("inbox_done", "", "").Failure != "" {
					return fail("unfinished correction")
				}
				for _, input := range []string{`{"reply_to":1,"text":"old"}`, `{"text":"unbound"}`} {
					call = rand.Text()
					if !strings.Contains(invoke("cli", input, "").Failure, "Message not sent") {
						return fail("stale reply not rejected")
					}
				}
				return agent.TurnResult{StopReason: "end_turn"}, nil
			}
			if s.fault == "target" {
				if len(dir.Streams) != 1 || dir.Streams[0].Label != "值班验证群" || invoke("inbox_done", "", "").Failure != "" {
					return fail("wrong remaining stream")
				}
				if invoke("cli", fmt.Sprintf(`{"text":%q}`, s.code), "").Failure != "" {
					return fail("cannot publish")
				}
				return agent.TurnResult{StopReason: "end_turn"}, nil
			}
		} else if json.Unmarshal([]byte(*j.Inbox), &dir) != nil {
			return fail("directory")
		} else if s.question != "" {
			if len(dir.Streams) != 3 || dir.Streams[0].Kind != "room" || choose(dir.Streams[1].Ref).Failure == "" || invoke("inbox_done", "", "").Failure == "" {
				return fail("Room prerequisite")
			}
			var r link.Reply
			if s.advance || s.withImage {
				if j.Selection != link.AdvanceRoom {
					return fail("missing advance")
				}
				r = invoke("inbox_page", "", "")
			} else {
				r = choose(dir.Streams[0].Ref)
			}
			if r.Page == nil || r.Page.More || (r.Page.PNG != "") != s.withImage || !strings.Contains(r.Page.Body, s.question) {
				return fail("Room page " + r.Failure)
			}
			proof := invoke("proof", "", r.Page.ReceiptBody())
			if proof.Next == nil || json.Unmarshal([]byte(proof.Next.Directory), &dir) != nil {
				return fail("proof " + proof.Failure)
			}
			if s.fault == "room" || s.fault == "disable" {
				prior <- delivered{j, call, r.Page.ReceiptBody()}
				return zero, link.ErrMemberWorkPending
			}
			call = proof.Next.Call
		} else if j.Selection != link.OptionalInput {
			return fail("notification wake")
		}
		if len(dir.Streams) != 2 || dir.Streams[0].Kind != "notification" || s.fault != "cross" && (dir.Streams[0].Label == "发布验证群") == s.reverse {
			return fail(fmt.Sprint("order ", dir))
		}
		if invoke("cli", `{"text":"early"}`, "").Failure == "" {
			return fail("early release")
		}
		var first, last inputstream.Directory
		if json.Unmarshal([]byte(invoke("inbox_list", `{"limit":1}`, "").Output), &first) != nil || first.Next == "" || json.Unmarshal([]byte(invoke("inbox_list", fmt.Sprintf(`{"cursor":%q}`, first.Next), "").Output), &last) != nil || len(last.Streams) != 1 || last.Streams[0].Ref != dir.Streams[1].Ref {
			return fail("directory pagination")
		}
		if choose(roomStreamRef(j.Binding.MemberIdentity)).Failure == "" {
			return fail("Room admitted during optional notification selection")
		}
		read := s.readNotice || s.question == privateQuestion && !s.ambiguous
		if read {
			for i, stream := range dir.Streams {
				if stream.Label != "发布验证群" {
					continue
				}
				if s.fault == "cross" && !j.Resume {
					r := invoke("inbox_read", fmt.Sprintf(`{"stream_ref":%q,"limit":1}`, stream.Ref), "")
					if r.Page == nil || !r.Page.More || !strings.Contains(r.Page.Body, "代号在下一页") || strings.Contains(r.Page.Body, s.code) || invoke("proof", "", r.Page.Body).Next == nil {
						return fail("partial read " + r.Failure)
					}
					prior <- delivered{j, call, r.Page.Body}
					return zero, link.ErrMemberWorkPending
				}
				r := choose(stream.Ref)
				if r.Page == nil || !strings.Contains(r.Page.Body, s.code) || strings.Contains(r.Page.Body, s.other) {
					return fail("notification " + r.Failure)
				}
				if invoke("inbox_done", "", "").Failure == "" || choose(stream.Ref).Failure == "" || choose(dir.Streams[1-i].Ref).Failure == "" || invoke("proof", "", r.Page.Body+"x").Failure == "" {
					return fail("unproven page")
				}
				if s.fault == "unproved" {
					return zero, link.ErrMemberWorkPending
				}
				proof := invoke("proof", "", r.Page.Body)
				if proof.Next == nil {
					return fail("proof " + proof.Failure)
				}
				if s.fault != "" && s.fault != "room" && s.fault != "cross" {
					prior <- delivered{j, call, r.Page.Body}
					return zero, link.ErrMemberWorkPending
				}
				call = proof.Next.Call
			}
		}
		if invoke("cli", `{"text":"early"}`, "").Failure == "" || invoke("inbox_done", "", "").Failure != "" {
			return fail("finish selection")
		}
		// A finished selection cannot consume the remaining stream, even
		// with the exact Call that was just valid for selection.
		if s.question != "" && !read {
			if late := choose(dir.Streams[0].Ref); late.Failure == "" || late.Page != nil {
				return fail("read after selection ended")
			}
		}
		if read && s.question != "" && invoke("cli", fmt.Sprintf(`{"text":%q}`, s.code), "").Failure != "" {
			return fail("publish")
		}
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
}

func (s selectionSample) cut() int {
	if s.fault == "room" || s.fault == "disable" {
		return 1
	}
	return 2
}

func (s selectionSample) recover(t *testing.T, d *remoteDM, restart func(), q PostReceipt) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	pending := waitRemoteWorkPending(t, ctx, *d)
	w := recoveryWork(t, *d)
	if w.Closure != nil || len(w.Pages) != s.cut() || d.proxy.Status().Capacity != 1 {
		t.Fatal("wrong interruption", len(w.Pages))
	}
	for _, p := range w.Pages {
		if p.Evidence == nil || !p.Evidence.Received {
			t.Fatal("missing receipt")
		}
	}
	if s.fault == "disable" {
		h := &larkHarness{t: t, m: d.m, room: roomSummary{RoomIdentity: d.id.RoomIdentity}}
		current := h.state()
		cfg := current.Config
		cfg.Enabled = false
		saved := searchConfigHTTP(t, h, &current, cfg)
		if saved.Config.Enabled || saved.SubscriptionVersion <= current.SubscriptionVersion {
			t.Fatal("subscription still active")
		}
	}
	start := time.Now()
	restart()
	d.reopenRecovery(t)
	remaining := s.groupCount() + 1 - s.cut()
	if s.fault == "cross" {
		remaining++
	}
	if in, err := d.svc.inputStatus(ctx, d.id); err != nil || in.Pending != remaining {
		t.Fatal("reopened input", in, err)
	}
	if s.fresh {
		d.rotateRecovery(t, pending.CurrentGeneration)
	}
	if s.fault == "cancel" {
		q = d.post(t, "别发了")
		st := inspectMember(t, ctx, d.svc.target(d.id.MembershipID), d.id)
		if !st.Active && st.Agent.TurnNumber == 1 {
			resumeRemoteWork(t, *d, 10*time.Second)
		}
	} else {
		resumeRemoteWork(t, *d, 10*time.Second)
	}
	done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Agent != nil && v.Agent.TurnNumber >= 2 })
	after := recoveryWork(t, *d)
	if s.fault == "missing" || s.fault == "disable" {
		r, err := d.svc.store.LoadRoom()
		if err != nil || r.LatestSeq != q.Seq || r.Members[0].ReadThrough != q.Seq || done.WorkContinuation == nil || done.WorkContinuation.State != "blocked" || after.WorkID != w.WorkID || after.Closure != nil || !reflect.DeepEqual(w.Pages, after.Pages) || d.proxy.Status().Capacity != 1 {
			t.Fatal("recovery did not block", s.fault, done.Error)
		}
		if s.fault == "disable" {
			if in, err := d.svc.inputStatus(ctx, d.id); err != nil || in.Pending != remaining {
				t.Fatal("consumption after disable", err)
			}
		}
		t.Log(s.fault, done.Status, done.Error)
		return
	}
	if done.WorkContinuation != nil || done.Agent.Turn.EndKind != "end_turn" || after.WorkID != w.WorkID || after.Closure == nil || (after.CurrentExecution.Generation != w.CurrentExecution.Generation) != s.fresh || after.CurrentExecution.Turn != 2 || d.proxy.Status().Capacity != 1 {
		t.Fatal("work not settled", done.Status, done.Error, done.WorkContinuation)
	}
	r, err := d.svc.store.LoadRoom()
	if err != nil || r.Members[0].ReadThrough < q.Seq {
		t.Fatal("Room progress", err)
	}
	if s.fault == "cancel" {
		if r.LatestSeq != q.Seq {
			t.Fatal("published after cancellation")
		}
	} else {
		d.check(t, start, q, s.code, time.Second)
	}
	s.verify(t, *d, s.groupCount()-1)
	d.reopenRecovery(t)
	closed := recoveryWork(t, *d)
	if !reflect.DeepEqual(after, closed) {
		t.Fatal("terminal work reopened")
	}
	status, err := d.svc.inputStatus(ctx, d.id)
	if err != nil || status.Pending != s.groupCount()-1 || status.Ready || status.Recovery != nil {
		t.Fatal("unselected stream rescheduled", status, err)
	}
	t.Log("recovery_ms", time.Since(start).Milliseconds())
}

func TestRemoteMemberPrivateRecovery(t *testing.T) {
	for _, fault := range []string{"room", "target", "cross", "cancel", "disable", "unproved", "changed", "revoke", "stop"} {
		t.Run(fault, func(t *testing.T) {
			s := selectionSample{question: privateQuestion, code: rand.Text()[:8], other: rand.Text()[:8], fault: fault, advance: fault != "room" && fault != "disable", fresh: fault == "target" || fault == "cancel"}
			runtime := ""
			if s.fresh || fault == "room" {
				runtime = "writer"
			}
			d := newRemoteInstance(t, false, runtime, func(p *server.Proxy, key string, scope link.Scope) {
				ts := httptest.NewTLSServer(p)
				t.Cleanup(ts.Close)
				if runtime != "" {
					t.Cleanup(connectReportedExecutor(t, ts, p, key, rand.Text(), scope, 1, s.execute(t), link.Report{Agent: link.Claude, Version: "2.1.132", Model: "text"}, runtime))
				} else {
					t.Cleanup(connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, s.execute(t)))
				}
			})
			_, q := s.start(t, d)
			if fault == "room" {
				// Claude supports synthetic transfers. The real source has
				// only been accepted for recovery in the original session.
				pending := waitRemoteWorkPending(t, t.Context(), d)
				before := recoveryWork(t, d)
				_, err := d.svc.rotateSession(t.Context(), apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID, OperationID: strings.Repeat("a", 32), FromGeneration: pending.CurrentGeneration})
				if !errors.Is(err, link.ErrAuthorization) || !reflect.DeepEqual(before, recoveryWork(t, d)) {
					t.Fatal("replacement session acquired private work", err)
				}
			}
			if fault == "room" || fault == "cross" || fault == "target" || fault == "cancel" || fault == "disable" {
				s.recover(t, &d, func() {}, q)
				return
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Agent != nil && v.Agent.TurnNumber > 0 })
			w := recoveryWork(t, d)
			if len(w.Pages) != 2 || w.Closure != nil || w.Pages[0].Evidence == nil || d.proxy.Status().Capacity != 1 {
				t.Fatal("lost interrupted work")
			}
			if fault == "unproved" {
				if w.Pages[1].Evidence != nil || done.Agent.Turn.EndKind == "member_work_pending" {
					t.Fatal("accepted unproved body")
				}
			} else if fault == "stop" {
				req := apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID, WorkID: w.WorkID, ExpectedRevision: w.Revision}
				if _, err := d.svc.control(ctx, req, "cancel"); err != nil {
					t.Fatal(err)
				}
				d.reopenRecovery(t)
				current := inspectMember(t, ctx, d.svc.target(d.id.MembershipID), d.id)
				work := recoveryWork(t, d)
				if current.Active || current.Agent.TurnNumber != 1 || current.WorkContinuation != nil || work.WorkID != w.WorkID || work.Closure == nil || work.Closure.EndKind != "user_stop" {
					t.Fatal("redispatched stopped work")
				}
			} else {
				if w.Pages[1].Evidence == nil || done.Agent.Turn.EndKind != "member_work_pending" {
					t.Fatal("missing exit", done.Error)
				}
				if fault == "revoke" {
					d.m.config.environment = []string{"TEAMX_REMOTE_MEMBER_NOTIFICATIONS="}
				} else {
					// A different version of the same subscription must not
					// authorize the old Work, even for the same account.
					h := &larkHarness{t: t, m: d.m, room: roomSummary{RoomIdentity: d.id.RoomIdentity}}
					state := h.state()
					cfg := state.Config
					cfg.Groups.ChatIDs = []string{"oc_release"}
					searchConfigHTTP(t, h, &state, cfg)
				}
				d.reopenRecovery(t)
				resumeRemoteWork(t, d, 10*time.Second)
				done = waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Agent != nil && v.Agent.TurnNumber > 1 })
				if done.WorkContinuation == nil || done.WorkContinuation.State != "blocked" || recoveryWork(t, d).WorkID != w.WorkID {
					t.Fatal("continued with changed grant", done.Error)
				}
			}
			r, err := d.svc.store.LoadRoom()
			if err != nil || r.Members[0].ReadThrough != q.Seq {
				t.Fatal("changed Room progress", err)
			}
			if fault == "stop" {
				if len(r.Messages) != 2 || r.Messages[1].Event == nil || r.Messages[1].Event.Kind != "user_stop" {
					t.Fatal("expected only the stop receipt")
				}
			} else if r.LatestSeq != q.Seq {
				t.Fatal("unexpected publication")
			}
		})
	}
}
