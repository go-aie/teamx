package room

import (
	"os"
	"path/filepath"
)

type shareMessageChange struct {
	Changed bool `json:"changed"`
	Through int  `json:"through"`
}

// At most one projection per Room, no messages or reader cursors.
type shareMessageCount struct {
	key     shareMessageCountKey
	hint    shareMessageHint
	visible int
}

type shareMessageCountKey struct {
	shareID, owner, restartID  string
	clearedThrough, throughSeq uint64
}

// The installed pointer changes on every message commit and service
// replacement. For a stopped Room, room.json publishes either history format
// by atomic replacement. An empty hint never matches, even another empty one.
type shareMessageHint struct {
	installed *roomMessageBoundary
	file      os.FileInfo
}

func (h shareMessageHint) matches(other shareMessageHint) bool {
	if h.installed != nil {
		return h.installed == other.installed
	}
	return h.file != nil && other.file != nil && os.SameFile(h.file, other.file) &&
		h.file.Size() == other.file.Size() && h.file.ModTime().Equal(other.file.ModTime())
}

func (m *roomManager) liveShareOrigin(p shareMessagePreview) (shareMessageOrigin, shareMessageHint, error) {
	source, err := m.shareMessageOrigin(p.room)
	if err != nil {
		return shareMessageOrigin{}, shareMessageHint{}, err
	}
	if source.entry.IsDirect {
		return shareMessageOrigin{}, shareMessageHint{}, ErrRequest
	}
	if source.restartID != p.restartID {
		return shareMessageOrigin{}, shareMessageHint{}, ErrConflict
	}

	// Never retain the mutable runtime or hold the manager gate over I/O.
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return shareMessageOrigin{}, shareMessageHint{}, ErrClosing
	}
	svc, rt := m.runtimeServiceLocked(p.room)
	ready := rt != nil && rt.status == "ready" && !rt.busy && !rt.ending
	closed := rt == nil || !rt.busy && !rt.ending && (rt.status == "closed" || rt.status == "failed")
	m.mu.Unlock()
	var hint shareMessageHint
	if svc == nil && closed {
		hint.file, err = os.Stat(filepath.Join(source.dir, "room.json"))
	} else if svc != nil && !svc.closing.Load() {
		if err := svc.store.check(true); err != nil {
			return shareMessageOrigin{}, shareMessageHint{}, err
		}
		if svc.restarting.Load() {
			return shareMessageOrigin{}, shareMessageHint{}, ErrBusy
		}
		if ready && svc.messageBoundary != nil {
			hint.installed = svc.messageBoundary.Load()
		}
	}
	return source, hint, err
}

// The caller supplies a verified live grant and rechecks authorization and
// source boundaries before delivery. A hint can only save a projection.
func (m *roomManager) checkShareMessages(shareID string, p shareMessagePreview, through int) (shareMessageChange, error) {
	if shareID == "" || through < 0 {
		return shareMessageChange{}, ErrRequest
	}
	source, hint, err := m.liveShareOrigin(p)
	if err != nil {
		return shareMessageChange{}, err
	}
	m.mu.Lock()
	count := m.shareMessageCounts[p.room]
	m.mu.Unlock()
	key := p.countKey(shareID)
	if count.key != key || !hint.matches(count.hint) {
		h, _, err := m.shareHistory(source, false)
		if err != nil {
			return shareMessageChange{}, err
		}
		if err := h.checkBoundary(p); err != nil {
			return shareMessageChange{}, err
		}
		count = shareMessageCount{key: key, hint: hint}
		for _, msg := range h.room.Messages {
			if h.room.shareableMessage(msg, p.owner) {
				count.visible++
			}
		}
		m.rememberShareMessageCount(h.room, count)
	}
	if through > count.visible {
		return shareMessageChange{}, ErrRequest
	}
	return shareMessageChange{Changed: through < count.visible, Through: count.visible}, nil
}

func (p shareMessagePreview) countKey(shareID string) shareMessageCountKey {
	return shareMessageCountKey{shareID: shareID, owner: p.owner, restartID: p.restartID,
		clearedThrough: p.clearedThrough, throughSeq: p.throughSeq}
}

func (m *roomManager) rememberShareMessageCount(room RoomSnapshot, count shareMessageCount) {
	// Never attach a new hint to an older read, or cache a publication
	// seen on disk before its actor has installed it.
	b := count.hint.installed
	if count.hint.file == nil && (b == nil || b.latestSeq != room.LatestSeq || b.clearedThrough != room.ClearedThrough) {
		return
	}
	id := room.RoomIdentity
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shareMessageCounts == nil {
		m.shareMessageCounts = make(map[RoomIdentity]shareMessageCount)
	}
	// Bound entries even across repeated deletions and recreations.
	if _, ok := m.shareMessageCounts[id]; !ok && len(m.shareMessageCounts) >= maxRooms {
		clear(m.shareMessageCounts)
	}
	m.shareMessageCounts[id] = count
}

// Catch-up pages carry the same visible Through returned by the check. Even
// on a cache hit, content always comes from a fresh validated publication.
func (m *roomManager) readLiveShareMessages(shareID string, p shareMessagePreview, q shareMessageQuery) (shareMessagePage, error) {
	if q.After != nil && q.Through == nil {
		return shareMessagePage{}, ErrRequest
	}
	source, hint, err := m.liveShareOrigin(p)
	if err != nil {
		return shareMessagePage{}, err
	}
	h, _, err := m.shareHistory(source, false)
	if err != nil {
		return shareMessagePage{}, err
	}
	batch, err := h.latestBatch(p)
	if err != nil {
		return shareMessagePage{}, err
	}
	page, err := h.page(batch, q)
	if err == nil && q.Through == nil {
		m.rememberShareMessageCount(h.room, shareMessageCount{key: p.countKey(shareID), hint: hint, visible: page.Through})
	}
	return page, err
}
