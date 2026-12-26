package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/collaboration"
)

// The generation reference format is shared by both local backends.
func storedSessionBackend(store *Store) storedBackend {
	return newSessionBackend(store)
}

// Match only the adapter-authored failed-open envelope. Merely mentioning EOF
// inside arbitrary historical tool output never grants recovery eligibility.
var transportOpenHistory = regexp.MustCompile(`^DSH member paused; inspect backend failure before continuing\nDSH open during (initialize|session/new|session/resume|model configuration|ready) \((execution exited normally|execution exit status [0-9]+|execution signal: [a-z ]+|process required forced cleanup)\): ACP transport EOF: EOF\nDSH did not open a session$`)

func sessionGenerationForOperation(operation string) string { return "session.json.dsh-" + operation }

func validSessionGeneration(g string) bool {
	const base = "session.json.dsh"
	return g == base || len(g) == len(base)+33 && g[:len(base)+1] == base+"-" && validRestartID(g[len(base)+1:])
}

func (b dshBackend) sessionGeneration(opts SessionOptions) (string, error) {
	ref, _, err := b.reference(opts)
	if err != nil {
		return "", err
	}
	if ref.Directory != "" {
		return ref.Directory, nil
	}
	return initialSessionGeneration(opts), nil
}
func (b dshBackend) checkRotationClosed(opts SessionOptions, from string, ownedSettled bool) error {
	if err := checkComputerSettled(opts, from); err != nil {
		return err
	}
	_, exists, err := b.reference(opts)
	if err != nil {
		return err
	}
	current, err := b.sessionGeneration(opts)
	if err != nil {
		return err
	}
	if current != from {
		return ErrConflict
	}
	if exists && (!ownedSettled || b.memberRemote()) {
		dir := filepath.Join(filepath.Dir(opts.StatePath), from)
		if err := savedFactory(dir).CheckReset(dir); err != nil {
			return fmt.Errorf("old execution has no verified settlement: %w", err)
		}
	}
	return nil
}
func (b dshBackend) switchSession(opts SessionOptions, from, to string) (Backend, error) {
	if !validSessionGeneration(from) || !validSessionGeneration(to) || from == to {
		return nil, ErrRequest
	}
	if b.model != nil && (b.model.Legacy || b.models != nil) {
		if b.models == nil {
			return nil, ErrInvalid
		}
		var err error
		b, err = b.latestModelSelection(opts)
		if err != nil {
			return nil, err
		}
	}
	ref, _, err := b.reference(opts)
	if err != nil {
		return nil, err
	}
	current, err := b.sessionGeneration(opts)
	if err != nil {
		return nil, err
	}
	if current == to {
		if !ref.Pending {
			return nil, fmt.Errorf("%w: target already started", ErrConflict)
		}
		b.recover = false
		return b, nil
	}
	if current != from {
		return nil, ErrConflict
	}
	if b.model != nil {
		snapshot := b.model.clone()
		snapshot.Generation = to
		b.model = &snapshot
		if err := b.saveModelSnapshot(opts, sessionReference{Directory: to}); err != nil {
			return nil, err
		}
	}
	ref = sessionReference{Version: formatVersion, MemberIdentity: opts.MemberIdentity, Directory: to, Pending: true, ManagedModel: b.model != nil}
	b.store.mu.Lock()
	path, err := b.store.dshPath(opts.MemberIdentity, "session.json", true)
	if err == nil {
		err = b.store.save(path, ref, maxPrivateFileBytes)
	}
	b.store.mu.Unlock()
	if b.model != nil {
		b.store.changed("models", opts.MemberIdentity)
	}
	if err != nil {
		return nil, err
	}
	b.recover = false
	return b, nil
}

func (b dshBackend) latestModelSelection(opts SessionOptions) (dshBackend, error) {
	profile := b.profile
	if b.model != nil {
		profile = b.model.Profile
	}
	var saved managedRoomConfig
	if err := readSnapshot(filepath.Join(b.store.dir, "room-config.json"), &saved, maxPrivateFileBytes); err != nil {
		return b, err
	}
	// Existing generations retain their frozen launcher. A newly selected
	// generation uses the Room's configured launcher and its prepared validation,
	// while preserving the member's workspace, role and tool bindings.
	if saved.Runtime != nil && saved.Runtime.ManagedModels {
		launcher := saved.Runtime.profile()
		profile.BinaryPath, profile.BinaryArgs, profile.Artifact = launcher.BinaryPath, launcher.BinaryArgs, launcher.Artifact
	}
	for _, member := range saved.Members {
		if saved.RoomIdentity == opts.RoomIdentity && member.AgentID == opts.AgentID && member.MembershipID == opts.MembershipID && member.ModelSelection != nil {
			target, err := b.models.target(opts.MemberIdentity, *member.ModelSelection, member.ModelSelectionVersion, profile)
			if err != nil {
				return b, err
			}
			b.model = &target
			b.profile = target.Profile
			return b, nil
		}
	}
	return b, ErrIdentity
}

func (b dshBackend) recoverableFailure(err error) bool {
	if errors.Is(err, errMemberHistoryMissing) {
		return b.workEndKind(err) == memberHistoryMissing
	}
	if errors.Is(err, errRuntimeInspectionFailed) {
		return false
	}
	if errors.Is(err, ErrInvalid) || errors.Is(err, ErrIdentity) || errors.Is(err, ErrVersion) || errors.Is(err, ErrRequest) || errors.Is(err, ErrCommitUnknown) || errors.Is(err, dsh.ErrCleanupPending) || errors.Is(err, dsh.ErrLocked) || errors.Is(err, dsh.ErrAuthentication) || errors.Is(err, dsh.ErrModelNotFound) || errors.Is(err, dsh.ErrQuotaExceeded) {
		return false
	}
	var status *dsh.HTTPStatusError
	if errors.As(err, &status) {
		return status.StatusCode >= 500 || status.StatusCode == 408 || status.StatusCode == 429
	}
	// Incompatibility authorizes a recovery candidate, never replacement by
	// itself. The adapter reference, settlement and business receipts must all
	// pass the existing rotation gates, including after a failed lazy resume.
	return errors.Is(err, errComputerCatalogChanged) || errors.Is(err, dsh.ErrTransportClosed) || errors.Is(err, context.Canceled) || errors.Is(err, dsh.ErrCancelled) || errors.Is(err, dsh.ErrRecoveryUnsupported) || errors.Is(err, dsh.ErrUnavailable) || errors.Is(err, dsh.ErrUncertain) || errors.Is(err, dsh.ErrModelUnavailable) ||
		errors.Is(err, dsh.ErrRateLimited) || errors.Is(err, dsh.ErrDNS) || errors.Is(err, dsh.ErrConnection) || errors.Is(err, dsh.ErrUpstreamTimeout) || errors.Is(err, context.DeadlineExceeded)
}

// Legacy snapshots retain only safe diagnostics, so recognize only known
// backend failures. An arbitrary saved error never authorizes replacement.
func recoverableDSHHistory(agent AgentSnapshot) bool {
	if agent.Turn != nil && agent.Turn.StopIntent == stopIntentUser {
		return false
	}
	if t := agent.Turn; t != nil && t.WorkID != "" && t.Status == "interrupted" && t.EndKind != "cancelled" && t.EndKind != "service_interrupted" {
		return false
	}
	if agent.Turn == nil || agent.Turn.Status == "completed" || agent.Turn.Status == "interrupted" {
		return true
	}
	err := agent.Turn.Error
	if strings.Contains(err, "HTTP 4") && !strings.Contains(err, "HTTP 429") && !strings.Contains(err, "HTTP 408") {
		return false
	}
	for _, permanent := range []error{ErrInvalid, ErrIdentity, ErrVersion, ErrRequest, ErrCommitUnknown, dsh.ErrCleanupPending, dsh.ErrLocked, dsh.ErrAuthentication, dsh.ErrModelNotFound, dsh.ErrQuotaExceeded} {
		if strings.Contains(err, permanent.Error()) {
			return false
		}
	}
	return agent.Turn.StopIntent == stopIntentNone && (strings.Contains(err, context.Canceled.Error()) || strings.Contains(err, dsh.ErrCancelled.Error())) ||
		err == errors.Join(errBackendPaused, errors.New("ACP transport EOF"), errors.New("DSH did not open a session")).Error() ||
		transportOpenHistory.MatchString(err) ||
		strings.Contains(err, "cannot inspect owned DSH processes") || strings.Contains(err, dsh.ErrUnavailable.Error()) ||
		strings.Contains(err, dsh.ErrModelUnavailable.Error()) || strings.Contains(err, dsh.ErrRecoveryUnsupported.Error()) ||
		strings.Contains(err, dsh.ErrRateLimited.Error()) || strings.Contains(err, dsh.ErrDNS.Error()) || strings.Contains(err, dsh.ErrConnection.Error()) ||
		strings.Contains(err, dsh.ErrUpstreamTimeout.Error()) || strings.Contains(err, context.DeadlineExceeded.Error()) || strings.Contains(err, "HTTP 5") || strings.Contains(err, "HTTP 429") || strings.Contains(err, "HTTP 408")
}

// Failed Open/Resume may return no owned Session. Only independently verified
// durable settlement permits entering rotation in that case. Never infer that
// no process exists merely because Open returned nil.
func (b dshBackend) settledOpenFailure(opts SessionOptions, err error) bool {
	if !b.recoverableFailure(err) {
		return false
	}
	ref, exists, checkErr := b.reference(opts)
	return checkErr == nil && exists && b.checkRotationClosed(opts, ref.Directory, false) == nil
}
func (s *service) memberBackend(runner RunnerConfig) dshBackend {
	backend := newSessionBackend(s.store)
	backend.executionResources = s.executionResources
	backend.runner = runner
	if s.humanRead != nil {
		backend.ownerUserID = s.humanRead.operator
	}
	config, extra := s.collaborationProfile(runner.Profile)
	backend.checkWorkspace = func() error {
		if s.collaborationRun != nil {
			state, err := s.store.LoadRoom()
			if err != nil {
				return err
			}
			for _, member := range state.Members {
				if member.Runner.Profile == runner.Profile && member.Participation == ParticipationWorker && !s.collaborationAdmitted(MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}) {
					return collaboration.ErrPrepared
				}
			}
		}
		if extra && config.checkWorkspace != nil {
			return config.checkWorkspace(runner.Profile)
		}
		if s.checkWorkspace != nil {
			return s.checkWorkspace(runner.Profile)
		}
		return nil
	}
	backend.collaborationLead = s.collaborationLead
	backend.isDirect, backend.access, backend.settings = s.isDirect, s.access, s.settings
	backend.profile, backend.turnTimeout = s.dshProfiles[runner.Profile], s.dshTurnTimeout
	if extra {
		backend.profile = config.dshProfiles[runner.Profile]
	}
	if s.unifiedInputs {
		backend.inputService = s
	}

	if runner.usesRoomPage() {
		if remote := backend.profile.remote; remote != nil {
			f := *remote
			if !backend.memberRemote() {
				f.worker = s.collaborationWorker
			}
			backend.factory = f
		} else if runner.Device != "" {
			// A missing device binding must never select a local runtime.
			backend.factory = remoteFactory{}
		} else {
			backend.factory = localCodexFactory()
		}
	} else {
		backend.execution, backend.environment = s.execution, s.environment
		if s.inboxMode != "cli" && s.access != nil {
			backend.inboxMCP = s
		}
		if s.models != nil {
			backend.models, backend.credentials = s.models, s.models.Credentials
			targets := s.modelTargets
			if extra {
				targets = config.modelTargets
			}
			if target, ok := targets[runner.Profile]; ok {
				backend.model = &target
			}
		}
	}

	// Only the business CLI currently supports plans, local materials and
	// platform context. Bind the exact worker role when opening the generation.
	if backend.runtimeBinding().tools == toolsBusiness {
		if s.isDirect && !s.hostTools.restricted {
			backend.plans = &s.planCopies
		}
		if !s.unifiedInputs {
			backend.prepare = s.prepareRoomMaterials
		}
		backend.recoveryContext = s.prepareDSHRecoveryContext
		backend.platformIdentities, backend.platformGuidance = s.platformIdentities, s.platformGuidance
	}
	return backend
}

func (b dshBackend) switchPreparedSession(opts SessionOptions, from, to string, target *modelSessionSnapshot) (Backend, error) {
	if target != nil {
		snapshot := target.clone()
		b.model, b.profile = &snapshot, snapshot.Profile
	}
	return b.switchSession(opts, from, to)
}

func (b dshBackend) checkResume(opts SessionOptions, generation string) error {
	dir := filepath.Join(filepath.Dir(opts.StatePath), generation)
	return errors.Join(checkComputerSettled(opts, generation), savedFactory(dir).CheckResume(dir))
}
func (b dshBackend) checkReset(opts SessionOptions, generation string) error {
	dir := filepath.Join(filepath.Dir(opts.StatePath), generation)
	return errors.Join(checkComputerSettled(opts, generation), savedFactory(dir).CheckReset(dir))
}

// Preserve both errors.Is diagnostics and the component's independent cleanup fact.
func dshCloseResult(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, codex.ErrPending) {
		return &pendingBackendClose{errors.Join(err, dsh.ErrCleanupPending)}
	}
	if errors.Is(err, dsh.ErrCleanupPending) {
		return &pendingBackendClose{err}
	}
	if dsh.CleanupSettled(err) {
		return &settledBackendClose{err}
	}
	return err
}

var _ storedBackend = dshBackend{}
var _ modelChangingBackend = dshBackend{}
var _ backendRecoveryPolicy = dshBackend{}

func (s *service) executionBackend(runner RunnerConfig, resume bool) Backend {
	backend := s.memberBackend(runner)
	backend.recover = resume
	return backend
}

// Check only generations that used local browser tools. Preparing a resume
// reads the frozen capability without publishing a replacement snapshot.
func (b dshBackend) computerCatalogChanged(ctx context.Context, opts SessionOptions, ref sessionReference) bool {
	x := b.computerMembers()
	if x == nil {
		return false
	}
	cap, err := loadComputerCapability(opts, ref.Directory)
	if err != nil || !cap.Enabled || cap.Target != "local" || cap.Access == "" {
		return false
	}
	b, _, err = b.sessionModel(opts, ref)
	if err != nil {
		return false
	}
	_, err = b.prepareComputer(ctx, opts, ref, true)
	return errors.Is(err, errComputerCatalogChanged)
}

func (s *service) inspectBackendRecovery(opts SessionOptions, runner RunnerConfig, agent AgentSnapshot, rotationReady bool) (backendRecovery, error) {
	b := s.memberBackend(runner)
	b.bindAssignment(opts.MemberIdentity)
	ref, exists, err := b.reference(opts)
	result := backendRecovery{reference: ref}
	if err != nil {
		return result, err
	}
	if runner.usesRoomPage() && b.profile.remote == nil && (!personalCodex(b.access) || b.profile.BinaryPath == "" || os.Getenv("TEAMX_INTERNAL_WORKER") != "codex") {
		result.blocked = "Codex worker unavailable on this installation"
		return result, nil
	}
	if !s.hasProfile(runner.Profile) {
		result.blocked = "DSH profile unavailable: " + runner.Profile
	} else if exists {
		// Local recovery eligibility and the external execution gate are
		// independent facts. A remote pending scope must not permanently turn
		// a resumable local Session into an unsupported backend. The member's
		// capability gate keeps it idle until remote reconciliation completes.
		path := filepath.Join(filepath.Dir(opts.StatePath), ref.Directory)
		localReset := func() bool { return b.selectedFactory().CheckReset(path) == nil }
		if err := b.selectedFactory().CheckResume(path); err != nil {
			result.blocked = "DSH recovery blocked: " + err.Error()
			if rotationReady && errors.Is(err, dsh.ErrRecoveryUnsupported) && recoverableDSHHistory(agent) {
				result.recovery = localReset()
			}
		} else {
			result.resume = true
			// For an already resumable Session the old failed-turn path does not
			// require a completed rotation; the member's rotation gate still applies.
			result.recovery = agent.Turn != nil && agent.Turn.Status == "failed" && (recoverableDSHHistory(agent) ||
				b.memberRemote() && agent.Turn.EndKind == memberHistoryMissing && agent.Turn.StopIntent != stopIntentUser) && localReset()
			result.notice = "DSH original session will resume lazily using current tool identity"
			opts.CLIPath, opts.CLIEnv = s.cliPath, s.toolEnv(opts.MemberIdentity)
			config, configErr := b.componentOptions(opts, ref)
			if configErr != nil {
				result.resume, result.recovery = false, false
				result.blocked = "DSH recovery configuration unavailable: " + configErr.Error()
			} else if config.BinaryPath != "" || b.profile.remote != nil {
				config.ResumeFrozenInstructions = true
				if configErr = b.selectedFactory().CheckResumeConfig(launchOptions(config)); configErr != nil {
					result.blocked = "DSH configuration requires settled Session rotation: " + configErr.Error()
					result.resume = false
					result.recovery = rotationReady && (recoverableDSHHistory(agent) || errors.Is(configErr, dsh.ErrRecoveryUnsupported) && s.limitedInputWork(agent)) && localReset()
				}
			}
		}
		// Older failed opens recorded only the capability mismatch. Require
		// independent evidence of catalog drift before accepting that history.
		if result.resume && b.computerCatalogChanged(s.ctx, opts, ref) {
			t := agent.Turn
			failedOpen := t != nil && t.Status == "failed" && t.StopIntent != stopIntentUser &&
				(t.Error == errComputerRotation.Error() || t.Error == dshFailure(errComputerCatalogChanged).Error())
			result.resume = false
			result.blocked = errComputerCatalogChanged.Error()
			result.recovery = rotationReady && (failedOpen || recoverableDSHHistory(agent) || s.limitedInputWork(agent)) && b.checkReset(opts, ref.Directory) == nil
		}
	} else if !ref.Pending && agent.Turn != nil {
		if s.unifiedInputs && rotationReady && legacySessionAdmissionFailure(opts, agent) {
			result.retryFreshOpen = true
		} else {
			result.blocked = "DSH recovery blocked: backend reference missing for recorded turn"
		}
	}
	// Older versions persisted only the exit status of the runtime version
	// probe. Pending references prove the business Session was never started;
	// the snapshot must still validate before exposing explicit settled rotation.
	if !exists && ref.Pending && ref.ManagedModel && pendingRuntimeInspectionFailure(agent) {
		if _, err := b.restoreModelSnapshot(opts, ref); err != nil {
			return result, err
		}
		result.resume, result.recovery = false, false
		result.blocked = errRuntimeInspectionFailed.Error()
	}
	// Keep the original generation and scheduling intent readable. A missing
	// launcher is not evidence that the Session needs automatic replacement.
	if errors.Is(b.profile.modelError, errMissingDSH) {
		result.resume, result.recovery = false, false
		result.blocked = strings.TrimSpace(result.blocked + " " + errMissingDSH.Error())
		return result, nil
	}
	if runtimePreflightDiagnostic(agent) {
		// A prelaunch identity failure must never choose automatic rotation.
		result.recovery = false
		if !runtimePreflightFailure(agent) {
			result.blocked = "runtime preflight recovery blocked: mixed failure chain requires inspection"
			return result, nil
		}
		scheduling, schedulingErr := s.store.loadScheduling(opts.MemberIdentity)
		if schedulingErr != nil && !errors.Is(schedulingErr, os.ErrNotExist) {
			return result, schedulingErr
		}
		intentAllows := schedulingErr == nil && scheduling.Enabled && scheduling.UserStop == nil && (scheduling.SessionRecovery == nil || !scheduling.SessionRecovery.Blocked)
		if s.models != nil && s.models.gate(opts.MemberIdentity) != "" {
			intentAllows = false
		}
		if intentAllows && rotationReady && result.blocked == "" && (exists && result.resume || !exists && ref.Pending) {
			if err := s.checkRuntimePreflightRecovery(s.ctx, b, opts, ref, exists); err == nil {
				result.runtimeResume = true
				result.notice = "startup runtime identity verified; original target retained; failed turn will not be replayed"
			} else {
				result.blocked = "runtime preflight recovery blocked: " + err.Error()
			}
		}
	}
	return result, nil
}

// A pure structured limit leaves a healthy Session and an unfinished input
// root. After a configuration upgrade that Session cannot be resumed, but the
// exact saved work can use the existing settled rotation. EndKind is authored
// only after workEndKind rejects mixed cleanup/protocol/storage failures.
func (s *service) limitedInputWork(a AgentSnapshot) bool {
	t := a.Turn
	if !s.unifiedInputs || t == nil || t.Status != "failed" || t.StopIntent == stopIntentUser ||
		(t.EndKind != "max_tokens" && t.EndKind != "max_turn_requests") {
		return false
	}
	v := s.store.continuationStatus(a.MemberIdentity)
	return v != nil && v.State != "blocked" && v.AutoResumeAttempts < 3 &&
		v.WorkID == t.WorkID && v.Execution == workExecution(t)
}

func (b dshBackend) activity(id MemberIdentity, query activityRead) (backendActivity, error) {
	// Only membership validation belongs under the business lock. Model
	// snapshot/redaction and bounded diagnostic I/O are independent observations.
	b.store.mu.Lock()
	path, err := b.store.dshPath(id, "dsh-turn.json", false)
	live, wasLive := b.store.activeSessions.Load(id)
	b.store.mu.Unlock()
	if err != nil {
		return backendActivity{}, err
	}
	var reader activeSessionOutput
	if wasLive {
		reader = live.(activeSessionOutput)
	}
	result := readBackendActivity(path, reader, query)

	// Removal, replacement, shutdown or a live-turn change during the read
	// cannot publish an orphaned or mislabeled private snapshot.
	b.store.mu.Lock()
	_, err = b.store.dshPath(id, "dsh-turn.json", false)
	current, isLive := b.store.activeSessions.Load(id)
	b.store.mu.Unlock()
	if err != nil {
		return backendActivity{}, err
	}
	if wasLive != isLive || wasLive && current != live {
		return backendActivity{}, ErrConflict
	}
	return result, nil
}

func readBackendActivity(path string, live activeSessionOutput, query activityRead) backendActivity {
	var result backendActivity
	if live != nil {
		result.current = live.currentActivity()
	}
	if live != nil || query.active {
		if result.current == nil {
			result.current = &backendDiagnostic{}
		}
		if result.current.Result.Events == nil {
			result.current.Result.Events = []dsh.ActivityEvent{}
		}
		if query.omitPrevious {
			return result
		}
	}
	var output backendDiagnostic
	if err := readSnapshot(path, &output, maxPrivateFileBytes); err != nil {
		if result.current == nil && !errors.Is(err, os.ErrNotExist) {
			result.error = "私有输出暂不可读：" + err.Error()
		}
		return result
	}
	r := &output.Result
	if result.current != nil {
		// Only the previous reply belongs beside a live turn. Never replay
		// its timeline, tool payloads or errors as current diagnostics.
		if r.Text == "" || output.TurnNumber != 0 && output.TurnNumber != query.previousTurn {
			return result
		}
		result.last = &backendDiagnostic{Result: dsh.TurnResult{Text: r.Text, TextTruncated: r.TextTruncated, Events: []dsh.ActivityEvent{}}}
		return result
	}
	if r.Events == nil {
		r.Events = []dsh.ActivityEvent{}
	}
	info, err := os.Stat(path)
	if err != nil {
		result.error = "私有输出时间不可读：" + err.Error()
		return result
	}
	updated := info.ModTime().UTC()
	result.last, result.updated = &output, &updated
	return result
}

func (s *dshSession) currentActivity() *backendDiagnostic {
	var result dsh.TurnResult
	var active bool
	if s.runtime != nil {
		result, active = s.runtime.Activity()
	} else if reader, ok := s.component.(agent.ActivityReader); ok {
		result, active = reader.Activity()
	}
	if !active {
		result = dsh.TurnResult{}
	}
	output := &backendDiagnostic{Result: result}
	now := time.Now()
	if started := s.activityStart.Load(); started != nil {
		output.ElapsedMS = max(1, now.Sub(*started).Milliseconds())
	}
	// Snapshot tool pointers can be shared with later readers.
	cloned := false
	for i, event := range result.Events {
		if event.Tool != nil && !event.Tool.Started.IsZero() {
			if !cloned {
				output.Result.Events = slices.Clone(result.Events)
				cloned = true
			}
			tool := *event.Tool
			tool.TrackTime(tool.Started, now)
			output.Result.Events[i].Tool = &tool
		}
	}
	return output
}

func checkSessionGenerationSettled(path string) error {
	return checkGenerationExit(path, savedFactory(path))
}

func checkGenerationExit(path string, factory agent.Factory) error {
	return errors.Join(checkComputerFence(filepath.Join(filepath.Dir(path), "computer-execution.json"), filepath.Base(path)), factory.CheckReset(path))
}
func isSessionGenerationEntry(name string) bool {
	return name == "session.json.dsh" || strings.HasPrefix(name, "session.json.dsh-")
}

// Historical snapshots store safe strings rather than live errors. Only the
// adapter recognizes its known provider messages; arbitrary text is not shown.
func backendModelNotice(text string) *ExecutionNotice {
	switch {
	case strings.Contains(text, dsh.ErrQuotaExceeded.Error()):
		return &ExecutionNotice{Code: "model_quota_exhausted", Message: "模型账号额度不足，请检查账号账单或更换模型连接。"}
	case strings.Contains(text, dsh.ErrAuthentication.Error()):
		return &ExecutionNotice{Code: "model_authentication", Message: "模型连接验证失败，请在设置中检查模型凭据。"}
	case strings.Contains(text, dsh.ErrRateLimited.Error()):
		return &ExecutionNotice{Code: "model_rate_limited", Message: "模型服务请求受限，请稍后重试。"}
	case strings.Contains(text, dsh.ErrModelNotFound.Error()):
		return &ExecutionNotice{Code: "model_not_found", Message: "当前模型不可用，请在设置中检查或更换模型。"}
	}
	return nil
}

func initialSessionGeneration(opts SessionOptions) string {
	return filepath.Base(dshStateDir(opts.StatePath))
}
