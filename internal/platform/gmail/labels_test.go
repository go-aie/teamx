package gmail

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform"
)

func TestLabelsReadUsesOnlyFixedProjection(t *testing.T) {
	_, _, c := readFixture()
	calls := 0
	tr := readTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != Origin+"/gmail/v1/users/me/labels?fields=labels%28id%2Cname%2Ctype%29" || r.Header.Get("Authorization") != "Bearer test-access" || r.Body != nil {
			t.Fatal("unexpected label protocol")
		}
		return response(200, `{"labels":[{"id":"INBOX","name":"INBOX","type":"system"},{"id":"opaque/custom","name":"工作/<script>","type":"user"}]}`), nil
	})
	b, err := ReadLabels(t.Context(), tr, c)
	labels, decode := DecodeLabels(b)
	if err != nil || decode != nil || calls != 1 || len(labels) != 2 || labels[1].Name != "工作/<script>" {
		t.Fatal(err, decode, calls)
	}
	if _, err = ReadLabels(t.Context(), tr, platform.AccessCredential{}); err == nil || calls != 1 {
		t.Fatal("missing credential admitted")
	}
}

func TestLabelsRejectsIncompleteOrInvalidDirectory(t *testing.T) {
	valid := `{"id":"a","name":"工作","type":"user"}`
	for _, raw := range []string{
		`{}`, `null`, `{"labels":null}`, `{"labels":{}}`, `{"labels":[] } {}`,
		`{"labels":[],"nextPageToken":"partial"}`,
		`{"labels":[` + valid + `,` + valid + `]}`,
		`{"labels":[{"id":"a","name":"work"}]}`,
		`{"labels":[{"id":"a","name":"work","type":"other"}]}`,
		`{"labels":[{"id":" a","name":"work","type":"user"}]}`,
		`{"labels":[{"id":"a","name":"bad\u0000name","type":"user"}]}`,
		`{"labels":[{"id":"a","name":"` + string([]byte{0xff}) + `","type":"user"}]}`,
		`{"labels":[{"id":"` + strings.Repeat("x", 257) + `","name":"work","type":"user"}]}`,
		`{"labels":[{"id":"a","name":"` + strings.Repeat("x", 1025) + `","type":"user"}]}`,
	} {
		if got, err := DecodeLabels([]byte(raw)); err == nil || got != nil {
			t.Fatal("invalid directory accepted")
		}
	}
	if labels, err := DecodeLabels([]byte(`{"labels":[]}`)); err != nil || len(labels) != 0 {
		t.Fatal(err)
	}
	labels := make([]Label, MaxLabels)
	for i := range labels {
		labels[i] = Label{fmt.Sprint(i), "label", "user"}
	}
	encode := func(labels []Label) []byte {
		b, _ := json.Marshal(struct {
			Labels []Label `json:"labels"`
		}{labels})
		return b
	}
	if got, err := DecodeLabels(encode(labels)); err != nil || len(got) != MaxLabels {
		t.Fatal(err)
	}
	if _, err := DecodeLabels(encode(append(labels, Label{"extra", "label", "user"}))); Diagnostic(err) != "too_large" {
		t.Fatal(err)
	}
	if _, err := DecodeLabels([]byte(strings.Repeat(" ", MaxResponseBytes+1))); Diagnostic(err) != "too_large" {
		t.Fatal(err)
	}
}

func TestLabelsFailuresNeverBecomeEmptySuccess(t *testing.T) {
	_, _, c := readFixture()
	for _, tc := range []struct {
		status     int
		body, code string
	}{
		{401, `{}`, "reauthorization_required"}, {403, `{}`, "permission_denied"},
		{403, `{"error":{"errors":[{"reason":"insufficientPermissions"}]}}`, "scope_required"},
		{403, `{"error":{"errors":[{"reason":"dailyLimitExceeded"}]}}`, "quota_exceeded"},
		{429, `{}`, "rate_limited"}, {200, `{}`, "invalid_response"},
		{200, `{"labels":[]}` + strings.Repeat(" ", MaxResponseBytes), "too_large"},
	} {
		tr := readTransport(func(*http.Request) (*http.Response, error) {
			r := response(tc.status, tc.body)
			r.Header.Set("Retry-After", "30")
			return r, nil
		})
		b, err := ReadLabels(t.Context(), tr, c)
		if b != nil || Diagnostic(err) != tc.code {
			t.Fatal(tc.status, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ReadLabels(ctx, nil, c); err != context.Canceled {
		t.Fatal(err)
	}
	ctx, cancel = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := ReadLabels(ctx, nil, c); err != context.DeadlineExceeded {
		t.Fatal(err)
	}
}
