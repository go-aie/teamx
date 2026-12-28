package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/app/collaboration"
)

// Global pause/end withdraws the lead's grants and joins its current turn,
// preserving its independent saved enable intent for an explicit continue.
func (s *service) settleCollaborationLead(ctx context.Context) error {
	id := s.collaborationRun.Lead()
	target := s.target(id.MembershipID)
	if _, err := target.Call[MemberStatus](ctx, ControlMember{MemberIdentity: id, Action: "settle"}); err != nil {
		return err
	}
	for {
		status, err := target.Call[MemberStatus](ctx, InspectMember{id})
		if err != nil {
			return err
		}
		if !status.Active {
			if s.settleCollaborationTools != nil {
				return s.settleCollaborationTools(ctx, id)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// The first runner remains the immutable collaboration-mode marker. Additional
// assignments share the original Room, scheduler, Store and Backend factory.
func (s *service) collaborationExecutions() []*collaboration.Runner {
	s.collaborationMu.RLock()
	defer s.collaborationMu.RUnlock()
	out := make([]*collaboration.Runner, 0, len(s.collaborationRuns)+1)
	if s.collaborationRun != nil {
		out = append(out, s.collaborationRun)
	}
	for _, r := range s.collaborationRuns {
		if r != s.collaborationRun {
			out = append(out, r)
		}
	}
	return out
}
func (s *service) collaborationExecution(id string) *collaboration.Runner {
	for _, r := range s.collaborationExecutions() {
		if r.AssignmentID() == id {
			return r
		}
	}
	return nil
}
func (s *service) collaborationWorker(id MemberIdentity) *collaboration.Runner {
	for _, r := range s.collaborationExecutions() {
		if r.Worker() == id {
			return r
		}
	}
	return nil
}
func (s *service) addCollaborationExecution(r *collaboration.Runner) {
	s.collaborationMu.Lock()
	defer s.collaborationMu.Unlock()
	if s.collaborationRuns == nil {
		s.collaborationRuns = map[string]*collaboration.Runner{}
	}
	s.collaborationRuns[r.Worker().MembershipID] = r
}
func (s *service) memberConfig(profile string) (serviceConfig, bool) {
	s.collaborationMu.RLock()
	defer s.collaborationMu.RUnlock()
	c, ok := s.memberConfigs[profile]
	return c, ok
}
func (s *service) memberProfile(profile string) (dshProfile, bool) {
	if config, ok := s.memberConfig(profile); ok {
		p, ok := config.dshProfiles[profile]
		return p, ok
	}
	p, ok := s.dshProfiles[profile]
	return p, ok
}

func (s *service) hasProfile(profile string) bool {
	_, ok := s.memberProfile(profile)
	return ok
}

// Install only a newly committed identity. Existing profiles, Sessions and
// workspaces remain frozen; readers take an immutable per-profile snapshot.
func (m *roomManager) attachCollaborationMember(id RoomIdentity, assignment string, s *service, settled ...actorx.Addr) error {
	m.mu.Lock()
	j, err := m.loadCollaborationJournal(id)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	var member managedMember
	for _, a := range j.Assignments {
		if a.ID == assignment {
			member = a.Member
		}
	}
	if member.AgentID == "" {
		return ErrIdentity
	}
	old := s.target(member.MembershipID)
	var previous actorx.Addr
	if len(settled) > 0 {
		previous = settled[0]
	}
	if !old.IsZero() && old != previous {
		return nil
	}
	if previous.IsZero() {
		c, err := m.workspaceActivationConfig(id, "", s.collaborationRun)
		if err != nil {
			return err
		}
		s.installMemberConfig(member.Runner.Profile, c)
	}
	return s.attachManagedMember(member, previous)
}

func (s *service) installMemberConfig(profile string, c serviceConfig) {
	s.collaborationMu.Lock()
	defer s.collaborationMu.Unlock()
	if s.memberConfigs == nil {
		s.memberConfigs = map[string]serviceConfig{}
	}
	s.memberConfigs[profile] = c
}

func (s *service) attachManagedMember(member managedMember, previous actorx.Addr) error {
	id := s.info.RoomIdentity
	old := s.target(member.MembershipID)
	var err error
	worker := MemberIdentity{RoomIdentity: id, AgentID: member.AgentID, MembershipID: member.MembershipID}
	var target actorx.Addr
	if previous.IsZero() {
		// As on Room restore, persist a checkpoint before exposing the actor.
		// Preparation can stop before the first turn ever saves one.
		agent, loadErr := s.store.LoadAgent(worker)
		if errors.Is(loadErr, os.ErrNotExist) {
			agent = AgentSnapshot{Version: formatVersion, MemberIdentity: worker}
			loadErr = s.store.SaveAgent(agent)
		}
		if loadErr != nil {
			return loadErr
		}
		// The Room has already committed this member identity. Prepare
		// its input owner before the first message can schedule the actor;
		// its first asynchronous input inspection may not have run yet.
		if s.unifiedInputs {
			if _, err := s.inputStorage(worker); err != nil {
				return fmt.Errorf("initialize member inputs: %w", err)
			}
		}
		target, err = s.spawnMember(worker, member.Runner, &agent)
	} else {
		target, err = s.spawnSettledCollaborationMember(worker, member.Runner)
	}
	if err != nil {
		return err
	}
	s.setTarget(member.MembershipID, target)
	_, err = s.room.Call[MemberInfo](s.ctx, AttachMember{MemberIdentity: worker, Target: target, settledTarget: previous})
	if err != nil {
		_ = target.Stop(nil)
		_, _ = target.Wait(s.ctx)
		s.setTarget(member.MembershipID, old)
	}
	return err
}
func (s *service) retireCollaborationRuntime(ctx context.Context, a collaborationMemberRecord) error {
	if r := s.collaborationExecution(a.ID); r != nil {
		e := r.Snapshot()
		if !e.CanArchive() {
			return ErrBusy
		}
		if err := r.Close(ctx); err != nil {
			return err
		}
	}
	if err := s.closeSharedMember(ctx, a.Worker); err != nil {
		return err
	}
	s.inboxMu.Lock()
	err := s.stopInboxLocked(ctx, a.Worker.MembershipID)
	s.inboxMu.Unlock()
	return errors.Join(err, s.settleMemberRemoval(a.Worker.MembershipID))
}

// Restore the original Session and turn/scheduling evidence after the finish
// owner joined this member. This never rotates a Session or retries an old turn.
func (s *service) spawnSettledCollaborationMember(id MemberIdentity, runner RunnerConfig) (actorx.Addr, error) {
	agent, err := s.store.LoadAgent(id)
	if err != nil {
		return actorx.Addr{}, err
	}
	if agent.Turn != nil && agent.Turn.Status == "running" {
		return actorx.Addr{}, ErrBusy
	}
	opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(s.store.dir, "agents", id.MembershipID, "session.json")}
	backend, err := s.inspectBackendRecovery(opts, runner, agent, true)
	if err != nil {
		return actorx.Addr{}, err
	}
	if backend.blocked != "" || !backend.resume {
		return actorx.Addr{}, fmt.Errorf("%w: original collaboration Session cannot resume", ErrBusy)
	}
	restored := recoveredMember{id: id, automatic: true, backendResume: true}
	if err = s.restoreScheduling(&restored, agent); err != nil {
		return actorx.Addr{}, err
	}
	member, ok := s.memberFactory(id, runner, &agent).(*MemberAgent)
	if !ok {
		return actorx.Addr{}, ErrInvalid
	}
	selected, ok := member.Backend.(dshBackend)
	if !ok {
		return actorx.Addr{}, ErrInvalid
	}
	selected.recover = true
	member.Backend = selected
	member.BackendBlocked = ""
	member.RecoveryPending = false
	member.ResumeContinuation = false
	member.RestoredTurnsUsed = restored.used
	member.RestoredTurnLimit = restored.limit
	return spawnScheduledMember(s.rt, member, s.scheduler)
}
