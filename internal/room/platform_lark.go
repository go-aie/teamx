package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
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
func (m *roomManager) readLark(ctx context.Context, r larkReadRequest) (any, error) {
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
	reader, ok := m.connectionProviders["lark"].Runtime.Native.(interface {
		ReadMessages(context.Context, platform.CLIProfile, platform.AccountIdentity, *lark.MessagesRequest, string) (any, error)
	})
	if !ok || a.account.CLIProfile == nil {
		return nil, ErrConflict
	}
	result, err := reader.ReadMessages(callCtx, *a.account.CLIProfile, a.account.Identity, r.Messages, r.MessageID)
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

func writeLarkReadError(w http.ResponseWriter, err error) {
	var document *lark.DocumentError
	if errors.As(err, &document) {
		status := http.StatusBadGateway
		if document.Code == "unsupported_document_url" {
			status = http.StatusBadRequest
		} else if document.NextAction == "configure_application" || document.NextAction == "authorize_user" || document.NextAction == "check_document_access" {
			status = http.StatusForbidden
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(document)
		return
	}
	var remote *lark.Error
	if errors.As(err, &remote) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		code := lark.ErrorCode(err)
		if code == "invalid_request" {
			writeAPIError(w, ErrRequest)
			return
		}
		status := http.StatusBadGateway
		if code == "timeout" {
			status = http.StatusGatewayTimeout
		}
		if code == "cancelled" {
			status = http.StatusRequestTimeout
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(struct {
			Code string `json:"code"`
		}{lark.ErrorCode(err)})
		return
	}
	writeAPIError(w, err)
}
