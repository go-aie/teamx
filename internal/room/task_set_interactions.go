package room

import (
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

type taskSetInteraction struct {
	MemberIdentity
	OperationID  string             `json:"operation_id"`
	SourceSeq    uint64             `json:"source_seq"`
	SourceAuthor Author             `json:"source_author"`
	CreatedAt    time.Time          `json:"created_at"`
	ID           string             `json:"task_set"`
	FirstVersion uint64             `json:"first_version"`
	Version      uint64             `json:"version"`
	Revision     uint64             `json:"revision"`
	Title        string             `json:"title"`
	ChangedFiles int                `json:"changed_files,omitempty"`
	Count        int                `json:"count"`
	Archived     bool               `json:"archived,omitempty"`
	Reserved     bool               `json:"reserved,omitempty"`
	HasResults   bool               `json:"has_results,omitempty"`
	CanStartCode bool               `json:"can_start_code,omitempty"`
	Edits        []taskPlanFeedback `json:"edits,omitempty"`
	StartupIDs   []string           `json:"startup_operation_ids,omitempty"`
	Room         *RoomIdentity      `json:"collaboration_room,omitempty"`
}

type taskPlanFeedback struct {
	SourceSeq    uint64 `json:"source_seq"`
	Status       string `json:"status"`
	Version      uint64 `json:"version,omitempty"`
	ChangedFiles int    `json:"changed_files,omitempty"`
}

type taskDraftSnapshot struct {
	owner     localtasks.Owner
	drafts    map[string]localtasks.DraftActivity
	held      map[uint64]bool
	uncertain bool
}

// Read held copies and settlements together, outside the manager lock. A
// directory temporarily frozen during save is not an unsaved result.
func (m *roomManager) taskDrafts(r *http.Request, req platformConnectInteractionRequest) taskDraftSnapshot {
	q := taskSetRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}
	m.mu.Lock()
	o, err := m.taskSetOwnerLocked(r.Context(), &q)
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	if err != nil || svc == nil || o.Space == "" || o.Space != requestSpaceID(r) || o.Human != requestOperator(r) {
		return taskDraftSnapshot{}
	}
	m.store.taskSetLife.RLock()
	defer m.store.taskSetLife.RUnlock()
	if m.store.check(false) != nil {
		return taskDraftSnapshot{}
	}
	s := taskDraftSnapshot{owner: o}
	if svc.isDirect {
		c := &svc.planCopies
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.checkRoot() == nil {
			s.held, _ = c.heldRequests()
		}
		s.uncertain = errors.Is(m.store.check(true), ErrCommitUnknown)
	}
	s.drafts = m.taskSets.DraftActivity(o)
	return s
}

// Project onto the human revision request, even when the original card is
// outside the loaded page. Never infer publication from a newer version.
func (s taskDraftSnapshot) feedback(room RoomSnapshot) map[string][]taskPlanFeedback {
	if !room.IsDirect || len(room.Members) != 1 || len(room.TaskPlans) == 0 {
		return nil
	}
	out := map[string][]taskPlanFeedback{}
	member := room.Members[0]
	caller := agentCallerIdentity(MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID})
	for seq, ref := range room.TaskPlans {
		d, ok := s.drafts[ref.ID]
		if !ok || seq <= d.SourceSeq || seq <= room.ClearedThrough || seq-room.ClearedThrough > uint64(len(room.Messages)) ||
			ref.Space != s.owner.Space || ref.Digest == "" || ref.AgentID != d.AgentID || ref.MembershipID != d.MembershipID ||
			member.MembershipID != d.MembershipID || member.AgentID != d.AgentID {
			continue
		}
		msg := room.Messages[seq-room.ClearedThrough-1]
		if msg.Seq != seq || !validHumanEvidence(msg) || msg.Author.ID != s.owner.Human || !room.visibleTo(msg, caller, true) {
			continue
		}
		v := d.EditVersion(seq, ref.Version, ref.Revision)
		f := taskPlanFeedback{SourceSeq: seq, Version: v}
		switch {
		case s.uncertain && s.held[seq]:
			f.Status, f.Version = "unknown", 0
		case v > ref.Version:
			f.Status = "published"
			if v == d.Version {
				f.ChangedFiles = d.ChangedFiles
			}
		case v != 0:
			f.Status = "unchanged"
		case !s.held[seq]:
			continue
		case ref.Version != d.Version || ref.Revision != d.Revision:
			f.Status = "conflict"
		default:
			f.Status = "unsaved"
		}
		out[d.ID] = append(out[d.ID], f)
	}
	return out
}

func (m *roomManager) taskSetInteractionsLocked(room RoomSnapshot, human string, snapshot taskDraftSnapshot, startups []collaborationStartup) []taskSetInteraction {
	drafts := snapshot.drafts
	cards := make([]taskSetInteraction, 0, len(drafts))
	if len(drafts) == 0 {
		return cards
	}
	owner := localtasks.Owner{Space: m.collaborationSpaceID(), RoomIdentity: room.RoomIdentity, Human: human}
	pending := map[localtasks.Version][]string{}
	for _, s := range startups {
		if s.Status == "waiting" || s.Status == "accepted" {
			if v, err := builtinVersion(s.Selection.Root, s.Selection.CodePolicy); err == nil && v.Owner == owner {
				pending[v] = append(pending[v], s.ID)
			}
		}
	}
	codeAvailable := m.taskCodeAvailable()
	edits := snapshot.feedback(room)
	for _, d := range drafts {
		if d.SourceSeq <= room.ClearedThrough || d.SourceSeq-room.ClearedThrough > uint64(len(room.Messages)) {
			continue
		}
		msg := room.Messages[d.SourceSeq-room.ClearedThrough-1]
		member := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: d.AgentID, MembershipID: d.MembershipID}
		if msg.Seq != d.SourceSeq || !validHumanEvidence(msg) || msg.Author.ID != human || !room.visibleTo(msg, agentCallerIdentity(member), true) {
			continue
		}
		card := taskSetInteraction{
			MemberIdentity: member, OperationID: "task-set." + d.ID,
			SourceSeq: d.SourceSeq, SourceAuthor: msg.Author, CreatedAt: d.CreatedAt,
			ID: d.ID, FirstVersion: 1, Version: d.Version, Revision: d.Revision,
			Title: d.Title, Count: d.Count, ChangedFiles: d.ChangedFiles, Archived: d.Archived, Reserved: d.Reserved, HasResults: d.HasResults,
		}
		if d.Reserved {
			if entry, err := m.workspaceRoom(d.Room); err == nil && entry.Selection.Collaboration && entry.Status == "ready" {
				card.Room = &d.Room
			}
		} else if canStartTaskCode(d.Reserved, d.Archived, d.HasResults) {
			card.StartupIDs = pending[localtasks.Version{Owner: owner, ID: d.ID, Version: d.Version, Digest: d.Digest}]
			card.CanStartCode = len(card.StartupIDs) == 0 && d.Version == 1 && codeAvailable
		}
		card.Edits = edits[d.ID]
		sort.Slice(card.Edits, func(i, j int) bool { return card.Edits[i].SourceSeq < card.Edits[j].SourceSeq })
		cards = append(cards, card)
	}
	sort.Slice(cards, func(i, j int) bool {
		if cards[i].CreatedAt.Equal(cards[j].CreatedAt) {
			return cards[i].ID < cards[j].ID
		}
		return cards[i].CreatedAt.Before(cards[j].CreatedAt)
	})
	return cards
}
