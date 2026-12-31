package room

import (
	"context"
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
	TaskDigest     string    `json:"task_digest,omitempty"`
	TaskObservedAt time.Time `json:"task_observed_at,omitzero"`
}

func (p conversationSharePreview) boundary(id RoomIdentity, mode, taskDigest string, observed time.Time) (shareBoundary, error) {
	digest, err := shareDigest(struct {
		RoomIdentity
		Mode       string
		TaskDigest string    `json:",omitempty"`
		Observed   time.Time `json:",omitzero"`
		conversationSharePreview
	}{id, mode, taskDigest, observed, p})
	return shareBoundary{p.ClearedThrough, p.ThroughSeq, p.RestartID, p.AsOf, digest, taskDigest, observed}, err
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
	p := shareMessagePreview{selected: g.MessageSeqs, files: g.Files, room: g.RoomIdentity, owner: owner, clearedThrough: g.ClearedThrough, throughSeq: g.ThroughSeq, restartID: g.RestartID, asOf: g.AsOf, title: g.Title, names: make(map[MemberIdentity]string, len(g.MemberNames))}
	for _, m := range g.MemberNames {
		p.names[MemberIdentity{RoomIdentity: g.RoomIdentity, AgentID: m.AgentID, MembershipID: m.MembershipID}] = m.Name
	}
	return p
}

func (h shareMessageHistory) source() conversationShareSource {
	return conversationShareSource{RoomIdentity: h.room.RoomIdentity, ClearedThrough: h.room.ClearedThrough, LatestSeq: h.room.LatestSeq, RestartID: h.restartID}
}

type sharePageResponse struct {
	EligibleSeqs []uint64             `json:"eligible_seqs,omitempty"`
	Title        string               `json:"title"`
	Mode         string               `json:"mode"`
	AsOf         time.Time            `json:"as_of"`
	IncludeTasks bool                 `json:"include_tasks"`
	ExpiresAt    time.Time            `json:"expires_at,omitzero"`
	Boundary     *shareBoundary       `json:"boundary,omitempty"`
	Tasks        *sharedTaskPanel     `json:"tasks,omitempty"`
	HasFiles     bool                 `json:"has_files,omitempty"`
	FileLimit    bool                 `json:"file_scan_limit,omitempty"`
	Candidates   []shareFileCandidate `json:"candidates,omitempty"`
	FilesDigest  string               `json:"files_digest,omitempty"`
	previewFile  shareFileView
	content      []byte
	shareMessagePage
}

type shareOwnerRequest struct {
	ServiceInfo
	Caller Caller `json:"caller"`
}

type sharePreviewRequest struct {
	MessageSeqs []uint64 `json:"message_seqs,omitzero"`
	shareFileSelection
	ListFiles bool   `json:"list_files,omitempty"`
	Candidate string `json:"candidate_id,omitempty"`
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
	MessageSeqs []uint64 `json:"message_seqs,omitzero"`
	shareFileSelection
	ReviewedFiles bool `json:"reviewed_files,omitempty"`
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
	MessageSeqs []uint64        `json:"message_seqs,omitzero"`
	Files       []shareFileInfo `json:"files,omitempty"`
	ShareID     string          `json:"share_id"`
	conversationShareOptions
	Title      string    `json:"title"`
	AsOf       time.Time `json:"as_of"`
	ExpiresAt  time.Time `json:"expires_at"`
	ThroughSeq uint64    `json:"through_seq"`
}

func (m *roomManager) serveShareManagement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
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
	case "/v1/rooms/share/preview", "/v1/rooms/share/file-preview":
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
	// Hold admission until the response or publication releases its buffers.
	if preview.ListFiles || len(preview.FileIDs) > 0 || len(apply.FileIDs) > 0 {
		select {
		case m.shares.fileReads <- struct{}{}:
			defer func() { <-m.shares.fileReads }()
		default:
			w.Header().Set("Retry-After", "1")
			accessError(w, 429, "too_many_readers")
			return
		}
	}
	var result any
	var err error
	switch input {
	case &preview:
		isFile := r.URL.Path == "/v1/rooms/share/file-preview"
		if isFile != (preview.Candidate != "") || isFile && (preview.FilesDigest == "" || !slices.Contains(preview.FileIDs, preview.Candidate)) {
			err = ErrRequest
			break
		}
		var page sharePageResponse
		page, err = m.previewShare(r.Context(), owner, preview)
		if err == nil && isFile {
			if subject, ok := a.browserSubject(r); !ok || subject != scope.Subject || !a.ownsRequest(r) || !a.sharingEnabled() {
				accessError(w, 403, "identity_mismatch")
				return
			}
			if r.Context().Err() != nil {
				return
			}
			serveShareFile(w, page.previewFile, page.content)
			return
		}
		result = page
	case &apply:
		result, err = m.applyShare(r, owner, apply)
	default:
		var current conversationShareState
		current, err = m.shares.state(owner, id)
		if err == nil {
			m.shares.collectCopies()
			view := current.view()
			if current.Grant != nil {
				src, e := m.currentShareSource(id)
				view.Invalidated = e != nil || !current.Grant.matches(src)
				if r.URL.Path == "/v1/rooms/share/link" && !view.Invalidated && a.sharingEnabled() {
					token := m.shares.ownerToken(owner, current)
					if subject, ok := a.browserSubject(r); !ok || subject != scope.Subject || !a.ownsRequest(r) {
						accessError(w, 403, "identity_mismatch")
						return
					}
					if token != "" {
						view.Fragment = "v1." + owner.SpaceID + "." + token
					}
				}
			}
			result = view
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, errShareCopyFailed):
			accessError(w, 503, "share_copy_failed")
		case errors.Is(err, errShareFilesChanged):
			accessError(w, 409, "share_files_changed")
		case errors.Is(err, errShareFilesLimit), errors.Is(err, errShareScanLimit):
			accessError(w, 413, "share_files_too_large")
		case errors.Is(err, errShareTasksLimit):
			accessError(w, 413, "share_tasks_too_large")
		case errors.Is(err, errShareTasksUnavailable):
			accessError(w, 409, "share_tasks_unavailable")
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
		v.Grant = &shareGrantView{MessageSeqs: g.MessageSeqs, ShareID: g.ShareID, conversationShareOptions: g.conversationShareOptions, Title: g.Title, AsOf: g.AsOf, ExpiresAt: g.ExpiresAt, ThroughSeq: g.ThroughSeq}
		for _, file := range g.Files {
			v.Grant.Files = append(v.Grant.Files, file.shareFileInfo)
		}
	}
	return v
}

func (m *roomManager) previewShare(ctx context.Context, scope conversationShareScope, in sharePreviewRequest) (sharePageResponse, error) {
	var out sharePageResponse
	q := shareMessageQuery{Before: in.Before, After: in.After, Around: in.Around, Through: in.Through}
	if in.Limit != nil {
		if *in.Limit <= 0 {
			return out, ErrRequest
		}
		q.Limit = *in.Limit
	}
	if !validShareMode(in.Mode) || in.Audience != "authenticated_link" ||
		in.Boundary == nil && (q.Before != nil || q.After != nil || q.Around != nil || q.Through != nil) {
		return out, ErrRequest
	}
	h, err := m.readShareMessageHistory(in.RoomIdentity)
	if err != nil {
		return out, err
	}
	p, b, tasks, err := m.confirmShare(h, scope.OwnerUserID, in.Mode, in.IncludeTasks, in.Boundary, false)
	if err != nil {
		return out, err
	}
	out = sharePageResponse{Title: p.title, Mode: in.Mode, AsOf: p.asOf, Boundary: &b, IncludeTasks: in.IncludeTasks}
	if tasks != nil {
		out.Tasks = &tasks.Panel
	}
	p.fileBoundary = b.Digest
	if in.ListFiles || len(in.FileIDs) > 0 || in.FilesDigest != "" {
		if in.Boundary == nil || in.Before != nil || in.After != nil || in.Around != nil || in.Through != nil || in.Limit != nil {
			return out, ErrRequest
		}
		if err := h.selectMessages(&p, in.Mode, in.MessageSeqs); err != nil {
			return out, err
		}
		checked, err := m.checkShareFiles(ctx, h, p, b, in.shareFileSelection, in.ListFiles)
		if err != nil {
			return out, err
		}
		if in.Candidate != "" {
			for i, f := range checked.files {
				if f.Candidate == in.Candidate {
					out.previewFile, out.content = f.shareFileView, checked.data[i]
					return out, nil
				}
			}
			return out, errShareFilesChanged
		}
		out.Candidates, out.FilesDigest = checked.candidates, checked.digest
		return out, nil
	}
	if in.Boundary == nil {
		out.EligibleSeqs = h.visibleMessages(p)
		files, scanErr := h.fileCandidates(ctx, p, b.Digest)
		if scanErr != nil && !errors.Is(scanErr, errShareScanLimit) {
			return out, scanErr
		}
		out.HasFiles, out.FileLimit = len(files) > 0, scanErr != nil
	}
	out.shareMessagePage, err = h.page(p, q)
	return out, err
}

// Message pagination reuses the first page's task confirmation. Only a new
// preview or a write needs to project current task facts.
func (m *roomManager) confirmShare(h shareMessageHistory, owner, mode string, includeTasks bool, b *shareBoundary, applying bool) (shareMessagePreview, shareBoundary, *sharedTaskPreview, error) {
	var p shareMessagePreview
	var bound shareBoundary
	if mode == "live" && h.room.IsDirect || includeTasks && (h.room.IsDirect || h.room.Version != collaborationRoomVersion) {
		return p, bound, nil, ErrRequest
	}
	now := m.shares.now()
	if b == nil {
		var err error
		p, err = h.preview(owner, now)
		if err != nil {
			return p, bound, nil, err
		}
	} else {
		p = shareMessagePreview{room: h.room.RoomIdentity, owner: owner, clearedThrough: b.ClearedThrough, throughSeq: b.ThroughSeq, restartID: b.RestartID, asOf: b.AsOf.UTC(), title: h.title}
		if p.asOf.IsZero() || p.asOf.After(now) || h.checkBoundary(p) != nil || includeTasks != (b.TaskDigest != "") || !validContentDigest(b.TaskDigest) {
			return p, bound, nil, ErrConflict
		}
		p.names = h.displayNames(p, h.names, nil)
		bound.TaskDigest, bound.TaskObservedAt = b.TaskDigest, b.TaskObservedAt.UTC()
	}
	var tasks *sharedTaskPreview
	if includeTasks && (b == nil || applying) {
		facts, err := m.readSharedTaskFacts(p.room, now)
		if err != nil {
			return p, bound, nil, errShareTasksUnavailable
		}
		preview, err := facts.preview(mode)
		if err != nil {
			return p, bound, nil, err
		}
		tasks = &preview
		bound.TaskDigest = preview.TaskDigest
		if mode == "snapshot" {
			// Identical observations can be republished while the dialog is open.
			if b == nil {
				bound.TaskObservedAt = preview.Panel.ObservedAt.UTC()
			}
			tasks.Panel.ObservedAt = bound.TaskObservedAt
		}
	}
	bound, err := p.snapshot().boundary(p.room, mode, bound.TaskDigest, bound.TaskObservedAt)
	if err == nil && b != nil && (bound.Digest != b.Digest || bound.TaskDigest != b.TaskDigest) {
		return p, bound, nil, ErrConflict
	}
	return p, bound, tasks, err
}

func (m *roomManager) applyShare(r *http.Request, scope conversationShareScope, in shareApplyRequest) (shareOwnerView, error) {
	var empty shareOwnerView
	if in.ExpectedRevision == nil || !safeMembershipID(in.RequestID) {
		return empty, ErrRequest
	}
	if err := in.shareFileSelection.validate(); err != nil {
		return empty, err
	}
	if len(in.FileIDs) > 0 && (in.FilesDigest == "" || in.Action == "stop") {
		return empty, ErrRequest
	}
	defer m.shares.collectCopies()
	change := conversationShareChange{MessageSeqs: in.MessageSeqs, shareFileSelection: in.shareFileSelection, RoomIdentity: in.RoomIdentity, RequestID: in.RequestID, ExpectedRevision: *in.ExpectedRevision, Action: in.Action, ShareID: in.ShareID, conversationShareOptions: in.conversationShareOptions}
	var src conversationShareSource
	switch in.Action {
	case "stop":
		if in.MessageSeqs != nil || in.Boundary != nil || in.conversationShareOptions != (conversationShareOptions{}) {
			return empty, ErrRequest
		}
	case "create", "replace":
		if in.Boundary == nil || !validShareMode(in.Mode) || in.Audience != "authenticated_link" {
			return empty, ErrRequest
		}
		current, err := m.shares.state(scope, in.RoomIdentity)
		if err != nil {
			return empty, err
		}
		// Reconstruct a committed retry even after labels or history changed.
		// The store still verifies the complete request digest under its write lock.
		if current.RequestID == in.RequestID && current.Grant != nil {
			g := current.Grant
			var observed time.Time
			if g.Tasks != nil && g.Tasks.Snapshot != nil {
				observed = g.Tasks.Snapshot.ObservedAt.UTC()
			}
			b, err := g.boundary(in.RoomIdentity, g.Mode, g.Tasks.digest(in.RoomIdentity, g.Mode), observed)
			retried := *in.Boundary
			retried.AsOf = retried.AsOf.UTC()
			retried.TaskObservedAt = retried.TaskObservedAt.UTC()
			if err != nil || b != retried {
				return empty, ErrConflict
			}
			change.Preview, change.Tasks = &g.conversationSharePreview, g.Tasks
		} else {
			if current.Grant != nil && len(current.Grant.Files) > 0 && !in.ReviewedFiles {
				return empty, errShareFilesChanged
			}
			if current.Revision != change.ExpectedRevision {
				return empty, ErrConflict
			}
			h, err := m.readShareMessageHistory(in.RoomIdentity)
			if err != nil {
				return empty, err
			}
			p, _, tasks, err := m.confirmShare(h, scope.OwnerUserID, in.Mode, in.IncludeTasks, in.Boundary, true)
			if err != nil {
				return empty, err
			}
			if err := h.selectMessages(&p, in.Mode, in.MessageSeqs); err != nil {
				return empty, err
			}
			page, err := h.page(p, shareMessageQuery{Limit: 1})
			if err != nil {
				return empty, err
			}
			if tasks != nil {
				change.Tasks = tasks.grant()
			} else if page.Through == 0 {
				return empty, ErrRequest
			}
			if len(in.FileIDs) > 0 {
				checked, err := m.checkShareFiles(r.Context(), h, p, *in.Boundary, in.shareFileSelection, false)
				if err != nil {
					return empty, err
				}
				m.shares.copiesMu.Lock()
				defer m.shares.copiesMu.Unlock()
				change.preparedID, err = m.shares.prepareCopies(r.Context(), checked)
				if errors.Is(err, errShareFilesLimit) {
					return empty, err
				}
				if err != nil {
					return empty, errors.Join(errShareCopyFailed, err)
				}
				change.files = checked.files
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
