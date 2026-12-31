package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/app/agents"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/calendar"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/web"
)

type ServiceInfo = identity.ServiceInfo

// Only these explicit DTOs cross HTTP. Actor addresses remain in the service.
type apiRequest struct {
	Calendar             json.RawMessage `json:"calendar,omitempty"`
	CalendarExecution    string          `json:"calendar_execution,omitempty"`
	CalendarBusinessView bool            `json:"calendar_business_view,omitempty"`

	Mentions         []MessageMention      `json:"mentions,omitempty"`
	Attachments      []RoomAttachmentInput `json:"attachments,omitempty"`
	automatic        bool
	recovering       bool
	automaticInbox   *InboxStatus
	automaticInputs  *unifiedInputStatus
	internalPause    bool
	expectedPause    *uint64
	environmentID    string
	environmentOwner string
	OperationID      string `json:"operation_id,omitempty"`
	FromGeneration   string `json:"from_generation,omitempty"`
	RotationReason   string `json:"rotation_reason,omitempty"`
	ContinueRotation bool   `json:"continue_rotation,omitempty"`
	rotationLocked   bool

	ServiceInfo
	Caller             Caller                        `json:"caller"`
	TurnNumber         uint64                        `json:"turn_number,omitempty"`
	WorkID             string                        `json:"work_id,omitempty"`
	ExpectedRevision   uint64                        `json:"expected_revision,omitempty"`
	ExecutionID        uint64                        `json:"execution_id,omitempty"`
	Policy             *PolicyChange                 `json:"policy,omitempty"`
	ActionResolve      *actionResolveRequest         `json:"action_resolve,omitempty"`
	Tool               string                        `json:"tool,omitempty"` // optional exact platform entry for managed actions
	ReferenceAction    *agentActionRequest           `json:"action_request,omitempty"`
	Progress           *agentProgressChange          `json:"progress,omitempty"`
	InstructionStatus  *agentInstructionStatusChange `json:"instruction_status,omitempty"`
	Followup           *followupRequest              `json:"followup,omitempty"`
	Question           *followupQuestionChange       `json:"question,omitempty"`
	FollowupReply      *followupReplyChange          `json:"followup_reply,omitempty"`
	Instruction        *followupInstructionChange    `json:"instruction,omitempty"`
	ConversationPolicy *agentPolicyChange            `json:"conversation_policy,omitempty"`
	AgentID            string                        `json:"agent_id,omitempty"`
	MembershipID       string                        `json:"membership_id,omitempty"`
	Runner             RunnerConfig                  `json:"runner,omitempty"`
	BrowserRetrySeq    uint64                        `json:"browser_retry_seq,omitempty"`
	ClientMessageID    string                        `json:"client_message_id,omitempty"`
	Text               string                        `json:"text,omitempty"`
	PlanTasks          bool                          `json:"plan_tasks,omitempty"`
	ReplyTo            uint64                        `json:"reply_to,omitempty"`
	Mode               ReadMode                      `json:"mode,omitempty"`
	Latest             int                           `json:"latest,omitempty"`
	InboxHistoryCursor string                        `json:"history_cursor,omitempty"`
	After              *uint64                       `json:"after,omitempty"`
	SnapshotSeq        *uint64                       `json:"snapshot_seq,omitempty"`
	Limit              int                           `json:"limit,omitempty"`
	Peek               bool                          `json:"peek,omitempty"`
	ReadReceipt        string                        `json:"read_receipt,omitempty"`
	Retry              bool                          `json:"retry,omitempty"`
	Cancel             bool                          `json:"cancel,omitempty"`
	Resume             bool                          `json:"resume,omitempty"`
	RestartID          string                        `json:"restart_id,omitempty"`
	PreviousRestartID  string                        `json:"previous_restart_id,omitempty"`
}

type serviceMember struct {
	Remote            *remoteMemberView `json:"remote,omitempty"`
	BrowserConfirming bool              `json:"browser_confirming,omitempty"`
	AgentName         string            `json:"agent_name"`
	MemberInfo
	Status       string         `json:"status"`
	Notification *UnreadChanged `json:"notification"`
	Execution    *MemberStatus  `json:"execution,omitempty"`
}

type serviceMembers struct {
	ServiceInfo
	IsDirect   bool               `json:"is_direct"`
	LatestSeq  uint64             `json:"latest_seq"`
	Revision   uint64             `json:"revision"`
	Committing bool               `json:"committing"`
	WriteError string             `json:"write_error,omitempty"`
	Members    []serviceMember    `json:"members"`
	Restart    *discussionRestart `json:"discussion_restart,omitempty"`
}

type apiError struct {
	CodePreflight   *collaboration.CodePreflight `json:"code_preflight,omitempty"`
	Launch          *collaborationLaunchView     `json:"launch,omitempty"`
	TaskID          string                       `json:"task_id,omitempty"`
	RunID           string                       `json:"run_id,omitempty"`
	Record          *agentPolicyRecord           `json:"record,omitempty"`
	Outcome         string                       `json:"outcome,omitempty"`
	OperationID     string                       `json:"operation_id,omitempty"`
	Error           string                       `json:"error"` // retained for existing HTTP clients
	Code            string                       `json:"code"`
	Message         string                       `json:"message"`
	Field           string                       `json:"field,omitempty"`
	Reason          string                       `json:"reason,omitempty"`
	ExpectedVersion *uint64                      `json:"expected_version,omitempty"`
	ActualVersion   *uint64                      `json:"actual_version,omitempty"`
	Hint            string                       `json:"hint,omitempty"`
	MissingIndices  []int                        `json:"missing_indices,omitempty"`
}

// Published as a pair after installation. Readers never touch actor state.
type roomMessageBoundary struct {
	latestSeq, clearedThrough uint64
}

type service struct {
	asks                     askRegistry
	isTaskRepository         func(string) bool
	planCopies               planCopies
	browserTurns             sync.Map // MemberIdentity -> *browserTurn, only during local browser execution
	browserPrompts           sync.Map // MemberIdentity -> active browser_open call ID
	settleCollaborationTools func(context.Context, MemberIdentity) error
	collaborationLead        MemberIdentity
	collaborationRun         *collaboration.Runner
	collaborationMu          sync.RWMutex
	collaborationRuns        map[string]*collaboration.Runner
	memberConfigs            map[string]serviceConfig
	hostTools                hostToolPolicy
	execution                agent.ExecutionFactory
	executionResources       *executionResources
	ownComputer              *computerController // only explicit single-Room runtime owns this controller
	environment              []string
	calendars                *CalendarService
	ownCalendars             bool
	calendarMu               sync.Mutex
	calendar                 *calendarHandle
	calendarRunning          atomic.Bool

	maintainShared            atomic.Pointer[sharedInboxMaintenance]
	checkWorkspace            func(string) error
	platformGuidance          func() []platforms.GuidanceView
	platformIdentities        func(context.Context, MemberIdentity) ([]platformHumanIdentity, error)
	inputAdapters             map[notification.SourceID]notificationAdapter
	unifiedInputs             bool
	messageBoundary           *atomic.Pointer[roomMessageBoundary]
	updates                   *uiUpdateHub
	updatesDone               chan struct{}
	updatesStop               sync.Once
	ownUpdates                bool
	agentNames                *agentNameRegistry
	models                    *modelExecution
	modelTargets              map[string]modelSessionSnapshot
	access                    *serverAccess
	settings                  *systemSettings
	imageMaterials            imageMaterialConfig
	inboxMode                 string
	inboxExpiry               notification.ExpiryPolicy
	maintainInbox             atomic.Pointer[inboxMaintenance]
	materialAttachments       *materialAttachments
	referenceResolver         followupResolver
	authorizeReceipt          receiptAuthorization
	resolveInboxAdmission     func(context.Context, platform.SourceRef) (json.RawMessage, error)
	inboxAdmissionMu          sync.Mutex
	inboxAdmissionRetry       map[string]time.Time
	inboxAdmissionChecks      map[string]automaticInboxCheck
	referenceCommit           func(context.Context, MemberIdentity, platform.AccessContext, func() (followupEvent, error)) (followupEvent, error)
	referenceSpecs            func(string) []platform.ActionSpec
	inboxMu                   sync.Mutex
	inboxes                   map[string]actorx.Addr
	settleTools               func(context.Context) error // managed platform calls, nil in standalone mode
	beginPlatformMemberChange func(context.Context, MemberIdentity) (func(), error)
	workspaceOperationID      string
	info                      ServiceInfo
	textOnly                  bool // Protected by changes. Restricts new uploads, not historical downloads.
	isDirect                  bool // Immutable Room property; excluded from caller identity.
	store                     *Store
	humanRead                 *humanReadStore
	rt                        *actorx.Runtime
	room                      actorx.Addr
	scheduler                 actorx.Addr
	ctx                       context.Context
	cancel                    context.CancelFunc
	// Management has one retained owner even if its HTTP caller leaves.
	management           sync.Mutex
	changes              sync.RWMutex
	restarting           atomic.Bool
	restart              *discussionRestart // guarded by mu
	cleanup              sync.Mutex
	closing              atomic.Bool
	grantsStopped        atomic.Bool
	grantsFrozen         *atomic.Bool
	mu                   sync.Mutex
	targets              map[string]actorx.Addr
	requests             chan struct{}
	endpoint             string
	cliPath              string
	mergeWindow          time.Duration
	dshTurnTimeout       time.Duration
	maxTurns             uint64
	persistentScheduling bool
	closed               bool
	closeError           error
	dshProfiles          map[string]dshProfile
	uiProfiles           []string
	recovered            []recoveredMember
	memberFactory        func(MemberIdentity, RunnerConfig, *AgentSnapshot) actorx.Actor
}

func newConfiguredService(dir, roomID string, config serviceConfig) (*service, error) {
	return startConfiguredService(dir, roomID, config, defaultSnapshotOps(), (*service).assembleMembers)
}

func (s *service) assembleMembers(state RoomSnapshot) error {
	if err := s.loadMembers(state); err != nil {
		return err
	}
	return s.attachMembers(state)
}

// startConfiguredService establishes resource ownership before assembling members. The
// assembly callback also lets in-package tests inject deterministic Backends.
func startConfiguredService(dir, roomID string, config serviceConfig, ops snapshotOps, assemble func(*service, RoomSnapshot) error) (_ *service, err error) {
	if config.access != nil {
		if _, err := config.access.authorizeSpace(config.access.subject(), config.access.space.SpaceID); err != nil {
			return nil, err
		}
		config.ownerUserID = config.access.space.OwnerUserID
	}
	if config.ownerUserID == "" {
		return nil, ErrIdentity
	}
	if config.platformCatalog == nil {
		config.platformCatalog = emptyPlatformCatalog()
	}
	if config.inputCapabilities == nil {
		config.inputCapabilities = config.platformCatalog.NotificationCapabilities
	}
	mode, err := config.scheduling.effective()
	if err != nil {
		return nil, err
	}
	if config.settings == nil {
		config.settings = defaultSystemSettings()
	}
	if _, err := config.imageMaterials.limits(); err != nil {
		return nil, err
	}
	if err := config.inboxExpiry.Resolved().Validate(); err != nil {
		return nil, err
	}
	if config.maxTurns == 0 {
		config.maxTurns = defaultMaxTurns
	}
	var upgrade *inputUpgradeOptions
	if config.unifiedInputs {
		upgrade = &inputUpgradeOptions{log: config.inputUpgradeLog}
		if config.inputAdapters == nil {
			config.inputAdapters = notificationAdaptersFor(nil, config.platformCatalog)
		}
	}
	if config.platformGuidance == nil {
		config.platformGuidance = platformGuidanceReader(config)
	}

	store, err := openStoreWithCatalog(dir, roomID, upgrade, config.platformCatalog)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = store.Close()
		}
	}()
	store.ops = ops
	store.notificationAdapters = config.inputCapabilities
	store.attachmentStorage().limits = attachmentLimits(config.imageMaterials)
	state, err := store.LoadRoom()
	if errors.Is(err, os.ErrNotExist) {
		instance, idErr := newOpaqueID()
		if idErr != nil {
			return nil, idErr
		}
		state = RoomSnapshot{Version: formatVersion, RoomIdentity: RoomIdentity{RoomID: roomID, RoomInstance: instance}, Messages: []RoomMessage{}, Members: []MemberState{}}
		if config.unifiedInputs {
			state.InputLog = &roomLogRoot{Version: 1, Segments: []roomLogSegment{}}
		}
		err = store.SaveRoom(state)
	}
	if err != nil {
		return nil, err
	}
	if err := store.checkReferenceRoom(state); err != nil {
		return nil, err
	}
	epoch, err := newOpaqueID()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	rt, err := actorx.NewRuntime(ctx, actorx.WithInstanceLimit(2*maxMembers+3))
	if err != nil {
		cancel()
		return nil, err
	}
	defer func() {
		if err != nil {
			cancel()
			_ = rt.Close(context.Background())
		}
	}()
	room, err := NewRoom(store)
	if err != nil {
		return nil, err
	}
	if state.materialDM() {
		store.attachmentStorage().limits = memberMaterialLimits(config.imageMaterials)
		f := config.dshProfiles[state.Members[0].Runner.Profile].remote
		if f != nil && f.materials {
			store.attachmentStorage().acceptsMaterial = f.acceptsMaterial
		}
	}
	room.bindTaskPlan = config.bindTaskPlan
	updates := config.updates
	if updates == nil {
		updates = newUIUpdateHub()
	}
	info := ServiceInfo{RoomIdentity: state.RoomIdentity, ServiceEpoch: epoch}
	collaborationMode := state.Version == collaborationRoomVersion
	boundary := new(atomic.Pointer[roomMessageBoundary])
	publishBoundary := func() {
		boundary.Store(&roomMessageBoundary{latestSeq: room.state.LatestSeq, clearedThrough: room.state.ClearedThrough})
	}
	publishBoundary()
	room.observeMessages = func() {
		publishBoundary()
		updates.mark(roomUIUpdate("messages", info))
		if collaborationMode {
			updates.mark(roomUIUpdate("collaboration", info))
		}
		updates.mark(roomUIUpdate("members", info))
		updates.mark(roomUIUpdate("human_read", info))
		updates.mark(uiUpdate{Topic: "catalog"})
	}
	room.observeCatalog = func() { updates.mark(uiUpdate{Topic: "catalog"}) }
	room.observeMembers = func() {
		updates.mark(roomUIUpdate("members", info))
		if collaborationMode {
			updates.mark(roomUIUpdate("collaboration", info))
		}
	}
	addr, err := rt.Spawn(room)
	if err != nil {
		return nil, err
	}
	grantsFrozen := &atomic.Bool{}
	scheduler, err := rt.Spawn(agents.NewTurnScheduler(state.RoomIdentity, agents.SchedulingMode(mode), grantsFrozen))
	if err != nil {
		return nil, err
	}
	s := &service{collaborationLead: config.collaborationLead, collaborationRun: config.collaborationRun, hostTools: config.hostTools, execution: config.execution, executionResources: config.executionResources, checkWorkspace: config.checkWorkspace, unifiedInputs: state.InputLog != nil, inputAdapters: config.inputAdapters,
		messageBoundary: boundary,
		updates:         updates, updatesDone: make(chan struct{}), ownUpdates: config.updates == nil,
		agentNames:           config.agentNames,
		access:               config.access,
		settings:             config.settings,
		platformIdentities:   config.platformIdentities,
		platformGuidance:     config.platformGuidance,
		isTaskRepository:     config.isTaskRepository,
		workspaceOperationID: config.workspaceOperationID,
		info:                 ServiceInfo{RoomIdentity: state.RoomIdentity, ServiceEpoch: epoch}, isDirect: state.IsDirect, textOnly: state.hasRemoteMember() && !state.materialDM(), store: store,
		rt: rt, room: addr, scheduler: scheduler, ctx: ctx, cancel: cancel,
		inboxes: make(map[string]actorx.Addr), targets: make(map[string]actorx.Addr), requests: make(chan struct{}, 32),
		endpoint: config.endpoint, cliPath: config.cliPath, mergeWindow: config.mergeWindow,
		dshTurnTimeout:       config.dshTurnTimeout,
		imageMaterials:       config.imageMaterials,
		inboxMode:            config.inboxMode,
		inboxExpiry:          config.inboxExpiry,
		maxTurns:             config.maxTurns,
		persistentScheduling: config.persistentScheduling,
		grantsFrozen:         grantsFrozen,
		dshProfiles:          config.dshProfiles,
		environment:          config.environment,
		models:               config.models, modelTargets: config.modelTargets,
		uiProfiles: config.uiProfiles,
	}
	if state.IsDirect {
		s.planCopies.changed = func() { s.invalidate("interactions", MemberIdentity{}) }
		if err := s.planCopies.init(store.dir); err != nil {
			return nil, err
		}
	}
	s.materialAttachments = s.roomMaterialAttachments(nil)
	if s.uiProfiles == nil {
		s.uiProfiles = profileNames(s.dshProfiles)
	}
	s.store.observe = s.invalidate
	s.store.observeExpiry = func(topic string, id MemberIdentity, deadline time.Time) {
		u := roomUIUpdate(topic, s.info)
		u.AgentID, u.MembershipID = id.AgentID, id.MembershipID
		s.updates.at(u, deadline)
	}
	if s.settings != nil && s.ownUpdates {
		s.settings.observe = func() { s.updates.mark(uiUpdate{Topic: "settings"}) }
	}
	s.memberFactory = s.newMember
	operator := config.ownerUserID
	s.humanRead = newHumanReadStore(store.dir, state, operator)
	s.humanRead.observe = func() {
		u := roomUIUpdate("human_read", s.info)
		u.Operator = operator
		s.updates.mark(u)
		s.updates.mark(uiUpdate{Topic: "catalog", Operator: operator})
	}
	if err := s.loadDiscussionRestart(); err != nil {
		return nil, err
	}
	if s.unifiedInputs {
		s.asks.init(store.dir)
		if shared, err := s.store.sharedInputs(false); err != nil {
			return nil, err
		} else if shared != nil {
			shared.service.Store(s)
		}
		for _, member := range state.Members {
			id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
			if _, err := s.inputStorage(id); err != nil {
				return nil, err
			}
		}
	}
	s.calendars = config.calendars
	if s.calendars == nil {
		s.calendars, err = newCalendarService()
		if err != nil {
			return nil, err
		}
		s.ownCalendars = true
	}
	defer func() {
		if err != nil && s.calendarCurrent() != nil {
			_ = s.calendars.retire(context.Background(), s.calendarCurrent())
		}
		if err != nil && s.ownCalendars {
			_ = s.calendars.close(context.Background())
		}
	}()
	if s.isDirect && s.unifiedInputs {
		if _, statErr := os.Stat(filepath.Join(s.store.dir, "calendar", "state.json")); statErr == nil {
			if _, err = s.calendarOwner(true); err != nil {
				return nil, err
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return nil, statErr
		}
	}
	if err := assemble(s, state); err != nil {
		return nil, err
	}
	return s, nil
}

// Closing admission also invalidates streams, before any lifecycle owner waits
// for tools or member settlement. Repeated cleanup cannot close a channel twice.
func (s *service) beginClosing() {
	s.closing.Store(true)
	s.updatesStop.Do(func() {
		if s.updatesDone != nil {
			close(s.updatesDone)
		}
		if s.ownUpdates {
			s.updates.close()
		}
	})
}

// Freeze is nonblocking, so a manager can freeze every Room before joining any
// worker. The scheduler checks the same flag before handing off a queued turn.
func (s *service) freeze() {
	s.beginClosing()
	if s.grantsFrozen != nil {
		s.grantsFrozen.Store(true)
	}
}

func (s *service) close(ctx context.Context) error {
	if s.ownCalendars && s.calendars != nil {
		s.calendars.cancel()
	}
	s.freeze()
	for !s.cleanup.TryLock() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("cleanup wait incomplete (store still owned): %w", ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	defer s.cleanup.Unlock()
	if s.closed {
		return s.closeError
	}
	// All admitted mutations finish before Room and member ownership is joined.
	for !s.changes.TryLock() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("request cleanup incomplete (store still owned): %w", ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	s.changes.Unlock()
	if h := s.calendarCurrent(); h != nil {
		h.retired.Store(true)
		if _, err := h.addr.Call[struct{}](ctx, calendarQuiesce{}); err != nil {
			return err
		}
	}
	if !s.grantsStopped.Load() {
		if _, err := s.scheduler.Call[struct{}](ctx, agents.StopTurnGrants{}); err != nil {
			return fmt.Errorf("scheduler shutdown incomplete (store still owned): %w", err)
		}
		s.grantsStopped.Store(true)
	}
	// A retained rotation may be waiting for an active turn while owning
	// management. Signal cancellation before joining that lifecycle owner.
	s.mu.Lock()
	pending := make(map[string]actorx.Addr, len(s.targets))
	for membership, target := range s.targets {
		pending[membership] = target
	}
	s.mu.Unlock()
	roster, err := s.room.Call[MemberList](ctx, ListMembers{s.info.RoomIdentity})
	if err != nil {
		return err
	}
	for membership, target := range pending {
		if target.IsZero() {
			continue
		}
		// Removed actors are already being canceled by their removal owner.
		for _, member := range roster.Members {
			if member.MembershipID == membership {
				id := MemberIdentity{RoomIdentity: s.info.RoomIdentity, AgentID: member.AgentID, MembershipID: membership}
				_, _ = target.Call[MemberStatus](ctx, ControlMember{MemberIdentity: id, Action: "settle"})
			}
		}
	}
	// Join an admitted add/remove before taking the ownership snapshot.
	for !s.management.TryLock() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("management cleanup incomplete (store still owned): %w", ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	defer s.management.Unlock()

	s.mu.Lock()
	targets := make([]actorx.Addr, 0, len(s.targets))
	for _, target := range s.targets {
		targets = append(targets, target)
	}
	s.mu.Unlock()
	for _, target := range targets {
		_ = target.Stop(nil)
	}
	var cleanupErr error
	for _, target := range targets {
		exit, err := target.Wait(ctx)
		if err != nil {
			return fmt.Errorf("member cleanup incomplete (store still owned): %w", err)
		}
		cleanupErr = errors.Join(cleanupErr, exit.Reason)
	}
	for _, run := range s.collaborationExecutions() {
		if err := run.Close(ctx); err != nil {
			return err
		}
	}
	if s.ownComputer != nil {
		if err := s.ownComputer.closeContext(ctx); err != nil {
			return err
		}
	}
	if h := s.calendarCurrent(); h != nil {
		if err := s.calendars.retire(ctx, h); err != nil {
			return err
		}
	}
	if s.ownCalendars {
		if err := s.calendars.close(ctx); err != nil {
			return err
		}
	}
	s.inboxMu.Lock()
	for membership := range s.inboxes {
		if err := s.stopInboxLocked(ctx, membership); err != nil {
			if _, owned := s.inboxes[membership]; owned {
				s.inboxMu.Unlock()
				return err
			}
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}
	s.inboxMu.Unlock()
	_ = s.scheduler.Stop(nil)
	schedulerExit, err := s.scheduler.Wait(ctx)
	if err != nil {
		return fmt.Errorf("scheduler cleanup incomplete (store still owned): %w", err)
	}
	cleanupErr = errors.Join(cleanupErr, schedulerExit.Reason)
	_ = s.room.Stop(nil)
	exit, err := s.room.Wait(ctx)
	if err != nil {
		return fmt.Errorf("Room cleanup incomplete (store still owned): %w", err)
	}
	cleanupErr = errors.Join(cleanupErr, exit.Reason)
	if err := s.rt.Close(ctx); err != nil {
		return fmt.Errorf("cleanup incomplete (store still owned): %w", err)
	}
	if err := s.store.closeInputOwners(ctx); err != nil {
		return fmt.Errorf("input cleanup incomplete (store still owned): %w", err)
	}
	s.cancel()
	s.closed = true
	s.closeError = errors.Join(cleanupErr, s.planCopies.close(), s.store.Close())
	return s.closeError
}

func (s *service) target(id string) actorx.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.targets[id]
}

func (s *service) setTarget(id string, addr actorx.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if addr.IsZero() {
		delete(s.targets, id)
	} else {
		s.targets[id] = addr
	}
	s.invalidate("members", MemberIdentity{RoomIdentity: s.info.RoomIdentity})
}

func (s *service) members(ctx context.Context) (serviceMembers, error) {
	list, err := s.room.Call[MemberList](ctx, ListMembers{s.info.RoomIdentity})
	if err != nil {
		return serviceMembers{}, err
	}
	result := serviceMembers{ServiceInfo: s.info, IsDirect: list.IsDirect, LatestSeq: list.LatestSeq, Revision: list.Revision,
		Committing: list.Committing, WriteError: list.WriteError, Members: make([]serviceMember, 0, len(list.Members))}
	result.Restart = s.discussionRestartStatus()
	for _, m := range list.Members {
		item := serviceMember{MemberInfo: m, Status: "detached", AgentName: s.agentName(m.AgentID, m.MembershipID)}
		target := s.target(m.MembershipID)
		if !target.IsZero() {
			id := MemberIdentity{RoomIdentity: s.info.RoomIdentity, AgentID: m.AgentID, MembershipID: m.MembershipID}
			if list.IsDirect {
				_, item.BrowserConfirming = s.browserPrompts.Load(id)
			}
			inspectCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
			status, inspectErr := target.Call[MemberStatus](inspectCtx, InspectMember{id})
			cancel()
			if inspectErr == nil {
				status.describeContextOverflow(s.store, id, list.LatestSeq)
				item.Status, item.Notification, item.Execution = status.Status, status.Notification, &status
			} else if errors.Is(inspectErr, context.DeadlineExceeded) {
				item.Status = "status_delayed"
				item.Execution = &MemberStatus{Status: item.Status, Notice: executionNotice(MemberStatus{Status: item.Status}, nil)}
			} else {
				item.Status = "unavailable"
			}
		}
		if m.Runner.Device != "" {
			profile, _ := s.memberProfile(m.Runner.Profile)
			item.Remote = profile.remote.memberDetails(s.store.dir, item.Execution)
		}
		result.Members = append(result.Members, item)
	}
	return result, nil
}

func (s *service) add(req apiRequest) (MemberInfo, error) {
	if !s.management.TryLock() {
		return MemberInfo{}, ErrBusy
	}
	defer s.management.Unlock()
	return s.addLocked(req)
}

func (s *service) addLocked(req apiRequest) (MemberInfo, error) {
	if s.closing.Load() {
		return MemberInfo{}, ErrClosing
	}
	if !validText(req.AgentID) {
		return MemberInfo{}, ErrRequest
	}
	if !req.Runner.valid() {
		return MemberInfo{}, ErrRequest
	}
	if _, ok := s.dshProfiles[req.Runner.Profile]; !ok {
		return MemberInfo{}, fmt.Errorf("%w: DSH profile %q unavailable; configure serve --dsh-config", ErrRequest, req.Runner.Profile)
	}
	if s.endpoint == "" || s.cliPath == "" {
		return MemberInfo{}, fmt.Errorf("DSH member CLI environment unavailable")
	}
	// Callers can reconcile a timed-out add by listing or retrying its AgentID.
	list, err := s.room.Call[MemberList](s.ctx, ListMembers{s.info.RoomIdentity})
	if err != nil {
		return MemberInfo{}, err
	}
	for _, m := range list.Members {
		if m.AgentID == req.AgentID {
			if m.Runner == req.Runner && !s.target(m.MembershipID).IsZero() {
				return m, nil
			}
			return MemberInfo{}, ErrConflict
		}
	}
	if list.IsDirect {
		return MemberInfo{}, fmt.Errorf("%w: direct conversation membership is fixed", ErrConflict)
	}
	if len(list.Members) >= maxMembers {
		return MemberInfo{}, ErrCapacity
	}
	generation, err := newOpaqueID()
	if err != nil {
		return MemberInfo{}, err
	}
	id := MemberIdentity{RoomIdentity: s.info.RoomIdentity, AgentID: req.AgentID, MembershipID: generation}
	target, err := s.spawnMember(id, req.Runner, nil)
	if err != nil {
		return MemberInfo{}, err
	}
	s.setTarget(generation, target)
	member, err := s.room.Call[MemberInfo](s.ctx, AddMember{MemberIdentity: id, Runner: req.Runner, Target: target})
	if err != nil {
		// No request deadline can abandon a successful registration. Shutdown
		// joins the whole Runtime if the service lifetime has ended.
		_ = target.Stop(nil)
		_, _ = target.Wait(s.ctx)
		s.setTarget(generation, actorx.Addr{})
	}
	return member, err
}

func (s *service) toolEnv(id MemberIdentity) []string {
	inherited := s.environment
	if inherited == nil {
		inherited = os.Environ()
	}
	env := make([]string, 0, len(inherited)+6)
	for _, entry := range inherited {
		if !isRoomToolEnv(entry) {
			env = append(env, entry)
		}
	}
	if s.hostTools.restricted {
		env = append(env, "TEAMX_TOOL_CONTRACT="+sharedToolsContract)
	}
	return append(env, "TEAMX_ENDPOINT="+s.endpoint, "TEAMX_ROOM_ID="+id.RoomID, "TEAMX_ROOM_INSTANCE="+id.RoomInstance,
		"TEAMX_SERVICE_EPOCH="+s.info.ServiceEpoch, "TEAMX_AGENT_ID="+id.AgentID, "TEAMX_MEMBERSHIP_ID="+id.MembershipID)
}

func (s *service) control(ctx context.Context, req apiRequest, action string) (MemberStatus, error) {
	if s.closing.Load() {
		return MemberStatus{}, ErrClosing
	}
	list, err := s.room.Call[MemberList](ctx, ListMembers{s.info.RoomIdentity})
	if err != nil {
		return MemberStatus{}, err
	}
	for _, member := range list.Members {
		if member.AgentID == req.AgentID && member.MembershipID == req.MembershipID {
			if action == "rotate" {
				if !s.hasProfile(member.Runner.Profile) {
					return MemberStatus{}, fmt.Errorf("%w: DSH profile unavailable", ErrRequest)
				}
			}
			id := MemberIdentity{RoomIdentity: s.info.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
			if action == "inbox_continue" {
				if err := s.checkSessionRecovery(id); err != nil {
					return MemberStatus{}, err
				}
			}

			reset := action == "rotate"
			var execution MemberStatus
			if reset || action == "enable" {
				execution, err = s.target(member.MembershipID).Call[MemberStatus](ctx, InspectMember{id})
				if err != nil {
					return MemberStatus{}, err
				}
			}
			var enableOperation string
			if action == "enable" {
				if r := execution.Rotation; r != nil && r.Phase != "completed" {
					if r.Status != "failed" || r.managed {
						return execution, rotationDiagnostic(r)
					}
					enableOperation, req.recovering = r.OperationID, r.recovery
				}
				if execution.Active {
					return MemberStatus{}, ErrBusy
				}
				reset = execution.SessionResetRequired || enableOperation != ""
			}
			var lease *rotationLease
			var rotationReplenish bool
			if reset {
				if action == "rotate" && req.OperationID != "" && execution.Rotation != nil && execution.Rotation.OperationID == req.OperationID {
					r := execution.Rotation
					rotationReplenish = r.Replenish
					reason := req.RotationReason
					if reason == "" {
						reason = "manual"
					}
					if r.FromGeneration != req.FromGeneration || r.Reason != reason {
						return execution, ErrConflict
					}
					// Actor validates all fixed parameters even on an observation/retry.
					if r.Status != "failed" || !req.ContinueRotation {
						return s.target(member.MembershipID).Call[MemberStatus](ctx, ControlMember{MemberIdentity: id, Action: "rotate", OperationID: req.OperationID, FromGeneration: req.FromGeneration, Reason: req.RotationReason, Cancel: req.Cancel, Resume: req.Resume, Replenish: r.Replenish})
					}
				}
				// A pre-release interruption permits an in-place resume. Check
				// transfer before a manual rotation can strand that work.
				pending := execution.WorkContinuation != nil && execution.Agent != nil &&
					execution.Agent.Turn != nil && execution.Agent.Turn.EndKind == "member_work_pending"
				checkTransfer := action == "rotate" && (req.automatic || pending) || execution.SessionResetRequired && !req.automatic
				if s.unifiedInputs && member.Runner.Device != "" && checkTransfer {
					from := req.FromGeneration
					if !req.automatic && pending {
						from = execution.CurrentGeneration
					} else if !req.automatic {
						from = execution.SessionGeneration
					}
					if err := s.checkMemberTransfer(id, member.Runner, from, req.automatic, req.recovering); err != nil {
						return execution, err
					}
				}
				if !req.rotationLocked && !s.management.TryLock() {
					return execution, ErrBusy
				}
				releaseManagement := func() {
					if !req.rotationLocked {
						s.management.Unlock()
					}
				}
				var releasePlatform func()
				lease = &rotationLease{enableOperation: enableOperation, gateDone: make(chan struct{}), release: func() {
					if releasePlatform != nil {
						releasePlatform()
					}
					releaseManagement()
				}}
				lease.begin = func(taskCtx context.Context) error {
					if s.closing.Load() {
						return ErrClosing
					}
					var err error
					if s.beginPlatformMemberChange != nil {
						releasePlatform, err = s.beginPlatformMemberChange(taskCtx, id)
					}
					if err == nil && (req.recovering || s.unifiedInputs && s.store.continuationStatus(id) != nil) {
						err = s.checkSessionRecovery(id)
					}
					return err
				}
			}

			state := UnreadChanged{MemberIdentity: id, Revision: list.Revision, LatestSeq: list.LatestSeq,
				NewestUnreadSeq: member.NewestUnreadSeq, UnreadCount: member.UnreadCount}
			callCtx := ctx
			if lease != nil && s.ctx != nil {
				callCtx = s.ctx
			}
			if action == "rotate" && req.automatic && !req.recovering && s.unifiedInputs {
				inputs, err := s.inputStatus(callCtx, id)
				if err != nil {
					lease.close()
					return MemberStatus{}, fmt.Errorf("rotation input status: %w", err)
				}
				req.automaticInputs = &inputs
			}
			stopName := ""
			if action == "cancel" && !list.IsDirect {
				stopName = s.agentName(id.AgentID, id.MembershipID)
			}
			result, err := s.target(member.MembershipID).Call[MemberStatus](callCtx, ControlMember{MemberIdentity: id, Action: action,
				ExecutionID: req.ExecutionID, WorkID: req.WorkID, ExpectedRevision: req.ExpectedRevision, stopActor: req.Caller.Author, stopName: stopName, environmentID: req.environmentID, environmentOwner: req.environmentOwner,
				automatic: req.automatic, recovering: req.recovering, automaticInbox: req.automaticInbox, automaticInputs: req.automaticInputs, Retry: req.Retry, Cancel: req.Cancel, Resume: req.Resume, State: state, OperationID: req.OperationID, FromGeneration: req.FromGeneration, Reason: req.RotationReason, ContinueRotation: req.ContinueRotation, Replenish: rotationReplenish, lease: lease, internalPause: req.internalPause, expectedPause: req.expectedPause})
			if err != nil {
				lease.close()
			}
			return result, err
		}
	}
	return MemberStatus{}, ErrIdentity
}

func (s *service) remove(req apiRequest) (MemberInfo, error) {
	if !s.management.TryLock() {
		return MemberInfo{}, ErrBusy
	}
	defer s.management.Unlock()
	return s.removeLocked(req)
}

func (s *service) removeLocked(req apiRequest) (MemberInfo, error) {
	if s.closing.Load() {
		return MemberInfo{}, ErrClosing
	}
	if s.isDirect {
		return MemberInfo{}, fmt.Errorf("%w: delete the direct conversation instead of removing its agent", ErrConflict)
	}
	id := MemberIdentity{RoomIdentity: s.info.RoomIdentity, AgentID: req.AgentID, MembershipID: req.MembershipID}

	if s.beginPlatformMemberChange != nil {
		release, err := s.beginPlatformMemberChange(s.ctx, id)
		if err != nil {
			return MemberInfo{}, err
		}
		defer release()
	}
	if x := s.computerMembers(); x != nil {
		if err := x.retire(s.ctx, id); err != nil {
			return MemberInfo{}, err
		}
	}
	if err := s.closeSharedMember(s.ctx, id); err != nil {
		return MemberInfo{}, err
	}
	s.inboxMu.Lock()
	removed, err := s.room.Call[MemberInfo](s.ctx, RemoveMember{id})
	if err != nil {
		s.inboxMu.Unlock()
		return MemberInfo{}, err
	}
	inboxErr := s.stopInboxLocked(s.ctx, req.MembershipID)
	// A member-owned reconciliation task may be waiting for inboxMu. Release
	// it before joining the member; the Room table now rejects all old calls.
	s.inboxMu.Unlock()
	return removed, errors.Join(inboxErr, s.settleMemberRemoval(req.MembershipID))
}

// Keep failed or unfinished cleanup owned so a batch retry cannot open a new
// team while an already unregistered member is still executing.
func (s *service) settleMemberRemoval(membershipID string) error {
	target := s.target(membershipID)
	if !target.IsZero() {
		_ = target.Stop(nil)
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		exit, err := target.Wait(ctx)
		if err != nil {
			return fmt.Errorf("member removed; cleanup incomplete: %w", err)
		}
		if !backendCleanupSettled(exit.Reason) {
			return fmt.Errorf("member removed; cleanup failed: %w", exit.Reason)
		}
		s.setTarget(membershipID, actorx.Addr{})
	}
	return s.store.retireMemberInputs(s.ctx, membershipID)
}

func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.access != nil && !s.access.ownsRequest(r) {
		accessError(w, 403, "identity_mismatch")
		return
	}
	if r.URL.Path == "/v1/setup" && r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"setup_required":false}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if s.closing.Load() {
		writeAPIError(w, ErrClosing)
		return
	}
	if !sameOrigin(r) {
		writeAPIError(w, ErrIdentity)
		return
	}
	if r.URL.Path == "/v1/updates" {
		s.serveUIUpdates(w, r)
		return
	}
	select {
	case s.requests <- struct{}{}:
		defer func() { <-s.requests }()
	default:
		writeAPIError(w, ErrBusy)
		return
	}
	if r.URL.Path == "/v1/workspace/files" || strings.HasPrefix(r.URL.Path, "/v1/workspace/files/") {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		writeWorkspaceFileError(w, fileError("workspace_source_unavailable"))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/attachments/") {
		s.serveRoomAttachments(w, r)
		return
	}
	if r.URL.Path == "/v1/ask/answer" {
		s.serveAskAnswer(w, r)
		return
	}
	if r.URL.Path == "/v1/inputs" {
		s.serveInputCLI(w, r)
		return
	}
	if s.serveUI(w, r) || web.Serve(w, r) {
		return
	}
	if r.URL.Path == "/v1/info" && r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(struct {
			ServiceInfo
			settingsView
			IsDirect    bool                 `json:"is_direct"`
			Attachments roomAttachmentLimits `json:"attachments"`
		}{s.info, s.settings.snapshot().settingsView, s.isDirect, s.store.attachmentStorage().currentLimits()})
		return
	}
	if r.URL.Path == "/v1/settings" || r.URL.Path == "/v1/settings/save" {
		serveSystemSettings(w, r, s.settings, s.info)
		return
	}
	if r.URL.Path == "/v1/members/computer" && s.computerMembers() != nil {
		serveMemberComputer(w, r, s.computerMembers())
		return
	}
	if r.URL.Path == "/v1/computer" || strings.HasPrefix(r.URL.Path, "/v1/computer/") {
		serveComputer(w, r, s.settings.computer)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/v1/human-read/state" || r.URL.Path == "/v1/human-read/confirm" {
		s.serveHumanRead(w, r)
		return
	}
	var req apiRequest
	bodyLimit := int64(128 << 10)
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bodyLimit))
	if err != nil {
		writeAPIError(w, invalidField("", "request body exceeds limit or could not be read"))
		return
	}
	if err := decodeRequestJSON(string(data), &req); err != nil {
		writeAPIError(w, err)
		return
	}
	if req.ServiceInfo != s.info {
		writeAPIError(w, &requestDiagnostic{cause: ErrIdentity, Field: "binding", Message: "Room instance or service binding is unavailable", Hint: "Use the current bound Room context; do not reuse an old service identity."})
		return
	}
	if !validText(req.Caller.ID) || (req.Caller.Kind != "agent" && req.Caller.Kind != "human") ||
		(req.Caller.Kind == "human" && req.Caller.MembershipID != "") {
		writeAPIError(w, ErrIdentity)
		return
	}
	// Validate member tools even for observation endpoints. A removed or old
	// generation must not regain access via a query that omits a Room call.
	if req.Caller.Kind == "agent" {
		list, err := s.room.Call[MemberList](r.Context(), ListMembers{s.info.RoomIdentity})
		if err != nil {
			writeAPIError(w, err)
			return
		}
		found := false
		for _, m := range list.Members {
			if m.AgentID == req.Caller.ID && m.MembershipID == req.Caller.MembershipID {
				found = true
				break
			}
		}
		if !found {
			writeAPIError(w, ErrIdentity)
			return
		}
		if !agentRuntimePath(r.URL.Path) {
			writeAPIError(w, ErrIdentity)
			return
		}

	}
	var result any
	err = nil
	// Drain already admitted mutations before a restart establishes its
	// boundary. Observation remains available while the background owner works.
	if r.URL.Path != "/v1/discussion/restart" && r.URL.Path != "/v1/member/list" && r.URL.Path != "/v1/member/activity" &&
		!(r.URL.Path == "/v1/read" && req.Caller.Kind == "human") {
		s.changes.RLock()
		defer s.changes.RUnlock()
		if s.closing.Load() {
			writeAPIError(w, ErrClosing)
			return
		}
		if s.restarting.Load() && r.URL.Path != "/v1/member/pause" && r.URL.Path != "/v1/member/session/status" {
			writeAPIError(w, fmt.Errorf("%w: discussion restart in progress", ErrBusy))
			return
		}
	}
	switch r.URL.Path {
	case "/v1/calendar/list", "/v1/calendar/get", "/v1/calendar/update", "/v1/calendar/claim", "/v1/calendar/finish":
		result, err = s.calendarHTTPCall(r.Context(), strings.TrimPrefix(r.URL.Path, "/v1/calendar/"), req)
	case "/v1/matters/list", "/v1/matters/read", "/v1/matters/update", "/v1/matters/sources", "/v1/matters/source", "/v1/matters/resolve", "/v1/matters/ensure", "/v1/matters/notify", "/v1/matters/reply", "/v1/matters/instruct", "/v1/matters/instruction-status":
		result, err = s.memberFollowups(r.Context(), req, r.URL.Path)
	case "/v1/policy/read", "/v1/policy/update", "/v1/policy/publish":
		result, err = s.memberPolicy(r.Context(), req, map[string]string{"/v1/policy/read": "read", "/v1/policy/update": "update", "/v1/policy/publish": "publish"}[r.URL.Path])
	case "/v1/inbox/read", "/v1/inbox/confirm":
		result, err = s.memberInbox(r.Context(), req, map[string]string{"/v1/inbox/read": "read", "/v1/inbox/confirm": "confirm"}[r.URL.Path])
	case "/v1/discussion/restart":
		result, err = s.startDiscussionRestart(req)
	case "/v1/messages/clear":
		if req.SnapshotSeq == nil {
			err = ErrRequest
		} else {
			result, err = s.room.Call[ClearReceipt](r.Context(), ClearMessages{RoomIdentity: req.RoomIdentity,
				Caller: req.Caller, ThroughSeq: *req.SnapshotSeq})
		}
	case "/v1/member/add":
		result, err = s.add(req)
	case "/v1/member/remove":
		result, err = s.remove(req)
	case "/v1/member/list":
		result, err = s.members(r.Context())
	case "/v1/member/inbox":
		w.Header().Set("Cache-Control", "no-store")
		result, err = s.previewInbox(r.Context(), req)
	case "/v1/member/inbox/status":
		w.Header().Set("Cache-Control", "no-store")
		result, err = s.inspectInbox(r.Context(), req)
	case "/v1/member/activity":
		w.Header().Set("Cache-Control", "no-store")
		result, err = s.memberActivity(r.Context(), req)
	case "/v1/member/run":
		// Operator intent: continue, replenishing exhausted turns and safely
		// rotating a disabled Session when necessary. Internal run stays strict.
		result, err = s.control(r.Context(), req, "enable")
	case "/v1/member/inbox/continue":
		result, err = s.control(r.Context(), req, "inbox_continue")
	case "/v1/member/pause":
		result, err = s.control(r.Context(), req, "pause")
	case "/v1/member/cancel":
		result, err = s.control(r.Context(), req, "cancel")
	case "/v1/member/session/status":
		id := MemberIdentity{RoomIdentity: s.info.RoomIdentity, AgentID: req.AgentID, MembershipID: req.MembershipID}
		result, err = s.target(req.MembershipID).Call[MemberStatus](r.Context(), InspectMember{id})
	case "/v1/member/session/rotate":
		if !validRestartID(req.OperationID) || !validSessionGeneration(req.FromGeneration) {
			err = fmt.Errorf("%w: rotation requires operation_id and from_generation", ErrRequest)
		} else {
			result, err = s.rotateSession(r.Context(), req)
		}
	case "/v1/send":
		if req.BrowserRetrySeq != 0 {
			if req.Caller.Kind != "human" || req.ClientMessageID != "" || req.Text != "" || req.ReplyTo != 0 || req.PlanTasks || len(req.Attachments)+len(req.Mentions) != 0 {
				err = ErrRequest
				break
			}
			result, err = callRoomWrite[PostReceipt](r.Context(), s.room, PostMessage{RoomIdentity: req.RoomIdentity, Caller: req.Caller, browserRetrySeq: req.BrowserRetrySeq})
			break
		}
		if len(req.Attachments) > 0 && !s.attachmentHTTPIdentity(r, req.ServiceInfo, req.Caller) {
			err = ErrIdentity
			break
		}
		result, err = s.postMessage(r.Context(), PostMessage{RoomIdentity: req.RoomIdentity, Caller: req.Caller,
			localInput: s.localReplyInput(req.Caller), ClientMessageID: req.ClientMessageID, Text: req.Text, ReplyTo: req.ReplyTo, PlanTasks: req.PlanTasks, Mentions: req.Mentions, Attachments: req.Attachments, inferMentions: len(req.Mentions) == 0,
			WorkspaceRootID: requestWorkspaceRoot(r, req.ServiceInfo, req.Caller), browserReplySeq: s.browserReplySeq(req.Caller)})
		if err == nil && req.Caller.Kind == "human" && req.ReplyTo != 0 && s.collaborationLead != (MemberIdentity{}) {
			// Public receipt is already committed. Delivery retries from maintenance.
			_ = s.syncAllCollaborationAnswers(r.Context())
		}
	case "/v1/read":
		if s.unifiedInputs && req.Caller.Kind == "agent" && req.Mode == ReadUnread {
			err = ErrVersion
			break
		}
		result, err = s.room.Call[ReadPage](r.Context(), ReadMessages{RoomIdentity: req.RoomIdentity, Caller: req.Caller,
			Mode: req.Mode, Latest: req.Latest, After: req.After, SnapshotSeq: req.SnapshotSeq, Limit: req.Limit, Peek: req.Peek,
			PublicTimeline: req.Caller.Kind == "human"})
		if err == nil {
			result = s.labelMessage(result.(ReadPage))
		}
	case "/v1/read/confirm":
		if s.unifiedInputs {
			err = ErrVersion
			break
		}
		if req.Caller.Kind != "agent" {
			err = ErrIdentity
			break
		}
		result, err = callRoomWrite[ReadConfirmation](r.Context(), s.room, ConfirmRead{MemberIdentity: MemberIdentity{
			RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}, ReadReceipt: req.ReadReceipt})
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

func writeAPIError(w http.ResponseWriter, err error) {
	var diagnostic *requestDiagnostic
	errors.As(err, &diagnostic)
	var launchError *collaborationLaunchError
	errors.As(err, &launchError)
	writeFailure := func(status int, failure apiError) {
		if diagnostic != nil {
			failure.Outcome, failure.OperationID, failure.Record = diagnostic.Outcome, diagnostic.OperationID, diagnostic.Record
			failure.Error, failure.Message = diagnostic.Error(), diagnostic.Message
			failure.Field, failure.ExpectedVersion, failure.ActualVersion, failure.Hint = diagnostic.Field, diagnostic.ExpectedVersion, diagnostic.ActualVersion, diagnostic.Hint
			failure.Reason = diagnostic.Reason
			failure.MissingIndices = diagnostic.MissingIndices
		}
		if launchError != nil {
			failure.Launch = &launchError.Launch
			failure.OperationID = launchError.Launch.LaunchID
			failure.Outcome = "unknown"
			if launchError.Launch.Status == "not_applied" && launchError.Launch.Effects.Room == "not_started" {
				failure.Outcome = "not_applied"
			}
			if launchError.Launch.Room != nil {
				failure.Outcome = "partial"
			}
			if launchError.Outcome != "" {
				failure.Outcome, failure.OperationID = launchError.Outcome, launchError.OperationID
			}
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(failure)
	}

	var policyError *collaboration.CodePolicyUnsupported
	if errors.As(err, &policyError) {
		writeFailure(http.StatusConflict, apiError{Error: policyError.Error(), Code: "code_policy_unsupported", Message: "The selected code workflow cannot launch.", Outcome: "not_applied", CodePreflight: &policyError.Preflight})
		return
	}
	var calendarErr *calendar.Error
	if errors.As(err, &calendarErr) {
		status := http.StatusBadRequest
		if calendarErr.Code == "not_authorized" {
			status = http.StatusForbidden
		}
		if calendarErr.Code == "version_conflict" || calendarErr.Code == "operation_conflict" || calendarErr.Code == "run_busy" {
			status = http.StatusConflict
		}
		failure := apiError{Error: calendarErr.Message, Code: calendarErr.Code, Message: calendarErr.Message, Field: calendarErr.Field, TaskID: calendarErr.TaskID, RunID: calendarErr.RunID}
		if calendarErr.ActualVersion != 0 {
			failure.ActualVersion = &calendarErr.ActualVersion
		}
		writeFailure(status, failure)
		return
	}

	var required *userAuthorizationRequired
	if errors.As(err, &required) {
		if launchError != nil {
			writeFailure(http.StatusConflict, apiError{Code: "user_authorization_required", Error: "Complete authorization for this connection before enabling tools.", Message: "Complete authorization for this connection before enabling tools."})
			return
		}
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(struct {
			Code         string                 `json:"code"`
			Error        string                 `json:"error"`
			Status       string                 `json:"status"`
			Capabilities memberCapabilityResult `json:"capabilities"`
		}{"user_authorization_required", "Complete authorization for this connection before enabling tools.", "not_applied", required.Capabilities})
		return
	}
	if errors.Is(err, taskapi.ErrInvalid) || errors.Is(err, codeapi.ErrInvalid) {
		err = ErrRequest
	}
	if errors.Is(err, taskapi.ErrConflict) || errors.Is(err, codeapi.ErrConflict) {
		err = ErrConflict
	}
	code, status := "failed", http.StatusInternalServerError
	for _, known := range []error{codeapi.ErrUnsupported, codeapi.ErrUnavailable, codeapi.ErrOutcomeUnknown, taskapi.ErrUnsupported, taskapi.ErrUnavailable, taskapi.ErrOutcomeUnknown, taskapi.ErrOwnershipLost, collaboration.ErrPrepared, collaboration.ErrCapacity, collaboration.ErrSuperseded} {
		if errors.Is(err, known) {
			writeFailure(http.StatusConflict, apiError{Error: known.Error(), Code: known.Error(), Message: known.Error()})
			return
		}
	}
	var notificationErr interface {
		error
		NotificationCode() string
	}
	switch {
	case errors.Is(err, taskapi.ErrPermissionDenied):
		code, status = "task_permission_denied", http.StatusForbidden
	case errors.As(err, &notificationErr) && notificationErr.NotificationCode() == "permission_denied":
		code, status = "permission_denied", http.StatusForbidden
	case errors.Is(err, ErrVersion):
		code, status = "schema_switch_required", http.StatusConflict
	case errors.Is(err, ErrClosing):
		code, status = "closing", http.StatusServiceUnavailable
	case errors.Is(err, ErrTurnBudget):
		code, status = "turn_budget", http.StatusConflict
	case errors.Is(err, errPlatformSettlement):
		code, status = "notification_settlement_pending", http.StatusConflict
	case errors.Is(err, ErrBusy), errors.Is(err, actorx.ErrFull):
		code, status = "busy", http.StatusConflict
	case errors.Is(err, ErrIdentity):
		code, status = "identity", http.StatusForbidden
	case errors.Is(err, ErrConflict):
		code, status = "conflict", http.StatusConflict
	case errors.Is(err, ErrReadExpired):
		code, status = "read_expired", http.StatusConflict
	case errors.Is(err, ErrInboxExpired):
		code, status = "inbox_expired", http.StatusConflict
	case errors.Is(err, ErrCapacity):
		code, status = "capacity", http.StatusConflict
	case errors.Is(err, ErrRequest):
		code, status = "request", http.StatusBadRequest
	}
	// Only authored diagnostics may disclose detail. Wrapped filesystem/platform
	// errors can contain private paths, credentials or untrusted remote text.
	message, hint := "operation failed", "Outcome may be uncertain; query saved/remote state before any write retry."
	for _, known := range []error{ErrVersion, ErrClosing, ErrTurnBudget, ErrBusy, ErrIdentity, ErrConflict, ErrReadExpired, ErrInboxExpired, ErrCapacity, ErrRequest} {
		if errors.Is(err, known) {
			message, hint = known.Error(), ""
			break
		}
	}
	switch code {
	case "permission_denied":
		message = "The selected platform account does not have permission for this read."
		hint = "Check the selected account and repository access before retrying."
	case "notification_settlement_pending":
		message = "Previous notification tasks or platform calls have not finished; authorization was not saved."
		hint = "Wait for the original work to settle, then check the connection before retrying authorization."
	case "schema_switch_required":
		hint = "Preserve existing evidence and inspect its schema before switching; do not clear data."
	case "identity":
		hint = "Check the current Room/member binding and caller permission; do not reuse another membership."
	case "request":
		hint = "Use the command's --help for its exact parameters and constraints."
	case "conflict":
		hint = "Read the affected record and reassess; reconcile uncertain writes before any resend."
	}
	failure := apiError{Error: message, Code: code, Message: message, Hint: hint}
	var directory workspaceDirectoryError
	if errors.As(err, &directory) {
		failure.Code, failure.Error, failure.Message, failure.Hint = string(directory), string(directory), string(directory), "Inspect the saved directory and server.workspace_roots; restore the directory or apply a new target."
	}
	writeFailure(status, failure)
}
