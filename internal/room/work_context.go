package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sort"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
)

// Work context replaces the generic Session preview for this attempt. Only
// committed input associations select business facts; unfinished global work
// and unrelated recent Room messages are never injected as new assignments.
type workContext struct {
	Directory       string                 `json:"directory_cursor"`
	Request         string                 `json:"request_read_cursor,omitempty"`
	Streams         []historyStreamSummary `json:"streams"`
	StreamCount     int                    `json:"stream_count"`
	StreamsOmitted  int                    `json:"streams_not_supplied"`
	MaterialCount   int                    `json:"material_count"`
	NewHuman        bool                   `json:"new_human_input"`
	Inbox           string                 `json:"human_input_entry,omitempty"`
	Preview         []agentRoomMessage     `json:"saved_request_preview,omitempty"`
	PreviewOmitted  int                    `json:"request_messages_not_supplied"`
	Published       []agentRoomMessage     `json:"published_replies,omitempty"`
	RepliesOmitted  int                    `json:"published_replies_not_supplied,omitempty"`
	RoomStream      string                 `json:"room_stream_ref,omitempty"`
	Facts           []workProgress         `json:"related_saved_progress,omitempty"`
	FactsOmitted    int                    `json:"progress_not_supplied"`
	Calendar        []workCalendarRun      `json:"related_calendar_runs,omitempty"`
	CalendarOmitted int                    `json:"calendar_runs_not_supplied,omitempty"`
	Coverage        string                 `json:"coverage"`
}

type workCalendarRun struct {
	RunID  string `json:"run_id"`
	Status string `json:"status"`
}

type workProgress struct {
	agentFollowupSummary
	SavedAnswers []agentRoomMessage `json:"saved_human_answers,omitempty"`
}

func workHumanRequest(m RoomMessage) bool {
	return m.Author.Kind == "human" && (m.ordinary() || m.Type == "directed")
}

func (s *service) workRequestPreview(m RoomMessage) (agentRoomMessage, bool) {
	view := projectRoomMessage(s.labelMessage(ReadPage{Messages: []RoomMessage{m}}).Messages[0])
	b, err := json.Marshal(view)
	return view, err == nil && len(b) <= 4<<10
}

func (s *inputSession) continuationContext(ctx context.Context, fresh bool) (*workContext, error) {
	if s == nil || !s.unified || s.inputWorkID() == "" {
		return nil, nil
	}
	p := s.storage
	v, err := inputOwnerValue(ctx, p, "work_context", func(context.Context) (workContinuation, error) {
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		return p.loadContinuationLocked()
	})
	if err != nil {
		return nil, err
	}
	if v.Origin.Execution == s.execution {
		return nil, nil
	}
	cursor, err := s.continuationHistoryCursor(ctx, 20)
	if err != nil {
		return nil, err
	}
	p.historyMu.Lock()
	defer p.historyMu.Unlock()
	r := p.history.recovery
	if err := s.checkRecoveryHistory(ctx, r); err != nil {
		return nil, err
	}
	w := &workContext{Directory: cursor, Streams: []historyStreamSummary{}, StreamCount: len(r.streams),
		Coverage: "Work cursors cover only verified delivered input, fixed for this execution. Candidate/undelivered pages are excluded and use normal Inbox. Preview and progress may be omitted; original bodies remain available through the cursors. Saved facts do not restore private thoughts, prove remote freshness, or schedule unrelated matters. Zero saved unknown actions would not exclude unrecorded effects."}
	streams, err := s.refreshRecoveryStreams(ctx, r.streams)
	if err != nil {
		return nil, err
	}
	unpin, err := s.pinHistory(ctx, streams)
	if err != nil {
		return nil, err
	}
	defer unpin()
	for i, stream := range streams {
		w.MaterialCount += len(stream.locations)
		if stream.provider == "room" {
			w.Request = r.cursor(membertools.HistoryRead, i, 0)
		}
		if i < 10 {
			row := stream.summary
			row.ReadCursor, row.MaterialCount = r.cursor(membertools.HistoryRead, i, 0), len(stream.locations)
			if row.ReadCursor == "" {
				return nil, ErrCapacity
			}
			w.Streams = append(w.Streams, row)
		}
	}
	w.StreamsOmitted = w.StreamCount - len(w.Streams)
	// Human presence is a backend fact; do not infer the meaning of the message.
	room, release, err := s.historyRoom(nil)
	if err != nil {
		return nil, err
	}
	defer release()
	var through uint64
	for _, m := range room.Members {
		if m.MembershipID == p.id.MembershipID {
			through = m.ReadThrough
		}
	}
	for _, m := range room.Messages {
		if m.Seq > through && workHumanRequest(m) && room.deliverable(m, p.id) {
			w.NewHuman = true
		}
	}
	if w.NewHuman {
		b, _ := json.Marshal(map[string]string{"stream_ref": roomStreamRef(p.id)})
		w.Inbox = "inbox_read " + string(b)
		if s.service.inboxMode == "cli" {
			w.Inbox = `"$TEAMX_CLI" inbox read --stream ` + roomStreamRef(p.id)
		}
	}
	// Fresh Sessions get a bounded original human-request preview; same-Session
	// attempts retain their context and receive only progress and valid entries.
	if fresh && !s.roomHistoryOnly {
		// Use the same verified positions as request_read_cursor. A later
		// attempt may already have consumed a correction to the initial request.
		delivered := map[uint64]bool{}
		for _, stream := range streams {
			if stream.provider == "room" {
				for _, l := range stream.locations {
					delivered[l.Seq] = true
				}
			}
		}
		for _, m := range room.Messages {
			if delivered[m.Seq] && workHumanRequest(m) {
				view, fits := s.service.workRequestPreview(room.memberMessage(m, p.id))
				if len(w.Preview) < 4 && fits {
					w.Preview = append(w.Preview, view)
				} else {
					w.PreviewOmitted++
				}
			}
		}
	}
	// A Room-only role has neither platform nor Calendar authority. It
	// still uses the same pinned request cursor and current input checks.
	if !s.roomHistoryOnly {
		w.Published, w.RepliesOmitted = s.publishedReplies(room, v.Origin.Room.Through)
		if len(w.Published) > 0 || w.RepliesOmitted > 0 {
			w.RoomStream = roomStreamRef(p.id)
		}
		w.Facts, w.FactsOmitted, err = p.store.continuationBusinessFacts(p.id, streams)
		if err != nil {
			return nil, err
		}
		if h := s.service.calendarCurrent(); h != nil {
			projection := h.projection.Load()
			if projection == nil || projection.err != nil {
				return nil, ErrBusy
			}
			executions := map[inputstream.Execution]bool{v.Origin.Execution: true, v.CurrentExecution: true}
			for _, page := range v.Pages {
				executions[page.Execution] = true
			}
			for _, run := range projection.state.Runs {
				if run.Task.MembershipID == p.id.MembershipID && executions[inputstream.Execution{Generation: run.Binding.Generation, Turn: run.Binding.Turn}] {
					w.Calendar = append(w.Calendar, workCalendarRun{RunID: run.ID, Status: calendarBusinessStatus(run)})
				}
			}
			sort.Slice(w.Calendar, func(i, j int) bool { return w.Calendar[i].RunID < w.Calendar[j].RunID })
			if len(w.Calendar) > 8 {
				w.CalendarOmitted = len(w.Calendar) - 8
				w.Calendar = w.Calendar[:8]
			}
		}
	}
	if err := s.checkRecoveryHistory(ctx, r); err != nil {
		return nil, err
	}
	if err := s.validateHistory(ctx, streams); err != nil {
		return nil, err
	}
	return w, nil
}

// Scheduled reports and followup notices have separate publication owners.
func (room RoomSnapshot) memberReply(m RoomMessage) bool {
	if !m.ordinary() || m.Author.Kind != "agent" || m.AuthorMembershipID == "" {
		return false
	}
	receipt, ok := room.FollowupNoticeReceipts[m.ClientMessageID]
	return !ok || receipt.Seq != m.Seq
}

// A member has one open Work. Recover its retained sends from before this
// attempt, including messages whose acknowledgements never reached the sender.
func (s *inputSession) publishedReplies(room RoomSnapshot, after uint64) ([]agentRoomMessage, int) {
	self := agentCallerIdentity(s.storage.id)
	var replies []agentRoomMessage
	omitted := 0
	for _, m := range slices.Backward(room.Messages) {
		if m.Seq <= after {
			break
		}
		if m.Seq > s.startSeq || m.Author != self.Author || m.AuthorMembershipID != self.MembershipID || !room.memberReply(m) {
			continue
		}
		if len(replies) < 4 {
			if view, fits := s.service.workRequestPreview(m); fits {
				replies = append(replies, view)
				continue
			}
		}
		omitted++
	}
	slices.Reverse(replies)
	return replies, omitted
}

func (s *Store) continuationBusinessFacts(id MemberIdentity, streams []historyStream) ([]workProgress, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	locations, roomSeqs := map[inputstream.Location]bool{}, map[uint64]bool{}
	for _, stream := range streams {
		for _, l := range stream.locations {
			if stream.provider == "room" {
				roomSeqs[l.Seq] = true
			} else {
				locations[l] = true
			}
		}
	}
	objects := map[string]bool{}
	if err := s.visitInputSourcesLocked(id, func(link followupEvent) error {
		if link.Location != nil && locations[*link.Location] && link.ObjectRef != "" {
			objects[link.ObjectRef] = true
		}
		return nil
	}); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, 0, err
	}
	units, err := s.followupUnitsLocked(id, "")
	if err != nil {
		return nil, 0, err
	}
	facts := []workProgress{}
	omitted := 0
	for _, u := range units {
		related := objects[u.ObjectRef]
		for _, a := range u.Actions {
			related = related || roomSeqs[a.Request.Authority.RoomSeq]
		}
		for _, q := range u.Questions {
			related = related || roomSeqs[q.Seq]
		}
		if !related {
			continue
		}
		if len(facts) < dshRecoveryMatters {
			fact := workProgress{agentFollowupSummary: projectFollowupSummary(unitSummary(u))}
			fact.Actions = nil
			for _, a := range u.Actions {
				fact.Actions = append(fact.Actions, referenceActionSummary{a.Request.ID, a.Status, a.Attempts, a.PossibleDuplicate})
			}
			for _, q := range u.Questions {
				for _, answer := range q.Answers {
					fact.SavedAnswers = append(fact.SavedAnswers, projectRoomMessage(answer.Message))
				}
			}
			facts = append(facts, fact)
		} else {
			omitted++
		}
	}
	return facts, omitted, nil
}
