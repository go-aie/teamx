//go:build integration || e2e

package room

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/gitlaboauth"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// One selected Catalog, the original hosted routing/registration and real
// local HTTP/CLI adapters. The Linux gate adds the deployment SRT checks before
// calling this same scenario; ordinary integration runs need no installed SRT.
func TestPlatformHostedAssemblyIsolation(t *testing.T) {
	testPlatformHostedAssembly(t, nil)
}

func TestPlatformHostedDesktopAuthorizationRefused(t *testing.T) {
	// Gmail is deliberately compiled into this supplementary candidate, while
	// the actual deployed three-platform candidate continues to omit it.
	m, _, req, _ := nativeFixture(t)
	m.config.hostTools.restricted = true
	w := managerHTTP(m, "/v1/platforms/connect/start", req)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "Desktop authorization requires a personal local TeamX service") {
		t.Fatal("shared Desktop authorization admitted", w.Code, w.Body.String())
	}
	if len(m.nativeConnects) != 0 || m.platformCalls.Len() != 0 || len(mustSnapshot(t, m).OAuthCredentials) != 0 {
		t.Fatal("refused authorization acquired native work or credentials")
	}
}

func testPlatformHostedAssembly(t *testing.T, configure func(*spaceServer, string), observe ...func(*SpaceRuntime, *SpaceRuntime)) {
	t.Helper()
	home, binRoot := t.TempDir(), t.TempDir()
	home, _ = filepath.EvalSymlinks(home)
	binRoot, _ = filepath.EvalSymlinks(binRoot)
	bin, native := roomSetupFixture(t, "ok")
	script, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	// The existing native fixture honors the CLI's real per-Space storage
	// contract. Record the observed execution context inside that private root.
	script = []byte(strings.Replace(string(script), "base = os.path.dirname(os.path.realpath(sys.argv[0]))", `base = os.environ.get('LARKSUITE_CLI_CONFIG_DIR', os.path.dirname(os.path.realpath(sys.argv[0])))
for name, body in [('mode','ok'), ('profiles.json','[]'), ('auth-release','yes')]:
    if not os.path.exists(base+'/'+name):
        with open(base+'/'+name,'w') as f: f.write(body)
with open(base+'/observed.json','w') as f:
    json.dump({'program':os.path.realpath(sys.argv[0]),'config':base,'home':os.environ.get('HOME'),'tmp':os.environ.get('TMPDIR'),'private_env':os.environ.get('TEAMX_M32L_PRIVATE')},f)`, 1))
	bin = filepath.Join(binRoot, "lark-cli")
	script = []byte(strings.Replace(string(script), `if args == ["--version"]:`, `if args[:2] == ['im','+chat-list']:
    print(json.dumps({'ok':True,'identity':'user','data':{'chats':[{'chat_id':'oc_group','chat_mode':'group','name':'Private group'}],'has_more':False,'page_token':''}}))
elif args == ["--version"]:`, 1))
	if err := os.WriteFile(bin, script, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEAMX_M32L_PRIVATE", "must-not-reach-platform-process")
	// A saved Space profile cannot replace this physical deployment executable.
	t.Setenv("TEAMX_LARK_BIN", bin)
	var reads atomic.Int32
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := "201"
		if strings.Contains(r.Header.Get("Authorization"), "202") {
			user = "202"
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth/token":
			_ = r.ParseForm()
			if r.Form.Get("code") == "bob" {
				user = "202"
			}
			fmt.Fprintf(w, `{"access_token":"access-%s","refresh_token":"refresh-%s","token_type":"bearer","expires_in":600}`, user, user)
		case "/oauth/token/info":
			fmt.Fprintf(w, `{"resource_owner_id":%s,"scope":["api"],"application":{"uid":"managed-client"}}`, user)
		case "/api/v4/user":
			fmt.Fprintf(w, `{"id":%s,"username":"user%s"}`, user, user)
		case "/api/v4/projects":
			reads.Add(1)
			if r.Header.Get("Authorization") != "Bearer access-"+user {
				w.WriteHeader(401)
				return
			}
			fmt.Fprintf(w, `[{"id":%s,"name":"Private","path_with_namespace":"user%s/project"}]`, user, user)
		case "/api/v4/todos":
			if r.Header.Get("Authorization") != "Bearer access-"+user {
				w.WriteHeader(401)
				return
			}
			w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer remote.Close()
	s := hostedGitLabServer(t, home)
	s.assembly.config.hostTools.restricted = true
	s.assembly.config.platformBinDir = binRoot
	if configure != nil {
		configure(s, home)
	}
	admin, err := readAdminToken(adminTokenPath(s.access.config))
	if err != nil {
		t.Fatal(err)
	}
	app := gitlaboauth.Application{OAuthApplication: registry.OAuthApplication{ID: strings.Repeat("d", 32), Source: gitlaboauth.ServiceSource, Origin: remote.URL, OwnerID: 999, ClientID: "managed-client", RedirectURI: "https://teamx.example" + gitlabCallbackPath, Scopes: []string{"api"}}, Name: "Controlled local GitLab", Secret: "deployment-only-secret", Status: "active"}
	if w := hostedRequest(s, "/v1/deployment/gitlab-applications", map[string]any{"application": app, "version": 0}, nil, admin); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	type owner struct {
		cookie       *http.Cookie
		user         userSubject
		space        string
		r            *SpaceRuntime
		svc          *service
		member       MemberState
		gitlab, lark managedPlatform
		token        string
		nativeUser   string
	}
	owners := make([]owner, 2)
	for i, name := range []string{"alice", "bob"} {
		o := &owners[i]
		o.nativeUser = strconv.Itoa(201 + i)
		o.cookie, o.user, o.space = hostedLogin(t, s, name)
		m := hostedGitLabReady(t, s, o.space, o.cookie)
		o.r = waitSpaceState(t, s, o.space, "ready")
		o.svc = waitSpaceAssistant(t, o.r)
		snap, e := o.svc.store.LoadRoom()
		if e != nil || len(snap.Members) != 1 {
			t.Fatal("assistant", e)
		}
		o.member = snap.Members[0]
		m.mu.Lock()
		m.platformHTTP = remote.Client().Transport
		m.mu.Unlock()
		req := gitlabAuthRequest{ServiceEpoch: m.epoch, Caller: Caller{Kind: "human", ID: o.user.UserID}, ApplicationID: app.ID, Origin: app.Origin, Name: name, Scopes: []string{"api"}}
		var auth gitlabAuthView
		w := hostedRequest(s, spaceRoute(o.space)+gitlabCookiePath+"login", req, o.cookie, "")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &auth) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		jump, _ := url.Parse(auth.URL)
		callback := func(cookie *http.Cookie, path string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", "https://teamx.example"+path+"?"+url.Values{"state": {jump.Query().Get("state")}, "code": {name}}.Encode(), nil)
			r.RemoteAddr = "127.0.0.1:1234"
			r.AddCookie(cookie)
			r.AddCookie(w.Result().Cookies()[0])
			out := httptest.NewRecorder()
			s.ServeHTTP(out, r)
			return out
		}
		if i == 1 && callback(owners[0].cookie, gitlabCallbackPath).Code != 403 {
			t.Fatal("foreign callback accepted")
		}
		if callback(o.cookie, spaceRoute(o.space)+gitlabCallbackPath).Code != 404 {
			t.Fatal("scoped callback accepted")
		}
		if result := callback(o.cookie, gitlabCallbackPath); result.Code != 303 || result.Header().Get("Location") != spaceRoute(o.space)+gitlabCompletePath {
			t.Fatal("callback routing", result.Code, result.Body.String())
		}
		file := mustSnapshot(t, m)
		if len(file.Platforms) != 1 || len(file.OAuthCredentials) != 1 || file.OAuthCredentials[0].AccessToken != "access-"+strconv.Itoa(201+i) {
			t.Fatal("wrong grant owner")
		}
		o.gitlab = managedPlatform{Platform: file.Platforms[0].Platform}
		// Native Feishu discovery and authorization use the selected runtime's
		// Space-private storage, never the baseline beside the executable.
		caller := Caller{Author: Author{Kind: "human", ID: o.user.UserID}}
		fields := map[string]any{"service_epoch": m.epoch, "caller": caller, "brand": "feishu"}
		w = hostedRequest(s, spaceRoute(o.space)+"/v1/platforms/lark/discover", fields, o.cookie, "")
		var discovery lark.Discovery
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &discovery) != nil || !discovery.ManagedStorage || len(discovery.Profiles) != 0 {
			t.Fatal("private discovery", w.Code, w.Body.String())
		}
		id, _ := newOpaqueID()
		posted, e := o.svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: o.svc.info.RoomIdentity, Caller: caller, ClientMessageID: id, Text: "Connect Feishu for this Space"})
		if e != nil {
			t.Fatal(e)
		}
		connect := platformConnectRequest{ServiceInfo: o.svc.info, Caller: agentCaller(o.member.AgentID, o.member.MembershipID), OperationID: id, SourceSeq: posted.Seq, Input: &platformConnectInput{Provider: "lark", Name: name + " Feishu"}}
		o.token, _, e = m.config.access.issueExecution(executionBinding{ServiceInfo: o.svc.info, Caller: connect.Caller})
		if e != nil {
			t.Fatal(e)
		}
		w = hostedRequest(s, spaceRoute(o.space)+"/v1/platforms/connect/start", connect, nil, o.token)
		var op platformConnectOperation
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &op) != nil {
			t.Fatal("connect", w.Code, w.Body.String())
		}
		deadline := time.Now().Add(15 * time.Second)
		for !connectTerminal(op.Status) && time.Now().Before(deadline) {
			connect.Input = nil
			connect.SourceSeq = 0
			w = hostedRequest(s, spaceRoute(o.space)+"/v1/platforms/connect/status", connect, nil, o.token)
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &op) != nil {
				t.Fatal("status", w.Code, w.Body.String())
			}
			time.Sleep(10 * time.Millisecond)
		}
		if op.Status != "completed" || op.Connection.Status != "connected" {
			t.Fatal("Feishu connection", op.Status, op.ErrorCode)
		}
		file = mustSnapshot(t, m)
		for _, c := range file.Platforms {
			if c.Provider == "lark" {
				o.lark = managedPlatform{Platform: c.Platform}
			}
		}
		if o.lark.ID == "" {
			t.Fatal("missing Feishu account")
		}
	}
	a, b := &owners[0], &owners[1]
	for _, check := range observe {
		check(a.r, b.r)
	}
	if a.r.manager.platformCatalog != b.r.manager.platformCatalog || a.r.manager == b.r.manager || a.r.manager.config.platformTempRoot == b.r.manager.config.platformTempRoot || a.r.manager.config.platformTempRoot != filepath.Join(a.r.roots.Home, "platform-tmp") {
		t.Fatal("Catalog or Space binding")
	}
	if _, err := larkReaderForTest(b.r.manager, *a.lark.CLIProfile); err == nil {
		t.Fatal("foreign private CLI profile accepted")
	}
	for _, o := range owners {
		caller := Caller{Author: Author{Kind: "human", ID: o.user.UserID}}
		for _, q := range []struct {
			path  string
			c     managedPlatform
			extra map[string]any
			want  string
		}{
			{"/v1/platform/gitlab/projects", o.gitlab, nil, "user" + o.nativeUser + "/project"},
			{"/v1/platform/lark/chats", o.lark, map[string]any{"type": "group"}, "oc_group"},
		} {
			fields := map[string]any{"service_epoch": o.r.manager.epoch, "room_id": o.svc.info.RoomID, "room_instance": o.svc.info.RoomInstance, "caller": caller, "platform_id": q.c.ID, "platform_version": q.c.Version}
			for k, v := range q.extra {
				fields[k] = v
			}
			w := hostedRequest(s, spaceRoute(o.space)+q.path, fields, o.cookie, "")
			if w.Code != 200 || !strings.Contains(w.Body.String(), q.want) {
				t.Fatal("query", q.path, w.Code, w.Body.String())
			}
		}
		if w := hostedRequest(s, "/v1/deployment/gitlab-applications", nil, o.cookie, ""); w.Code != 403 {
			t.Fatal("user acquired deployment authority", w.Code)
		}
		if w := hostedRequest(s, spaceRoute(o.space)+"/v1/deployment/gitlab-applications", nil, nil, o.token); w.Code == 200 {
			t.Fatal("execution acquired deployment authority")
		}
		// Repository Workspace creation remains unavailable on a shared host,
		// even though the Scion source and its native shape are compiled in.
		opID, _ := newOpaqueID()
		workspace := workspaceApplyRequest{ServiceEpoch: o.r.manager.epoch, RoomIdentity: o.svc.info.RoomIdentity, Caller: caller, OperationID: opID, ExpectedVersion: 1, Target: workspaceConfig{Repository: &workspaceRepository{}}}
		w := hostedRequest(s, spaceRoute(o.space)+"/v1/workspace/apply", workspace, o.cookie, "")
		if w.Code != 400 || !strings.Contains(w.Body.String(), "managed_repository is not available") {
			t.Fatal("shared repository capability opened", w.Code, w.Body.String())
		}
		q := url.Values{"service_epoch": {o.r.manager.epoch}, "room_id": {o.svc.info.RoomID}, "room_instance": {o.svc.info.RoomInstance}, "caller_id": {o.user.UserID}}
		w = hostedRequest(s, spaceRoute(o.space)+"/v1/workspace?"+q.Encode(), nil, o.cookie, "")
		var workspaceView workspaceResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &workspaceView) != nil || workspaceView.ManagedRepositories || len(workspaceView.WorkspaceOffers) != 0 || workspaceView.ScionWorkspaceOffer != nil {
			t.Fatal("shared source offer", w.Code, w.Body.String())
		}
		cfg := gitlab.DefaultNotificationConfig(o.gitlab.ID)
		cfg.Target = notification.Target{Mode: "inbox", AgentID: o.member.AgentID, MembershipID: o.member.MembershipID}
		settings := map[string]any{"service_epoch": o.r.manager.epoch, "room_id": o.svc.info.RoomID, "room_instance": o.svc.info.RoomInstance, "caller": caller, "version": uint64(0), "config": cfg}
		w = hostedRequest(s, spaceRoute(o.space)+"/v1/platform/gitlab/notifications/configure", settings, o.cookie, "")
		var view gitlabNotificationView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil || len(view.Errors) != 0 {
			t.Fatal("selected notification settings", w.Code, w.Body.String())
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			m := o.r.manager
			m.mu.Lock()
			state, ok := m.todosSubscriptionLocked(notification.Key{Owner: o.svc.info.RoomIdentity, Source: gitlab.TodosSourceID, SubscriptionID: view.Todos.SubscriptionID})
			m.mu.Unlock()
			if ok && !state.LastFull.IsZero() {
				if strconv.FormatInt(state.Binding.UserID, 10) != o.nativeUser || state.RoomIdentity != o.svc.info.RoomIdentity {
					t.Fatal("notification crossed account/Space")
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("notification did not read through selected account", ok, state.ErrorCode)
			}
			time.Sleep(10 * time.Millisecond)
		}
		cfg = view.Config
		cfg.Enabled = false
		settings["config"] = cfg
		settings["version"] = view.Version
		if w = hostedRequest(s, spaceRoute(o.space)+"/v1/platform/gitlab/notifications/configure", settings, o.cookie, ""); w.Code != 200 {
			t.Fatal("pause selected notification", w.Code, w.Body.String())
		}
		assertActionCallsSettled(t, o.r.manager)
	}
	before := reads.Load()
	bad := map[string]any{"service_epoch": b.r.manager.epoch, "room_id": b.svc.info.RoomID, "room_instance": b.svc.info.RoomInstance, "caller": Caller{Kind: "human", ID: b.user.UserID}, "platform_id": a.gitlab.ID, "platform_version": a.gitlab.Version}
	if w := hostedRequest(s, spaceRoute(b.space)+"/v1/platform/gitlab/projects", bad, b.cookie, ""); w.Code == 200 {
		t.Fatal("foreign account accepted")
	}
	if w := hostedRequest(s, spaceRoute(b.space)+"/v1/rooms", nil, a.cookie, ""); w.Code != 403 {
		t.Fatal("foreign browser accepted", w.Code)
	}
	query := platformMemberRequest{ServiceInfo: b.svc.info, Caller: agentCaller(b.member.AgentID, b.member.MembershipID), Input: &platformMemberInput{PlatformID: b.gitlab.ID, PlatformVersion: b.gitlab.Version}}
	if w := hostedRequest(s, spaceRoute(b.space)+"/v1/platforms/projects", query, nil, a.token); w.Code != 401 {
		t.Fatal("foreign execution token accepted", w.Code)
	}
	if reads.Load() != before {
		t.Fatal("rejected request started native HTTP")
	}
	baseline, err := os.ReadFile(filepath.Join(native, "profiles.json"))
	if err != nil || !strings.Contains(string(baseline), "cli_baseline") {
		t.Fatal("native profile touched", err)
	}
	for _, o := range owners {
		root := filepath.Join(o.r.roots.Home, "platform-cli/lark")
		count := 0
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.Name() != "observed.json" {
				return nil
			}
			data, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			var observed map[string]any
			if e = json.Unmarshal(data, &observed); e != nil {
				return e
			}
			if observed["program"] != bin || observed["private_env"] != nil || !strings.HasPrefix(observed["config"].(string), root+string(os.PathSeparator)) {
				t.Error("wrong native execution context", string(data))
			}
			count++
			return nil
		})
		if err != nil || count == 0 {
			t.Fatal("missing private process observation", err)
		}
	}
	// Use the actual selected candidate CLI against the original internal origin.
	// The isolated Linux container owns this listener and publishes no host port.
	if candidate := os.Getenv("TEAMX_HOSTED_CLI"); candidate != "" {
		server := httptest.NewUnstartedServer(s)
		server.Listener.Close()
		server.Listener, err = net.Listen("tcp4", strings.TrimPrefix(s.access.internal, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		server.Start()
		defer server.Close()
		for _, o := range owners {
			for _, q := range []struct {
				command string
				c       managedPlatform
				want    string
			}{{"projects", o.gitlab, "user" + o.nativeUser + "/project"}, {"chats", o.lark, "oc_group"}} {
				cmd := exec.CommandContext(t.Context(), candidate, "platforms", q.command, "--platform-id", q.c.ID, "--platform-version", strconv.FormatUint(q.c.Version, 10))
				cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "TEAMX_EXECUTION_TOKEN=" + o.token}
				env := cliToolEnv(server.URL+spaceRoute(o.space), o.svc, o.member)
				for _, k := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
					cmd.Env = append(cmd.Env, k+"="+env(k))
				}
				out, e := cmd.CombinedOutput()
				if e != nil || !strings.Contains(string(out), q.want) {
					t.Fatal("candidate CLI", e, string(out))
				}
			}
		}
	}
	old := a.r
	record := spaceRecordForTest(t, s, a.space)
	if w := hostedRequest(s, "/v1/spaces/"+a.space+"/archive", spaceChangeInput{ExpectedVersion: record.Version}, a.cookie, ""); w.Code != 202 {
		t.Fatal("archive", w.Code, w.Body.String())
	}
	record = waitSpaceArchived(t, s, a.space)
	if old.State() != "stopped" || b.r.State() != "ready" {
		t.Fatal("archive settlement affected another Space")
	}
	if w := hostedRequest(s, "/v1/spaces/"+a.space+"/restore", spaceChangeInput{ExpectedVersion: record.Version}, a.cookie, ""); w.Code != 202 {
		t.Fatal("restore", w.Code, w.Body.String())
	}
	fresh := waitSpaceState(t, s, a.space, "ready")
	if fresh == old || fresh.manager == old.manager || fresh.RuntimeEpoch == old.RuntimeEpoch || fresh.OwnerUserID != old.OwnerUserID {
		t.Fatal("restore reused stopped runtime")
	}
	if w := hostedRequest(s, spaceRoute(a.space)+"/v1/platforms/projects", query, nil, a.token); w.Code != 401 {
		t.Fatal("old execution credential survived restore", w.Code)
	}
	fresh.manager.mu.Lock()
	fresh.manager.platformHTTP = remote.Client().Transport
	fresh.manager.mu.Unlock()
	fields := map[string]any{"room_id": a.svc.info.RoomID, "room_instance": a.svc.info.RoomInstance, "service_epoch": fresh.manager.epoch, "caller": Caller{Kind: "human", ID: a.user.UserID}, "platform_id": a.gitlab.ID, "platform_version": a.gitlab.Version}
	deadline := time.Now().Add(10 * time.Second)
	for {
		w := hostedRequest(s, spaceRoute(a.space)+"/v1/platform/gitlab/projects", fields, a.cookie, "")
		if w.Code == 409 && strings.Contains(w.Body.String(), `"code":"busy"`) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), "user201/project") {
			t.Fatal("restored private grant", w.Code, w.Body.String())
		}
		break
	}
	if output := os.Getenv("TEAMX_HOSTED_OUTPUT"); output != "" {
		rows := []any{}
		for i, o := range owners {
			r := o.r
			if i == 0 {
				r = fresh
			}
			m := r.manager
			m.mu.Lock()
			states := m.notifications.StatesLocked(o.svc.info.RoomIdentity)
			metadata := []notification.Metadata{}
			for _, state := range states {
				metadata = append(metadata, state.Metadata())
			}
			m.mu.Unlock()
			data, e := os.ReadFile(m.gitlabNotificationPath(o.svc.info.RoomIdentity))
			if e != nil {
				t.Fatal(e)
			}
			rows = append(rows, map[string]any{"scope": r.SpaceContext, "home": r.roots.Home, "temporary_root": m.config.platformTempRoot, "expected_native_subject": o.nativeUser, "sources": metadata, "saved_settings": json.RawMessage(data)})
		}
		data, e := json.MarshalIndent(map[string]any{"status": "passed", "spaces": rows, "callback_wrong_owner_rejected": true, "cross_space_requests_rejected": true, "workspace_offers_refused": true, "reopened_new_runtime": true}, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(output, "assembly.json"), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
