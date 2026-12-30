package room

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"
)

// The owner carries the cutoff and a confirmation digest across requests.
// Labels are always reconstructed from the source, never supplied by the client.
type shareBoundary struct {
	ClearedThrough uint64    `json:"cleared_through"`
	ThroughSeq     uint64    `json:"through_seq"`
	RestartID      string    `json:"restart_id"`
	AsOf           time.Time `json:"as_of"`
	Digest         string    `json:"digest"`
}

func (p conversationSharePreview) boundary(id RoomIdentity, mode string) (shareBoundary, error) {
	digest, err := shareDigest(struct {
		RoomIdentity
		Mode string
		conversationSharePreview
	}{id, mode, p})
	return shareBoundary{p.ClearedThrough, p.ThroughSeq, p.RestartID, p.AsOf, digest}, err
}

func (p shareMessagePreview) snapshot() conversationSharePreview {
	v := conversationSharePreview{ClearedThrough: p.clearedThrough, ThroughSeq: p.throughSeq, RestartID: p.restartID, AsOf: p.asOf, Title: p.title, SharerName: "分享者"}
	for id, name := range p.names {
		v.MemberNames = append(v.MemberNames, conversationShareMember{id.AgentID, id.MembershipID, name})
	}
	slices.SortFunc(v.MemberNames, compareShareMembers)
	return v
}

func (g conversationShareAccess) projection(owner string) shareMessagePreview {
	p := shareMessagePreview{room: g.RoomIdentity, owner: owner, clearedThrough: g.ClearedThrough, throughSeq: g.ThroughSeq, restartID: g.RestartID, asOf: g.AsOf, title: g.Title, names: make(map[MemberIdentity]string, len(g.MemberNames))}
	for _, m := range g.MemberNames {
		p.names[MemberIdentity{RoomIdentity: g.RoomIdentity, AgentID: m.AgentID, MembershipID: m.MembershipID}] = m.Name
	}
	return p
}

func (h shareMessageHistory) source() conversationShareSource {
	return conversationShareSource{RoomIdentity: h.room.RoomIdentity, ClearedThrough: h.room.ClearedThrough, LatestSeq: h.room.LatestSeq, RestartID: h.restartID}
}

type sharePageResponse struct {
	Title        string         `json:"title"`
	Mode         string         `json:"mode"`
	AsOf         time.Time      `json:"as_of"`
	IncludeTasks bool           `json:"include_tasks"`
	ExpiresAt    time.Time      `json:"expires_at,omitzero"`
	Boundary     *shareBoundary `json:"boundary,omitempty"`
	shareMessagePage
}

type shareOwnerRequest struct {
	ServiceInfo
	Caller Caller `json:"caller"`
}

type sharePreviewRequest struct {
	shareOwnerRequest
	Audience     string         `json:"audience"`
	Mode         string         `json:"mode"`
	IncludeTasks bool           `json:"include_tasks"`
	Boundary     *shareBoundary `json:"boundary"`
	Before       *int           `json:"before"`
	After        *int           `json:"after"`
	Around       *int           `json:"around"`
	Through      *int           `json:"through"`
	Limit        *int           `json:"limit"`
}

type shareApplyRequest struct {
	shareOwnerRequest
	RequestID        string  `json:"request_id"`
	ExpectedRevision *uint64 `json:"expected_revision"`
	Action           string  `json:"action"`
	ShareID          string  `json:"share_id"`
	conversationShareOptions
	Boundary *shareBoundary `json:"boundary"`
}

type shareOwnerView struct {
	conversationShareReceipt
	Grant       *shareGrantView `json:"grant,omitempty"`
	Expired     bool            `json:"expired,omitempty"`
	AuthChanged bool            `json:"auth_changed,omitempty"`
	Invalidated bool            `json:"invalidated,omitempty"`
	Fragment    string          `json:"fragment,omitempty"`
}
type shareGrantView struct {
	ShareID string `json:"share_id"`
	conversationShareOptions
	Title      string    `json:"title"`
	AsOf       time.Time `json:"as_of"`
	ExpiresAt  time.Time `json:"expires_at"`
	ThroughSeq uint64    `json:"through_seq"`
}

func (m *roomManager) serveShareManagement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		accessError(w, 405, "method_not_allowed")
		return
	}
	if m.shares == nil || r.Header.Get("Authorization") != "" {
		accessError(w, 403, "sharing_unavailable")
		return
	}
	var state shareOwnerRequest
	var preview sharePreviewRequest
	var apply shareApplyRequest
	var input any = &state
	req := &state
	switch r.URL.Path {
	case "/v1/rooms/share/preview":
		input, req = &preview, &preview.shareOwnerRequest
	case "/v1/rooms/share/apply":
		input, req = &apply, &apply.shareOwnerRequest
	}
	if r.URL.RawQuery != "" {
		accessError(w, 400, "invalid_request")
		return
	}
	if !readLocalInput(w, r, input) {
		return
	}
	a := m.config.access
	scope, ok := r.Context().Value(spaceContextKey{}).(authorizedSpace)
	if !ok || req.Caller != (Caller{Author: Author{Kind: "human", ID: scope.Subject.UserID}}) || !a.ownsRequest(r) {
		accessError(w, 403, "identity_mismatch")
		return
	}
	if req.ServiceEpoch != m.epoch {
		accessError(w, 409, "refresh_share_state")
		return
	}
	id := req.RoomIdentity
	if !slices.ContainsFunc(m.catalog.Load().rooms, func(room roomRuntimeSummary) bool { return room.RoomIdentity == id }) {
		accessError(w, 404, "share_unavailable")
		return
	}
	owner := conversationShareScope{a.shareRoot(a.identity.Space), scope.Subject.AuthVersion}
	if !a.sharingEnabled() && input != &state && apply.Action != "stop" {
		accessError(w, 403, "sharing_disabled")
		return
	}
	var result any
	var err error
	switch input {
	case &preview:
		result, err = m.previewShare(owner, preview)
	case &apply:
		result, err = m.applyShare(r, owner, apply)
	default:
		var current conversationShareState
		current, err = m.shares.state(owner, id)
		if err == nil {
			view := current.view()
			if current.Grant != nil {
				src, e := m.currentShareSource(id)
				view.Invalidated = e != nil || !current.Grant.matches(src)
			}
			result = view
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, ErrCommitUnknown):
			accessError(w, 503, "commit_unknown")
		case errors.Is(err, ErrIdentity):
			accessError(w, 403, "identity_mismatch")
		case errors.Is(err, ErrRequest):
			accessError(w, 400, "invalid_request")
		case errors.Is(err, ErrConflict), errors.Is(err, ErrBusy):
			accessError(w, 409, "refresh_share_state")
		case errors.Is(err, ErrCapacity):
			accessError(w, 413, "share_too_large")
		default:
			accessError(w, 503, "share_storage_unavailable")
		}
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

func (s conversationShareState) view() shareOwnerView {
	v := shareOwnerView{conversationShareReceipt: s.conversationShareReceipt, Expired: s.Expired, AuthChanged: s.AuthChanged}
	if g := s.Grant; g != nil {
		v.Grant = &shareGrantView{g.ShareID, g.conversationShareOptions, g.Title, g.AsOf, g.ExpiresAt, g.ThroughSeq}
	}
	return v
}

func (m *roomManager) previewShare(scope conversationShareScope, in sharePreviewRequest) (sharePageResponse, error) {
	var out sharePageResponse
	q := shareMessageQuery{Before: in.Before, After: in.After, Around: in.Around, Through: in.Through}
	if in.Limit != nil {
		if *in.Limit <= 0 {
			return out, ErrRequest
		}
		q.Limit = *in.Limit
	}
	if !validShareMode(in.Mode) || in.Audience != "authenticated_link" || in.IncludeTasks ||
		in.Boundary == nil && (q.Before != nil || q.After != nil || q.Around != nil || q.Through != nil) {
		return out, ErrRequest
	}
	h, err := m.readShareMessageHistory(in.RoomIdentity)
	if err != nil {
		return out, err
	}
	p, b, err := h.confirmShare(scope.OwnerUserID, in.Mode, in.Boundary, m.shares.now())
	if err != nil {
		return out, err
	}
	out = sharePageResponse{Title: p.title, Mode: in.Mode, AsOf: p.asOf, Boundary: &b}
	out.shareMessagePage, err = h.page(p, q)
	return out, err
}

func (h shareMessageHistory) confirmShare(owner, mode string, b *shareBoundary, now time.Time) (shareMessagePreview, shareBoundary, error) {
	var p shareMessagePreview
	if mode == "live" && h.room.IsDirect {
		return p, shareBoundary{}, ErrRequest
	}
	var err error
	if b == nil {
		p, err = h.preview(owner, now)
	} else {
		p = shareMessagePreview{room: h.room.RoomIdentity, owner: owner, clearedThrough: b.ClearedThrough, throughSeq: b.ThroughSeq, restartID: b.RestartID, asOf: b.AsOf.UTC(), title: h.title}
		if p.asOf.IsZero() || p.asOf.After(now) || h.checkBoundary(p) != nil {
			return p, shareBoundary{}, ErrConflict
		}
		p.names = h.displayNames(p, h.names, nil)
	}
	if err != nil {
		return p, shareBoundary{}, err
	}
	bound, err := p.snapshot().boundary(p.room, mode)
	if err == nil && b != nil && bound.Digest != b.Digest {
		return p, bound, ErrConflict
	}
	return p, bound, err
}

func (m *roomManager) applyShare(r *http.Request, scope conversationShareScope, in shareApplyRequest) (shareOwnerView, error) {
	var empty shareOwnerView
	if in.ExpectedRevision == nil || !safeMembershipID(in.RequestID) {
		return empty, ErrRequest
	}
	change := conversationShareChange{RoomIdentity: in.RoomIdentity, RequestID: in.RequestID, ExpectedRevision: *in.ExpectedRevision, Action: in.Action, ShareID: in.ShareID, conversationShareOptions: in.conversationShareOptions}
	var src conversationShareSource
	switch in.Action {
	case "stop":
		if in.Boundary != nil || in.conversationShareOptions != (conversationShareOptions{}) {
			return empty, ErrRequest
		}
	case "create", "replace":
		if in.Boundary == nil || !validShareMode(in.Mode) || in.Audience != "authenticated_link" || in.IncludeTasks {
			return empty, ErrRequest
		}
		current, err := m.shares.state(scope, in.RoomIdentity)
		if err != nil {
			return empty, err
		}
		// Reconstruct a committed retry even after labels or history changed.
		// The store still verifies the complete request digest under its write lock.
		if current.RequestID == in.RequestID && current.Grant != nil {
			b, err := current.Grant.boundary(in.RoomIdentity, current.Grant.Mode)
			retried := *in.Boundary
			retried.AsOf = retried.AsOf.UTC()
			if err != nil || b != retried {
				return empty, ErrConflict
			}
			change.Preview = &current.Grant.conversationSharePreview
		} else {
			if current.Revision != change.ExpectedRevision {
				return empty, ErrConflict
			}
			h, err := m.readShareMessageHistory(in.RoomIdentity)
			if err != nil {
				return empty, err
			}
			p, _, err := h.confirmShare(scope.OwnerUserID, in.Mode, in.Boundary, m.shares.now())
			if err != nil {
				return empty, err
			}
			page, err := h.page(p, shareMessageQuery{Limit: 1})
			if err != nil {
				return empty, err
			}
			if page.Through == 0 {
				return empty, ErrRequest
			}
			snapshot := p.snapshot()
			change.Preview = &snapshot
			src, err = m.currentShareSource(in.RoomIdentity)
			if err != nil {
				return empty, err
			}
		}
	default:
		return empty, ErrRequest
	}
	a := m.config.access
	if subject, ok := a.browserSubject(r); !ok || subject != (userSubject{scope.OwnerUserID, scope.AuthVersion}) || !a.ownsRequest(r) || r.Context().Err() != nil {
		return empty, ErrIdentity
	}
	saved, secret, err := m.shares.apply(scope, change, src)
	if err != nil {
		return empty, err
	}
	m.updates.mark(uiUpdate{Topic: "catalog"})
	view := saved.view()
	if secret != "" {
		view.Fragment = "v1." + scope.SpaceID + "." + secret
	}
	return view, nil
}
