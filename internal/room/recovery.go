package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/app/collaboration"
)

type recoveredMember struct {
	remoteExitReady func() bool
	automatic       bool
	id              MemberIdentity
	state           *AgentSnapshot
	resume          bool
	recovery        bool
	notice          string
	blocked         string
	backendResume   bool
	runtimeResume   bool
	contextReset    bool
	retryFreshOpen  bool
	used            uint64
	limit           uint64
}

// Validate all current members before spawning any of them. The Room table is
// authoritative: orphan directories are deliberately never enumerated.
func (s *service) loadMembers(state RoomSnapshot) error {
	if state.Version == collaborationRoomVersion && s.collaborationRun == nil {
		return collaboration.ErrPrepared
	}
	for _, member := range state.Members {
		id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
		if s.cliPath == "" || s.endpoint == "" {
			return fmt.Errorf("restore %s: member CLI environment unavailable", member.AgentID)
		}
		recovered := recoveredMember{id: id, automatic: true}
		agent, err := s.store.LoadAgent(id)
		if errors.Is(err, os.ErrNotExist) {
			agent = AgentSnapshot{Version: formatVersion, MemberIdentity: id}
			recovered.notice = "missing agent checkpoint initialized; member paused"
		} else if err != nil {
			return fmt.Errorf("restore %s agent: %w", member.AgentID, err)
		}
		if s.unifiedInputs {
			if v := s.store.continuationStatus(id); v != nil && v.Execution.Turn == agent.TurnNumber+1 {
				// The turn allowance was reserved before preparing this binding.
				// Record the interrupted preparation, never borrow an older success.
				agent.TurnNumber = v.Execution.Turn
				agent.LastOfferedUnreadSeq = 0
				agent.InputStateRef = "input-state.json"
				agent.Turn = &TurnRecord{Number: agent.TurnNumber, Status: "interrupted", StopIntent: stopIntentNone,
					EndKind: "service_interrupted",
					WorkID:  v.WorkID, WorkGeneration: v.Execution.Generation, SnapshotSeq: state.LatestSeq,
					Error: "service stopped during input work preparation; backend settlement requires verification"}
			}
		}
		// The operator's intent is committed independently of the worker. A
		// crash before the terminal checkpoint must still preserve a Stop.
		if scheduling, err := s.store.loadScheduling(id); err == nil {
			if stop := scheduling.UserStop; stop != nil && agent.Turn != nil && stop.Turn == agent.Turn.Number {
				agent.Turn.StopIntent = stopIntentUser
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("restore %s scheduling: %w", member.AgentID, err)
		}
		rotation, rotationErr := s.recoverMemberRotation(id, agent)
		if rotationErr != nil {
			recovered.blocked = "rotation recovery blocked: " + rotationErr.Error()
		}
		opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(s.store.dir, "agents", id.MembershipID, "session.json")}
		rotationReady := rotationErr == nil && (rotation == nil || rotation.Phase == "completed")
		inspected := agent
		if agent.Turn != nil && agent.Turn.WorkID != "" && agent.Turn.Status == "running" {
			turn := *agent.Turn
			turn.Status, turn.EndKind = "interrupted", "service_interrupted"
			inspected.Turn = &turn
		}
		backend, err := s.inspectBackendRecovery(opts, member.Runner, inspected, rotationReady)
		if err != nil {
			return fmt.Errorf("restore %s DSH reference: %w", member.AgentID, err)
		}
		recovered.backendResume, recovered.recovery = backend.resume, backend.recovery && rotationErr == nil
		recovered.remoteExitReady = backend.remoteExitReady
		recovered.runtimeResume = backend.runtimeResume
		recovered.retryFreshOpen = backend.retryFreshOpen
		// Rotation reconciliation failures take precedence unless the adapter
		// has a more specific backend/configuration failure, as before.
		if backend.blocked != "" {
			recovered.blocked = backend.blocked
		}
		if backend.notice != "" {
			recovered.notice = backend.notice
		}
		if backend.reference.Pending && backend.blocked == "" {
			recovered.contextReset = rotation != nil && rotation.Phase == "completed" || s.workspaceOperationID != "" && backend.reference.Directory == sessionGenerationForOperation(s.workspaceOperationID)
			if recovered.contextReset && rotationReady && rotation != nil && rotation.ModelTarget == nil && !backend.reference.ManagedModel {
				recovered.retryFreshOpen = missingPendingModelFailure(opts, backend.reference, agent.Turn)
			}
			recovered.notice = "explicit rotation committed; private context reset; fresh Session will open on explicit run"
			if recovered.contextReset {
				recovered.notice = "rotation completed; private context reset; fresh Session will open lazily for new work"
			}
		}

		if agent.Turn != nil {
			switch agent.Turn.Status {
			case "running":
				agent.Turn.Status = "interrupted"
				if agent.Turn.WorkID != "" {
					agent.Turn.EndKind = "service_interrupted"
				}
				agent.Turn.Error = "service stopped before turn settlement; tool effects may have occurred"
				recovered.notice = "running turn marked interrupted; original turn will not be replayed"
			case "interrupted":
				recovered.notice = "interrupted turn retained; original turn will not be replayed"
			default:
				recovered.resume = recovered.backendResume && agent.Turn.Status == "completed"
			}
		}
		if recovered.blocked != "" {
			recovered.notice = recovered.blocked + "; member paused"
		}
		// DSH counts survive normal restart in standalone mode too.
		if err := s.restoreScheduling(&recovered, agent); err != nil {
			return fmt.Errorf("restore %s collaboration: %w", member.AgentID, err)
		}
		if recovered.recovery {
			recovered.notice = "old Session settled; automatic recovery pending; private context will reset"
		} else if recovered.resume && recovered.backendResume {
			recovered.notice = "normal shutdown verified; enabled scheduling restored; original Session will resume lazily"
		}
		recovered.state = &agent
		s.recovered = append(s.recovered, recovered)
	}
	// Validate all members before committing recovery or creating execution resources.
	for _, member := range s.recovered {
		if err := s.store.SaveAgent(*member.state); err != nil {
			return fmt.Errorf("restore %s checkpoint: %w", member.id.AgentID, err)
		}
	}
	return nil
}

func (s *service) newMember(id MemberIdentity, runner RunnerConfig, restored *AgentSnapshot) actorx.Actor {
	opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(s.store.dir, "agents", id.MembershipID, "session.json"), CLIPath: s.cliPath, CLIEnv: s.toolEnv(id)}
	resumeBackend := false

	blocked := ""
	recovery := false
	var used, limit uint64
	for _, recovered := range s.recovered {
		if recovered.id == id {
			blocked = recovered.blocked
			recovery = recovered.recovery
			used = recovered.used
			limit = recovered.limit
			resumeBackend = recovered.backendResume
		}
	}
	gate := ""
	if s.models != nil {
		gate = s.models.gate(id)
	}
	member := &MemberAgent{CapabilityReady: func() bool { return s.computerReady(id) && s.collaborationAdmitted(id) }, AdditionalWorkReady: func() bool { return s.additionalWorkReady(id) }, ObserveTurnFinished: func(id MemberIdentity, b turnExecution, t TurnRecord, outcome error) {
		s.calendarTurnFinished(id, b, t, !errors.Is(outcome, errBackendDisabled))
		if run := s.collaborationWorker(id); run != nil {
			if errors.Is(outcome, errRemoteIsolated) {
				run.TurnIsolated(t.Number, t.WorkID)
			} else {
				run.TurnFinished(t.Number, t.WorkID, t.inputRetryPending(s.store.continuationStatus(id)))
			}
		}
	}, ExecutionBinding: func(turn uint64) (turnExecution, error) { return s.executionBindingForTurn(id, turn) }, ObserveEnabled: func() bool { return s.updates.observesRoom(s.info) }, Observe: func() { s.invalidate("members", id); s.invalidate("activity", id) }, ModelGate: gate, Options: opts, Store: s.store, Room: s.room, Restored: restored,
		Inbox:   func(ctx context.Context) (InboxStatus, error) { return s.memberInboxStatus(ctx, id) },
		Backend: s.executionBackend(runner, resumeBackend), MergeWindow: s.mergeWindow, MaxTurns: s.maxTurns, SessionMaxTurns: s.maxTurns, RequestRotation: s.requestMemberRotation, RequestRecovery: s.requestMemberRecovery, RecoveryPending: recovery, BackendBlocked: blocked, PersistentScheduling: true, RestoredTurnsUsed: used, RestoredTurnLimit: limit, ExecutionFrozen: s.grantsFrozen}
	if s.unifiedInputs {
		member.Inbox = nil
		// Polls observe the committed input projection. Recovery admission is
		// checked by ClaimInputRecovery and CheckContinuation before execution;
		// an open root during a running turn must not trigger business scans.
		member.Inputs = func(ctx context.Context) (unifiedInputStatus, error) {
			return s.inputStatus(ctx, id)
		}
		member.CheckContinuation = func(ctx context.Context) error {
			if v := s.store.continuationStatus(id); runner.Device != "" && v != nil && v.confirmedRoomEnd {
				r, err := s.store.loadRotation(id)
				if err != nil {
					return err
				}
				if r != nil && r.Phase == "completed" && r.From == v.Execution.Generation {
					err = s.checkMemberWork(ctx, id, runner, v, r.From, r.Automatic, r.Recovery)
				} else {
					err = s.checkMemberWork(ctx, id, runner, v, "", false, false)
				}
				if err != nil {
					return err
				}
			}
			return s.checkSessionRecovery(id)
		}
		member.ClaimInputRecovery = func(ctx context.Context) error { return s.claimInputRecovery(ctx, id) }
		for _, recovered := range s.recovered {
			if recovered.id == id {
				member.remoteExitReady = recovered.remoteExitReady
				// A user pause survives restart. Retain the verified path so
				// explicit enable can recheck the original exit and current grant.
				interrupted := recovered.remoteExitReady != nil || recovered.state != nil && recovered.state.Turn != nil && recovered.state.Turn.EndKind == memberWorkInterrupted
				member.ResumeContinuation = recovered.retryFreshOpen || recovered.backendResume && (recovered.resume || interrupted)
				// A saved collaboration pause disables automatic scheduling, but must
				// not discard an independently verified continuation capability. The
				// Assignment ownership and original input gates still precede enable.
				if s.collaborationRun != nil && recovered.backendResume && recovered.state != nil && recovered.state.Turn != nil {
					turn := recovered.state.Turn
					member.ResumeContinuation = turn.WorkID != "" && (turn.EndKind == "cancelled" || turn.canContinueSession())
				}
			}
		}
		member.state.InputStateRef = "input-state.json"
	}
	return member
}

func (s *service) spawnMember(id MemberIdentity, runner RunnerConfig, restored *AgentSnapshot) (actorx.Addr, error) {
	return spawnScheduledMember(s.rt, s.memberFactory(id, runner, restored), s.scheduler)
}

func (s *service) attachMembers(state RoomSnapshot) error {
	for i, member := range state.Members {
		recovered := s.recovered[i]
		target, err := s.spawnMember(recovered.id, member.Runner, recovered.state)
		if err != nil {
			return fmt.Errorf("restore %s actor: %w", member.AgentID, err)
		}
		s.setTarget(member.MembershipID, target)
		if _, err := s.room.Call[MemberInfo](s.ctx, AttachMember{MemberIdentity: recovered.id, Target: target}); err != nil {
			return fmt.Errorf("restore %s address: %w", member.AgentID, err)
		}
	}
	return nil
}

// Call after HTTP starts, before publishing readiness. Recovered actors were
// paused throughout reattachment; their tools now have a live endpoint and the
// new ServiceEpoch. Only settled turns resume automatic notification handling.
func (s *service) resumeMembers(ctx context.Context) error {
	if s.collaborationRun != nil && !s.collaborationRun.LeadAdmitted() {
		return nil
	}
	if s.collaborationRun == nil {
		s.calendarRunning.Store(true)
	}
	// A batch interrupted by shutdown may have rotated only some members.
	// Keep the whole team paused until the operator resolves or retries it.
	if restart := s.discussionRestartStatus(); restart != nil && restart.Status != "completed" {
		return nil
	}
	for _, member := range s.recovered {
		var expectedPause *uint64
		if s.collaborationRun != nil {
			// Workers resume only through their Assignment owner. The lead has
			// its own saved scheduling intent and needs no native task claim.
			if member.id != s.collaborationRun.Lead() {
				continue
			}
			status, err := s.target(member.id.MembershipID).Call[MemberStatus](ctx, InspectMember{member.id})
			if err != nil {
				return err
			}
			current, err := s.store.loadScheduling(member.id)
			if err != nil {
				return err
			}
			if !current.Enabled {
				continue // Never undo a member-level human pause.
			}
			expectedPause = &status.PauseRevision
		}
		if s.models != nil && s.models.gate(member.id) != "" {
			continue
		}
		if member.recovery {
			if _, err := s.control(ctx, apiRequest{AgentID: member.id.AgentID, MembershipID: member.id.MembershipID, automatic: true}, "recover"); err != nil {
				return fmt.Errorf("recover %s: %w", member.id.AgentID, err)
			}
		}
		if member.resume {
			_, err := s.control(ctx, apiRequest{AgentID: member.id.AgentID, MembershipID: member.id.MembershipID, expectedPause: expectedPause, Retry: member.contextReset && !member.runtimeResume && s.store.continuationStatus(member.id) == nil && member.state.Turn != nil && member.state.Turn.Status != "completed"}, "run")
			if err != nil {
				return fmt.Errorf("resume %s: %w", member.id.AgentID, err)
			}
		}
	}
	return nil
}
