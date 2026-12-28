package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// A selection saves human intent, never credentials or configuration. The Agent
// applies its immutable receipt using the existing connect/member commands.
type platformSelectionInput = platforms.SelectionInput
type platformSelectionDraft = platforms.SelectionDraft
type platformSelection struct {
	ResultActor Author `json:"result_actor,omitzero"`
	Schema      int    `json:"schema"`
	MemberIdentity
	ID               string                   `json:"operation_id"`
	Message          string                   `json:"message,omitempty"`
	Source           RoomMessage              `json:"source"`
	Input            platformSelectionInput   `json:"input"`
	InitialDraft     platformSelectionDraft   `json:"initial_draft"`
	Draft            platformSelectionDraft   `json:"draft"`
	Version          uint64                   `json:"version"`
	SubmittedVersion uint64                   `json:"submitted_version,omitempty"`
	ResultVersion    uint64                   `json:"result_version"`
	Status           string                   `json:"status"`
	Account          platform.AccountIdentity `json:"account"`
	Project          *json.RawMessage         `json:"project,omitempty"`
	Chats            []json.RawMessage        `json:"chats,omitempty"`
	CreatedAt        time.Time                `json:"created_at"`
	ExpiresAt        time.Time                `json:"expires_at"`
	ResultAt         time.Time                `json:"result_at,omitzero"`
}
type platformSelectionRequest struct {
	ServiceInfo
	Caller        Caller                  `json:"caller"`
	OperationID   string                  `json:"operation_id,omitempty"`
	Message       string                  `json:"message,omitempty"`
	SourceSeq     uint64                  `json:"source_seq,omitempty"`
	Version       uint64                  `json:"version,omitempty"`
	ResultVersion uint64                  `json:"result_version,omitempty"`
	Input         *platformSelectionInput `json:"input,omitempty"`
	Draft         *platformSelectionDraft `json:"draft,omitempty"`
	Notify        *string                 `json:"notify,omitempty"`
	Query         string                  `json:"query,omitempty"`
	PageToken     string                  `json:"page_token,omitempty"`
}
type platformSelectionView struct {
	NextStep       string                      `json:"next_step,omitempty"`
	Application    *selectionApplicationView   `json:"application,omitempty"`
	SourceAuthor   Author                      `json:"source_author"`
	WorkspaceOffer *notificationWorkspaceOffer `json:"workspace_offer,omitempty"`
	Workspace      *notificationWorkspaceLink  `json:"workspace,omitempty"`
	platformSelection
	SourceSeq       uint64                        `json:"source_seq"`
	Interaction     platformConnectInteraction    `json:"interaction"`
	TargetAvailable bool                          `json:"target_available"`
	Continuation    platformOperationContinuation `json:"continuation"`
}

func (m *roomManager) selectionPath(id string) string {
	return filepath.Join(m.store.dir, "platform-selections", id+".json")
}
func (m *roomManager) validSelectionDraft(in platformSelectionInput, d platformSelectionDraft) bool {
	h, ok := m.selectionHandler(in)
	return ok && (d.Native == nil || len(*d.Native) <= platforms.MaxSelectionNativeBytes && json.Valid(*d.Native)) && h.ValidDraft(in, d)
}
func (m *roomManager) readPlatformSelectionLocked(id string) (platformSelection, error) {
	var s platformSelection
	if !tool.OpaqueID(id) {
		return s, ErrRequest
	}
	if err := m.store.check(false); err != nil {
		return s, err
	}
	info, err := os.Lstat(m.selectionPath(id))
	if err != nil {
		return s, err
	}
	if !info.Mode().IsRegular() {
		return s, ErrInvalid
	}
	if err = readSnapshot(m.selectionPath(id), &s, 128<<10); err != nil {
		return s, err
	}
	if (s.Schema != 1 && s.Schema != 2) || s.Schema == 1 && (s.Input.Context != nil || s.Draft.Native != nil || s.InitialDraft.Native != nil) || s.Schema == 2 && s.Input.Context == nil || s.ID != id || !validInteractionMessage(s.Message) || !tool.OpaqueID(s.RoomInstance) || !safeMembershipID(s.MembershipID) || !validText(s.RoomID) || !validText(s.AgentID) || !validHumanEvidence(s.Source) || s.Version == 0 || s.CreatedAt.IsZero() || !s.ExpiresAt.After(s.CreatedAt) || !m.validSelectionInput(s.Input) || !m.validSelectionDraft(s.Input, s.Draft) || !m.validSelectionDraft(s.Input, s.InitialDraft) {
		return s, ErrInvalid
	}
	if s.ResultActor != (Author{}) && (s.ResultActor.Kind != "human" || !validText(s.ResultActor.ID)) {
		return s, ErrInvalid
	}
	if s.Status == "waiting" {
		if s.ResultVersion != 0 || !s.ResultAt.IsZero() || s.SubmittedVersion != 0 {
			return s, ErrInvalid
		}
	} else if s.Status != "completed" && s.Status != "cancelled" && s.Status != "expired" || s.ResultVersion != 1 || s.ResultAt.IsZero() || s.SubmittedVersion == 0 {
		return s, ErrInvalid
	}
	if h, ok := m.selectionHandler(s.Input); !ok || !h.ValidResult(s.evidence()) {
		return s, ErrInvalid
	}

	return s, nil
}
func (m *roomManager) validSelectionInput(in platformSelectionInput) bool {
	h, ok := m.selectionHandler(in)
	return ok && (in.Context == nil || len(*in.Context) <= platforms.MaxSelectionContextBytes && json.Valid(*in.Context)) && h.ValidInput(in)
}
func (m *roomManager) savePlatformSelectionLocked(s platformSelection) error {
	if err := m.store.check(true); err != nil {
		return err
	}
	err := m.store.save(m.selectionPath(s.ID), s, 128<<10)
	m.invalidateRoomLocked("interactions", s.MemberIdentity)
	return err
}
func (m *roomManager) platformSelectionsLocked() ([]platformSelection, error) {
	dir := filepath.Dir(m.selectionPath("unused"))
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []platformSelection{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrInvalid
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(entries) > 1000 {
		return nil, ErrCapacity
	}
	result := []platformSelection{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		s, err := m.readPlatformSelectionLocked(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		result = append(result, s)
	}
	return result, nil
}
func (s platformSelection) memberRequest(info ServiceInfo) platformMemberRequest {
	return platformMemberRequest{ServiceInfo: info, Caller: agentCallerIdentity(s.MemberIdentity), Input: &platformMemberInput{PlatformID: s.Input.PlatformID, PlatformVersion: s.Input.PlatformVersion}}
}
func (m *roomManager) selectionViewLocked(s platformSelection) (platformSelectionView, error) {
	if svc, _ := m.runtimeServiceLocked(s.RoomIdentity); svc != nil && s.Status == "waiting" && s.ExpiresAt.After(time.Now()) {
		u := roomUIUpdate("interactions", svc.info)
		m.updates.atEarliest(u, s.ExpiresAt)
	}
	svc, _ := m.runtimeServiceLocked(s.RoomIdentity)
	available := false
	if svc != nil {
		snapshot, err := svc.store.LoadRoom()
		if err != nil {
			return platformSelectionView{}, err
		}
		for _, a := range snapshot.Members {
			if a.AgentID == s.AgentID && a.MembershipID == s.MembershipID {
				available = true
			}
		}
	}
	n, err := m.readSelectionNotificationLocked(s)
	if err != nil {
		return platformSelectionView{}, err
	}
	continuation, err := m.operationContinuationLocked(s.MemberIdentity, s.Status != "waiting", n)
	v := platformSelectionView{platformSelection: s, SourceAuthor: s.Source.Author, SourceSeq: s.Source.Seq, Interaction: platformConnectInteraction{ID: s.ID, Kind: "platform_" + s.Input.Kind}, TargetAvailable: available, Continuation: continuation}
	source, linked := m.platformCatalog.NotificationWorkspaceSource(m.platformCatalog.SelectionProvider(s.Input))
	if native, ok := m.platformCatalog.NotificationWorkspace(source); linked && ok && s.Input.Kind == native.SelectionKind {
		if s.Status == "waiting" {
			v.WorkspaceOffer = m.notificationWorkspaceOfferLocked(s.RoomIdentity, source)
		}
		if in, e := m.readNotificationWorkspaceIntentLocked(source, s.ID); e == nil {
			v.Workspace = m.notificationWorkspaceLinkLocked(in)
		}
	}
	if err == nil {
		v.Application, err = m.selectionApplicationLocked(s)
	}
	return v, err
}
func (m *roomManager) checkSelectionCallerLocked(ctx context.Context, req platformSelectionRequest, s *platformSelection, human bool) error {
	if !human {
		if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}); err != nil {
			return err
		}
		if s != nil && s.MemberIdentity != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) {
			return ErrIdentity
		}
		return nil
	}
	svc, rt := m.runtimeServiceLocked(req.RoomIdentity)
	if req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" || svc == nil || req.ServiceInfo != svc.info || s != nil && (s.RoomIdentity != req.RoomIdentity || s.Source.Author.ID != req.Caller.ID) {
		return ErrIdentity
	}
	if m.closing {
		return ErrClosing
	}
	if m.busy || rt.busy || rt.status != "ready" {
		return ErrBusy
	}
	return nil
}
func (m *roomManager) startPlatformSelectionLocked(ctx context.Context, req platformSelectionRequest) (platformSelection, error) {
	var s platformSelection
	if req.Input == nil || !m.validSelectionInput(*req.Input) || !tool.OpaqueID(req.OperationID) || req.SourceSeq == 0 || !validInteractionMessage(req.Message) {
		return s, ErrRequest
	}
	d := platformSelectionDraft{}
	if req.Draft != nil {
		d = *req.Draft
	}
	if !m.validSelectionDraft(*req.Input, d) || d.Workspace != nil {
		return s, ErrRequest
	}
	prior, err := m.readPlatformSelectionLocked(req.OperationID)
	if err == nil {
		if prior.MemberIdentity != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) {
			return s, ErrIdentity
		}
		if prior.Source.Seq != req.SourceSeq || prior.Message != req.Message || !reflect.DeepEqual(prior.Input, *req.Input) || !reflect.DeepEqual(prior.InitialDraft, d) {
			return s, ErrConflict
		}
		return prior, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	provider := m.platformCatalog.SelectionProvider(*req.Input)
	if req.Input.Kind == "account" && m.connectionProviders[provider].LoginConnect != nil {
		prior, err := m.platformConnectOperationsLocked()
		if err != nil {
			return s, err
		}
		member := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
		for _, p := range prior {
			if p.MemberIdentity == member && p.Source.Seq == req.SourceSeq && p.ParentOperationID == "" && p.Input.Provider == provider {
				return s, existingAccountOperation("connect", p.ID)
			}
		}
	}
	if _, e := m.readPlatformConnectLocked(req.OperationID); !errors.Is(e, os.ErrNotExist) {
		if e == nil {
			return s, ErrConflict
		}
		return s, e
	}
	all, err := m.platformSelectionsLocked()
	if err != nil {
		return s, err
	}
	if len(all) >= 1000 {
		return s, ErrCapacity
	}
	for _, p := range all {
		if p.RoomIdentity == req.RoomIdentity && p.AgentID == req.Caller.ID && p.MembershipID == req.Caller.MembershipID && p.Source.Seq == req.SourceSeq && p.Input.Kind == req.Input.Kind && m.platformCatalog.SelectionProvider(p.Input) == m.platformCatalog.SelectionProvider(*req.Input) {
			return s, conflictReason("source_seq", "selection already exists", "Query selection status with the original source_seq.")
		}
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		return s, err
	}
	source, err := snapshot.humanMessageFor(req.Caller, req.SourceSeq)
	if err != nil {
		return s, ErrIdentity
	}
	now := time.Now().UTC()
	s = platformSelection{Schema: 1, MemberIdentity: MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, ID: req.OperationID, Message: req.Message, Source: source, Input: *req.Input, InitialDraft: d, Draft: d, Version: 1, Status: "waiting", CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
	if s.Input.Context != nil {
		s.Schema = 2
	}
	if err := m.prepareSelectionLocked(ctx, &s, s.memberRequest(req.ServiceInfo)); err != nil {
		return s, err
	}

	return s, m.savePlatformSelectionLocked(s)
}

// Submission verifies the selected stable IDs outside the manager gate, then
// rechecks the exact draft version before saving the single immutable result.
func (m *roomManager) submitPlatformSelection(ctx context.Context, req platformSelectionRequest) (platformSelection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.readPlatformSelectionLocked(req.OperationID)
	if err == nil {
		err = m.checkSelectionCallerLocked(ctx, req, &s, true)
	}
	if err != nil {
		return s, err
	}
	if s.Status == "completed" && s.SubmittedVersion == req.Version {
		return s, nil
	}
	if err := selectionWaitingVersion(s, req.Version); err != nil {
		return s, err
	}
	svc, _ := m.runtimeServiceLocked(s.RoomIdentity)
	member := s.memberRequest(svc.info)
	if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: member.ServiceInfo, Caller: member.Caller}); err != nil {
		return s, err
	}
	if s.Input.Kind == "account" {
		if s.Draft.PlatformID != "" {
			file, e := m.platforms.Load()
			err = e
			found := false
			for _, c := range file.Platforms {
				if c.ID != s.Draft.PlatformID {
					continue
				}
				found = true
				if c.Provider != m.platformCatalog.SelectionProvider(s.Input) || c.Version != s.Draft.PlatformVersion || s.Input.Origin != "" && c.URL != s.Input.Origin {
					err = ErrConflict
					break
				}
				a, _, e := registry.ResolveAccessAccount(file, c)
				err = e
				if err == nil {
					q := member
					q.Input = &platformMemberInput{PlatformID: c.ID, PlatformVersion: c.Version}
					var current registry.Account
					current, err = m.platformMemberAccountLocked(ctx, q)
					if err == nil && !reflect.DeepEqual(current, a) {
						err = ErrConflict
					}
				}
				if err == nil {
					s.Account = a.Identity
					s.Draft.Name = c.Name
				}
			}
			if !found {
				err = ErrConflict
			}
		} else if !validText(s.Draft.Name) {
			err = ErrRequest
		}
		result := s
		result.Status = "completed"
		h, _ := m.selectionHandler(s.Input)
		if err == nil && !h.ValidResult(result.evidence()) {
			err = ErrRequest
		}
		if err != nil {
			return s, err
		}
		return m.finishSelectionLocked(s, "completed", req.Caller.Author)
	}
	m.mu.Unlock()
	result, err := m.submitSelectionObjects(ctx, req, s, member)
	m.mu.Lock()
	return result, err
}

func (m *roomManager) servePlatformSelection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	human := strings.HasPrefix(r.URL.Path, "/v1/platforms/selection-interactions/")
	if !human && (r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Mode") != "") {
		writeAPIError(w, ErrIdentity)
		return
	}
	var req platformSelectionRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	prefix := "/v1/platforms/selection/"
	if human {
		prefix = "/v1/platforms/selection-interactions/"
	}
	action := strings.TrimPrefix(r.URL.Path, prefix)
	if req.Message != "" && action != "start" {
		writeAPIError(w, ErrRequest)
		return
	}
	// Reject irrelevant fields instead of silently interpreting malformed requests.
	if req.Input != nil && action != "start" || req.Draft != nil && action != "start" && action != "update" || req.Notify != nil && action != "start" && action != "notify" || req.ResultVersion != 0 && action != "acknowledge" || (req.Query != "" || req.PageToken != "") && action != "candidates" || req.Version != 0 && action != "update" && action != "submit" && action != "cancel" || req.SourceSeq != 0 && action != "start" && action != "status" || human && (action == "start" || action == "notify" || action == "acknowledge" || action == "status") || !human && (action == "submit" || action == "list" || action == "candidates") {
		writeAPIError(w, ErrRequest)
		return
	}
	if action == "status" && (req.OperationID == "") == (req.SourceSeq == 0) {
		writeAPIError(w, ErrRequest)
		return
	}
	if req.Notify != nil && *req.Notify != "none" && *req.Notify != "inbox" {
		writeAPIError(w, ErrRequest)
		return
	}
	m.mu.Lock()
	err := m.checkSelectionCallerLocked(r.Context(), req, nil, human)
	var result any
	var s platformSelection
	if err == nil && (action == "list" || action == "status" && req.OperationID == "") {
		if req.Input != nil || req.Draft != nil || req.OperationID != "" || action == "status" && req.SourceSeq == 0 {
			err = ErrRequest
		} else {
			var all []platformSelection
			all, err = m.platformSelectionsLocked()
			views := []platformSelectionView{}
			for _, op := range all {
				if op.RoomIdentity != req.RoomIdentity || human && op.Source.Author.ID != req.Caller.ID || !human && (op.AgentID != req.Caller.ID || op.MembershipID != req.Caller.MembershipID || op.Source.Seq != req.SourceSeq) {
					continue
				}
				var v platformSelectionView
				v, err = m.selectionViewLocked(op)
				if err != nil {
					break
				}
				views = append(views, v)
			}
			if err == nil && action == "status" && len(views) == 0 {
				err = os.ErrNotExist
			}
			result = struct {
				Interactions []platformSelectionView `json:"interactions"`
			}{views}
		}
	} else if err == nil {
		if action == "start" {
			s, err = m.startPlatformSelectionLocked(r.Context(), req)
		} else {
			s, err = m.readPlatformSelectionLocked(req.OperationID)
			if err == nil {
				err = m.checkSelectionCallerLocked(r.Context(), req, &s, human)
			}
		}
		if err == nil {
			switch action {
			case "start", "notify":
				if action == "notify" && req.Notify == nil {
					err = ErrRequest
				} else if req.Notify != nil {
					var n platformOperationNotification
					n, err = m.readSelectionNotificationLocked(s)
					if err == nil {
						n.Mode = *req.Notify
						err = m.saveSelectionNotificationLocked(n)
						m.wakeConnectNotificationsLocked()
					}
				}
			case "status":
			case "update", "cancel":
				if req.Version == 0 {
					err = ErrRequest
					break
				}
				if action == "cancel" && s.Status == "cancelled" && s.SubmittedVersion == req.Version {
					break
				}
				if err = selectionWaitingVersion(s, req.Version); err != nil {
					break
				}
				if action == "update" {
					if req.Draft == nil || !m.validSelectionDraft(s.Input, *req.Draft) {
						err = ErrRequest
						break
					}
					if !human && !reflect.DeepEqual(req.Draft.Workspace, s.Draft.Workspace) {
						err = ErrIdentity
						break
					}
					s.Draft = *req.Draft
				} else {
					s, err = m.finishSelectionLocked(s, "cancelled", req.Caller.Author)
					break
				}
				s.Version++
				err = m.savePlatformSelectionLocked(s)
				if err == nil {
					m.wakeConnectNotificationsLocked()
				}

			case "acknowledge":
				if s.ResultVersion == 0 || req.ResultVersion != s.ResultVersion {
					err = ErrConflict
					break
				}
				var n platformOperationNotification
				n, err = m.readSelectionNotificationLocked(s)
				if err == nil {
					n.HandledVersion = req.ResultVersion
					err = m.saveSelectionNotificationLocked(n)
				}
			case "submit":
				m.mu.Unlock()
				s, err = m.submitPlatformSelection(r.Context(), req)
				m.mu.Lock()
			case "candidates":
				if s.Status != "waiting" || !time.Now().Before(s.ExpiresAt) {
					err = ErrConflict
					break
				}
				svc, _ := m.runtimeServiceLocked(s.RoomIdentity)
				member := s.memberRequest(svc.info)
				err = m.checkToolMemberLocked(r.Context(), toolsRequest{ServiceInfo: member.ServiceInfo, Caller: member.Caller})
				if err != nil {
					break
				}
				if s.Input.Kind == "account" {
					result, err = m.selectionAccountsForInputLocked(s.Input)
				} else {
					result, err = m.selectionCandidatesLocked(r.Context(), req, s, member)
				}
			default:
				err = ErrRequest
			}
			if err == nil && result == nil {
				if human && (action == "submit" || action == "cancel") {
					if svc, _ := m.runtimeServiceLocked(s.RoomIdentity); svc != nil && svc.unifiedInputs {
						// Try to publish the saved result before replying. The worker
						// still retries the same event if the Room is temporarily busy.
						m.deliverPlatformSelectionLocked(r.Context(), s.ID)
					}
				}
				if req.Notify != nil && *req.Notify == "inbox" {
					m.startConnectNotificationsLocked()
				}
				if action != "status" {
					m.wakeConnectNotificationsLocked()
				}
				var view platformSelectionView
				view, err = m.selectionViewLocked(s)
				if action == "start" && view.Continuation.State == "waiting_result" {
					view.NextStep = "The card is waiting for the user. End this turn and leave it open. Resume when the result arrives in the Inbox."
				}
				result = view
			}
		}
	}
	m.mu.Unlock()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(apiError{Error: "selection not found", Code: "operation_not_found", Message: "No selection matches this request."})
		} else {
			writePlatformSetupReadError(w, err)
		}
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

type platformSelectionAccount struct {
	Username string                   `json:"username,omitempty"`
	ID       string                   `json:"id"`
	Name     string                   `json:"name"`
	Version  uint64                   `json:"version"`
	Account  platform.AccountIdentity `json:"account"`
}

func (m *roomManager) selectionAccountsForInputLocked(in platformSelectionInput) ([]platformSelectionAccount, error) {
	file, err := m.platforms.Load()
	if err != nil {
		return nil, err
	}
	out := []platformSelectionAccount{}
	for _, c := range file.Platforms {
		if c.Provider != m.platformCatalog.SelectionProvider(in) || in.Origin != "" && c.URL != in.Origin {
			continue
		}
		a, _, e := registry.ResolveAccessAccount(file, c)
		if e == nil {
			out = append(out, platformSelectionAccount{ID: c.ID, Name: c.Name, Version: c.Version, Account: a.Identity, Username: c.Validation.Username})
		}
	}
	return out, nil
}
func selectionResultEvent(s platformSelection) InboxTaskEvent {
	kind := "operation_failed"
	if s.Status == "completed" {
		kind = "user_selection"
	}
	return InboxTaskEvent{EventID: fmt.Sprintf("platform-selection:%s:%d", s.ID, s.ResultVersion), OperationID: s.ID, ResultVersion: s.ResultVersion, SourceSeq: s.Source.Seq, EventType: kind, ResultRef: "platforms/selection/" + s.ID, CreatedAt: s.ResultAt}
}
func (m *roomManager) selectionNotificationPath(id string) string {
	return filepath.Join(m.store.dir, "platform-selection-notifications", id+".json")
}
func (m *roomManager) readSelectionNotificationLocked(s platformSelection) (platformOperationNotification, error) {
	n := platformOperationNotification{Schema: 1, MemberIdentity: s.MemberIdentity, OperationID: s.ID, Mode: "none"}
	err := readSnapshot(m.selectionNotificationPath(s.ID), &n, maxPrivateFileBytes)
	if errors.Is(err, os.ErrNotExist) {
		return n, nil
	}
	if err != nil {
		return n, err
	}
	if !validRoomOperationIntent(n) || n.Schema != 1 || n.MemberIdentity != s.MemberIdentity || n.OperationID != s.ID || n.Mode != "inbox" && n.Mode != "none" || n.HandledVersion > s.ResultVersion || n.Event != nil && (s.ResultVersion == 0 || !reflect.DeepEqual(*n.Event, selectionResultEvent(s))) || n.Receipt != nil && (n.Event == nil || n.Receipt.MemberIdentity != s.MemberIdentity || n.Receipt.Seq == 0 || n.Receipt.DeliveryID != (InboxEntry{MemberIdentity: s.MemberIdentity, Type: InboxTaskEventType, TaskEvent: n.Event}).metadata().deliveryID) {
		return n, ErrInvalid
	}
	return n, nil
}
func (m *roomManager) saveSelectionNotificationLocked(n platformOperationNotification) error {
	if err := m.store.check(true); err != nil {
		return err
	}
	err := m.store.save(m.selectionNotificationPath(n.OperationID), n, maxPrivateFileBytes)
	m.invalidateRoomLocked("interactions", n.MemberIdentity)
	return err
}
func (m *roomManager) deliverPlatformSelectionLocked(ctx context.Context, id string) {
	s, err := m.readPlatformSelectionLocked(id)
	if err != nil {
		return
	}
	if s.Status == "waiting" && !time.Now().Before(s.ExpiresAt) {
		s, err = m.finishSelectionLocked(s, "expired", Author{})
		if err != nil {
			return
		}
	}
	if s.ResultVersion == 0 {
		return
	}
	n, err := m.readSelectionNotificationLocked(s)
	svc, _ := m.runtimeServiceLocked(s.RoomIdentity)
	if err != nil || n.Receipt != nil || n.RoomReceipt != nil {
		return
	}
	handled := n.HandledVersion == s.ResultVersion
	if (svc == nil || !svc.unifiedInputs) && (n.Mode != "inbox" || handled) {
		return
	}
	if n.Event == nil {
		event := selectionResultEvent(s)
		n.Event = &event
		if m.saveSelectionNotificationLocked(n) != nil {
			return
		}
	}
	actor := s.ResultActor
	if actor.Kind == "" {
		actor = Author{Kind: "system", ID: "system"}
	}
	m.deliverOperationResultLocked(ctx, s.MemberIdentity, n, m.saveSelectionNotificationLocked, roomOperationDelivery{
		Actor: actor, Summary: m.selectionResultSummary(s),
		Notify: n.Mode == "inbox" && !handled && s.Status != "cancelled" && s.Status != "expired",
	})
}
