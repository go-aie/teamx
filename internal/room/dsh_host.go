package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

func (b dshBackend) sessionModel(opts SessionOptions, ref sessionReference) (dshBackend, bool, error) {
	frozen, err := b.restoreModelSnapshot(opts, ref)
	if err == nil {
		if b.runner.usesRoomPage() {
			return b, false, ErrIdentity
		}
		return frozen, true, nil
	}
	if ref.ManagedModel || !errors.Is(err, os.ErrNotExist) {
		return b, false, err
	}
	if b.model == nil {
		return b, false, nil
	}
	// Offline rotation reconciliation has no model catalog. Only a never-
	// launched target without a frozen selection may use first-open rules.
	if !ref.Pending || b.recover || b.model.Legacy || b.models == nil {
		return b, false, err
	}
	rotation, loadErr := b.store.loadRotation(opts.MemberIdentity)
	if loadErr != nil {
		return b, false, loadErr
	}
	if rotation == nil || rotation.Phase != "completed" || rotation.To != ref.Directory || rotation.ModelTarget != nil {
		return b, false, err
	}
	b, err = b.latestModelSelection(opts)
	return b, false, err
}

func (b dshBackend) prepareComputer(ctx context.Context, opts SessionOptions, ref sessionReference, resume bool) (computerCapability, error) {
	model := b.profile.Model
	return b.computerMembers().prepareModel(ctx, opts, ref.Directory, slices.Contains(model.InputModalities, "image"), resume, model.ModelID)
}

// Session resources and input proofs stay with their original application
// owners. The selected factory sees only effective values and these operations.
func (h *sessionHost) PrepareOpen(ctx context.Context) (agent.Launch, error) {
	s := h.dshSession
	b, opts := s.backend, s.opts
	if b.checkWorkspace != nil {
		if err := b.checkWorkspace(); err != nil {
			return agent.Launch{}, err
		}
	}
	if b.inboxMCP != nil {
		b.prepare = func(ctx context.Context, input UnreadChanged, turn uint64, images bool) (*dshMaterials, error) {
			return b.inboxMCP.prepareRoomMaterials(ctx, input, turn, images)
		}
	}
	if err := ctx.Err(); err != nil {
		return agent.Launch{}, errors.Join(errBackendPaused, err)
	}
	ref, exists, err := b.reference(opts)
	if err != nil {
		return agent.Launch{}, errors.Join(errBackendPaused, err)
	}
	if exists && !b.recover {
		return agent.Launch{}, b.failure(dsh.ErrRecoveryUnsupported)
	}
	if b.recover && !exists {
		return agent.Launch{}, b.failure(dsh.ErrRecoveryUnsupported)
	}
	trustedWorkspace := !b.recover
	if ref.Directory != "" {
		var restored bool
		b, restored, err = b.sessionModel(opts, ref)
		if err != nil {
			return agent.Launch{}, dshFailure(err)
		}
		trustedWorkspace = trustedWorkspace || restored
	} else {
		// A room can be active before this member creates its first Session.
		// Read its latest choice only here; existing generations use their snapshot.
		if b.model != nil && !b.model.Legacy && b.models != nil {
			b, err = b.latestModelSelection(opts)
			if err != nil {
				return agent.Launch{}, dshFailure(err)
			}
		}
		ref = sessionReference{Version: formatVersion, MemberIdentity: opts.MemberIdentity, Directory: filepath.Base(dshStateDir(opts.StatePath))}
	}
	if b.model != nil && b.model.Legacy && (!b.recover || !exists) {
		return agent.Launch{}, b.failure(dsh.ErrRecoveryUnsupported)
	}
	if !filepath.IsAbs(opts.CLIPath) {
		return agent.Launch{}, errors.Join(errBackendPaused, errors.New("absolute TeamX CLI path required"))
	}
	capability, capErr := b.prepareComputer(ctx, opts, ref, b.recover)
	if errors.Is(capErr, errComputerCatalogChanged) {
		return agent.Launch{}, dshFailure(capErr)
	}
	if capErr != nil {
		return agent.Launch{}, capErr
	}
	s.computerCapability, s.computerGeneration = capability, ref.Directory
	componentOpts, err := b.componentOptions(opts, ref)
	if err != nil {
		return agent.Launch{}, err
	}
	if err := b.checkModelRuntime(ctx, componentOpts); err != nil {
		return agent.Launch{}, b.failure(err)
	}
	if !b.recover {
		if err := b.saveModelSnapshot(opts, ref); err != nil {
			return agent.Launch{}, dshFailure(err)
		}
	}
	// Saving a new generation freezes this hint with the existing profile.
	// Recovery never re-evaluates a saved alias to choose a different root.
	// Older snapshots need a canonical saved path as evidence; otherwise only
	// the optional file hint is suppressed, leaving execution/send unchanged.
	rootID := ""
	if b.model != nil {
		rootID = b.model.WorkspaceRootID
	}
	if rootID == "" && trustedWorkspace && componentOpts.Workspace != "" {
		canonical, canonicalErr := filepath.EvalSymlinks(componentOpts.Workspace)
		if canonicalErr == nil && filepath.IsAbs(canonical) && (b.model == nil && !b.recover || canonical == componentOpts.Workspace) {
			rootID = workspaceRootID(opts.RoomIdentity, opts.MembershipID, canonical)
		}
	}

	// Publish the adapter reference before new execution. This also guards a crash
	// before the component can publish opening.json or backend.json.
	path := opts.StatePath
	if !b.recover {
		b.store.mu.Lock()
		path, err = b.store.dshPath(opts.MemberIdentity, "session.json", true)
		if err == nil {
			ref.Pending = false // Consume fresh-generation authority before launch.
			ref.ManagedModel = b.model != nil
			err = b.store.save(path, ref, maxPrivateFileBytes)
		}
		b.store.mu.Unlock()
		if b.model != nil {
			b.store.changed("models", opts.MemberIdentity)
		}
	}
	if err != nil {
		return agent.Launch{}, errors.Join(errBackendPaused, err)
	}
	var revoke func()
	var inbox *mcpInboxSession
	if b.access != nil {
		binding := executionBinding{ServiceInfo: ServiceInfo{RoomIdentity: opts.RoomIdentity}, Caller: Caller{Author: Author{Kind: "agent", ID: opts.AgentID}, MembershipID: opts.MembershipID}}
		// componentOpts uses the restored generation's profile on recovery.
		// Legacy recovery without a snapshot must never borrow today's cwd.
		binding.WorkspaceRootID = rootID
		for _, entry := range opts.CLIEnv {
			if strings.HasPrefix(entry, "TEAMX_SERVICE_EPOCH=") {
				binding.ServiceEpoch = strings.TrimPrefix(entry, "TEAMX_SERVICE_EPOCH=")
			}
		}
		token, release, issueErr := b.access.issueExecution(binding)
		if issueErr != nil {
			return agent.Launch{}, issueErr
		}
		revoke = release
		componentOpts.ExecutionToken = token
		if svc := b.mcpService(); svc != nil {
			token, releaseMCP, issueErr := b.access.issueMCPInbox(binding, svc, ref.Directory, slices.Contains(componentOpts.Model.InputModalities, "image"))
			if issueErr != nil {
				revoke()
				return agent.Launch{}, issueErr
			}
			revoke = sync.OnceFunc(func() { releaseMCP(); release() })
			// componentOptions puts TeamX first. Refresh its per-generation token
			// while retaining the operator's independent member MCP declarations.
			componentOpts.MCPServers[0] = mcpHTTPConfiguration(componentOpts.ToolEnv["TEAMX_ENDPOINT"], token)
			b.store.mcpOperations.mu.Lock()
			inbox = b.store.mcpOperations.inboxes[opts.MemberIdentity]
			b.store.mcpOperations.mu.Unlock()
		}
	} else if b.mcpService() != nil {
		return agent.Launch{}, ErrIdentity
	}
	s.backend, s.revoke, s.inbox = b, revoke, inbox
	s.runningInput = dsh.RunningInputEntry(componentOpts) != ""
	h.prepared = true
	return launchOptions(componentOpts), nil
}

func (h *sessionHost) Opened(artifact *agent.Artifact) error {
	b := h.backend
	if b.model != nil && !b.model.Legacy {
		if artifact != nil && *artifact != b.model.Runtime.Agent {
			return errors.New("DSH ACP identity changed after model validation")
		}
	}
	return nil
}

// Source eligibility and the Assignment handoff are independent of how a
// page is delivered. A continuation still needs current worker admission.
func (b dshBackend) checkTurnInput(ctx context.Context, input UnreadChanged) error {
	if b.runner.usesRoomPage() && (b.inputService == nil || input.Inbox != nil) {
		return ErrIdentity
	}
	if b.managedAssignment == "" {
		return nil
	}
	run := b.inputService.collaborationWorker(input.MemberIdentity)
	if run == nil || run.AssignmentID() != b.managedAssignment || run.CheckWorkerAdmission(ctx) != nil {
		return ErrIdentity
	}
	if handoff := run.Snapshot().HandoffSeq; handoff == 0 || input.LatestSeq < handoff {
		return errors.New("waiting for formal Assignment handoff")
	}
	return nil
}

func (s *dshSession) prepareTurn(ctx context.Context, input UnreadChanged, capabilities agent.TurnCapabilities) (prepared *agent.PreparedTurn, err error) {
	if s.backend.checkWorkspace != nil {
		if err := s.backend.checkWorkspace(); err != nil {
			return nil, err
		}
	}
	var releases []func()
	release := func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}
	defer func() {
		if err != nil {
			s.timeZone = ""
			release()
		}
	}()
	// Keep one settings snapshot even if a save occurs during preparation/run.
	settings, started := s.backend.settings.snapshot(), time.Now()
	if input.MemberIdentity != s.opts.MemberIdentity {
		return nil, errors.Join(errBackendPaused, ErrIdentity)
	}
	policy, turn, err := s.backend.store.readTurnPolicy(s.opts.MemberIdentity)
	if err != nil {
		return nil, dshFailure(err)
	}
	if s.backend.plans != nil && turn != nil && policy.CurrentTurn != 0 {
		releases = append(releases, s.backend.plans.begin(ctx, turn.StartReadThrough, turn.SnapshotSeq))
	}
	if err := s.backend.computerMembers().beginTurn(ctx, s.opts, s.computerGeneration, policy.CurrentTurn, s.computerCapability); err != nil {
		return nil, err
	}
	s.computerTurn = policy.CurrentTurn
	defer func() {
		if err != nil {
			err = errors.Join(err, s.backend.computerMembers().finishResult(s.opts.MemberIdentity, s.computerGeneration, policy.CurrentTurn, err))
		}
	}()
	var supplied any = policy.policyContext
	if s.policyToken != policy.PolicyToken {
		supplied = policy
	}
	runtime := s.backend.runtimeBinding()
	roomText := runtime.tools == toolsRoomText || runtime.tools == toolsRoomRead
	if roomText {
		supplied = policy.Effective
	}
	body, err := json.Marshal(supplied)
	if err != nil {
		return nil, dshFailure(err)
	}
	s.activityStart.Store(&started)
	s.backend.store.activeSessions.Store(s.opts.MemberIdentity, s)
	s.backend.store.changed("activity", s.opts.MemberIdentity)
	releases = append(releases, func() {
		s.backend.store.activeSessions.CompareAndDelete(s.opts.MemberIdentity, s)
		s.backend.store.changed("activity", s.opts.MemberIdentity)
	})
	notification := dshNotification(input)
	if s.backend.inputService != nil {
		svc := s.backend.inputService
		ref, _, e := s.backend.reference(s.opts)
		if e != nil {
			return nil, dshFailure(e)
		}
		if s.inbox != nil {
			s.input, err = s.inbox.inputFor(ctx, policy.CurrentTurn, ref.Directory)
		} else {
			p, e := svc.inputStorage(s.opts.MemberIdentity)
			if e != nil {
				return nil, dshFailure(e)
			}
			validate := func(ctx context.Context) error { return ctx.Err() }
			if s.backend.memberRemote() {
				validate = func(ctx context.Context) error {
					if err := ctx.Err(); err != nil {
						return err
					}
					current, exists, err := s.backend.reference(s.opts)
					if err != nil {
						return err
					}
					if !exists || current.Pending || current.Directory != ref.Directory || !s.backend.profile.remote.ready() {
						return ErrIdentity
					}
					return nil
				}
			}
			s.input, err = newInputSession(ctx, svc, p, ref.Directory, policy.CurrentTurn, capabilities.Images, validate)
		}
		if err != nil {
			return nil, dshFailure(fmt.Errorf("begin input execution: %w", err))
		}
		if s.backend.memberRemote() {
			s.input.executionContext = ctx
			s.input.roomHistoryOnly = roomText
			remote := s.backend.profile.remote
			if runtime.tools == toolsRoomText && svc.isDirect && s.backend.managedAssignment == "" && svc.collaborationRun == nil {
				s.input.private, err = remote.privateAccess()
				if err != nil {
					return nil, dshFailure(err)
				}
				if s.input.private != nil {
					if err = s.input.limitPrivateSelection(ctx); err != nil {
						return nil, dshFailure(err)
					}
				}
			}
		}
		c, e := s.input.catalog(ctx)
		if e != nil {
			return nil, dshFailure(e)
		}
		if e := s.input.storage.run(ctx, "cache_catalog", func(context.Context) error { s.input.storage.keepInputCatalog(c); return nil }); e != nil {
			return nil, dshFailure(e)
		}
		directory, exposure, e := c.Directory()
		if e != nil {
			return nil, dshFailure(e)
		}
		directoryValue, e := s.input.chargeDiscovery(directory)
		if e != nil {
			return nil, dshFailure(e)
		}
		if _, supplied := directoryValue.(inputstream.Directory); supplied {
			if e = s.input.storage.saveInputExposure(s.input.execution, exposure); e != nil {
				return nil, dshFailure(e)
			}
		}
		if s.input.roomHistoryOnly && runtime.tools == toolsRoomText && s.backend.managedAssignment == "" && svc.collaborationRun == nil {
			d, ok := directoryValue.(inputstream.Directory)
			if !ok || d.Stop != "" {
				return nil, dshFailure(inputstream.ErrCapacity)
			}
			s.input.roomDirectory = &d
		} else {
			b, err := json.Marshal(directoryValue)
			if err != nil {
				return nil, dshFailure(err)
			}
			notification = "Input directory (JSON):\n" + string(b)
		}
		if roomText && !s.backend.isDirect {
			notification = "Only send(text) publishes to the shared Room. Use @mentions when a specific person needs to act."
		} else if roomText {
			notification = "Reply channel for this private conversation: only send(text) reaches the human. Use it once for your answer, even for a short reply. If asked to stay silent, do not send."
		} else if runtime.input == inputRoomPage {
			notification = ""
		}
		// Mentions in formal input use current display names, while the
		// frozen Session identifies a group member by its Room-local ID.
		if runner := s.backend.runner; runner == groupRunner(s.opts.AgentID, "", "") || runner.validRemoteMember(false, s.opts.AgentID) {
			if name := svc.agentName(s.opts.AgentID, s.opts.MembershipID); name != s.opts.AgentID {
				notification += fmt.Sprintf("\nYour current display name in this Room is %q.", name)
			}
		}
	}
	workContext, err := s.input.continuationContext(ctx, !s.recoverySupplied)
	if err != nil {
		return nil, dshFailure(err)
	}
	if workContext == nil && s.input != nil && s.input.private != nil && input.UnreadCount == 0 {
		// Do not turn a notification wake into a request for a public reply.
		notification = "Notification-only wake. No pending Room request."
	}
	if workContext != nil && workContext.NewHuman && s.input.private != nil {
		// A changed request supersedes the old reply target. The member
		// role already covers silence. Do not urge a public response here.
		if input.NewestUnreadSeq == 0 || input.NewestUnreadSeq > s.input.startSeq {
			return nil, dshFailure(ErrIdentity)
		}
		s.input.privateReplyTo = input.NewestUnreadSeq
		notification = fmt.Sprintf("New human input at seq %d (reply_to if requested).", s.input.privateReplyTo)
	}
	if svc := s.backend.inputService; svc != nil && workContext == nil && runtime.tools == toolsBusiness {
		work, e := svc.supplyCalendar(ctx, s.opts.MemberIdentity, policy.CurrentTurn)
		if e != nil {
			return nil, dshFailure(e)
		}
		if len(work) > 0 {
			b, _ := json.Marshal(work)
			notification += "\nPending Calendar work (JSON):\n" + string(b) + "\nFollow the Calendar instructions. Claim at most one run and use --turn current_turn for claim and finish."
		}
	}
	capabilityDigest := ""
	labels := map[string]string{}
	if s.backend.platformGuidance != nil {
		views := s.backend.platformGuidance()
		for _, v := range views {
			labels[v.Provider] = v.Label
		}
		text, digest := platformCapabilityContext(views)
		capabilityDigest = digest
		if s.platformCapabilityDigest != digest {
			notification += "\n" + text
		}
	}
	identityDigest := ""
	if s.backend.platformIdentities != nil {
		identities, e := s.backend.platformIdentities(ctx, s.opts.MemberIdentity)
		if e != nil {
			return nil, dshFailure(e)
		}
		text, digest := platformIdentityContext(identities, labels)
		identityDigest = digest
		if s.platformIdentityDigest != digest {
			notification += "\n" + text
		}
	}
	if svc := s.backend.inputService; svc != nil && svc.collaborationRun != nil {
		text, e := svc.collaborationConstraintNotice(s.opts.MemberIdentity)
		if e != nil {
			return nil, dshFailure(e)
		}
		notification += "\n" + text
	}
	notification += s.backend.computerMembers().turnNotice(s.opts.MemberIdentity)
	if cap := s.computerCapability; cap.Enabled && cap.Target == "local" && (cap.Access == "browser" || cap.Access == "full") {
		// Supply this to resumed sessions too, independently of frozen instructions.
		notification += "\n" + browserApprovalGuide
		if svc := s.backend.inputService; svc != nil {
			// Multiple unread tasks cannot be attributed to a single browser call.
			var source uint64
			if input.UnreadCount == 1 {
				source = input.NewestUnreadSeq
			}
			releases = append(releases, svc.beginBrowserTurn(s.opts.MemberIdentity, s.computerGeneration, policy.CurrentTurn, source))
		}
	}
	prompt := []dsh.ContentBlock{{Type: "text", Text: "Member policy context (JSON):\n" + string(body) + "\n\n" + dshTimeContext(settings, started, s.timeZone) + "\n" + notification}}
	var materials *dshMaterials
	if s.backend.prepare != nil {
		materials, err = s.backend.prepare(ctx, input, policy.CurrentTurn, capabilities.Images)
		if err != nil {
			return nil, dshFailure(err)
		}
		prompt = materials.blocks(prompt[0].Text)
	}
	if !materialPromptFits(prompt) {
		return nil, dshFailure(errors.New("DSH material prompt exceeds text/frame budget"))
	}
	if workContext != nil && roomText {
		if workContext.Request != "" {
			if s.input.privateReplyTo == 0 {
				prompt[0].Text += "\nContinue only the confirmed request."
			}
			prompt[0].Text += " For missing context use history_read with cursor " + workContext.Request + ". Never repeat a published reply."
		}
	} else if workContext != nil {
		prompt, err = workContext.appendTo(prompt)
		if err != nil {
			return nil, dshFailure(err)
		}
	} else if !s.recoverySupplied && s.backend.recoveryContext != nil {
		recovery, err := s.backend.recoveryContext(ctx, input, policy.CurrentTurn)
		if err != nil {
			return nil, dshFailure(err)
		}
		prompt, err = recovery.appendTo(prompt)
		if err != nil {
			return nil, dshFailure(err)
		}
	}
	if materials != nil {
		if err := materials.check(ctx); err != nil {
			return nil, dshFailure(err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, dshFailure(err)
	}
	if err := s.backend.checkTurnInput(ctx, input); err != nil {
		return nil, err
	}
	var page *agent.RoomPage
	if runtime.input == inputRoomPage {
		if s.input == nil {
			return nil, ErrIdentity
		}
		if input.UnreadCount > 0 || s.input.private != nil && workContext == nil {
			page = s.input.workerPage()
		} else if workContext == nil {
			return nil, errors.New("backend requires formal Room input or a saved continuation")
		}
	} else if s.input != nil && s.backend.access != nil {
		s.input.executionContext = ctx
		token, revoke, e := s.backend.access.issueInputBinding(s.input)
		if e != nil {
			return nil, dshFailure(e)
		}
		releases = append(releases, revoke)
		if capabilities.AddRedactionSecret != nil {
			capabilities.AddRedactionSecret(token)
		}
		ref, _, e := s.backend.reference(s.opts)
		if e != nil {
			return nil, dshFailure(e)
		}
		path := dsh.InputBindingPath(filepath.Join(filepath.Dir(s.opts.StatePath), ref.Directory), s.backend.execution)
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return nil, dshFailure(e)
		}
		endpoint := s.backend.inputService.endpoint
		if router, ok := s.backend.execution.(agent.EndpointRouter); ok {
			endpoint, e = router.RouteEndpoint(endpoint)
			if e != nil {
				return nil, dshFailure(e)
			}
		}
		binding := map[string]any{"token": token, "endpoint": endpoint}
		if s.input.unified && s.runningInput {
			mode := "mcp"
			if s.backend.inputService.inboxMode == "cli" {
				mode = "cli"
			}
			binding["live_input"] = map[string]any{"version": 1, "start_seq": strconv.FormatUint(s.input.startSeq, 10), "inbox_mode": mode, "check_timeout_ms": 1000}
		}
		if e = saveDSHDiagnostic(path, binding); e != nil {
			return nil, dshFailure(e)
		}
		releases = append(releases, func() { _ = os.Remove(path) })
	}
	return &agent.PreparedTurn{RoomPage: page, Prompt: prompt, Close: release, Finish: func(result agent.TurnResult, runErr error) error {
		runErr = errors.Join(runErr, s.backend.computerMembers().finishResult(s.opts.MemberIdentity, s.computerGeneration, policy.CurrentTurn, runErr))
		if s.input != nil {
			runErr = errors.Join(runErr, s.input.finishDelivery())
			// A remote page job has its own continuation scheduler. A local
			// successful stop must not close work midway through a Room read.
			if runErr == nil && runtime.input != inputRoomPage && s.input.unified {
				state, e := s.input.inputState(context.Background())
				if e != nil {
					runErr = e
				} else if s.input.unfinishedRoomSnapshot(state) != 0 {
					runErr = errors.New("Room input remains unread. Continue reading the same stream before completing this task.")
				}
			}
		} else if s.inbox != nil {
			runErr = errors.Join(runErr, s.inbox.confirmationError())
		}
		kind := s.backend.workEndKind(runErr)
		workStopped := s.input != nil && s.input.inputWorkID() != "" && (kind == "max_tokens" || kind == "max_turn_requests")
		if runErr == nil || workStopped {
			s.recoverySupplied = true
			s.policyToken = policy.PolicyToken
			s.timeZone = settings.TimeZone
			s.platformIdentityDigest = identityDigest
			s.platformCapabilityDigest = capabilityDigest
		} else {
			// A failed prompt is not evidence that its body remains in context.
			s.policyToken = ""
			s.platformIdentityDigest = ""
			s.platformCapabilityDigest = ""
		}
		// Keep only the last bounded private result. It is never a Room message,
		// and this file has no scheduling or backend recovery authority.
		if result.Events == nil {
			result.Events = []dsh.ActivityEvent{}
		}
		private := backendDiagnostic{TurnNumber: policy.CurrentTurn, ElapsedMS: max(1, time.Since(started).Milliseconds()), Result: result}
		if runErr != nil {
			private.Error = runErr.Error()
		}
		s.backend.store.mu.Lock()
		path, saveErr := s.backend.store.dshPath(s.opts.MemberIdentity, "dsh-turn.json", true)
		if saveErr == nil {
			saveErr = saveDSHDiagnostic(path, private)
		}
		s.backend.store.mu.Unlock()
		s.backend.store.changed("activity", s.opts.MemberIdentity)
		if saveErr != nil {
			// Optional output must neither change the prompt's terminal outcome
			// nor freeze Room's authoritative snapshot commits.
			fmt.Fprintf(os.Stderr, "DSH member %q private output not saved: %v\n", s.opts.AgentID, saveErr)
		}
		if runErr != nil {
			s.timeZone = ""
		}
		return s.backend.failure(runErr)
	}}, nil
}
