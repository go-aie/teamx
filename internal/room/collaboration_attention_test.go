package room

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestCollaborationApprovalReminderKeepsOriginalAction(t *testing.T) {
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
