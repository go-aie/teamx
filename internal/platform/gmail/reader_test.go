package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/internal/platform"
)

type readTransport func(*http.Request) (*http.Response, error)

func (f readTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func readFixture() (platform.AccountSnapshot, platform.AccessContext, platform.AccessCredential) {
	a := platform.AccountSnapshot{Identity: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "gmail", Instance: Origin}, ID: platform.ExternalID{Namespace: "google:sub", Value: "opaque"}}, Username: "person@example.com", PlatformID: "platform", Generation: "generation", PlatformVersion: 1, CredentialVersion: 1, Authorization: platform.AuthorizationEvidence{Provider: "gmail", CredentialID: "grant", Generation: 1}}
	access := platform.AccessContext{RoomIdentity: platform.RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "agent", MembershipID: "member", Account: a.Identity, PlatformID: a.PlatformID, Generation: a.Generation, PlatformVersion: 1, CredentialVersion: 1}
	return a, access, platform.AccessCredential{Kind: "oauth", Token: platform.NewSecret("test-access")}
}
func response(status int, b string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(b))}
}
func mailJSON(id, thread, text string) string {
	return fmt.Sprintf(`{"id":%q,"threadId":%q,"historyId":"7","internalDate":"1234","payload":{"mimeType":"text/plain","headers":[{"name":"Subject","value":"test"}],"body":{"data":%q,"size":%d}}}`, id, thread, base64.RawURLEncoding.EncodeToString([]byte(text)), len(text))
}
func testHTTP(t *testing.T, fn func(*http.Request) *http.Response) http.RoundTripper {
	t.Helper()
	return readTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "gmail.googleapis.com" || r.Method != "GET" || !strings.HasPrefix(r.URL.Path, "/gmail/v1/users/me/") || r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("untrusted request")
		}
		if strings.HasSuffix(r.URL.Path, "/profile") {
			return response(200, `{"emailAddress":"person@example.com"}`), nil
		}
		return fn(r), nil
	})
}
func TestSearchEmptyPageContinuationIsOpaqueAndBoundToCurrentAccess(t *testing.T) {
	a, access, c := readFixture()
	r := NewReader()
	calls := 0
	tr := testHTTP(t, func(req *http.Request) *http.Response {
		calls++
		if req.URL.Query().Get("pageToken") == "" {
			return response(200, `{"nextPageToken":"native-secret-page","resultSizeEstimate":2}`)
		}
		if req.URL.Query().Get("pageToken") != "native-secret-page" {
			t.Error("wrong continuation")
		}
		return response(200, `{"messages":[{"id":"ab","threadId":"cd"}]}`)
	})
	q := ReadRequest{Operation: "search", Query: "in:inbox", Limit: 1}
	b, e := r.Read(t.Context(), tr, a, c, access, q)
	if e != nil {
		t.Fatal(e)
	}
	var p SearchPage
	_ = json.Unmarshal(b, &p)
	if p.Complete || p.Count != 0 || p.Next == "" || strings.Contains(string(b), "native-secret-page") {
		t.Fatal(string(b))
	}
	q.Cursor = p.Next
	b, e = r.Read(t.Context(), tr, a, c, access, q)
	if e != nil {
		t.Fatal(e)
	}
	_ = json.Unmarshal(b, &p)
	if !p.Complete || p.Count != 1 {
		t.Fatal(string(b))
	}
	original := q
	cases := []struct {
		name string
		edit func(*platform.AccountSnapshot, *platform.AccessContext, *ReadRequest)
	}{
		{"member", func(_ *platform.AccountSnapshot, a *platform.AccessContext, _ *ReadRequest) {
			a.MembershipID = "replacement"
		}},
		{"room", func(_ *platform.AccountSnapshot, a *platform.AccessContext, _ *ReadRequest) {
			a.RoomInstance = "replacement"
		}},
		{"grant", func(a *platform.AccountSnapshot, _ *platform.AccessContext, _ *ReadRequest) {
			a.Authorization.Generation++
		}},
		{"account", func(a *platform.AccountSnapshot, s *platform.AccessContext, _ *ReadRequest) {
			a.Identity.ID.Value = "other"
			s.Account = a.Identity
		}},
		{"query", func(_ *platform.AccountSnapshot, _ *platform.AccessContext, q *ReadRequest) { q.Query = "other" }},
		{"limit", func(_ *platform.AccountSnapshot, _ *platform.AccessContext, q *ReadRequest) { q.Limit = 2 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			aa, ss, qq := a, access, original
			tc.edit(&aa, &ss, &qq)
			before := calls
			if _, e := r.Read(t.Context(), tr, aa, c, ss, qq); Diagnostic(e) != "cursor_expired_or_mismatch" || calls != before {
				t.Fatal(e, calls)
			}
		})
	}
	if _, e := NewReader().Read(t.Context(), tr, a, c, access, original); Diagnostic(e) != "cursor_expired_or_mismatch" {
		t.Fatal("restart accepted cursor", e)
	}
	scope := binding(a, access, ReadRequest{Operation: "search", Query: "in:inbox", Limit: 1})
	expired := r.cursor(continuation{}, scope)
	decoded, _ := base64.RawURLEncoding.DecodeString(expired)
	decoded[len(decoded)-1] ^= 1
	original.Cursor = base64.RawURLEncoding.EncodeToString(decoded)
	if _, e := r.Read(t.Context(), tr, a, c, access, original); Diagnostic(e) != "cursor_expired_or_mismatch" {
		t.Fatal("tampered cursor", e)
	}
}
func TestThreadPaginationRejectsChangedSnapshotAndOversizedResponse(t *testing.T) {
	a, access, c := readFixture()
	r := NewReader()
	changed := false
	huge := false
	tr := testHTTP(t, func(req *http.Request) *http.Response {
		if huge {
			return response(200, strings.Repeat("x", MaxResponseBytes+1))
		}
		text := "one"
		if changed {
			text = "updated"
		}
		return response(200, `{"id":"cd","historyId":"7","messages":[`+mailJSON("ab", "cd", text)+`,`+mailJSON("ac", "cd", "two")+`]}`)
	})
	q := ReadRequest{Operation: "thread", ID: "cd", Limit: 1}
	b, e := r.Read(t.Context(), tr, a, c, access, q)
	if e != nil {
		t.Fatal(e)
	}
	var p MessagePage
	_ = json.Unmarshal(b, &p)
	if p.Complete || p.Next == "" || p.Count != 1 || p.Messages[0].Body != "one" {
		t.Fatal(string(b))
	}
	q.Cursor = p.Next
	b, e = r.Read(t.Context(), tr, a, c, access, q)
	if e != nil {
		t.Fatal(e)
	}
	var last MessagePage
	_ = json.Unmarshal(b, &last)
	if !last.Complete || last.Count != 1 || last.Messages[0].ID != "ac" {
		t.Fatal(string(b))
	}
	changed = true
	if _, e = r.Read(t.Context(), tr, a, c, access, q); Diagnostic(e) != "snapshot_changed" {
		t.Fatal(e)
	}
	huge = true
	if b, e = r.Read(t.Context(), tr, a, c, access, ReadRequest{Operation: "thread", ID: "cd"}); Diagnostic(e) != "too_large" || len(b) != 0 {
		t.Fatal(e)
	}
}
func TestReadErrorsAreStableAndRetriesAreBounded(t *testing.T) {
	a, access, c := readFixture()
	for _, tc := range []struct {
		status     int
		body, code string
		attempts   int
	}{
		{401, `{}`, "reauthorization_required", 1}, {403, `{"error":{"errors":[{"reason":"insufficientPermissions"}]}}`, "scope_required", 1},
		{403, `{"error":{"errors":[{"reason":"domainPolicy"}]}}`, "admin_policy", 1},
		{403, `{"error":{"errors":[{"reason":"userRateLimitExceeded"}]}}`, "quota_exceeded", 1},
		{403, `{}`, "permission_denied", 1}, {404, `{}`, "message_unavailable", 1}, {429, `{}`, "rate_limited", 3}, {503, `{}`, "temporarily_unavailable", 3},
		{200, `null`, "invalid_response", 1}, {200, `{"messages":[{"id":"bad-id"}]}`, "invalid_response", 1},
	} {
		t.Run(tc.code, func(t *testing.T) {
			calls := 0
			tr := testHTTP(t, func(*http.Request) *http.Response { calls++; return response(tc.status, tc.body) })
			b, e := NewReader().Read(t.Context(), tr, a, c, access, ReadRequest{Operation: "search", Query: "in:inbox"})
			if Diagnostic(e) != tc.code || calls != tc.attempts || len(b) != 0 || RecoveryHint(e) == "" {
				t.Fatal(e, calls)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	var calls atomic.Int32
	tr := testHTTP(t, func(req *http.Request) *http.Response { calls.Add(1); cancel(); return response(429, `{}`) })
	_, e := NewReader().Read(ctx, tr, a, c, access, ReadRequest{Operation: "search", Query: "in:inbox"})
	if Diagnostic(e) != "cancelled" || calls.Load() != 1 {
		t.Fatal(e, calls.Load())
	}
}
func TestReadChecksAccountBeforeMailAndStrictTargets(t *testing.T) {
	a, access, c := readFixture()
	calls := 0
	tr := readTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return response(200, `{"emailAddress":"other@example.com"}`), nil
	})
	if _, e := NewReader().Read(t.Context(), tr, a, c, access, ReadRequest{Operation: "message", ID: "ab"}); Diagnostic(e) != "identity_mismatch" || calls != 1 {
		t.Fatal(e, calls)
	}
	candidate := Target(a.Identity, "message", "ab")
	candidate.Containers[0].ID.Value = "other"
	if _, e := TargetRequest(candidate, a.Identity); Diagnostic(e) != "identity_mismatch" {
		t.Fatal(e)
	}
	for _, q := range []ReadRequest{{Operation: "send", ID: "ab"}, {Operation: "message", ID: "../profile"}, {Operation: "message", ID: "ab", Limit: 1}, {Operation: "thread", ID: "ab", Query: "x"}} {
		if q.Valid() {
			t.Fatal(q)
		}
	}
}

func TestOutputLimitNeverPublishesPartialMail(t *testing.T) {
	a, access, c := readFixture()
	tr := testHTTP(t, func(*http.Request) *http.Response {
		return response(200, mailJSON("ab", "cd", strings.Repeat("\x01", MaxBodyBytes)))
	})
	b, e := NewReader().Read(t.Context(), tr, a, c, access, ReadRequest{Operation: "message", ID: "ab"})
	if Diagnostic(e) != "output_limit" || len(b) != 0 {
		t.Fatal(e, len(b))
	}
}
func TestRetryAfterDoesNotOccupyLeaseForLongCooldown(t *testing.T) {
	a, access, c := readFixture()
	calls := 0
	tr := testHTTP(t, func(*http.Request) *http.Response {
		calls++
		res := response(429, `{}`)
		res.Header.Set("Retry-After", "60")
		return res
	})
	_, e := NewReader().Read(t.Context(), tr, a, c, access, ReadRequest{Operation: "search", Query: "in:inbox"})
	if Diagnostic(e) != "rate_limited" || calls != 1 {
		t.Fatal(e, calls)
	}
}
