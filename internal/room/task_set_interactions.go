package room

import (
	"net/http"
	"sort"
	"time"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

type taskSetInteraction struct {
	MemberIdentity
	OperationID  string        `json:"operation_id"`
	SourceSeq    uint64        `json:"source_seq"`
	SourceAuthor Author        `json:"source_author"`
	CreatedAt    time.Time     `json:"created_at"`
	ID           string        `json:"task_set"`
	FirstVersion uint64        `json:"first_version"`
	Version      uint64        `json:"version"`
	Revision     uint64        `json:"revision"`
	Title        string        `json:"title"`
	Count        int           `json:"count"`
	Archived     bool          `json:"archived,omitempty"`
	Reserved     bool          `json:"reserved,omitempty"`
	HasResults   bool          `json:"has_results,omitempty"`
	CanStartCode bool          `json:"can_start_code,omitempty"`
	StartupIDs   []string      `json:"startup_operation_ids,omitempty"`
	Room         *RoomIdentity `json:"collaboration_room,omitempty"`
}

// The cold index scan must not hold the manager lock. Recheck the source
// after reacquiring it, before loading the current Room history.
func (m *roomManager) taskDrafts(r *http.Request, req platformConnectInteractionRequest) (localtasks.Owner, []localtasks.DraftSummary) {
	q := taskSetRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}
	o, err := m.taskSetOwner(r.Context(), q)
	if err != nil || o.Space == "" || o.Space != requestSpaceID(r) || o.Human != requestOperator(r) {
		return o, nil
	}
	m.store.taskSetLife.RLock()
	defer m.store.taskSetLife.RUnlock()
	if m.store.check(false) != nil {
		return o, nil
	}
	return o, m.taskSets.Drafts(o)
}

func (m *roomManager) taskSetInteractionsLocked(room RoomSnapshot, human string, drafts []localtasks.DraftSummary, startups []collaborationStartup) []taskSetInteraction {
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
	for _, d := range drafts {
		if d.SourceSeq <= room.ClearedThrough || d.SourceSeq-room.ClearedThrough > uint64(len(room.Messages)) {
			continue
		}
		msg := room.Messages[d.SourceSeq-room.ClearedThrough-1]
		member := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: d.AgentID, MembershipID: d.MembershipID}
		if msg.Seq != d.SourceSeq || !validHumanEvidence(msg) || msg.Author.ID != human || !roomVisible(msg, agentCallerIdentity(member), true) {
			continue
		}
		card := taskSetInteraction{
			MemberIdentity: member, OperationID: "task-set." + d.ID,
			SourceSeq: d.SourceSeq, SourceAuthor: msg.Author, CreatedAt: d.CreatedAt,
			ID: d.ID, FirstVersion: 1, Version: d.Version, Revision: d.Revision,
			Title: d.Title, Count: d.Count, Archived: d.Archived, Reserved: d.Reserved, HasResults: d.HasResults,
		}
		if d.Reserved {
			if entry, err := m.workspaceRoom(d.Room); err == nil && entry.Selection.Collaboration && entry.Status == "ready" {
				card.Room = &d.Room
			}
		} else if canStartTaskCode(d.Reserved, d.Archived, d.HasResults) {
			card.StartupIDs = pending[localtasks.Version{Owner: owner, ID: d.ID, Version: d.Version, Digest: d.Digest}]
			card.CanStartCode = len(card.StartupIDs) == 0 && d.Version == 1 && codeAvailable
		}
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
