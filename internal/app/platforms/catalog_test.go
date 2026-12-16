package platforms_test

import (
	"context"
	"encoding/json"
	accountplatform "github.com/go-aie/teamx/testdata/account-platform"
	repositoryplatform "github.com/go-aie/teamx/testdata/repository-platform"
	"reflect"
	"testing"
	"time"

	gitlabplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	scionplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func notificationOnly() platforms.Definition {
	return platforms.Definition{Type: platform.TypeDefinition{Provider: "gitlab", NotificationChannels: []string{"events"}}, Sources: []platforms.Source{{ID: gitlab.EventsSourceID, New: func() notification.Source { return &gitlab.EventsSource{} }}}}
}
func toolOnly() platforms.Definition {
	d := scionplatform.Definition()
	d.Guidance = nil
	d.Type.NotificationChannels = nil
	d.Sources = nil
	d.Notifications = notification.Capabilities{}
	return d
}

func TestOptionalCapabilitiesRemainIndependent(t *testing.T) {
	catalog, err := platforms.NewCatalog(notificationOnly, toolOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range catalog.GuidanceViews(nil) {
		if v.Provider == "gitlab" && v.AccountSetup != "" {
			t.Fatal("notification source advertised account setup", v)
		}
	}
	d, ok := catalog.Types().LookupType("gitlab")
	if !ok || d.ToolType != "" || len(d.NotificationChannels) != 1 {
		t.Fatal(d)
	}
	if catalog.NotificationCapabilities("gitlab").Input != nil {
		t.Fatal("source implicitly acquired a codec")
	}
	if _, ok := catalog.ReferenceCapabilities("gitlab"); ok {
		t.Fatal("source implicitly acquired references")
	}
	tools := catalog.Tools(func(name, _ string) string { return name })
	if len(tools) != 1 || tools[0].Provider != "scion" {
		t.Fatal(tools)
	}
}

func TestScionConnectOptIn(t *testing.T) {
	d := scionplatform.Definition()
	d.Connection.LoginConnect = nil
	factory := func() platforms.Definition { return d }
	c, err := platforms.NewCatalog(factory)
	if err != nil || c.SupportsConnect("scion") || c.GuidanceViews(nil)[0].AccountSetup != "" {
		t.Fatal("settings login implied conversation support", err)
	}
	d = scionplatform.Definition()
	c, err = platforms.NewCatalog(factory, larkplatform.Definition)
	if err != nil || !c.SupportsConnect("scion") {
		t.Fatal("missing conversation support", err)
	}
	if v := c.GuidanceViews(map[string]string{"scion": "disabled"})[0]; v.AccountSetup != "" || v.Onboarding != nil || v.Allowed {
		t.Fatal("disabled provider advertised login", v)
	}
	d.Connection.LoginConnect.Settle = nil
	if _, err := platforms.NewCatalog(factory); err == nil || c.Definitions()[0].Connection.LoginConnect.Settle == nil {
		t.Fatal("incomplete declaration or mutable catalog")
	}
	d = scionplatform.Definition()
	d.Connection.BrowserAuthorization = gitlabplatform.Definition().Connection.BrowserAuthorization
	if _, err := platforms.NewCatalog(factory); err == nil {
		t.Fatal("conflicting connect declarations")
	}
}

func TestCatalogRejectsInconsistentRegistrations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*platforms.Definition)
	}{
		{"missing tool", func(d *platforms.Definition) { d.Tool = nil }},
		{"undeclared tool", func(d *platforms.Definition) { d.Type.ToolType = "" }},
		{"wrong tool provider", func(d *platforms.Definition) { d.Tool.Definition.Provider = "other" }},
		{"wrong tool type", func(d *platforms.Definition) { d.Tool.Definition.Name = "other" }},
		{"missing executable", func(d *platforms.Definition) { d.Tool.Executable = "" }},
		{"missing source", func(d *platforms.Definition) { d.Sources = d.Sources[:1] }},
		{"undeclared source", func(d *platforms.Definition) { d.Type.NotificationChannels = []string{"events"} }},
		{"duplicate channel", func(d *platforms.Definition) {
			d.Type.NotificationChannels = append(d.Type.NotificationChannels, "events")
		}},
		{"duplicate source", func(d *platforms.Definition) { d.Sources = append(d.Sources, d.Sources[0]) }},
		{"missing source factory", func(d *platforms.Definition) { d.Sources[0].New = nil }},
		{"nil source", func(d *platforms.Definition) { d.Sources[0].New = func() notification.Source { return nil } }},
		{"typed nil source", func(d *platforms.Definition) {
			d.Sources[0].New = func() notification.Source { return (*gitlab.EventsSource)(nil) }
		}},
		{"wrong source implementation", func(d *platforms.Definition) {
			d.Sources[0].New = func() notification.Source { return &gitlab.TodosSource{} }
		}},
		{"incomplete codec", func(d *platforms.Definition) { d.Notifications.Input.EncodeStoredInput = nil }},
		{"wrong codec provider", func(d *platforms.Definition) { d.Notifications.Input = larkplatform.Definition().Notifications.Input }},
		{"incomplete admission", func(d *platforms.Definition) { d.Notifications.Admission = &notification.AdmissionCapability{} }},
		{"empty references", func(d *platforms.Definition) { d.References = &platform.ReferenceCapabilities{} }},
		{"missing input codec", func(d *platforms.Definition) { d.Notifications.Input.Codec = nil }},
		{"missing input encoder", func(d *platforms.Definition) { d.Notifications.Input.EncodeStoredInput = nil }},
		{"missing input decoder", func(d *platforms.Definition) { d.Notifications.Input.DecodeStoredInput = nil }},
		{"wrong source implementation", func(d *platforms.Definition) {
			d.Sources[0].New = func() notification.Source { return &gitlab.TodosSource{} }
		}},
		{"missing normalizer", func(d *platforms.Definition) { d.Connection.Normalize = nil }},
		{"missing setup parser", func(d *platforms.Definition) { d.Connection.OAuthSetup.Parse = nil }},
		{"missing setup impact", func(d *platforms.Definition) { d.Connection.OAuthSetup.Impact = nil }},
		{"wrong setup route", func(d *platforms.Definition) { d.Connection.OAuthSetup.Prefix = "/v1/platforms/other/" }},
		{"shared inbox without codec", func(d *platforms.Definition) { d.Notifications.Input = nil }},
		{"shared inbox on wrong channel", func(d *platforms.Definition) { d.Sources[0].ID.Channel = "other" }},
		{"duplicate shared inbox source", func(d *platforms.Definition) { d.Sources[1].SharedProjectInput = d.Sources[0].SharedProjectInput }},
		{"inconsistent action", func(d *platforms.Definition) {
			a := d.References.Actions[platform.OperationObjectComment]
			a.Spec.Operation = platform.OperationMessageSend
			d.References.Actions[platform.OperationObjectComment] = a
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := platforms.NewCatalog(func() platforms.Definition { d := gitlabplatform.Definition(); tc.change(&d); return d })
			if err == nil {
				t.Fatal("inconsistent registration accepted")
			}
		})
	}
	for _, factories := range [][]platforms.Factory{{nil}, {gitlabplatform.Definition, gitlabplatform.Definition}, {func() platforms.Definition { return platforms.Definition{} }}, {toolOnly, func() platforms.Definition {
		d := toolOnly()
		d.Type.Provider = "other"
		d.Tool.Definition.Provider = "other"
		return d
	}}} {
		if _, err := platforms.NewCatalog(factories...); err == nil {
			t.Fatal("missing or duplicate registration accepted")
		}
	}
}

func TestCatalogSnapshotsCannotMutateOtherConsumers(t *testing.T) {
	original := gitlabplatform.Definition()
	catalog, err := platforms.NewCatalog(func() platforms.Definition { return original })
	if err != nil {
		t.Fatal(err)
	}
	original.Type.NotificationChannels[0] = "changed"
	original.Tool.Definition.Environment["GITLAB_TOKEN"] = "changed"
	original.Notifications.Input.EncodeStoredInput = nil
	defs := catalog.Definitions()
	defs[0].Sources[0].ID.Channel = "changed"
	defs[0].Tool.Definition.Dependencies[0].Name = "changed"
	defs[0].Connection.Normalize = nil
	defs[0].Connection.OAuthSetup.Prefix = "/changed/"
	defs[0].Sources[0].SharedProjectInput.Label = "changed"
	refs, _ := catalog.ReferenceCapabilities("gitlab")
	for op, a := range refs.Actions {
		a.Spec.InputSchema[0] = '!'
		if len(a.Spec.ObjectTypes) > 0 {
			a.Spec.ObjectTypes[0] = "changed"
		}
		delete(refs.Actions, op)
	}
	fresh, _ := catalog.ReferenceCapabilities("gitlab")
	defs = catalog.Definitions()
	if defs[0].Connection.OAuthSetup.Prefix != "/v1/platforms/gitlab/" || defs[0].Sources[0].SharedProjectInput.Label != "共享 GitLab 项目" {
		t.Fatal("consumer mutated selected setup or shared input")
	}
	if defs[0].Type.NotificationChannels[0] != "events" || defs[0].Tool.Definition.Environment["GITLAB_TOKEN"] != "token" || defs[0].Notifications.Input.EncodeStoredInput == nil || defs[0].Sources[0].ID != gitlab.EventsSourceID || defs[0].Tool.Definition.Dependencies[0].Name != "glab" || defs[0].Connection.Normalize == nil || len(fresh.Actions) == 0 {
		t.Fatal("consumer mutated the catalog")
	}
	for _, a := range fresh.Actions {
		if a.Spec.InputSchema[0] != '{' {
			t.Fatal("reference schema was shared")
		}
	}
}

func TestBuiltinToolRuntimeIsSelectedAndStatic(t *testing.T) {
	called := false
	factory := func() platforms.Definition {
		d := larkplatform.Definition()
		original := d.Tool.Bind
		d.Tool.Bind = func(host platformtools.Host) platformtools.Runtime { called = true; return original(host) }
		return d
	}
	c, err := platforms.NewCatalog(factory)
	if err != nil || called {
		t.Fatal("static declaration bound a runtime", err)
	}
	bind := c.ToolRuntime("lark")
	if bind == nil || called {
		t.Fatal("lookup acquired a resource")
	}
	definitions := c.Definitions()
	definitions[0].Tool.Bind = nil
	if c.ToolRuntime("lark") == nil {
		t.Fatal("copy mutated selected binding")
	}
	if !bind(nil).Help([]string{"--help"}) || !called {
		t.Fatal("selected binding not used")
	}
	empty, err := platforms.NewCatalog()
	if err != nil || empty.ToolRuntime("lark") != nil {
		t.Fatal("unselected implementation available", err)
	}
	_, err = platforms.NewCatalog(func() platforms.Definition { d := larkplatform.Definition(); d.Tool.Bind = nil; return d })
	if err == nil {
		t.Fatal("internal tool without runtime accepted")
	}
	_, err = platforms.NewCatalog(func() platforms.Definition {
		d := scionplatform.Definition()
		d.Tool.Bind = larkplatform.BindTool
		return d
	})
	if err == nil {
		t.Fatal("executable with built-in runtime accepted")
	}
}

func TestOAuthSetupCannotClaimCoreRouteNamespace(t *testing.T) {
	for _, provider := range []string{"member", "selection", "selection-interactions", "interactions", "connect", "onboarding"} {
		_, err := platforms.NewCatalog(func() platforms.Definition {
			c := gitlabplatform.Definition().Connection
			c.OAuthSetup.Prefix = "/v1/platforms/" + provider + "/"
			return platforms.Definition{Type: platform.TypeDefinition{Provider: provider}, Connection: c}
		})
		if err == nil {
			t.Fatal("core route namespace claimed", provider)
		}
	}
}

func TestScionNotificationStaticSelection(t *testing.T) {
	c, e := platforms.NewCatalog(scionplatform.Definition)
	if e != nil {
		t.Fatal(e)
	}
	sources := c.Definitions()[0].Sources
	if len(sources) != 1 || sources[0].ID.Provider != "scion" || sources[0].ID.Channel != "workitems" || sources[0].New().Schema() != 1 || sources[0].Bind == nil || c.NotificationCapabilities("scion").Input == nil {
		t.Fatal("Scion notification capabilities not assembled")
	}
	empty, e := platforms.NewCatalog()
	if e != nil || len(empty.Definitions()) != 0 || empty.NotificationCapabilities("scion").Input != nil {
		t.Fatal("empty catalog acquired Scion")
	}
}

func TestSelectedProcessAdapterIsStaticAndIsolated(t *testing.T) {
	original := scionplatform.Definition()
	called := false
	program, arguments, prepare := original.Tool.Process.Program, original.Tool.Process.Arguments, original.Tool.Process.Prepare
	original.Tool.Process.Program = func(e platforms.ConnectionEnvironment, d tool.Definition, restricted bool) tool.Definition {
		called = true
		return program(e, d, restricted)
	}
	original.Tool.Process.Arguments = func(args []string, restricted bool) (bool, error) { called = true; return arguments(args, restricted) }
	original.Tool.Process.Prepare = func(q platforms.ProcessRequest) (tool.Process, error) { called = true; return prepare(q) }
	catalog, err := platforms.NewCatalog(func() platforms.Definition { return original })
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("static catalog executed a process callback")
	}
	original.Tool.Process.Arguments = nil
	copy := catalog.Definitions()
	copy[0].Tool.Process.Prepare = nil
	adapter, ok := catalog.ProcessAdapter("scion")
	if !ok || adapter.Arguments == nil || adapter.Prepare == nil {
		t.Fatal("mutable process registration escaped its snapshot")
	}
	if _, ok := catalog.ProcessAdapter("gitlab"); ok {
		t.Fatal("unselected native adapter became available")
	}
	for _, mutate := range []func(*platforms.ProcessAdapter){
		func(p *platforms.ProcessAdapter) { p.Program = nil },
		func(p *platforms.ProcessAdapter) { p.Arguments = nil },
		func(p *platforms.ProcessAdapter) { p.Prepare = nil },
	} {
		_, err := platforms.NewCatalog(func() platforms.Definition {
			d := scionplatform.Definition()
			mutate(d.Tool.Process)
			return d
		})
		if err == nil {
			t.Fatal("incomplete native process contract accepted")
		}
	}
}

func TestNotificationApplicationSelectionIsValidatedAndDetached(t *testing.T) {
	c, err := platforms.NewCatalog(scionplatform.Definition)
	if err != nil {
		t.Fatal(err)
	}
	id := notification.SourceID{Provider: "scion", Channel: "workitems"}
	a, ok := c.NotificationApplication(id)
	if !ok || a.Inspect == nil {
		t.Fatal("selected notification application missing")
	}
	a.Inspect = nil
	d := c.Definitions()[0]
	d.Sources[0].Application.Inspect = nil
	current, ok := c.NotificationApplication(id)
	if !ok || current.Inspect == nil {
		t.Fatal("application query mutated catalog")
	}
	if _, ok = c.NotificationApplication(notification.SourceID{Provider: "gitlab", Channel: "todos"}); ok {
		t.Fatal("unselected application acquired defaults")
	}
	for _, change := range []func(*platforms.Source){
		func(s *platforms.Source) { s.BindExecution = nil },
		func(s *platforms.Source) { s.Application.Configure = nil },
		func(s *platforms.Source) { s.Application.Inspect = nil },
	} {
		if _, err := platforms.NewCatalog(func() platforms.Definition { d := scionplatform.Definition(); change(&d.Sources[0]); return d }); err == nil {
			t.Fatal("incomplete application accepted")
		}
	}
}

func TestSourceOAuthAndCoupledDeclarationsAreFrozen(t *testing.T) {
	d := gitlabplatform.Definition()
	c, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	d.Connection.BrowserAuthorization.Schema.Source.LoginScopes = nil
	d.Connection.BrowserAuthorization.Connection.DiscoveryKeys[0] = "foreign"
	d.NotificationGroup.Channels[0] = "foreign"
	d.OAuthApplications.Path = "/foreign"
	first := c.Definitions()[0]
	if !first.Connection.BrowserAuthorization.Schema.Source.LoginScopes([]string{"api"}) || first.Connection.BrowserAuthorization.Connection.DiscoveryKeys[0] == "foreign" || first.NotificationGroup.Channels[0] != "events" || first.OAuthApplications.Path == "/foreign" {
		t.Fatal("factory mutation escaped into selected declarations")
	}
	first.Connection.BrowserAuthorization.Schema.Source.LoginScopes = nil
	first.NotificationGroup.Channels[0] = "foreign"
	next := c.Definitions()[0]
	if next.Connection.BrowserAuthorization.Schema.Source.LoginScopes == nil || next.NotificationGroup.Channels[0] != "events" {
		t.Fatal("reader mutated another consumer's native rules")
	}
}

func TestSelectedReadContributionsAreDetachedAndRejectCollisions(t *testing.T) {
	d := larkplatform.Definition()
	c, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	d.Directory.Command.Name = "mutated"
	d.ToolReads.Routes[0].Path = "/mutated"
	q, ok := c.Directory("lark")
	if !ok || q.Command.Name != "chats" {
		t.Fatal("declaration was not frozen")
	}
	q.Command.Path = "/mutated"
	_, q, ok = c.DirectoryMemberRoute("/v1/platforms/chats")
	if !ok || q.Command.Path != "/v1/platforms/chats" {
		t.Fatal("directory snapshot escaped")
	}
	_, _, reads, ok := c.ToolReadRoute("/v1/platform/lark/messages")
	if !ok {
		t.Fatal("missing selected route")
	}
	reads.Routes[1].Path = "/mutated"
	if _, _, _, ok := c.ToolReadRoute("/v1/platform/lark/messages"); !ok {
		t.Fatal("tool route snapshot escaped")
	}
	cmd, ok := c.QueryCommand("chats")
	if !ok || cmd.Path != "/v1/platforms/chats" {
		t.Fatal("missing selected command")
	}
	empty, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok := empty.ToolReadRoute("/v1/platform/lark/messages"); ok {
		t.Fatal("unselected tool route")
	}
	if _, _, ok := empty.DirectoryRoute("/v1/platform/lark/chats"); ok {
		t.Fatal("unselected directory route")
	}
	if _, ok := empty.QueryCommand("chats"); ok {
		t.Fatal("unselected directory command")
	}
	for _, mutate := range []func(*platforms.Definition){
		func(d *platforms.Definition) { d.ToolReads.Routes = append(d.ToolReads.Routes, d.ToolReads.Routes[0]) },
		func(d *platforms.Definition) { d.ToolReads.Routes[0].Path = "/v1/platforms/lark/login" },
		func(d *platforms.Definition) { d.Directory.Path = "/v1/platforms/connect/start" },
		func(d *platforms.Definition) { d.Directory.Command.Path = "/v1/platforms/member/get" },
	} {
		d := larkplatform.Definition()
		mutate(&d)
		if _, err := platforms.NewCatalog(func() platforms.Definition { return d }); err == nil {
			t.Fatal("invalid read contribution accepted")
		}
	}
}

func TestNotificationGroupObservationSurvivesWireRoundTrip(t *testing.T) {
	c, err := platforms.ProjectNotificationGroupConfig(struct {
		Enabled    bool                `json:"enabled"`
		PlatformID string              `json:"platform_id"`
		Target     notification.Target `json:"target"`
		Native     struct {
			ID int64 `json:"id"`
		} `json:"native"`
	}{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	c.BackfillStart = time.Unix(1700000000, 0).UTC()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var reopened platforms.NotificationGroupConfig
	if err = json.Unmarshal(raw, &reopened); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, reopened) {
		t.Fatal("reopening changed a frozen observation", string(c.Native), string(reopened.Native))
	}
}

func TestSelectedProfileAndRangeMetadataIsFrozen(t *testing.T) {
	original := larkplatform.Definition()
	c, err := platforms.NewCatalog(func() platforms.Definition { return original })
	if err != nil {
		t.Fatal(err)
	}
	original.ProfileAuthorization.Actions[0] = "changed"
	original.Capabilities.DeploymentStatus["linux"]["lark_send"] = "changed"
	original.Sources[0].Upgrade.Legacy.Command = "changed"
	view := c.Definitions()[0]
	if view.ProfileAuthorization.Actions[0] != "discover" || view.Capabilities.DeploymentStatus["linux"]["lark_send"] != "account_pinning_unavailable" || view.Sources[0].Upgrade.Legacy.Command != "upgrade-lark" {
		t.Fatal("factory mutated checked snapshot")
	}
	view.ProfileAuthorization.Actions[0] = "changed"
	view.Sources[0].Upgrade.Legacy.Command = "changed"
	caps, ok := c.AccountCapabilities("lark")
	if !ok {
		t.Fatal("missing selected capability")
	}
	caps.DeploymentStatus["linux"]["lark_send"] = "changed"
	status := c.DeploymentCapabilities("linux")
	status["lark_send"] = "changed"
	if c.ProfileAuthorization("lark").Actions[0] != "discover" || c.DeploymentCapabilities("linux")["lark_send"] != "account_pinning_unavailable" {
		t.Fatal("reader mutated checked snapshot")
	}
	_, legacy, ok := c.LegacyNotificationUpgrade()
	if !ok || legacy.Command != "upgrade-lark" {
		t.Fatal(legacy, ok)
	}
	empty, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if empty.ProfileAuthorization("lark") != nil || empty.SelectionProvider(platforms.SelectionInput{}) != "" || len(empty.DeploymentCapabilities("linux")) != 0 {
		t.Fatal("unselected native metadata leaked")
	}
	if c.SelectionProvider(platforms.SelectionInput{}) != "lark" {
		t.Fatal("lost original implicit selection")
	}
}

// A second repository family must be admitted by identity, while incompatible
// legacy/coupled owners and mismatched paths still fail at static composition.
func TestNotificationWorkspaceSourceLookup(t *testing.T) {
	first := scionplatform.Definition()
	second := repositoryplatform.Definition("controlled-repo", repositoryCatalogNative{Endpoint: accountplatform.Endpoint{Provider: "controlled-repo"}})
	catalog, err := platforms.NewCatalog(func() platforms.Definition { return first }, func() platforms.Definition { return second })
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.NotificationWorkspaceSources()) != 2 {
		t.Fatal("second contribution excluded")
	}
	for _, id := range []notification.SourceID{{Provider: "scion", Channel: "workitems"}, {Provider: "controlled-repo", Channel: "updates"}} {
		app, ok := catalog.NotificationWorkspace(id)
		if !ok || app.Directory != id.Provider+"-workspace-intents" {
			t.Fatal(app, ok)
		}
		got, ok := catalog.NotificationWorkspaceSource(id.Provider)
		if !ok || got != id {
			t.Fatal(got, ok)
		}
		app.Directory = "changed"
		again, _ := catalog.NotificationWorkspace(id)
		if again.Directory == app.Directory {
			t.Fatal("mutable lookup leaked")
		}
	}
	for _, id := range []notification.SourceID{{Provider: "missing", Channel: "workitems"}, {Provider: "scion", Channel: "updates"}, {Provider: "controlled-repo", Channel: "workitems"}} {
		if _, ok := catalog.NotificationWorkspace(id); ok {
			t.Fatal("unselected identity borrowed implementation", id)
		}
	}
	if second.Sources[0].Application.LegacyMember != nil || second.NotificationGroup != nil {
		t.Fatal("second family inherited historical protocol")
	}
	for _, change := range []func(*platforms.Definition){
		func(d *platforms.Definition) {
			d.Sources[0].Application.Settings.Repository.Workspace.Directory = "scion-workspace-intents"
		},
		func(d *platforms.Definition) {
			d.Sources[0].Application.Settings.Repository.Workspace.RetryPath = "/v1/platform/scion/workspace/retry"
		},
		func(d *platforms.Definition) { d.Sources[0].Application.Settings.Repository.Workspace.Observe = nil },
		func(d *platforms.Definition) { d.Workspace = nil },
		func(d *platforms.Definition) { d.Selection.ValidDraft = nil },
	} {
		candidate := repositoryplatform.Definition("controlled-repo", repositoryCatalogNative{Endpoint: accountplatform.Endpoint{Provider: "controlled-repo"}})
		change(&candidate)
		if _, err := platforms.NewCatalog(func() platforms.Definition { return first }, func() platforms.Definition { return candidate }); err == nil {
			t.Fatal("invalid second contribution accepted")
		}
	}
	// Query namespaces remain shared across otherwise distinct providers.
	for _, field := range []string{"route", "command"} {
		firstQuery := gitlabplatform.Definition()
		queryCatalog, err := platforms.NewCatalog(func() platforms.Definition { return firstQuery })
		if err != nil {
			t.Fatal(err)
		}
		candidate := repositoryplatform.Definition("controlled-repo", repositoryCatalogNative{Endpoint: accountplatform.Endpoint{Provider: "controlled-repo"}})
		q := queryCatalog.AccountQueries("gitlab")
		candidate.Queries = q
		for i := range q.Routes {
			if q.Routes[i].Audience == platforms.QueryHuman {
				q.Routes[i].Path = "/v1/platform/controlled-repo/" + q.Routes[i].OperationID
			}
		}
		if field == "command" {
			q.Operations[0].OperationID = "other-projects"
			q.Routes = []platforms.QueryRoute{{Method: "POST", Path: "/v1/platforms/other-projects", OperationID: "other-projects", Audience: platforms.QueryMember}}
			q.Commands[0].Path = "/v1/platforms/other-projects"
			q.Commands[0].OperationID = "other-projects"
		}
		if _, err := platforms.NewCatalog(func() platforms.Definition { return firstQuery }, func() platforms.Definition { return candidate }); err == nil {
			t.Fatal("duplicate query namespace accepted", field)
		}
	}

}

type repositoryCatalogNative struct{ accountplatform.Endpoint }

func (repositoryCatalogNative) Repository(context.Context, platform.AccountIdentity, string) (string, error) {
	panic("static composition performed native I/O")
}
