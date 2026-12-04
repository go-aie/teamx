package extensions_test

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"testing"
	"time"

	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/platform"
	"github.com/go-aie/teamx/platform/account"
	sample "github.com/go-aie/teamx/testdata/account-platform"
)

func TestAccountDeclarationSnapshotAndMissingCapabilities(t *testing.T) {
	d := sample.Declaration("second-author", sample.Endpoint{Provider: "second-author"})
	selected, err := extension.Compose(extension.Extension{Name: d.Provider, Accounts: []account.Declaration{d}})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := extensions.Catalog(selected)
	if err != nil {
		t.Fatal(err)
	}
	d.Connection.Bind = func() account.Runtime { panic("caller mutation reached admitted runtime") }
	d.References.Bind = func(account.ReferenceHost) (platform.ReferenceCapabilities, error) {
		panic("caller mutation reached reference runtime")
	}
	connection := catalog.Definitions()[0].Connection
	ok := connection != nil
	if !ok {
		t.Fatal("missing connection")
	}
	// Composition freezes callback selection; registration never calls native I/O.
	runtime := connection.Bind()
	got := runtime.VerifyIdentity(context.Background(), structEnvironment(), "https://accounts.invalid", sample.Profile("second-author", "alice"))
	if got.Status != "valid" {
		t.Fatal(got)
	}
	refs, ok := catalog.ReferenceApplication("second-author")
	if !ok {
		t.Fatal("missing references")
	}
	session, err := refs.Bind(referenceHost())
	if err != nil || session.CommitCheck == nil || session.Close == nil {
		t.Fatal("host settlement lost", err)
	}
	empty, err := extension.Compose()
	if err != nil {
		t.Fatal(err)
	}
	none, _ := extensions.Catalog(empty)
	if len(none.Definitions()) != 0 {
		t.Fatal("unselected account advertised")
	}
	// Duplicate provider declarations remain in the original single namespace.
	if _, err := extension.Compose(sample.Extension(), sample.Extension()); err == nil {
		t.Fatal("duplicate author accepted")
	}
}

func structEnvironment() platforms.ConnectionEnvironment { return platforms.ConnectionEnvironment{} }
func referenceHost() platforms.ReferenceHost {
	return platforms.ReferenceHost{Context: context.Background(), Check: func(context.Context) error { return nil }, CommitCheck: func(context.Context) error { return nil }, Close: func() {}}
}

func TestAccountActionBridgeRequiresOriginalDispatchGuard(t *testing.T) {
	d := sample.Declaration("second-author", sample.Endpoint{Provider: "second-author"})
	executions := 0
	d.References.Bind = func(account.ReferenceHost) (platform.ReferenceCapabilities, error) {
		return platform.ReferenceCapabilities{Actions: map[platform.Operation]platform.ActionCapability{platform.OperationObjectComment: {Execute: func(context.Context, platform.TargetActionRequest, platform.AccessContext) (platform.TargetActionResult, error) {
			executions++
			return platform.TargetActionResult{Status: "succeeded"}, nil
		}}}}, nil
	}
	selected, err := extension.Compose(extension.Extension{Name: d.Provider, Accounts: []account.Declaration{d}})
	if err != nil {
		t.Fatal(err)
	}
	catalog, _ := extensions.Catalog(selected)
	refs, _ := catalog.ReferenceApplication(d.Provider)
	closed := false
	host := referenceHost()
	host.Close = func() { closed = true }
	session, err := refs.Bind(host)
	if err != nil {
		t.Fatal(err)
	}
	execute := session.Capabilities.Actions[platform.OperationObjectComment].Execute
	q := platform.TargetActionRequest{Operation: platform.OperationObjectComment}
	if _, err := execute(context.Background(), q, platform.AccessContext{}); !errors.Is(err, platform.ErrReference) || executions != 0 {
		t.Fatal("missing dispatch guard accepted", executions, err)
	}
	denied := errors.New("changed account at final dispatch")
	ctx := context.WithValue(context.Background(), platformtools.DispatchCheckKey{}, platformtools.DispatchCheck(func(context.Context, platform.TargetActionRequest, string) error { return denied }))
	if _, err := execute(ctx, q, platform.AccessContext{}); !errors.Is(err, denied) || executions != 0 {
		t.Fatal("final account rejection bypassed", executions, err)
	}
	ctx = context.WithValue(context.Background(), platformtools.DispatchCheckKey{}, platformtools.DispatchCheck(func(context.Context, platform.TargetActionRequest, string) error { return nil }))
	if _, err := execute(ctx, q, platform.AccessContext{}); err != nil || executions != 1 {
		t.Fatal("admitted native action failed", executions, err)
	}
	session.Close()
	if !closed {
		t.Fatal("owner close lost")
	}
}

func TestPublicAccountQueriesUseTheSingleCatalog(t *testing.T) {
	d := sample.Declaration("query-author", sample.Endpoint{Provider: "query-author"})
	binds := 0
	d.Queries = &account.AccountQueries{
		Operations: []account.AccountQuery{{OperationID: "items", Timeout: time.Second,
			Decode: func(json.RawMessage) (account.AccountQueryRequest, error) { return account.AccountQueryRequest{}, nil },
			MemberQuery: func(query, token string) (account.Query, error) {
				return account.Query{Query: query, PageToken: token}, nil
			},
			MemberResult: func(_ account.Account, result account.QueryResult) any { return result.Candidates },
			Bind: func() account.QueryFunc {
				binds++
				return func(context.Context, account.QueryAccess, account.Query) (account.QueryResult, error) {
					return account.QueryResult{Candidates: "controlled-result"}, nil
				}
			},
		}},
		Routes: []account.QueryRoute{{Method: "POST", Path: "/v1/platforms/items", OperationID: "items", Audience: account.QueryMember}},
		Commands: []account.QueryCommand{{Name: "items", Path: "/v1/platforms/items", OperationID: "items", Help: "items help", Configure: func(*flag.FlagSet) func(account.QueryIdentity) any {
			return func(id account.QueryIdentity) any { return id }
		}}},
	}
	selected, err := extension.Compose(extension.Extension{Name: d.Provider, Accounts: []account.Declaration{d}})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := extensions.Catalog(selected)
	if err != nil {
		t.Fatal(err)
	}
	if binds != 0 {
		t.Fatal("static public composition acquired query runtime")
	}
	d.Queries.Operations[0].Bind = nil
	d.Queries.Routes[0].Path = "/v1/settings"
	d.Queries.Commands[0].Configure = nil
	provider, route, ok := catalog.QueryRoute("/v1/platforms/items")
	if !ok || provider != "query-author" || route.Audience != platforms.QueryMember {
		t.Fatal("public route missing or mutable")
	}
	op, ok := catalog.QueryOperation(provider, route.OperationID)
	if !ok {
		t.Fatal("public operation missing")
	}
	run := op.Bind(platforms.ConnectionRuntime{})
	result, err := run(t.Context(), platforms.SelectionAccess{}, platforms.AccountQueryInput{})
	if err != nil || result.Candidates != "controlled-result" || binds != 1 {
		t.Fatal(result, err, binds)
	}
	if cmd, ok := catalog.QueryCommand("items"); !ok || cmd.Configure == nil {
		t.Fatal("public CLI missing or mutable")
	}
}
