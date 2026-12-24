package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

func workerTestAccess(dir string, s link.Scope) *serverAccess {
	record := SpaceRecord{ID: s.Space, OwnerUserID: s.Account, Status: "active", Roots: spaceRoots{Data: dir}}
	return &serverAccess{space: SpaceContext{s.Space, s.Account, "epoch"}, identity: &personalRegistration{User: User{ID: s.Account, Status: "active", AuthVersion: 1}, Space: record}}
}

func (r *workerRouter) serveDevice(out http.ResponseWriter, req *http.Request) {
	r.serveDeviceAt(out, req, r.origin)
}

func TestPrivateWorkerRouting(t *testing.T) {
	home := t.TempDir()
	keyA, keyB := rand.Text(), rand.Text()
	idA, idB := link.Fingerprint(keyA), link.Fingerprint(keyB)
	var expires time.Time
	for round := range 2 {
		s := hostedFixture(t, home)
		s.assembly.config.unifiedInputs = true
		s.assembly.factories.service = newConfiguredService
		s.access.proxies[netip.MustParseAddr("127.0.0.1")] = true
		if err := s.initWorkers(s.directory.Spaces); err != nil {
			t.Fatal(err)
		}
		for _, record := range append([]SpaceRecord(nil), s.directory.Spaces...) {
			s.start(record, nil, spaceAddress("127.0.0.1:8088"))
		}
		// Terminate TLS at the trusted proxy and pass the canonical Host to
		// the main handler. Device authentication must work without a cookie.
		ts := httptest.NewTLSServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			req.TLS = nil
			req.Host = "teamx.example"
			req.Header.Set("X-Forwarded-Proto", "https")
			s.ServeHTTP(out, req)
		}))
		t.Cleanup(ts.Close)
		cookies := map[string]*http.Cookie{}
		login := func(account string) (*spaceWorkers, userSubject, link.Scope) {
			cookie, subject, space := hostedLogin(t, s, account)
			cookies[account] = cookie
			if round == 0 {
				waitSpaceState(t, s, space, "setup_required")
				body := setupModelInput{RequestID: "worker-model", ExpectedVersion: 1, ModelParameters: modelTestEntry("worker-model").ModelParameters, APIKey: "fixture-key"}
				if res := hostedRequest(s, spaceRoute(space)+"/v1/setup/model", body, cookie, ""); res.Code != 202 {
					t.Fatal(res.Code, res.Body.String())
				}
			}
			runtime := waitSpaceState(t, s, space, "ready")
			if runtime.manager.workers != runtime.privateWorkers || personalCodex(runtime.config.access) || runtime.privateWorkers == nil {
				t.Fatal("incorrect private Worker assembly")
			}
			return runtime.privateWorkers, subject, link.Scope{Account: subject.UserID, Space: space, PerCollaboration: true, Execution: true}
		}
		a, alice, sa := login("alice")
		b, bob, sb := login("bob")
		if round == 0 {
			readOnly := sa
			readOnly.Execution = false
			if a.grant(alice, idA, readOnly) == nil {
				t.Fatal("read-only scope accepted for execution")
			}
			if err := a.grant(alice, idA, sa); err != nil {
				t.Fatal(err)
			}
			if err := b.grant(bob, idB, sb); err != nil {
				t.Fatal(err)
			}
			expires = a.get(idA).Status().Expires
		}
		if a.get(idB) != nil || b.get(idA) != nil || a.get(idA) == nil || b.get(idB) == nil || !expires.Equal(a.get(idA).Status().Expires) {
			t.Fatal("incorrect restored grant")
		}
		path := spaceRoute(sb.Space) + "/v1/collaboration/workers"
		list := hostedRequest(s, path, nil, cookies["bob"], "")
		if list.Code != 200 || !bytes.Contains(list.Body.Bytes(), []byte(idB)) || bytes.Contains(list.Body.Bytes(), []byte(idA)) || hostedRequest(s, spaceRoute(sa.Space)+"/v1/collaboration/workers", nil, cookies["bob"], "").Code == 200 {
			t.Fatal("private list", list.Code)
		}
		q := workerRequest{ServiceInfo: ServiceInfo{ServiceEpoch: waitSpaceState(t, s, sb.Space, "ready").manager.epoch}, Caller: Caller{Kind: "human", ID: bob.UserID}, Device: idA, Action: "rename", Name: "Studio"}
		if hostedRequest(s, path, q, cookies["bob"], "").Code == 200 {
			t.Fatal("cross-space rename")
		}
		q.Device = idB
		if res := hostedRequest(s, path, q, cookies["bob"], ""); res.Code != 200 || b.get(idB).Status().Name != "Studio" {
			t.Fatal("own rename", res.Code, res.Body.String())
		}
		if b.grant(bob, idA, sb) == nil || a.revoke(bob, idA) == nil || b.revoke(bob, idA) == nil || b.grant(bob, link.Fingerprint(rand.Text()), sa) == nil {
			t.Fatal("cross-owner access")
		}
		reject := func(key string, scope link.Scope, want int) {
			body, _ := json.Marshal(link.Request{Session: rand.Text(), Hello: &link.Hello{Scope: scope}})
			req, _ := http.NewRequest("POST", ts.URL+link.Prefix+"connect", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+key)
			res, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != want {
				t.Fatal("unexpected status", res.StatusCode)
			}
		}
		reject(keyA, sb, 401)
		wrong := sb
		wrong.Repository = "other"
		reject(keyB, wrong, 401)
		stopB := connectControlledExecutor(t, ts, b.get(idB), keyB, rand.Text(), sb, 1, func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
			if j.Binding.UserID != bob.UserID || j.Binding.SpaceID != sb.Space || j.Member == "" {
				return agent.TurnResult{}, ErrIdentity
			}
			page, err := send(ctx, link.Event{Kind: "page", Call: j.Call})
			if err != nil || page.Page == nil {
				return agent.TurnResult{}, ErrIdentity
			}
			for _, event := range []link.Event{
				{Kind: "proof", Call: j.Call, Body: page.Page.Body},
				{Kind: "cli", Call: "reply", Args: []string{"send"}, Input: `{"text":"bob only"}`},
			} {
				if reply, err := send(ctx, event); err != nil || reply.Failure != "" {
					return agent.TurnResult{}, ErrIdentity
				}
			}
			return agent.TurnResult{StopReason: "end_turn"}, nil
		})
		if round == 0 {
			stopA := connectControlled(t, ts, a.get(idA), keyA, sa, 1)
			// Same host name, different accounts and Spaces. Attempt the
			// cross-user selection while both devices are still live.
			var bobRoom roomSummary
			for _, u := range []struct {
				login, own, peer string
				scope            link.Scope
			}{
				{"alice", idA, idB, sa}, {"bob", idB, idA, sb},
			} {
				base := spaceRoute(u.scope.Space)
				m := waitSpaceState(t, s, u.scope.Space, "ready").manager
				req := roomCreateRequest{ServiceEpoch: m.epoch, Caller: Caller{Kind: "human", ID: u.scope.Account}, roomSelection: directSelection("private-dm")}
				req.MemberDevice = u.peer
				if res := hostedRequest(s, base+"/v1/rooms/create", req, cookies[u.login], ""); res.Code != 403 {
					t.Fatal("peer device selection", res.Code, res.Body.String())
				}
				req.MemberDevice = u.own
				if res := hostedRequest(s, base+"/v1/rooms/create", req, cookies[u.login], ""); res.Code != 200 {
					t.Fatal("own device selection", res.Code, res.Body.String())
				} else if u.login == "bob" && json.Unmarshal(res.Body.Bytes(), &bobRoom) != nil {
					t.Fatal("invalid private Room")
				}
			}
			if err := a.revoke(alice, idA); err != nil {
				t.Fatal(err)
			}
			stopA()
			m := waitSpaceState(t, s, sb.Space, "ready").manager
			svc := openRoomOK(t, m, bobRoom, "bob-open")
			_, state := readManagedRoom(t, m, bobRoom)
			member := state.Members[0]
			dm := remoteDM{m, svc, b.get(idB), MemberIdentity{RoomIdentity: bobRoom.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}}
			start := time.Now()
			sent, err := svc.postMessage(t.Context(), PostMessage{RoomIdentity: bobRoom.RoomIdentity, Caller: q.Caller, ClientMessageID: rand.Text(), Text: "private"})
			if err != nil {
				t.Fatal(err)
			}
			dm.check(t, start, sent, "bob only", 5*time.Second)
		}
		reject(keyA, sa, 401)
		if a.get(idA).Status().Authorized || !b.get(idB).Status().Online {
			t.Fatal("revocation lost or leaked")
		}
		stopB()
		if err := s.closeWithTimeout(); err != nil {
			t.Fatal(err)
		}
		reject(keyB, sb, 503)
		reject(rand.Text(), sb, 401)
		if b.revoke(bob, idB) == nil {
			t.Fatal("stopped Space modified a grant")
		}
		ts.Close()
	}
}

func TestWorkerLegacyGrantRecovery(t *testing.T) {
	dir := t.TempDir()
	scope := link.Scope{Account: "owner", Space: "personal", Repository: "repo", Execution: true}
	access := workerTestAccess(dir, scope)
	id := link.Fingerprint(rand.Text())
	other := link.Fingerprint(rand.Text())
	path := filepath.Join(dir, "worker-grant.json")
	expires := time.Now().Add(-time.Hour).UTC()
	data, _ := json.Marshal(map[string]any{"Scope": scope, "Device": id, "Expires": expires, "Pending": "op", "Claimed": true})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	open := func(allow string) *spaceWorkers {
		r, err := newWorkerRouter([]SpaceRecord{access.identity.Space})
		if err != nil {
			t.Fatal(err)
		}
		r.legacySpace, r.repo, r.allow = scope.Space, scope.Repository, allow
		w, err := r.attach(access, dir)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := open(other)
	private := link.Fingerprint(rand.Text())
	if err := w.grant(access.subject(), private, scope); err != nil {
		t.Fatal(err)
	}
	if err := w.revoke(access.subject(), private); err != nil {
		t.Fatal(err)
	}
	if w.get(id) != nil {
		t.Fatal("removed grant still routed")
	}
	if err := w.revoke(access.subject(), other); err != nil {
		t.Fatal(err)
	}
	if err := w.detach(t.Context()); err != nil {
		t.Fatal(err)
	}
	w = open(private + "," + other + "," + id)
	if w.get(private).Status().Authorized {
		t.Fatal("allow-list resurrected private grant")
	}
	status := w.get(id).Status()
	if status.Authorized || !status.Expires.Equal(expires) || !status.Pending("op") || w.get(other).Status().Authorized {
		t.Fatal("legacy grant renewed or pending claim lost")
	}
	if err := w.detach(t.Context()); err != nil {
		t.Fatal(err)
	}
	foreign := scope
	foreign.Account, foreign.Space = "someone", "else"
	second := workerTestAccess(t.TempDir(), foreign).identity.Space
	p, err := server.Open(filepath.Join(second.Roots.Data, "worker-private-"+id+".json"), foreign)
	if err != nil || p.Allow(id) != nil {
		t.Fatal("seed duplicate", err)
	}
	if _, err := newWorkerRouter([]SpaceRecord{access.identity.Space, second}); !errors.Is(err, ErrIdentity) {
		t.Fatal("duplicate ownership accepted", err)
	}
	second.OwnerUserID = scope.Account
	if _, err := newWorkerRouter([]SpaceRecord{second}); !errors.Is(err, ErrIdentity) {
		t.Fatal("mismatched owner accepted", err)
	}
}

func TestWorkerMainOrigin(t *testing.T) {
	const local = "http://127.0.0.1:8088"
	a := &serverAccess{internal: local, public: local, activeMode: accessLAN, lanHosts: []string{"192.168.1.5"}, proxies: map[netip.Addr]bool{}}
	s := &spaceServer{access: a}
	if err := s.initWorkers(nil); err != nil {
		t.Fatal(err)
	}
	m := &roomManager{workers: &spaceWorkers{access: a}}
	check := func(host, peer, forwarded string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "http://"+host+link.Prefix+"connect", nil)
		req.RemoteAddr = peer + ":1234"
		if forwarded != "" {
			req.Header.Set("X-Forwarded-Proto", forwarded)
		}
		if origin, ok := m.workerManagementOrigin(req); a.activeMode == accessLAN && (ok != (want == 401) || ok && origin != "http://"+host) {
			t.Fatal("LAN device management", host, peer)
		}
		out := httptest.NewRecorder()
		s.ServeHTTP(out, req)
		// An admitted transport must still present a valid device credential.
		if out.Code != want {
			t.Fatalf("%s %s %s: %d, want %d", host, peer, forwarded, out.Code, want)
		}
	}
	check("127.0.0.1:8088", "127.0.0.1", "", 401)
	check("127.0.0.1:8088", "192.168.1.6", "", 403)
	check("192.168.1.5:8088", "192.168.1.6", "", 401)
	check("192.168.1.5:8088", "203.0.113.1", "", 403)
	check("192.168.1.5:8088", "192.168.1.6", "https", 403)
	check("192.168.1.5:9999", "192.168.1.6", "", 403)
	check("192.168.1.7:8088", "192.168.1.6", "", 403)
	a.activeMode = accessLocal
	check("192.168.1.5:8088", "192.168.1.6", "", 403)
	a.activeMode, a.public = accessProxy, "https://teamx.example"
	a.proxies[netip.MustParseAddr("127.0.0.1")] = true
	if err := s.initWorkers(nil); err != nil {
		t.Fatal(err)
	}
	check("teamx.example", "127.0.0.1", "https", 401)
	for name, value := range map[string]string{"Origin": a.public, "Cookie": "session=browser"} {
		req := httptest.NewRequest("POST", a.public+link.Prefix+"pair", nil)
		req.Header.Set(name, value)
		out := httptest.NewRecorder()
		s.ServeHTTP(out, req)
		if out.Code != http.StatusForbidden {
			t.Fatalf("device pairing accepted browser header %s: %d", name, out.Code)
		}
	}
	check("teamx.example", "192.168.1.6", "https", 403)
	check("wrong.example", "127.0.0.1", "https", 403)
	check("teamx.example", "127.0.0.1", "", 403)
	check("127.0.0.1:8088", "127.0.0.1", "", 403)
}

func TestWorkerReconnectAfterSpaceRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		scope := link.Scope{Account: "owner", Space: "personal", Repository: "repo", Execution: true}
		access := workerTestAccess(dir, scope)
		r, err := newWorkerRouter(nil)
		if err != nil {
			t.Fatal(err)
		}
		w, err := r.attach(access, dir)
		if err != nil {
			t.Fatal(err)
		}
		key := rand.Text()
		id := link.Fingerprint(key)
		if err := w.grant(access.subject(), id, scope); err != nil {
			t.Fatal(err)
		}
		// The connector keeps polling while the simulated server is replaced.
		var current atomic.Pointer[workerRouter]
		current.Store(r)
		probes := 0
		c := link.Connector{Key: key, Session: rand.Text(), Origin: "https://teamx.example",
			Hello: link.Hello{Protocol: link.Protocol, Scope: scope, MaxWorkers: 4, OS: "linux", Arch: "amd64", Host: "user@host", Adapter: "codex/v1", Capability: link.Execute},
			Probe: func(context.Context, link.State) link.Report {
				probes++
				return link.Report{Agent: "codex", Version: "1"}
			},
			Client: &http.Client{Transport: workspaceHTTPFunc(func(req *http.Request) (*http.Response, error) {
				defer req.Body.Close()
				out := httptest.NewRecorder()
				current.Load().serveDevice(out, req)
				return out.Result(), nil
			})},
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- c.Run(ctx) }()
		synctest.Wait()
		before := w.get(id).Status()
		if before.Capacity != 4 {
			t.Fatal(before)
		}
		if err := w.detach(ctx); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		// A restarted server knows the grant before its Space is ready.
		r, err = newWorkerRouter([]SpaceRecord{access.identity.Space})
		if err != nil {
			t.Fatal(err)
		}
		current.Store(r)
		binding := make(chan link.BindingState, 1)
		go func() {
			result, _ := c.Pair(ctx, link.PairRequest{Action: "binding", ID: id}, key)
			binding <- result.Binding
		}()
		time.Sleep(4 * time.Minute)
		w, err = r.attach(access, dir)
		if err != nil {
			t.Fatal(err)
		}
		defer w.detach(t.Context())
		time.Sleep(9 * time.Second)
		if after := w.get(id).Status(); after.Capacity != 4 || after.Revision != before.Revision || !after.Expires.Equal(before.Expires) || probes != 1 {
			t.Fatal("session did not recover", after, probes)
		}
		if got := <-binding; got != link.BindingActive {
			t.Fatal(got)
		}
		if err := w.revoke(access.subject(), id); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, link.ErrAuthorization) {
			t.Fatal(err)
		}
	})
}
