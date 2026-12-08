package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/platform/account"
)

const labelsHelp = `Usage: teamx platforms gmail-labels --platform-id ID --platform-version V [--query NAME]
List the exact verified Gmail account's labels (id, name, type), independently of notification and mail-tool switches.
Query is a local, case-insensitive display-name substring search, not Gmail mail search. No pagination.
Use Settings > current member > Gmail > 邮件筛选 for searchable include/exclude choices, clear and refresh. Conversation choices use platforms skill --topic selection and the gmail_notification_labels card; verify the linked member receipt before claiming settings saved.
Labels are discovery only: this command does not change notification filters, Gmail labels or mailbox rules.
Errors do not mean an empty directory. IDs are opaque; names do not verify identity or label existence on save.
Flags:
`

func labelQueries() *platforms.AccountQueries {
	return &platforms.AccountQueries{
		Operations: []platforms.AccountQuery{{HumanReadDiagnostics: true, OperationID: "gmail-labels", Timeout: 30 * time.Second, Decode: decodeLabelsQuery, MemberQuery: labelsQuery, MemberResult: labelsMemberResult, Bind: func(platforms.ConnectionRuntime) platforms.AccountQueryFunc { return queryLabels }}},
		Routes: []platforms.QueryRoute{
			{Method: "POST", Path: "/v1/platform/gmail/gmail-labels", OperationID: "gmail-labels", Audience: platforms.QueryHuman},
			{Method: "POST", Path: "/v1/platforms/member/gmail-labels", OperationID: "gmail-labels", Audience: platforms.QueryMember},
		},
		Commands: []platforms.QueryCommand{{Name: "gmail-labels", Path: "/v1/platforms/member/gmail-labels", OperationID: "gmail-labels", Help: labelsHelp, Configure: configureLabels}},
	}
}

func publicLabelQueries() *account.AccountQueries {
	q := labelQueries()
	op := q.Operations[0]
	return &account.AccountQueries{Operations: []account.AccountQuery{{HumanReadDiagnostics: op.HumanReadDiagnostics, OperationID: op.OperationID, Timeout: op.Timeout, Decode: op.Decode, MemberQuery: op.MemberQuery, MemberResult: op.MemberResult, Bind: func() account.QueryFunc { return queryLabels }}}, Routes: q.Routes, Commands: q.Commands}
}

func labelsQuery(query, token string) (platforms.AccountQueryInput, error) {
	if !native.ValidLabelQuery(query) || token != "" {
		return platforms.AccountQueryInput{}, registry.ErrRequest
	}
	return platforms.AccountQueryInput{Query: query}, nil
}

func decodeLabelsQuery(raw json.RawMessage) (platforms.AccountQueryRequest, error) {
	var in struct {
		platforms.QueryIdentity
		PlatformID      string              `json:"platform_id"`
		PlatformVersion uint64              `json:"platform_version"`
		Target          notification.Target `json:"target,omitempty"`
		Query           string              `json:"query,omitempty"`
		PageToken       string              `json:"page_token,omitempty"`
	}
	var req platforms.AccountQueryRequest
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") || !platforms.DecodeSelectionValue(raw, &in) {
		return req, registry.ErrRequest
	}
	q, err := labelsQuery(in.Query, in.PageToken)
	if err != nil {
		return req, err
	}
	return platforms.AccountQueryRequest{QueryIdentity: in.QueryIdentity, PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion, Target: in.Target, Query: q}, nil
}

type labelsPage struct {
	PlatformID      string                   `json:"platform_id"`
	PlatformVersion uint64                   `json:"platform_version"`
	Account         platform.AccountIdentity `json:"account"`
	Labels          []native.Label           `json:"labels"`
	Complete        bool                     `json:"complete"`
}

func queryLabels(ctx context.Context, a platforms.SelectionAccess, q platforms.AccountQueryInput) (platforms.AccountQueryResult, error) {
	if _, err := labelsQuery(q.Query, q.PageToken); err != nil || a.Read == nil {
		return platforms.AccountQueryResult{}, registry.ErrRequest
	}
	r, err := a.Read(ctx, "labels", url.Values{"fields": {native.LabelFields}}, nil, native.MaxResponseBytes)
	if err != nil {
		return platforms.AccountQueryResult{}, labelsDiagnostic(err)
	}
	labels, err := native.DecodeLabels(r.Data)
	if err != nil {
		return platforms.AccountQueryResult{}, labelsDiagnostic(err)
	}
	matched := make([]native.Label, 0, len(labels))
	for _, label := range labels {
		if strings.Contains(strings.ToLower(label.Name), strings.ToLower(q.Query)) {
			matched = append(matched, label)
		}
	}
	page := labelsPage{a.Account.PlatformID, a.Account.PlatformVersion, a.Account.Identity, matched, true}
	b, err := json.Marshal(page)
	if err != nil || len(b) > native.MaxResponseBytes {
		return platforms.AccountQueryResult{}, labelsDiagnostic(&native.Error{Code: "too_large"})
	}
	return platforms.AccountQueryResult{Candidates: page}, nil
}

func labelsMemberResult(_ registry.Account, r platforms.AccountQueryResult) any { return r.Candidates }

func labelsDiagnostic(err error) error {
	var remote *native.Error
	if !errors.As(err, &remote) && !errors.Is(err, platform.ErrCredential) {
		return err
	}
	status := http.StatusBadGateway
	code := native.Diagnostic(err)
	if errors.Is(err, platform.ErrCredential) {
		code = "reauthorization_required"
	}
	switch code {
	case "reauthorization_required":
		status = http.StatusUnauthorized
	case "permission_denied", "scope_required", "admin_policy":
		status = http.StatusForbidden
	case "rate_limited", "quota_exceeded":
		status = http.StatusTooManyRequests
	}
	hint := native.RecoveryHint(err)
	switch code {
	case "too_large":
		hint = "The label directory exceeds the bounded limits; no complete list was returned. Name search cannot reduce the remote directory."
	case "invalid_response":
		hint = "Gmail returned an invalid label directory. Retry later; no complete list was returned and no settings were changed."
	case "reauthorization_required":
		hint = "Restore this exact Gmail connection's original authorization card in Settings; do not switch accounts automatically."
	}
	body, _ := json.Marshal(struct {
		Code string `json:"code"`
		Hint string `json:"hint"`
	}{code, hint})
	return &platformtools.ReadError{Status: status, Body: body, Cause: err}
}

func labelAccountHTTP(ctx context.Context, origin string, c platform.AccessCredential, t http.RoundTripper, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
	if origin != native.Origin || path != "labels" || len(q) != 1 || len(q["fields"]) != 1 || q.Get("fields") != native.LabelFields || len(h) != 0 || limit != native.MaxResponseBytes {
		return platforms.SelectionHTTPResponse{}, registry.ErrRequest
	}
	b, err := native.ReadLabels(ctx, t, c)
	if err != nil {
		return platforms.SelectionHTTPResponse{}, err
	}
	return platforms.SelectionHTTPResponse{Data: b, Status: http.StatusOK, Bytes: int64(len(b))}, nil
}

func configureLabels(f *flag.FlagSet) func(platforms.QueryIdentity) any {
	var in struct {
		platforms.QueryIdentity
		Input struct {
			PlatformID      string `json:"platform_id"`
			PlatformVersion uint64 `json:"platform_version"`
		} `json:"input"`
		Query string `json:"query,omitempty"`
	}
	f.StringVar(&in.Input.PlatformID, "platform-id", "", "exact verified connection ID")
	f.Uint64Var(&in.Input.PlatformVersion, "platform-version", 0, "observed connection version")
	f.StringVar(&in.Query, "query", "", "local label display-name search")
	return func(id platforms.QueryIdentity) any { in.QueryIdentity = id; return in }
}
