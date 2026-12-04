package platforms

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Directory is the existing conversation/personnel metadata lookup family.
// Verification is a distinct member operation; ordinary queries never carry
// Selection drafts, submissions or durable state.
type DirectoryQuery struct{ Type, Query, PageToken, ObjectID string }
type DirectoryVerification struct {
	Type string
	IDs  []string
}
type DirectoryPage struct {
	Items    []json.RawMessage
	Response json.RawMessage
}
type Directory struct {
	Command          *QueryCommand
	Path             string
	Decode           func(json.RawMessage) (AccountQueryRequest, DirectoryQuery, error)
	Valid            func(DirectoryQuery, bool) bool
	ValidAccount     func(registry.Account) bool
	Bind             func(ConnectionRuntime) DirectoryRuntime
	MemberResult     func(registry.Account, DirectoryPage) any
	ValidateEvidence func(platform.AccountIdentity, []json.RawMessage, DirectoryVerification) bool
}
type DirectoryRuntime struct {
	Query  func(context.Context, registry.Account, DirectoryQuery, bool) (DirectoryPage, error)
	Verify func(context.Context, registry.Account, DirectoryVerification) ([]json.RawMessage, error)
}

func (c *Catalog) Directory(provider string) (*Directory, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.Directory != nil {
				return cloneDirectory(d.Directory), true
			}
		}
	}
	return nil, false
}
func (c *Catalog) DirectoryRoute(path string) (string, *Directory, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Directory != nil && d.Directory.Path == path {
				return d.Type.Provider, cloneDirectory(d.Directory), true
			}
		}
	}
	return "", nil, false
}

func (c *Catalog) DirectoryMemberRoute(path string) (string, *Directory, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if q := d.Directory; q != nil && q.Command != nil && q.Command.Path == path {
				return d.Type.Provider, cloneDirectory(q), true
			}
		}
	}
	return "", nil, false
}

func cloneDirectory(d *Directory) *Directory {
	if d == nil {
		return nil
	}
	v := *d
	if v.Command != nil {
		q := *v.Command
		v.Command = &q
	}
	return &v
}
