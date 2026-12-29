package room

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform/permission"
)

// The operation owns the durable interaction reference and original message
// association. Views never copy live authorization material into Room history.
type platformConnectInteractionView struct {
	Native       *nativeConnectView          `json:"native_view,omitempty"`
	CreatedAt    time.Time                   `json:"created_at"`
	SourceAuthor Author                      `json:"source_author"`
	Message      string                      `json:"message,omitempty"`
	Intent       string                      `json:"intent,omitempty"`
	Affected     []profileAuthPlatform       `json:"affected,omitempty"`
	Permissions  *permission.PermissionCheck `json:"permissions,omitempty"`
	MemberIdentity
	Setup           *sourceConnectionSetup        `json:"setup,omitempty"`
	OperationID     string                        `json:"operation_id"`
	SourceSeq       uint64                        `json:"source_seq"`
	Provider        string                        `json:"provider"`
	PlatformID      string                        `json:"platform_id,omitempty"`
	Origin          string                        `json:"origin,omitempty"`
	AccountUsername string                        `json:"account_username,omitempty"`
	Name            string                        `json:"name"`
	Version         uint64                        `json:"version"`
	ResultVersion   uint64                        `json:"result_version"`
	Status          string                        `json:"status"`
	Stage           string                        `json:"stage"`
	ErrorCode       string                        `json:"error_code,omitempty"`
	TargetAvailable bool                          `json:"target_available"`
	AccountID       string                        `json:"account_id,omitempty"`
	Application     onboardingStep                `json:"application"`
	Authorization   onboardingStep                `json:"authorization"`
	Connection      onboardingStep                `json:"connection"`
	Interaction     platformConnectInteraction    `json:"interaction"`
	Continuation    platformOperationContinuation `json:"continuation"`
}

type platformConnectInteractionRequest struct {
	Input        *platformConnectInput `json:"input,omitempty"`
	AgentID      string                `json:"agent_id,omitempty"`
	MembershipID string                `json:"membership_id,omitempty"`
	ClientJSON   json.RawMessage       `json:"client_json,omitempty"`
	ServiceInfo
	Caller         Caller `json:"caller"`
	OperationID    string `json:"operation_id,omitempty"`
	ApplicationID  string `json:"application_id,omitempty"`
	ClientImportID string `json:"client_import_id,omitempty"`
	Origin         string `json:"origin,omitempty"`
	Version        uint64 `json:"version,omitempty"`
}

func (m *roomManager) platformConnectInteractionLocked(op platformConnectOperation, available bool) (platformConnectInteractionView, error) {
	continuation, err := m.connectContinuationLocked(op)
	if err != nil {
		return platformConnectInteractionView{}, err
	}
	if available {
		var err error
		op, err = m.publicPlatformConnectLocked(op)
		if err != nil {
			return platformConnectInteractionView{}, err
		}
	}
	if available && op.Native != nil && !op.CancelRequested {
		if live := m.nativeConnects[op.ID]; live != nil {
			op.Interaction.URL = live.url
		}
	}
	return platformConnectInteractionView{
		Native: op.NativeView, CreatedAt: op.CreatedAt, SourceAuthor: op.Source.Author, Message: op.Message, Intent: op.Input.Intent, Affected: op.AuthorizationImpact, Permissions: op.Permissions, MemberIdentity: op.MemberIdentity, Setup: op.Setup, OperationID: op.ID, SourceSeq: op.Source.Seq,
		Provider: op.Input.Provider, PlatformID: op.PlatformID, Origin: m.connectOperationOrigin(op), AccountUsername: op.Input.AccountUsername, Name: op.Input.Name, Version: op.Version, ResultVersion: op.ResultVersion,
		Status: op.Status, Stage: op.Stage, ErrorCode: op.ErrorCode, TargetAvailable: available,
		AccountID: op.Account.ID.Value, Application: op.Application, Authorization: op.Authorization,
		Connection: op.Connection, Interaction: op.Interaction, Continuation: continuation,
	}, nil
}

// Separate operator boundary; the Agent-only endpoints retain their checks.
// These controls observe, bind a missing application, authorize or explicitly
// cancel an existing operation. The server owns account verification and the
// single connection save.
func (m *roomManager) servePlatformConnectInteraction(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req platformConnectInteractionRequest
	var login struct {
		ServiceInfo
		Caller      Caller `json:"caller"`
		OperationID string `json:"operation_id"`
		Version     uint64 `json:"version"`
		Origin      string `json:"origin,omitempty"`
		PAT         string `json:"pat"`
	}
	var body any = &req
	if r.URL.Path == "/v1/platforms/interactions/login" {
		body = &login
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 48<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(body) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	if body == &login {
		req.ServiceInfo, req.Caller, req.OperationID, req.Version = login.ServiceInfo, login.Caller, login.OperationID, login.Version
	}
	var drafts taskDraftSnapshot
	if r.URL.Path == "/v1/platforms/interactions/list" && req.Caller.Kind == "human" {
		drafts = m.taskDrafts(r, req)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing {
		writeAPIError(w, ErrClosing)
		return
	}
	if req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	svc, rt := m.runtimeServiceLocked(req.RoomIdentity)
	if svc == nil || req.ServiceInfo != svc.info {
		writeAPIError(w, &requestDiagnostic{cause: ErrIdentity, Field: "service_epoch", Message: "Connection page belongs to an earlier service or Room", Hint: "Refresh the page to load the current Room service before retrying."})
		return
	}
	if m.busy || rt.busy || rt.status != "ready" {
		writeAPIError(w, ErrBusy)
		return
	}
	if len(drafts.drafts) > 0 {
		current, err := m.taskSetOwnerLocked(r.Context(), &taskSetRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller})
		if err != nil || current != drafts.owner {
			drafts = taskDraftSnapshot{}
		}
	}
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	available := func(op platformConnectOperation) bool {
		for _, member := range snapshot.Members {
			if member.AgentID == op.AgentID && member.MembershipID == op.MembershipID {
				return true
			}
		}
		return false
	}
	action := strings.TrimPrefix(r.URL.Path, "/v1/platforms/interactions/")
	if selectedBrowserConnectPath(m.platformCatalog, r.URL.Path) {
		action = "authorize"
	} else if action == "authorize" {
		writeAPIError(w, ErrRequest)
		return
	}
	if action == "native-start" {
		op, err := m.startNativeSettingsLocked(r.Context(), req, svc)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		view, err := m.platformConnectInteractionLocked(op, true)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(view)
		return
	}
	if req.Input != nil || req.AgentID != "" || req.MembershipID != "" {
		writeAPIError(w, ErrRequest)
		return
	}
	if action == "list" {
		if len(req.ClientJSON) != 0 || req.OperationID != "" || req.Version != 0 || req.ApplicationID != "" || req.ClientImportID != "" || req.Origin != "" {
			writeAPIError(w, ErrRequest)
			return
		}
		ops, err := m.platformConnectOperationsLocked()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		views := []platformConnectInteractionView{}
		for _, op := range ops {
			if op.RoomIdentity != req.RoomIdentity || op.Source.Author.ID != req.Caller.ID {
				continue
			}
			view, err := m.platformConnectInteractionLocked(op, available(op))
			if err != nil {
				writeAPIError(w, err)
				return
			}
			views = append(views, view)
		}
		sort.Slice(views, func(i, j int) bool {
			if views[i].SourceSeq != views[j].SourceSeq {
				return views[i].SourceSeq < views[j].SourceSeq
			}
			return views[i].OperationID < views[j].OperationID
		})
		selections, err := m.platformSelectionsLocked()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		selectionViews := []platformSelectionView{}
		for _, s := range selections {
			if s.RoomIdentity != req.RoomIdentity || s.Source.Author.ID != req.Caller.ID {
				continue
			}
			view, err := m.selectionViewLocked(s)
			if err != nil {
				writeAPIError(w, err)
				return
			}
			selectionViews = append(selectionViews, view)
		}
		startups, err := m.collaborationStartupsLocked(req.RoomIdentity, req.Caller.ID)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		// Candidates are a private live view, never part of the shared intent.
		owner := m.workerOwner(req.Caller.ID)
		for i := range startups {
			s := &startups[i]
			if !owner || s.WorkerBackend != "remote" {
				s.Devices = nil
			}
			if owner && s.Status == "waiting" && s.Schema == 2 && s.Selection.TeamID == "" {
				s.Devices = m.remoteDevices(s.Selection.remoteRepository(), m.workers.hosts())
			}
		}
		operations, err := m.collaborationRoomOperationsLocked(req.RoomIdentity, req.Caller.ID)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(struct {
			Asks           []askView                        `json:"asks,omitempty"`
			TaskSets       []taskSetInteraction             `json:"task_sets"`
			Operations     []collaborationOperationView     `json:"collaboration_operations"`
			Interactions   []platformConnectInteractionView `json:"interactions"`
			Selections     []platformSelectionView          `json:"selections"`
			Collaborations []collaborationStartup           `json:"collaborations"`
		}{svc.asks.views(snapshot, req.Caller.ID), m.taskSetInteractionsLocked(snapshot, req.Caller.ID, drafts, startups), operations, views, selectionViews, startups})
		return
	}
	if (action != "login" && action != "cancel" && action != "authorize" && action != "configure" && action != "native-application" && action != "native-authorize" && action != "native-stop") || req.Version == 0 {
		writeAPIError(w, ErrRequest)
		return
	}
	op, err := m.readPlatformConnectLocked(req.OperationID)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if op.RoomIdentity != req.RoomIdentity || op.Source.Author.ID != req.Caller.ID {
		writeAPIError(w, ErrIdentity)
		return
	}
	// The original human may stop this exact operation even after its member
	// leaves. No authorization material or effects transfer to a replacement,
	// and the shared native authorization reservation can still be released.
	// A repeated cancellation returns its receipt even after version advancement.
	if op.Version != req.Version && !(action == "cancel" && op.CancelRequested) {
		writeAPIError(w, ErrConflict)
		return
	}
	if action != "configure" && req.Origin != "" || action != "authorize" && (req.ApplicationID != "" || req.ClientImportID != "") {
		writeAPIError(w, ErrRequest)
		return
	}
	if action == "login" {
		if !available(op) || m.platformMemberChanges[op.MemberIdentity] {
			writeAPIError(w, ErrIdentity)
			return
		}
		op, err = m.submitLoginLocked(op, login.Origin, login.PAT)
		login.PAT = ""
		if err != nil {
			writeAPIError(w, err)
			return
		}
		view, err := m.platformConnectInteractionLocked(op, true)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(view)
		return
	}
	if action == "native-application" || action == "native-authorize" || action == "native-stop" {
		if !available(op) || op.Native == nil {
			writeAPIError(w, ErrIdentity)
			return
		}
		if action == "native-application" {
			op, err = m.configureNativeConnectLocked(op, req.ClientJSON)
		} else if action == "native-stop" {
			op, err = m.stopNativeConnectLocked(r.Context(), op)
		} else {
			if len(req.ClientJSON) != 0 {
				writeAPIError(w, ErrRequest)
				return
			}
			op, err = m.authorizeNativeConnectLocked(op, r)
		}
		if err != nil {
			writeAPIError(w, err)
			return
		}
		view, err := m.platformConnectInteractionLocked(op, true)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(view)
		return
	}
	if len(req.ClientJSON) != 0 {
		writeAPIError(w, ErrRequest)
		return
	}
	if action == "configure" {
		if !available(op) {
			writeAPIError(w, ErrIdentity)
			return
		}
		op, err = m.configureSourceConnectLocked(op, req.Origin)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		view, err := m.platformConnectInteractionLocked(op, true)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(view)
		return
	}
	if action == "authorize" {
		if err := m.authorizeSourceConnectLocked(w, r, op, req); err != nil {
			writeAPIError(w, err)
		}
		return
	}
	op, err = m.cancelPlatformConnectLocked(r.Context(), op)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	view, err := m.platformConnectInteractionLocked(op, available(op))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(view)
}
