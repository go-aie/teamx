package room

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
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
			event.FinalAuthorizationFor = notices[0].HumanID
			var basis collaborationOperationBasis
			if len(notices) == 1 && json.Unmarshal([]byte(notices[0].Basis), &basis) == nil && basis.Review != nil {
				event.FinalCandidate = basis.Review.Head.ID
			}
			text += "\n请用 --reply-to " + strconv.FormatUint(event.SourceSeq, 10) + " 仅 @原用户一次，用一句话说明核验结论并请其决定是否合入。勿回复技术评审事件，勿另发总结。系统会附带最终授权卡，无需文字答复。省略版本、链接、测试明细、操作说明和其他待办。"
		}
	} else {
		event.Kind = "collaboration_attention_fallback"
		prefix := "@" + notices[0].HumanID
		reason := map[string]string{"final_authorization": "需要你授权本次协作的最终合入。", "native_approval": "任务等待平台批准，请协调有权账号处理。"}[notices[0].Kind]
		if notices[0].Kind == "operator_reconcile" {
			reason = "相关任务需要核对，请查看任务详情。"
			if len(notices) == 1 && notices[0].Text != "" {
				reason = notices[0].Text
			}
		}
		text = prefix + " " + reason
		mentions = []MessageMention{{Start: 0, End: len(utf16.Encode([]rune(prefix))), Kind: "human", ID: notices[0].HumanID}}
	}
	_, err = callRoomWrite[PostReceipt](ctx, svc.room, AppendRoomEvent{RoomIdentity: d.Lead.RoomIdentity, Event: event, Summary: text, CreatedAt: now.UTC(), Mentions: mentions})
	return err
}

func isCollaborationReviewEvent(e *RoomEvent) bool {
	return e != nil && e.Kind == "attention_required" && strings.HasPrefix(e.ID, "review-") && strings.HasPrefix(e.ResultRef, "assignment:")
}

// Older Lead replies may reference the technical review that triggered authorization.
// Pair a published fallback only for an unambiguous, same-assignment reply.
// Neither notification delivery nor the action's notice identity changes.
func finalAuthorizationCompanion(state RoomSnapshot, d collaboration.Definition, v collaborationOperationView) uint64 {
	var review, reply uint64
	var grouped bool
	for _, msg := range state.Messages {
		if msg.Seq > v.DisplaySeq {
			break
		}
		e := msg.Event
		if msg.Seq < v.NoticeSeq {
			if isCollaborationReviewEvent(e) && e.ResultRef == "assignment:"+v.AssignmentID && slices.Contains(e.Targets, d.Lead.MembershipID) {
				review = msg.Seq
			}
			continue
		}
		if msg.Seq == v.NoticeSeq {
			if review == 0 || e == nil || e.Kind != "collaboration_operation_pending" || e.OperationID != v.NoticeKey || e.ResultRef != "assignment:"+v.AssignmentID {
				return 0
			}
			continue
		}
		if msg.Seq == v.DisplaySeq {
			if e != nil && e.Kind == "collaboration_attention_fallback" && e.SourceSeq == v.NoticeSeq && len(e.RelatedSeqs) == 1 {
				return reply
			}
			return 0
		}
		if e != nil && e.Kind == "collaboration_attention_required" && e.SourceSeq == v.NoticeSeq && len(e.RelatedSeqs) == 1 {
			grouped = true
		}
		if !state.publicMessage(msg) {
			continue
		}
		if !grouped || reply != 0 || !msg.ordinary() || msg.ReplyTo != review || msg.Author != (Author{Kind: "agent", ID: d.Lead.AgentID}) || msg.AuthorMembershipID != d.Lead.MembershipID || !newHumanMentionMatcher(v.HumanID).matches(msg.Text) {
			return 0
		}
		reply = msg.Seq
	}
	return 0
}

// Run inside the serialized Room write after client message replay checks.
// A reply to either the group or its source consumes the same reminder.
func checkCollaborationReminder(state RoomSnapshot, msg PostMessage, now time.Time) error {
	if state.Version != collaborationRoomVersion || msg.Caller.Kind != "agent" || msg.FollowupNotice || msg.DurablePublication || msg.ReplyTo == 0 && !strings.Contains(msg.Text, "@") {
		return nil
	}
	for i, m := range slices.Backward(state.Messages) {
		if msg.ReplyTo == 0 && m.Author.Kind == "human" {
			// A new human request may legitimately ask for a version summary.
			return nil
		}
		e := m.Event
		if e == nil || e.Kind != "collaboration_attention_required" || e.FinalAuthorizationFor == "" || !slices.Contains(e.Targets, msg.Caller.MembershipID) {
			continue
		}
		if msg.ReplyTo == 0 {
			// Only match a standalone mention about this exact candidate during
			// the Lead grace period. Leave unrelated messages and human replies alone.
			if !now.Before(m.CreatedAt.Add(collaborationAttentionGrace)) || len(e.FinalCandidate) < 8 || !strings.Contains(msg.Text, e.FinalCandidate[:8]) || !newHumanMentionMatcher(e.FinalAuthorizationFor).matches(msg.Text) {
				continue
			}
			return fmt.Errorf("%w: omit the standalone candidate summary. End this turn unless processing collaboration_attention_required for --reply-to %d", ErrRequest, e.SourceSeq)
		}
		if msg.ReplyTo != m.Seq && !slices.Contains(e.RelatedSeqs, msg.ReplyTo) {
			continue
		}
		for _, prior := range state.Messages[i+1:] {
			// The user can act on the card while the Lead composes its first reply.
			// Match the published decision to the notice, even before the Lead wake.
			if a := prior.Event; a != nil && a.Kind == "collaboration_final_authorization" &&
				prior.Author == (Author{Kind: "human", ID: e.FinalAuthorizationFor}) &&
				slices.Contains(e.RelatedSeqs, a.SourceSeq) && (msg.ReplyTo == m.Seq || msg.ReplyTo == a.SourceSeq) {
				return &requestDiagnostic{
					cause: ErrRequest, Field: "reply_to", Outcome: "not_applied",
					Message: "Message not sent. The user has already confirmed final authorization.",
					Hint:    "Do not resend this reminder. Follow the current collaboration status.",
				}
			}
			replied := prior.ordinary() && prior.Author == msg.Caller.Author && prior.AuthorMembershipID == msg.Caller.MembershipID && (prior.ReplyTo == m.Seq || slices.Contains(e.RelatedSeqs, prior.ReplyTo))
			fallback := prior.Event != nil && prior.Event.Kind == "collaboration_attention_fallback" && slices.ContainsFunc(e.RelatedSeqs, func(seq uint64) bool {
				return slices.Contains(prior.Event.RelatedSeqs, seq)
			})
			if replied || fallback {
				return fmt.Errorf("%w: reminder already delivered. End the turn without sending another message", ErrRequest)
			}
		}
		break
	}
	return nil
}

type pickerIntegration struct {
	Stage   string   `json:"stage"`
	Owner   string   `json:"owner"`
	Action  string   `json:"action"`
	Reasons []string `json:"reasons,omitempty"`
}

type collaborationPickerSummary struct {
	Integration *pickerIntegration `json:"integration,omitempty"`
	Attention   string             `json:"attention,omitempty"`
	Total       int                `json:"total,omitempty"`
	Completed   int                `json:"completed,omitempty"`
}

// Read saved progress only for a visible collaboration picker row. Keep full
// evidence, runtime probes and external refreshes out of the Room catalog.
func (m *roomManager) collaborationAttentionSummary(req collaborationUIRequest) (collaborationPickerSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return collaborationPickerSummary{}, err
	}
	facts, in, _, err := m.collaborationProgressInputLocked(req.RoomIdentity)
	if err != nil {
		return collaborationPickerSummary{}, err
	}
	control, err := m.loadCollaborationControl(req.RoomIdentity)
	if err != nil {
		return collaborationPickerSummary{}, err
	}
	var result collaborationPickerSummary
	if control.Ended || control.Paused || control.Pending != "" {
		return result, nil
	}
	in.Now = time.Now().UTC()
	progress := collaboration.ProjectProgress(in)
	if progress.PendingAnswers > 0 {
		result.Attention = "answer"
	}
	for _, op := range m.collaborationOperationViews(facts.collaborationView, progress, control) {
		if op.NeedsHuman && op.HumanID == req.Caller.ID {
			result.Attention = op.Kind
			if op.Kind == "final_authorization" {
				break
			}
		}
	}
	if progress.Freshness.Complete && !progress.Freshness.Stale && progress.Unclassified == 0 {
		if step := countPlanTasks(facts.Scope, &progress); step != nil {
			result.Integration = &pickerIntegration{Stage: step.Stage, Owner: step.Next.Owner, Action: step.Next.Action}
			for _, reason := range step.Reasons {
				result.Integration.Reasons = append(result.Integration.Reasons, reason.Code)
			}
		}
		result.Total, result.Completed = progress.Total, progress.Counts["completed"]
	}
	return result, nil
}
