package platforms

import (
	"encoding/json"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"slices"
)

// ToolReads contributes fixed legacy tool read routes. Native adapters only
// decode the query; the host retains exact-entry/member admission and Calls.
type ToolReads struct {
	Routes []ToolReadRoute
	Decode func(path string, raw json.RawMessage) (ToolReadRequest, error)
}
type ToolReadRoute struct{ Method, Path string }
type ToolReadRequest struct {
	QueryIdentity
	Tool     string
	Target   *platformtools.ReadRequest
	Messages platformtools.MessageReadRequest
}

func cloneToolReads(v *ToolReads) *ToolReads {
	if v == nil {
		return nil
	}
	out := *v
	out.Routes = slices.Clone(v.Routes)
	return &out
}
func validateToolReads(d Definition, paths map[string]bool) error {
	if d.ToolReads == nil {
		return nil
	}
	if d.Tool == nil || d.Connection == nil || d.ToolReads.Decode == nil || len(d.ToolReads.Routes) == 0 {
		return fmt.Errorf("incomplete tool read routes")
	}
	for _, r := range d.ToolReads.Routes {
		allowed := false
		for _, operation := range []string{"target", "messages", "message"} {
			if r.Path == "/v1/platform/"+d.Type.Provider+"/"+operation {
				allowed = true
			}
		}
		if r.Method != "POST" || !allowed || paths[r.Path] {
			return fmt.Errorf("invalid or duplicate tool read route: %s", r.Path)
		}
		paths[r.Path] = true
	}
	return nil
}
func (c *Catalog) ToolReadRoute(path string) (string, ToolReadRoute, *ToolReads, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.ToolReads != nil {
				for _, r := range d.ToolReads.Routes {
					if r.Path == path {
						return d.Type.Provider, r, cloneToolReads(d.ToolReads), true
					}
				}
			}
		}
	}
	return "", ToolReadRoute{}, nil, false
}
