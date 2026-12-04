package platforms_test

import (
	"testing"

	gitlab "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestAccountQueriesStaticValidationAndSnapshot(t *testing.T) {
	d := gitlab.Definition()
	bound := 0
	bind := d.Queries.Operations[0].Bind
	d.Queries.Operations[0].Bind = func(r platforms.ConnectionRuntime) platforms.AccountQueryFunc { bound++; return bind(r) }
	c, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	if bound != 0 {
		t.Fatal("composition bound runtime")
	}
	d.Queries.Routes[0].Path = "/v1/settings"
	q := c.AccountQueries("gitlab")
	q.Routes[0].Path = "/v1/settings"
	q.Operations[0].Decode = nil
	q.Commands[0].Configure = nil
	definitions := c.Definitions()
	definitions[0].Queries.Routes = nil
	if provider, _, ok := c.QueryRoute("/v1/platform/gitlab/projects"); !ok || provider != "gitlab" {
		t.Fatal("mutable routes")
	}
	if op, ok := c.QueryOperation("gitlab", "projects"); !ok || op.Decode == nil {
		t.Fatal("mutable operation")
	}
	if cmd, ok := c.QueryCommand("projects"); !ok || cmd.Configure == nil {
		t.Fatal("mutable CLI")
	}
	empty, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := empty.QueryRoute("/v1/platform/gitlab/projects"); ok {
		t.Fatal("empty route")
	}
	if _, ok := empty.QueryCommand("projects"); ok {
		t.Fatal("empty CLI")
	}
	for name, mutate := range map[string]func(*platforms.AccountQueries){
		"duplicate path":               func(q *platforms.AccountQueries) { q.Routes = append(q.Routes, q.Routes[0]) },
		"duplicate operation":          func(q *platforms.AccountQueries) { q.Operations = append(q.Operations, q.Operations[0]) },
		"undeclared operation":         func(q *platforms.AccountQueries) { q.Routes[0].OperationID = "missing" },
		"reserved core path":           func(q *platforms.AccountQueries) { q.Routes[0].Path = "/v1/settings" },
		"callback":                     func(q *platforms.AccountQueries) { q.Routes[0].Audience = "callback" },
		"write":                        func(q *platforms.AccountQueries) { q.Routes[0].Method = "DELETE" },
		"missing bind":                 func(q *platforms.AccountQueries) { q.Operations[0].Bind = nil },
		"duplicate command":            func(q *platforms.AccountQueries) { q.Commands = append(q.Commands, q.Commands[0]) },
		"undeclared command operation": func(q *platforms.AccountQueries) { q.Commands[0].OperationID = "missing" },
		"human command":                func(q *platforms.AccountQueries) { q.Commands[0].Path = q.Routes[0].Path },
	} {
		t.Run(name, func(t *testing.T) {
			d := gitlab.Definition()
			mutate(d.Queries)
			if _, err := platforms.NewCatalog(func() platforms.Definition { return d }); err == nil {
				t.Fatal("invalid query accepted")
			}
		})
	}
	// Two selected providers cannot claim the same member route/command.
	other := gitlab.Definition()
	other.Type.Provider = "other"
	other.Type.ToolType = ""
	other.Type.NotificationChannels = nil
	other.Tool = nil
	other.Sources = nil
	other.Notifications = platforms.Definition{}.Notifications
	other.Guidance = nil
	other.References = nil
	other.ReferenceApplication = nil
	other.OAuthApplications = nil
	other.Queries.Routes = other.Queries.Routes[1:]
	if _, err := platforms.NewCatalog(gitlab.Definition, func() platforms.Definition { return other }); err == nil {
		t.Fatal("cross-provider route conflict accepted")
	}
}
