package room

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/inputstream"
)

// Audience is immutable delivery evidence, never an Agent-visible authority.
// Details remain in the operation service, whose access checks are independent.
type RoomEvent struct {
	ID            string   `json:"event_id"`
	Kind          string   `json:"event_type"`
	SourceSeq     uint64   `json:"source_seq"`
	RelatedSeqs   []uint64 `json:"related_seqs,omitempty"`
	OperationID   string   `json:"operation_id"`
	ResultVersion uint64   `json:"result_version"`
	ResultRef     string   `json:"result_ref"`
	Targets       []string `json:"target_memberships"`
	Actor         Author   `json:"actor"`

	BrowserMembershipID string `json:"browser_membership_id,omitempty"`

	// Optional routing facts for Lead reminders, never an authorization basis.
	FinalAuthorizationFor string `json:"final_authorization_for,omitempty"`
	FinalCandidate        string `json:"final_candidate,omitempty"`
}
type roomEventReceipt struct {
	Seq    uint64 `json:"seq"`
	Digest string `json:"digest"`
}
type AppendRoomEvent struct {
	// Reviewed collaboration inputs describe the snapshot at first publication.
	// Rebuilding them may change the summary (including the execution revision).
	reuseReviewedSummary bool
	RoomIdentity
	Mentions  []MessageMention
	Event     RoomEvent
	Summary   string
	CreatedAt time.Time
}

func roomEventKey(e RoomEvent) string      { return inputstream.Ref("event_", e.ID, e.ResultVersion) }
func roomEventDigest(m RoomMessage) string { b, _ := json.Marshal(m); return inputstream.Digest(b) }
func validateRoomEvent(m RoomMessage) error {
	if m.Event == nil {
		if !m.ordinary() && !(m.Type == "directed" && m.Directed != nil) {
			return ErrInvalid
		}
		return nil
	}
	e := m.Event
	if m.Directed != nil || m.Type != "event" || !validText(e.ID) || !validText(e.Kind) || e.SourceSeq >= m.Seq || !validText(e.OperationID) || e.ResultVersion == 0 || !validText(e.ResultRef) || e.Actor != m.Author || len(e.Targets) > maxMembers || e.Actor.Kind != "human" && e.Actor.Kind != "system" {
		return ErrInvalid
	}
	if len(e.RelatedSeqs) > 64 {
		return ErrInvalid
	}
	seenSeqs := map[uint64]bool{}
	for _, seq := range e.RelatedSeqs {
		if seq == 0 || seq >= m.Seq || seenSeqs[seq] {
			return ErrInvalid
		}
		seenSeqs[seq] = true
	}
	if len(e.RelatedSeqs) > 0 && !seenSeqs[e.SourceSeq] {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, id := range e.Targets {
		if !safeMembershipID(id) || seen[id] {
			return ErrInvalid
		}
		seen[id] = true
	}
	return nil
}
func roomDeliverable(m RoomMessage, id MemberIdentity, participation Participation) bool {
	if m.Directed != nil {
		return slices.Contains(m.Directed.Targets, id.MembershipID)
	}
	if m.Event != nil {
		return slices.Contains(m.Event.Targets, id.MembershipID)
	}
	if participation == ParticipationWorker {
		return false
	}
	return !(m.Author.Kind == "agent" && m.Author.ID == id.AgentID && (m.AuthorMembershipID == "" || m.AuthorMembershipID == id.MembershipID))
}
func (s RoomSnapshot) visibleTo(m RoomMessage, caller Caller, history bool) bool {
	if caller.Kind == "agent" && !memberEligible(s.Members, caller.ID, caller.MembershipID, func(v MemberState) bool { return m.Seq > v.JoinedAfter }) {
		return false
	}
	return roomVisible(m, caller, history)
}

// Project a copy. Other members retain the original reply and its evidence.
func (s RoomSnapshot) memberMessage(m RoomMessage, id MemberIdentity) RoomMessage {
	if m.ReplyTo != 0 && !memberEligible(s.Members, id.AgentID, id.MembershipID, func(v MemberState) bool { return m.ReplyTo > v.JoinedAfter }) {
		m.ReplyTo = 0
	}
	return m
}

func roomVisible(m RoomMessage, caller Caller, history bool) bool {
	if m.Directed != nil {
		return caller.Kind == "human" || caller.Kind == "agent" && (m.Author == caller.Author && m.AuthorMembershipID == caller.MembershipID || slices.Contains(m.Directed.Targets, caller.MembershipID))
	}
	if m.Event == nil {
		return true
	}
	if caller.Kind == "human" {
		return true
	} // Summary only; details are separately authorized.
	if history && len(m.Event.Targets) == 0 {
		return true
	}
	return slices.Contains(m.Event.Targets, caller.MembershipID)
}
func (r *Room) AppendEvent(ctx actorx.Context, msg AppendRoomEvent, reply actorx.Reply[PostReceipt]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	if r.state.InputLog == nil {
		return ErrVersion
	}
	key := roomEventKey(msg.Event)
	event := msg.Event
	if event.Kind == browserClosedEvent {
		// Replays must see the original publication boundary.
		through := r.state.LatestSeq
		if receipt, ok := r.state.EventReceipts[key]; ok {
			through = receipt.Seq - 1
		}
		event.SourceSeq = r.browserRetrySource(event.SourceSeq, through)
	}
	event.Targets = slices.Clone(msg.Event.Targets)
	event.RelatedSeqs = slices.Clone(msg.Event.RelatedSeqs)
	// Match ordinary messages: JSON cannot preserve monotonic clock data or
	// location identity. Keep the installed event equal to its persisted form
	// so subsequent Room commits can verify immutable history.
	m := RoomMessage{Type: "event", Event: &event, Seq: r.state.LatestSeq + 1, ClientMessageID: key, Author: msg.Event.Actor, Text: msg.Summary, Mentions: slices.Clone(msg.Mentions), CreatedAt: msg.CreatedAt.UTC()}
	if !validMentions(msg.Summary, msg.Mentions) || msg.CreatedAt.IsZero() || !validText(msg.Summary) || len(msg.Summary) > maxTextBytes {
		return ErrRequest
	}
	if err := validateRoomEvent(m); err != nil {
		return err
	}
	if receipt, ok := r.state.EventReceipts[key]; ok {
		m.Seq = receipt.Seq
		if msg.reuseReviewedSummary && event.Actor == (Author{Kind: "system", ID: "collaboration"}) && (event.Kind == "delivery_ready" || event.Kind == "attention_required") {
			if receipt.Seq <= r.state.ClearedThrough {
				// Only the durable key survives reclamation. Never republish it.
				reply.Complete(PostReceipt{RoomIdentity: r.state.RoomIdentity, Seq: receipt.Seq, ClientMessageID: key}, nil)
				return nil
			}
			m.Text = r.state.Messages[receipt.Seq-r.state.ClearedThrough-1].Text
		}
		if roomEventDigest(m) != receipt.Digest {
			return ErrConflict
		}
		reply.Complete(PostReceipt{RoomIdentity: r.state.RoomIdentity, Seq: receipt.Seq, ClientMessageID: key}, nil)
		return nil
	}
	for _, target := range msg.Event.Targets {
		found := false
		for _, member := range r.state.Members {
			if member.MembershipID == target {
				found = true
				break
			}
		}
		if !found {
			return ErrIdentity
		}
	}
	if len(r.state.Messages) >= maxMessages || len(r.state.EventReceipts) >= maxRoomReceipts {
		return ErrCapacity
	}
	next := r.candidate()
	next.EventReceipts = maps.Clone(next.EventReceipts)
	if next.EventReceipts == nil {
		next.EventReceipts = map[string]roomEventReceipt{}
	}
	next.LatestSeq = m.Seq
	next.Messages = append(next.Messages, m)
	next.EventReceipts[key] = roomEventReceipt{m.Seq, roomEventDigest(m)}
	return commitRoom(r, ctx, next, reply, PostReceipt{RoomIdentity: next.RoomIdentity, Seq: m.Seq, ClientMessageID: key}, nil)
}
