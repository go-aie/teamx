package room

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func (m *roomManager) copyIndex() roomsIndex {
	next := m.index
	next.CollaborationDeletions = append([]collaborationDeletionRecord{}, m.index.CollaborationDeletions...)
	for i := range next.CollaborationDeletions {
		if a := next.CollaborationDeletions[i].Authorization; a != nil {
			copy := *a
			next.CollaborationDeletions[i].Authorization = &copy
		}
	}
	if next.DefaultAssistant != nil {
		record := *next.DefaultAssistant
		next.DefaultAssistant = &record
	}
	next.OwnedRooms = append([]RoomIdentity{}, next.OwnedRooms...)
	next.Opens = append([]roomOpen{}, next.Opens...)
	next.Shutdowns = append([]roomShutdown{}, next.Shutdowns...)
	next.Rooms = append([]roomIndexEntry{}, next.Rooms...)
	for i := range next.Rooms {
		next.Rooms[i].AgentNames = maps.Clone(next.Rooms[i].AgentNames)
	}
	next.WorkspaceOperations = make([]workspaceOperation, len(m.index.WorkspaceOperations))
	for i, op := range m.index.WorkspaceOperations {
		next.WorkspaceOperations[i] = cloneWorkspaceOperation(op)
	}
	return next
}

func (m *roomManager) checkWorkspacePreparationSettled(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomID == id && op.Preparation != nil && !m.preparationSettled(op.Preparation) {
			return fmt.Errorf("%w: workspace preparation settlement is unverified", ErrBusy)
		}
	}
	return nil
}

func (m *roomManager) checkRoomSettled(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, entry := range m.index.Rooms {
		if entry.RoomID == id {
			return m.checkClosedWorkspaceSettledLocked(entry)
		}
	}
	return ErrIdentity
}

// Requires catalog ownership. A missing service is never settlement evidence.
func (m *roomManager) checkClosedWorkspaceSettledLocked(entry roomIndexEntry) error {
	id, expected := entry.RoomID, entry.RoomIdentity
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == expected && op.Preparation != nil && !m.preparationSettled(op.Preparation) {
			return ErrBusy
		}
	}
	store, err := openStoreWithCatalog(m.roomDir(id), id, nil, m.platformCatalog)
	if err != nil {
		return fmt.Errorf("previous Room settlement: %w", err)
	}
	defer store.Close()
	state, err := store.LoadRoom()
	if err != nil {
		return err
	}
	if state.RoomIdentity != expected {
		return ErrIdentity
	}
	if entry.Selection.Group != nil || entry.Selection.MemberDevice != "" || state.hasRemoteMember() {
		c, err := m.readWorkspaceRoomConfig(entry)
		if err != nil {
			return err
		}
		if err := checkManagedSnapshotIdentity(c, state); err != nil {
			return err
		}
	}
	for _, member := range state.Members {
		identity := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
		opts := SessionOptions{MemberIdentity: identity, StatePath: filepath.Join(store.dir, "agents", member.MembershipID, "session.json")}
		rotation, err := store.loadRotation(identity)
		if err != nil {
			return err
		}
		if rotation != nil {
			scheduling, err := store.loadScheduling(identity)
			if err != nil {
				return err
			}
			if err := reconcileRotation(store, opts, rotation, &scheduling); err != nil {
				return fmt.Errorf("previous Room rotation: %w", err)
			}
		}
		ref, exists, err := storedSessionBackend(store).reference(opts)
		if err != nil {
			return err
		}
		if ref.Pending {
			continue
		} // A rotation commits only after old cleanup.
		if exists {
			dir := ref.Directory
			_, remote := savedFactory(filepath.Join(filepath.Dir(opts.StatePath), dir)).(remoteFactory)
			if member.Runner.Device != "" && !remote {
				return ErrIdentity
			}
			if remote && (m.workers != nil || member.Runner.Device != "") {
				if err := m.reconcileClosedWorker(opts, dir, member.Runner); err != nil {
					return fmt.Errorf("previous Room %s member %s remote settlement: %w", id, member.AgentID, err)
				}
			}
			if err := storedSessionBackend(store).checkReset(opts, dir); err != nil {
				return fmt.Errorf("previous Room %s member %s has no verified settlement: %w", id, member.AgentID, err)
			}
		} else {
			agent, err := store.LoadAgent(identity)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if agent.Turn != nil && !legacySessionAdmissionFailure(opts, agent) {
				return fmt.Errorf("%w: previous Room has a recorded turn without backend settlement", ErrInvalid)
			}
		}
	}
	return nil
}

// Assemble profiles exclusively from the frozen room configuration. Neither
// opening nor restart reads roles from the current team catalog.
func (m *roomManager) activationConfig(id RoomIdentity) (serviceConfig, error) {
	return m.workspaceActivationConfig(id, "")
}

func (m *roomManager) workspaceActivationConfig(id RoomIdentity, applying string, runs ...*collaboration.Runner) (serviceConfig, error) {
	var saved managedRoomConfig
	dir := m.roomDir(id.RoomID)
	if err := readSnapshot(filepath.Join(dir, "room-config.json"), &saved, maxPrivateFileBytes); err != nil {
		return serviceConfig{}, err
	}
	if saved.RoomIdentity != id {
		return serviceConfig{}, ErrIdentity
	}
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return serviceConfig{}, ErrClosing
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == id && !op.finished() && op.OperationID != applying {
			m.mu.Unlock()
			return serviceConfig{}, ErrBusy
		}
	}
	authorized := false
	authorizedOperationID := ""
	for _, op := range m.index.WorkspaceOperations {
		matches := op.PreparedConfig != nil && equalWorkspaceRoomConfig(saved, *op.PreparedConfig)
		if !matches && saved.Collaboration != nil && op.PreparedConfig != nil && op.Status == "completed" && m.validateCollaborationWorkspaceRoster(saved, op) == nil {
			// A completed Workspace receipt predates later managed member
			// transactions. The journal separately verifies every current worker's
			// frozen preset, identity, directory and preparation receipt below.
			historical := *op.PreparedConfig
			historical.Members = saved.Members
			matches = equalWorkspaceRoomConfig(saved, historical)
		}
		if op.RoomIdentity == id && (op.Status == "completed" || op.OperationID == applying && op.ConfigCommitted && len(op.SessionsUpdated) == len(op.Members)) && matches {
			authorized = true
			authorizedOperationID = op.OperationID
		}
	}
	var entry roomIndexEntry
	for _, e := range m.index.Rooms {
		if e.RoomIdentity == id {
			entry = e
			break
		}
	}
	m.mu.Unlock()
	if err := validateInitialization(entry, roomInitialization{Config: saved}, m.platformCatalog); err != nil {
		return serviceConfig{}, err
	}
	if err := m.validateRoomSnapshot(saved); err != nil {
		return serviceConfig{}, err
	}
	var records []collaborationMemberRecord
	if isCollaborationConfig(saved.Version) {
		if saved.Collaboration == nil {
			return serviceConfig{}, collaboration.ErrPrepared
		}
		d := saved.Collaboration.Definition
		if d.Root.Provider == "builtin" {
			v, err := m.builtinRoomVersion(id, d)
			if err != nil {
				return serviceConfig{}, err
			}
			scope, err := frozenBuiltinScope(context.Background(), m.taskSets.Facts(v, id).WithIntegration(d.Integration, collaboration.MaxTasks), d, taskapi.Scope{Root: d.Root})
			if err != nil {
				return serviceConfig{}, err
			}
			if err = collaboration.CheckCodeIntegration(d.Root, d.Integration, scope); err != nil {
				return serviceConfig{}, err
			}
		} else if _, ok := m.platformCatalog.TaskSource(d.Root.Provider); !ok {
			return serviceConfig{}, taskapi.ErrUnsupported
		}
		j, err := m.loadCollaborationJournal(id)
		if err != nil {
			return serviceConfig{}, err
		}
		if err := m.checkCollaborationJournal(entry, j); err != nil {
			return serviceConfig{}, err
		}
		records = j.Assignments
		if len(runs) != 1 || runs[0] == nil || j.Pending != nil {
			return serviceConfig{}, collaboration.ErrPrepared
		}
	}
	// Only a completed application (or its committed executor) authorizes a bound configuration.
	if saved.Workspace != nil && (saved.WorkspaceVersion > 1 || saved.Workspace.Repository != nil || saved.Workspace.Binding != nil) && !authorized {
		return serviceConfig{}, fmt.Errorf("%w: workspace configuration has no completed management operation", ErrRequest)
	}
	if err := m.validateEffectiveWorkspace(saved); err != nil {
		return serviceConfig{}, err
	}
	var base dshProfile
	if !entry.Selection.remoteOnly() {
		base = saved.Runtime.profile()
		base.environment = m.config.environment
		if err := base.checkCredentials(); err != nil {
			return serviceConfig{}, err
		}
	}
	if m.config.endpoint == "" || !filepath.IsAbs(m.config.cliPath) {
		return serviceConfig{}, fmt.Errorf("%w: member CLI environment unavailable", ErrRequest)
	}
	profiles := make(map[string]dshProfile, len(saved.Members))
	targets := make(map[string]modelSessionSnapshot)
	for i, member := range saved.Members {
		p := base
		p.Instructions = memberWorkspaceInstructions(*saved.Workspace, member, m.platformCatalog)
		p.Workspace = resolveMemberWorkspace(dir, *saved.Workspace, member).Directory
		if err := checkWorkspaceDirectory(dir, member.Workspace); err != nil {
			return serviceConfig{}, err
		}
		info, err := os.Stat(p.Workspace)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return serviceConfig{}, fmt.Errorf("member workspace: %w", err)
		}
		if info != nil && !info.IsDir() {
			return serviceConfig{}, fmt.Errorf("%w: member workspace is not a directory", ErrRequest)
		}
		if member.Runner.usesRoomPage() {
			profile := dshProfile{Workspace: p.Workspace, Instructions: member.Instructions}
			if member.Runner.Device == "" {
				profile = codexProfile(p.Workspace, member.Instructions)
			}
			if member.Runner.Device != "" {
				if m.config.access == nil || !m.config.unifiedInputs {
					return serviceConfig{}, ErrIdentity
				}
				profile.remote = m.remoteMemberFactory(member.Runner, MemberIdentity{RoomIdentity: id, AgentID: member.AgentID, MembershipID: member.MembershipID}, entry.Selection.deviceChoice(i))
			} else if x := saved.Collaboration; x != nil && x.remote() {
				profile.BinaryPath = ""
				for _, a := range records {
					if a.Worker.AgentID == member.AgentID && a.Worker.MembershipID == member.MembershipID && a.Phase == "prepared" && x.allowsDevice(a.targetKey()) {
						profile.remote = m.remoteFactoryFor(x, a.targetKey())
						break
					}
				}
				if profile.remote == nil {
					return serviceConfig{}, ErrIdentity
				}
			}
			if profile.remote != nil {
				profile.Model.ModelID = profile.remote.choice.effective().Model
			}
			profiles[member.Runner.Profile] = profile
			continue
		}
		p.ToolEnv = make(map[string]string)
		for k, v := range base.ToolEnv {
			p.ToolEnv[k] = v
		}
		for k, v := range memberWorkspaceToolEnv(*saved.Workspace, member, m.platformCatalog) {
			p.ToolEnv[k] = resolveTeamResource(dir, v)
		}
		if saved.Runtime.ManagedModels {
			if m.config.models == nil || member.ModelSelection == nil {
				return serviceConfig{}, ErrInvalid
			}
			target, err := m.config.models.target(MemberIdentity{RoomIdentity: id, AgentID: member.AgentID, MembershipID: member.MembershipID}, *member.ModelSelection, member.ModelSelectionVersion, p)
			// Existing generations always resume from their original execution fact,
			// including unverified imports and entries pending deletion.
			memberID := MemberIdentity{RoomIdentity: id, AgentID: member.AgentID, MembershipID: member.MembershipID}
			opts := SessionOptions{MemberIdentity: memberID, StatePath: filepath.Join(dir, "agents", member.MembershipID, "session.json")}
			if ref, _, refErr := readSessionReference(opts.StatePath, memberID); refErr == nil && ref.Directory != "" {
				if frozen, loadErr := readModelSessionSnapshot(filepath.Join(filepath.Dir(opts.StatePath), ref.Directory+".model.json"), memberID, ref.Directory); loadErr == nil && (!ref.Pending || !frozen.Legacy) {
					target, err = frozen, nil
				}
			}
			if err != nil {
				p.Model = launcherCheckModel()
				if entry, resolveErr := m.config.models.catalog().resolve(*member.ModelSelection); resolveErr == nil {
					p.Model = entry.materialize()
				}
				p.modelError = errors.New("模型尚未验证或凭据不可用，请在设置中验证并修复。")
				if p.Model.AutoProfile != "" || errors.Is(err, errModelExecutionUnavailable) {
					p.modelError = errors.New(modelChangeError(err))
				}
			} else {
				targets[member.Runner.Profile] = target
				p = target.Profile
			}
		}
		// Check the actual generation's launcher. Keep its target and history
		// available even when only the other members can run.
		if checkManagedLauncher(p) != nil {
			p.modelError = errMissingDSH
		}
		profiles[member.Runner.Profile] = p
	}
	config := m.config
	config.bindTaskPlan = m.bindTaskPlan
	config.isTaskRepository = m.isTaskRepository
	config.collaborationLead = MemberIdentity{}
	if saved.Collaboration != nil {
		config.collaborationLead = saved.Collaboration.Definition.Lead
	}
	if len(runs) == 1 {
		config.collaborationRun = runs[0]
	}
	config.platformCatalog = m.platformCatalog
	config.calendars = m.calendars
	config.platformIdentities = m.platformHumanIdentities
	config.platformGuidance = m.platformGuidanceSnapshot
	config.checkWorkspace = func(profile string) error {
		for _, member := range saved.Members {
			if member.Runner.Profile == profile {
				if saved.Workspace.MemberDirectories[member.MembershipID] == "" {
					return checkWorkspaceDirectory(dir, member.Workspace)
				}
				return m.validateEffectiveWorkspace(saved)
			}
		}
		return ErrIdentity
	}
	config.inputAdapters = m.notificationAdapters
	config.inputCapabilities = m.platformCatalog.NotificationCapabilities
	config.updates = m.updates
	config.agentNames = m.agentNames
	config.scheduling, _ = saved.Scheduling.effective() // validated before assembling profiles
	config.settings = m.settings
	config.modelTargets = targets
	config.workspaceOperationID = authorizedOperationID
	config.maxTurns, config.dshProfiles = saved.SessionMaxTurns, profiles
	config.persistentScheduling = true
	return config, nil
}

var errMissingDSH = errors.New("内置 DSH 不可用，请恢复原运行环境后重启服务。")

// Check local prerequisites without contacting the model or opening DSH.
func checkManagedRuntimeAvailability(profile dshProfile) error {
	if err := profile.checkCredentials(); err != nil {
		return err
	}
	return checkManagedLauncher(profile)
}

func checkManagedLauncher(profile dshProfile) error {
	info, err := os.Stat(profile.BinaryPath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		return fmt.Errorf("%w: invalid DSH executable", ErrRequest)
	}
	for _, arg := range profile.BinaryArgs {
		if filepath.IsAbs(arg) {
			if _, err := os.Stat(arg); err != nil {
				return fmt.Errorf("DSH artifact argument: %w", err)
			}
		}
	}
	return nil
}
