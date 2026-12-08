package platforms

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// QueryIdentity carries the original wire identity, never an authorization grant.
type QueryIdentity struct {
	identity.ServiceInfo
	Caller identity.Caller `json:"caller"`
}
type AccountQueryRequest struct {
	QueryIdentity
	PlatformID      string
	PlatformVersion uint64
	Target          notification.Target
	Query           AccountQueryInput
}

// AccountQueryInput is an ordinary metadata lookup. Selection drafts and exact
// object verification remain with their owning selection/member operations.
type AccountQueryInput struct {
	Query, PageToken string
}
type AccountQueryResult struct {
	Candidates any
}
type AccountQueryFunc func(context.Context, SelectionAccess, AccountQueryInput) (AccountQueryResult, error)

// BindAccountQuery adapts only the listing part of the existing native query.
// It shares admitted access and algorithms without exposing Selection state.
func BindAccountQuery(runtime ConnectionRuntime) AccountQueryFunc {
	run := BindSelectionQuery(runtime)
	if run == nil {
		return nil
	}
	return func(ctx context.Context, access SelectionAccess, q AccountQueryInput) (AccountQueryResult, error) {
		result, err := run(ctx, access, SelectionQuery{Query: q.Query, PageToken: q.PageToken})
		return AccountQueryResult{Candidates: result.Candidates}, err
	}
}

type QueryAudience string

const (
	QueryHuman  QueryAudience = "human"
	QueryMember QueryAudience = "member"
)

// QueryRoute is an exact read-only entry. Audience selects a fixed host gate.
type QueryRoute struct {
	Method, Path, OperationID string
	Audience                  QueryAudience
}

// QueryCommand only builds a request to its declared member route. The host
// obtains the current bound identity after parsing; it owns HTTP and output.
type QueryCommand struct {
	Name, Path, OperationID, Help string
	Configure                     func(*flag.FlagSet) func(QueryIdentity) any
}

// AccountQuery declares an ordinary account lookup using admitted access.
// It creates no Selection or durable state.
type AccountQuery struct {
	// HumanReadDiagnostics opts a new human route into the same bounded native
	// read errors as its member route. Existing human wire contracts stay intact.
	HumanReadDiagnostics bool
	Target               bool
	OperationID          string
	Timeout              time.Duration
	Decode               func(json.RawMessage) (AccountQueryRequest, error)
	MemberQuery          func(query, token string) (AccountQueryInput, error)
	MemberResult         func(registry.Account, AccountQueryResult) any
	Bind                 func(ConnectionRuntime) AccountQueryFunc
}
type AccountQueries struct {
	Operations []AccountQuery
	Routes     []QueryRoute
	Commands   []QueryCommand
}

func cloneAccountQueries(q *AccountQueries) *AccountQueries {
	if q == nil {
		return nil
	}
	return &AccountQueries{Operations: slices.Clone(q.Operations), Routes: slices.Clone(q.Routes), Commands: slices.Clone(q.Commands)}
}
func (c *Catalog) AccountQueries(provider string) *AccountQueries {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider {
				return cloneAccountQueries(d.Queries)
			}
		}
	}
	return nil
}
func (c *Catalog) QueryRoute(path string) (string, QueryRoute, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Queries != nil {
				for _, r := range d.Queries.Routes {
					if r.Path == path {
						return d.Type.Provider, r, true
					}
				}
			}
		}
	}
	return "", QueryRoute{}, false
}
func (c *Catalog) QueryCommand(name string) (QueryCommand, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Directory != nil && d.Directory.Command != nil && d.Directory.Command.Name == name {
				return *d.Directory.Command, true
			}
			if d.Queries != nil {
				for _, cmd := range d.Queries.Commands {
					if cmd.Name == name {
						return cmd, true
					}
				}
			}
		}
	}
	return QueryCommand{}, false
}
func (c *Catalog) QueryOperation(provider, id string) (AccountQuery, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.Queries != nil {
				for _, op := range d.Queries.Operations {
					if op.OperationID == id {
						return op, true
					}
				}
			}
		}
	}
	return AccountQuery{}, false
}
func (c *Catalog) QueryCommands() []QueryCommand {
	result := []QueryCommand{}
	if c != nil {
		for _, d := range c.definitions {
			if d.Directory != nil && d.Directory.Command != nil {
				result = append(result, *d.Directory.Command)
			}
			if d.Queries != nil {
				result = append(result, d.Queries.Commands...)
			}
		}
	}
	return result
}

// Restrict this first contribution to ordinary metadata paths. Connection,
// deployment control, callbacks and writes have no audience in this contract.
func validateAccountQueries(d Definition, paths, commands map[string]bool) error {
	q := d.Queries
	if q == nil {
		return nil
	}
	if d.Connection == nil || d.Connection.Bind == nil || len(q.Operations) == 0 {
		return fmt.Errorf("incomplete account queries")
	}
	reserved := map[string]bool{"chats": true, "member": true, "selection": true, "selection-interactions": true, "interactions": true, "connect": true, "onboarding": true, "skill": true, "list": true, "save": true, "delete": true, "verify": true, "get": true, "notifications": true, "tool": true, "status": true, "attachments": true, "upgrade": true, "help": true, "auth": true, "callback": true, "applications": true, "setup": true, "messages": true, "message": true, "target": true, "workspace": true}
	ops := map[string]bool{}
	for _, op := range q.Operations {
		if !tool.ValidName(op.OperationID) || reserved[op.OperationID] || ops[op.OperationID] || op.Timeout <= 0 || op.Decode == nil || op.Bind == nil {
			return fmt.Errorf("invalid or duplicate account query")
		}
		ops[op.OperationID] = true
	}
	routes := map[string]QueryRoute{}
	for _, r := range q.Routes {
		if r.Method != http.MethodPost || !ops[r.OperationID] || paths[r.Path] {
			return fmt.Errorf("invalid or duplicate query route: %s", r.Path)
		}
		if r.Audience == QueryMember {
			for _, op := range q.Operations {
				if op.OperationID == r.OperationID && (op.MemberQuery == nil || op.MemberResult == nil) {
					return fmt.Errorf("member query adapter missing")
				}
			}
		}
		valid := r.Audience == QueryHuman && r.Path == "/v1/platform/"+d.Type.Provider+"/"+r.OperationID || r.Audience == QueryMember && (r.Path == "/v1/platforms/"+r.OperationID || r.Path == "/v1/platforms/member/"+r.OperationID)
		if !valid {
			return fmt.Errorf("reserved query route or audience: %s", r.Path)
		}
		paths[r.Path] = true
		routes[r.Path] = r
	}
	for _, cmd := range q.Commands {
		r, ok := routes[cmd.Path]
		if !tool.ValidName(cmd.Name) || reserved[cmd.Name] || commands[cmd.Name] || !ok || r.Audience != QueryMember || r.OperationID != cmd.OperationID || cmd.Configure == nil || cmd.Help == "" {
			return fmt.Errorf("invalid or duplicate query command: %s", cmd.Name)
		}
		commands[cmd.Name] = true
	}
	return nil
}
