package room

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/inputstream"
)

// RoomDirected contains immutable delivery evidence, never task conditions or
// authorization. The collaboration host resolves and admits targets beforehand.
type RoomDirected struct {
	Targets      []string `json:"target_memberships"`
	Category     string   `json:"category"`
	SourceRef    string   `json:"source_ref,omitempty"`
	ArtifactRefs []string `json:"artifact_refs,omitempty"`
}

// AppendDirectedMessage is a trusted host boundary, deliberately absent from
// ordinary send and model schemas. Caller is bound by the authenticated host;
// an Assignment-aware producer must freeze its target before the first call.
type AppendDirectedMessage struct {
	RoomIdentity
	Caller          Caller
	ClientMessageID string
	Text            string
	ReplyTo         uint64
	Directed        RoomDirected
}

func cloneRoomDirected(d RoomDirected) RoomDirected {
	d.Targets, d.ArtifactRefs = slices.Clone(d.Targets), slices.Clone(d.ArtifactRefs)
	return d
}

func validDirectedRef(ref string) bool {
	return validText(ref) && len(ref) <= 512 && !strings.ContainsFunc(ref, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

func validateRoomDirected(m RoomMessage) error {
	if m.Directed == nil {
		if m.Type == "directed" {
			return ErrInvalid
		}
		return nil
	}
	d := m.Directed
	if m.Type != "directed" || m.Event != nil || m.Source != nil || len(m.Attachments) != 0 || len(m.Mentions) != 0 || m.WorkspaceRootID != "" ||
		(m.Author.Kind != "human" && m.Author.Kind != "agent") || !validText(m.Author.ID) ||
		(m.Author.Kind == "agent" && !safeMembershipID(m.AuthorMembershipID)) || (m.Author.Kind == "human" && m.AuthorMembershipID != "") ||
		len(d.Targets) == 0 || len(d.Targets) > maxMembers || len(d.ArtifactRefs) > 16 {
		return ErrInvalid
	}
	switch d.Category {
	case "message", "human_update", "assignment_ready", "delivery_ready", "attention_required":
	default:
		return ErrInvalid
	}
	if d.Category != "message" && !validDirectedRef(d.SourceRef) || d.SourceRef != "" && !validDirectedRef(d.SourceRef) {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, target := range d.Targets {
		if !safeMembershipID(target) || seen[target] {
			return ErrInvalid
		}
		seen[target] = true
	}
	seen = map[string]bool{}
	for _, ref := range d.ArtifactRefs {
		if !validDirectedRef(ref) || seen[ref] {
			return ErrInvalid
		}
		seen[ref] = true
	}
	return nil
}

func directedMessageKey(m RoomMessage) string {
	return inputstream.Ref("directed_", m.Author, m.AuthorMembershipID, m.ClientMessageID)
}

// The first commit owns Seq and timestamp. Retries compare only immutable
// caller-supplied facts, including the exact historical membership set.
func directedMessageDigest(m RoomMessage) string {
	d := cloneRoomDirected(*m.Directed)
	slices.Sort(d.Targets)
	slices.Sort(d.ArtifactRefs)
	b, _ := json.Marshal(struct {
		Author               Author
		Membership, ID, Text string
		ReplyTo              uint64
		Directed             RoomDirected
	}{m.Author, m.AuthorMembershipID, m.ClientMessageID, m.Text, m.ReplyTo, d})
	return inputstream.Digest(b)
}

func (s RoomSnapshot) validateDirectedReceipts() error {
	if len(s.DirectedReceipts) > maxRoomReceipts {
		return ErrCapacity
	}
	if len(s.DirectedReceipts) != 0 && s.Version != collaborationRoomVersion {
		return ErrVersion
	}
	for key, receipt := range s.DirectedReceipts {
		if key == "" || receipt.Seq == 0 || receipt.Seq > s.LatestSeq || len(receipt.Digest) != 64 {
			return ErrInvalid
		}
		if receipt.Seq > s.ClearedThrough {
			m := s.Messages[receipt.Seq-s.ClearedThrough-1]
			if m.Directed == nil || directedMessageKey(m) != key || directedMessageDigest(m) != receipt.Digest {
				return ErrInvalid
			}
		}
	}
	for _, m := range s.Messages {
		if m.Directed != nil {
			if r, ok := s.DirectedReceipts[directedMessageKey(m)]; !ok || r.Seq != m.Seq || r.Digest != directedMessageDigest(m) {
				return ErrInvalid
			}
		}
	}
	return nil
}

func (r *Room) AppendDirected(ctx actorx.Context, msg AppendDirectedMessage, reply actorx.Reply[PostReceipt]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	if r.state.Version != collaborationRoomVersion || r.state.InputLog == nil {
		return ErrVersion
	}
	d := cloneRoomDirected(msg.Directed)
	m := RoomMessage{Type: "directed", Directed: &d, Author: msg.Caller.Author, AuthorMembershipID: msg.Caller.MembershipID,
		ClientMessageID: msg.ClientMessageID, Text: msg.Text, ReplyTo: msg.ReplyTo}
	if !validText(msg.ClientMessageID) || len(msg.ClientMessageID) > 256 || !validRoomMessageText(msg.Text, 0) {
		return ErrRequest
	}
	if err := validateRoomDirected(m); err != nil {
		return err
	}
	key, digest := directedMessageKey(m), directedMessageDigest(m)
	if receipt, ok := r.state.DirectedReceipts[key]; ok {
		if receipt.Digest != digest {
			return ErrConflict
		}
		reply.Complete(PostReceipt{RoomIdentity: r.state.RoomIdentity, Seq: receipt.Seq, ClientMessageID: msg.ClientMessageID}, nil)
		return nil
	}
	for _, prior := range r.state.Messages {
		if prior.Author == m.Author && prior.ClientMessageID == m.ClientMessageID {
			return ErrConflict
		}
	}
	if _, err := r.caller(msg.Caller); err != nil {
		return err
	}
	for _, target := range d.Targets {
		if !slices.ContainsFunc(r.state.Members, func(m MemberState) bool { return m.MembershipID == target }) {
			return ErrIdentity
		}
	}
	if msg.ReplyTo != 0 {
		if msg.ReplyTo <= r.state.ClearedThrough || msg.ReplyTo > r.state.LatestSeq {
			return ErrRequest
		}
		if !roomVisible(r.state.Messages[msg.ReplyTo-r.state.ClearedThrough-1], msg.Caller, true) {
			return ErrIdentity
		}
	}
	if r.state.LatestSeq == math.MaxUint64 || len(r.state.Messages) >= maxMessages || len(r.state.DirectedReceipts) >= maxRoomReceipts {
		return ErrCapacity
	}
	m.Seq, m.CreatedAt = r.state.LatestSeq+1, r.now().UTC()
	next := r.candidate()
	next.LatestSeq = m.Seq
	next.Messages = append(next.Messages, m)
	next.DirectedReceipts = maps.Clone(next.DirectedReceipts)
	if next.DirectedReceipts == nil {
		next.DirectedReceipts = map[string]roomEventReceipt{}
	}
	next.DirectedReceipts[key] = roomEventReceipt{Seq: m.Seq, Digest: digest}
	return commitRoom(r, ctx, next, reply, PostReceipt{RoomIdentity: next.RoomIdentity, Seq: m.Seq, ClientMessageID: msg.ClientMessageID}, nil)
}
