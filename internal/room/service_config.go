package room

import (
	"context"
	"io"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Configuration belongs to service assembly. DSH launch/model parameters stay
// concrete until an actual second backend defines its own configuration.
type serviceConfig struct {
	bindTaskPlan       func(*RoomSnapshot, bool)
	isTaskRepository   func(string) bool
	commandExecution   command.Run              // current service release; independent of retained Agent execution
	workspaceCommands  func(string) command.Run // verified deployment; binds a frozen member directory, never its parent
	collaborationLead  MemberIdentity
	collaborationRun   *collaboration.Runner
	platformBinDir     string // Physical control-plane release; independent of saved Session execution.
	platformTempRoot   string // Space-owned tool/CLI temporary material in restricted deployments.
	teamsSource        string // Deployment-level defaults/teams, shared by new and reset Spaces.
	applicationSources map[string]registry.OAuthApplicationSource
	hostTools          hostToolPolicy
	execution          agent.ExecutionFactory
	executionResources *executionResources
	directoryClaims    *spaceDirectoryClaims
	environment        []string
	ownerUserID        string // Explicit owner for non-HTTP component assembly; servers resolve the registered Space owner.
	platformCatalog    *platforms.Catalog
	calendars          *CalendarService

	workspaceProtected   []string
	checkWorkspace       func(string) error
	platformGuidance     func() []platforms.GuidanceView
	platformIdentities   func(context.Context, MemberIdentity) ([]platformHumanIdentity, error)
	inputAdapters        map[notification.SourceID]notificationAdapter
	inputCapabilities    func(string) notification.Capabilities
	unifiedInputs        bool // Normal server composition. Legacy fixture services use the old format.
	inputUpgradeLog      io.Writer
	updates              *uiUpdateHub
	agentNames           *agentNameRegistry
	scheduling           schedulingMode
	modelStartup         *startupConfig
	modelProbe           func(context.Context, dsh.Options) (dsh.ProbeResult, error)
	models               *modelExecution
	modelTargets         map[string]modelSessionSnapshot
	access               *serverAccess
	settings             *systemSettings
	imageMaterials       imageMaterialConfig
	inboxMode            string
	inboxExpiry          notification.ExpiryPolicy
	workspaceOperationID string // verified managed configuration only
	endpoint             string
	cliPath              string
	mergeWindow          time.Duration
	dshTurnTimeout       time.Duration
	maxTurns             uint64
	persistentScheduling bool
	dshProfiles          map[string]dshProfile
	uiProfiles           []string
}
