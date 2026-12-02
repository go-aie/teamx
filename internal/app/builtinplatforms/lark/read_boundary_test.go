package lark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func TestMessageReadsRejectInvalidNativeRequestsBeforeClientBinding(t *testing.T) {
	raw := func(s string) *json.RawMessage { b := json.RawMessage(s); return &b }
	for _, q := range []platformtools.MessageReadRequest{
		{},
		{MessageID: "om_message", Messages: raw(`{}`)},
		{MessageID: "oc_chat"},
		{Messages: raw(`null`)},
		{Messages: raw(`{"chat_id":"oc_chat","start_time":1,"end_time":2,"page_size":1,"url":"https://example.com"}`)},
		{Messages: raw(`{"chat_id":"oc_chat","start_time":1,"end_time":2,"page_size":1} {}`)},
		{Messages: raw(`{"chat_id":"oc_chat","start_time":2,"end_time":1,"page_size":1}`)},
		{Messages: raw(`{"chat_id":"oc_chat","start_time":1,"end_time":2,"page_size":51}`)},
		{Messages: raw(`{"chat_id":"oc_chat","start_time":1,"end_time":2,"page_size":1,"page_token":"bad\npage"}`)},
	} {
		// No profile or client factory: malformed input must fail before either
		// identity handling or client/program/storage acquisition.
		_, err := (&ConnectionRuntime{}).Reads().Messages(t.Context(), platform.CLIProfile{}, platform.AccountIdentity{}, q)
		if lark.ErrorCode(err) != "invalid_request" {
			t.Fatalf("invalid native request reached client binding: %v", err)
		}
	}
}

func TestReadDiagnosticsPreserveWireBodyStatusAndCause(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{"permission", &lark.Error{Code: "permission_denied"}, 502, `{"code":"permission_denied"}`},
		{"identity", &lark.Error{Code: "identity_mismatch"}, 502, `{"code":"identity_mismatch"}`},
		{"cancel", fmt.Errorf("native: %w", context.Canceled), 408, `{"code":"cancelled"}`},
		{"timeout", fmt.Errorf("native: %w", context.DeadlineExceeded), 504, `{"code":"timeout"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got *platformtools.ReadError
			if !errors.As(readDiagnostic(tc.err), &got) || got.Status != tc.status || string(got.Body) != tc.body || !errors.Is(got, tc.err) {
				t.Fatalf("changed diagnostic: %#v", got)
			}
		})
	}
	for _, tc := range []struct {
		code, next string
		status     int
	}{
		{"unsupported_document_url", "", 400},
		{"missing_scope", "configure_application", 403},
		{"missing_scope", "authorize_user", 403},
		{"document_access_denied", "check_document_access", 403},
		{"invalid_response", "", 502},
	} {
		err := &lark.DocumentError{Code: tc.code, NextAction: tc.next}
		want, _ := json.Marshal(err)
		var got *platformtools.ReadError
		if !errors.As(readDiagnostic(err), &got) || got.Status != tc.status || !reflect.DeepEqual(got.Body, json.RawMessage(want)) || !errors.Is(got, err) {
			t.Fatalf("changed document diagnostic: %#v", got)
		}
	}
}
