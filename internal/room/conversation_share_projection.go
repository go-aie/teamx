package room

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"time"
)

// Only the page and its messages are visitor data. The history and preview
// contain private identities and Room sequence numbers, even for an empty page.
type shareMessageHistory struct {
	room      RoomSnapshot
	avatar    assistantAvatar
	restartID string
	title     string
	names     *agentNameRegistry
}

type shareMessagePreview struct {
	room           RoomIdentity
	owner          string
	clearedThrough uint64
	throughSeq     uint64
	restartID      string
	asOf           time.Time
	title          string
	names          map[MemberIdentity]string
	selected       []uint64 // nil includes all eligible messages. An explicit empty list shares tasks only.
	fileBoundary   string
	files          []sharedFile
}

type shareMessage struct {
	Number           int             `json:"number"`
	Kind             string          `json:"kind"`
	Name             string          `json:"name"`
	Avatar           assistantAvatar `json:"avatar,omitzero"`
	Text             string          `json:"text"`
	At               time.Time       `json:"at"`
	ReplyTo          int             `json:"reply_to,omitempty"`
	ReplyUnavailable bool            `json:"reply_unavailable,omitempty"`
	Links            []shareFileLink `json:"links,omitempty"`
	Attachments      []string        `json:"attachments,omitempty"`
}

type shareMessagePage struct {
	Through  int            `json:"through"`
	HasOlder bool           `json:"has_older"`
	HasNewer bool           `json:"has_newer"`
	Messages []shareMessage `json:"messages"`
}

type shareMessageQuery struct {
	Before, After, Around *int
	Through               *int // optional visible upper bound for a batch
	Limit                 int
}

// The caller owns request admission and authorization, including the final
// recheck before sending. Reading a closed Room never opens its runtime.
func (m *roomManager) readShareMessageHistory(id RoomIdentity) (shareMessageHistory, error) {
	source, err := m.shareMessageOrigin(id)
	if err != nil {
		return shareMessageHistory{}, err
	}
	h, _, err := m.shareHistory(source, false)
	return h, err
}

// Even a check that can skip decoding history must verify the catalog,
// discussion restart and any accepted collaboration deletion.
type shareMessageOrigin struct {
	entry     *roomRuntimeSummary
	dir       string
	restartID string
	names     *agentNameRegistry
}

func (m *roomManager) shareMessageOrigin(id RoomIdentity) (shareMessageOrigin, error) {
	if err := m.store.check(true); err != nil {
		return shareMessageOrigin{}, err
	}
	catalog := m.catalog.Load()
	for i := range catalog.rooms {
		entry := &catalog.rooms[i]
		if entry.RoomIdentity != id || entry.Status != "ready" {
			continue
		}
		dir := m.roomDir(entry.RoomID)
		restart, err := readDiscussionRestart(dir, id)
		if err != nil {
			return shareMessageOrigin{}, err
		}
		source := shareMessageOrigin{entry: entry, dir: dir, names: catalog.names}
		if restart != nil {
			if restart.Status == "running" {
				return shareMessageOrigin{}, ErrBusy
			}
			source.restartID = restart.ID
		}
		if entry.selection.Collaboration {
			control, err := m.loadCollaborationControl(id)
			if err != nil {
				return shareMessageOrigin{}, err
			}
			for _, receipt := range control.Receipts {
				if receipt.Deletion != nil {
					return shareMessageOrigin{}, ErrIdentity
				}
			}
		}
		return source, nil
	}
	return shareMessageOrigin{}, ErrIdentity
}

func (s shareMessageOrigin) history() (shareMessageHistory, error) {
	room, err := readPublishedRoom(s.dir, s.entry.RoomIdentity)
	if err != nil {
		return shareMessageHistory{}, err
	}
	if room.IsDirect != s.entry.IsDirect || s.entry.selection.Collaboration != (room.Version == collaborationRoomVersion) {
		return shareMessageHistory{}, ErrIdentity
	}
	// Legacy messages can lack a membership. Where both records have
	// one, the publication must belong to the same generation.
	for _, receipt := range room.FollowupNoticeReceipts {
		if receipt.Seq > room.ClearedThrough {
			msg := room.Messages[receipt.Seq-room.ClearedThrough-1]
			if !msg.ordinary() || msg.AuthorMembershipID != "" && msg.AuthorMembershipID != receipt.MembershipID {
				return shareMessageHistory{}, ErrInvalid
			}
		}
	}
	avatar := s.entry.Avatar
	if room.IsDirect && avatar == (assistantAvatar{}) {
		avatar = assistantAvatar{Icon: "circle", Color: shareAvatarColor(room.RoomID)}
		if s.entry.CreateID == defaultAssistantCreateID {
			avatar.Color = "assistant"
		}
	}
	return shareMessageHistory{room: room, avatar: avatar, title: s.entry.Name, names: s.names, restartID: s.restartID}, nil
}

// Match identityTone in avatars.mjs for group members and older direct
// conversations. Only the palette color may leave the server, never the ID.
func shareAvatarColor(id string) string {
	var hash uint32
	for _, c := range id {
		hash = hash*31 + uint32(c)
	}
	tones := [...]string{"sage", "blue", "violet", "amber", "cyan"}
	return tones[hash%uint32(len(tones))]
}

func (h shareMessageHistory) preview(owner string, now time.Time) (shareMessagePreview, error) {
	if !validText(owner) || now.IsZero() {
		return shareMessagePreview{}, ErrInvalid
	}
	p := shareMessagePreview{
		room: h.room.RoomIdentity, owner: owner, clearedThrough: h.room.ClearedThrough,
		throughSeq: h.room.LatestSeq, restartID: h.restartID, asOf: now.UTC(), title: h.title,
	}
	p.names = h.displayNames(p, h.names, nil)
	return p, nil
}

func (h shareMessageHistory) checkBoundary(p shareMessagePreview) error {
	if p.room != h.room.RoomIdentity || !validText(p.owner) {
		return ErrIdentity
	}
	if p.restartID != h.restartID || p.clearedThrough != h.room.ClearedThrough ||
		p.throughSeq < p.clearedThrough || p.throughSeq > h.room.LatestSeq {
		return ErrConflict
	}
	return nil
}

// Only confirmation compares current labels. Later reads keep the confirmed
// ones, and appends after the preview never add authors to a fixed share.
func (h shareMessageHistory) confirm(p shareMessagePreview) error {
	if err := h.checkBoundary(p); err != nil {
		return err
	}
	if h.title != p.title || !maps.Equal(h.displayNames(p, h.names, nil), p.names) {
		return ErrConflict
	}
	return nil
}

// Only a server-authorized live read may advance the cutoff. Keep the
// original labels and assign aliases to new authors in visible order.
func (h shareMessageHistory) latestBatch(p shareMessagePreview) (shareMessagePreview, error) {
	if err := h.checkBoundary(p); err != nil {
		return shareMessagePreview{}, err
	}
	if h.room.IsDirect {
		return shareMessagePreview{}, ErrRequest
	}
	p.throughSeq = h.room.LatestSeq
	p.names = h.displayNames(p, nil, p.names)
	return p, nil
}

func (s RoomSnapshot) shareableMessage(m RoomMessage, owner string) bool {
	if !s.publicMessage(m) || !m.ordinary() || m.Source != nil {
		return false
	}
	// validate matched each retained receipt to its actual message. Client
	// IDs alone can coincide across authors and receipts survive clearing.
	if receipt, ok := s.FollowupNoticeReceipts[m.ClientMessageID]; ok && receipt.Seq == m.Seq {
		return false
	}
	return m.Author.Kind == "agent" || m.Author.Kind == "human" && m.Author.ID == owner
}

func (h shareMessageHistory) displayNames(p shareMessagePreview, registry *agentNameRegistry, frozen map[MemberIdentity]string) map[MemberIdentity]string {
	names := make(map[MemberIdentity]string)
	maps.Copy(names, frozen)
	add := func(agent, membership string) {
		id := MemberIdentity{RoomIdentity: p.room, AgentID: agent, MembershipID: membership}
		if _, ok := names[id]; ok {
			return
		}
		name := registry.name(id)
		// The registry normally falls back to a runtime ID. Use the order
		// of first visible appearance instead, including historical members.
		if membership == "" || name == agent || !validAgentName(name) {
			name = "成员 " + strconv.Itoa(len(names)+1)
		}
		names[id] = name
	}
	for _, m := range h.room.Messages[:p.throughSeq-p.clearedThrough] {
		if !h.room.shareableMessage(m, p.owner) {
			continue
		}
		if m.Author.Kind == "agent" {
			add(m.Author.ID, m.AuthorMembershipID)
		}
		for _, at := range m.Mentions {
			if at.Kind == "agent" {
				add(at.ID, at.MembershipID)
			}
		}
	}
	return names
}

func (p shareMessagePreview) message(m RoomMessage, number int, visible []uint64) (shareMessage, error) {
	var err error
	agentName := func(agent, membership string) string {
		name := p.names[MemberIdentity{RoomIdentity: p.room, AgentID: agent, MembershipID: membership}]
		if name == "" {
			err = ErrInvalid
		}
		return name
	}
	out := shareMessage{Number: number, Kind: m.Author.Kind, Name: "分享者", At: m.CreatedAt}
	if m.Author.Kind == "agent" {
		out.Name = agentName(m.Author.ID, m.AuthorMembershipID)
	}
	out.Text = renderMentionLabels(m, func(at MessageMention) string {
		if at.Kind == "agent" {
			return agentName(at.ID, at.MembershipID)
		}
		if at.ID == p.owner {
			return "分享者"
		}
		return "用户"
	})
	if m.ReplyTo != 0 {
		if i, ok := slices.BinarySearch(visible, m.ReplyTo); ok {
			out.ReplyTo = i + 1
		} else {
			out.ReplyUnavailable = true
		}
	}
	for _, a := range m.Attachments {
		out.Attachments = append(out.Attachments, a.Kind)
	}
	return out, err
}

func (p shareMessagePreview) includes(seq uint64) bool {
	if p.selected == nil {
		return true
	}
	_, ok := slices.BinarySearch(p.selected, seq)
	return ok
}

// Use Room sequences only in owner requests. Resolve replies and file links
// against the dense numbers of the selected messages on every visitor page.
func (h shareMessageHistory) selectMessages(p *shareMessagePreview, mode string, seqs []uint64) error {
	if seqs == nil {
		return nil
	}
	if mode != "snapshot" {
		return ErrRequest
	}
	last := p.clearedThrough
	for _, seq := range seqs {
		if seq <= last || seq > p.throughSeq || !h.room.shareableMessage(h.room.Messages[seq-p.clearedThrough-1], p.owner) {
			return ErrRequest
		}
		last = seq
	}
	p.selected = seqs
	return nil
}

func (h shareMessageHistory) visibleMessages(p shareMessagePreview) []uint64 {
	visible := make([]uint64, 0, p.throughSeq-p.clearedThrough)
	for _, m := range h.room.Messages[:p.throughSeq-p.clearedThrough] {
		if p.includes(m.Seq) && h.room.shareableMessage(m, p.owner) {
			visible = append(visible, m.Seq)
		}
	}
	return visible
}

func (h shareMessageHistory) page(p shareMessagePreview, q shareMessageQuery) (shareMessagePage, error) {
	if err := h.checkBoundary(p); err != nil {
		return shareMessagePage{}, err
	}
	visible := h.visibleMessages(p)
	if q.Through != nil {
		if *q.Through < 0 || *q.Through > len(visible) {
			return shareMessagePage{}, ErrRequest
		}
		visible = visible[:*q.Through]
	}
	n := len(visible)
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > maxPageMessages ||
		q.Before != nil && (q.After != nil || q.Around != nil || *q.Before < 1 || *q.Before > n) ||
		q.After != nil && (q.Around != nil || *q.After < 0 || *q.After > n) ||
		q.Around != nil && (*q.Around < 1 || *q.Around > n) {
		return shareMessagePage{}, ErrRequest
	}

	// Grow a contiguous window from the requested edge or reference. Charge
	// encoded bytes (including escaping) and always include the anchor first.
	lo, hi := 0, n
	switch {
	case q.Before != nil:
		hi = *q.Before - 1
	case q.After != nil:
		lo = *q.After
	}
	start := hi
	if q.After != nil {
		start = lo
	} else if q.Around != nil {
		start = *q.Around - 1
	}
	left, right := start, start
	messages := make([]shareMessage, 2*q.Limit)
	budget := maxPageBytes - 128 // page fields, brackets and trailing newline
	for right-left < q.Limit && (left > lo || right < hi) {
		back := right == hi || left > lo && start-left < right-start
		i := right
		if back {
			i = left - 1
		}
		m := h.room.Messages[visible[i]-p.clearedThrough-1]
		msg, err := p.message(m, i+1, visible)
		if err != nil {
			return shareMessagePage{}, err
		}
		if msg.Kind == "agent" {
			msg.Avatar = h.avatar
			if !h.room.IsDirect {
				msg.Avatar.Color = shareAvatarColor(m.Author.ID)
			}
		}
		p.projectLinks(m, &msg)
		data, err := json.Marshal(msg)
		if err != nil {
			return shareMessagePage{}, err
		}
		budget -= len(data) + 1
		if budget < 0 {
			if left == right {
				return shareMessagePage{}, ErrCapacity
			}
			break
		}
		messages[q.Limit+i-start] = msg
		if back {
			left--
		} else {
			right++
		}
	}
	return shareMessagePage{Through: n, HasOlder: left > 0, HasNewer: right < n,
		Messages: messages[q.Limit+left-start : q.Limit+right-start]}, nil
}
