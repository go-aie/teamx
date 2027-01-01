package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"github.com/go-aie/teamx/internal/web"
)

const maxRooms = 1000
const maxRoomsFileBytes int64 = 64 << 20

// Management identity has no implicit Room. Room tools must continue to carry
// their full identity; they cannot target this catalog.
type roomsResponse struct {
	settingsView
	Busy             bool                    `json:"busy"`
	ServiceEpoch     string                  `json:"service_epoch"`
	WriteError       string                  `json:"write_error,omitempty"`
	Rooms            []roomRuntimeSummary    `json:"rooms"`
	Operator         string                  `json:"operator"`
	Teams            []teamSummary           `json:"teams"`
	AgentRoles       []agentRoleSummary      `json:"agent_roles"`
	DefaultAssistant *defaultAssistantRecord `json:"default_assistant,omitempty"`
}

type roomSummary struct {
	TeamID      string `json:"team_id,omitempty"`
	AgentRoleID string `json:"agent_role_id,omitempty"`
	IsDirect    bool   `json:"is_direct"`
	RoomIdentity
	Name          string     `json:"name"`
	CreateID      string     `json:"create_id"`
	Status        string     `json:"status"` // creating, ready or deleting
	DeletionPhase string     `json:"deletion_phase,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	LastMessageAt *time.Time `json:"last_message_at,omitempty"`
	Error         string     `json:"error,omitempty"`
}

// Runtime observations belong only to the HTTP catalog, never rooms.json.
type collaborationSummary struct {
	ControlStatus string          `json:"control_status,omitempty"`
	Source        RoomIdentity    `json:"source"`
	Root          taskapi.TaskRef `json:"root"`
}
type roomRuntimeSummary struct {
	Avatar          assistantAvatar `json:"avatar,omitzero"`
	AssistantGroup  bool            `json:"assistant_group"`
	RosterVersion   uint64          `json:"roster_version,omitempty"`
	RemovalPending  bool            `json:"removal_pending,omitempty"`
	selection       roomSelection
	MemberMaterials bool                       `json:"member_materials,omitempty"`
	RemoteCodex     bool                       `json:"remote_codex,omitempty"`
	Deletion        *collaborationDeletionView `json:"deletion,omitempty"`
	Collaboration   *collaborationSummary      `json:"collaboration,omitempty"`
	roomSummary
	LastMessagePreview *roomMessagePreview `json:"last_message_preview,omitempty"`
	Busy               bool                `json:"busy"`
	Members            []teamMemberSummary `json:"members,omitempty"`
	RuntimeStatus      string              `json:"runtime_status"`
	Service            *ServiceInfo        `json:"service,omitempty"`
	RuntimeError       string              `json:"runtime_error,omitempty"`
	SummaryStatus      string              `json:"summary_status"`
	SummaryError       string              `json:"summary_error,omitempty"`
	HumanRead          humanReadSummary    `json:"human_read"`
	Share              *shareCatalogView   `json:"share,omitempty"`
}

type roomMessagePreview struct {
	AgentName string `json:"agent_name,omitempty"`
	Author    Author `json:"author"`
	Text      string `json:"text"`
}

func summarizeRoomMessage(message RoomMessage) *roomMessagePreview {
	text := []rune(strings.Join(strings.Fields(message.Text), " "))
	if len(text) == 0 && len(message.Attachments) > 0 {
		label := "图片"
		for _, a := range message.Attachments {
			if a.Kind == "file" {
				label = "附件"
				break
			}
		}
		if len(message.Attachments) == 1 {
			text = []rune("[" + label + "]")
		} else {
			text = []rune(fmt.Sprintf("[%s ×%d]", label, len(message.Attachments)))
		}
	}
	if len(text) > 160 {
		text = append(text[:160], '…')
	}
	return &roomMessagePreview{Author: message.Author, Text: string(text)}
}

// Group is resolved by the server. The public create endpoint does not accept
// arbitrary rosters, devices or instructions from the browser.
type roomGroupSelection struct {
	Sources    []assistantSource  `json:"sources,omitempty"`
	Scheduling schedulingMode     `json:"scheduling,omitempty"`
	Members    []roomMemberTarget `json:"members"`
}

type roomMemberTarget struct {
	Choice  remoteChoice `json:"choice,omitzero"`
	AgentID string       `json:"agent_id"`
	Device  string       `json:"device,omitempty"`
}

// The avatar belongs to the private conversation, independent of its runner.
type assistantAvatar struct {
	Icon  string `json:"icon"`
	Color string `json:"color"`
}

type roomSelection struct {
	Avatar       assistantAvatar     `json:"avatar,omitzero"`
	MemberChoice remoteChoice        `json:"member_choice,omitzero"`
	Group        *roomGroupSelection `json:"group,omitempty"`
	// Frozen by the server at initial creation, never selected by the client.
	MemberMaterials bool   `json:"member_materials,omitempty"`
	UnifiedDM       bool   `json:"unified_dm,omitempty"`
	MemberTextOnly  bool   `json:"member_text_only,omitempty"` // Retained only for idempotent retries of old creates.
	MemberSends     bool   `json:"member_sends,omitempty"`
	MemberReads     bool   `json:"member_reads,omitempty"`
	MemberDevice    string `json:"member_device,omitempty"`
	Collaboration   bool   `json:"collaboration,omitempty"`
	IsDirect        bool   `json:"is_direct"`
	AgentRoleID     string `json:"agent_role_id,omitempty"`
	TeamID          string `json:"team_id,omitempty"`
	CreateID        string `json:"create_id"`
	Name            string `json:"name,omitempty"`
}

func (s roomSelection) deviceChoice(i int) remoteChoice {
	if s.Group != nil {
		return s.Group.Members[i].Choice
	}
	return s.MemberChoice
}

func (s roomSelection) equal(other roomSelection) bool {
	if s.Group != nil && other.Group != nil {
		if s.Group.Scheduling != other.Group.Scheduling || !slices.Equal(s.Group.Sources, other.Group.Sources) || !slices.Equal(s.Group.Members, other.Group.Members) {
			return false
		}
		s.Group, other.Group = nil, nil
	}
	return s == other
}

func (s roomSelection) hasRemoteMember() bool {
	return s.MemberDevice != "" || s.Group != nil && slices.ContainsFunc(s.Group.Members, func(m roomMemberTarget) bool { return m.Device != "" })
}

type roomCreateRequest struct {
	ServiceEpoch string `json:"service_epoch"`
	Caller       Caller `json:"caller"`
	roomSelection
}

// Freeze member roles and runtime configuration. Inherited credentials stay outside room data.
type managedMember struct {
	ComputerTarget          string `json:"computer_target,omitempty"`
	ComputerAccess          string `json:"computer_access,omitempty"`
	ComputerDeviceID        string `json:"computer_device_id,omitempty"`
	ComputerEnabled         bool   `json:"computer_enabled,omitempty"`
	ComputerSettingsVersion uint64 `json:"computer_settings_version,omitempty"`
	MemberState
	ModelSelection        *modelSelection   `json:"model_selection,omitempty"`
	ModelSelectionVersion uint64            `json:"model_selection_version,omitempty"`
	Name                  string            `json:"name"` // Frozen role label; mutable Agent names belong to the catalog.
	Instructions          string            `json:"instructions"`
	ToolEnv               map[string]string `json:"tool_env,omitempty"`
	Workspace             string            `json:"workspace"` // relative to this Room
}

const managedConfigVersion = 2

type managedRoomConfig struct {
	Collaboration               *managedCollaboration `json:"collaboration,omitempty"`
	Scheduling                  schedulingMode        `json:"scheduling,omitempty"`
	ModelMigrationRuntimeDigest string                `json:"model_migration_runtime_digest,omitempty"`
	PlatformToolsVersion        int                   `json:"platform_tools_version,omitempty"`
	Workspace                   *workspaceConfig      `json:"workspace"`
	WorkspaceVersion            uint64                `json:"workspace_version"`
	TeamID                      string                `json:"team_id,omitempty"`
	AgentRoleID                 string                `json:"agent_role_id,omitempty"`
	IsDirect                    bool                  `json:"is_direct"`
	Runtime                     *teamRuntime          `json:"runtime,omitempty"`
	Version                     int                   `json:"version"`
	RoomIdentity
	Name            string          `json:"name"`
	OpeningMessage  string          `json:"opening_message"`
	SessionMaxTurns uint64          `json:"session_max_turns,omitempty"`
	MaxTurns        uint64          `json:"max_turns,omitempty"`
	Members         []managedMember `json:"members"`
}

type roomResource struct {
	Path       string `json:"path"`
	Executable bool   `json:"executable,omitempty"`
	Data       []byte `json:"data"`
}

type roomInitialization struct {
	Config    managedRoomConfig `json:"config"`
	Resources []roomResource    `json:"resources"`
}

type roomIndexEntry struct {
	OriginalGroup  *roomGroupSelection         `json:"original_group,omitempty"`
	RosterRevision uint64                      `json:"roster_revision,omitempty"`
	GroupChange    *groupChange                `json:"group_change,omitempty"`
	Retiring       *MemberState                `json:"retiring,omitempty"`
	AgentNames     map[string]agentDisplayName `json:"agent_names,omitempty"`
	roomSummary
	Selection      roomSelection       `json:"selection"`
	Initialization *roomInitialization `json:"initialization,omitempty"`
}

type roomsIndex struct {
	CollaborationDeletions []collaborationDeletionRecord `json:"collaboration_deletions,omitempty"`
	DefaultAssistant       *defaultAssistantRecord       `json:"default_assistant,omitempty"`
	OwnedRooms             []RoomIdentity                `json:"owned_rooms,omitempty"`
	Opens                  []roomOpen                    `json:"opens,omitempty"`
	Shutdowns              []roomShutdown                `json:"shutdowns,omitempty"`
	Version                int                           `json:"version"`
	Rooms                  []roomIndexEntry              `json:"rooms"`
	WorkspaceOperations    []workspaceOperation          `json:"workspace_operations,omitempty"`
}

// The root lock owns catalog mutations and live services. Catalog reads use
// the published immutable view. Durable operations outlive their HTTP caller.
type roomManager struct {
	shares                   *conversationShareStore
	taskSets                 *localtasks.Store
	workers                  *spaceWorkers
	memberSlots              sync.Map                // member owner -> device, transient until the operation joins
	remoteResuming           map[MemberIdentity]bool // held under mu until the continuation returns
	codeMerges               collaboration.MergeCoordinator
	codeMergesRestored       bool
	collaborationDispatchers map[RoomIdentity]*collaborationDispatcher
	ownComputer              *computerController // assigned only by the owning SpaceRuntime
	environmentInputsMu      sync.Mutex
	environmentInputs        map[string]map[*environmentInputStream]bool
	calendars                *CalendarService

	catalog                   atomic.Pointer[roomsCatalogSnapshot]
	updates                   *uiUpdateHub
	agentNames                *agentNameRegistry
	modelControl              *modelController
	onboardingRunning         map[string]bool
	settings                  *systemSettings
	toolCatalog               []tool.Definition
	platformCalls             platforms.Calls[*platformCall]
	platformMemberChanges     map[MemberIdentity]bool
	capabilityChecks          map[string]platformCapabilityResult
	platforms                 *registry.Manager
	nativeConnects            map[string]*nativeConnectSession
	oauthFlights              map[string]*oauthRefreshFlight
	oauthLeases               map[string]map[*oauthTokenLease]bool
	profileAuthSessions       map[string]*profileAuthSession
	authenticationRuns        map[string]authenticationRun
	platformCatalog           *platforms.Catalog
	connectionProviders       map[string]connectionProvider
	referenceAdapters         map[string]referenceAdapterFactory
	referenceResolvers        map[string]followupResolver
	referenceExecutors        map[string]referenceActionPreparer
	actionResolvers           map[string]actionTargetResolver
	inboxAdmissionResolvers   map[string]inboxAdmissionResolver
	bindingEvidencePreparers  map[string]bindingEvidencePreparer
	toolBindingPreparers      map[string]bindingEvidencePreparer
	platformProject           func(context.Context, string, string, workspaceSecret) (int64, error)
	notifications             *notification.Manager
	notificationAdapters      map[notification.SourceID]notificationAdapter
	notificationGroups        map[RoomIdentity]map[notificationScope]notificationGroupRecord
	notificationGroupApplying map[platformNotificationKey]bool
	platformHTTP              http.RoundTripper // offline built-in HTTP seam; never used by agent tools
	workspaceRoots            *[]string         // nil defaults to service account home; empty disables external binding
	workspaceProtected        []string
	workspaceRun              platform.Execute // offline subprocess seam; no public configuration hook
	teams                     map[string]teamDefinition
	defaultRuntime            *teamRuntime // Used only to create new direct conversations.
	teamsDir                  string
	mu                        sync.Mutex
	shutdownGate              sync.Mutex
	store                     *Store // reuse atomic snapshot replacement and commit-unknown latch
	epoch                     string
	index                     roomsIndex
	maxTurns                  uint64
	config                    serviceConfig
	factory                   func(string, string, serviceConfig) (*service, error)
	runtimes                  map[RoomIdentity]*roomRuntime
	shareMessageCounts        map[RoomIdentity]shareMessageCount
	busy                      bool
	closing                   bool
	operationDone             chan struct{}
	recoveryStarted           bool
	connectNotifyCancel       context.CancelFunc
	connectNotifyDone         chan struct{}
	connectNotifyWake         chan struct{}
}

func openRoomManagerWithCatalog(dir string, maxTurns uint64, upgrade *inputUpgradeOptions, catalog *platforms.Catalog) (_ *roomManager, err error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := makeDurableDir(abs); err != nil {
		return nil, err
	}
	lock, err := lockDirectory(abs)
	if err != nil {
		return nil, err
	}
	store := &Store{catalog: catalog, dir: abs, lock: lock, snapshotWriter: snapshotWriter{ops: defaultSnapshotOps()}}
	defer func() {
		if err != nil {
			_ = store.Close()
		}
	}()
	if err := checkMemberNotificationsUpgrade(store.dir); err != nil {
		return nil, err
	}
	if err := checkLarkNotificationUpgrade(store.dir); err != nil {
		return nil, err
	}
	if err := checkPlatformUpgrade(store.dir); err != nil {
		return nil, err
	}
	epoch, err := newOpaqueID()
	if err != nil {
		return nil, err
	}
	if maxTurns == 0 {
		maxTurns = defaultMaxTurns
	}
	m := &roomManager{platformCatalog: catalog, updates: newUIUpdateHub(), settings: defaultSystemSettings(), store: store, epoch: epoch, maxTurns: maxTurns, factory: newConfiguredService, runtimes: make(map[RoomIdentity]*roomRuntime)}
	m.taskSets = localtasks.NewStore(store.dir, store.persistence())
	m.calendars, err = newCalendarService()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = m.calendars.close(context.Background())
		}
	}()
	m.settings.observe = func() { m.updates.mark(uiUpdate{Topic: "settings"}) }
	m.initPlatform()
	// Missing selected authorization must reject before any startup recovery,
	// including session-threshold and interrupted-operation writes.
	if _, err := m.readPlatforms(); err != nil {
		return nil, err
	}
	err = readSnapshot(m.indexPath(), &m.index, maxRoomsFileBytes)
	if errors.Is(err, os.ErrNotExist) {
		m.index = roomsIndex{Version: roomsIndexVersion, Rooms: []roomIndexEntry{}}
		err = m.saveIndex(m.index)
	}
	if err != nil {
		return nil, err
	}
	convertedIndex := m.index.Version == 3
	if convertedIndex {
		if len(m.index.CollaborationDeletions) != 0 {
			return nil, ErrVersion
		}
		m.index.Version = roomsIndexVersion
	}
	if err := m.recoverGroupChanges(); err != nil {
		return nil, err
	}
	if err := m.checkSavedPlatformCapabilities(upgrade != nil); err != nil {
		return nil, err
	}
	if err := m.upgradeSessionThresholds(); err != nil {
		return nil, err
	}
	m.publishAgentNames()
	if err := m.recoverCollaborationMembers(); err != nil {
		return nil, err
	}
	if err := m.validateIndexState(upgrade == nil); err != nil {
		return nil, fmt.Errorf("%w: rooms.json: %w", ErrInvalid, err)
	}
	if convertedIndex {
		if err := m.saveIndex(m.copyIndex()); err != nil {
			return nil, err
		}
	}
	for i, op := range m.index.Opens {
		if op.Status == "running" {
			next := m.copyIndex()
			next.Opens[i].Status, next.Opens[i].Error = "failed", "service stopped during open; inspect and explicitly retry"
			if err := m.saveIndex(next); err != nil {
				return nil, err
			}
		}
	}
	for i, op := range m.index.WorkspaceOperations {
		if op.Status == "running" {
			next := m.copyIndex()
			next.WorkspaceOperations[i].Status = "failed"
			next.WorkspaceOperations[i].ErrorCode = "interrupted"
			next.WorkspaceOperations[i].UpdatedAt = time.Now().UTC()
			if err := m.saveIndex(next); err != nil {
				return nil, err
			}
		}
	}
	if _, err := m.onboardingOperationsLocked(); err != nil {
		return nil, err
	}
	for _, entry := range m.index.Rooms {
		if entry.Status == "ready" {
			if _, err := m.readToolBindingsLocked(entry.RoomIdentity); err != nil {
				return nil, err
			}
		}
	}
	if err := m.platforms.RecoverNativeRefreshes(); err != nil {
		return nil, err
	}
	if err := m.recoverPlatformConnectLocked(); err != nil {
		return nil, err
	}
	if upgrade != nil {
		upgrade.catalog = store.dir
		if err := m.upgradeRoomInputs(*upgrade); err != nil {
			return nil, err
		}
		if err := m.validateIndex(); err != nil {
			return nil, fmt.Errorf("%w: rooms.json: %w", ErrInvalid, err)
		}
	}
	if err := m.loadPlatformNotificationsLocked(); err != nil {
		return nil, err
	}
	m.publishRoomsCatalogLocked()
	return m, nil
}

func (m *roomManager) indexPath() string        { return filepath.Join(m.store.dir, "rooms.json") }
func (m *roomManager) roomDir(id string) string { return filepath.Join(m.store.dir, "rooms", id) }
func (m *roomManager) close() error {
	m.updates.close()
	ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
	defer cancel()
	return m.shutdown(ctx)
}

func (m *roomManager) saveIndex(next roomsIndex) error {
	if err := m.store.check(true); err != nil {
		return err
	}
	if err := collaborationDeletionCapacity(next); err != nil {
		return err
	}
	if err := m.store.save(m.indexPath(), next, maxRoomsFileBytes); err != nil {
		return err
	}
	m.index = next
	m.publishAgentNames()
	m.catalogChangedLocked()
	return nil
}

func (m *roomManager) validateIndex() error {
	return m.validateIndexState(true)
}

func (m *roomManager) validateIndexState(checkRoomSnapshots bool) error {
	if m.index.Version != roomsIndexVersion {
		return ErrVersion
	}
	if m.index.Rooms == nil || len(m.index.Rooms) > maxRooms {
		return ErrInvalid
	}
	ids, instances, requests := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, e := range m.index.Rooms {
		for membership, n := range e.AgentNames {
			if !safeMembershipID(membership) || !validText(n.AgentID) || !validAgentName(n.AgentName) {
				return ErrInvalid
			}
		}
		if !safeMembershipID(e.RoomID) || !validText(e.RoomInstance) || ids[e.RoomID] || instances[e.RoomInstance] || requests[e.CreateID] ||
			!safeMembershipID(e.CreateID) || e.Selection.CreateID != e.CreateID || e.Selection.TeamID != e.TeamID ||
			!validText(e.Name) || len(e.Name) > 256 || !validRoomSource(e) ||
			e.CreatedAt.IsZero() || e.UpdatedAt.Before(e.CreatedAt) || (e.Status != "deleting" && e.DeletionPhase != "") {
			return ErrInvalid
		}
		ids[e.RoomID], instances[e.RoomInstance], requests[e.CreateID] = true, true, true
		switch e.Status {
		case "creating":
			if e.Initialization == nil {
				return ErrInvalid
			}
			if err := validateInitialization(e, *e.Initialization, m.platformCatalog); err != nil {
				return err
			}
		case "ready":
			if e.Initialization != nil || e.Error != "" {
				return ErrInvalid
			}
			var c managedRoomConfig
			if err := readSnapshot(filepath.Join(m.roomDir(e.RoomID), "room-config.json"), &c, maxPrivateFileBytes); err != nil {
				return err
			}
			if err := validateInitialization(e, roomInitialization{Config: c}, m.platformCatalog); err != nil {
				return err
			}
			if checkRoomSnapshots {
				if err := m.validateRoomSnapshot(c); err != nil {
					return err
				}
			}
		case "deleting":
			// Removal can be partial. Never read the Room config or replay a
			// deletion on startup; the operator must explicitly retry it.
			if e.Initialization != nil || (e.DeletionPhase != "closing" && e.DeletionPhase != "removing") {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	if err := m.validateCollaborationDeletions(); err != nil {
		return err
	}
	if err := m.validateRuntimesIndex(); err != nil {
		return err
	}
	if err := m.validateDefaultAssistant(); err != nil {
		return err
	}
	return m.validateWorkspaceOperations()
}

func validateInitialization(e roomIndexEntry, init roomInitialization, catalogs ...*platforms.Catalog) error {
	c := init.Config
	if _, err := c.Scheduling.effective(); err != nil {
		return err
	}
	if err := validateCollaborationConfig(e, c); err != nil {
		return err
	}
	encoded, err := json.Marshal(c)
	if err != nil || int64(len(encoded)+1) > maxPrivateFileBytes {
		return ErrCapacity
	}
	// The catalog owns the current display name. Creation selections and frozen
	// configs retain the original name so creation receipts remain idempotent.
	if !((c.Version == formatVersion && c.MaxTurns > 0 && c.SessionMaxTurns == 0) || ((c.Version == managedConfigVersion || isCollaborationConfig(c.Version)) && c.SessionMaxTurns > 0 && c.MaxTurns == 0)) || c.RoomIdentity != e.RoomIdentity || (e.Status == "creating" && c.Name != e.Name) ||
		(e.Selection.Name != "" && c.Name != e.Selection.Name) || c.TeamID != e.TeamID ||
		c.IsDirect != e.IsDirect || c.AgentRoleID != e.AgentRoleID || !validRoomSource(e) ||
		!validText(c.Name) || len(c.Name) > 256 || !validText(c.OpeningMessage) || len(c.OpeningMessage) > maxTextBytes ||
		len(c.Members) == 0 || len(c.Members) > maxMembers {
		return ErrInvalid
	}
	if c.Runtime == nil && !e.Selection.remoteOnly() {
		return fmt.Errorf("%w: missing runtime snapshot", ErrInvalid)
	}
	if err := validateWorkspaceSnapshot(c, catalogs...); err != nil {
		return err
	}
	if c.Runtime != nil {
		if err := validateTeamRuntime(*c.Runtime); err != nil {
			return err
		}
	}
	snapshot := RoomSnapshot{Version: c.roomVersion(), RoomIdentity: c.RoomIdentity, IsDirect: c.IsDirect, Messages: []RoomMessage{}, Members: []MemberState{}}
	if isCollaborationConfig(c.Version) {
		snapshot.InputLog = &roomLogRoot{Version: 1}
	}
	group := e.Selection.Group
	if group != nil && (c.Version != managedConfigVersion || c.Scheduling != group.Scheduling || c.Collaboration != nil ||
		len(c.Members) != len(group.Members) || c.PlatformToolsVersion != 1) {
		return ErrIdentity
	}
	if group != nil || e.Selection.MemberDevice != "" {
		if c.WorkspaceVersion != 1 || c.Workspace.Repository != nil || c.Workspace.Binding != nil || len(c.Workspace.MemberDirectories) != 0 ||
			group != nil && c.Workspace.Root != "workspaces" || len(init.Resources) != 0 {
			return fmt.Errorf("%w: text conversations require separate default workspaces and no shared resources", ErrIdentity)
		}
	}
	for i, member := range c.Members {
		if old := e.Retiring; old != nil && (member.AgentID == old.AgentID || member.MembershipID == old.MembershipID) {
			return ErrIdentity
		}
		if _, err := memberComputerTarget(member.ComputerTarget, member.ComputerDeviceID, member.ComputerEnabled); err != nil || !validComputerAccess(member.ComputerTarget, member.ComputerAccess) || member.ComputerTarget == "local" && !c.IsDirect {
			return ErrInvalid
		}
		if member.ModelSelection != nil {
			if member.ModelSelectionVersion == 0 || member.ModelSelection.validate() != nil {
				return ErrInvalid
			}
		} else if member.ModelSelectionVersion != 0 {
			return ErrInvalid
		}
		runner := e.Selection.runner(c, i, member.AgentID, member.Runner.Host)
		if group != nil {
			target := group.Members[i]
			if target.AgentID != member.AgentID || member.Instructions != groupMemberRole || member.Participation != "" || len(member.ToolEnv) != 0 ||
				target.Device == "" && c.Runtime.ManagedModels && member.ModelSelection == nil {
				return fmt.Errorf("%w: member %q differs from group selection", ErrIdentity, target.AgentID)
			}
		} else if runner.Device != "" && (c.Version != managedConfigVersion || len(c.Members) != 1 || member.Instructions != remoteAssistantRole) {
			return ErrIdentity
		}
		if runner.Device != "" && (member.ModelSelection != nil || member.ComputerEnabled || member.ComputerTarget != "" || member.ComputerDeviceID != "" || len(member.ToolEnv) != 0) {
			return fmt.Errorf("%w: remote member %q cannot use local model, computer or tool settings", ErrIdentity, member.AgentID)
		}
		if !validText(member.Name) || !validText(member.Instructions) || member.ReadThrough != 0 ||
			member.Runner != runner || c.IsDirect && member.AgentID != c.AgentRoleID {
			return ErrInvalid
		}
		initial := member.MemberState
		if initial.JoinedAfter != 0 && (group == nil || e.Status == "creating") {
			return ErrIdentity
		}
		// This synthetic snapshot validates runner shape without loading history.
		initial.JoinedAfter = 0
		snapshot.Members = append(snapshot.Members, initial)
		if runner.Device != "" {
			continue
		}
		keyEnv := c.Runtime.Model.APIKeyEnv
		if c.Runtime.ManagedModels {
			keyEnv = "OPENAI_API_KEY"
		}
		if err := dsh.CheckToolEnv(member.ToolEnv, keyEnv); err != nil {
			return err
		}
		for key := range member.ToolEnv {
			if isRoomToolEnv(key) || key == "TEAMX_CLI" {
				return ErrIdentity
			}
		}
	}
	if err := snapshot.validate(); err != nil {
		return err
	}
	seen := map[string]bool{}
	total := 0
	if len(init.Resources) > 1024 {
		return ErrCapacity
	}
	for _, resource := range init.Resources {
		total += len(resource.Data)
		if !fs.ValidPath(resource.Path) || resource.Path == "." || strings.Contains(resource.Path, "\\") || seen[resource.Path] || total > 4<<20 {
			return ErrInvalid
		}
		seen[resource.Path] = true
	}
	return nil
}

// A repeated create_id must retain the same selection, even if the selected
// team was later removed. Ready Rooms never reload their template.
func (m *roomManager) create(selection roomSelection) (roomSummary, error) {
	if selection.Collaboration || selection.CreateID == defaultAssistantCreateID {
		return roomSummary{}, fmt.Errorf("%w: reserved system create_id", ErrRequest)
	}
	return m.createRoom(selection)
}

func (m *roomManager) createRoom(selection roomSelection) (roomSummary, error) {
	return m.createPreparedRoom(selection, m.prepare)
}

func (m *roomManager) createPreparedRoom(selection roomSelection, prepare func(roomSelection) (roomIndexEntry, error)) (roomSummary, error) {
	selection.Name = strings.TrimSpace(selection.Name)
	if !safeMembershipID(selection.CreateID) || !validSelection(selection) || len(selection.Name) > 256 ||
		(selection.Name != "" && !validText(selection.Name)) {
		return roomSummary{}, ErrRequest
	}
	if err := m.store.check(true); err != nil {
		return roomSummary{}, err
	}
	at := -1
	for i, e := range m.index.Rooms {
		if e.CreateID != selection.CreateID {
			continue
		}
		// Keep the original tool set on a repeated create, even after a Worker upgrade.
		selection.MemberMaterials = e.Selection.MemberMaterials
		selection.UnifiedDM = e.Selection.UnifiedDM
		if !e.creationSelection().equal(selection) {
			return roomSummary{}, ErrConflict
		}
		if e.Status == "deleting" {
			return roomSummary{}, ErrConflict
		}
		if e.Status == "ready" {
			return e.roomSummary, nil
		}
		at = i
		break
	}
	if at == -1 {
		// Retiring a design must not block catalog recovery or replay of an existing create.
		if a := selection.Avatar; a != (assistantAvatar{}) &&
			(!slices.Contains([]string{"circle", "square", "triangle", "hexagon", "drop", "flower", "cloud", "pebble"}, a.Icon) ||
				!slices.Contains([]string{"slate", "amber", "coral", "orange", "gold", "grass", "sage", "cyan", "sky", "blue", "violet", "rose"}, a.Color)) {
			return roomSummary{}, invalidField("avatar", "该头像或颜色不可用，请刷新后重新选择。")
		}
		if selection.MemberTextOnly {
			return roomSummary{}, invalidField("member_text_only", "创建选项已更新，请刷新后重新创建私信。")
		}
		if len(m.index.Rooms) >= maxRooms {
			return roomSummary{}, ErrCapacity
		}
		e, err := prepare(selection)
		if err != nil {
			return roomSummary{}, err
		}
		next := m.index
		next.Rooms = append(append([]roomIndexEntry{}, next.Rooms...), e)
		if err := m.saveIndex(next); err != nil {
			return roomSummary{}, err
		}
		at = len(next.Rooms) - 1
	}
	e := m.index.Rooms[at]
	if err := m.initialize(e); err != nil {
		next := m.index
		next.Rooms = append([]roomIndexEntry{}, next.Rooms...)
		next.Rooms[at].Error, next.Rooms[at].UpdatedAt = err.Error(), time.Now().UTC()
		return e.roomSummary, errors.Join(err, m.saveIndex(next))
	}
	if err := m.initializeAssistantScheduling(e); err != nil {
		return e.roomSummary, err
	}
	next := m.index
	next.Rooms = append([]roomIndexEntry{}, next.Rooms...)
	e.Status, e.Error, e.UpdatedAt, e.Initialization = "ready", "", time.Now().UTC(), nil
	next.Rooms[at] = e
	if e.CreateID == defaultAssistantCreateID {
		record := *m.index.DefaultAssistant
		record.Status, record.ErrorCode, record.Error, record.NextStep = "completed", "", "", ""
		next.DefaultAssistant = &record
	}
	if err := m.saveIndex(next); err != nil {
		return roomSummary{}, err
	}
	return e.roomSummary, nil
}

func (m *roomManager) initialize(e roomIndexEntry) error {
	init := e.Initialization
	if init == nil {
		return ErrInvalid
	}
	dir := m.roomDir(e.RoomID)
	for _, member := range init.Config.Members {
		if err := checkWorkspaceDirectory(dir, member.Workspace); err != nil {
			return err
		}
	}
	store, err := openStoreWithCatalog(dir, e.RoomID, nil, m.platformCatalog)
	if err != nil {
		return err
	}
	defer store.Close()
	state, loadErr := store.LoadRoom()
	if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
		return loadErr
	}
	if loadErr == nil {
		if err := validateManagedSnapshot(init.Config, state); err != nil {
			return err
		}
	}
	configPath := filepath.Join(dir, "room-config.json")
	// Check existing identity/configuration before touching any Room data.
	var existing managedRoomConfig
	configErr := readSnapshot(configPath, &existing, maxPrivateFileBytes)
	if configErr == nil {
		before, _ := json.Marshal(existing)
		reserved, _ := json.Marshal(init.Config)
		if !bytes.Equal(before, reserved) {
			return ErrIdentity
		}
	} else if !errors.Is(configErr, os.ErrNotExist) {
		return configErr
	} else {
		if loadErr == nil {
			return fmt.Errorf("%w: existing Room has no creation config", ErrInvalid)
		}
		if err := store.save(configPath, init.Config, maxPrivateFileBytes); err != nil {
			return err
		}
	}
	// Explicit retries use reserved identities and frozen resources. An existing
	// Room's history, cursors and execution evidence are never reinitialized.
	for _, resource := range init.Resources {
		path := filepath.Join(dir, "resources", filepath.FromSlash(resource.Path))
		if err := makeDurableDir(filepath.Dir(path)); err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if resource.Executable {
			mode = 0700
		}
		if err := writeRoomResource(path, resource.Data, mode); err != nil {
			return err
		}
	}
	for _, member := range init.Config.Members {
		if err := checkWorkspaceDirectory(dir, member.Workspace); err != nil {
			return err
		}
		if err := makeDurableDir(filepath.Join(dir, filepath.FromSlash(member.Workspace))); err != nil {
			return err
		}
	}
	if err := m.initializeCollaborationJournal(init.Config); err != nil {
		return err
	}
	if errors.Is(loadErr, os.ErrNotExist) {
		state = RoomSnapshot{Version: init.Config.roomVersion(), RoomIdentity: e.RoomIdentity, IsDirect: e.IsDirect, Messages: []RoomMessage{}, Members: []MemberState{}}
		for _, member := range init.Config.Members {
			state.Members = append(state.Members, member.MemberState)
		}
		if m.config.unifiedInputs || isCollaborationConfig(init.Config.Version) {
			state.InputLog = &roomLogRoot{Version: 1, Segments: []roomLogSegment{}}
		}
		return store.SaveRoom(state)
	}
	return nil
}

// Resources join the ready index only after durable atomic file replacement.
func writeRoomResource(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".resource-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	return syncDirectory(dir)
}

func (m *roomManager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if m.config.access != nil && !m.config.access.ownsRequest(r) {
		accessError(w, 403, "identity_mismatch")
		return
	}
	if err := m.config.hostTools.checkHTTP(r.URL.Path); err != nil {
		writeAPIError(w, err)
		return
	}
	if r.URL.Path == "/v1/setup/model" && r.Method == "POST" {
		m.serveCompletedModelSetup(w, r)
		return
	}
	if r.URL.Path == "/v1/setup" && r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		_ = writeJSON(w, map[string]any{"setup_required": false, "space_id": requestSpaceID(r), "reset_request_id": requestResetID(r)})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	for _, prefix := range []string{"/v1/platforms/", "/v1/platform/"} {
		if strings.HasPrefix(r.URL.Path, prefix) {
			provider, _, scoped := strings.Cut(strings.TrimPrefix(r.URL.Path, prefix), "/")
			if scoped && m.connectionProviders[provider].Runtime.OAuthAccess != nil && !m.sourceEnabled(provider) {
				writeAPIError(w, hostToolUnavailable("managed_"+provider))
				return
			}
		}
	}

	if provider, action, ok := m.platformCatalog.BrowserAuthorizationRoute(r.URL.Path); ok && (action == "callback" || action == "complete") {
		m.serveBrowserAuthorization(w, r, provider, action)
		return
	}

	if !sameOrigin(r) {
		writeAPIError(w, ErrIdentity)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/platform/") {
		provider, _, scoped := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1/platform/"), "/")
		if scoped && provider != "notifications" && !m.platformEnabled(provider) {
			http.NotFound(w, r)
			return
		}
	}
	if r.URL.Path == "/v1/updates" {
		m.serveUIUpdates(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/collaboration/") {
		m.serveCollaboration(w, r)
		return
	}
	if r.URL.Path == "/v1/environments" || strings.HasPrefix(r.URL.Path, "/v1/environment/") {
		m.serveEnvironment(w, r)
		return
	}
	if r.URL.Path == "/v1/ui" && r.Method == http.MethodGet {
		_, workerManagement := m.workerManagementOrigin(r)
		// Bootstrap remains available with an empty catalog and during switching.
		_ = json.NewEncoder(w).Encode(struct {
			ExternalOnly        bool   `json:"external_only,omitempty"`
			RemoteDirect        bool   `json:"remote_direct,omitempty"`
			WorkerManagement    bool   `json:"worker_management,omitempty"`
			Managed             bool   `json:"managed"`
			ResetRequestID      string `json:"reset_request_id"`
			SpaceID             string `json:"space_id,omitempty"`
			InstallationID      string `json:"installation_id,omitempty"`
			ServiceEpoch        string `json:"service_epoch"`
			OperatorDisplayName string `json:"operator_display_name"`
			settingsView
			PlatformGuidance []platforms.GuidanceView `json:"platform_guidance"`
			Storage          *storagePaths            `json:"storage,omitempty"`
		}{m.config.modelStartup != nil && m.config.modelStartup.externalOnly(), workerManagement && m.remoteDirectEnabled(), workerManagement, true, requestResetID(r), requestSpaceID(r), requestInstallationID(r), m.epoch, requestOperatorDisplayName(r), m.settings.snapshot().settingsView, m.platformGuidanceSnapshot(), m.settings.storagePaths(m.store.dir)})
		return
	}
	if r.URL.Path == "/v1/settings" || r.URL.Path == "/v1/settings/save" {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.closing {
			writeAPIError(w, ErrClosing)
			return
		}
		serveSystemSettings(w, r, m.settings, ServiceInfo{ServiceEpoch: m.epoch})
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/models") {
		m.serveModels(w, r)
		return
	}
	if r.URL.Path == "/v1/members/computer" {
		m.serveMemberComputer(w, r)
		return
	}
	if r.URL.Path == "/v1/computer" || strings.HasPrefix(r.URL.Path, "/v1/computer/") {
		serveComputer(w, r, m.settings.computer)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/actions/") {
		m.serveActions(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/tools/") {
		m.serveTools(w, r)
		return
	}
	if r.URL.Path == "/v1/skills/usage" {
		m.serveUsageSkill(w, r)
		return
	}
	if r.URL.Path == "/v1/member/input-attention" {
		m.serveInputAttention(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/attachments/") {
		m.serveRuntime(w, r)
		return
	}
	if provider, route, ok := m.platformCatalog.QueryRoute(r.URL.Path); ok {
		m.serveAccountQuery(w, r, provider, route)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/platforms") {
		m.servePlatforms(w, r)
		return
	}
	if provider, route, app, ok := m.platformCatalog.ToolReadRoute(r.URL.Path); ok {
		m.servePlatformToolRead(w, r, provider, route, app)
		return
	}
	if provider, app, ok := m.platformCatalog.DirectoryRoute(r.URL.Path); ok {
		m.serveDirectory(w, r, provider, app)
		return
	}

	switch r.URL.Path {
	case "/v1/rooms/share/state", "/v1/rooms/share/link", "/v1/rooms/share/preview", "/v1/rooms/share/file-preview", "/v1/rooms/share/apply":
		m.serveShareManagement(w, r)
		return
	}
	if r.URL.Path == "/v1/rooms/shared-inbox" {
		m.serveSharedInbox(w, r)
		return
	}

	for _, source := range m.platformCatalog.NotificationWorkspaceSources() {
		native, _ := m.platformCatalog.NotificationWorkspace(source)
		if r.URL.Path == native.RetryPath {
			m.serveNotificationWorkspaceRetry(w, r, source)
			return
		}
	}
	if r.URL.Path == "/v1/platform/attachments" {
		m.servePlatformAttachment(w, r)
		return
	}
	if m.platformCatalog.NotificationGroupRoute(r.URL.Path) != nil {
		m.serveNotificationGroup(w, r)
		return
	}
	if r.URL.Path == "/v1/platform/notifications" || r.URL.Path == "/v1/platform/notifications/configure" || r.URL.Path == "/v1/platform/notifications/sync" || r.URL.Path == "/v1/platform/notifications/verify" {
		m.servePlatformNotifications(w, r)
		return
	}
	if r.URL.Path == "/v1/workspace/files" || strings.HasPrefix(r.URL.Path, "/v1/workspace/files/") {
		m.serveWorkspaceFiles(w, r)
		return
	}
	if r.URL.Path == "/v1/workspace/directories" {
		m.serveWorkspaceDirectories(w, r)
		return
	}
	if r.URL.Path == "/v1/workspace" || r.URL.Path == "/v1/workspace/apply" || r.URL.Path == "/v1/workspace/retry" {
		m.serveWorkspace(w, r)
		return
	}
	if m.workspaceHistory(w, r) {
		return
	}
	if web.Serve(w, r) {
		return
	}
	if r.URL.Path == "/v1/rooms/members" {
		m.serveGroupChange(w, r)
		return
	}
	if r.URL.Path == "/v1/rooms/assistants" {
		m.serveRoomAssistants(w, r)
		return
	}
	if r.URL.Path == "/v1/rooms/open" {
		m.serveRoomOpen(w, r)
		return
	}
	if r.URL.Path == "/v1/member/name" {
		m.serveAgentName(w, r)
		return
	}
	if r.URL.Path == "/v1/rooms/rename" {
		m.serveRoomRename(w, r)
		return
	}
	if r.URL.Path == "/v1/rooms/default-assistant/retry" {
		m.serveDefaultAssistantRetry(w, r)
		return
	}
	if r.URL.Path == "/v1/rooms/default-assistant/restore" {
		m.serveDefaultAssistantRestore(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/rooms/") && r.URL.Path != "/v1/rooms/create" && r.URL.Path != "/v1/rooms/delete" {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path != "/v1/rooms" && r.URL.Path != "/v1/rooms/create" && r.URL.Path != "/v1/rooms/delete" {
		m.serveRuntime(w, r)
		return
	}
	if (r.URL.Path == "/v1/rooms" && r.Method != http.MethodGet) || (r.URL.Path != "/v1/rooms" && r.Method != http.MethodPost) {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodGet {
		m.serveRoomsCatalog(w, r)
		return
	}
	if r.URL.Path == "/v1/rooms/delete" {
		m.serveRoomDeletion(w, r)
		return
	}
	var req struct {
		ServiceEpoch string `json:"service_epoch"`
		Caller       Caller `json:"caller"`
		roomSelection
		Assistants []assistantSource `json:"assistants,omitempty"`
		RoomIdentity
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	if dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	if req.RoomIdentity != (RoomIdentity{}) || req.Group != nil || req.MemberMaterials || req.UnifiedDM {
		writeAPIError(w, ErrRequest)
		return
	}
	if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	result, err := m.createConversation(r, req.Caller, req.roomSelection, req.Assistants)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

func (m *roomManager) createConversation(r *http.Request, caller Caller, selection roomSelection, assistants []assistantSource) (roomSummary, error) {
	// Like open, serialize with short catalog updates. Only an outstanding
	// lifecycle operation makes the catalog busy.
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := r.Context().Err(); err != nil {
		return roomSummary{}, err
	}
	if err := m.store.check(false); err != nil {
		return roomSummary{}, err
	}
	if m.closing {
		return roomSummary{}, ErrClosing
	}
	if m.busy {
		return roomSummary{}, ErrBusy
	}
	if assistants != nil {
		return m.createAssistantRoom(r, caller, selection, assistants)
	}
	return m.createForOperator(r, caller, selection)
}

// Authorize the resolved destinations before reserving a Room. Each new
// device binding is checked against this same owner and Space in prepare.
func (m *roomManager) createForOperator(r *http.Request, caller Caller, selection roomSelection) (roomSummary, error) {
	if err := m.checkCreateOperator(r, caller, selection); err != nil {
		return roomSummary{}, err
	}
	return m.create(selection)
}

func (m *roomManager) checkCreateOperator(r *http.Request, caller Caller, selection roomSelection) error {
	if selection.hasRemoteMember() {
		if _, ok := m.workerManagementOrigin(r); !ok || caller.Kind != "human" || caller.MembershipID != "" || caller.ID != requestOperator(r) || !m.workerOwner(caller.ID) || !m.config.access.ownsRequest(r) {
			return ErrIdentity
		}
	}
	return nil
}

// Freeze the previous threshold once; never derive it from a new service default.
func convertManagedRoomConfig(c managedRoomConfig) (managedRoomConfig, error) {
	if c.Version != formatVersion || c.MaxTurns == 0 || c.SessionMaxTurns != 0 {
		return c, ErrVersion
	}
	c.Version = managedConfigVersion
	c.SessionMaxTurns, c.MaxTurns = c.MaxTurns, 0
	return c, nil
}
