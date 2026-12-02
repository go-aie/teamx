package room

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-aie/teamx/internal/app/platformtools"
	lark "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/registry"
)

type larkTargetRequest = platformtools.ReadRequest
type larkTargetPage = platformtools.TargetPage

// Bounded reads use explicit per-Membership binding and settled call lifetimes.
type larkReadRequest struct {
	ServiceInfo
	Tool      string                `json:"tool,omitempty"`
	Caller    Caller                `json:"caller"`
	Messages  *lark.MessagesRequest `json:"messages,omitempty"`
	MessageID string                `json:"message_id,omitempty"`
	Target    *larkTargetRequest    `json:"target,omitempty"`
}

func (m *roomManager) checkLarkReadLocked(ctx context.Context, req toolsRequest, expected registry.Account) error {
	return m.checkToolReadLocked(ctx, req, expected, "lark", "lark")
}
func (m *roomManager) readLark(ctx context.Context, r larkReadRequest) (json.RawMessage, error) {
	if r.Tool != "" {
		var err error
		ctx, err = m.withToolEntry(ctx, toolsRequest{ServiceInfo: r.ServiceInfo, Caller: r.Caller, Tool: r.Tool})
		if err != nil {
			return nil, err
		}
	}
	if r.Target == nil && r.Tool == "" {
		return nil, invalidField("tool", "use an exact entry from teamx tools list")
	}
	if r.Target != nil {
		entry := r.Tool
		if entry == "" {
			entry = "lark"
		}
		return m.readSavedToolTarget(ctx, toolsRequest{ServiceInfo: r.ServiceInfo, Caller: r.Caller, Tool: entry}, *r.Target)
	}
	req := toolsRequest{ServiceInfo: r.ServiceInfo, Caller: r.Caller, Tool: "lark"}
	m.mu.Lock()
	a, call, callCtx, err := m.preparePlatformCallLocked(ctx, req, false)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	defer m.finishPlatformCall(call)
	reader := m.connectionProviders["lark"].Runtime.Reads.Messages
	if reader == nil || a.account.CLIProfile == nil {
		return nil, ErrConflict
	}
	query := platformtools.MessageReadRequest{MessageID: r.MessageID}
	if r.Messages != nil {
		value, err := json.Marshal(r.Messages)
		if err != nil {
			return nil, ErrRequest
		}
		raw := json.RawMessage(value)
		query.Messages = &raw
	}
	if !query.Valid() {
		return nil, ErrRequest
	}
	result, err := reader(callCtx, *a.account.CLIProfile, a.account.Identity, query)
	m.mu.Lock()
	defer m.mu.Unlock()
	if checkErr := m.checkLarkReadLocked(callCtx, req, a.account); checkErr != nil {
		return nil, checkErr
	}
	if err != nil {
		if saveErr := m.recordLarkReadFailureLocked(a.account, err); saveErr != nil {
			return nil, saveErr
		}
		return nil, err
	}
	return result, nil
}

func (m *roomManager) recordLarkReadFailureLocked(account registry.Account, err error) error {
	return m.recordToolReadFailureLocked(account, err)
}
func (m *roomManager) serveLarkRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req larkReadRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.Caller.Kind != "agent" || (r.URL.Path == "/v1/platform/lark/target" && (req.Target == nil || req.Messages != nil || req.MessageID != "")) || (r.URL.Path != "/v1/platform/lark/target" && req.Target != nil) || (r.URL.Path == "/v1/platform/lark/messages" && (req.Messages == nil || req.MessageID != "")) || (r.URL.Path == "/v1/platform/lark/message" && (req.Messages != nil || req.MessageID == "")) {
		writeAPIError(w, ErrRequest)
		return
	}
	result, err := m.readLark(r.Context(), req)
	if err != nil {
		m.writeToolReadError(w, err, "lark")
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}
