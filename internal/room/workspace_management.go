package room

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-aie/teamx/internal/platform/notification"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

var errWorkspaceOperationNotFound = errors.New("workspace operation not recorded")

// Workspace management uses the catalog epoch: it must remain addressable while
// the per-room service is closed, including after an interrupted config commit.
type workspaceApplyRequest struct {
	connection      *projectPlatformResolution
	PlatformVersion uint64 `json:"platform_version,omitempty"`
	ServiceEpoch    string `json:"service_epoch"`
	RoomIdentity
	Caller              Caller          `json:"caller"`
	OperationID         string          `json:"operation_id"`
	ReplacesOperationID string          `json:"replaces_operation_id,omitempty"`
	ExpectedVersion     uint64          `json:"expected_version"`
	Target              workspaceConfig `json:"target"`
}

type notificationWorkspaceSourceOffer struct {
	notification.SourceID
	notificationWorkspaceOffer
}

type workspaceResponse struct {
	WorkspaceOffers     []notificationWorkspaceSourceOffer `json:"notification_workspace_offers,omitempty"`
	ScionWorkspaceOffer *notificationWorkspaceOffer        `json:"scion_workspace_offer,omitempty"`
	ManagedRepositories bool                               `json:"managed_repositories"`
	RepositoryKinds     []string                           `json:"repository_kinds"`
	RoomIdentity
	Scheduling       schedulingMode                   `json:"scheduling"`
	Workspace        *workspaceConfig                 `json:"workspace"`
	Suggestions      *workspaceConfig                 `json:"suggestions,omitempty"`
	Version          uint64                           `json:"workspace_version"`
	Members          []workspaceMemberDirectoryStatus `json:"members"`
	DirectoryError   string                           `json:"directory_error,omitempty"`
	CredentialStatus string                           `json:"credential_status"`
	CanRevise        bool                             `json:"can_revise"`
	Operation        *workspaceOperation              `json:"operation,omitempty"`
	Observation      *ServiceInfo                     `json:"observation,omitempty"`
	Active           *ServiceInfo                     `json:"active,omitempty"`
}

func (m *roomManager) workspaceStatus(id RoomIdentity, operationID string) (workspaceResponse, error) {
	entry, err := m.workspaceRoom(id)
	if err != nil || entry.Status != "ready" {
		return workspaceResponse{}, ErrIdentity
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return workspaceResponse{}, err
	}
	mode, err := saved.Scheduling.effective()
	if err != nil {
		return workspaceResponse{}, err
	}
	kinds := m.workspaceRepositoryKinds()
	result := workspaceResponse{ManagedRepositories: len(kinds) != 0, RepositoryKinds: kinds, RoomIdentity: id, Scheduling: mode, Workspace: saved.Workspace, Version: saved.WorkspaceVersion, CredentialStatus: "missing"}
	for _, source := range m.platformCatalog.NotificationWorkspaceSources() {
		if offer := m.notificationWorkspaceOfferLocked(id, source); offer != nil {
			result.WorkspaceOffers = append(result.WorkspaceOffers, notificationWorkspaceSourceOffer{source, *offer})
		}
	}
	// Bounded compatibility projection for the existing Scion JSON key.
	legacySource, _ := m.platformCatalog.NotificationWorkspaceSource("scion")
	result.ScionWorkspaceOffer = m.notificationWorkspaceOfferLocked(id, legacySource)
	if _, err := m.normalizeWorkspaceDirectories(saved, *saved.Workspace, true); err != nil {
		var directory workspaceDirectoryError
		if errors.As(err, &directory) {
			result.DirectoryError = string(directory)
		} else {
			result.DirectoryError = "directory_unavailable"
		}
	}
	// Suggestions are display-only; they never alter this Room's saved config.
	if team, ok := m.teams[saved.TeamID]; ok && team.Workspace != nil && m.checkWorkspaceRepository(team.Workspace) == nil {
		suggestion, err := normalizeWorkspace(*team.Workspace, true, m.platformCatalog)
		if err == nil {
			result.Suggestions = &suggestion
		}
	}
	for _, member := range saved.Members {
		resolved := resolveMemberWorkspace(m.roomDir(id.RoomID), *saved.Workspace, member)
		result.Members = append(result.Members, workspaceMemberDirectoryStatus{workspaceMemberPathRecord: workspaceMemberPathRecord{member.AgentID, member.MembershipID, member.Workspace}, DefaultDirectory: resolved.DefaultDirectory, EffectiveDirectory: resolved.Directory, DirectorySource: resolved.Source})
	}
	if saved.Workspace != nil && saved.Workspace.Binding != nil {
		b := saved.Workspace.Binding
		if b.PlatformID != "" {
			if _, err := m.resolveWorkspacePlatformLocked(id, *saved.Workspace); err == nil {
				result.CredentialStatus = "configured"
			}

		}
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == id && (operationID == "" || op.OperationID == operationID) {
			copy := workspaceOperationView(op)
			result.Operation = &copy
			result.CanRevise = op.revisable() && !m.roomBusyLocked(id) && equalWorkspaceRoomConfig(saved, *op.PreviousConfig)
			if !copy.finished() && copy.SourceEpoch != "" {
				result.Observation = &ServiceInfo{RoomIdentity: id, ServiceEpoch: copy.SourceEpoch}
			}
		}
	}
	if operationID != "" && result.Operation == nil {
		return workspaceResponse{}, errWorkspaceOperationNotFound
	}
	if svc, _ := m.runtimeServiceLocked(id); svc != nil && !svc.closing.Load() && !m.roomBusyLocked(id) {
		info := svc.info
		result.Active = &info
	}
	return result, nil
}

func (m *roomManager) serveWorkspace(w http.ResponseWriter, r *http.Request) {
	// Project access is checked outside the manager lock, before reserving an
	// operation or changing any frozen resource. Duplicate IDs remain receipts.
	var req workspaceApplyRequest
	if r.URL.Path == "/v1/workspace/apply" && r.Method == http.MethodPost {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			writeAPIError(w, ErrRequest)
			return
		}
		if err := m.prepareWorkspacePlatform(r.Context(), &req); err != nil {
			writeAPIError(w, err)
			return
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.store.check(false); err != nil {
		writeAPIError(w, err)
		return
	}
	if r.URL.Path == "/v1/workspace" {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		if q.Get("service_epoch") != m.epoch || !validText(q.Get("caller_id")) {
			writeAPIError(w, ErrIdentity)
			return
		}
		result, err := m.workspaceStatus(RoomIdentity{RoomID: q.Get("room_id"), RoomInstance: q.Get("room_instance")}, q.Get("operation_id"))
		if errors.Is(err, errWorkspaceOperationNotFound) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(apiError{Code: "operation_not_found", Error: err.Error()})
			return
		}
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(result)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if r.URL.Path != "/v1/workspace/apply" && (dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF) {
		writeAPIError(w, ErrRequest)
		return
	}
	if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	var err error
	var op workspaceOperation
	if r.URL.Path == "/v1/workspace/retry" {
		if req.ExpectedVersion != 0 || req.ReplacesOperationID != "" || !reflect.DeepEqual(req.Target, workspaceConfig{}) {
			writeAPIError(w, ErrRequest)
			return
		}
		op, err = m.retryWorkspace(req.RoomIdentity, req.OperationID)
	} else {
		op, err = m.startWorkspaceApply(req)
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(workspaceOperationView(op))
}

// Called under the catalog mutex. Identity is checked before receiving a new
// credential into storage; duplicate requests never overwrite its first value.
func (m *roomManager) startWorkspaceApply(req workspaceApplyRequest) (workspaceOperation, error) {
	if err := m.checkWorkspaceRepository(&req.Target); err != nil {
		return workspaceOperation{}, err
	}
	checkedAt := time.Now()
	if m.closing {
		return workspaceOperation{}, ErrClosing
	}
	if !validRestartID(req.OperationID) {
		return workspaceOperation{}, ErrRequest
	}
	if err := m.store.check(false); err != nil {
		return workspaceOperation{}, err
	}
	input := req.Target

	canonical, err := normalizeWorkspace(input, true, m.platformCatalog)
	if err != nil {
		return workspaceOperation{}, err
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.OperationID == req.OperationID {
			if op.RoomIdentity != req.RoomIdentity || op.ReplacesOperationID != req.ReplacesOperationID || op.PreviousVersion != req.ExpectedVersion || op.RequestTarget == nil || !equalWorkspace(*op.RequestTarget, canonical) {
				return workspaceOperation{}, ErrConflict
			}
			return cloneWorkspaceOperation(op), nil
		}
	}
	if err := m.store.check(true); err != nil {
		return workspaceOperation{}, err
	}
	if m.roomBusyLocked(req.RoomIdentity) || m.pendingModelChangeLocked(req.RoomIdentity) || m.pendingComputerChangeLocked(req.RoomIdentity) {
		return workspaceOperation{}, ErrBusy
	}
	if len(m.index.WorkspaceOperations) >= maxWorkspaceOperations {
		return workspaceOperation{}, ErrCapacity
	}
	var replacement *workspaceOperation
	for _, pending := range m.index.WorkspaceOperations {
		if pending.OperationID == req.ReplacesOperationID && req.ReplacesOperationID != "" {
			if pending.RoomIdentity != req.RoomIdentity || !pending.revisable() {
				return workspaceOperation{}, ErrConflict
			}
			copy := pending
			replacement = &copy
		}
	}
	if req.ReplacesOperationID != "" && replacement == nil {
		return workspaceOperation{}, ErrConflict
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)

	for _, pending := range m.index.WorkspaceOperations {
		if pending.RoomIdentity == req.RoomIdentity && !pending.finished() && pending.OperationID != req.ReplacesOperationID {
			return workspaceOperation{}, ErrBusy
		}
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil {
		return workspaceOperation{}, err
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return workspaceOperation{}, err
	}
	if saved.Collaboration != nil {
		if canonical.Repository != nil {
			d := collaborationToolDefinition(saved.Collaboration.Definition)
			b := canonical.Binding
			if b == nil || b.Provider != d.Root.Provider || b.URL != d.Root.Instance || b.Project != d.Root.Scope || b.PlatformID != d.PlatformID {
				return workspaceOperation{}, ErrConflict
			}
		}
		j, err := m.loadCollaborationJournal(saved.RoomIdentity)
		if err != nil {
			return workspaceOperation{}, err
		}
		if j.Pending != nil || slices.ContainsFunc(saved.Members, func(v managedMember) bool { return v.Participation == ParticipationWorker }) {
			return workspaceOperation{}, ErrConflict
		}
	}
	if err := validateMemberDirectories(input, saved.Members); err != nil {
		return workspaceOperation{}, err
	}
	if saved.WorkspaceVersion != req.ExpectedVersion || req.ExpectedVersion == ^uint64(0) {
		return workspaceOperation{}, ErrConflict
	}
	if replacement != nil && (replacement.PreviousVersion != saved.WorkspaceVersion || !equalWorkspaceRoomConfig(saved, *replacement.PreviousConfig)) {
		return workspaceOperation{}, ErrConflict
	}
	directoryOnly := saved.Workspace != nil && sameManagedWorkspace(*saved.Workspace, canonical)
	if !directoryOnly && saved.Workspace != nil && !maps.Equal(saved.Workspace.MemberDirectories, canonical.MemberDirectories) {
		return workspaceOperation{}, ErrRequest
	}
	if svc != nil && svc.closing.Load() {
		if !directoryOnly || !svc.store.directoryReleased() {
			return workspaceOperation{}, ErrBusy
		}
		svc = nil
	}
	if svc == nil && saved.Collaboration == nil && replacement == nil && !directoryOnly {
		return workspaceOperation{}, ErrIdentity
	}
	if svc == nil && (directoryOnly || saved.Collaboration != nil) {
		if err := m.checkClosedWorkspaceSettledLocked(entry); err != nil {
			return workspaceOperation{}, err
		}
	}
	target := canonical
	if !directoryOnly {
		target, err = m.workspacePlatformTargetLocked(canonical, req.connection)
		if err != nil {
			return workspaceOperation{}, err
		}
	}
	target, err = m.normalizeWorkspaceDirectories(saved, target, false)
	if err != nil {
		return workspaceOperation{}, err
	}
	if directoryOnly && equalWorkspace(*saved.Workspace, target) && replacement == nil {
		return workspaceOperation{RoomIdentity: req.RoomIdentity, OperationID: req.OperationID, Target: target, PreviousVersion: saved.WorkspaceVersion, TargetVersion: saved.WorkspaceVersion, Unchanged: true}, nil
	}
	// First repository binding always gets a stable, fresh managed root. The
	// submitted root may be omitted or equal the currently displayed plain root.
	freshRepository := target.Repository != nil && (saved.Workspace == nil || saved.Workspace.Repository == nil)
	if freshRepository {
		if req.Target.Root != "" && (saved.Workspace == nil || canonical.Root != saved.Workspace.Root) {
			return workspaceOperation{}, ErrRequest
		}
		target.Root = "workspaces/repos/" + req.OperationID
	}
	if saved.Workspace != nil && saved.Workspace.Repository != nil {
		old := saved.Workspace
		if target.Repository == nil || *target.Repository != *old.Repository || target.Root != old.Root {
			return workspaceOperation{}, ErrConflict
		}
		if old.Binding != nil && (target.Binding == nil || old.Binding.Provider != target.Binding.Provider || old.Binding.URL != target.Binding.URL || old.Binding.Project != target.Binding.Project) {
			return workspaceOperation{}, ErrConflict
		}
	}
	// Validate all target paths before writing a credential or reserving work.
	for _, member := range saved.Members {
		path := workspaceMemberPath(target, member.MembershipID)
		if err := checkWorkspaceDirectory(m.roomDir(req.RoomID), path); err != nil {
			return workspaceOperation{}, err
		}
		for _, old := range saved.Members {
			if (freshRepository || old.MembershipID != member.MembershipID) && workspacePathsOverlap(path, old.Workspace) {
				return workspaceOperation{}, ErrRequest
			}
		}
	}
	target, err = normalizeWorkspace(target, false, m.platformCatalog)
	if err != nil {
		return workspaceOperation{}, err
	}
	if saved.Workspace != nil && equalWorkspace(*saved.Workspace, target) && replacement == nil {
		return workspaceOperation{RoomIdentity: req.RoomIdentity, OperationID: req.OperationID, Target: target, PreviousVersion: saved.WorkspaceVersion, TargetVersion: saved.WorkspaceVersion, Unchanged: true}, nil
	}
	now := time.Now().UTC()
	previousData, _ := json.Marshal(saved)
	var previous managedRoomConfig
	_ = json.Unmarshal(previousData, &previous)
	sourceEpoch := ""
	if replacement != nil {
		sourceEpoch = replacement.SourceEpoch
	} else if svc != nil {
		sourceEpoch = svc.info.ServiceEpoch
	} else if saved.Collaboration != nil {
		sourceEpoch = m.epoch
	}
	op := workspaceOperation{Timings: map[string]int64{"local_checks": time.Since(checkedAt).Milliseconds()}, PreviousConfig: &previous, SourceEpoch: sourceEpoch, RoomIdentity: req.RoomIdentity, OperationID: req.OperationID, ReplacesOperationID: req.ReplacesOperationID, PreviousVersion: req.ExpectedVersion, TargetVersion: req.ExpectedVersion + 1, Target: target, RequestTarget: &canonical, Status: "running", Phase: "waiting", CreatedAt: now, UpdatedAt: now}
	for _, member := range saved.Members {
		op.Members = append(op.Members, workspaceMemberPathRecord{member.AgentID, member.MembershipID, workspaceMemberPath(target, member.MembershipID)})
	}
	if m.config.directoryClaims != nil {
		if err := m.config.directoryClaims.reserve(m.config.access.space.SpaceID, op.RoomIdentity, op.Target.MemberDirectories); err != nil {
			return workspaceOperation{}, err
		}
	}
	if err := m.saveWorkspaceOperationLocked(op); err != nil {
		return workspaceOperation{}, err
	}
	m.launchWorkspace(op)
	return cloneWorkspaceOperation(op), nil
}

func (m *roomManager) retryWorkspace(id RoomIdentity, operationID string) (workspaceOperation, error) {
	if m.closing {
		return workspaceOperation{}, ErrClosing
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.OperationID != operationID {
			continue
		}
		if op.RoomIdentity != id {
			return workspaceOperation{}, ErrIdentity
		}
		if err := m.checkWorkspaceRepository(&op.Target); err != nil {
			return workspaceOperation{}, err
		}
		if op.Status != "failed" {
			return cloneWorkspaceOperation(op), nil
		}
		if m.roomBusyLocked(id) {
			return workspaceOperation{}, ErrBusy
		}
		if op.RequestTarget == nil {
			return workspaceOperation{}, ErrRequest
		}
		if op.Preparation != nil {
			if !m.preparationSettled(op.Preparation) {
				return workspaceOperation{}, ErrBusy
			}
			if err := m.cleanRecoveredPreparation(op.Preparation); err != nil {
				return workspaceOperation{}, err
			}
			op.Preparation = nil
		}
		// A retry is an explicit recovery request for this frozen target. Reconcile
		// files before advancing; no blind replay across an uncertain config commit.
		entry, err := m.workspaceRoom(id)
		if err != nil {
			return workspaceOperation{}, err
		}
		saved, err := m.readWorkspaceRoomConfig(entry)
		if err != nil {
			return workspaceOperation{}, err
		}
		if saved.WorkspaceVersion == op.TargetVersion {
			if op.PreparedConfig == nil || !equalWorkspaceRoomConfig(saved, *op.PreparedConfig) {
				return workspaceOperation{}, ErrConflict
			}
		} else if saved.WorkspaceVersion != op.PreviousVersion || op.ConfigCommitted || op.PreviousConfig == nil || !equalWorkspaceRoomConfig(saved, *op.PreviousConfig) {
			return workspaceOperation{}, ErrConflict
		}
		op.Status, op.ErrorCode, op.UpdatedAt = "running", "", time.Now().UTC()
		if err := m.saveWorkspaceOperationLocked(op); err != nil {
			return workspaceOperation{}, err
		}
		m.launchWorkspace(op)
		return cloneWorkspaceOperation(op), nil
	}
	return workspaceOperation{}, ErrIdentity
}

func (m *roomManager) launchWorkspace(op workspaceOperation) {
	rt := m.reserveRuntimeLocked(op.RoomIdentity)
	m.cancelPlatformCallsLocked(func(c *platformCall) bool { return c.owner == op.RoomIdentity })
	// Establish the execution boundary before returning the receipt. close drains
	// requests already admitted and joins all member/Session/tool ownership.
	if rt.service != nil {
		rt.service.beginClosing()
	}
	go m.runWorkspace(op, rt)
}

func (m *roomManager) runWorkspace(op workspaceOperation, rt *roomRuntime) {
	phaseStarted := time.Now()
	recordTiming := func() {
		if op.Timings == nil {
			op.Timings = map[string]int64{}
		}
		op.Timings[op.Phase] += time.Since(phaseStarted).Milliseconds()
		phaseStarted = time.Now()
	}
	code := "cleanup_failed"
	var runErr, executionErr error
	defer func() {
		if runErr != nil {
			recordTiming()
			if op.Phase == "completed" {
				op.Phase = "sessions"
			}
			op.Status, op.ErrorCode, op.UpdatedAt = "failed", code, time.Now().UTC()
			if op.Preparation != nil {
				op.ErrorCode = "cleanup_failed"
			}
			if errors.Is(runErr, ErrCommitUnknown) {
				op.ErrorCode = "commit_unknown"
			}
			if err := m.saveWorkspaceOperation(op); err != nil {
				m.mu.Lock()
				for i := range m.index.WorkspaceOperations {
					if m.index.WorkspaceOperations[i].OperationID == op.OperationID {
						m.index.WorkspaceOperations[i] = cloneWorkspaceOperation(op)
					}
				}
				m.mu.Unlock()
			}
		}
		m.mu.Lock()
		m.finishRuntimeLocked(rt, errors.Join(runErr, executionErr))
		m.notifications.EnsureRoomLocked(op.RoomIdentity)
		m.mu.Unlock()
	}()
	if err := m.checkWorkspaceRepository(&op.Target); err != nil {
		runErr = err
		code = "capability_unavailable"
		return
	}
	queryCtx, queryCancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
	runErr = m.stopRoomGrants(queryCtx, op.RoomIdentity)
	if runErr == nil {
		runErr = m.waitPlatformCalls(queryCtx, &op.RoomIdentity)
	}
	queryCancel()
	if runErr != nil {
		return
	}
	advance := func(phase string) error {
		recordTiming()
		op.Phase, op.UpdatedAt = phase, time.Now().UTC()
		return m.saveWorkspaceOperation(op)
	}
	tracked := context.WithValue(rt.operationContext, preparationTrackerKey{}, preparationTracker(func(p workspacePreparationProcess) error {
		if p.Phase == "settled" {
			op.Preparation = nil
		} else {
			op.Preparation = &p
		}
		op.UpdatedAt = time.Now().UTC()
		return m.saveWorkspaceOperation(op)
	}))
	m.mu.Lock()
	old, _ := m.runtimeServiceLocked(op.RoomIdentity)
	m.mu.Unlock()
	if old != nil {
		ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		err := old.close(ctx)
		cancel()
		if err != nil {
			runErr = err
			return
		}
		m.mu.Lock()
		m.setRuntimeServiceLocked(op.RoomIdentity, nil)
		m.mu.Unlock()
	}
	if err := m.checkRoomSettled(op.RoomID); err != nil {
		runErr = err
		return
	}
	if err := m.pausePendingWorkspaceTurns(op.RoomIdentity); err != nil {
		runErr = err
		return
	}
	m.mu.Lock()
	entry, err := m.workspaceRoom(op.RoomIdentity)
	var saved managedRoomConfig
	if err == nil {
		saved, err = m.readWorkspaceRoomConfig(entry)
	}
	m.mu.Unlock()
	if err != nil {
		runErr = err
		return
	}
	if saved.WorkspaceVersion == op.PreviousVersion && (op.PreviousConfig == nil || !equalWorkspaceRoomConfig(saved, *op.PreviousConfig)) {
		runErr = ErrConflict
		return
	}
	if workspaceOperationPhase(op.Phase) <= workspaceOperationPhase("preparing") {
		code = "preparation_failed"
		if err := advance("preparing"); err != nil {
			runErr = err
			return
		}
		saved.Workspace, saved.WorkspaceVersion = &op.Target, op.TargetVersion
		for i := range saved.Members {
			saved.Members[i].Workspace = op.Members[i].Workspace
		}
		prepared := preparedWorkspaces{}
		var err error
		if directoryOnlyOperation(op) {
			err = m.validateEffectiveWorkspace(saved)
		} else {
			prepared, err = m.ensureWorkspaces(tracked, saved, true)
		}
		if err != nil {
			runErr = err
			return
		}
		for i := range saved.Members {
			member := &saved.Members[i]
			if len(prepared.ToolEnv) > 0 {
				member.ToolEnv = cloneToolEnv(member.ToolEnv)
				for key, value := range prepared.ToolEnv {
					member.ToolEnv[key] = value
				}
			}
			if prepared.Instructions != "" && !strings.Contains(member.Instructions, prepared.Instructions) {
				member.Instructions += "\n\n" + prepared.Instructions
			}
		}
		sessionStore, err := openStoreWithCatalog(m.roomDir(op.RoomID), op.RoomID, nil, m.platformCatalog)
		if err != nil {
			runErr = err
			return
		}
		op.RotateMembers = nil
		op.RetainedSessions = nil
		for i, member := range op.Members {
			id := MemberIdentity{RoomIdentity: op.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
			opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(sessionStore.dir, "agents", id.MembershipID, "session.json")}
			ref, exists, err := storedSessionBackend(sessionStore).reference(opts)
			if err != nil {
				runErr = err
				break
			}
			if (exists || ref.Pending) && (!directoryOnlyOperation(op) || memberWorkspaceExecutionChanged(m.roomDir(op.RoomID), *op.PreviousConfig, saved, i)) {
				op.RotateMembers = append(op.RotateMembers, member.MembershipID)
			} else if exists || ref.Pending {
				if op.RetainedSessions == nil {
					op.RetainedSessions = map[string]sessionReference{}
				}
				op.RetainedSessions[member.MembershipID] = ref
			}
		}
		runErr = errors.Join(runErr, sessionStore.Close())
		if runErr != nil {
			return
		}
		op.PreparedConfig = &saved
		if err := advance("committing"); err != nil {
			runErr = err
			return
		}
	}
	code = "commit_unknown"
	if op.PreparedConfig == nil {
		runErr = ErrInvalid
		return
	}
	if saved.WorkspaceVersion != op.PreviousVersion && !equalWorkspaceRoomConfig(saved, *op.PreparedConfig) {
		runErr = ErrConflict
		return
	}
	// Recovery of an already prepared target uses only local checks, with no
	// second clone or platform query. Any changed/missing target remains blocked.
	verifiedAt := time.Now()
	if directoryOnlyOperation(op) {
		runErr = m.validateEffectiveWorkspace(*op.PreparedConfig)
	} else {
		_, runErr = m.ensureWorkspaces(tracked, *op.PreparedConfig, false)
	}
	if runErr != nil {
		return
	}
	op.Timings["target_check"] += time.Since(verifiedAt).Milliseconds()
	phaseStarted = time.Now()
	// The operation's complete target precedes the first cross-file commit.
	if !op.ConfigCommitted {
		m.mu.Lock()
		runErr = m.store.save(filepath.Join(m.roomDir(op.RoomID), "room-config.json"), *op.PreparedConfig, maxPrivateFileBytes)
		m.mu.Unlock()
		if runErr != nil {
			return
		}
		op.ConfigCommitted = true
		if err := advance("sessions"); err != nil {
			runErr = err
			return
		}
	}
	code = "session_failed"
	store, err := openStoreWithCatalog(m.roomDir(op.RoomID), op.RoomID, nil, m.platformCatalog)
	if err != nil {
		runErr = err
		return
	}
	for memberPosition, member := range op.Members {
		updated := false
		for _, id := range op.SessionsUpdated {
			updated = updated || id == member.MembershipID
		}

		id := MemberIdentity{RoomIdentity: op.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
		requiresRotation := false
		for _, membership := range op.RotateMembers {
			requiresRotation = requiresRotation || membership == member.MembershipID
		}
		var sessionErr error
		if directoryOnlyOperation(op) && !requiresRotation && !memberWorkspaceExecutionChanged(m.roomDir(op.RoomID), *op.PreviousConfig, *op.PreparedConfig, memberPosition) {
			sessionErr = verifyUnchangedWorkspaceSession(store, id, op)
		} else {
			sessionErr = m.reconcileWorkspaceSession(store, id, op.OperationID, requiresRotation, updated)
		}
		if sessionErr != nil {
			runErr = sessionErr
			break
		}
		if updated {
			continue
		}
		op.SessionsUpdated = append(op.SessionsUpdated, member.MembershipID)
		op.UpdatedAt = time.Now().UTC()
		if err := m.saveWorkspaceOperation(op); err != nil {
			runErr = err
			break
		}
	}
	runErr = errors.Join(runErr, store.Close())
	if runErr != nil {
		return
	}
	// Collaboration preparation commits the existing Workspace operation without
	// assembling a model. Membership transactions remain its only roster writer.
	if op.PreparedConfig.Collaboration != nil {
		op.Status = "completed"
		if err := advance("completed"); err != nil {
			runErr = err
		}
		return
	}
	// Assemble while the operation still blocks all external mutations.
	config, err := m.workspaceActivationConfig(op.RoomIdentity, op.OperationID)
	if err != nil {
		runErr = err
		return
	}
	svc, err := m.factory(m.roomDir(op.RoomID), op.RoomID, config)
	if err != nil {
		runErr = err
		return
	}
	svc.settleTools = func(ctx context.Context) error { return m.waitPlatformCalls(ctx, &op.RoomIdentity) }
	m.bindPlatformReferences(svc)
	m.mu.Lock()
	m.setRuntimeServiceLocked(op.RoomIdentity, svc)
	if m.closing {
		svc.freeze()
		runErr = ErrClosing
	} else {
		rt.resuming = true
	}
	m.mu.Unlock()
	if runErr != nil {
		ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		runErr = errors.Join(runErr, svc.close(ctx))
		cancel()
		return
	}
	if svc.info.RoomIdentity != op.RoomIdentity {
		runErr = ErrIdentity
		ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		_ = svc.close(ctx)
		cancel()
		return
	}
	op.Status = "completed"
	if err := advance("completed"); err != nil {
		runErr = err
		op.Status, op.Phase = "running", "sessions"
	}
	if runErr == nil {
		// Configuration and all references are committed. A later scheduling error
		// is an execution diagnostic, never authorization to replay this operation.
		if err := svc.resumeMembers(context.Background()); err != nil {
			executionErr = err
			ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
			svc.beginClosing()
			executionErr = errors.Join(executionErr, m.waitPlatformCalls(ctx, &op.RoomIdentity), svc.close(ctx))
			cancel()
			m.mu.Lock()
			next := m.copyIndex()
			for i := range next.Rooms {
				if next.Rooms[i].RoomIdentity == op.RoomIdentity {
					next.Rooms[i].Error = "workspace applied; member scheduling failed; inspect execution before activating"
				}
			}
			_ = m.saveIndex(next)
			m.mu.Unlock()
		}
	}
	// A runtime opening failure must retain a blocking operation, not a completed
	// receipt permitting partial member execution. Persist before releasing owner.
	if runErr != nil {
		ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
		svc.beginClosing()
		runErr = errors.Join(runErr, m.waitPlatformCalls(ctx, &op.RoomIdentity), svc.close(ctx))
		cancel()
	}
}

func cloneToolEnv(input map[string]string) map[string]string {
	result := make(map[string]string, len(input))
	for k, v := range input {
		result[k] = v
	}
	return result
}

// Stable generation names make interrupted reference writes reconcilable. A
// member that has never opened a Session receives no synthetic rotation.
func (m *roomManager) updateWorkspaceSession(store *Store, id MemberIdentity, operationID string) error {
	opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(store.dir, "agents", id.MembershipID, "session.json")}
	b := storedSessionBackend(store)
	ref, exists, err := b.reference(opts)
	if err != nil {
		return err
	}
	if !exists && !ref.Pending {
		return nil
	}
	state, err := store.loadScheduling(id)
	if errors.Is(err, os.ErrNotExist) {
		agent, loadErr := store.LoadAgent(id)
		if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
			return loadErr
		}
		state = memberScheduling{Version: formatVersion, MemberIdentity: id, Used: agent.TurnNumber}
		err = store.saveScheduling(state)
	}
	if err != nil {
		return err
	}
	r, err := store.loadRotation(id)
	if err != nil {
		return err
	}
	if r == nil || r.OperationID != operationID {
		if r != nil && r.Phase != "completed" {
			return ErrBusy
		}
		if ref.Directory == sessionGenerationForOperation(operationID) {
			return ErrConflict
		}
		r = &rotationRecord{Version: rotationVersion, MemberIdentity: id, OperationID: operationID, Reason: "workspace_apply", From: ref.Directory, To: "session.json.dsh-" + operationID, BaseUsed: state.Used, Phase: "prepared"}
		// Freeze the new cwd and model together before publishing a pending
		// generation. Retrying this rotation reuses its durable ModelTarget.
		r.ModelTarget, err = m.workspaceSessionModelTarget(store, id, r.To)
		if err != nil {
			return err
		}
		if err := store.saveRotation(*r); err != nil {
			return err
		}
	}
	if r.Reason != "workspace_apply" || r.To != sessionGenerationForOperation(operationID) {
		return ErrConflict
	}
	return reconcileRotation(store, opts, r, &state)
}

// A recorded progress bit never substitutes for checking the actual reference.
func (m *roomManager) reconcileWorkspaceSession(store *Store, id MemberIdentity, operationID string, rotate, updated bool) error {
	opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(store.dir, "agents", id.MembershipID, "session.json")}
	ref, exists, err := storedSessionBackend(store).reference(opts)
	if err != nil {
		return err
	}
	desired := sessionGenerationForOperation(operationID)
	if !rotate {
		if exists || ref.Pending {
			return ErrConflict
		}
		return nil
	}
	if ref.Directory == desired && ref.Pending {
		return m.updateWorkspaceSession(store, id, operationID)
	}
	if updated || !exists && !ref.Pending {
		return ErrConflict
	}
	return m.updateWorkspaceSession(store, id, operationID)
}

func (m *roomManager) workspaceSessionModelTarget(store *Store, id MemberIdentity, generation string) (*modelSessionSnapshot, error) {
	var saved managedRoomConfig
	if err := readSnapshot(filepath.Join(store.dir, "room-config.json"), &saved, maxPrivateFileBytes); err != nil {
		return nil, err
	}
	if saved.RoomIdentity != id.RoomIdentity || saved.Runtime == nil {
		return nil, ErrIdentity
	}
	if !saved.Runtime.ManagedModels {
		return nil, nil
	}
	if m.config.models == nil {
		return nil, ErrInvalid
	}
	for _, member := range saved.Members {
		if member.AgentID != id.AgentID || member.MembershipID != id.MembershipID {
			continue
		}
		if member.Runner.Kind == "codex" {
			return nil, nil
		}
		if member.ModelSelection == nil {
			return nil, ErrInvalid
		}
		profile := saved.Runtime.profile()
		profile.Workspace = resolveMemberWorkspace(store.dir, *saved.Workspace, member).Directory
		profile.Instructions = memberWorkspaceInstructions(*saved.Workspace, member, m.platformCatalog)
		profile.ToolEnv = cloneToolEnv(profile.ToolEnv)
		for key, value := range memberWorkspaceToolEnv(*saved.Workspace, member, m.platformCatalog) {
			profile.ToolEnv[key] = resolveTeamResource(store.dir, value)
		}
		target, err := m.config.models.target(id, *member.ModelSelection, member.ModelSelectionVersion, profile)
		if err != nil {
			return nil, err
		}
		target.Generation = generation
		return &target, target.validate(id)
	}
	return nil, ErrIdentity
}

// Public history stays observable while member execution and the old service
// are closed. This reads an atomic committed snapshot and has no write path.
func (m *roomManager) workspaceHistory(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/v1/read" || r.Method != http.MethodPost {
		return false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
	r.Body = io.NopCloser(strings.NewReader(string(data)))
	if err != nil {
		writeAPIError(w, ErrRequest)
		return true
	}
	var req apiRequest
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return true
	}
	m.mu.Lock()
	pending := false
	if req.ServiceEpoch == m.epoch {
		if _, err := m.workspaceRoom(req.RoomIdentity); err == nil {
			pending = true
		}
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == req.RoomIdentity && !op.finished() && op.SourceEpoch == req.ServiceEpoch {
			pending = true
			break
		}
	}
	m.mu.Unlock()
	if !pending {
		return false
	}
	if req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return true
	}
	state, err := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
	if err != nil {
		writeAPIError(w, err)
		return true
	}
	page, err := (&Room{state: state}).Read(nil, ReadMessages{RoomIdentity: req.RoomIdentity, Caller: req.Caller, Mode: req.Mode, Latest: req.Latest, After: req.After, SnapshotSeq: req.SnapshotSeq, Limit: req.Limit, Peek: req.Peek})
	if err != nil {
		writeAPIError(w, err)
		return true
	}
	_ = json.NewEncoder(w).Encode(page)
	return true
}

// Closing cancels active turns and revokes scheduler slots. Queued unread work
// also needs explicit continuation; otherwise an untouched member would replay
// the old request as soon as the newly assembled service restores enable intent.
func (m *roomManager) pausePendingWorkspaceTurns(owner RoomIdentity) error {
	store, err := openStoreWithCatalog(m.roomDir(owner.RoomID), owner.RoomID, nil, m.platformCatalog)
	if err != nil {
		return err
	}
	defer store.Close()
	state, err := store.LoadRoom()
	if err != nil {
		return err
	}
	if state.RoomIdentity != owner {
		return ErrIdentity
	}
	for _, member := range state.Members {
		id := MemberIdentity{RoomIdentity: owner, AgentID: member.AgentID, MembershipID: member.MembershipID}
		unread, _ := (&Room{state: state}).unread(member)
		agent, err := store.LoadAgent(id)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		unsafe := unread > 0 || agent.Turn != nil && agent.Turn.Status != "completed"
		if !unsafe {
			continue
		}
		intent, err := store.loadScheduling(id)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		intent.Enabled = false
		if err := store.saveScheduling(intent); err != nil {
			return err
		}
	}
	return nil
}
