package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

const collaborationJournalVersion = 1
const maxCollaborationJournalBytes int64 = 8 << 20

type collaborationMemberRequest struct {
	ServiceEpoch string `json:"service_epoch"`
	Caller       Caller `json:"caller"`
	RoomIdentity
	OperationID      string          `json:"operation_id,omitempty"`
	ExpectedRevision uint64          `json:"expected_revision,omitempty"`
	AssignmentID     string          `json:"assignment_id,omitempty"`
	Task             taskapi.TaskRef `json:"task,omitempty"`
	Preset           string          `json:"preset,omitempty"`
}

type collaborationMemberRecord struct {
	Runtime              string              `json:"runtime,omitempty"`
	Device               string              `json:"device,omitempty"`
	RetiredMember        *MemberState        `json:"retired_member,omitempty"`
	ReadProof            *roomReadProof      `json:"read_proof,omitempty"`
	WorkspacePreparation *preparedWorkspaces `json:"workspace_preparation,omitempty"`
	collaboration.Assignment
	Member managedMember `json:"member"` // retained after archival; never used to assemble archived workers
}
type collaborationMemberTransaction struct {
	OperationID  string                       `json:"operation_id"`
	AssignmentID string                       `json:"assignment_id"`
	Action       string                       `json:"action"`
	Phase        string                       `json:"phase"` // preparing/retiring, then committing only after preparation/settlement
	Before       managedRoomConfig            `json:"before"`
	After        managedRoomConfig            `json:"after"`
	Preparation  *workspacePreparationProcess `json:"preparation,omitempty"`
}
type collaborationJournal struct {
	Version int `json:"version"`
	RoomIdentity
	ID          string                          `json:"id"`
	Revision    uint64                          `json:"revision"`
	Assignments []collaborationMemberRecord     `json:"assignments"`
	Pending     *collaborationMemberTransaction `json:"pending,omitempty"`
}
type collaborationDispatchView struct {
	ObservedAt time.Time `json:"observed_at"`
	Error      string    `json:"error,omitempty"`
}

type collaborationView struct {
	MaxParallelWorkers int                           `json:"max_parallel_workers"`
	Dispatch           *collaborationDispatchView    `json:"dispatch,omitempty"`
	Executions         []collaboration.ExecutionView `json:"executions,omitempty"`
	Scope              *collaboration.Definition     `json:"scope,omitempty"`
	RoomIdentity
	ID          string                     `json:"id"`
	Revision    uint64                     `json:"revision"`
	Status      string                     `json:"status"`
	Assignments []collaboration.Assignment `json:"assignments"`
}

func (j collaborationJournal) view() collaborationView {
	v := collaborationView{RoomIdentity: j.RoomIdentity, ID: j.ID, Revision: j.Revision, Status: "prepared", Assignments: []collaboration.Assignment{}}
	if j.Pending != nil {
		v.Status = j.Pending.Phase
	}
	for _, a := range j.Assignments {
		v.Assignments = append(v.Assignments, a.Assignment)
	}
	return v
}
func (m *roomManager) collaborationJournalPath(id RoomIdentity) string {
	return filepath.Join(m.roomDir(id.RoomID), "collaboration", "members.json")
}
func (m *roomManager) loadCollaborationJournal(id RoomIdentity) (collaborationJournal, error) {
	var j collaborationJournal
	err := readSnapshot(m.collaborationJournalPath(id), &j, maxCollaborationJournalBytes)
	if err != nil {
		return j, err
	}
	if j.Version != collaborationJournalVersion {
		return j, ErrVersion
	}
	if j.RoomIdentity != id || !safeMembershipID(j.ID) || j.Revision == 0 || j.Assignments == nil || len(j.Assignments) > collaboration.MaxTasks {
		return j, ErrInvalid
	}
	return j, nil
}
func (m *roomManager) saveCollaborationJournal(j collaborationJournal) error {
	err := m.store.save(m.collaborationJournalPath(j.RoomIdentity), j, maxCollaborationJournalBytes)
	if err == nil {
		m.markCollaborationViewsChanged(j.RoomIdentity)
	}
	return err
}
func (m *roomManager) initializeCollaborationJournal(c managedRoomConfig) error {
	if c.Collaboration == nil {
		return nil
	}
	j, err := m.loadCollaborationJournal(c.RoomIdentity)
	if errors.Is(err, os.ErrNotExist) {
		return m.saveCollaborationJournal(collaborationJournal{Version: collaborationJournalVersion, RoomIdentity: c.RoomIdentity, ID: c.Collaboration.Definition.ID, Revision: 1, Assignments: []collaborationMemberRecord{}})
	}
	if err != nil {
		return err
	}
	if j.ID != c.Collaboration.Definition.ID {
		return ErrIdentity
	}
	return nil
}

// Cross-check the journal, frozen config and Room roster. Transitional states
// accept only the two recorded rosters, never a best-effort union.
func (m *roomManager) checkCollaborationJournal(e roomIndexEntry, j collaborationJournal) error {
	return m.checkCollaborationJournalRead(e, j, false, nil)
}
func (m *roomManager) checkCollaborationJournalRead(e roomIndexEntry, j collaborationJournal, allowTaskConflict bool, published *RoomSnapshot) error {
	var c managedRoomConfig
	if err := readSnapshot(filepath.Join(m.roomDir(e.RoomID), "room-config.json"), &c, maxPrivateFileBytes); err != nil {
		return err
	}
	if c.Collaboration == nil || c.RoomIdentity != j.RoomIdentity || c.Collaboration.Definition.ID != j.ID {
		return ErrIdentity
	}
	if err := validateInitialization(e, roomInitialization{Config: c}, m.platformCatalog); err != nil {
		return err
	}
	if err := validateCollaborationJournalReadRecords(e, c, j, m.platformCatalog, allowTaskConflict); err != nil {
		return err
	}
	expected := map[string]managedMember{}
	for _, a := range j.Assignments {
		if !safeMembershipID(a.ID) || !safeMembershipID(a.PrepareID) || a.Worker.RoomIdentity != j.RoomIdentity || a.Worker.AgentID != a.Member.AgentID || a.Worker.MembershipID != a.Member.MembershipID || a.Member.Participation != ParticipationWorker || expected[a.Worker.MembershipID].AgentID != "" {
			return ErrInvalid
		}
		switch a.Phase {
		case "preparing", "prepared", "retiring", "archived":
		default:
			return ErrInvalid
		}
		expected[a.Worker.MembershipID] = a.Member
	}
	if p := j.Pending; p != nil {
		if p.Before.RoomIdentity != j.RoomIdentity || p.After.RoomIdentity != j.RoomIdentity || p.Before.Collaboration == nil || !reflect.DeepEqual(p.Before.Collaboration, p.After.Collaboration) ||
			(p.Action != "prepare" && p.Action != "retire") || (p.Phase != "preparing" && p.Phase != "retiring" && p.Phase != "committing") ||
			!safeMembershipID(p.OperationID) || !safeMembershipID(p.AssignmentID) ||
			(!reflect.DeepEqual(c, p.Before) && !reflect.DeepEqual(c, p.After)) {
			return ErrConflict
		}
	}
	for _, member := range c.Members {
		if member.Participation == ParticipationWorker {
			if want, ok := expected[member.MembershipID]; !ok || !reflect.DeepEqual(member, want) {
				return ErrIdentity
			}
		}
	}
	for _, a := range j.Assignments {
		present := slices.ContainsFunc(c.Members, func(member managedMember) bool { return member.MembershipID == a.Worker.MembershipID })
		if a.Phase == "prepared" && !present || a.Phase == "archived" && present {
			return ErrIdentity
		}
	}
	if published == nil {
		state, err := readPublishedRoom(m.roomDir(e.RoomID), e.RoomIdentity)
		if err != nil {
			return err
		}
		published = &state
	}
	if p := j.Pending; p != nil && p.Phase == "committing" {
		state := *published
		if checkManagedSnapshotIdentity(p.Before, state) != nil && checkManagedSnapshotIdentity(p.After, state) != nil {
			return ErrIdentity
		}
		return nil
	}
	return checkManagedSnapshotIdentity(c, *published)
}
func (m *roomManager) readCollaboration(req collaborationMemberRequest) (collaborationView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return collaborationView{}, err
	}
	return m.readCollaborationLocked(req.RoomIdentity)
}

func (m *roomManager) readCollaborationLocked(id RoomIdentity) (collaborationView, error) {
	view, facts, err := m.readCollaborationFactsLocked(id, nil)
	view.addExecutions(facts.runs)
	return view, err
}

func (v *collaborationView) addExecutions(runs []collaboration.Execution) {
	for _, run := range runs {
		v.Executions = append(v.Executions, run.View())
	}
}

// Reuse the same journal and control records for progress and question
// matching. Only callers presenting execution history need full run views.
type collaborationFacts struct {
	journal collaborationJournal
	control collaborationControl
	runs    []collaboration.Execution
}

func (m *roomManager) readCollaborationFactsLocked(id RoomIdentity, published *RoomSnapshot) (collaborationView, collaborationFacts, error) {
	var facts collaborationFacts
	e, err := m.workspaceRoom(id)
	if err != nil || !e.Selection.Collaboration {
		return collaborationView{}, facts, ErrIdentity
	}
	facts.journal, err = m.loadCollaborationJournal(id)
	if err == nil && !m.roomBusyLocked(id) {
		err = m.checkCollaborationJournalRead(e, facts.journal, true, published)
	}
	view := facts.journal.view()
	if d := m.collaborationDispatchers[id]; d != nil {
		view.Dispatch = &collaborationDispatchView{ObservedAt: d.ObservedAt, Error: d.Error}
	}
	if err != nil {
		return view, facts, err
	}
	load := m.loadCollaborationExecution
	if published != nil {
		// A read-only task projection never needs legacy initiator attribution.
		load = m.readCollaborationExecution
	}
	for _, a := range facts.journal.Assignments {
		run, err := load(id, a.ID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return view, facts, err
		}
		facts.runs = append(facts.runs, run)
	}
	var c managedRoomConfig
	err = readSnapshot(filepath.Join(m.roomDir(e.RoomID), "room-config.json"), &c, maxPrivateFileBytes)
	if err != nil || c.Collaboration == nil {
		return view, facts, err
	}
	view.Scope = &c.Collaboration.Definition
	view.MaxParallelWorkers = view.Scope.MaxParallelWorkers
	facts.control, err = m.loadCollaborationControl(id)
	if err == nil && facts.control.MaxParallelWorkers != 0 {
		view.MaxParallelWorkers = facts.control.MaxParallelWorkers
	}
	return view, facts, err
}

// reserve/save runs under the catalog gate; physical cleanup and preparation do
// not. The Room runtime slot owns the accepted operation if its HTTP caller leaves.
func (m *roomManager) changeCollaborationMember(req collaborationMemberRequest, action string) (collaborationView, error) {
	m.mu.Lock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		m.mu.Unlock()
		return collaborationView{}, err
	}
	e, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil || !e.Selection.Collaboration || e.Status != "ready" {
		m.mu.Unlock()
		return collaborationView{}, ErrIdentity
	}
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		return j.view(), err
	}
	if !safeMembershipID(req.OperationID) {
		m.mu.Unlock()
		return j.view(), ErrRequest
	}
	// Receipts precede revision checks, retaining original identities on retry.
	matched := false
	for _, a := range j.Assignments {
		if req.OperationID != a.PrepareID && req.OperationID != a.RetireID {
			continue
		}
		if action == "prepare" && req.OperationID == a.PrepareID && req.Task == a.Task && req.Preset == a.Preset && req.AssignmentID == "" ||
			action == "retire" && req.OperationID == a.RetireID && req.AssignmentID == a.ID && req.Task == (taskapi.TaskRef{}) && req.Preset == "" {
			matched = true
		} else {
			m.mu.Unlock()
			return j.view(), ErrConflict
		}
		if j.Pending == nil || j.Pending.OperationID != req.OperationID {
			m.mu.Unlock()
			return j.view(), nil
		}
	}
	if m.roomBusyLocked(req.RoomIdentity) {
		m.mu.Unlock()
		return j.view(), ErrBusy
	}
	if j.Pending != nil && !matched {
		m.mu.Unlock()
		return j.view(), ErrBusy
	}
	if err := m.checkCollaborationJournal(e, j); err != nil {
		m.mu.Unlock()
		return j.view(), err
	}
	c, err := m.readWorkspaceRoomConfig(e)
	if err != nil {
		m.mu.Unlock()
		return j.view(), err
	}
	for _, a := range j.Assignments {
		run, loadErr := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
		if loadErr == nil && a.ID == req.AssignmentID && action == "retire" && !run.CanArchive() {
			m.mu.Unlock()
			return j.view(), ErrBusy
		}
		if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
			m.mu.Unlock()
			return j.view(), loadErr
		}
	}
	if action == "prepare" {
		control, err := m.loadCollaborationControl(req.RoomIdentity)
		if err != nil {
			m.mu.Unlock()
			return j.view(), err
		}
		if !matched && (control.Ended || control.Pending != "") {
			m.mu.Unlock()
			return j.view(), ErrBusy
		}
		if c.Workspace.Repository != nil {
			authorized := false
			for _, op := range m.index.WorkspaceOperations {
				authorized = authorized || op.RoomIdentity == c.RoomIdentity && op.Status == "completed" && op.TargetVersion == c.WorkspaceVersion && equalWorkspace(*c.Workspace, op.Target)
			}
			if !authorized {
				m.mu.Unlock()
				return j.view(), ErrConflict
			}
		}
		d := c.Collaboration.Definition
		if _, err := m.collaborationTasksLocked(c.RoomIdentity, d); err != nil {
			m.mu.Unlock()
			return j.view(), err
		}
	}
	if !m.collaborationRuntimeAvailable() {
		m.mu.Unlock()
		return j.view(), hostToolUnavailable("managed_repository")
	}
	if !matched {
		for _, op := range m.index.WorkspaceOperations {
			if op.RoomIdentity == req.RoomIdentity && !op.finished() {
				m.mu.Unlock()
				return j.view(), ErrBusy
			}
		}
		if m.pendingModelChangeLocked(req.RoomIdentity) || m.pendingComputerChangeLocked(req.RoomIdentity) {
			m.mu.Unlock()
			return j.view(), ErrBusy
		}
		if req.ExpectedRevision != j.Revision {
			m.mu.Unlock()
			return j.view(), ErrConflict
		}
		if err = m.checkCollaborationJournal(e, j); err == nil {
			err = m.reserveCollaborationMember(req, action, c, &j)
		}
		if err == nil {
			err = m.saveCollaborationJournal(j)
		}
		if err != nil {
			m.mu.Unlock()
			return j.view(), err
		}
	}
	rt := m.reserveRuntimeLocked(req.RoomIdentity)
	rt.collaborationMemberOperation = j.Pending.OperationID
	if rt.service == nil {
		m.cancelPlatformCallsLocked(func(c *platformCall) bool { return c.owner == req.RoomIdentity })
	}
	m.mu.Unlock()
	err = m.runCollaborationMember(e, &j, rt)
	m.mu.Lock()
	m.finishRuntimeLocked(rt, err)
	m.mu.Unlock()
	return j.view(), err
}

func (m *roomManager) reserveCollaborationMember(req collaborationMemberRequest, action string, c managedRoomConfig, j *collaborationJournal) error {
	after := c
	after.Members = slices.Clone(c.Members)
	p := &collaborationMemberTransaction{OperationID: req.OperationID, Action: action, Before: c, After: after}
	switch action {
	case "prepare":
		if req.AssignmentID != "" {
			return ErrRequest
		}
		assignments := []collaboration.Assignment{}
		for _, a := range j.Assignments {
			assignments = append(assignments, a.Assignment)
		}
		definition := c.Collaboration.Definition
		control, err := m.loadCollaborationControl(c.RoomIdentity)
		if err != nil {
			return err
		}
		if control.MaxParallelWorkers != 0 {
			definition.MaxParallelWorkers = control.MaxParallelWorkers
		}
		if err := definition.Admit(assignments, req.Task); err != nil {
			return ErrConflict
		}
		if len(c.Members) >= maxMembers {
			return ErrCapacity
		}
		var member managedMember
		for _, preset := range c.Collaboration.WorkerPresets {
			if preset.AgentID == req.Preset {
				member = preset
			}
		}
		var device string
		if member.Runner.Kind == "codex" {
			if x := c.Collaboration; x.remote() {
				var err error
				if !m.workerOwner(req.Caller.ID) {
					return ErrIdentity
				}
				device, err = m.reserveDevice(x)
				if err != nil {
					return err
				}
			} else if err := m.checkCodexRuntime(context.Background()); err != nil {
				return err
			}
		}
		if member.AgentID == "" {
			return ErrRequest
		}
		assignmentID, err := newOpaqueID()
		if err != nil {
			return err
		}
		agentID, err := newOpaqueID()
		if err != nil {
			return err
		}
		membershipID, err := newOpaqueID()
		if err != nil {
			return err
		}
		member.AgentID = "worker-" + agentID
		member.MembershipID = membershipID
		member.Runner = managedRunner(c, member.AgentID)
		member.Workspace = workspaceMemberPath(*c.Workspace, membershipID)
		a := collaboration.Assignment{ID: assignmentID, Task: req.Task, Worker: MemberIdentity{RoomIdentity: c.RoomIdentity, AgentID: member.AgentID, MembershipID: membershipID}, Preset: req.Preset, PrepareID: req.OperationID, Phase: "preparing"}
		device, runtime := splitTarget(device)
		j.Assignments = append(slices.Clone(j.Assignments), collaborationMemberRecord{Runtime: runtime, Device: device, Assignment: a, Member: member})
		p.After.Members = append(p.After.Members, member)
		p.AssignmentID, p.Phase = assignmentID, "preparing"
	case "retire":
		if req.Task != (taskapi.TaskRef{}) || req.Preset != "" {
			return ErrRequest
		}
		found := false
		j.Assignments = slices.Clone(j.Assignments)
		for i, a := range j.Assignments {
			if a.ID == req.AssignmentID {
				if a.Phase != "prepared" {
					return ErrConflict
				}
				a.Phase, a.RetireID = "retiring", req.OperationID
				j.Assignments[i] = a
				p.After.Members = slices.DeleteFunc(p.After.Members, func(v managedMember) bool { return v.MembershipID == a.Worker.MembershipID })
				p.AssignmentID, p.Phase = a.ID, "retiring"
				found = true
			}
		}
		if !found {
			return ErrIdentity
		}
	default:
		return ErrRequest
	}
	entry, err := m.workspaceRoom(c.RoomIdentity)
	if err != nil {
		return err
	}
	if err := validateInitialization(entry, roomInitialization{Config: p.After}, m.platformCatalog); err != nil {
		return err
	}
	if j.Revision > ^uint64(0)-2 {
		return ErrCapacity
	}
	j.Pending = p
	j.Revision++
	return nil
}

func (m *roomManager) runCollaborationMember(e roomIndexEntry, j *collaborationJournal, rt *roomRuntime) error {
	ctx := rt.operationContext
	cleanup, cancel := context.WithTimeout(ctx, serviceShutdownTimeout)
	defer cancel()
	live := rt.service
	if live == nil {
		if err := m.stopRoomGrants(cleanup, e.RoomIdentity); err != nil {
			return err
		}
		if err := m.waitPlatformCalls(cleanup, &e.RoomIdentity); err != nil {
			return err
		}
		if err := m.checkRoomSettled(e.RoomID); err != nil {
			return err
		}
	}
	p := j.Pending
	if p.Preparation != nil {
		if !m.preparationSettled(p.Preparation) {
			return ErrBusy
		}
		if err := m.cleanRecoveredPreparation(p.Preparation); err != nil {
			return err
		}
		p.Preparation = nil
		m.mu.Lock()
		err := m.saveCollaborationJournal(*j)
		m.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if p.Phase != "committing" {
		if p.Action == "prepare" {
			// Reuse Workspace's path, platform-account, process and incomplete-clone rules.
			tracked := context.WithValue(ctx, preparationTrackerKey{}, preparationTracker(func(process workspacePreparationProcess) error {
				if process.Phase == "settled" {
					p.Preparation = nil
				} else {
					p.Preparation = &process
				}
				m.mu.Lock()
				defer m.mu.Unlock()
				return m.saveCollaborationJournal(*j)
			}))
			// Prepare only this new identity. Existing members may have dirty or
			// independently checked-out working copies and must not be reconfigured.
			preparation := p.After
			preparation.Members = nil
			for _, a := range j.Assignments {
				if a.ID == p.AssignmentID {
					preparation.Members = []managedMember{a.Member}
				}
			}
			workspace := *p.After.Workspace
			workspace.MemberDirectories = nil
			preparation.Workspace = &workspace
			prepared, err := m.ensureWorkspaces(tracked, preparation, true)
			if err != nil {
				if preparation.Collaboration.remote() {
					m.mu.Lock()
					defer m.mu.Unlock()
					return errors.Join(err, m.releaseFailedRemotePreparation(j))
				}
				return err
			}
			for i, a := range j.Assignments {
				if a.ID == p.AssignmentID {
					// TeamX owns platform operations for every managed author.
					// Keep the checkout, but omit direct CLI instructions and
					// environment. Replay uses the original journal receipt.
					if preparation.Collaboration.Definition.ManagedCommit || a.Member.Runner.Kind == "codex" {
						prepared = preparedWorkspaces{}
					}
					j.Assignments[i].WorkspacePreparation = &prepared
					j.Assignments[i].Member = applyCollaborationWorkspace(a.Member, prepared)
					for k, member := range p.After.Members {
						if member.MembershipID == a.Worker.MembershipID {
							p.After.Members[k] = j.Assignments[i].Member
						}
					}
				}
			}
		} else {
			// Retirement requires terminal, locally settled execution and a closed
			// continuation. Reading history alone cannot settle those responsibilities.
			var store *Store
			if live != nil {
				store = live.store
			} else {
				var err error
				store, err = openStoreWithCatalog(m.roomDir(e.RoomID), e.RoomID, nil, m.platformCatalog)
				if err != nil {
					return err
				}
				defer store.Close()
			}
			for i, a := range j.Assignments {
				if a.ID == p.AssignmentID {
					if live != nil {
						if run := live.collaborationExecution(a.ID); run != nil {
							if err := run.Close(cleanup); err != nil {
								return err
							}
						}
					}
					state, err := store.LoadAgent(a.Worker)
					if err != nil && !errors.Is(err, os.ErrNotExist) {
						return err
					}
					run, executionErr := m.loadCollaborationExecution(e.RoomIdentity, a.ID)
					if executionErr != nil && !errors.Is(executionErr, os.ErrNotExist) {
						return executionErr
					}
					if executionErr == nil && !run.CanArchive() {
						return ErrBusy
					}
					if state.Turn != nil && executionErr != nil {
						return ErrBusy
					}
					room, err := store.LoadRoom()
					if err != nil {
						return err
					}
					for _, member := range room.Members {
						if member.MembershipID == a.Worker.MembershipID {
							copy := member
							j.Assignments[i].RetiredMember = &copy
						}
					}
					if proof, ok := room.ReadProofs[a.Worker.MembershipID]; ok {
						j.Assignments[i].ReadProof = &proof
					}

					store.mu.Lock()
					continuation, err := store.loadMemberContinuationLocked(a.Worker)
					store.mu.Unlock()
					if err != nil && !errors.Is(err, os.ErrNotExist) {
						return err
					}
					if continuation.WorkID != "" && continuation.Closure == nil {
						return ErrBusy
					}
				}
			}
			if live == nil {
				if err := store.Close(); err != nil {
					return err
				}
			}
		}
		p.Phase = "committing"
		m.mu.Lock()
		err := m.saveCollaborationJournal(*j)
		m.mu.Unlock()
		if err != nil {
			return err
		}
	}
	assignment, action := p.AssignmentID, p.Action
	var err error
	for {
		m.mu.Lock()
		err = m.commitCollaborationMember(e, j)
		m.mu.Unlock()
		if !errors.Is(err, ErrBusy) {
			break
		}
		select {
		case <-cleanup.Done():
			return cleanup.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err != nil || live == nil {
		return err
	}
	if action == "prepare" {
		return m.attachCollaborationMember(e.RoomIdentity, assignment, live)
	}
	for _, a := range j.Assignments {
		if a.ID == assignment {
			if err := live.retireCollaborationRuntime(cleanup, a); err != nil {
				return err
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.finishCollaborationMember(j)
		}
	}
	return ErrIdentity
}

// Only a durable committing intent may repair the config/roster pair. It carries
// no Room history: the current native log, Seq and delivery proofs are preserved.
func (m *roomManager) commitCollaborationMember(e roomIndexEntry, j *collaborationJournal) error {
	p := j.Pending
	if p == nil || p.Phase != "committing" || p.Preparation != nil {
		return ErrInvalid
	}
	var current managedRoomConfig
	path := filepath.Join(m.roomDir(e.RoomID), "room-config.json")
	if err := readSnapshot(path, &current, maxPrivateFileBytes); err != nil {
		return err
	}
	if !reflect.DeepEqual(current, p.Before) && !reflect.DeepEqual(current, p.After) {
		return ErrConflict
	}
	if err := validateInitialization(e, roomInitialization{Config: p.After}, m.platformCatalog); err != nil {
		return err
	}
	var err error
	if live, _ := m.runtimeServiceLocked(e.RoomIdentity); live != nil {
		_, err = live.room.Call[RoomSnapshot](live.ctx, applyCollaborationRoster{RoomIdentity: e.RoomIdentity, Transaction: *p, Assignments: j.Assignments})
	} else {
		store, openErr := openStoreWithCatalog(m.roomDir(e.RoomID), e.RoomID, nil, m.platformCatalog)
		if openErr != nil {
			return openErr
		}
		defer store.Close()
		state, loadErr := store.LoadRoom()
		if loadErr != nil {
			return loadErr
		}
		next, updateErr := collaborationRoster(state, *p, j.Assignments)
		if updateErr != nil {
			return updateErr
		}
		err = store.SaveRoom(next)
	}
	if err != nil {
		return err
	}
	if err := m.store.save(path, p.After, maxPrivateFileBytes); err != nil {
		return err
	}
	// The roster/config commit does not release a live retirement slot.
	// Original input owners must also quiesce before the journal archives it.
	if live, _ := m.runtimeServiceLocked(e.RoomIdentity); live != nil && p.Action == "retire" {
		return nil
	}
	return m.finishCollaborationMember(j)
}

func (m *roomManager) finishCollaborationMember(j *collaborationJournal) error {
	p := j.Pending
	if p == nil || p.Phase != "committing" {
		return ErrInvalid
	}
	for i, a := range j.Assignments {
		if a.ID == p.AssignmentID {
			if p.Action == "prepare" {
				a.Phase = "prepared"
			} else {
				if a.Device != "" {
					proxy := m.workers.get(a.Device)
					if proxy == nil {
						return errRemoteOffline
					}
					if err := proxy.Retire(a.Device, a.ID); err != nil {
						return err
					}
				}
				a.Phase = "archived"
			}
			j.Assignments[i] = a
		}
	}
	j.Pending = nil
	j.Revision++
	if err := m.saveCollaborationJournal(*j); err != nil {
		return err
	}
	if p.Action == "retire" && p.After.Collaboration.remote() {
		m.wakeRemoteDispatchers(j.RoomIdentity)
	}
	return nil
}

// Only a failed prepare with no outstanding process, target or incomplete
// clone may be rolled back. Otherwise replay must use the original identity.
// The manager lock covers the journal write and release notification.
func (m *roomManager) releaseFailedRemotePreparation(j *collaborationJournal) error {
	p := j.Pending
	if p == nil || p.Action != "prepare" || p.Phase != "preparing" || p.Preparation != nil {
		return nil
	}
	i := slices.IndexFunc(j.Assignments, func(a collaborationMemberRecord) bool { return a.ID == p.AssignmentID })
	if i < 0 || j.Assignments[i].Device == "" || j.Assignments[i].PrepareID != p.OperationID {
		return ErrIdentity
	}
	target := filepath.Join(m.roomDir(j.RoomID), j.Assignments[i].Member.Workspace)
	for _, path := range []string{target, target + ".clone-pending"} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return nil
		}
	}
	next := *j
	next.Assignments = slices.Delete(slices.Clone(j.Assignments), i, i+1)
	next.Pending = nil
	next.Revision++
	if err := m.saveCollaborationJournal(next); err != nil {
		return err
	}
	*j = next
	m.wakeRemoteDispatchers(j.RoomIdentity)
	return nil
}

func (m *roomManager) wakeRemoteDispatchers(except RoomIdentity) {
	for id, d := range m.collaborationDispatchers {
		if id != except {
			select {
			case d.wake <- struct{}{}:
			default:
			}
		}
	}
}

func applyCollaborationWorkspace(member managedMember, prepared preparedWorkspaces) managedMember {
	if len(prepared.ToolEnv) > 0 {
		member.ToolEnv = cloneToolEnv(member.ToolEnv)
		for k, v := range prepared.ToolEnv {
			member.ToolEnv[k] = v
		}
	}
	if prepared.Instructions != "" && !strings.Contains(member.Instructions, prepared.Instructions) {
		member.Instructions += "\n\n" + prepared.Instructions
	}
	return member
}

// A membership transaction owns only its changing member. Peers whose full
// configuration survives both recorded rosters retain their admitted tools.
// The runtime owner check prevents a stale journal from opening another gate.
func (m *roomManager) unchangedCollaborationMemberLocked(rt *roomRuntime, id MemberIdentity) bool {
	if rt == nil || rt.collaborationMemberOperation == "" {
		return false
	}
	entry, err := m.workspaceRoom(id.RoomIdentity)
	if err != nil {
		return false
	}
	j, err := m.loadCollaborationJournal(id.RoomIdentity)
	if err != nil || j.Pending == nil || j.Pending.OperationID != rt.collaborationMemberOperation || m.checkCollaborationJournal(entry, j) != nil {
		return false
	}
	for _, before := range j.Pending.Before.Members {
		if before.AgentID != id.AgentID || before.MembershipID != id.MembershipID {
			continue
		}
		return slices.ContainsFunc(j.Pending.After.Members, func(after managedMember) bool {
			return reflect.DeepEqual(before, after)
		})
	}
	return false
}
