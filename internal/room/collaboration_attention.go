package room

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

// Notification groups are immutable Room event references, not another work
// ledger. Exact per-Assignment notices and action fences remain authoritative.
func (m *roomManager) syncCollaborationAttention(ctx context.Context, id RoomIdentity) error {
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(id)
	facts, in, _, err := m.collaborationProgressInputLocked(id)
	control, ce := m.loadCollaborationControl(id)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if svc == nil || facts.Scope == nil || facts.Scope.CodePolicy == nil {
		return nil
	}
	in.Now = time.Now().UTC()
	views := m.collaborationOperationViews(facts.collaborationView, collaboration.ProjectProgress(in), control)
	pending := map[string]bool{}
	for _, v := range views {
		pending[v.ID] = v.Status == "pending"
	}
	var notices []collaboration.OperationNotice
	for _, r := range svc.collaborationExecutions() {
		for _, n := range r.Snapshot().OperationNotices {
			if pending[n.Key] && n.Source == id && n.Seq > 0 && !n.Deferred {
				notices = append(notices, n)
			}
		}
	}
	return notifyCollaborationAttention(ctx, svc, *facts.Scope, notices, in.Now)
}

func collaborationLeadReplied(state RoomSnapshot, d collaboration.Definition, seq uint64) bool {
	for _, msg := range state.Messages {
		if msg.ordinary() && msg.ReplyTo == seq && msg.Author.Kind == "agent" && msg.Author.ID == d.Lead.AgentID && msg.AuthorMembershipID == d.Lead.MembershipID {
			return true
		}
	}
	return false
}

func collaborationNoticeAnchor(state RoomSnapshot, d collaboration.Definition, seq uint64) uint64 {
	if collaborationLeadReplied(state, d, seq) {
		return seq
	}
	anchor := seq
	for _, msg := range state.Messages {
		if e := msg.Event; e != nil && e.Kind == "collaboration_attention_required" && slices.Contains(e.RelatedSeqs, seq) {
			anchor = e.SourceSeq
			if collaborationLeadReplied(state, d, anchor) {
				return anchor
			}
			// A Lead may reply to the grouped Inbox event itself. Only the
			// display anchor changes; authorization still uses the notice.
			if collaborationLeadReplied(state, d, msg.Seq) {
				return msg.Seq
			}
		}
	}
	return anchor
}

func collaborationNoticeDisplaySeq(state RoomSnapshot, d collaboration.Definition, seq uint64) uint64 {
	anchor := collaborationNoticeAnchor(state, d, seq)
	var display uint64
	for _, msg := range state.Messages {
		if msg.ordinary() && (msg.ReplyTo == seq || msg.ReplyTo == anchor) && msg.Author.Kind == "agent" && msg.Author.ID == d.Lead.AgentID && msg.AuthorMembershipID == d.Lead.MembershipID {
			return msg.Seq
		}
		if e := msg.Event; e != nil {
			if e.Kind == "collaboration_attention_fallback" && (e.SourceSeq == seq || slices.Contains(e.RelatedSeqs, seq)) {
				display = msg.Seq
			} else if msg.Seq == seq && e.Kind == "collaboration_action_required" && display == 0 {
				display = msg.Seq // Immutable historical public notifications remain readable.
			}
		}
	}
	return display
}

// Lead input is brief facts, grouped by the actual kind of human work. An unanswered group
// gets one fallback mention after a bounded grace; polling/restarts do not renew
// it, deferred/resolved items drop out, and one Lead reply covers the whole group.
func notifyCollaborationAttention(ctx context.Context, svc *service, d collaboration.Definition, notices []collaboration.OperationNotice, now time.Time) error {
	state, err := svc.store.LoadRoom()
	if err != nil {
		return err
	}
	leadPresent := false
	for _, member := range state.Members {
		leadPresent = leadPresent || member.AgentID == d.Lead.AgentID && member.MembershipID == d.Lead.MembershipID
	}
	lead, fallback := map[string][]collaboration.OperationNotice{}, map[string][]collaboration.OperationNotice{}
	for _, n := range notices {
		if n.Deferred || n.Seq <= state.ClearedThrough || collaborationLeadReplied(state, d, collaborationNoticeAnchor(state, d, n.Seq)) {
			continue
		}
		delivered, reminded := false, strings.HasPrefix(n.Text, "@"+n.HumanID+" ")
		waitingSince := n.CreatedAt
		for _, msg := range state.Messages {
			if e := msg.Event; e != nil && (e.SourceSeq == n.Seq || slices.Contains(e.RelatedSeqs, n.Seq)) {
				if e.Kind == "collaboration_attention_required" {
					delivered, waitingSince = true, msg.CreatedAt
				}
				reminded = reminded || e.Kind == "collaboration_attention_fallback"
			}
		}
		if leadPresent && !delivered {
			lead[n.Kind] = append(lead[n.Kind], n)
		}
		if !reminded && (delivered || !leadPresent) && !now.Before(waitingSince.Add(collaborationAttentionGrace)) {
			fallback[n.Kind] = append(fallback[n.Kind], n)
		}
	}
	for _, kind := range []string{"final_authorization", "native_approval", "operator_reconcile"} {
		for _, audience := range []string{"lead", "fallback"} {
			group := lead[kind]
			if audience == "fallback" {
				group = fallback[kind]
			}
			slices.SortFunc(group, func(a, b collaboration.OperationNotice) int { return strings.Compare(a.Key, b.Key) })
			for len(group) > 0 {
				size := min(64, len(group))
				if err := publishCollaborationAttention(ctx, svc, d, group[:size], audience, now); err != nil {
					return err
				}
				group = group[size:]
			}
		}
	}
	return nil
}

func publishCollaborationAttention(ctx context.Context, svc *service, d collaboration.Definition, notices []collaboration.OperationNotice, audience string, now time.Time) error {
	keys, texts, seqs := []string{}, []string{}, []uint64{}
	for _, n := range notices {
		keys, texts, seqs = append(keys, n.Key), append(texts, n.Text), append(seqs, n.Seq)
	}
	eventID := referenceDigest("collaboration_attention_", d.Lead.RoomIdentity, audience, keys)
	event := RoomEvent{ID: eventID, Kind: "collaboration_attention_required", SourceSeq: seqs[0], RelatedSeqs: seqs, OperationID: eventID, ResultVersion: 1, ResultRef: "collaboration/attention", Actor: Author{Kind: "system", ID: "collaboration"}}
	state, err := svc.store.LoadRoom()
	if err != nil {
		return err
	}
	if _, ok := state.EventReceipts[roomEventKey(event)]; ok {
		return nil
	}
	text := strings.Join(texts, "\n")
	var mentions []MessageMention
	if audience == "lead" {
		event.Targets = []string{d.Lead.MembershipID}
		// A group shares one operation kind and one reply anchor.
		switch notices[0].Kind {
		case "native_approval":
			text += "\n请按任务编号提醒，省略 PR 编号和链接。系统会附带审批入口，无需文字答复。"
		case "final_authorization":
			text += "\n关联提醒会附带最终授权卡，无需文字答复或手写链接。"
		}
	} else {
		event.Kind = "collaboration_attention_fallback"
		prefix := "@" + notices[0].HumanID
		reason := map[string]string{"final_authorization": "需要你授权本次协作的最终合入。", "native_approval": "任务等待平台批准，请协调有权账号处理。", "operator_reconcile": "原操作结果仍待核对，相关任务无法安全继续。"}[notices[0].Kind]
		text = prefix + " " + reason
		mentions = []MessageMention{{Start: 0, End: len(utf16.Encode([]rune(prefix))), Kind: "human", ID: notices[0].HumanID}}
	}
	_, err = callRoomWrite[PostReceipt](ctx, svc.room, AppendRoomEvent{RoomIdentity: d.Lead.RoomIdentity, Event: event, Summary: text, CreatedAt: now.UTC(), Mentions: mentions})
	return err
}
