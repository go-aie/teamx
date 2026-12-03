package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func connectOrigin(in platformConnectInput) string {
	if in.Provider == "lark" {
		return larkConnectOrigin()
	}
	return in.Origin
}

// Human configuration is separate from immutable Agent input, so replaying a
// lost start response still recovers the same operation after an instance edit.
func connectOperationOrigin(op platformConnectOperation) string {
	if op.ConfiguredOrigin != "" {
		return op.ConfiguredOrigin
	}
	return connectOrigin(op.Input)
}

func validConnectInput(in platformConnectInput) bool {
	if connectIntent(in) != "connect" && connectIntent(in) != "authorize" {
		return false
	}
	switch in.Provider {
	case "lark":
		return validLarkConnectInput(in)
	case "gitlab":
		return validGitLabConnectInput(in)
	}
	return validNativeConnectInput(in)
}
func validConnectProvider(op platformConnectOperation) bool {
	if !validConnectInput(op.Input) {
		return false
	}
	switch op.Input.Provider {
	case "lark":
		return validLarkConnect(op)
	case "gitlab":
		return validGitLabConnect(op)
	}
	return validNativeConnect(op)
}

var errPlatformConnectNotFound = errors.New("connection operation not found")

func (m *roomManager) publicPlatformConnectLocked(op platformConnectOperation) (platformConnectOperation, error) {
	v, err := m.connectContinuationLocked(op)
	if err != nil {
		return op, err
	}
	if v.Mode == "inbox" || v.HandledVersion > 0 {
		op.Continuation = &v
	} else if _, err := os.Lstat(m.connectNotificationPath(op.ID)); err == nil {
		// Explicitly disabled policy is observable too. Historical operations
		// without a policy retain their original response shape.
		op.Continuation = &v
	} else if !errors.Is(err, os.ErrNotExist) {
		return op, err
	}
	switch op.Input.Provider {
	case "lark":
		return m.publicLarkConnectLocked(op)
	case "gitlab":
		return m.publicGitLabConnectLocked(op)
	}
	if op.Native != nil {
		return m.publicNativeConnectLocked(op)
	}
	return op, ErrInvalid
}
func (m *roomManager) startPlatformConnectLocked(ctx context.Context, req platformConnectRequest) (platformConnectOperation, error) {
	var op platformConnectOperation
	if !validInteractionMessage(req.Message) {
		return op, ErrRequest
	}
	if req.Input == nil || !tool.OpaqueID(req.OperationID) || req.SourceSeq == 0 || (req.Input.Provider != "lark" && req.Input.Provider != "gitlab" && m.connectionProviders[req.Input.Provider].Authorization == nil) || (connectIntent(*req.Input) != "authorize" && !validText(req.Input.Name)) || len(req.Input.Name) > 128 {
		return op, ErrRequest
	}
	if req.Input.Notifications != nil && m.connectionProviders[req.Input.Provider].Authorization == nil {
		return op, ErrRequest
	}
	if req.Input.OnlyPlatform && m.connectionProviders[req.Input.Provider].Authorization == nil {
		return op, ErrRequest
	}
	if connectIntent(*req.Input) == "authorize" && !validConnectInput(*req.Input) {
		return op, ErrRequest
	}
	prior, err := m.readPlatformConnectLocked(req.OperationID)
	if err == nil {
		if prior.MemberIdentity != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) || prior.Caller != req.Caller {
			return op, ErrIdentity
		}
		if connectIntent(*req.Input) == "authorize" && req.Input.Name == "" {
			input := *req.Input
			input.Name = prior.Input.Name
			req.Input = &input
		}
		if prior.Source.Seq != req.SourceSeq || prior.Message != req.Message || prior.Input != *req.Input {
			return op, ErrConflict
		}
		return m.publicPlatformConnectLocked(prior)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return op, err
	}
	if connectIntent(*req.Input) == "authorize" && req.Input.Name == "" {
		file, err := m.platforms.Load()
		if err != nil {
			return op, err
		}
		input := *req.Input
		for _, c := range file.Platforms {
			if c.ID == input.PlatformID {
				input.Name = c.Name
			}
		}
		if input.Name == "" {
			return op, ErrConflict
		}
		req.Input = &input
	}
	if !validConnectInput(*req.Input) {
		return op, ErrRequest
	}
	if origin := connectOrigin(*req.Input); origin != "" {
		name, _, err := registry.Normalize(req.Input.Name, origin)
		if err != nil || name != req.Input.Name {
			return op, ErrRequest
		}
	}

	if _, e := m.readPlatformSelectionLocked(req.OperationID); !errors.Is(e, os.ErrNotExist) {
		if e == nil {
			return op, ErrConflict
		}
		return op, e
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	if svc == nil {
		return op, ErrIdentity
	}
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		return op, err
	}
	source, err := roomHumanMessage(snapshot, req.SourceSeq)
	if err != nil {
		return op, ErrIdentity
	}
	ops, err := m.platformConnectOperationsLocked()
	if err != nil {
		return op, err
	}
	if len(ops) >= 1000 {
		return op, ErrCapacity
	}
	// One original request has one connection operation. Lost responses recover by
	// source_seq; changing the operation ID never starts another authorization.
	for _, p := range ops {
		if p.ParentOperationID == "" && p.MemberIdentity == (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) && p.Source.Seq == req.SourceSeq && connectIntent(p.Input) == connectIntent(*req.Input) && (connectIntent(p.Input) != "authorize" || p.Input.PlatformID == req.Input.PlatformID) {
			return op, conflictReason("source_seq", "connection operation already exists", "Query status with the original source_seq.")
		}
	}
	id, err := newOpaqueID()
	if err != nil {
		return op, err
	}
	op = platformConnectOperation{Schema: 1, ID: req.OperationID, Message: req.Message, MemberIdentity: MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, Caller: req.Caller, Source: source, Input: *req.Input, Status: "running", Stage: "application", PlatformID: id, Application: onboardingStep{Status: "pending"}, Authorization: onboardingStep{Status: "pending"}, Connection: onboardingStep{Status: "pending"}, Interaction: platformConnectInteraction{ID: req.OperationID}, CreatedAt: time.Now().UTC()}
	if m.connectionProviders[req.Input.Provider].Authorization != nil {
		return m.startNativeConnectLocked(op)
	}
	if req.Input.Provider == "gitlab" {
		return m.startGitLabConnectLocked(op)
	}
	return m.startLarkConnectLocked(ctx, op)
}
func (m *roomManager) servePlatformConnect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	var req platformConnectRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/v1/platforms/connect/")
	if r.URL.Path == "/v1/platforms/skill" {
		action = "skill"
	}
	if r.URL.Path == "/v1/platforms/list" {
		action = "list"
	}
	if req.Message != "" && action != "start" && action != "authorize" {
		writeAPIError(w, ErrRequest)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkToolMemberLocked(r.Context(), toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}); err != nil {
		writeAPIError(w, err)
		return
	}
	if req.Notify != nil && (action != "start" && action != "authorize" && action != "notify" || *req.Notify != "inbox" && *req.Notify != "none") || req.ResultVersion != 0 && action != "acknowledge" || req.Topic != "" && action != "skill" {
		writeAPIError(w, ErrRequest)
		return
	}
	if action == "skill" || action == "list" {
		if req.Input != nil || req.OperationID != "" || req.SourceSeq != 0 {
			writeAPIError(w, ErrRequest)
			return
		}
		if action == "skill" {
			data, err := m.platformCatalog.ReadPlatformSkill(req.Topic, m.disabledPlatformGuidanceLocked())
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					err = &requestDiagnostic{cause: ErrRequest, Field: "topic", Message: "Unknown platform skill topic.", Hint: "Use --topic notifications, --topic tools or --topic selection; omit --topic for complete connection, customization and recovery guidance."}
				}
				writeAPIError(w, err)
				return
			}
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			_, _ = w.Write(data)
			return
		}
		type connection struct {
			ID           string                        `json:"id"`
			Name         string                        `json:"name"`
			Provider     string                        `json:"provider"`
			Version      uint64                        `json:"version"`
			Account      platform.AccountIdentity      `json:"account"`
			Connected    bool                          `json:"connected"`
			Origin       string                        `json:"origin"`
			Username     string                        `json:"username,omitempty"`
			Capabilities *larkPlatformCapabilityResult `json:"capabilities,omitempty"`
		}
		file, err := m.platforms.Load()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		list := []connection{}
		for _, c := range file.Platforms {
			if !m.platformEnabled(c.Provider) {
				continue
			}
			v := connection{ID: c.ID, Name: c.Name, Provider: c.Provider, Version: c.Version, Origin: c.URL, Username: c.Validation.Username}
			if c.Provider == "lark" {
				p := m.larkPlatformCapabilitiesLocked(c)
				v.Capabilities = &p
			}
			if a, _, e := registry.ResolveAccessAccount(file, c); e == nil {
				v.Account, v.Connected = a.Identity, true
			}
			list = append(list, v)
		}
		_ = json.NewEncoder(w).Encode(struct {
			Providers     []platforms.GuidanceView   `json:"providers"`
			Platforms     []connection               `json:"platforms"`
			Applications  []gitlabConnectApplication `json:"gitlab_applications"`
			GitLabManaged bool                       `json:"gitlab_managed"`
			GitLabEnabled bool                       `json:"gitlab_enabled"`
			ScionEnabled  bool                       `json:"scion_enabled"`
		}{m.platformGuidanceLocked(), list, m.gitlabConnectApplicationsLocked(file), m.gitlabApplications().Managed(), m.gitlabEnabled(), m.scionEnabled()})
		return
	}
	if (req.Intent != "" || req.PlatformID != "") && (action != "status" || req.SourceSeq == 0 || req.OperationID != "" || req.Intent != "authorize" || !tool.OpaqueID(req.PlatformID)) {
		writeAPIError(w, ErrRequest)
		return
	}
	var op platformConnectOperation
	var err error
	switch action {
	case "authorize":
		if req.Input == nil || req.Input.Intent != "authorize" {
			err = ErrRequest
			break
		}
		op, err = m.startPlatformConnectLocked(r.Context(), req)
	case "start":
		if req.Input != nil && connectIntent(*req.Input) != "connect" {
			err = ErrRequest
			break
		}
		op, err = m.startPlatformConnectLocked(r.Context(), req)
	case "status", "cancel", "notify", "acknowledge":
		if req.Input != nil || req.OperationID != "" && req.SourceSeq != 0 || req.OperationID == "" && req.SourceSeq == 0 {
			err = ErrRequest
			break
		}
		if req.OperationID != "" {
			op, err = m.readPlatformConnectLocked(req.OperationID)
		} else {
			var ops []platformConnectOperation
			ops, err = m.platformConnectOperationsLocked()
			if err == nil {
				err = errPlatformConnectNotFound
				for _, p := range ops {
					if p.ParentOperationID == "" && p.RoomIdentity == req.RoomIdentity && p.Caller == req.Caller && p.Source.Seq == req.SourceSeq && connectIntent(p.Input) == connectIntent(platformConnectInput{Intent: req.Intent}) && (req.Intent != "authorize" || p.Input.PlatformID == req.PlatformID) {
						op, err = p, nil
						break
					}
				}
			}
		}
		if err == nil && (op.RoomIdentity != req.RoomIdentity || op.Caller != req.Caller) {
			err = ErrIdentity
		}
		if err == nil && action == "cancel" {
			op, err = m.cancelPlatformConnectLocked(r.Context(), op)
		}
		if err == nil && action == "acknowledge" {
			err = m.acknowledgeConnectLocked(op, req.ResultVersion)
		}
	default:
		err = ErrRequest
	}
	if err == nil && action == "notify" && req.Notify == nil {
		err = ErrRequest
	}
	if err == nil && req.Notify != nil {
		err = m.setConnectNotificationLocked(op, *req.Notify)
		if err == nil && *req.Notify == "inbox" {
			m.startConnectNotificationsLocked()
			m.wakeConnectNotificationsLocked()
		}
	}
	if err == nil {
		op, err = m.publicPlatformConnectLocked(op)
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, errPlatformConnectNotFound) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(apiError{Error: "connection operation not found", Code: "operation_not_found", Message: "No connection operation matches this member and request."})
			return
		}
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(op)
}

// The configuration lock is held on entry and return. Both Agent commands and
// human interaction controls use the same durable cancellation fence.
func (m *roomManager) cancelPlatformConnectLocked(ctx context.Context, op platformConnectOperation) (platformConnectOperation, error) {
	if connectTerminal(op.Status) {
		return op, nil
	}
	if !op.CancelRequested {
		op.CancelRequested, op.Status = true, "cancelling"
		if err := m.savePlatformConnectLocked(&op); err != nil {
			return op, err
		}
	}
	switch op.Input.Provider {
	case "lark":
		return m.cancelLarkConnectLocked(ctx, op)
	case "gitlab":
		return m.cancelGitLabConnectLocked(op)
	}
	if op.Native != nil {
		return m.cancelNativeConnectLocked(ctx, op)
	}
	return op, ErrInvalid
}

func (m *roomManager) finishConnectCancellationLocked(op platformConnectOperation) (platformConnectOperation, error) {
	// Settlement may release mu; preserve the original operation's late effects.
	current, err := m.readPlatformConnectLocked(op.ID)
	if err != nil {
		return op, err
	}
	if connectTerminal(current.Status) {
		return current, nil
	}
	op = current
	op.Status, op.ErrorCode, op.ResultVersion = "cancelled", "cancelled", 1
	if err := m.savePlatformConnectLocked(&op); err != nil {
		return op, err
	}
	m.wakeConnectNotificationsLocked()
	return op, nil
}
