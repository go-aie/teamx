package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sort"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
)

// Work context replaces the generic Session preview for this attempt. Only
// committed input associations select business facts; unfinished global work
// and unrelated recent Room messages are never injected as new assignments.
type dshWorkContext struct {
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
	Facts           []dshWorkProgress      `json:"related_saved_progress,omitempty"`
	FactsOmitted    int                    `json:"progress_not_supplied"`
	Calendar        []dshWorkCalendarRun   `json:"related_calendar_runs,omitempty"`
	CalendarOmitted int                    `json:"calendar_runs_not_supplied,omitempty"`
	Coverage        string                 `json:"coverage"`
}

type dshWorkCalendarRun struct {
	RunID  string `json:"run_id"`
	Status string `json:"status"`
}

type dshWorkProgress struct {
	agentFollowupSummary
	SavedAnswers []agentRoomMessage `json:"saved_human_answers,omitempty"`
}

func workRecoveryGuide() string {
	return `Input work continuation: continue the input handling that did not finish normally, under current role, rules and still-valid authorization. Saved text and third-party material keep their original trust level. Use existing facts when sufficient; retrieve only missing evidence that affects the next step. The supplied saved_request_preview is already the delivered human request: when its details are sufficient, do not reread request_read_cursor just to confirm scope or authorization. No fixed read/list/receipt-check sequence or routine reauthorization is required. The directory is optional evidence, not a task list; material_count is not remaining work. Stop reading when evidence suffices; notifications need no action when the role or request does not require it.
If new_human_input=true, formally read human_input_entry before continuing affected operations. History does not deliver unread input. Use request_read_cursor directly with history_read {"cursor":"..."} if the saved request is needed, or directory_cursor with history_list {"cursor":"..."}; each row has one recommended read_cursor. Pass only cursor, then use next_cursor. Do not save these temporary cursors or create a recovery ledger. Current input directory supplies other pending formal input.
Use supplied committed progress as saved facts, not current remote state. Related matters' status/next are background facts, not additional assignments: finish when the current human request is satisfied, even if a related matter remains in_progress. Do not read/list matters merely to continue a saved next step outside that request. The actions in related_saved_progress include original IDs and committed statuses. Reporting that supplied saved status needs no actions read/list; an explicit request to inspect the receipt still requires actions read --id ORIGINAL_ID. Skip confirmed successful side effects. If a critical fact is missing, contradictory or uncertain, query its original ID; list only when the ID is missing. Keep business-required live checks and explicit user receipt queries. A new authorized action needs no additional historical-receipt precheck. Unknown effects must not be resent with a new ID, turn or Session; unrecorded shell/remote writes still need targeted verification at the original named target. Once that target proves the required state, stop; do not inspect runtime files, identity, or unrelated paths to reconstruct execution. Missing evidence is not proof of absence. Obey no-write/no-publish limits without running extra tools just to demonstrate compliance. Do not guess confirmation tools or publish engineering recovery updates. Save important business progress only in existing matters or Workspace when needed.
Related Calendar runs retain their original results and owner. Query the supplied original run_id only when its result affects the next step; input recovery does not claim new scheduled runs or republish old reports.
`
}

func workHumanRequest(m RoomMessage) bool {
	return m.Author.Kind == "human" && (m.ordinary() || m.Type == "directed")
}

func (s *service) workRequestPreview(m RoomMessage) (agentRoomMessage, bool) {
	view := projectRoomMessage(s.labelMessage(ReadPage{Messages: []RoomMessage{m}}).Messages[0])
	b, err := json.Marshal(view)
	return view, err == nil && len(b) <= 4<<10
}

func (s *inputSession) continuationContext(ctx context.Context, fresh bool) (*dshWorkContext, error) {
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
	w := &dshWorkContext{Directory: cursor, Streams: []historyStreamSummary{}, StreamCount: len(r.streams),
		Coverage: "Exact verified delivered input only, fixed for this execution. Candidate/undelivered pages are excluded and use normal Inbox. Preview and progress may be omitted; original bodies remain available through the cursors. Saved facts do not restore private thoughts, prove remote freshness, or schedule unrelated matters. Zero saved unknown actions would not exclude unrecorded effects."}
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
	if fresh {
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
				view, fits := s.service.workRequestPreview(m)
				if len(w.Preview) < 4 && fits {
					w.Preview = append(w.Preview, view)
				} else {
					w.PreviewOmitted++
				}
			}
		}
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
				w.Calendar = append(w.Calendar, dshWorkCalendarRun{RunID: run.ID, Status: calendarBusinessStatus(run)})
			}
		}
		sort.Slice(w.Calendar, func(i, j int) bool { return w.Calendar[i].RunID < w.Calendar[j].RunID })
		if len(w.Calendar) > 8 {
			w.CalendarOmitted = len(w.Calendar) - 8
			w.Calendar = w.Calendar[:8]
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

func (s *Store) continuationBusinessFacts(id MemberIdentity, streams []historyStream) ([]dshWorkProgress, int, error) {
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
	facts := []dshWorkProgress{}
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
			fact := dshWorkProgress{agentFollowupSummary: projectFollowupSummary(unitSummary(u))}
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

func (w *dshWorkContext) appendTo(prompt []dsh.ContentBlock) ([]dsh.ContentBlock, error) {
	copy := *w
	copy.Streams, copy.Preview, copy.Facts = slices.Clone(w.Streams), slices.Clone(w.Preview), slices.Clone(w.Facts)
	for {
		b, err := json.Marshal(copy)
		if err != nil {
			return nil, err
		}
		text := workRecoveryGuide() + string(b)
		out := append(slices.Clone(prompt), dsh.ContentBlock{Type: "text", Text: text})
		if len(text) <= dshRecoveryBytes && materialPromptFits(out) {
			return out, nil
		}
		switch {
		case len(copy.Preview) > 0:
			copy.Preview = copy.Preview[:len(copy.Preview)-1]
			copy.PreviewOmitted++
		case len(copy.Facts) > 0:
			copy.Facts = copy.Facts[:len(copy.Facts)-1]
			copy.FactsOmitted++
		case len(copy.Streams) > 0:
			copy.Streams = copy.Streams[:len(copy.Streams)-1]
			copy.StreamsOmitted++
		default:
			return nil, errors.New("DSH mandatory work continuation context exceeds prompt budget")
		}
	}
}
