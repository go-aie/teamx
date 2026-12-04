package room

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/platform/account"
	sample "github.com/go-aie/teamx/testdata/account-platform"
)

type publicQueryFixture struct {
	m       *roomManager
	svc     *service
	room    roomSummary
	members []MemberState
	helper  string
	reads   atomic.Int32
}

func newPublicQueryFixture(t *testing.T, change func(*account.Declaration)) *publicQueryFixture {
	t.Helper()
	f := &publicQueryFixture{}
	f.helper = os.Getenv("TEAMX_QUERY_HELPER")
	if f.helper == "" {
		f.helper = filepath.Join(t.TempDir(), "query-helper")
		cmd := exec.CommandContext(t.Context(), "go", "build", "-o", f.helper, "../../testdata/account-platform/query-native")
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
	}
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.reads.Add(1)
		if r.Header.Get("Authorization") != "Bearer controlled-access" || r.URL.Path != "/items" {
			t.Error("wrong admitted credential/path")
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"items":["alice/http"]}`))
	}))
	t.Cleanup(remote.Close)
	selected := sample.QueryExtension(remote.URL, f.helper)
	if change != nil {
		for i := range selected.Accounts {
			change(&selected.Accounts[i])
		}
	}
	composed, e := extension.Compose(selected)
	if e != nil {
		t.Fatal(e)
	}
	catalog, e := extensions.Catalog(composed)
	if e != nil {
		t.Fatal(e)
	}
	for _, d := range catalog.Definitions() {
		if d.Selection != nil || len(d.Sources) != 0 || d.Tool != nil {
			t.Fatal("ordinary query has unrelated declaration")
		}
	}
	f.m = testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	f.m.platformHTTP = remote.Client().Transport
	f.m.config.endpoint = "http://127.0.0.1:8088"
	f.room = managerCreateWithMembers(t, f.m, "public-query", 2)
	_, snapshot := readManagedRoom(t, f.m, f.room)
	f.members = snapshot.Members
	f.svc = eventLiveService(t, &eventHarness{m: f.m, room: f.room})
	return f
}
func (f *publicQueryFixture) cliConnection(t *testing.T, subject string) managedPlatform {
	t.Helper()
	id, _ := newOpaqueID()
	p := sample.Profile("controlled-cli", subject)
	p.Executable = f.helper
	w := managerHTTP(f.m, "/v1/platforms/save", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: id, Name: subject, Provider: "controlled-cli", URL: "https://cli.invalid", CLIProfile: &p})
	var c managedPlatform
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	w = managerHTTP(f.m, "/v1/platforms/verify", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: c.ID, Version: c.Version})
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || c.Validation.Status != "valid" {
		t.Fatal(w.Code, w.Body.String())
	}
	return c
}
func (f *publicQueryFixture) httpConnection(t *testing.T) managedPlatform {
	t.Helper()
	id, _ := newOpaqueID()
	source, e := f.svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: f.room.RoomIdentity, Caller: humanCaller, ClientMessageID: id, Text: "Connect controlled HTTP account"})
	if e != nil {
		t.Fatal(e)
	}
	req := platformConnectRequest{ServiceInfo: f.svc.info, Caller: agentCaller(f.members[0].AgentID, f.members[0].MembershipID), OperationID: id, SourceSeq: source.Seq, Input: &platformConnectInput{Provider: "controlled-http", Name: "HTTP", OnlyPlatform: true}}
	send := func(path string, body any, member bool) *httptest.ResponseRecorder {
		if f.m.config.access == nil {
			return managerHTTP(f.m, path, body)
		}
		raw, _ := json.Marshal(body)
		token := ""
		if member {
			var revoke func()
			var err error
			token, revoke, err = f.m.config.access.issueExecution(executionBinding{ServiceInfo: f.svc.info, Caller: req.Caller})
			if err != nil {
				t.Fatal(err)
			}
			defer revoke()
		}
		request := httptest.NewRequest("POST", f.m.config.endpoint+path, bytes.NewReader(raw))
		request.RemoteAddr = "127.0.0.1:45000"
		if !member {
			request.Header.Set("Origin", f.m.config.endpoint)
		}
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		f.m.config.access.wrap(f.m).ServeHTTP(w, request)
		return w
	}
	w := send("/v1/platforms/connect/start", req, true)
	var op platformConnectOperation
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &op) != nil {
		t.Fatal("start", w.Code, w.Body.String())
	}
	control := func(action string, client json.RawMessage) platformConnectInteractionView {
		w := send("/v1/platforms/interactions/"+action, platformConnectInteractionRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller, OperationID: op.ID, Version: op.Version, ClientJSON: client}, false)
		var view platformConnectInteractionView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil {
			t.Fatal(action, w.Code, w.Body.String())
		}
		return view
	}
	view := control("native-application", json.RawMessage(`{"controlled":true}`))
	op.Version = view.Version
	control("native-authorize", nil)
	op = nativeWait(t, f.m, op.ID)
	if op.Status != "completed" || op.ResultVersion != 1 {
		t.Fatalf("connection %s %s", op.Status, op.ErrorCode)
	}
	f.m.mu.Lock()
	defer f.m.mu.Unlock()
	file, e := f.m.platforms.Load()
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range file.Platforms {
		if c.Provider == "controlled-http" {
			return managedPlatform{Platform: c.Platform}
		}
	}
	t.Fatal("missing HTTP account")
	return managedPlatform{}
}
func (f *publicQueryFixture) request(c managedPlatform, query string) sample.ItemQueryRequest {
	info := f.svc.info
	info.ServiceEpoch = f.m.epoch
	return sample.ItemQueryRequest{QueryIdentity: account.QueryIdentity{ServiceInfo: info, Caller: humanCaller}, PlatformID: c.ID, PlatformVersion: c.Version, Query: query}
}
func TestPublicAccountQueryAccessNormalEntrypoints(t *testing.T) {
	f := newPublicQueryFixture(t, nil)
	for _, c := range []managedPlatform{f.httpConnection(t), f.cliConnection(t, "alice"), f.cliConnection(t, "bob")} {
		operation := "http-items"
		want := "alice/http"
		if c.Provider == "controlled-cli" {
			operation = "cli-items"
			want = c.Validation.Username + "/process"
		}
		w := managerHTTP(f.m, "/v1/platform/"+c.Provider+"/"+operation, f.request(c, ""))
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatal(w.Code, w.Body.String(), want)
		}
		client, endpoint := toolPipeServer(t, f.m)
		var out bytes.Buffer
		args := []string{operation, "--platform-id", c.ID, "--platform-version", strconv.FormatUint(c.Version, 10)}
		if e := runPlatformConnectClient(t.Context(), args, &out, &out, cliToolEnv(endpoint, f.svc, f.members[0]), client, f.m.platformCatalog); e != nil || !strings.Contains(out.String(), want) {
			t.Fatal(e, out.String())
		}
		assertActionCallsSettled(t, f.m)
	}
	f.m.mu.Lock()
	selections, e := f.m.platformSelectionsLocked()
	states := f.m.notifications.StatesLocked(f.room.RoomIdentity)
	f.m.mu.Unlock()
	if e != nil || len(selections) != 0 || len(states) != 0 {
		t.Fatal("query created Selection/subscription", e)
	}
	// Native HTTP refresh still uses the original private writer and lease owner.
	f.m.mu.Lock()
	file, e := f.m.platforms.Load()
	if e != nil {
		t.Fatal(e)
	}
	file.OAuthCredentials[0].ExpiresAt = time.Now().Add(-time.Hour)
	if e = f.m.store.save(f.m.platformsPathForTest(), file, 2<<20); e != nil {
		t.Fatal(e)
	}
	f.m.mu.Unlock()
	var c managedPlatform
	for _, p := range file.Platforms {
		if p.Provider == "controlled-http" {
			c = managedPlatform{Platform: p.Platform}
		}
	}
	if w := managerHTTP(f.m, "/v1/platform/controlled-http/http-items", f.request(c, "")); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	assertActionCallsSettled(t, f.m)
	dir, catalog := f.m.store.dir, f.m.platformCatalog
	if e = f.m.close(); e != nil {
		t.Fatal(e)
	}
	reopened := testManagerWithCatalog(t, dir, managerTestProfiles(t), catalog)
	reopened.platformHTTP = f.m.platformHTTP
	f.m = reopened
	f.svc = eventLiveService(t, &eventHarness{m: reopened, room: f.room})
	if w := managerHTTP(f.m, "/v1/platform/controlled-http/http-items", f.request(c, "")); w.Code != 200 {
		t.Fatal("reopen", w.Code, w.Body.String())
	}
}

func TestPublicAccountQueryAccessRejectsBeforeNativeWork(t *testing.T) {
	f := newPublicQueryFixture(t, nil)
	c := f.httpConnection(t)
	original := f.request(c, "")
	for _, change := range []func(*sample.ItemQueryRequest){func(r *sample.ItemQueryRequest) { r.Caller.Kind = "agent" }, func(r *sample.ItemQueryRequest) { r.ServiceEpoch = "stale" }, func(r *sample.ItemQueryRequest) { r.PlatformVersion++ }, func(r *sample.ItemQueryRequest) { r.PlatformID = "absent" }, func(r *sample.ItemQueryRequest) { r.RoomInstance = "stale" }} {
		r := original
		change(&r)
		if w := managerHTTP(f.m, "/v1/platform/controlled-http/http-items", r); w.Code == 200 {
			t.Fatal("invalid identity admitted")
		}
	}
	// Deployment refusal occurs before even acquiring a native lease.
	f.m.config.hostTools.restricted = true
	if w := managerHTTP(f.m, "/v1/platform/controlled-http/http-items", original); w.Code == 200 {
		t.Fatal("disabled deployment admitted")
	}
	f.m.config.hostTools.restricted = false
	selected := f.m.connectionProviders[c.Provider]
	selected.Runtime.AccountHTTP = nil
	f.m.connectionProviders[c.Provider] = selected
	if w := managerHTTP(f.m, "/v1/platform/controlled-http/http-items", original); w.Code == 200 {
		t.Fatal("missing access fell back")
	}
	if f.reads.Load() != 0 {
		t.Fatal("rejection performed native read")
	}
	assertActionCallsSettled(t, f.m)
	c = f.cliConnection(t, "alice")
	selected = f.m.connectionProviders[c.Provider]
	selected.Runtime.AccountProcess = nil
	f.m.connectionProviders[c.Provider] = selected
	if w := managerHTTP(f.m, "/v1/platform/controlled-cli/cli-items", f.request(c, "")); w.Code == 200 {
		t.Fatal("missing process fell back")
	}
}

func waitQueryFile(t *testing.T, root, name string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		matches, _ := filepath.Glob(filepath.Join(root, "teamx-tool-*", name))
		if len(matches) == 1 {
			return filepath.Dir(matches[0])
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("process marker missing", name)
	return ""
}
func TestPublicAccountQueryProcessSettlement(t *testing.T) {
	for _, change := range []string{"cancel", "timeout", "revoke", "version", "close"} {
		t.Run(change, func(t *testing.T) {
			f := newPublicQueryFixture(t, nil)
			c := f.cliConnection(t, "alice")
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			os.Chmod(root, 0700)
			f.m.config.platformTempRoot = root
			req := f.request(c, "block")
			b, _ := json.Marshal(req)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				w := httptest.NewRecorder()
				f.m.ServeHTTP(w, httptest.NewRequest("POST", "/v1/platform/controlled-cli/cli-items", bytes.NewReader(b)).WithContext(ctx))
				result <- w
			}()
			private := waitQueryFile(t, root, "started")
			f.m.mu.Lock()
			calls := f.m.platformCalls.Pending(func(call *platformCall) bool { return call.platformID == c.ID })
			f.m.mu.Unlock()
			if len(calls) != 1 {
				t.Fatal("query lacks original Call", len(calls))
			}
			switch change {
			case "cancel":
				cancel()
			case "timeout":
			case "revoke":
				f.m.mu.Lock()
				f.m.cancelPlatformCallsLocked(func(call *platformCall) bool { return call.platformID == c.ID })
				f.m.mu.Unlock()
			case "version":
				f.m.mu.Lock()
				file, e := f.m.platforms.Load()
				if e != nil {
					t.Fatal(e)
				}
				file.Platforms[0].Version++
				if e = f.m.store.save(f.m.platformsPathForTest(), file, 2<<20); e != nil {
					t.Fatal(e)
				}
				f.m.mu.Unlock()
			case "close":
				go func() { _ = f.m.close() }()
			}
			if change != "version" {
				waitQueryFile(t, root, "cancelled")
			}
			select {
			case <-calls[0]:
				t.Fatal("Call finished before physical process/credential cleanup")
			default:
			}
			if _, e := os.Stat(filepath.Join(private, "credential")); e != nil {
				t.Fatal("credential removed before process settlement", e)
			}
			if e := os.WriteFile(filepath.Join(private, "release"), nil, 0600); e != nil {
				t.Fatal(e)
			}
			select {
			case w := <-result:
				if w.Code == 200 || strings.Contains(w.Body.String(), "/process") {
					t.Fatal("late process success published", w.Code, w.Body.String())
				}
			case <-time.After(5 * time.Second):
				t.Fatal("process failed to settle")
			}
			select {
			case <-calls[0]:
			case <-time.After(time.Second):
				t.Fatal("Call not completed")
			}
			if _, e := os.Stat(private); !os.IsNotExist(e) {
				t.Fatal("private credentials survived process completion", e)
			}
			assertActionCallsSettled(t, f.m)
		})
	}
}

func TestPublicAccountQueryHTTPSettlement(t *testing.T) {
	for _, change := range []string{"cancel", "timeout", "revoke", "version", "close"} {
		t.Run(change, func(t *testing.T) {
			f := newPublicQueryFixture(t, nil)
			c := f.httpConnection(t)
			base := f.m.platformHTTP
			started, release, canceled := make(chan struct{}), make(chan struct{}), make(chan struct{})
			released := false
			defer func() {
				if !released {
					close(release)
				}
			}()
			f.m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				response, e := base.RoundTrip(r)
				if e != nil {
					return response, e
				}
				stop := context.AfterFunc(r.Context(), func() { close(canceled) })
				defer stop()
				close(started)
				<-release
				return response, nil
			})
			req := f.request(c, "block")
			b, _ := json.Marshal(req)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				w := httptest.NewRecorder()
				f.m.ServeHTTP(w, httptest.NewRequest("POST", "/v1/platform/controlled-http/http-items", bytes.NewReader(b)).WithContext(ctx))
				result <- w
			}()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("HTTP did not start")
			}
			f.m.mu.Lock()
			calls := f.m.platformCalls.Pending(func(call *platformCall) bool { return call.platformID == c.ID })
			leases := len(f.m.oauthLeases)
			f.m.mu.Unlock()
			if len(calls) != 2 || leases != 1 {
				t.Fatal("original query/lease Calls missing", len(calls), leases)
			}
			switch change {
			case "cancel":
				cancel()
			case "timeout":
			case "revoke":
				f.m.mu.Lock()
				f.m.cancelPlatformCallsLocked(func(call *platformCall) bool { return call.platformID == c.ID })
				f.m.mu.Unlock()
			case "version":
				f.m.mu.Lock()
				file, e := f.m.platforms.Load()
				if e != nil {
					t.Fatal(e)
				}
				file.Platforms[0].Version++
				if e = f.m.store.save(f.m.platformsPathForTest(), file, 2<<20); e != nil {
					t.Fatal(e)
				}
				f.m.mu.Unlock()
			case "close":
				go func() { _ = f.m.close() }()
			}
			if change != "version" {
				select {
				case <-canceled:
				case <-time.After(5 * time.Second):
					t.Fatal("HTTP not canceled")
				}
			}
			for _, done := range calls {
				select {
				case <-done:
					t.Fatal("Call finished before transport completion")
				default:
				}
			}
			f.m.mu.Lock()
			leases = len(f.m.oauthLeases)
			f.m.mu.Unlock()
			if leases != 1 {
				t.Fatal("lease released before transport settled")
			}
			close(release)
			released = true
			select {
			case w := <-result:
				if w.Code == 200 || strings.Contains(w.Body.String(), "alice/http") {
					t.Fatal("late HTTP result published", w.Code, w.Body.String())
				}
			case <-time.After(5 * time.Second):
				t.Fatal("HTTP failed to settle")
			}
			for _, done := range calls {
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Fatal("Call not completed")
				}
			}
			f.m.mu.Lock()
			leases = len(f.m.oauthLeases)
			f.m.mu.Unlock()
			if leases != 0 {
				t.Fatal("lease survived completion")
			}
			assertActionCallsSettled(t, f.m)
		})
	}
}

func TestPublicAccountQueryProcessOutputLimit(t *testing.T) {
	f := newPublicQueryFixture(t, nil)
	c := f.cliConnection(t, "alice")
	f.m.config.platformTempRoot, _ = filepath.EvalSymlinks(t.TempDir())
	os.Chmod(f.m.config.platformTempRoot, 0700)
	w := managerHTTP(f.m, "/v1/platform/controlled-cli/cli-items", f.request(c, "overflow"))
	if w.Code == 200 || strings.Contains(w.Body.String(), strings.Repeat("x", 100)) {
		t.Fatal("overflow published", w.Code, w.Body.String())
	}
	files, _ := os.ReadDir(f.m.config.platformTempRoot)
	if len(files) != 0 {
		t.Fatal("overflow left private credentials")
	}
	assertActionCallsSettled(t, f.m)
}

func TestPublicAccountQueryIndependentCandidateCLI(t *testing.T) {
	candidate := os.Getenv("TEAMX_QUERY_CLI")
	if candidate == "" {
		t.Skip("independent author candidate supplied by acceptance.py --queries-only")
	}
	t.Setenv("USER", humanCaller.ID)
	f := newPublicQueryFixture(t, nil)
	cliConnections := []managedPlatform{f.cliConnection(t, "alice"), f.cliConnection(t, "bob")}
	server := browserTestServer(t, f.m)
	defer server.Close()
	f.m.config.endpoint = server.URL
	connections := append([]managedPlatform{f.httpConnection(t)}, cliConnections...)
	for _, c := range connections {
		token, revoke, e := f.m.config.access.issueExecution(executionBinding{ServiceInfo: f.svc.info, Caller: agentCaller(f.members[0].AgentID, f.members[0].MembershipID)})
		if e != nil {
			t.Fatal(e)
		}
		operation, want := "http-items", "alice/http"
		if c.Provider == "controlled-cli" {
			operation, want = "cli-items", c.Validation.Username+"/process"
		}
		cmd := exec.CommandContext(t.Context(), candidate, "platforms", operation, "--platform-id", c.ID, "--platform-version", strconv.FormatUint(c.Version, 10))
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if !privateRoomAccessEnv(key) {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "TEAMX_EXECUTION_TOKEN="+token)
		env := cliToolEnv(server.URL, f.svc, f.members[0])
		for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
			cmd.Env = append(cmd.Env, key+"="+env(key))
		}
		b, e := cmd.CombinedOutput()
		revoke()
		if e != nil || !strings.Contains(string(b), want) {
			t.Fatal(e, string(b), want)
		}
	}
	assertActionCallsSettled(t, f.m)
}
