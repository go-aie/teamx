package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"io"
	"net/http"
)

func (m *roomManager) readPlatformTool(ctx context.Context, provider string, r platforms.ToolReadRequest) (json.RawMessage, error) {
	if r.Tool != "" {
		var err error
		ctx, err = m.withToolEntry(ctx, toolsRequest{ServiceInfo: r.ServiceInfo, Caller: r.Caller, Tool: r.Tool})
		if err != nil {
			return nil, err
		}
		if entry, ok := ctx.Value(toolEntryContextKey{}).(toolEntryContext); !ok || entry.provider != provider {
			return nil, ErrIdentity
		}
	}
	if r.Target == nil && r.Tool == "" {
		return nil, invalidField("tool", "use an exact entry from teamx tools list")
	}
	if r.Target != nil {
		entry := r.Tool
		if entry == "" {
			entry = provider
		}
		return m.readSavedToolTarget(ctx, toolsRequest{ServiceInfo: r.ServiceInfo, Caller: r.Caller, Tool: entry}, *r.Target)
	}
	query := r.Messages
	entry := r.Tool
	return m.readToolMessages(ctx, toolsRequest{ServiceInfo: r.ServiceInfo, Caller: r.Caller, Tool: entry}, query)
}

func (m *roomManager) servePlatformToolRead(w http.ResponseWriter, r *http.Request, provider string, route platforms.ToolReadRoute, app *platforms.ToolReads) {
	if r.Method != route.Method {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if err != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	req, err := app.Decode(route.Path, raw)
	if err != nil {
		writeAPIError(w, managedPlatformError(err))
		return
	}
	result, err := m.readPlatformTool(r.Context(), provider, req)
	if err != nil {
		m.writeToolReadError(w, err, provider)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}
