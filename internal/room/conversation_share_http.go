package room

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const shareHeader = "X-TeamX-Share"

func (a *serverAccess) shareRoot(record SpaceRecord) conversationShareRoot {
	return conversationShareRoot{InstallationID: a.installationID, SpaceID: record.ID, OwnerUserID: record.OwnerUserID, ResetID: record.ResetID()}
}

// Look up only a published, serving instance. The caller must enter the
// listener before touching any manager state, including the grant store.
func (s *spaceServer) shareRuntime(id string) (*SpaceRuntime, *spaceHTTPListener, conversationShareScope) {
	var empty conversationShareScope
	s.mu.Lock()
	record, ok := s.spaceRecordLocked(id)
	entry := s.entries[id]
	active := ok && record.Status == "active" && !record.resetting() && !s.closing && entry != nil && entry.ctx.Err() == nil
	s.mu.Unlock()
	if !active {
		return nil, nil, empty
	}
	entry.mu.RLock()
	rt, listener, err := entry.runtime, entry.listener, entry.err
	entry.mu.RUnlock()
	if err != nil || rt == nil || listener == nil || rt.State() != "ready" || rt.singleRoom || rt.ctx.Err() != nil || rt.config.access.revoked.Load() ||
		rt.SpaceID != id || rt.OwnerUserID != record.OwnerUserID || rt.roots != record.Roots {
		return nil, nil, empty
	}
	user, ok := s.access.users.user(record.OwnerUserID)
	if !ok || user.Status != "active" {
		return nil, nil, empty
	}
	return rt, listener, conversationShareScope{s.access.shareRoot(record), user.AuthVersion}
}

func shareQuery(raw string) (shareMessageQuery, error) {
	var q shareMessageQuery
	if len(raw) > 256 {
		return q, ErrRequest
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return q, ErrRequest
	}
	for key, items := range values {
		if len(items) != 1 {
			return q, ErrRequest
		}
		n, err := strconv.ParseUint(items[0], 10, 31)
		if err != nil {
			return q, ErrRequest
		}
		v := int(n)
		switch key {
		case "before":
			q.Before = &v
		case "after":
			q.After = &v
		case "around":
			q.Around = &v
		case "through":
			q.Through = &v
		case "limit":
			if v < 1 || v > maxPageMessages {
				return q, ErrRequest
			}
			q.Limit = v
		default:
			return q, ErrRequest
		}
	}
	return q, nil
}

func (s *spaceServer) serveSharedConversation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if _, ok := s.access.checkRequestOrigin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		accessError(w, 405, "method_not_allowed")
		return
	}
	unavailable := func() { accessError(w, 404, "share_unavailable") }
	if !s.access.sharingEnabled() || r.URL.RawPath != "" {
		unavailable()
		return
	}
	if len(r.Header.Values("Authorization")) != 0 {
		accessError(w, 401, "login_required")
		return
	}
	session, err := s.access.authenticateBrowserHTTP(w, r)
	if err != nil {
		writeAuthenticationError(w, err)
		return
	}
	check := r.URL.Path == "/v1/share/check"
	q, err := shareQuery(r.URL.RawQuery)
	if err != nil || check && (q.Before != nil || q.After != nil || q.Around != nil || q.Limit != 0) || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		accessError(w, 400, "invalid_request")
		return
	}
	headers := r.Header.Values(shareHeader)
	if len(headers) != 1 || len(headers[0]) != len("v1..")+32+43 || !strings.HasPrefix(headers[0], "v1.") {
		unavailable()
		return
	}
	id, secret, found := strings.Cut(headers[0][3:], ".")
	if !found || !validSpaceID(id) || !validAccessToken(secret) {
		unavailable()
		return
	}
	rt, listener, scope := s.shareRuntime(id)
	if rt == nil || listener.enter() == nil {
		unavailable()
		return
	}
	defer listener.leave()
	rt.readSharedConversation(w, r, scope, secret, check, q, func() (conversationShareScope, bool) {
		current, authErr := s.access.authenticateBrowserHTTP(w, r)
		if authErr != nil {
			writeAuthenticationError(w, authErr)
			return conversationShareScope{}, false
		}
		if current.Subject != session.Subject {
			accessError(w, 401, "login_required")
			return conversationShareScope{}, false
		}
		fresh, _, owner := s.shareRuntime(id)
		if fresh != rt || !s.access.sharingEnabled() {
			unavailable()
			return conversationShareScope{}, false
		}
		return owner, true
	})
}

// Called only during listener admission. No visitor becomes a Space caller.
func (rt *SpaceRuntime) readSharedConversation(w http.ResponseWriter, r *http.Request, scope conversationShareScope, secret string, check bool, q shareMessageQuery, revalidate func() (conversationShareScope, bool)) {
	unavailable := func() { accessError(w, 404, "share_unavailable") }
	if rt.manager == nil || rt.manager.shares == nil {
		unavailable()
		return
	}
	store := rt.manager.shares
	access, err := store.lookup(scope, secret)
	if err != nil {
		unavailable()
		return
	}
	// Only authorized reads consume this Space's separate history budget.
	select {
	case store.readers <- struct{}{}:
		defer func() { <-store.readers }()
	default:
		w.Header().Set("Retry-After", "1")
		accessError(w, 429, "too_many_readers")
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil || rt.ctx.Err() != nil {
		unavailable()
		return
	}
	var data []byte
	switch {
	case !check:
		data, err = rt.manager.sharedMessages(access, scope.OwnerUserID, q)
	case q.Through != nil:
		if access.Mode != "live" {
			err = ErrRequest
			break
		}
		var change shareMessageChange
		change, err = rt.manager.checkShareMessages(access.ShareID, access.projection(scope.OwnerUserID), *q.Through)
		if err == nil {
			data, err = json.Marshal(change)
		}
	}
	// Revalidate after encoding. In particular, renewal can wait for an
	// identity provider, so sample the publication again *after* that wait.
	if err == nil {
		owner, ok := revalidate()
		if !ok {
			return
		}
		var src conversationShareSource
		src, err = rt.manager.currentShareSource(access.RoomIdentity)
		if err == nil && (rt.ctx.Err() != nil || store.recheck(owner, access, src) != nil) {
			unavailable()
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	switch {
	case errors.Is(err, errShareUnavailable), errors.Is(err, ErrIdentity), errors.Is(err, ErrBusy), errors.Is(err, ErrConflict):
		unavailable()
	case errors.Is(err, ErrRequest):
		accessError(w, 400, "invalid_request")
	case err != nil:
		accessError(w, 503, "share_temporarily_unavailable")
	case data == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
}

// Cache only the verified boundary of an atomically published room.json.
// Restart and collaboration deletion records are checked even on a cache hit.
type sharePublication struct {
	hint   shareMessageHint
	source conversationShareSource
}

func (m *roomManager) shareHistory(origin shareMessageOrigin, checkOnly bool) (shareMessageHistory, conversationShareSource, error) {
	var h shareMessageHistory
	var src conversationShareSource
	id := origin.entry.RoomIdentity
	if m.shares == nil {
		h, err := origin.history()
		return h, h.source(), err
	}
	if m.shares.loadErr != nil {
		return h, src, m.shares.loadErr
	}
	info, err := os.Stat(filepath.Join(origin.dir, "room.json"))
	if err != nil {
		return h, src, err
	}
	hint := shareMessageHint{file: info}
	if checkOnly {
		m.shares.mu.Lock()
		cached := m.shares.publications[id]
		m.shares.mu.Unlock()
		if cached.hint.matches(hint) {
			src = cached.source
			src.RestartID = origin.restartID
			return h, src, nil
		}
	}
	h, err = origin.history()
	if err != nil {
		return h, src, err
	}
	src = h.source()
	m.shares.mu.Lock()
	if _, known := m.shares.publications[id]; !known && len(m.shares.publications) >= maxRooms {
		clear(m.shares.publications)
	}
	m.shares.publications[id] = sharePublication{hint, src}
	m.shares.mu.Unlock()
	return h, src, nil
}

func (m *roomManager) currentShareSource(id RoomIdentity) (conversationShareSource, error) {
	origin, err := m.shareMessageOrigin(id)
	if err != nil {
		return conversationShareSource{}, err
	}
	_, src, err := m.shareHistory(origin, true)
	return src, err
}

func (m *roomManager) sharedMessages(access conversationShareAccess, owner string, q shareMessageQuery) ([]byte, error) {
	p := access.projection(owner)
	var page shareMessagePage
	var err error
	if access.Mode == "live" {
		page, err = m.readLiveShareMessages(access.ShareID, p, q)
	} else {
		h, readErr := m.readShareMessageHistory(access.RoomIdentity)
		if readErr != nil {
			return nil, readErr
		}
		page, err = h.page(p, q)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(sharePageResponse{Title: access.Title, Mode: access.Mode, AsOf: access.AsOf, ExpiresAt: access.ExpiresAt, shareMessagePage: page})
}
