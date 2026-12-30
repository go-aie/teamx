package room

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestCollaborationApprovalReminderKeepsOriginalAction(t *testing.T) {
	parallelFixtureTest(t)
	for _, kind := range []string{"native_approval", "final_authorization"} {
		t.Run(kind, func(t *testing.T) {
			m, room, q, r := collaborationOperationActionFixture(t, kind == "final_authorization")
			svc := mustSourceService(t, m, room.RoomIdentity)
			e := r.Snapshot()
			n := e.OperationNotices[0]
			state, err := svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			var anchor, eventSeq uint64
			for _, msg := range state.Messages {
				if event := msg.Event; event != nil && event.Kind == "collaboration_attention_required" {
					if !strings.Contains(msg.Text, "无需文字答复") || anchor != 0 {
						t.Fatal("expected one reminder-only input", msg)
					}
					if kind == "native_approval" && !strings.Contains(msg.Text, "按任务编号提醒") {
						t.Fatal("task numbers must not be presented as PR numbers", msg)
					}
					anchor, eventSeq = event.SourceSeq, msg.Seq
				}
			}
			if n.Kind != kind || anchor == 0 || anchor != n.Seq {
				t.Fatal("missing original action anchor", n.Kind, anchor)
			}
			v, err := m.collaborationProjection(q)
			if err != nil {
				t.Fatal(err)
			}
			g := localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, *v.Scope)
			if g == nil || !strings.Contains(g.Hint, `"$TEAMX_CLI" send --reply-to SOURCE_SEQ`) || !strings.Contains(g.Hint, "never use question or publish_question") {
				t.Fatal("missing reminder guidance", g)
			}
			if kind == "final_authorization" {
				view := e.View()
				view.Guidance = g
				body, err := json.Marshal(agentExecutionView(view, "acceptance", e.Acceptances[len(e.Acceptances)-1].ID))
				var got collaboration.ExecutionView
				if err != nil || json.Unmarshal(body, &got) != nil || got.Guidance == nil || got.Guidance.CodeReferences != g.CodeReferences ||
					!strings.Contains(got.Guidance.Hint, "End this turn") || strings.Contains(got.Guidance.Hint, "--reply-to") || !strings.Contains(g.Hint, "--reply-to") {
					t.Fatal("acceptance must leave messaging to the reminder turn", got.Guidance, err)
				}
			}
			reply, err := callRoomWrite[PostReceipt](t.Context(), svc.room, PostMessage{
				RoomIdentity: room.RoomIdentity, Caller: agentCallerIdentity(v.Scope.Lead),
				ClientMessageID: "lead-reminder", ReplyTo: eventSeq, Text: "请通过原入口处理。",
			})
			if err != nil {
				t.Fatal(err)
			}
			state, err = svc.store.LoadRoom()
			if err != nil || collaborationNoticeDisplaySeq(state, *v.Scope, anchor) != reply.Seq {
				t.Fatal("reply to the attention event must display the original card", err)
			}
			v, err = m.collaborationProjection(q)
			if err != nil || v.Progress == nil {
				t.Fatal("missing progress", err)
			}
			if len(v.Questions) != 0 || v.Progress.PendingAnswers != 0 || len(v.Operations) != 1 || v.Operations[0].ID != n.Key || !v.Operations[0].NeedsHuman {
				t.Fatal("reminder created a question or changed the pending action", v.Progress.PendingAnswers, v.Operations)
			}
		})
	}
}

func TestCollaborationAttentionGroupsLeadAndFallbackWithoutRepeatedMentions(t *testing.T) {
	parallelFixtureTest(t)
	for _, answered := range []bool{false, true} {
		t.Run(map[bool]string{false: "unanswered", true: "lead_reply"}[answered], func(t *testing.T) {
			m, room, _, r := collaborationOperationActionFixture(t, true)
			m.mu.Lock()
			base, _ := m.readCollaborationLocked(room.RoomIdentity)
			m.mu.Unlock()
			d := *base.Scope
			svc := mustSourceService(t, m, room.RoomIdentity)
			n := r.Snapshot().OperationNotices[0]
			other := n
			other.Key, other.Text = n.Key+"-related", "任务 #3：需要你授权本次协作合入 main"
			other.CreatedAt = n.CreatedAt.Add(time.Millisecond)
			receipt, err := callRoomWrite[PostReceipt](t.Context(), svc.room, AppendRoomEvent{RoomIdentity: room.RoomIdentity, Event: RoomEvent{ID: other.Key, Kind: "collaboration_operation_pending", OperationID: other.Key, ResultVersion: 1, ResultRef: "assignment:related", Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: other.Text, CreatedAt: other.CreatedAt})
			if err != nil {
				t.Fatal(err)
			}
			other.Seq = receipt.Seq
			third := other
			third.Key, third.Text = other.Key+"-third", "任务 #4：需要你授权本次协作合入 main"
			receipt, err = callRoomWrite[PostReceipt](t.Context(), svc.room, AppendRoomEvent{RoomIdentity: room.RoomIdentity, Event: RoomEvent{ID: third.Key, Kind: "collaboration_operation_pending", OperationID: third.Key, ResultVersion: 1, ResultRef: "assignment:third", Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: third.Text, CreatedAt: third.CreatedAt})
			if err != nil {
				t.Fatal(err)
			}
			third.Seq = receipt.Seq
			// The fixture already notified its first notice. A new independent
			// same-kind item must receive its own notification, without re-alerting n.
			for range 2 {
				if err = notifyCollaborationAttention(t.Context(), svc, d, []collaboration.OperationNotice{n, other, third}, other.CreatedAt); err != nil {
					t.Fatal(err)
				}
			}
			if answered {
				for i, notice := range []collaboration.OperationNotice{n, other} {
					_, err = callRoomWrite[PostReceipt](t.Context(), svc.room, PostMessage{RoomIdentity: room.RoomIdentity, Caller: agentCaller(d.Lead.AgentID, d.Lead.MembershipID), ClientMessageID: notice.Key + "-reply", ReplyTo: notice.Seq, Text: "请确认本次协作合入 main。"})
					if err != nil {
						t.Fatal(i, err)
					}
				}
			}
			for range 2 {
				if err = notifyCollaborationAttention(t.Context(), svc, d, []collaboration.OperationNotice{n, other, third}, other.CreatedAt.Add(3*time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			state, err := svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			leads, fallbacks := 0, 0
			for _, msg := range state.Messages {
				if e := msg.Event; e != nil {
					switch e.Kind {
					case "collaboration_attention_required":
						leads++
						if !slices.Equal(e.Targets, []string{d.Lead.MembershipID}) || len(msg.Mentions) != 0 || strings.Contains(msg.Text, "send --") || state.publicMessage(msg) && state.Version == collaborationRoomVersion {
							t.Fatal("Lead input became a human alert", msg)
						}
					case "collaboration_attention_fallback":
						fallbacks++
						if len(msg.Mentions) != 1 || !validMentions(msg.Text, msg.Mentions) || !slices.Contains(e.RelatedSeqs, n.Seq) || !slices.Contains(e.RelatedSeqs, other.Seq) || !slices.Contains(e.RelatedSeqs, third.Seq) {
							t.Fatal("fallback did not group the exact notices", msg)
						}
					}
				}
			}
			if !answered {
				for _, notice := range []collaboration.OperationNotice{n, other, third} {
					late := PostMessage{RoomIdentity: room.RoomIdentity, Caller: agentCallerIdentity(d.Lead), ClientMessageID: notice.Key + "-late", ReplyTo: notice.Seq, Text: "请授权合入。"}
					if err := checkCollaborationReminder(state, late, time.Now()); err == nil {
						t.Fatal("late reminder after grouped fallback", notice.Seq)
					}
				}
			}
			wantFallback := 1
			if answered {
				wantFallback = 0
			}
			if leads != 2 || fallbacks != wantFallback {
				t.Fatal("notification repeated or answered items escalated", leads, fallbacks)
			}
			if r.Snapshot().FinalAuthorization != nil {
				t.Fatal("Lead explanation granted permission")
			}
			if answered && (collaborationNoticeAnchor(state, d, third.Seq) != other.Seq || collaborationNoticeDisplaySeq(state, d, third.Seq) != collaborationNoticeDisplaySeq(state, d, other.Seq)) {
				t.Fatal("one Lead reply did not cover the related group")
			}
		})
	}
}

func TestCollaborationMergeObservationGraceKeepsTheOriginalDeadline(t *testing.T) {
	created := time.Now().UTC()
	b, _ := json.Marshal(collaborationOperationBasis{OriginalOperationID: "original-merge"})
	n := collaboration.OperationNotice{Kind: "operator_reconcile", Basis: string(b), CreatedAt: created}
	e := collaboration.Execution{CodeMerges: []collaboration.CodeMerge{{State: codeapi.MergeUnknown, Request: codeapi.MergeRequest{RequestID: "original-merge"}}}}
	if !collaborationNoticeObservingMerge(e, n, created.Add(30*time.Second)) || collaborationNoticeObservingMerge(e, n, created.Add(2*time.Minute)) {
		t.Fatal("observation does not retain its bounded original grace")
	}
	e.CodeMerges[0].State = codeapi.MergeApplied
	if collaborationNoticeObservingMerge(e, n, created) {
		t.Fatal("a confirmed result still waits for human inspection")
	}
}

func TestCollaborationAttentionEventReferencesAreBoundedAndImmutable(t *testing.T) {
	h, _ := collaborationFixture(t, 0)
	first := roomCall[PostReceipt](t, h, h.post(agentCaller("lead", "generation-lead"), "first", "First request"))
	second := roomCall[PostReceipt](t, h, h.post(agentCaller("lead", "generation-lead"), "second", "Second request"))
	q := AppendRoomEvent{RoomIdentity: h.id, Event: RoomEvent{ID: "group", Kind: "collaboration_attention_required", SourceSeq: first.Seq, RelatedSeqs: []uint64{first.Seq, second.Seq}, OperationID: "group", ResultVersion: 1, ResultRef: "collaboration/attention", Targets: []string{"generation-lead"}, Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: "Two requests need human input", CreatedAt: time.Now()}
	receipt := roomCall[PostReceipt](t, h, q)
	if replay := roomCall[PostReceipt](t, h, q); replay.Seq != receipt.Seq {
		t.Fatal("group was published twice", receipt, replay)
	}
	q.Event.RelatedSeqs[1] = first.Seq
	roomError[PostReceipt](t, h, q, ErrInvalid)
	q.Event.RelatedSeqs = []uint64{first.Seq, receipt.Seq + 1}
	roomError[PostReceipt](t, h, q, ErrInvalid)
	q.Event.RelatedSeqs = []uint64{second.Seq}
	roomError[PostReceipt](t, h, q, ErrInvalid)
	q.Event.RelatedSeqs = []uint64{first.Seq}
	roomError[PostReceipt](t, h, q, ErrConflict)
	h.reload(t, true)
	state, err := h.store.LoadRoom()
	if err != nil || !slices.Equal(state.Messages[len(state.Messages)-1].Event.RelatedSeqs, []uint64{first.Seq, second.Seq}) {
		t.Fatal("caller mutation changed the persisted group", state, err)
	}
	if state.publicMessage(state.Messages[len(state.Messages)-1]) {
		t.Fatal("Lead-only group became a human message")
	}
}

func TestCollaborationAttentionGraceStartsAtActualLeadNotification(t *testing.T) {
	parallelFixtureTest(t)
	m, room, _, r := collaborationOperationActionFixture(t, true)
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	m.mu.Unlock()
	svc := mustSourceService(t, m, room.RoomIdentity)
	n := r.Snapshot().OperationNotices[0]
	n.Key += "-restored"
	n.CreatedAt = n.CreatedAt.Add(-time.Hour)
	n.Seq = 0
	receipt, err := appendCollaborationOperationNotice(t.Context(), svc, r.Snapshot().Assignment.ID, n)
	if err != nil {
		t.Fatal(err)
	}
	n.Seq = receipt.Seq
	now := time.Now().UTC()
	for _, elapsed := range []time.Duration{0, time.Minute, 3 * time.Minute} {
		if err := notifyCollaborationAttention(t.Context(), svc, *base.Scope, []collaboration.OperationNotice{n}, now.Add(elapsed)); err != nil {
			t.Fatal(err)
		}
		state, err := svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		reminders := 0
		for _, msg := range state.Messages {
			if e := msg.Event; e != nil && e.Kind == "collaboration_attention_fallback" && slices.Contains(e.RelatedSeqs, n.Seq) {
				reminders++
			}
		}
		want := 0
		if elapsed == 3*time.Minute {
			want = 1
		}
		if reminders != want {
			t.Fatal("old saved work consumed the Lead response grace", elapsed, reminders)
		}
	}
}

func TestFinalAuthorizationCompanion(t *testing.T) {
	d := collaboration.Definition{Lead: MemberIdentity{AgentID: "lead", MembershipID: "current"}}
	v := collaborationOperationView{AssignmentID: "t4", NoticeSeq: 17, NoticeKey: "auth", DisplaySeq: 20, HumanID: "owner"}
	s := RoomSnapshot{Version: collaborationRoomVersion, ClearedThrough: 15, Messages: []RoomMessage{
		{Seq: 16, Event: &RoomEvent{Kind: "attention_required", ID: "review-abc", Targets: []string{"current"}, ResultRef: "assignment:t4"}},
		{Seq: 17, Event: &RoomEvent{Kind: "collaboration_operation_pending", OperationID: "auth", ResultRef: "assignment:t4"}},
		{Seq: 18, Event: &RoomEvent{Kind: "collaboration_attention_required", SourceSeq: 17, RelatedSeqs: []uint64{17}}},
		{Seq: 19, Author: Author{Kind: "agent", ID: "lead"}, AuthorMembershipID: "current", ReplyTo: 16, Text: "@owner 请确认最终合入"},
		{Seq: 20, Event: &RoomEvent{Kind: "collaboration_attention_fallback", SourceSeq: 17, RelatedSeqs: []uint64{17}}},
	}}
	if got := finalAuthorizationCompanion(s, d, v); got != 19 {
		t.Fatal(got)
	}
	if got := collaborationNoticeDisplaySeq(s, d, v.NoticeSeq); got != 20 {
		t.Fatal("original fallback lost", got)
	}
	for _, edit := range []func(*RoomSnapshot){
		func(s *RoomSnapshot) { s.Messages[0].Event.ResultRef = "assignment:old" },
		func(s *RoomSnapshot) { s.Messages[1].Event.OperationID = "other" },
		func(s *RoomSnapshot) { s.Messages[2].Event.RelatedSeqs = []uint64{17, 12} },
		func(s *RoomSnapshot) { s.Messages[3].AuthorMembershipID = "former" },
		func(s *RoomSnapshot) { s.Messages[3].Text = "@owner2 请处理" },
		func(s *RoomSnapshot) { s.Messages[3].ReplyTo = 15 },
		func(s *RoomSnapshot) { s.Messages[4].Event.SourceSeq = 12 },
	} {
		raw, _ := json.Marshal(s)
		var other RoomSnapshot
		if err := json.Unmarshal(raw, &other); err != nil {
			t.Fatal(err)
		}
		edit(&other)
		if got := finalAuthorizationCompanion(other, d, v); got != 0 {
			t.Fatal("unexpected pairing", got)
		}
	}
}

func TestFinalAuthorizationSingleLeadReminder(t *testing.T) {
	parallelFixtureTest(t)
	m, room, _, r := collaborationOperationActionFixture(t, true)
	svc := mustSourceService(t, m, room.RoomIdentity)
	e := r.Snapshot()
	n := e.OperationNotices[0]
	lead := agentCallerIdentity(*e.Acceptances[len(e.Acceptances)-1].Verifier)
	text := "@" + n.HumanID + " 最终候选已确定，请授权合入 main。commit " + e.Delivery.Commit[:8]
	post := PostMessage{RoomIdentity: room.RoomIdentity, Caller: lead, ClientMessageID: "early-summary", Text: text}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	unrelated := post
	unrelated.Text = "@" + n.HumanID + " 其他事项"
	if checkCollaborationReminder(state, unrelated, time.Now()) != nil {
		t.Fatal("unrelated message blocked")
	}
	unrelated.Text, unrelated.ReplyTo = text, 1
	if checkCollaborationReminder(state, unrelated, time.Now()) != nil {
		t.Fatal("ordinary reply blocked")
	}
	if _, err := callRoomWrite[PostReceipt](t.Context(), svc.room, post); err == nil || !strings.Contains(err.Error(), "--reply-to") {
		t.Fatal("standalone reminder not rejected", err)
	}
	post.ClientMessageID, post.ReplyTo, post.Text = "one", n.Seq, "@"+n.HumanID+" 已通过核验，请确认是否合入 main。"
	first, err := callRoomWrite[PostReceipt](t.Context(), svc.room, post)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := callRoomWrite[PostReceipt](t.Context(), svc.room, post); err != nil || replay.Seq != first.Seq {
		t.Fatal("lost receipt replay", err)
	}
	post.ClientMessageID = "two"
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.Kind == "collaboration_attention_required" && msg.Event.SourceSeq == n.Seq {
			post.ReplyTo = msg.Seq
			if _, err := callRoomWrite[PostReceipt](t.Context(), svc.room, post); err == nil || !strings.Contains(err.Error(), "already delivered") {
				t.Fatal("duplicate through group", err)
			}
			return
		}
	}
	t.Fatal("missing authorization group")
}

func TestCollaborationPickerAttention(t *testing.T) {
	parallelFixtureTest(t)
	m, _, q, _ := collaborationOperationActionFixture(t, true)
	read := func() *httptest.ResponseRecorder { return managerHTTP(m, "/v1/collaboration/attention", q) }
	w := read()
	var summary collaborationPickerSummary
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &summary) != nil || summary.Attention != "final_authorization" {
		t.Fatal(w.Code, w.Body.String())
	}
	q.ServiceEpoch = "stale"
	if read().Code == 200 {
		t.Fatal("stale catalog read")
	}
}

func TestCollaborationReviewEventBeforeAuthorizationNotice(t *testing.T) {
	h, _ := collaborationFixture(t, 0)
	lead := agentCaller("lead", "generation-lead")
	user := roomCall[PostReceipt](t, h, h.post(humanCaller, "request", "Please review"))
	event := RoomEvent{ID: "review-t4", Kind: "attention_required", OperationID: "review-t4", ResultVersion: 1, ResultRef: "assignment:t4", Targets: []string{lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}
	review := roomCall[PostReceipt](t, h, AppendRoomEvent{RoomIdentity: h.id, Event: event, Summary: "Verify delivery", CreatedAt: time.Now()})
	post := h.post(lead, "early", "请授权最终合入")
	post.ReplyTo = review.Seq
	_, err := h.addr.Call[PostReceipt](h.ctx, post)
	if err == nil {
		t.Fatal("public reply to technical review accepted")
	}
	w := httptest.NewRecorder()
	writeAPIError(w, err)
	var failure apiError
	if w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Field != "reply_to" ||
		!strings.Contains(failure.Message, "not sent") || !strings.Contains(failure.Hint, "Do not resend") {
		t.Fatal(w.Body.String())
	}

	event.ID, event.OperationID, event.Kind, event.Targets = "notice", "notice", "collaboration_operation_pending", nil
	notice := roomCall[PostReceipt](t, h, AppendRoomEvent{RoomIdentity: h.id, Event: event, Summary: "Awaiting authorization", CreatedAt: time.Now()})
	if notice.Seq != review.Seq+1 {
		t.Fatal("rejected reply was published")
	}
	post.ClientMessageID, post.ReplyTo = "reminder", notice.Seq
	roomCall[PostReceipt](t, h, post)
	post.ClientMessageID, post.ReplyTo, post.Text = "answer", user.Seq, "Review complete"
	roomCall[PostReceipt](t, h, post)
	h.reload(t, true)
	page := publicRead(t, h, ReadLatest, 2, nil, nil)
	if len(page.Messages) != 2 || page.Messages[0].ReplyTo != 0 || page.Messages[1].ReplyTo != user.Seq {
		t.Fatal(page)
	}
	raw := roomCall[ReadPage](t, h, ReadMessages{RoomIdentity: h.id, Caller: humanCaller, Mode: ReadLatest, Latest: 2})
	if raw.Messages[0].ReplyTo != notice.Seq {
		t.Fatal("original action anchor lost")
	}
}
