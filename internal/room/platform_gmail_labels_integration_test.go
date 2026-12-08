//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	allplatforms "github.com/go-aie/teamx/builtin/platforms"
	selectedgmail "github.com/go-aie/teamx/builtin/platforms/gmail"
	"github.com/go-aie/teamx/extension"
	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/platform/account"
)

func gmailLabelsFixture(t *testing.T, beforeConnect ...func(*roomManager, *service)) (*roomManager, *service, platformMemberRequest, map[string]any) {
	t.Helper()
	return gmailLabelsFixtureWithInputs(t, false, beforeConnect...)
}
func gmailLabelsFixtureWithInputs(t *testing.T, unified bool, beforeConnect ...func(*roomManager, *service)) (*roomManager, *service, platformMemberRequest, map[string]any) {
	t.Helper()
	m, svc, req, _, _ := connectNativeWithInputs(t, unified, beforeConnect...)
	m.mu.Lock()
	f, err := m.platforms.Load()
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	p := f.Platforms[0]
	member := platformMemberRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Input: &platformMemberInput{PlatformID: p.ID, PlatformVersion: p.Version}}
	human := map[string]any{"service_epoch": m.epoch, "room_id": req.RoomID, "room_instance": req.RoomInstance, "caller": humanCaller, "platform_id": p.ID, "platform_version": p.Version}
	return m, svc, member, human
}

func labelResponse() *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"labels":[{"id":"INBOX","name":"INBOX","type":"system"},{"id":"opaque-work","name":"工作/Work","type":"user"}]}`))}
}

func TestGmailLabelsHumanMemberAndCLIWithoutNotificationsOrTools(t *testing.T) {
	m, svc, member, human := gmailLabelsFixture(t)
	applyCurrentMemberTool(t, m, nextMemberToolToggle(t, svc, member, false))
	var calls atomic.Int32
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/gmail/v1/users/me/labels" || r.URL.Query().Get("fields") != gmail.LabelFields {
			t.Error("unexpected query")
		}
		return labelResponse(), nil
	})
	for _, path := range []string{"/v1/platform/gmail/gmail-labels", "/v1/platforms/member/gmail-labels"} {
		var body any = human
		if strings.Contains(path, "/member/") {
			member.Query = "WORK"
			body = member
		}
		w := managerHTTP(m, path, body)
		var page struct {
			Labels          []gmail.Label            `json:"labels"`
			Complete        bool                     `json:"complete"`
			PlatformID      string                   `json:"platform_id"`
			PlatformVersion uint64                   `json:"platform_version"`
			Account         platform.AccountIdentity `json:"account"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || !page.Complete || page.PlatformID != member.Input.PlatformID || page.PlatformVersion != member.Input.PlatformVersion || page.Account.Provider != "gmail" {
			t.Fatal(w.Code, w.Body.String())
		}
		if strings.Contains(path, "/member/") && (len(page.Labels) != 1 || page.Labels[0].ID != "opaque-work") {
			t.Fatal("local name search")
		}
	}
	client, endpoint := toolPipeServer(t, m)
	command, _ := m.platformCatalog.QueryCommand("gmail-labels")
	var out, errs bytes.Buffer
	env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.Caller.ID, MembershipID: member.Caller.MembershipID})
	if err := runAccountQueryCLI(t.Context(), []string{"--platform-id", member.Input.PlatformID, "--platform-version", strconv.FormatUint(member.Input.PlatformVersion, 10), "--query", "工作"}, &out, &errs, env, client, command); err != nil || !strings.Contains(out.String(), "opaque-work") {
		t.Fatal(err, out.String(), errs.String())
	}
	if calls.Load() != 3 {
		t.Fatal(calls.Load())
	}
	m.mu.Lock()
	view, err := m.platformMemberViewLocked(t.Context(), member)
	selections, se := m.platformSelectionsLocked()
	m.mu.Unlock()
	if err != nil || se != nil || view.ToolEnabled || view.NotificationVersion != 0 || len(selections) != 0 {
		t.Fatal("query changed member state", err, se)
	}
	// Invalid scope, identity, fields and paging fail before the network.
	human["platform_version"] = member.Input.PlatformVersion + 1
	if w := managerHTTP(m, "/v1/platform/gmail/gmail-labels", human); w.Code == 200 {
		t.Fatal("stale account admitted")
	}
	human["platform_version"] = member.Input.PlatformVersion
	human["page_token"] = "unsupported"
	if w := managerHTTP(m, "/v1/platform/gmail/gmail-labels", human); w.Code != 400 {
		t.Fatal(w.Code)
	}
	delete(human, "page_token")
	human["endpoint"] = "https://evil.invalid"
	if w := managerHTTP(m, "/v1/platform/gmail/gmail-labels", human); w.Code != 400 {
		t.Fatal(w.Code)
	}
	delete(human, "endpoint")
	human["caller"] = member.Caller
	if w := managerHTTP(m, "/v1/platform/gmail/gmail-labels", human); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if calls.Load() != 3 {
		t.Fatal("invalid requests reached Google")
	}
}

func TestGmailLabelsExpiredAndRejectedTokensUseOriginalRefreshOwner(t *testing.T) {
	for _, mode := range []string{"expired", "rejected", "permanent"} {
		t.Run(mode, func(t *testing.T) {
			m, _, member, human := gmailLabelsFixture(t)
			m.mu.Lock()
			f, err := m.platforms.Load()
			if err != nil {
				t.Fatal(err)
			}
			before := f.Platforms[0]
			if mode == "expired" {
				f.OAuthCredentials[0].ExpiresAt = time.Now().Add(-time.Second)
				if err = m.store.save(m.platformsPathForTest(), f, 2<<20); err != nil {
					t.Fatal(err)
				}
			}
			var refreshes atomic.Int32
			provider := m.connectionProviders["gmail"]
			auth := *provider.Authorization
			auth.Refresh = func(context.Context, registry.OAuthApplication, platform.Secret, []string, http.RoundTripper) (platform.OAuthTokens, error) {
				refreshes.Add(1)
				return platform.OAuthTokens{AccessToken: platform.NewSecret("new-access"), RefreshToken: platform.NewSecret("test-refresh"), ExpiresAt: time.Now().Add(time.Hour), Scopes: gmail.Scopes}, nil
			}
			provider.Authorization = &auth
			m.connectionProviders["gmail"] = provider
			m.mu.Unlock()
			var calls atomic.Int32
			m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				if mode == "permanent" || r.Header.Get("Authorization") == "Bearer test-access" {
					return &http.Response{StatusCode: 401, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"private":"hidden"}`))}, nil
				}
				return labelResponse(), nil
			})
			w := managerHTTP(m, "/v1/platform/gmail/gmail-labels", human)
			if mode == "permanent" {
				if w.Code != 401 || !strings.Contains(w.Body.String(), "reauthorization_required") {
					t.Fatal(w.Code, w.Body.String())
				}
			} else if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			expected := int32(2)
			if mode == "expired" {
				expected = 1
			}
			if refreshes.Load() != 1 || calls.Load() != expected {
				t.Fatal(refreshes.Load(), calls.Load())
			}
			m.mu.Lock()
			after, err := m.platforms.Load()
			m.mu.Unlock()
			if err != nil || after.Platforms[0].Version != before.Version || after.Platforms[0].CredentialVersion != before.CredentialVersion || after.OAuthCredentials[0].GrantGeneration != f.OAuthCredentials[0].GrantGeneration || after.Platforms[0].ID != member.Input.PlatformID {
				t.Fatal("refresh changed account evidence", err)
			}
			assertActionCallsSettled(t, m)
		})
	}
}

func TestGmailLabelsErrorsAreVisibleForBothAudiences(t *testing.T) {
	m, _, member, human := gmailLabelsFixture(t)
	for _, tc := range []struct {
		status     int
		body, code string
		want       int
	}{
		{403, `{}`, "permission_denied", 403},
		{403, `{"error":{"errors":[{"reason":"dailyLimitExceeded"}]}}`, "quota_exceeded", 429},
		{429, `{}`, "rate_limited", 429},
		{200, `{"labels":[{"id":"a"}]}`, "invalid_response", 502},
	} {
		m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Retry-After": {"30"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		for _, path := range []string{"/v1/platform/gmail/gmail-labels", "/v1/platforms/member/gmail-labels"} {
			var body any = human
			if strings.Contains(path, "/member/") {
				body = member
			}
			w := managerHTTP(m, path, body)
			if w.Code != tc.want || !strings.Contains(w.Body.String(), tc.code) || strings.Contains(w.Body.String(), `"complete":true`) {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
}

func TestGmailLabelsLateReadsSettleBeforeDiscard(t *testing.T) {
	for _, change := range []string{"account", "cancel", "close", "timeout"} {
		t.Run(change, func(t *testing.T) {
			m, _, _, human := gmailLabelsFixture(t)
			if change == "timeout" {
				d := builtin.Definition()
				d.Queries.Operations[0].Timeout = 20 * time.Millisecond
				c, err := platforms.NewCatalog(func() platforms.Definition { return d })
				if err != nil {
					t.Fatal(err)
				}
				m.platformCatalog = c
			}
			started, release, canceled := make(chan struct{}), make(chan struct{}), make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				stop := context.AfterFunc(r.Context(), func() { close(canceled) })
				defer stop()
				close(started)
				<-release
				return labelResponse(), nil
			})
			raw, _ := json.Marshal(human)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			req := httptest.NewRequest("POST", "/v1/platform/gmail/gmail-labels", bytes.NewReader(raw)).WithContext(ctx)
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() { w := httptest.NewRecorder(); m.ServeHTTP(w, req); result <- w }()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("not started")
			}
			m.mu.Lock()
			switch change {
			case "account":
				f, err := m.platforms.Load()
				if err != nil {
					t.Fatal(err)
				}
				f.Platforms[0].Version++
				if err = m.store.save(m.platformsPathForTest(), f, 2<<20); err != nil {
					t.Fatal(err)
				}
			}
			m.mu.Unlock()
			var stopped chan error
			if change == "close" {
				stopped = make(chan error, 1)
				go func() { stopped <- m.shutdown(t.Context()) }()
			}
			if change == "cancel" {
				cancel()
			}
			if change != "account" {
				select {
				case <-canceled:
				case <-time.After(3 * time.Second):
					t.Fatal("read not canceled")
				}
			}
			select {
			case <-result:
				t.Fatal("returned before physical completion")
			default:
			}
			if stopped != nil {
				select {
				case err := <-stopped:
					t.Fatal("shutdown returned before physical completion", err)
				default:
				}
			}
			close(release)
			select {
			case w := <-result:
				if w.Code == 200 || strings.Contains(w.Body.String(), "opaque-work") {
					t.Fatal("late directory disclosed", w.Code)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("read not settled")
			}
			if stopped != nil {
				select {
				case err := <-stopped:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("shutdown did not settle")
				}
			}
			assertActionCallsSettled(t, m)
		})
	}
}

func TestGmailLabelsSelectedCompositionAndOfflineHelp(t *testing.T) {
	var withoutGmail []extension.Extension
	for _, e := range allplatforms.Extensions() {
		if e.Name != "gmail" {
			withoutGmail = append(withoutGmail, e)
		}
	}
	for _, selected := range [][]extension.Extension{nil, withoutGmail, {selectedgmail.Extension()}, {{Name: "public-gmail", Accounts: []account.Declaration{builtin.Declaration()}}}, allplatforms.Extensions()} {
		wantLabels := false
		for _, e := range selected {
			if e.Name == "gmail" || e.Name == "public-gmail" {
				wantLabels = true
			}
		}
		composition, err := extension.Compose(selected...)
		if err != nil {
			t.Fatal(err)
		}
		catalog, err := extensions.Catalog(composition)
		if err != nil {
			t.Fatal(err)
		}
		_, route, ok := catalog.QueryRoute("/v1/platform/gmail/gmail-labels")
		if ok != wantLabels || ok && route.Audience != platforms.QueryHuman {
			t.Fatal("selected route mismatch")
		}
		if ok {
			op, _ := catalog.QueryOperation("gmail", "gmail-labels")
			if !op.HumanReadDiagnostics {
				t.Fatal("selected declaration dropped read diagnostics")
			}
			var out bytes.Buffer
			if err = runPlatformsCLIWithCatalog(t.Context(), []string{"gmail-labels", "--help"}, &out, &out, func(string) string { t.Fatal("help read environment"); return "" }, catalog); err != nil || !strings.Contains(out.String(), "--query") {
				t.Fatal(err, out.String())
			}
		}
	}
	for _, factory := range []func() platforms.Definition{builtin.Definition} {
		catalog, err := platforms.NewCatalog(factory)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err = runPlatformsCLIWithCatalog(t.Context(), []string{"gmail-labels", "--help"}, &out, &out, func(string) string { t.Fatal("help read environment"); return "" }, catalog); err != nil || !strings.Contains(out.String(), "--query") {
			t.Fatal(err, out.String())
		}
	}
	m := testManagerWithCatalog(t, t.TempDir(), nil, emptyPlatformCatalog())
	if w := managerHTTP(m, "/v1/platform/gmail/gmail-labels", map[string]any{}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	var out bytes.Buffer
	if err := runPlatformsCLIWithCatalog(t.Context(), []string{"gmail-labels", "--help"}, &out, &out, func(string) string { return "" }, emptyPlatformCatalog()); err == nil {
		t.Fatal("unselected CLI present")
	}
}
