package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	gmail "github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const nativeTestClient = `{"installed":{"client_id":"test.apps.googleusercontent.com","client_secret":"test-client-secret","auth_uri":"https://accounts.google.com/o/oauth2/auth","token_uri":"https://oauth2.googleapis.com/token"}}`

func nativeFixture(t *testing.T) (*roomManager, *service, platformConnectRequest, chan bool) {
	t.Helper()
	return nativeFixtureWithInputs(t, false)
}

func nativeFixtureWithInputs(t *testing.T, unified bool) (*roomManager, *service, platformConnectRequest, chan bool) {
	t.Helper()
	approved := make(chan bool, 1)
	definition := builtin.Definition()
	definition.Connection.Authorization.Begin = func(ctx context.Context, _ registry.OAuthApplication, _ http.RoundTripper, _ string) (platforms.AuthorizationSession, error) {
		return platforms.AuthorizationSession{URL: "https://accounts.google.com/o/oauth2/v2/auth?state=private-state", Wait: func() (platform.Validation, platform.OAuthTokens, error) {
			select {
			case <-ctx.Done():
				return platform.Validation{}, platform.OAuthTokens{}, ctx.Err()
			case <-approved:
			}
			return platform.Validation{Status: "valid", CheckedAt: time.Now().UTC(), Username: "person@example.com", Account: platform.AccountIdentity{Provider: "gmail", Instance: gmail.Origin, ID: platform.ExternalID{Namespace: "google:sub", Value: "opaque-sub-123abc"}}}, platform.OAuthTokens{AccessToken: platform.NewSecret("test-access"), RefreshToken: platform.NewSecret("test-refresh"), ExpiresAt: time.Now().Add(time.Hour), Scopes: gmail.Scopes}, nil
		}}, nil
	}
	catalog, e := platforms.NewCatalog(func() platforms.Definition { return definition })
	if e != nil {
		t.Fatal(e)
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	m.config.endpoint = "http://127.0.0.1:8088"
	m.config.unifiedInputs = unified
	r := managerCreateWithMembers(t, m, "native-connect", 2)
	_, snap := readManagedRoom(t, m, r)
	svc := eventLiveService(t, &eventHarness{m: m, room: r})
	receipt, e := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: r.RoomIdentity, Caller: humanCaller, ClientMessageID: "native-connect-source", Text: "连接 Gmail，启用当前成员只读工具"})
	if e != nil {
		t.Fatal(e)
	}
	id, _ := newOpaqueID()
	req := platformConnectRequest{ServiceInfo: svc.info, Caller: agentCaller(snap.Members[0].AgentID, snap.Members[0].MembershipID), OperationID: id, SourceSeq: receipt.Seq, Input: &platformConnectInput{Provider: "gmail", Name: "Gmail", Notifications: new(false), AccountUsername: "person@example.com"}}
	return m, svc, req, approved
}
func nativeControl(t *testing.T, m *roomManager, req platformConnectRequest, op platformConnectOperation, action string, client json.RawMessage) platformConnectInteractionView {
	t.Helper()
	w := managerHTTP(m, "/v1/platforms/interactions/"+action, platformConnectInteractionRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller, OperationID: op.ID, Version: op.Version, ClientJSON: client})
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", action, w.Code, w.Body.String())
	}
	var view platformConnectInteractionView
	if json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatal("invalid view")
	}
	return view
}
func nativeWait(t *testing.T, m *roomManager, id string) platformConnectOperation {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		op, e := m.readPlatformConnectLocked(id)
		live := m.nativeConnects[id]
		m.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		if live == nil {
			return op
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("native operation did not settle")
	return platformConnectOperation{}
}
func connectNative(t *testing.T, beforeConnect ...func(*roomManager, *service)) (*roomManager, *service, platformConnectRequest, platformConnectOperation, chan bool) {
	t.Helper()
	return connectNativeWithInputs(t, false, beforeConnect...)
}
func connectNativeWithInputs(t *testing.T, unified bool, beforeConnect ...func(*roomManager, *service)) (*roomManager, *service, platformConnectRequest, platformConnectOperation, chan bool) {
	t.Helper()
	m, svc, req, approved := nativeFixtureWithInputs(t, unified)
	for _, prepare := range beforeConnect {
		prepare(m, svc)
	}
	op := connectHTTP(t, m, "start", req)
	view := nativeControl(t, m, req, op, "native-application", json.RawMessage(nativeTestClient))
	op.Version = view.Version
	view = nativeControl(t, m, req, op, "native-authorize", nil)
	if view.Interaction.URL == "" {
		t.Fatal("human authorization URL missing")
	}
	// The Agent must never see transient authorization material.
	status := req
	status.Input = nil
	status.SourceSeq = 0
	public := connectHTTP(t, m, "status", status)
	if public.Interaction.URL != "" {
		t.Fatal("authorization material leaked to Agent")
	}
	approved <- true
	op = nativeWait(t, m, op.ID)
	if op.Status != "completed" {
		t.Fatalf("operation %s code=%s", op.Status, op.ErrorCode)
	}
	return m, svc, req, op, approved
}
func TestNativeAuthorizationNormalProductReadAndRestart(t *testing.T) {
	m, _, req, op, _ := connectNative(t)
	m.mu.Lock()
	file, e := m.platforms.Load()
	if e != nil {
		t.Fatal(e)
	}
	if len(file.Platforms) != 1 || file.Platforms[0].CLIProfile != nil || file.OAuthCredentials[0].Subject.Value != "opaque-sub-123abc" {
		t.Fatal("not a native opaque account")
	}
	c := file.Platforms[0]
	m.mu.Unlock()
	var reads atomic.Int32
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		reads.Add(1)
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("incorrect admitted credential")
		}
		body := `{"emailAddress":"person@example.com"}`
		if r.URL.Path == "/gmail/v1/users/me/messages" {
			if r.URL.Query().Get("maxResults") != "3" || r.URL.Query().Get("labelIds") != "INBOX" {
				t.Error("unbounded query")
			}
			body = `{"messages":[{"id":"abc123"}],"nextPageToken":"more"}`
		}
		if strings.HasPrefix(r.URL.Path, "/gmail/v1/users/me/messages/") {
			if r.URL.Query().Get("format") != "metadata" {
				t.Error("read body")
			}
			body = `{"id":"abc123","threadId":"def456","labelIds":["INBOX"],"internalDate":"123","payload":{"headers":[{"name":"Subject","value":"test"}]}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	raw := json.RawMessage(`{"operation":"metadata","limit":3}`)
	q := platformtools.MessageReadRequest{Messages: &raw}
	tr := toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Tool: c.ToolEntryID}
	result, e := m.readToolMessages(t.Context(), tr, q)
	if e != nil {
		t.Fatal(e)
	}
	var page gmail.MetadataPage
	if json.Unmarshal(result, &page) != nil || page.Count != 1 || page.Complete || page.Email != "person@example.com" || reads.Load() != 3 {
		t.Fatal("metadata page incorrect")
	}
	wrong := tr
	wrong.Caller.MembershipID = "replacement"
	if _, e = m.readToolMessages(t.Context(), wrong, q); e == nil {
		t.Fatal("replacement member admitted")
	}
	disk, e := os.ReadFile(m.connectPath(op.ID))
	if e != nil {
		t.Fatal(e)
	}
	for _, value := range []string{"test-access", "test-refresh", "test-client-secret", "private-state"} {
		if strings.Contains(string(disk), value) {
			t.Fatal("operation leaked protocol material")
		}
	}
	// Durable status observation and a page reload do not create a new login.
	m.mu.Lock()
	e = m.recoverPlatformConnectLocked()
	m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	status := req
	status.Input = nil
	status.SourceSeq = 0
	again := connectHTTP(t, m, "status", status)
	if again.ID != op.ID || again.Status != "completed" {
		t.Fatal("lost original result")
	}
}
func TestNativeAuthorizationCancelAndWrongAccount(t *testing.T) {
	for _, wrong := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "account"}[wrong], func(t *testing.T) {
			m, _, req, approved := nativeFixture(t)
			if wrong {
				req.Input.AccountUsername = "other@example.com"
			}
			op := connectHTTP(t, m, "start", req)
			view := nativeControl(t, m, req, op, "native-application", json.RawMessage(nativeTestClient))
			op.Version = view.Version
			view = nativeControl(t, m, req, op, "native-authorize", nil)
			op.Version = view.Version
			if wrong {
				approved <- true
			} else {
				nativeControl(t, m, req, op, "cancel", nil)
			}
			op = nativeWait(t, m, op.ID)
			if wrong && op.Status != "failed" || !wrong && op.Status != "cancelled" {
				t.Fatal(op.Status)
			}
			m.mu.Lock()
			file, e := m.platforms.Load()
			m.mu.Unlock()
			if e != nil || len(file.Platforms) != 0 {
				t.Fatal("cancelled or wrong account committed")
			}
		})
	}
}
func TestNativeAuthorizationRefreshCoalescesAndPreservesEvidence(t *testing.T) {
	m, _, req, op, _ := connectNative(t)
	m.mu.Lock()
	f, e := m.platforms.Load()
	if e != nil {
		t.Fatal(e)
	}
	c := f.Platforms[0]
	account, _, e := registry.ResolveAccessAccount(f, c)
	if e != nil {
		t.Fatal(e)
	}
	f.OAuthCredentials[0].ExpiresAt = time.Now().Add(-time.Second)
	if e = m.store.save(m.platformsPathForTest(), f, 2<<20); e != nil {
		t.Fatal(e)
	}
	var refreshes atomic.Int32
	a := m.connectionProviders["gmail"]
	copy := *a.Authorization
	copy.Refresh = func(ctx context.Context, _ registry.OAuthApplication, _ platform.Secret, scope []string, _ http.RoundTripper) (platform.OAuthTokens, error) {
		refreshes.Add(1)
		time.Sleep(30 * time.Millisecond)
		return platform.OAuthTokens{AccessToken: platform.NewSecret("new-access"), RefreshToken: platform.NewSecret("test-refresh"), ExpiresAt: time.Now().Add(time.Hour), Scopes: scope}, nil
	}
	a.Authorization = &copy
	m.connectionProviders["gmail"] = a
	m.mu.Unlock()
	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			_, credential, finish, e := m.acquireAccountAccess(t.Context(), req.RoomIdentity, account, 30*time.Second)
			if e == nil {
				if credential.Token.Reveal() != "new-access" {
					e = errors.New("old credential supplied")
				}
				if check := finish(); e == nil {
					e = check
				}
			}
			done <- e
		}()
	}
	for i := 0; i < 8; i++ {
		if e = <-done; e != nil {
			t.Fatal(e)
		}
	}
	m.mu.Lock()
	f, e = m.platforms.Load()
	after, _, _ := registry.ResolveAccessAccount(f, f.Platforms[0])
	m.mu.Unlock()
	if e != nil || refreshes.Load() != 1 || after != account || f.Platforms[0].CredentialVersion != c.CredentialVersion {
		t.Fatal("refresh changed stable evidence or duplicated")
	}
	nativeControl(t, m, req, op, "native-stop", nil)
	if _, _, _, e = m.acquireAccountAccess(t.Context(), req.RoomIdentity, account, time.Second); e == nil {
		t.Fatal("stopped credential admitted")
	}
}

func TestNativeAuthorizationReauthorizationPreservesDisabledTools(t *testing.T) {
	m, _, req, op, approved := connectNative(t)
	m.mu.Lock()
	bindings, e := m.readToolBindingsLocked(req.RoomIdentity)
	if e != nil {
		t.Fatal(e)
	}
	_, waits, e := m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: req.RoomIdentity, Caller: humanCaller, Binding: func() tool.Binding { b := bindings.Bindings[0]; b.PlatformGeneration = ""; return b }(), Enabled: false})
	m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	if e = platforms.WaitCalls(t.Context(), waits); e != nil {
		t.Fatal(e)
	}
	view := nativeControl(t, m, req, op, "native-authorize", nil)
	if view.OperationID == op.ID {
		t.Fatal("reauthorization overwrote original result")
	}
	approved <- true
	child := nativeWait(t, m, view.OperationID)
	if child.Status != "completed" || child.ParentOperationID != op.ID {
		t.Fatal("reauthorization did not settle")
	}
	m.mu.Lock()
	bindings, e = m.readToolBindingsLocked(req.RoomIdentity)
	original, _ := m.readPlatformConnectLocked(op.ID)
	m.mu.Unlock()
	if e != nil || len(bindings.Bindings) != 0 || original.Status != "completed" || original.ResultVersion != 1 {
		t.Fatal("reauthorization reopened disabled tool or replaced result")
	}
}
func TestNativeAuthorizationDisableWaitsForSlowReaderAndRejectsLateResult(t *testing.T) {
	m, _, req, _, _ := connectNative(t)
	started, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	releaseReader := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseReader()
	m.mu.Lock()
	provider := m.connectionProviders["gmail"]
	provider.Runtime.Reads.AccountMessages = func(ctx context.Context, _ registry.Account, _ platform.AccessCredential, _ http.RoundTripper, _ platformtools.MessageReadRequest) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		<-release
		return json.RawMessage(`{"late":true}`), nil
	}
	m.connectionProviders["gmail"] = provider
	file, _ := m.platforms.Load()
	entry := file.Platforms[0].ToolEntryID
	bindings, _ := m.readToolBindingsLocked(req.RoomIdentity)
	m.mu.Unlock()
	raw := json.RawMessage(`{"operation":"metadata","limit":1}`)
	done := make(chan error, 1)
	go func() {
		_, e := m.readToolMessages(t.Context(), toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Tool: entry}, platformtools.MessageReadRequest{Messages: &raw})
		done <- e
	}()
	<-started
	m.mu.Lock()
	_, waits, e := m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: req.RoomIdentity, Caller: humanCaller, Binding: func() tool.Binding { b := bindings.Bindings[0]; b.PlatformGeneration = ""; return b }(), Enabled: false})
	m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	<-cancelled
	settled := make(chan error, 1)
	go func() { settled <- platforms.WaitCalls(t.Context(), waits) }()
	select {
	case <-settled:
		t.Fatal("cancel was mistaken for settlement")
	case <-time.After(20 * time.Millisecond):
	}
	releaseReader()
	if e = <-done; e == nil {
		t.Fatal("late read published after disable")
	}
	if e = <-settled; e != nil {
		t.Fatal(e)
	}
}
func TestNativeAuthorizationUnselectedSnapshotRejectedBeforeWrite(t *testing.T) {
	m, _, _, _, _ := connectNative(t)
	m.mu.Lock()
	before, e := os.ReadFile(m.platformsPathForTest())
	if e != nil {
		t.Fatal(e)
	}
	m.platforms.SetOAuthSchemas(nil)
	_, e = m.platforms.Load()
	after, _ := os.ReadFile(m.platformsPathForTest())
	m.mu.Unlock()
	if e == nil || !bytes.Equal(before, after) {
		t.Fatal("unselected Gmail accepted or rewrote private data")
	}
	// Restore the selected schema for fixture shutdown observations.
	m.platforms.SetOAuthSchemas(map[string]registry.OAuthSchema{"gmail": builtin.Definition().Connection.Authorization.Schema})
}
func TestNativeAuthorizationRefreshSaveFailurePublishesNoLease(t *testing.T) {
	m, _, req, _, _ := connectNative(t)
	m.mu.Lock()
	f, _ := m.platforms.Load()
	account, _, e := registry.ResolveAccessAccount(f, f.Platforms[0])
	if e != nil {
		t.Fatal(e)
	}
	f.OAuthCredentials[0].ExpiresAt = time.Now().Add(-time.Second)
	if e = m.store.save(m.platformsPathForTest(), f, 2<<20); e != nil {
		t.Fatal(e)
	}
	provider := m.connectionProviders["gmail"]
	auth := *provider.Authorization
	auth.Refresh = func(context.Context, registry.OAuthApplication, platform.Secret, []string, http.RoundTripper) (platform.OAuthTokens, error) {
		return platform.OAuthTokens{AccessToken: platform.NewSecret("never-published"), RefreshToken: platform.NewSecret("test-refresh"), ExpiresAt: time.Now().Add(time.Hour), Scopes: gmail.Scopes}, nil
	}
	provider.Authorization = &auth
	m.connectionProviders["gmail"] = provider
	rename := m.store.ops.rename
	writes := 0
	m.store.ops.rename = func(from, to string) error {
		if to == m.platformsPathForTest() {
			writes++
			if writes == 2 {
				return errors.New("pre-replacement write failure")
			}
		}
		return rename(from, to)
	}
	m.mu.Unlock()
	_, credential, finish, e := m.acquireAccountAccess(t.Context(), req.RoomIdentity, account, time.Second)
	m.mu.Lock()
	m.store.ops.rename = rename
	m.mu.Unlock()
	if e == nil || credential.Token.Reveal() != "" || finish != nil {
		t.Fatal("uncommitted token was supplied")
	}
}

func TestNativeAuthorizationExplicitReuseDoesNotStartOAuth(t *testing.T) {
	m, svc, req, op, _ := connectNative(t)
	source, e := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: req.RoomIdentity, Caller: humanCaller, ClientMessageID: "reuse-source", Text: "复用已连接的 Gmail，为当前成员启用工具"})
	if e != nil {
		t.Fatal(e)
	}
	req.OperationID, _ = newOpaqueID()
	req.SourceSeq = source.Seq
	m.mu.Lock()
	f, _ := m.platforms.Load()
	c := f.Platforms[0]
	before := f.OAuthCredentials[0].TokenRevision
	m.mu.Unlock()
	req.Input.PlatformID = c.ID
	req.Input.PlatformVersion = c.Version
	reused := connectHTTP(t, m, "start", req)
	reused = nativeWait(t, m, reused.ID)
	if reused.Status != "completed" || reused.Native.Attempt != 0 || reused.PlatformID != op.PlatformID {
		t.Fatal("explicit reuse started a new authorization")
	}
	m.mu.Lock()
	f, _ = m.platforms.Load()
	m.mu.Unlock()
	if f.OAuthCredentials[0].TokenRevision != before {
		t.Fatal("reuse replaced tokens")
	}
}

func TestNativeAuthorizationReauthorizationRejectsChangedSubject(t *testing.T) {
	m, _, req, op, _ := connectNative(t)
	m.mu.Lock()
	before, _ := m.platforms.Load()
	provider := m.connectionProviders["gmail"]
	auth := *provider.Authorization
	auth.Begin = func(context.Context, registry.OAuthApplication, http.RoundTripper, string) (platforms.AuthorizationSession, error) {
		return platforms.AuthorizationSession{URL: "https://accounts.google.com/o/oauth2/v2/auth?state=changed", Wait: func() (platform.Validation, platform.OAuthTokens, error) {
			return platform.Validation{Status: "valid", CheckedAt: time.Now().UTC(), Username: "person@example.com", Account: platform.AccountIdentity{Provider: "gmail", Instance: gmail.Origin, ID: platform.ExternalID{Namespace: "google:sub", Value: "different-opaque-sub"}}}, platform.OAuthTokens{AccessToken: platform.NewSecret("unadopted"), RefreshToken: platform.NewSecret("unadopted-refresh"), ExpiresAt: time.Now().Add(time.Hour), Scopes: gmail.Scopes}, nil
		}}, nil
	}
	provider.Authorization = &auth
	m.connectionProviders["gmail"] = provider
	m.mu.Unlock()
	view := nativeControl(t, m, req, op, "native-authorize", nil)
	afterOp := nativeWait(t, m, view.OperationID)
	if afterOp.Status != "failed" || afterOp.ErrorCode != "identity_mismatch" {
		t.Fatal("changed Google subject was not rejected")
	}
	m.mu.Lock()
	after, e := m.platforms.Load()
	m.mu.Unlock()
	if e != nil || after.OAuthCredentials[0].Subject != before.OAuthCredentials[0].Subject || after.OAuthCredentials[0].TokenRevision != before.OAuthCredentials[0].TokenRevision {
		t.Fatal("changed subject replaced the original grant")
	}
	if len(after.OAuthCleanup) == 0 || after.OAuthCleanup[len(after.OAuthCleanup)-1].State != "manual" {
		t.Fatal("unadopted candidate lost its manual cleanup evidence")
	}
}
