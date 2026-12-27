package room

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
)

// One bounded, immutable set of exact locations for the current execution.
// Only descriptors survive query TTL/eviction, never result bodies or pixels.
// Tokens are issued lazily; six streams do not allocate six cached queries.
type historyRecovery struct {
	nonce    string
	workID   string
	revision uint64
	streams  []historyStream
	limit    int
	issued   map[string]bool
}

func (r *historyRecovery) cursor(tool string, stream, offset int) string {
	var b [9]byte
	if tool == membertools.HistoryRead {
		b[0] = 1
	}
	binary.BigEndian.PutUint32(b[1:5], uint32(stream+1))
	binary.BigEndian.PutUint32(b[5:9], uint32(offset))
	mac := hmac.New(sha256.New, []byte(r.nonce))
	mac.Write(b[:])
	token := "work_history_" + base64.RawURLEncoding.EncodeToString(append(b[:], mac.Sum(nil)[:16]...))
	if r.issued == nil {
		r.issued = map[string]bool{}
	}
	if !r.issued[token] && len(r.issued) >= historyCallLimit {
		return ""
	}
	r.issued[token] = true
	return token
}

func (r *historyRecovery) query(cursor, tool string, now time.Time) (*historyQuery, int) {
	if r == nil || !r.issued[cursor] || !strings.HasPrefix(cursor, "work_history_") {
		return nil, 0
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(cursor, "work_history_"))
	if err != nil || len(b) != 25 {
		return nil, 0
	}
	mac := hmac.New(sha256.New, []byte(r.nonce))
	mac.Write(b[:9])
	if !hmac.Equal(b[9:], mac.Sum(nil)[:16]) {
		return nil, 0
	}
	index, offset := int(binary.BigEndian.Uint32(b[1:5]))-1, int(binary.BigEndian.Uint32(b[5:9]))
	streams := r.streams
	limit := r.limit
	if tool == membertools.HistoryList {
		if b[0] != 0 || index != -1 || offset > len(streams) {
			return nil, 0
		}
		limit = min(10, limit)
	} else if tool == membertools.HistoryRead {
		if b[0] != 1 || index < 0 || index >= len(streams) || offset > len(streams[index].locations) {
			return nil, 0
		}
		streams = streams[index : index+1]
	} else {
		return nil, 0
	}
	return &historyQuery{id: inputstream.Ref("work_query_", r.nonce, tool, index), tool: tool, limit: limit, used: now, streams: streams, cursors: map[string]int{cursor: offset}, pages: map[int]*historyPage{}, recovery: r, recoveryStream: index}, offset
}

// Called after the running checkpoint and inputSession are bound. Issuance
// creates no query or read charge, and never changes the fixed view mid-turn.
func (s *inputSession) continuationHistoryCursor(ctx context.Context, limit int) (string, error) {
	if !s.unified || s.inputWorkID() == "" || limit < 1 || limit > 10000 {
		return "", ErrInvalid
	}
	p := s.storage
	p.historyMu.Lock()
	defer p.historyMu.Unlock()
	release, err := s.acquire(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	v, err := inputOwnerValue(ctx, p, "work_context", func(context.Context) (workContinuation, error) {
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		v, err := p.loadContinuationLocked()
		if err != nil {
			return v, err
		}
		if v.WorkID != s.inputWorkID() || v.CurrentExecution != s.execution || v.Closure != nil {
			return v, ErrIdentity
		}
		return v, nil
	})
	if err != nil {
		return "", err
	}
	if p.history == nil || p.history.execution != s.execution {
		p.history = &historyQueries{execution: s.execution, calls: map[string]historyReplay{}, now: time.Now}
	}
	h := p.history
	if r := h.recovery; r != nil && r.workID == v.WorkID {
		return r.cursor(membertools.HistoryList, -1, 0), nil
	}
	byRef := map[string]int{}
	streams := []historyStream{}
	for _, page := range v.Pages {
		if page.Evidence == nil || page.Segment.Partial() || len(page.Locations) == 0 {
			continue
		}
		index, exists := byRef[page.Stream]
		if !exists {
			visible, err := s.captureRecoveryStream(ctx, page.Stream)
			if err != nil {
				return "", err
			}
			if len(visible) != 1 {
				return "", errHistoryStream
			}
			stream := visible[0]
			stream.locations = nil
			stream.bound = page.Snapshot
			index = len(streams)
			byRef[page.Stream] = index
			streams = append(streams, stream)
		}
		stream := &streams[index]
		if stream.bound.Partition != page.Snapshot.Partition || stream.grant != "" && (page.Shared == nil || stream.grant != page.Shared.Request.Grant) {
			return "", errHistorySnapshot
		}
		if page.Snapshot.Through > stream.bound.Through {
			stream.bound.Through = page.Snapshot.Through
		}
		stream.locations = append(stream.locations, page.Locations...)
	}
	for i := range streams {
		stream := &streams[i]
		sort.Slice(stream.locations, func(i, j int) bool { return stream.locations[i].Seq < stream.locations[j].Seq })
		stream.locations = slices.Compact(stream.locations)
	}
	if streams, err = s.refreshRecoveryStreams(ctx, streams); err != nil {
		return "", err
	}
	nonce, err := newOpaqueID()
	if err != nil {
		return "", err
	}
	h.recovery = &historyRecovery{nonce: nonce, workID: v.WorkID, revision: v.Revision, streams: streams, limit: limit}
	return h.recovery.cursor(membertools.HistoryList, -1, 0), nil
}

func (h *historyQueries) keepQuery(q *historyQuery, now time.Time) {
	h.queries = append(h.queries, q)
	if len(h.queries) > historySnapshotLimit {
		h.queries[0] = nil
		h.queries = h.queries[1:]
	}
	h.prune(now)
}

// A legal prefix reclamation is not an expiry of still-protected exact records.
// Rebind only the publication boundary, retaining the immutable selected set.
// Ordinary History snapshots keep their original expiry contract.
func (s *inputSession) refreshRecoveryStreams(ctx context.Context, streams []historyStream) ([]historyStream, error) {
	out := slices.Clone(streams)
	for i, old := range streams {
		visible, err := s.captureRecoveryStream(ctx, old.summary.Ref)
		if err != nil {
			return nil, err
		}
		if len(visible) != 1 {
			return nil, errHistoryAccess
		}
		current := visible[0]
		if current.provider != old.provider || current.grant != old.grant {
			return nil, errHistoryAccess
		}
		if current.bound.Partition != old.bound.Partition || current.bound.Through < old.bound.Through {
			return nil, errHistorySnapshot
		}
		retained := make(map[inputstream.Location]bool, len(current.locations))
		for _, l := range current.locations {
			retained[l] = true
		}
		for _, l := range old.locations {
			if s.roomHistoryOnly && old.provider != "room" {
				if s.private == nil {
					return nil, errHistoryAccess
				}
				if _, err := s.privateHistoryEntry(l); err != nil {
					return nil, err
				}
			}
			if !retained[l] {
				return nil, errors.Join(errHistorySnapshot, inputstream.ErrCorrupt)
			}
		}
		out[i].bound.Reclaimed = current.bound.Reclaimed
		out[i].bound.Revision = current.bound.Revision
	}
	return out, nil
}

func (s *inputSession) checkRecoveryHistory(ctx context.Context, r *historyRecovery) error {
	if r == nil {
		return nil
	}
	return s.storage.run(ctx, "work_context", func(context.Context) error {
		p := s.storage
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		if err := p.checkLocked(); err != nil {
			return err
		}
		v, err := p.loadContinuationLocked()
		if err != nil {
			return err
		}
		if v.WorkID != r.workID || v.WorkID != s.inputWorkID() || v.CurrentExecution != s.execution || v.Revision < r.revision || v.Closure != nil {
			return ErrIdentity
		}
		control, err := p.store.loadSchedulingLocked(p.id)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if stop := control.UserStop; stop != nil && (stop.WorkID == v.WorkID || stop.Turn == s.execution.Turn && stop.Generation == s.execution.Generation) {
			return ErrClosing
		}
		return nil
	})
}

func (s *inputSession) captureRecoveryStream(ctx context.Context, ref string) ([]historyStream, error) {
	if !s.roomHistoryOnly || s.private == nil || ref == roomStreamRef(s.storage.id) {
		return s.captureHistory(ctx, ref)
	}
	all, err := s.storage.repository.RetainedStreams()
	if err != nil {
		return nil, err
	}
	for _, v := range all {
		if v.Ref == ref {
			return []historyStream{{summary: retainedHistorySummary(v, false), provider: v.Provider, bound: v.Snapshot, locations: v.Locations}}, nil
		}
	}
	return nil, errHistoryAccess
}
