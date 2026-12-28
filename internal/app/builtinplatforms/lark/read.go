package lark

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	larktypes "github.com/go-aie/teamx/internal/platform/lark/types"
)

type TargetPage = platformtools.TargetPage

// ReadTarget owns the provider request and cursor protocol. The Room owner loads
// the immutable target and rechecks its admitted account before returning data.
func ReadTarget(ctx context.Context, q platform.ReadTargetRequest, access platform.AccessContext, reader lark.MessageReader) (TargetPage, error) {
	page, err := lark.ReadTarget(ctx, q, access, reader)
	if err != nil {
		return TargetPage{}, err
	}
	result := TargetPage{Status: page.Status, ReasonCode: page.ReasonCode, Contents: page.Contents, Complete: page.Complete}
	if page.Next != nil {
		b, _ := json.Marshal(page.Next)
		result.Next = base64.RawURLEncoding.EncodeToString(b)
	}
	return result, nil
}

func (r *ConnectionRuntime) Reads() platformtools.Reads {
	return platformtools.Reads{Diagnostic: readDiagnostic, Messages: r.readMessages,
		Invalidate: func(err error) string {
			code := lark.ErrorCode(err)
			switch code {
			case "identity_mismatch", "credential_unavailable", "credential_rejected", "permission_denied", "cli_version_mismatch":
				return code
			}
			return ""
		},
		Target: func(ctx context.Context, p platform.CLIProfile, q platform.ReadTargetRequest, a platform.AccessContext) (json.RawMessage, error) {
			client, err := r.clients.New(p)
			if err != nil {
				return nil, err
			}
			page, err := ReadTarget(ctx, q, a, client)
			if err != nil {
				return nil, err
			}
			return json.Marshal(page)
		},
		Document: func(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, url string) (json.RawMessage, error) {
			client, err := r.clients.New(p)
			if err != nil {
				return nil, err
			}
			result, err := client.FetchDocument(ctx, a, url)
			if err != nil {
				return nil, err
			}
			return json.Marshal(result)
		},
	}
}

func (r *ConnectionRuntime) readMessages(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, q platformtools.MessageReadRequest) (json.RawMessage, error) {
	if !q.Valid() {
		return nil, &lark.Error{Code: "invalid_request"}
	}
	var messages lark.MessagesRequest
	var group memberQuery
	// Only the server sets the binding revision for managed member calls.
	member := q.Access.ToolBindingRevision != 0
	if member {
		if !q.Access.Valid() || q.Access.Account != a || q.Messages == nil || !platforms.DecodeSelectionValue(*q.Messages, &group) || !group.valid() {
			return nil, &lark.Error{Code: "invalid_request"}
		}
	} else if q.Messages != nil {
		if !platforms.DecodeSelectionValue(*q.Messages, &messages) || !messages.Valid() {
			return nil, &lark.Error{Code: "invalid_request"}
		}
	} else if !larktypes.NativeID(q.MessageID, "om_") {
		return nil, &lark.Error{Code: "invalid_request"}
	}
	if !lark.ValidAccount(a, p) {
		return nil, platform.ErrCredential
	}
	client, err := r.clients.New(p)
	if err != nil {
		return nil, err
	}
	if member {
		return r.groupMessages(ctx, client, q.Access, group)
	}
	var result any
	if q.Messages != nil {
		result, err = client.Messages(ctx, a, messages)
	} else {
		result, err = client.Message(ctx, a, q.MessageID)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func readDiagnostic(err error) error {
	var document *lark.DocumentError
	if errors.As(err, &document) {
		status := http.StatusBadGateway
		if document.Code == "unsupported_document_url" {
			status = http.StatusBadRequest
		} else if document.NextAction == "configure_application" || document.NextAction == "authorize_user" || document.NextAction == "check_document_access" {
			status = http.StatusForbidden
		}
		body, _ := json.Marshal(document)
		return &platformtools.ReadError{Status: status, Body: body, Cause: err}
	}
	var remote *lark.Error
	if errors.As(err, &remote) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		code := lark.ErrorCode(err)
		if code == "invalid_request" {
			return &platformtools.Diagnostic{Message: "invalid request", Cause: err}
		}
		status := http.StatusBadGateway
		if code == "timeout" {
			status = http.StatusGatewayTimeout
		}
		if code == "cancelled" {
			status = http.StatusRequestTimeout
		}
		body, _ := json.Marshal(struct {
			Code string `json:"code"`
		}{code})
		return &platformtools.ReadError{Status: status, Body: body, Cause: err}
	}
	return err
}
