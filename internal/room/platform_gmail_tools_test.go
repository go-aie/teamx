package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func TestGmailExactEntrySearchReadAndReadOnlyReferences(t *testing.T) {
	m, svc, req, _, _ := connectNative(t)
	m.mu.Lock()
	f, e := m.platforms.Load()
	m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	record := f.Platforms[0]
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		b := `{"emailAddress":"person@example.com"}`
		switch r.URL.Path {
		case "/gmail/v1/users/me/messages":
			b = `{"messages":[{"id":"ab","threadId":"cd"}]}`
		case "/gmail/v1/users/me/messages/ab":
			b = `{"id":"ab","threadId":"cd","internalDate":"123","payload":{"mimeType":"text/plain","body":{"size":5,"data":"aGVsbG8"}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(b)), Header: http.Header{}}, nil
	})
	client, endpoint := toolPipeServer(t, m)
	_, snapshot := readManagedRoom(t, m, roomSummary{RoomIdentity: req.RoomIdentity})
	member := snapshot.Members[0]
	run := func(args ...string) []byte {
		t.Helper()
		var out, errs bytes.Buffer
		e := runToolsWithClient(t.Context(), args, strings.NewReader(""), &out, &errs, cliToolEnv(endpoint, svc, member), client)
		if e != nil {
			t.Fatal(e)
		}
		return out.Bytes()
	}
	run("skill", record.ToolEntryID)
	b := run("run", record.ToolEntryID, "search", "--query", "in:inbox", "--limit", "1", "--json")
	var search gmail.SearchPage
	if json.Unmarshal(b, &search) != nil || search.Count != 1 {
		t.Fatal("search result")
	}
	b = run("run", record.ToolEntryID, "message", "read", "--id", "ab", "--json")
	var page gmail.MessagePage
	if json.Unmarshal(b, &page) != nil || page.Messages[0].Body != "hello" {
		t.Fatal("body result")
	}
	ctx, e := m.withToolEntry(t.Context(), toolsRequest{ServiceInfo: svc.info, Caller: req.Caller, Tool: record.ToolEntryID})
	if e != nil {
		t.Fatal(e)
	}
	id := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	target := page.Messages[0].Target
	resolution, session, e := m.resolveReferenceActionTarget(ctx, id, platform.TargetLocator{Candidate: &target}, "gmail")
	if e != nil {
		t.Fatal(e)
	}
	defer session.Close()
	if resolution.Target == nil || !resolution.ObjectVerified || len(session.Capabilities.Actions) != 0 {
		t.Fatal("read-only reference")
	}
	p, e := session.Capabilities.Read(ctx, platform.ReadTargetRequest{Target: *resolution.Target, Scope: "content", Limits: platform.ReadLimits{Items: 1, Bytes: 1024, BodyBytes: 1024}}, session.Access)
	if e != nil || !p.Complete || len(p.Contents) != 1 || p.Contents[0].Body != "hello" {
		t.Fatal(e, p)
	}
}
func TestGmailUnauthorizedRefreshRetriesOnceWithoutChangingBinding(t *testing.T) {
	for _, permanent := range []bool{false, true} {
		t.Run(map[bool]string{false: "recovered", true: "reauthorization"}[permanent], func(t *testing.T) {
			m, _, req, _, _ := connectNative(t)
			m.mu.Lock()
			f, e := m.platforms.Load()
			if e != nil {
				t.Fatal(e)
			}
			record := f.Platforms[0]
			before, _, e := registry.ResolveAccessAccount(f, record)
			if e != nil {
				t.Fatal(e)
			}
			var refreshed atomic.Int32
			p := m.connectionProviders["gmail"]
			auth := *p.Authorization
			auth.Refresh = func(context.Context, registry.OAuthApplication, platform.Secret, []string, http.RoundTripper) (platform.OAuthTokens, error) {
				refreshed.Add(1)
				return platform.OAuthTokens{AccessToken: platform.NewSecret("new-access"), RefreshToken: platform.NewSecret("test-refresh"), ExpiresAt: time.Now().Add(time.Hour), Scopes: gmail.Scopes}, nil
			}
			p.Authorization = &auth
			m.connectionProviders["gmail"] = p
			m.mu.Unlock()
			var attempts atomic.Int32
			m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				attempts.Add(1)
				status := 200
				b := `{}`
				if permanent || r.Header.Get("Authorization") == "Bearer test-access" {
					status = 401
				} else if strings.HasSuffix(r.URL.Path, "/profile") {
					b = `{"emailAddress":"person@example.com"}`
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(b)), Header: http.Header{}}, nil
			})
			raw := json.RawMessage(`{"operation":"search","query":"in:inbox","limit":1}`)
			_, e = m.readToolMessages(t.Context(), toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Tool: record.ToolEntryID}, platformtools.MessageReadRequest{Messages: &raw})
			if refreshed.Load() != 1 || permanent && gmail.Diagnostic(e) != "reauthorization_required" || !permanent && e != nil || attempts.Load() > 3 {
				t.Fatal(e, refreshed.Load(), attempts.Load())
			}
			m.mu.Lock()
			after, loadErr := m.platforms.Load()
			m.mu.Unlock()
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if after.Platforms[0].Version != record.Version || after.Platforms[0].CredentialVersion != record.CredentialVersion || after.OAuthCredentials[0].GrantGeneration != before.Authorization.Generation {
				t.Fatal("read changed stable binding")
			}
		})
	}
}
func TestGmailRejectsUnknownReadFieldsBeforeNetwork(t *testing.T) {
	m, _, req, _, _ := connectNative(t)
	m.mu.Lock()
	f, e := m.platforms.Load()
	m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		t.Error("invalid input reached network")
		return nil, context.Canceled
	})
	for _, s := range []string{`{"operation":"search","query":"in:inbox","endpoint":"evil"}`, `{"operation":"message","id":"ab","scope":"other"}`, `null`, `{"operation":"send","id":"ab"}`} {
		raw := json.RawMessage(s)
		if _, e = m.readToolMessages(t.Context(), toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Tool: f.Platforms[0].ToolEntryID}, platformtools.MessageReadRequest{Messages: &raw}); e == nil {
			t.Fatal("invalid read admitted")
		}
	}
	if calls.Load() != 0 {
		t.Fatal(calls.Load())
	}
}
