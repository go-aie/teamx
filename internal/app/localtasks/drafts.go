package localtasks

import (
	"errors"
	"os"
	"time"

	"github.com/go-aie/teamx/internal/identity"
)

type DraftOrigin struct {
	SourceSeq    uint64 `json:"source_seq"`
	AgentID      string `json:"agent_id"`
	MembershipID string `json:"membership_id"`
}

type draftSource struct {
	DraftOrigin
	Operation string    `json:"operation"`
	CreatedAt time.Time `json:"created_at"`
}

type DraftReceipt struct {
	ID      string `json:"task_set"`
	Version uint64 `json:"version"`
	Count   int    `json:"count"`
	Digest  string `json:"digest"`
}

func (s *Store) CreateDraft(o Owner, origin DraftOrigin, operation string, p *Package) (DraftReceipt, error) {
	if origin.SourceSeq == 0 || origin.AgentID == "" || origin.MembershipID == "" {
		return DraftReceipt{}, ErrDenied
	}
	v, err := s.apply(o, "create", Change{Operation: operation}, p, &draftSource{origin, operation, time.Now().UTC()})
	if err != nil {
		return DraftReceipt{}, err
	}
	return DraftReceipt{v.ID, v.Version, v.Count, v.Digest}, nil
}

// DraftSummary is a rebuildable projection. It never retains package data,
// result reasons, execution receipts or the internal operation key.
type DraftSummary struct {
	DraftOrigin
	CreatedAt                      time.Time
	ID, Title, Digest              string
	Count                          int
	Version, Revision              uint64
	Archived, HasResults, Reserved bool
	Room                           identity.RoomIdentity
}

func (s *Store) indexDraft(v snapshot) {
	src := v.Source
	if src == nil || src.SourceSeq == 0 || src.AgentID == "" || src.MembershipID == "" || src.CreatedAt.IsZero() || src.Operation == "" || taskSetID(v.Owner, src.Operation) != v.ID || v.Title == "" || v.Count < 1 {
		return
	}
	d := DraftSummary{DraftOrigin: src.DraftOrigin, CreatedAt: src.CreatedAt, ID: v.ID, Title: v.Title, Count: v.Count, Version: uint64(len(v.Versions)), Revision: v.Revision, Digest: v.Versions[len(v.Versions)-1], Archived: v.Archived, HasResults: len(v.Results) > 0, Reserved: v.Run != nil}
	if v.Run != nil {
		d.Room = v.Run.Room
	}
	if s.drafts[v.Owner] == nil {
		s.drafts[v.Owner] = make(map[string]DraftSummary)
	}
	s.drafts[v.Owner][v.ID] = d
}

// Drafts reads state.json only on cold start. A broken set must not
// prevent the owner from seeing unrelated interactions.
func (s *Store) Drafts(o Owner) []DraftSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drafts == nil {
		dirs, err := os.ReadDir(s.root)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil
		}
		s.drafts = make(map[Owner]map[string]DraftSummary)
		for _, dir := range dirs {
			if dir.IsDir() && validHash(dir.Name()) {
				if v, err := s.load(dir.Name()); err == nil {
					s.indexDraft(v)
				}
			}
		}
	}
	out := make([]DraftSummary, 0, len(s.drafts[o]))
	for _, d := range s.drafts[o] {
		out = append(out, d)
	}
	return out
}
