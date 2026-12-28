package platforms

import (
	"fmt"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/go-aie/teamx/guidance"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Connection describes configuration checks and optional account runtime binding.
// None of these functions run while building a catalog. Credentials remain with
// the original service owner and are only accessed by admitted native calls.
type Connection struct {
	BrowserAuthorization *BrowserAuthorization
	OAuthSetup           *OAuthSetup
	Authentication       *Authentication
	LoginConnect         *LoginConnect
	Authorization        *Authorization
	ProfileSettings      *ProfileSettings
	Bind                 func() ConnectionRuntime
	LegacyIdentity       func(string, platform.Validation) (platform.AccountIdentity, bool)
	Normalize            func(string, string) (string, string, error)
	ValidProfile         func(string, platform.CLIProfile) bool
	ValidMemberAccount   func(registry.Account) bool
}

// ProfileSettings exposes only a CLI-owned profile reference editor. Native
// login and credentials remain with the selected adapter; this is not an OAuth
// or arbitrary form schema. Template fields are trusted static assembly values.
type ProfileSettings struct {
	Label    string              `json:"label"`
	Template platform.CLIProfile `json:"template"`
}

type Tool struct {
	// MemberRead opts an internal account reader into remote text delivery.
	// Only the bounded Messages operation is available on its Host.
	MemberRead platformtools.Bind
	// Override the full tool description when only a subset is available.
	MemberReadDescription           string
	Guidance                        *guidance.Tool
	Bind                            platformtools.Bind
	Process                         *ProcessAdapter
	Definition                      tool.Definition
	Executable, OverrideEnvironment string
}

// Source describes a registered notification implementation. New constructs an
// unbound source without I/O. Bind supplies source-specific admission/recovery;
// the common host retains Room/member gates, persistence and lifecycle drain.
type Source struct {
	// SharedProjectInput is the existing project Inbox source, selected once.
	// It does not create another Inbox owner or persistent source registry.
	SharedProjectInput *SharedProjectInput
	Upgrade            *NotificationUpgrade
	Application        *NotificationApplication
	BindExecution      func(notification.Source, notification.RuntimeHost, NotificationExecution) (notification.Runtime, error)
	ID                 notification.SourceID
	New                func() notification.Source
	Bind               notification.Bind
}

// Definition is produced by an explicit, pure factory. The declaration and
// optional implementations must agree. Factories and source binders are pure;
// codec implementations are immutable. No capability grants execution access.
type Definition struct {
	CodeRepository              *CodeRepositorySource
	CodeReviews                 *CodeReviewSource
	Collaboration               *TaskSource
	NotificationGroup           *NotificationGroup
	RecoverNotificationsOnStart bool
	OAuthApplications           *OAuthApplications
	Guidance                    *guidance.Platform
	Type                        platform.TypeDefinition
	Connection                  *Connection
	Tool                        *Tool
	Sources                     []Source
	Notifications               notification.Capabilities
	ProfileAuthorization        *ProfileAuthorization
	Capabilities                *AccountCapabilities
	Directory                   *Directory
	ToolReads                   *ToolReads
	Queries                     *AccountQueries
	Selection                   *Selection
	References                  *platform.ReferenceCapabilities
	ReferenceApplication        *ReferenceApplication
	Workspace                   *WorkspaceApplication
	Attachments                 *AttachmentApplication
}

type Factory func() Definition

// Catalog owns a checked static snapshot. Returned collections are copies, so
// consumers cannot turn a list query into registration or permission changes.
type Catalog struct {
	types       platform.Catalog
	definitions []Definition
	tools       []Tool // independent accountless contributions
}

func NewCatalog(factories ...Factory) (*Catalog, error) {
	return NewCatalogWithTools(nil, factories...)
}

// NewCatalogWithTools checks platform and independent tools in one namespace.
// Standalone tools have no Provider, account environment or built-in dispatcher.
func NewCatalogWithTools(independent []Tool, factories ...Factory) (*Catalog, error) {
	c := &Catalog{}
	providers, tools := map[string]bool{}, map[string]bool{}
	queryPaths, queryCommands := map[string]bool{}, map[string]bool{}
	notificationWorkspaces := map[string]bool{}
	notificationUpgradeNames := map[string]bool{}
	sharedProjectInput := false
	legacySelection := false
	legacyUpgrade := false
	deploymentKeys := map[string]bool{}
	types := []platform.TypeDefinition{}
	for _, factory := range factories {
		if factory == nil {
			return nil, fmt.Errorf("platform factory missing")
		}
		d := factory()
		if d.CodeRepository != nil && (d.CodeRepository.Workspace == nil || d.Workspace == nil) {
			return nil, fmt.Errorf("incomplete code repository source")
		}
		if r := d.CodeReviews; r != nil && (d.Connection == nil || d.Connection.Bind == nil || !r.valid()) {
			return nil, fmt.Errorf("incomplete code review source")
		}
		if d.Collaboration != nil && d.Collaboration.SafeCodeCompletion && d.Collaboration.Authority == nil {
			return nil, fmt.Errorf("incomplete code task authority")
		}

		if d.Collaboration != nil && (d.Collaboration.Facts == nil || d.Connection == nil || d.Connection.Bind == nil || d.Workspace == nil) {
			return nil, fmt.Errorf("incomplete collaboration task source")
		}
		if d.Selection != nil && d.Selection.LegacyDefault {
			if legacySelection {
				return nil, fmt.Errorf("duplicate legacy selection default")
			}
			legacySelection = true
		}
		if d.Capabilities != nil {
			for os, values := range d.Capabilities.DeploymentStatus {
				for key, value := range values {
					k := os + "/" + key
					if os == "" || key == "" || value == "" || deploymentKeys[k] {
						return nil, fmt.Errorf("invalid or duplicate deployment capability")
					}
					deploymentKeys[k] = true
				}
			}
		}
		for _, source := range d.Sources {
			if source.Upgrade != nil && source.Upgrade.Legacy != nil {
				u := source.Upgrade.Legacy
				if legacyUpgrade || u.Journal == "" || u.Journal != path.Base(u.Journal) || u.Command == "" || u.Label == "" || u.From < 1 || u.To <= u.From {
					return nil, fmt.Errorf("invalid or duplicate legacy upgrade")
				}
				legacyUpgrade = true
			}
		}

		p := d.Type.Provider
		if !tool.ValidName(p) || providers[p] {
			return nil, fmt.Errorf("invalid or duplicate platform provider: %q", p)
		}
		providers[p] = true
		if d.Connection != nil && d.Connection.Normalize == nil {
			return nil, fmt.Errorf("%s: connection normalizer missing", p)
		}
		if c := d.Connection; c != nil && c.LoginConnect != nil {
			a := c.LoginConnect
			if c.Authentication == nil || c.ValidProfile == nil || c.BrowserAuthorization != nil || c.Authorization != nil || d.ProfileAuthorization != nil || c.ProfileSettings != nil || strings.TrimSpace(a.InteractionKind) == "" || a.InvalidField == nil || a.ValidAccount == nil || a.Prepare == nil || a.Settle == nil {
				return nil, fmt.Errorf("%s: incomplete or conflicting login connection", p)
			}
		}
		if c := d.Connection; c != nil && c.Authentication != nil {
			if c.Bind == nil || c.Authentication.New == nil || len(c.Authentication.Actions) == 0 {
				return nil, fmt.Errorf("%s: incomplete authentication", p)
			}
			seen := map[string]bool{}
			for _, action := range c.Authentication.Actions {
				switch action {
				case "discover", "login", "logout", "status", "cancel":
				default:
					return nil, fmt.Errorf("invalid authentication action")
				}
				if seen[action] {
					return nil, fmt.Errorf("duplicate authentication action")
				}
				seen[action] = true
			}
		}
		if c := d.Connection; c != nil && c.Authorization != nil {
			a := c.Authorization
			if c.ProfileSettings != nil || c.Authentication != nil || c.BrowserAuthorization != nil || d.ProfileAuthorization != nil || c.Bind == nil || a.Origin == "" || a.InteractionKind == "" || a.Schema.Application == nil || a.Schema.Subject == nil || a.Schema.GrantedScopes == nil || a.ParseApplication == nil || a.Begin == nil || a.Refresh == nil || a.RefreshOutcome == nil {
				return nil, fmt.Errorf("%s: incomplete authorization", p)
			}
		}
		if c := d.Connection; c != nil && c.OAuthSetup != nil {
			s := c.OAuthSetup
			reserved := slices.Contains([]string{"member", "selection", "selection-interactions", "interactions", "connect", "onboarding"}, p)
			if reserved || c.Bind == nil || s.Prefix != "/v1/platforms/"+p+"/" || s.Parse == nil || s.Apply == nil || s.Impact == nil || s.Redirect == nil {
				return nil, fmt.Errorf("%s: incomplete OAuth setup", p)
			}
		}
		if c := d.Connection; c != nil && c.ProfileSettings != nil {
			s := c.ProfileSettings
			if s.Label == "" || len(s.Label) > 128 || s.Template.Version != 1 || s.Template.Executable == "" || c.Bind == nil || c.ValidProfile == nil || c.ValidMemberAccount == nil {
				return nil, fmt.Errorf("%s: incomplete profile settings", p)
			}
		}
		if (d.Type.ToolType != "") != (d.Tool != nil) {
			return nil, fmt.Errorf("%s: tool declaration mismatch", p)
		}
		if c := d.Connection; c != nil && c.BrowserAuthorization != nil {
			b := c.BrowserAuthorization
			if !b.Schema.Legacy || b.Schema.Application == nil || b.Schema.Source == nil || b.Schema.Source.LoginScopes == nil || b.Schema.Source.Connected == nil || b.Schema.Source.OwnsApplication == nil || b.Schema.Source.RevokedScopes == nil || b.Schema.Source.UpgradeCredential == nil || c.Bind == nil || c.OAuthSetup == nil || b.New == nil || b.Decode == nil || b.Prefix != c.OAuthSetup.Prefix || b.CookiePrefix == "" {
				return nil, fmt.Errorf("%s: incomplete browser authorization", p)
			}
			if a := b.Connection; a != nil {
				if a.ConfigureFlags == nil || a.ValidInput == nil || a.ValidState == nil || a.ConfigureOrigin == nil || a.Start == nil || a.Setup == nil || a.Applications == nil || a.ResolveApplication == nil || a.RecordMatches == nil || a.Fingerprint == nil || a.ValidApplication == nil || a.Identity == nil || a.Discovery == nil || len(a.DiscoveryKeys) == 0 {
					return nil, fmt.Errorf("%s: incomplete source connection", p)
				}
				keys := map[string]bool{}
				for _, key := range a.DiscoveryKeys {
					if !strings.HasPrefix(key, p+"_") || keys[key] {
						return nil, fmt.Errorf("%s: invalid connection discovery key", p)
					}
					keys[key] = true
				}
			}

		}
		if d.Tool != nil {
			t := d.Tool
			if t.MemberRead != nil && !t.Definition.InternalOnly || !tool.ValidName(t.Definition.Name) || t.Definition.Name != d.Type.ToolType || t.Definition.Provider != p || tools[t.Definition.Name] || t.Definition.Executable != "" || t.Definition.InternalOnly == (t.Executable != "") || t.Definition.InternalOnly != (t.Bind != nil) {
				return nil, fmt.Errorf("%s: invalid or duplicate tool implementation", p)
			}
			if t.Process != nil && (t.Definition.InternalOnly || t.Process.Program == nil || t.Process.Arguments == nil || t.Process.Prepare == nil) {
				return nil, fmt.Errorf("%s: incomplete process adapter", p)
			}
			tools[t.Definition.Name] = true
		}
		channels := map[string]bool{}
		for _, channel := range d.Type.NotificationChannels {
			if !tool.ValidName(channel) || channels[channel] {
				return nil, fmt.Errorf("%s: invalid or duplicate notification channel", p)
			}
			channels[channel] = true
		}
		registered := map[string]bool{}
		for _, source := range d.Sources {
			if v := source.SharedProjectInput; v != nil {
				if sharedProjectInput || v.Label == "" || d.Notifications.Input == nil || missingImplementation(d.Notifications.Input.Codec) || !slices.Contains(d.Notifications.Input.Codec.Descriptor().Channels, source.ID.Channel) {
					return nil, fmt.Errorf("%s: invalid or duplicate shared project input", p)
				}
				sharedProjectInput = true
			}
			if source.ID.Provider != p || !channels[source.ID.Channel] || registered[source.ID.Channel] || source.New == nil {
				return nil, fmt.Errorf("%s: notification declaration mismatch", p)
			}

			if u := source.Upgrade; u != nil && (u.Supports == nil || u.Convert == nil || u.Journal == nil) {
				return nil, fmt.Errorf("%s: incomplete notification upgrade", p)
			}
			if a := source.Application; a != nil {
				if r := a.Range; r != nil {
					if r.ConfigKey == "" || r.Normalize == nil || r.Defaults == nil || r.Observe == nil || r.MemberPatch == nil || r.ValidPatch == nil || r.ValidInput == nil || r.Verifications == nil || r.Unchanged == nil || r.ConfigureFlags == nil || a.Settings == nil || a.Configure == nil || a.Retire == nil {
						return nil, fmt.Errorf("%s: incomplete range application", p)
					}
				}
				if a.SelectionConfig != nil && (a.Settings == nil || a.MemberConfig == nil || a.ValidSelectionReceipt == nil || d.Selection == nil || d.Selection.ResultOperation != "member") {
					return nil, fmt.Errorf("%s: incomplete selection result adapter", p)
				}
				if s := a.Settings; s != nil && (s.Decode == nil || s.ConfigHeader == nil || s.Defaults == nil || (a.MemberConfig == nil && a.Range == nil) || s.Polling != nil && (s.Polling.Channel != source.ID.Channel || s.Polling.Label == "" || s.Polling.MinInterval < 1 || s.Polling.MaxInterval < s.Polling.MinInterval)) {
					return nil, fmt.Errorf("%s: incomplete notification settings", p)
				}

				if member := a.LegacyMember; member != nil {
					if member.SelectionPatch != nil && d.Selection == nil {
						return nil, fmt.Errorf("%s: repository member selection requires a selection contribution", p)
					}
					if member.Schema != 4 || member.ValidPatch == nil || member.ValidReceipt == nil || member.CheckBinding == nil || member.ConfigureFlags == nil || a.Settings == nil {
						return nil, fmt.Errorf("%s: incomplete legacy repository member", p)
					}
				}
				if a.Settings != nil && a.Settings.Repository != nil {
					r := a.Settings.Repository
					if r.Prepare == nil || r.Name == nil || a.ReadRepository == nil {
						return nil, fmt.Errorf("%s: incomplete notification repository", p)
					}
					if w := r.Workspace; w != nil {
						if notificationWorkspaces[p] || w.Directory != p+"-workspace-intents" || w.RetryPath != "/v1/platform/"+p+"/workspace/retry" || !tool.ValidName(w.SelectionKind) || w.ValidBinding == nil || w.NormalizeRepository == nil || w.Observe == nil || w.SelectionConfig == nil || w.SelectionEvidence == nil || w.Target == nil || d.Workspace == nil {
							return nil, fmt.Errorf("%s: invalid notification workspace", p)
						}
						notificationWorkspaces[p] = true
					}
				}
				if source.BindExecution == nil || a.Inspect == nil || a.Configure == nil || a.View == nil || a.Summary == nil || a.NeedsRecovery == nil || a.Recover == nil {
					return nil, fmt.Errorf("%s: incomplete notification application", p)
				}
			}
			impl := source.New()
			if missingImplementation(impl) || impl.ID() != source.ID || impl.Schema() <= 0 {
				return nil, fmt.Errorf("%s: notification implementation missing or mismatched", p)
			}
			if u := source.Upgrade; u != nil && u.SourceOnly {
				name := u.Journal(impl.Schema())
				if name != path.Base(name) || !strings.HasSuffix(name, ".notifications-upgrade.json") || strings.ContainsAny(name, "\\\r\n\x00") {
					return nil, fmt.Errorf("%s: invalid source upgrade journal", p)
				}
				if notificationUpgradeNames[name] {
					return nil, fmt.Errorf("%s: duplicate source upgrade journal", p)
				}
				notificationUpgradeNames[name] = true
			}
			registered[source.ID.Channel] = true
		}
		if len(channels) != len(registered) {
			return nil, fmt.Errorf("%s: notification implementation missing", p)
		}
		n := d.Notifications
		if len(channels) == 0 && (n.Input != nil || n.Admission != nil || n.Project != nil || n.MatchAction != nil) {
			return nil, fmt.Errorf("%s: notification capabilities without source", p)
		}
		if n.Input != nil {
			if missingImplementation(n.Input.Codec) || n.Input.EncodeStoredInput == nil || n.Input.DecodeStoredInput == nil {
				return nil, fmt.Errorf("%s: incomplete input codec", p)
			}
			desc := n.Input.Codec.Descriptor()
			if desc.Provider != p || desc.Codec == "" || desc.Schema <= 0 || desc.GroupingVersion <= 0 {
				return nil, fmt.Errorf("%s: invalid input codec descriptor", p)
			}
			if len(desc.Channels) > 0 && !sameChannels(desc.Channels, d.Type.NotificationChannels) {
				return nil, fmt.Errorf("%s: input codec channel mismatch", p)
			}
		}
		if n.Admission != nil && (n.Admission.EvidencePath == nil || n.Admission.Inspect == nil) {
			return nil, fmt.Errorf("%s: incomplete notification admission", p)
		}
		if a := d.Attachments; a != nil && (a.Discover == nil || a.Match == nil || a.Account == nil || a.Download == nil) {
			return nil, fmt.Errorf("%s: incomplete attachment application", p)
		}
		if w := d.Workspace; w != nil && (w.Kind == "" || w.Repository == nil || w.Verify == nil || w.Prepare == nil || w.Execute == nil) {
			return nil, fmt.Errorf("%s: incomplete workspace application", p)
		}
		if w := d.Workspace; w != nil && w.Askpass != nil {
			// The existing private askpass command has no provider argument. Keep its
			// one selected adapter explicit rather than choosing among several providers.
			for _, prior := range c.definitions {
				if prior.Workspace != nil && prior.Workspace.Askpass != nil {
					return nil, fmt.Errorf("multiple private askpass adapters require explicit binding selection")
				}
			}
		}

		if a := d.ReferenceApplication; a != nil && (d.References == nil || a.Access == nil || a.Bind == nil || (n.Input != nil && a.Followup == nil) || a.Timeout <= 0) {
			return nil, fmt.Errorf("%s: incomplete reference application", p)
		}
		if d.References != nil {
			if d.References.Resolve == nil && d.References.Read == nil && len(d.References.Actions) == 0 {
				return nil, fmt.Errorf("%s: reference implementation missing", p)
			}
			for operation, action := range d.References.Actions {
				if operation == "" || action.Spec.Operation != operation || action.Inspect == nil || action.Execute == nil {
					return nil, fmt.Errorf("%s: invalid reference action", p)
				}
			}
		}
		if s := d.Selection; s != nil && (s.ValidInput == nil || s.ValidDraft == nil || s.ValidResult == nil || s.Summary == nil || s.Bind == nil || s.Timeout <= 0 || s.ResultOperation != "" && s.ResultOperation != "member") {
			return nil, fmt.Errorf("%s: incomplete selection capability", p)
		}
		if g := d.NotificationGroup; g != nil {
			// This is the existing single coupled desired-settings owner. A second
			// coupled family needs explicit per-provider storage before it can be added.
			for _, prior := range c.definitions {
				if prior.NotificationGroup != nil {
					return nil, fmt.Errorf("multiple coupled notification families")
				}
			}
			if g.Provider != p || g.Schema != 4 || g.File != p+"-notifications.json" || g.Path != "/v1/platform/"+p+"/notifications" || g.ViewKey != p || g.ListKey != p+"_platforms" || g.MemberKey != p+"_notifications" || len(g.Channels) == 0 || g.Decode == nil || g.Normalize == nil || g.Defaults == nil || g.ValidateSources == nil || g.Prepare == nil || g.Channel == nil || g.ChannelEnabled == nil || g.ConfigApplied == nil || g.AccountApplied == nil || g.Legacy == nil || g.Backfill == nil || g.MemberPatch == nil || g.Upgrade == nil || g.Generation == nil || g.ValidateMemberInput == nil || g.ValidateMemberProject == nil || g.ConfigureMemberFlags == nil {
				return nil, fmt.Errorf("%s: incomplete coupled notification family", p)
			}
			if g.SelectionPatch != nil && d.Selection == nil {
				return nil, fmt.Errorf("%s: notification selection patch requires selection", p)
			}
			seenChannels := map[string]bool{}
			for _, ch := range g.Channels {
				found := false
				for _, source := range d.Sources {
					if source.ID.Channel == ch && source.ID.Provider == p && source.Application != nil && source.Application.ChannelConfiguration != nil {
						found = true
					}
				}
				if !found || seenChannels[ch] {
					return nil, fmt.Errorf("%s: invalid coupled source", p)
				}
				seenChannels[ch] = true
			}
		}

		if a := d.OAuthApplications; a != nil && (a.Provider != p || a.Path != "/v1/deployment/"+a.Command || a.StorageFile != a.Command+".json" || !tool.ValidName(a.Command) || a.CallbackPath == "" || a.ParseCommand == nil || a.Decode == nil || a.PrepareCommand == nil || a.GrantProvider == nil || a.Open == nil || a.Prepare == nil) {
			return nil, fmt.Errorf("%s: incomplete application control", p)
		}
		if a := d.ProfileAuthorization; a != nil {
			if d.Connection == nil || a.Decode == nil || a.Validate == nil || a.Bind == nil || a.ValidInput == nil || a.ValidState == nil || a.Origin == "" || a.SetupBrand == "" || a.InteractionKind == "" || a.Schema != 2 || len(a.Actions) == 0 || a.Label == "" || a.ConfigurationError == nil || a.ErrorCode == nil || a.IdentityError == nil || a.Image == nil {
				return nil, fmt.Errorf("%s: incomplete profile authorization", p)
			}
			seen := map[string]bool{}
			for _, action := range a.Actions {
				if !slices.Contains([]string{"discover", "setup", "login", "permissions", "logout", "status", "cancel", "qrcode"}, action) || seen[action] {
					return nil, fmt.Errorf("%s: invalid profile action", p)
				}
				seen[action] = true
			}
			if d.Connection.Authentication != nil || d.Connection.BrowserAuthorization != nil {
				return nil, fmt.Errorf("%s: conflicting authorization family", p)
			}
		}
		if a := d.Capabilities; a != nil {
			if d.Connection == nil || a.MaxAge <= 0 || a.Empty == nil || a.ProjectMember == nil || a.Bind == nil || a.ErrorCode == nil || a.AuthorizationRequired == nil || a.ValidReceipt == nil {
				return nil, fmt.Errorf("%s: incomplete account capabilities", p)
			}
		}
		if q := d.Directory; q != nil {
			if d.Connection == nil || q.Path != "/v1/platform/"+p+"/chats" || queryPaths[q.Path] || q.Decode == nil || q.Valid == nil || q.ValidAccount == nil || q.Bind == nil || q.MemberResult == nil || q.ValidateEvidence == nil {
				return nil, fmt.Errorf("%s: incomplete or duplicate directory", p)
			}
			if q.Command == nil || q.Command.Name != "chats" || q.Command.Path != "/v1/platforms/chats" || q.Command.Configure == nil || q.Command.Help == "" || queryPaths[q.Command.Path] || queryCommands[q.Command.Name] {
				return nil, fmt.Errorf("%s: invalid or duplicate directory command", p)
			}
			queryPaths[q.Command.Path] = true
			queryCommands[q.Command.Name] = true
			queryPaths[q.Path] = true
		}
		if err := validateToolReads(d, queryPaths); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if err := validateAccountQueries(d, queryPaths, queryCommands); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if err := validatePlatformGuidance(d); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if d.Tool != nil {
			if err := validateToolGuidance(d.Tool.Guidance); err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
		}
		checked := cloneDefinition(d)
		if checked.Tool != nil {
			deriveSkill(checked.Tool)
		}
		c.definitions = append(c.definitions, checked)
		types = append(types, checked.Type)
	}
	for _, t := range independent {
		d := t.Definition
		if !tool.ValidName(d.Name) || tools[d.Name] || t.Executable == "" || d.Executable != "" || d.Provider != "" || d.InternalOnly || t.Bind != nil || t.MemberRead != nil || len(d.Environment) != 0 {
			return nil, fmt.Errorf("invalid or duplicate independent tool: %q", d.Name)
		}
		if err := validateToolGuidance(t.Guidance); err != nil {
			return nil, fmt.Errorf("%s: %w", d.Name, err)
		}
		t.Guidance = cloneToolGuidance(t.Guidance)
		deriveSkill(&t)
		tools[d.Name] = true
		t.Definition.Dependencies = slices.Clone(d.Dependencies)
		c.tools = append(c.tools, t)
	}
	c.types = platform.NewCatalog(types)
	return c, nil
}

func sameChannels(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func cloneDefinition(d Definition) Definition {
	if d.CodeRepository != nil {
		v := *d.CodeRepository
		d.CodeRepository = &v
	}
	if d.CodeReviews != nil {
		v := *d.CodeReviews
		d.CodeReviews = &v
	}
	if d.Collaboration != nil {
		v := *d.Collaboration
		d.Collaboration = &v
	}
	if d.NotificationGroup != nil {
		g := *d.NotificationGroup
		g.Channels = slices.Clone(g.Channels)
		d.NotificationGroup = &g
	}
	d.ProfileAuthorization = cloneProfileAuthorization(d.ProfileAuthorization)
	d.Capabilities = cloneAccountCapabilities(d.Capabilities)
	d.Directory = cloneDirectory(d.Directory)
	d.ToolReads = cloneToolReads(d.ToolReads)
	d.Queries = cloneAccountQueries(d.Queries)
	if d.Attachments != nil {
		v := *d.Attachments
		d.Attachments = &v
	}
	if d.Workspace != nil {
		v := *d.Workspace
		d.Workspace = &v
	}
	if d.ReferenceApplication != nil {
		v := *d.ReferenceApplication
		if v.Inbox != nil {
			inbox := *v.Inbox
			v.Inbox = &inbox
		}
		d.ReferenceApplication = &v
	}
	if d.OAuthApplications != nil {
		v := *d.OAuthApplications
		d.OAuthApplications = &v
	}
	if d.Selection != nil {
		v := *d.Selection
		d.Selection = &v
	}
	d.Guidance = clonePlatformGuidance(d.Guidance)
	d.Type.NotificationChannels = slices.Clone(d.Type.NotificationChannels)
	d.Sources = slices.Clone(d.Sources)
	for i := range d.Sources {
		if s := d.Sources[i].SharedProjectInput; s != nil {
			v := *s
			d.Sources[i].SharedProjectInput = &v
		}
		if u := d.Sources[i].Upgrade; u != nil {
			v := *u
			if u.Legacy != nil {
				legacy := *u.Legacy
				v.Legacy = &legacy
			}
			d.Sources[i].Upgrade = &v
		}
		if a := d.Sources[i].Application; a != nil {
			v := cloneNotificationApplication(*a)
			d.Sources[i].Application = &v
		}
	}
	if d.Connection != nil {
		v := *d.Connection
		if v.BrowserAuthorization != nil {
			b := *v.BrowserAuthorization
			if b.Schema.Source != nil {
				source := *b.Schema.Source
				b.Schema.Source = &source
			}
			if b.Connection != nil {
				a := *b.Connection
				a.DiscoveryKeys = slices.Clone(a.DiscoveryKeys)
				b.Connection = &a
			}
			v.BrowserAuthorization = &b
		}
		if v.OAuthSetup != nil {
			s := *v.OAuthSetup
			v.OAuthSetup = &s
		}
		if v.LoginConnect != nil {
			a := *v.LoginConnect
			v.LoginConnect = &a
		}
		if v.Authentication != nil {
			a := *v.Authentication
			a.Actions = slices.Clone(a.Actions)
			v.Authentication = &a
		}
		if v.Authorization != nil {
			a := *v.Authorization
			v.Authorization = &a
		}
		if v.ProfileSettings != nil {
			s := *v.ProfileSettings
			v.ProfileSettings = &s
		}
		d.Connection = &v
	}
	if d.Tool != nil {
		v := *d.Tool
		if v.Process != nil {
			p := *v.Process
			v.Process = &p
		}
		v.Guidance = cloneToolGuidance(v.Guidance)
		v.Definition.Environment = maps.Clone(v.Definition.Environment)
		v.Definition.Dependencies = slices.Clone(v.Definition.Dependencies)
		d.Tool = &v
	}
	d.Notifications = cloneNotifications(d.Notifications)
	if d.References != nil {
		v := cloneReferences(*d.References)
		d.References = &v
	}
	return d
}

func (d Definition) supportsConnect() bool {
	conn := d.Connection
	return conn != nil && (conn.LoginConnect != nil || conn.Authorization != nil || d.ProfileAuthorization != nil ||
		conn.BrowserAuthorization != nil && conn.BrowserAuthorization.Connection != nil)
}

// SupportsConnect reports command support, independent of deployment readiness.
func (c *Catalog) SupportsConnect(provider string) bool {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider {
				return d.supportsConnect()
			}
		}
	}
	return false
}

func (c *Catalog) Types() platform.Catalog { return c.types }
func (c *Catalog) Definitions() []Definition {
	if c == nil {
		return nil
	}
	out := make([]Definition, 0, len(c.definitions))
	for _, d := range c.definitions {
		out = append(out, cloneDefinition(d))
	}
	return out
}
func (c *Catalog) NotificationCapabilities(provider string) notification.Capabilities {
	for _, d := range c.definitions {
		if d.Type.Provider == provider {
			return cloneNotifications(d.Notifications)
		}
	}
	return notification.Capabilities{}
}
func (c *Catalog) ReferenceCapabilities(provider string) (platform.ReferenceCapabilities, bool) {
	for _, d := range c.definitions {
		if d.Type.Provider == provider && d.References != nil {
			return cloneReferences(*d.References), true
		}
	}
	return platform.ReferenceCapabilities{}, false
}

// Tools binds executable paths only when the outer composition requests them.
// Static catalog construction never reads the environment or filesystem.
func (c *Catalog) Tools(resolve func(name, overrideEnvironment string) string) []tool.Definition {
	out := []tool.Definition{}
	for _, d := range c.Definitions() {
		if d.Tool == nil {
			continue
		}
		v := d.Tool.Definition
		if d.Tool.Executable != "" {
			v.Executable = resolve(d.Tool.Executable, d.Tool.OverrideEnvironment)
		}
		out = append(out, v)
	}
	for _, t := range c.tools {
		v := t.Definition
		v.Dependencies = slices.Clone(v.Dependencies)
		v.Executable = resolve(t.Executable, t.OverrideEnvironment)
		out = append(out, v)
	}
	return out
}

func missingImplementation(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return rv.IsNil()
	default:
		return false
	}
}

func cloneNotifications(n notification.Capabilities) notification.Capabilities {
	if n.Input != nil {
		v := *n.Input
		n.Input = &v
	}
	if n.Admission != nil {
		v := *n.Admission
		n.Admission = &v
	}
	return n
}

func cloneReferences(v platform.ReferenceCapabilities) platform.ReferenceCapabilities {
	v.CredentialKinds = slices.Clone(v.CredentialKinds)
	v.Actions = maps.Clone(v.Actions)
	for op, action := range v.Actions {
		action.Spec.ObjectTypes = slices.Clone(action.Spec.ObjectTypes)
		action.Spec.InputSchema = slices.Clone(action.Spec.InputSchema)
		v.Actions[op] = action
	}
	return v
}

func (c *Catalog) memberReadTool(provider string) *Tool {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.Tool != nil && d.Tool.MemberRead != nil && d.Connection != nil && (d.Connection.Authorization != nil || d.ProfileAuthorization != nil) {
				return d.Tool
			}
		}
	}
	return nil
}

func (c *Catalog) MemberRead(provider string) platformtools.Bind {
	if t := c.memberReadTool(provider); t != nil {
		return t.MemberRead
	}
	return nil
}

func (c *Catalog) MemberReadDescription(provider string) string {
	t := c.memberReadTool(provider)
	if t == nil {
		return ""
	}
	if t.MemberReadDescription != "" {
		return t.MemberReadDescription
	}
	return t.Definition.Description
}

// ToolRuntime returns only the explicitly selected built-in application adapter.
func (c *Catalog) ToolRuntime(provider string) platformtools.Bind {
	for _, d := range c.definitions {
		if d.Type.Provider == provider && d.Tool != nil {
			return d.Tool.Bind
		}
	}
	return nil
}
