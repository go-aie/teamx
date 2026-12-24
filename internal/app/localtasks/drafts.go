package localtasks

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"time"

	"github.com/go-aie/teamx/internal/identity"
)

type DraftOrigin struct {
	SourceSeq    uint64 `json:"source_seq"`
	AgentID      string `json:"agent_id"`
	MembershipID string `json:"membership_id"`
}

// OperationKey preserves the wire identity used by existing create receipts.
// An empty ID identifies a single draft for the entire request.
func (o DraftOrigin) OperationKey(id string) string {
	caller := identity.Caller{Author: identity.Author{Kind: "agent", ID: o.AgentID}, MembershipID: o.MembershipID}
	key, _ := json.Marshal([]any{caller, o.SourceSeq, id})
	return fmt.Sprintf("agent.%x", sha256.Sum256(key))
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

// ReadDraft rechecks the observed draft while holding the publication lock.
// A concurrent manual result or reservation can invalidate an edit without
// changing the Markdown version.
func (s *Store) ReadDraft(o Owner, observed DraftSummary) (*Package, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, err := s.load(observed.ID)
	if errors.Is(err, os.ErrNotExist) || err == nil && (v.Owner != o || v.Source == nil || v.Source.DraftOrigin != observed.DraftOrigin) {
		return nil, ErrDenied
	}
	if err != nil {
		return nil, err
	}
	if v.Revision != observed.Revision || uint64(len(v.Versions)) != observed.Version || v.Versions[len(v.Versions)-1] != observed.Digest {
		return nil, ErrConflict
	}
	return s.version(v, observed.Version)
}

// DraftSummary is a rebuildable projection. It never retains package data,
// result reasons, execution receipts or the internal operation key.
type DraftSummary struct {
	DraftOrigin
	CreatedAt                      time.Time
	ID, Title, Digest              string
	Count, ChangedFiles            int
	Version, Revision              uint64
	Archived, HasResults, Reserved bool
	Room                           identity.RoomIdentity
}

// MatchesOperation verifies a candidate key without retaining it in the index.
func (d DraftSummary) MatchesOperation(o Owner, operation string) bool {
	return d.ID == taskSetID(o, operation)
}

type DraftActivity struct {
	DraftSummary
	edits map[uint64]draftEdit
}

// EditVersion reads only the settlement for the exact original request.
// The index owns the immutable snapshot map, never the working copy.
func (d DraftActivity) EditVersion(seq, base, revision uint64) uint64 {
	e, ok := d.edits[seq]
	if !ok || e.Base != base || e.Revision != revision || e.Version < base || e.Version > base+1 || e.Version > d.Version {
		return 0
	}
	return e.Version
}

func (s *Store) indexDraft(v snapshot) {
	src := v.Source
	if src == nil || src.SourceSeq == 0 || src.AgentID == "" || src.MembershipID == "" || src.CreatedAt.IsZero() || src.Operation == "" || taskSetID(v.Owner, src.Operation) != v.ID || v.Title == "" || v.Count < 1 {
		return
	}
	d := DraftSummary{DraftOrigin: src.DraftOrigin, CreatedAt: src.CreatedAt, ID: v.ID, Title: v.Title, Count: v.Count, ChangedFiles: v.ChangedFiles, Version: uint64(len(v.Versions)), Revision: v.Revision, Digest: v.Versions[len(v.Versions)-1], Archived: v.Archived, HasResults: len(v.Results) > 0, Reserved: v.Run != nil}
	if v.Run != nil {
		d.Room = v.Run.Room
	}
	if s.drafts[v.Owner] == nil {
		s.drafts[v.Owner] = make(map[string]DraftActivity)
	}
	s.drafts[v.Owner][v.ID] = DraftActivity{d, v.Edits}
}

// draftIndex reads state.json only on cold start. A broken set must not
// prevent the owner from seeing unrelated interactions.
func (s *Store) draftIndex(o Owner) map[string]DraftActivity {
	if s.drafts == nil {
		dirs, err := os.ReadDir(s.root)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil
		}
		s.drafts = make(map[Owner]map[string]DraftActivity)
		for _, dir := range dirs {
			if dir.IsDir() && validHash(dir.Name()) {
				if v, err := s.load(dir.Name()); err == nil {
					s.indexDraft(v)
				}
			}
		}
	}
	return s.drafts[o]
}

func (s *Store) DraftActivity(o Owner) map[string]DraftActivity {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.draftIndex(o))
}

func (s *Store) Drafts(o Owner) []DraftSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.draftIndex(o)
	out := make([]DraftSummary, 0, len(index))
	for _, d := range index {
		out = append(out, d.DraftSummary)
	}
	return out
}
