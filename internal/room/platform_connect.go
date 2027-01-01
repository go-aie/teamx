package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func (m *roomManager) connectOrigin(in platformConnectInput) string {
	if app := m.platformCatalog.ProfileAuthorization(in.Provider); app != nil {
		return app.Origin
	}
	return in.Origin
}

// Human configuration is separate from immutable Agent input, so replaying a
// lost start response still recovers the same operation after an instance edit.
func (m *roomManager) connectOperationOrigin(op platformConnectOperation) string {
	if op.ConfiguredOrigin != "" {
		return op.ConfiguredOrigin
	}
	return m.connectOrigin(op.Input)
}

func (m *roomManager) validConnectInput(in platformConnectInput) bool {
	if connectIntent(in) != "connect" && connectIntent(in) != "authorize" {
		return false
	}
	if login := m.connectionProviders[in.Provider].LoginConnect; login != nil {
		return login.InvalidField(in) == ""
	}
	if app := m.platformCatalog.ProfileAuthorization(in.Provider); app != nil {
		return app.ValidInput(in)
	}
	if app := m.sourceConnectionApplication(in.Provider); app != nil {
		return app.ValidInput(in)
	}
	if m.connectionProviders[in.Provider].Authorization != nil {
		return validNativeConnectInput(in)
	}
	return false
}
func (m *roomManager) validConnectProvider(op platformConnectOperation) bool {
	if !m.validConnectInput(op.Input) {
		return false
	}
	if login := m.connectionProviders[op.Input.Provider].LoginConnect; login != nil {
		return m.validLoginConnect(op, login)
	}
	if op.Schema == loginConnectSchema || op.Login != nil {
		return false
	}
	if app := m.platformCatalog.ProfileAuthorization(op.Input.Provider); app != nil {
		return app.ValidState(profileConnectionEvidence(op))
	}
	if app := m.sourceConnectionApplication(op.Input.Provider); app != nil {
		return app.ValidState(sourceConnectionState(op))
	}
	if auth := m.connectionProviders[op.Input.Provider].Authorization; auth != nil {
		return validNativeConnect(op) && op.Native.Origin == auth.Origin && op.Interaction.Kind == auth.InteractionKind && (op.Input.Origin == "" || op.Input.Origin == auth.Origin)
	}
	return false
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
	if op.Schema == loginConnectSchema {
		op.Login = nil
		op.Profile = nil
		switch {
		case op.Status == "unknown":
			op.Hint = "Check this platform ID in Settings before starting another operation. Do not repeat the login."
		case op.ErrorCode == "connection_conflict":
			op.Hint = "Check platforms list for an existing connection and confirm the intended account."
		}
		return op, nil
	}
	if m.platformCatalog.ProfileAuthorization(op.Input.Provider) != nil {
		return m.publicProfileConnectLocked(op)
	}
	if m.sourceConnectionApplication(op.Input.Provider) != nil {
		return m.publicSourceConnectLocked(op)
	}
	if m.connectionProviders[op.Input.Provider].Authorization != nil && op.Native != nil {
		return m.publicNativeConnectLocked(op)
	}
	return op, ErrInvalid
}
func (m *roomManager) startPlatformConnectLocked(ctx context.Context, req platformConnectRequest) (platformConnectOperation, error) {
	var op platformConnectOperation
	if !validInteractionMessage(req.Message) {
		return op, ErrRequest
	}
	if req.Input == nil || !tool.OpaqueID(req.OperationID) || req.SourceSeq == 0 || (connectIntent(*req.Input) != "authorize" && !validText(req.Input.Name)) || len(req.Input.Name) > 128 {
		return op, ErrRequest
	}
	provider := req.Input.Provider
	if !m.platformCatalog.SupportsConnect(provider) {
		if provider == "" {
			return op, invalidField("provider", "specify a provider from teamx platforms list")
		}
		if !m.platformEnabled(provider) {
			return op, invalidField("provider", "provider is unavailable in this build")
		}
		hint := "Use teamx platforms list to check available capabilities."
		if _, ok := m.platformCatalog.PlatformGuidance(provider); ok {
			hint = "Read teamx platforms skill --provider " + provider + " --topic configuration for this platform's setup workflow."
		}
		return op, &requestDiagnostic{cause: ErrRequest, Field: "provider", Reason: "unsupported_operation", Outcome: "not_applied",
			Message: provider + " does not support this platforms connect command. This request created no operation.", Hint: hint}
	}
	if login := m.connectionProviders[provider].LoginConnect; login != nil {
		if field := login.InvalidField(*req.Input); field != "" {
			return op, &requestDiagnostic{cause: ErrRequest, Field: field, Outcome: "not_applied", Message: "Invalid field for account login. No operation was created.", Hint: "Use a name and optional canonical HTTPS origin. For reuse supply both platform ID and observed version."}
		}
	}
	if (req.Input.Notifications != nil || req.Input.OnlyPlatform) && m.connectionProviders[provider].Authorization == nil {
		return op, ErrRequest
	}
	if connectIntent(*req.Input) == "authorize" && !m.validConnectInput(*req.Input) {
		return op, ErrRequest
	}
	prior, err := m.readPlatformConnectLocked(req.OperationID)
	// Native connection can itself start reception. Freeze the Room default
	// on new requests, keeping older receipts with an omitted choice intact.
	if (errors.Is(err, os.ErrNotExist) || err == nil && prior.Input.Notifications != nil) && m.nativeToolsOnlyLocked(req.RoomIdentity, *req.Input) {
		input := *req.Input
		input.Notifications = new(false)
		req.Input = &input
	}
	if err == nil {
		if prior.MemberIdentity != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) || prior.Caller != req.Caller {
			return op, ErrIdentity
		}
		if connectIntent(*req.Input) == "authorize" && req.Input.Name == "" {
			input := *req.Input
			input.Name = prior.Input.Name
			req.Input = &input
		}
		if prior.Source.Seq != req.SourceSeq || prior.Message != req.Message || !reflect.DeepEqual(prior.Input, *req.Input) {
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
	if !m.validConnectInput(*req.Input) {
		return op, ErrRequest
	}
	if origin := m.connectOrigin(*req.Input); origin != "" {
		name, _, err := registry.Normalize(req.Input.Name, origin)
		if err != nil || name != req.Input.Name {
			return op, ErrRequest
		}
	}

	if m.connectionProviders[provider].LoginConnect != nil {
		prior, err := m.platformSelectionsLocked()
		if err != nil {
			return op, err
		}
		member := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
		for _, p := range prior {
			if p.MemberIdentity == member && p.Source.Seq == req.SourceSeq && p.Input.Kind == "account" && m.platformCatalog.SelectionProvider(p.Input) == provider {
				return op, existingAccountOperation("selection", p.ID)
			}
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
	source, err := snapshot.humanMessageFor(req.Caller, req.SourceSeq)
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
	if login := m.connectionProviders[provider].LoginConnect; login != nil {
		return m.startLoginConnectLocked(op, login)
	}
	if m.connectionProviders[req.Input.Provider].Authorization != nil {
		return m.startNativeConnectLocked(op)
	}
	if m.sourceConnectionApplication(req.Input.Provider) != nil {
		return m.startSourceConnectLocked(op)
	}
	if m.platformCatalog.ProfileAuthorization(op.Input.Provider) != nil {
		return m.startProfileConnectLocked(ctx, op)
	}
	return op, ErrRequest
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
	eligible := canConnectPlatform
	if action == "skill" || action == "list" {
		eligible = canUseTools
	}
	if err := m.checkMemberAccessLocked(r.Context(), toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, toolNormalAccess, eligible); err != nil {
		writeAPIError(w, err)
		return
	}
	if req.Notify != nil && (action != "start" && action != "authorize" && action != "notify" || *req.Notify != "inbox" && *req.Notify != "none") || req.ResultVersion != 0 && action != "acknowledge" || (req.Topic != "" || req.Provider != "") && action != "skill" {
		writeAPIError(w, ErrRequest)
		return
	}
	if action == "skill" || action == "list" {
		if req.Input != nil || req.OperationID != "" || req.SourceSeq != 0 {
			writeAPIError(w, ErrRequest)
			return
		}
		if action == "skill" {
			if req.Provider != "" {
				found := false
				for _, d := range m.platformCatalog.Definitions() {
					found = found || d.Type.Provider == req.Provider
				}
				if !found {
					writeAPIError(w, invalidField("provider", "provider is unavailable in this build"))
					return
				}
			}
			data, err := m.platformCatalog.ReadPlatformSkillForProvider(req.Topic, req.Provider, m.disabledPlatformGuidanceLocked())
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					err = &requestDiagnostic{cause: ErrRequest, Field: "topic", Message: "Unknown platform skill topic.", Hint: "Use --topic configuration, notifications, tools or selection; optionally filter by --provider. Omit --topic for complete guidance."}
				}
				writeAPIError(w, err)
				return
			}
			entry, err := m.workspaceRoom(req.RoomIdentity)
			if err != nil {
				writeAPIError(w, err)
				return
			}
			if len(m.platformCatalog.Definitions()) > 0 {
				data = append([]byte(entry.platformSetupGuidance()), data...)
			}
			if len(data) > platforms.GuidanceLimit {
				writeAPIError(w, invalidField("topic", "guidance exceeds output limit; select a provider and topic"))
				return
			}
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			_, _ = w.Write(data)
			return
		}
		type connection struct {
			ID           string                    `json:"id"`
			Name         string                    `json:"name"`
			Provider     string                    `json:"provider"`
			Version      uint64                    `json:"version"`
			Account      platform.AccountIdentity  `json:"account"`
			Connected    bool                      `json:"connected"`
			Origin       string                    `json:"origin"`
			Username     string                    `json:"username,omitempty"`
			Capabilities *platformCapabilityResult `json:"capabilities,omitempty"`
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
			if m.hasAccountCapabilities(c.Provider) {
				p := m.platformCapabilityResultLocked(c)
				v.Capabilities = &p
			}
			if a, _, e := registry.ResolveAccessAccount(file, c); e == nil {
				v.Account, v.Connected = a.Identity, true
			}
			list = append(list, v)
		}
		base, err := json.Marshal(struct {
			Providers    []platforms.GuidanceView `json:"providers"`
			Platforms    []connection             `json:"platforms"`
			ScionEnabled bool                     `json:"scion_enabled"`
		}{m.platformGuidanceLocked(), list, m.platformEnabled("scion")})
		if err != nil {
			writeAPIError(w, err)
			return
		}
		var result map[string]json.RawMessage
		if json.Unmarshal(base, &result) != nil {
			writeAPIError(w, ErrInvalid)
			return
		}
		for provider := range m.connectionProviders {
			app := m.sourceConnectionApplication(provider)
			if app == nil {
				continue
			}
			env, err := m.sourceConnectionEnvironmentLocked(platformConnectOperation{Input: platformConnectInput{Provider: provider}, Source: RoomMessage{Author: Author{Kind: "human", ID: req.Caller.ID}}})
			if err != nil {
				writeAPIError(w, err)
				return
			}
			data, err := json.Marshal(app.Discovery(env))
			if err != nil {
				writeAPIError(w, err)
				return
			}
			var fields map[string]json.RawMessage
			if json.Unmarshal(data, &fields) != nil || len(fields) != len(app.DiscoveryKeys) {
				writeAPIError(w, ErrInvalid)
				return
			}
			for _, key := range app.DiscoveryKeys {
				if value, ok := fields[key]; ok {
					if _, conflict := result[key]; conflict {
						writeAPIError(w, ErrInvalid)
						return
					}
					result[key] = value
				} else {
					writeAPIError(w, ErrInvalid)
					return
				}
			}
		}
		_ = json.NewEncoder(w).Encode(result)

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
	if op.Schema == loginConnectSchema {
		pending := m.cancelPlatformCallsLocked(func(c *platformCall) bool { return c.operationID == op.ID })
		if err := m.settlePlatformCallsLocked(pending); err != nil {
			return op, err
		}
		current, err := m.readPlatformConnectLocked(op.ID)
		if err != nil || connectTerminal(current.Status) {
			return current, err
		}
		return m.reconcileLoginLocked(current, "cancelled")
	}
	if m.sourceConnectionApplication(op.Input.Provider) != nil {
		return m.cancelSourceConnectLocked(op)
	}
	if m.platformCatalog.ProfileAuthorization(op.Input.Provider) != nil {
		return m.cancelProfileConnectLocked(ctx, op)
	}
	if m.connectionProviders[op.Input.Provider].Authorization != nil && op.Native != nil {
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
