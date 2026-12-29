package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/inputstream"
)

func roomStreamRef(id MemberIdentity) string {
	return inputstream.Ref("stream_", 1, id.RoomIdentity, id.MembershipID, "room")
}
func roomPartitionRef(id RoomIdentity) string { return inputstream.Ref("partition_", id, "room") }

func (s *inputSession) addRoomCatalog(c *inputstream.Catalog) error {
	if !s.unified {
		return nil
	}
	state, err := s.storage.store.LoadRoom()
	if err != nil {
		return err
	}
	id := s.storage.id
	var member *MemberState
	for i := range state.Members {
		if state.Members[i].MembershipID == id.MembershipID {
			member = &state.Members[i]
			break
		}
	}
	if member == nil {
		return ErrIdentity
	}
	records := []inputstream.StoredRecord{}
	human, event, directed := false, false, false
	for _, m := range state.Messages {
		if s.roomHistoryOnly && m.Seq > s.startSeq || m.Seq <= member.ReadThrough || !state.deliverable(m, id) {
			continue
		}
		s.roomAttachments = s.roomAttachments || len(m.Attachments) != 0
		records = append(records, inputstream.StoredRecord{Location: inputstream.Location{Partition: roomPartitionRef(id.RoomIdentity), Seq: m.Seq}, ReceivedAt: m.CreatedAt})
		human = human || m.Author.Kind == "human" && m.ordinary()
		directed = directed || m.Type == "directed"
		event = event || m.Event != nil
	}
	hints := []string{}
	if human {
		hints = append(hints, "有待交付的人类消息")
	}
	if directed {
		hints = append(hints, "有待交付的定向协作消息")
	}
	if event {
		hints = append(hints, "有待交付的交互事件")
	}
	summary := inputstream.StreamSummary{Ref: roomStreamRef(id), Kind: "room", Label: "当前 Room", Hint: strings.Join(hints, "；")}
	return c.AddRoom(inputstream.Snapshot{Partition: roomPartitionRef(id.RoomIdentity), Revision: state.Revision, Through: state.LatestSeq, Reclaimed: state.ClearedThrough}, summary, records)
}

// Active reads share the tested JSON body budget across native, MCP and
// CLI transports. Direct delivery has its own admission check.
const roomTextPageBytes = 40_000

func (s *inputSession) unfinishedRoomSnapshot(state inputstream.CoordinatorState) uint64 {
	for i := len(state.Attempts) - 1; i >= 0; i-- {
		a := state.Attempts[i]
		if a.Kind == "room" && a.Phase == "settled" {
			if a.HasMore {
				return a.Snapshot.Through
			}
			return 0
		}
	}
	return s.resumeRoomThrough
}

func (s *inputSession) reserveRoom(ctx context.Context, q inputstream.ReadRequest, parent *inputstream.ReadAttempt, roomBytes int) (inputstream.ReadAttempt, error) {
	limit := q.Limit
	var snapshot *uint64
	if s.roomThrough != 0 {
		snapshot = &s.roomThrough
	}
	if parent == nil {
		state, err := s.inputState(ctx)
		if err != nil {
			return inputstream.ReadAttempt{}, err
		}
		if _, simple := state.Calls[q.ID]; simple {
			if through := s.unfinishedRoomSnapshot(state); through != 0 {
				snapshot = &through
			}
		}
	} else {
		limit = parent.Remaining
		snapshot = &parent.Snapshot.Through
	}
	page, err := s.peekRoom(ctx, snapshot, limit)
	if err != nil {
		return inputstream.ReadAttempt{}, err
	}
	var segment *inputstream.TextSegment
	if roomBytes > 0 && len(page.Messages) > 0 && len(roomInputNotices(s.service.store.catalog, s.service.info, page.Messages)) == 0 {
		room, err := s.storage.store.LoadRoom()
		if err != nil {
			return inputstream.ReadAttempt{}, err
		}
		segment, err = s.fitRoomText(room, &page, roomBytes)
		if err != nil {
			return inputstream.ReadAttempt{}, err
		}
	}
	return s.reserveRoomPage(ctx, q, page, segment)
}

// Only deliverable entries count towards remaining_entries. Room.Read's
// Remaining is instead the unused part of the caller's count limit.
func remainingRoomEntries(room RoomSnapshot, id MemberIdentity, through, snapshot uint64) (int, error) {
	if through < room.ClearedThrough || through > snapshot || snapshot > room.LatestSeq {
		return 0, ErrReadExpired
	}
	remaining := 0
	for _, m := range room.Messages[through-room.ClearedThrough : snapshot-room.ClearedThrough] {
		if room.deliverable(m, id) {
			remaining++
		}
	}
	return remaining, nil
}

// Try the full page first, including any shorter final-part metadata.
// All remaining candidates grow monotonically with entry or rune count.
func (s *inputSession) fittingPrefix(count, budget int, candidate func(int) inputPageContent) (int, error) {
	a := inputstream.ReadAttempt{Stream: roomStreamRef(s.storage.id)}
	lo, hi := 0, count
	for n := hi; lo < hi; n = lo + (hi-lo+1)/2 {
		body, err := s.renderInputPage(a, candidate(n))
		if err != nil {
			return 0, err
		}
		if len(body) <= budget {
			lo = n
		} else {
			hi = n - 1
		}
	}
	return lo, nil
}

func (s *inputSession) fitRoomText(room RoomSnapshot, page *ReadPage, budget int) (*inputstream.TextSegment, error) {
	id := s.storage.id
	remaining, err := remainingRoomEntries(room, id, page.ScannedThrough, page.SnapshotSeq)
	if err != nil {
		return nil, err
	}
	content := s.service.roomInputContent(room, id, page.Messages, remaining)
	total := len(page.Messages) + remaining
	prior := room.ReadProofs[id.MembershipID]
	var segment *inputstream.TextSegment
	n := 0
	if prior.Segment == nil {
		n, err = s.fittingPrefix(len(page.Messages), budget, func(n int) inputPageContent {
			candidate := content
			candidate.roomEntries = content.roomEntries[:n]
			candidate.remaining = total - n
			return candidate
		})
		if err != nil {
			return nil, err
		}
	}
	if n == 0 {
		segment, err = s.fitRoomSegment(content, total, budget, prior)
		if err != nil {
			return nil, err
		}
		n = 1
	}
	if n < len(page.Messages) {
		page.Remaining += len(page.Messages) - n
		page.Messages = page.Messages[:n]
		page.ScannedThrough = page.Messages[n-1].Seq
	} else if remaining == 0 {
		// A count limit may have left only invisible entries in this snapshot.
		page.ScannedThrough = page.SnapshotSeq
	}
	page.NextAfter = page.ScannedThrough
	page.HasMore = segment.Partial() || page.ScannedThrough < page.SnapshotSeq && page.Remaining > 0
	return segment, nil
}

func (s *inputSession) peekRoom(ctx context.Context, snapshot *uint64, limit int) (ReadPage, error) {
	id := s.storage.id
	return s.service.room.Call[ReadPage](ctx, ReadMessages{RoomIdentity: id.RoomIdentity, Caller: agentCallerIdentity(id), Mode: ReadUnread, Peek: true, SnapshotSeq: snapshot, Limit: limit})
}

// The Room scan precedes the member commit. Recheck the native publication
// under the same Store lock used by SaveRoom's protection check: either clear
// commits first and no page is reserved, or the durable page blocks clear.
func (s *inputSession) reserveRoomPage(ctx context.Context, q inputstream.ReadRequest, page ReadPage, segment *inputstream.TextSegment) (inputstream.ReadAttempt, error) {
	id := s.storage.id
	entries := []inputstream.Location{}
	for _, m := range page.Messages {
		entries = append(entries, inputstream.Location{Partition: roomPartitionRef(id.RoomIdentity), Seq: m.Seq})
	}
	var a inputstream.ReadAttempt
	err := s.coordinate(ctx, func(r inputstream.ExecutionStorage) error {
		var native RoomSnapshot
		if err := readSnapshot(filepath.Join(s.storage.store.dir, "room.json"), &native, maxRoomFileBytes); err != nil {
			return err
		}
		if native.RoomIdentity != id.RoomIdentity || page.RoomIdentity != id.RoomIdentity {
			return ErrIdentity
		}
		if page.FromExclusive < native.ClearedThrough || page.SnapshotSeq > native.LatestSeq {
			return ErrReadExpired
		}
		member := slices.IndexFunc(native.Members, func(m MemberState) bool { return m.AgentID == id.AgentID && m.MembershipID == id.MembershipID })
		if member < 0 {
			return ErrIdentity
		}
		if inputstream.ValidateCheckpoint(native.Members[member].ReadThrough, page.FromExclusive, native.ClearedThrough) != nil {
			return ErrReadExpired
		}
		snapshot := inputstream.Snapshot{Partition: roomPartitionRef(id.RoomIdentity), Revision: page.Revision, Through: page.SnapshotSeq, Reclaimed: page.ClearedThrough}
		owned := inputstream.OwnedPage{Segment: segment, Snapshot: snapshot, From: page.FromExclusive, Through: page.ScannedThrough, Entries: entries, Remaining: page.Remaining, HasMore: segment.Partial() || page.ScannedThrough < page.SnapshotSeq}
		if segment == nil && native.ReadProofs[id.MembershipID].Segment != nil {
			return ErrConflict
		}
		var err error
		a, err = r.ReserveOwned(s.execution, q, roomStreamRef(id), owned)
		return err
	})
	return a, err
}
func (s *inputSession) roomEntries(a inputstream.ReadAttempt) ([]RoomMessage, error) {
	state, err := s.storage.store.LoadRoom()
	if err != nil {
		return nil, err
	}
	return state.inputPageEntries(s.storage.id, a)
}

// Rebuild the exact visible range before freezing a body and again before
// confirming it. A list of individually valid locations could still skip
// a withdrawal between the first and last entries.
func (room RoomSnapshot) inputPageEntries(id MemberIdentity, a inputstream.ReadAttempt) ([]RoomMessage, error) {
	if room.RoomIdentity != id.RoomIdentity || a.Snapshot.Partition != roomPartitionRef(id.RoomIdentity) {
		return nil, ErrIdentity
	}
	// A malformed range conflicts even if its endpoints are also stale.
	if err := inputstream.ValidateReadRange(a.Snapshot.Partition, a.From, a.Through, a.Snapshot.Through, a.Entries); err != nil {
		return nil, errors.Join(ErrConflict, err)
	}
	if a.From < room.ClearedThrough || a.Snapshot.Through > room.LatestSeq {
		return nil, ErrReadExpired
	}
	out := make([]RoomMessage, 0, len(a.Entries))
	for _, m := range room.Messages[a.From-room.ClearedThrough : a.Through-room.ClearedThrough] {
		if room.deliverable(m, id) {
			if len(out) >= len(a.Entries) || a.Entries[len(out)].Seq != m.Seq {
				return nil, ErrConflict
			}
			out = append(out, m)
		}
	}
	if len(out) != len(a.Entries) {
		return nil, ErrConflict
	}
	return out, nil
}

func (s *inputSession) prepareRoomPage(ctx context.Context, a inputstream.ReadAttempt, render inputPageRenderer, roomBytes int) error {
	room, err := s.storage.store.LoadRoom()
	if err != nil {
		return err
	}
	entries, err := room.inputPageEntries(s.storage.id, a)
	if err != nil {
		return err
	}
	remaining, err := remainingRoomEntries(room, s.storage.id, a.Through, a.Snapshot.Through)
	if err != nil {
		return err
	}
	page := s.service.roomInputContent(room, s.storage.id, entries, remaining)
	notices := s.roomPageNotices(entries, a)
	if part := a.Segment; part != nil {
		changed := &inputSourceUnavailable{Reason: "Room message changed before delivery. Read this stream again."}
		if roomBytes <= 0 || len(notices) != 0 || room.ReadProofs[s.storage.id.MembershipID].checkSegment(a) != nil {
			return changed
		}
		text := page.roomEntries[0].Text
		if part.Size != len(text) || part.Digest != s.segmentDigest(text) || !utf8.ValidString(text[part.Start:part.End]) {
			return changed
		}
		if part.Partial() {
			remaining++
		}
		page.roomEntries[0].Text = text[part.Start:part.End]
		page.part = &roomTextPart{Number: part.Number, Final: !part.Partial()}
		page.remaining = remaining
	}
	if roomBytes > 0 && len(notices) == 0 {
		// The projection can change between the scan and preparation. Never
		// shrink an already reserved range or freeze a mismatching result.
		// Mention labels and event summaries use the business projection.
		expected := make([]string, len(page.roomEntries))
		for i, m := range page.roomEntries {
			expected[i] = m.Text
		}
		renderBody := render
		render = func(a inputstream.ReadAttempt, content inputPageContent) (json.RawMessage, error) {
			body, err := renderBody(a, content)
			if err != nil {
				return nil, err
			}
			changed := &inputSourceUnavailable{Reason: "Room page changed before delivery. Read this stream again."}
			var actual struct {
				Entries []struct {
					Seq  uint64
					Text string
					Part *roomTextPart `json:"text_part"`
				} `json:"entries"`
				Remaining *int `json:"remaining_entries"`
			}
			if len(body) > roomBytes || json.Unmarshal(body, &actual) != nil || actual.Remaining == nil || *actual.Remaining != remaining || len(actual.Entries) != len(a.Entries) || (remaining > 0) != a.HasMore {
				return nil, changed
			}
			for i, l := range a.Entries {
				entry := actual.Entries[i]
				if entry.Seq != l.Seq || entry.Text != expected[i] || (entry.Part != nil) != (a.Segment != nil) ||
					entry.Part != nil && (entry.Part.Number != a.Segment.Number || entry.Part.Final == a.Segment.Partial()) {
					return nil, changed
				}
			}
			return body, nil
		}
	}
	sources := map[uint64]string{}
	for _, m := range entries {
		sources[m.Seq] = fmt.Sprintf("Room #%d", m.Seq)
	}
	state, err := s.inputState(ctx)
	if err != nil {
		return err
	}
	return s.prepareInputMaterials(ctx, a, page, notices, len(entries), sources, state, render)
}

func (s *service) roomInputContent(room RoomSnapshot, id MemberIdentity, entries []RoomMessage, remaining int) inputPageContent {
	page := inputPageContent{room: true, roomEntries: []agentRoomMessage{}, remaining: remaining}
	entries = s.labelMessage(ReadPage{Messages: entries}).Messages
	for _, m := range entries {
		page.roomEntries = append(page.roomEntries, projectRoomMessage(room.memberMessage(m, id)))
		if hint := room.planInputHint(m, id, !s.hostTools.restricted); hint != "" {
			if page.planHints == nil {
				page.planHints = make(map[uint64]string)
			}
			page.planHints[m.Seq] = hint
		}
	}
	if len(entries) == 0 {
		page.stop = "stream_empty"
	}
	return page
}

// ConfirmInputRead is internal trusted delivery data, never a tool argument.
// It revalidates the exact scan after restart or receipt expiry, then commits
// the sole Room cursor and same-page proof in the native Actor snapshot.
type ConfirmInputRead struct {
	MemberIdentity
	Attempt inputstream.ReadAttempt
}

func (r *Room) ConfirmInput(ctx actorx.Context, msg ConfirmInputRead, reply actorx.Reply[ReadConfirmation]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	i, err := r.member(msg.AgentID, msg.MembershipID)
	if err != nil {
		return err
	}
	a := msg.Attempt
	proof := a.Proof()
	if a.Kind != "room" || a.Snapshot.Partition != roomPartitionRef(msg.RoomIdentity) || a.Stream != roomStreamRef(msg.MemberIdentity) || a.Phase != "awaiting_confirmation" {
		return ErrIdentity
	}
	if p, ok := r.state.ReadProofs[msg.MembershipID]; ok && p.Confirmation.ReadReceipt == proof {
		reply.Complete(p.Confirmation, nil)
		return nil
	}
	entries, err := r.state.inputPageEntries(msg.MemberIdentity, a)
	if err != nil {
		return err
	}
	if inputstream.ValidateCheckpoint(r.state.Members[i].ReadThrough, a.From, r.state.ClearedThrough) != nil {
		return ErrReadExpired
	}
	if err := r.state.ReadProofs[msg.MembershipID].checkSegment(a); err != nil {
		return err
	}
	if a.Segment != nil && (!a.ReceiptRequired || len(a.ResultDigest) != 64) {
		return ErrConflict
	}
	actual := make([]uint64, len(entries))
	for i, m := range entries {
		actual[i] = m.Seq
	}
	if a.Through == a.From {
		reply.Complete(ReadConfirmation{MemberIdentity: msg.MemberIdentity, ReadReceipt: proof, ReadThrough: a.From, Revision: r.state.Revision}, nil)
		return nil
	}
	next := r.candidate()
	if !a.Segment.Partial() {
		next.Members[i].ReadThrough = a.Through
	}
	count, _ := r.unread(next.Members[i])
	result := ReadConfirmation{MemberIdentity: msg.MemberIdentity, ReadReceipt: proof, ReadThrough: next.Members[i].ReadThrough, UnreadCount: count, Revision: next.Revision + 1}
	p := roomReadProof{Confirmation: result, From: a.From, Snapshot: a.Snapshot.Through, Entries: actual}
	if a.Segment.Partial() {
		p.Segment = a.Segment
	}
	p.Digest = p.digest()
	if next.ReadProofs == nil {
		next.ReadProofs = map[string]roomReadProof{}
	}
	next.ReadProofs[msg.MembershipID] = p
	return commitRoom(r, ctx, next, reply, result, func() { delete(r.pages, msg.MembershipID); r.confirmed[msg.MembershipID] = result })
}

func roomInputNotices(catalog *platforms.Catalog, info ServiceInfo, entries []RoomMessage) []materialNotice {
	out := []materialNotice{}
	for _, m := range entries {
		if len(m.Attachments) > 0 {
			var found notificationImageReferences
			for i, a := range m.Attachments {
				if a.Kind != "image" {
					continue
				}
				found.References++
				found.Images = append(found.Images, notificationImage{Path: a.ID, Identity: a.ID, Supported: true, Positions: []int{i + 1}})
			}
			if found.References > 0 {
				out = append(out, materialNotice{request: attachmentRequest{ServiceInfo: info, Seq: m.Seq, Local: true}, author: m.Author.ID, created: m.CreatedAt, text: m.Text, images: found, attachments: slices.Clone(m.Attachments)})
			}
		}
		if m.Source == nil {
			continue
		}
		found := catalog.FindImages(m.Text, *m.Source)
		if found.References == 0 {
			continue
		}
		out = append(out, materialNotice{request: attachmentRequest{ServiceInfo: info, Seq: m.Seq}, source: *m.Source, author: m.Author.ID, created: m.CreatedAt, text: m.Text, images: found})
	}
	return out
}

func (s *inputSession) roomPageNotices(entries []RoomMessage, a inputstream.ReadAttempt) []materialNotice {
	notices := roomInputNotices(s.service.store.catalog, s.service.info, entries)
	for i := range notices {
		if notices[i].request.Local {
			page := a
			page.Entries = slices.Clone(a.Entries)
			notices[i].request.Page = &roomAttachmentPage{session: s, attempt: page}
		}
	}
	return notices
}
