package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func (r *workerRouter) exchange(q link.PairRequest, key string) (link.PairResult, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exchangeLocked(q, key)
}

func TestWorkerPairing(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	a := workerTestAccess(t.TempDir(), link.Scope{Account: "alice", Space: "private"})
	r, _ := newWorkerRouter(nil)
	w, err := r.attach(a, a.identity.Space.Roots.Data)
	if err != nil {
		t.Fatal(err)
	}
	defer w.detach(t.Context())
	m.workers = w
	caller := Caller{Kind: "human", ID: "alice"}
	q := workerRequest{ServiceInfo: ServiceInfo{ServiceEpoch: m.epoch}, Caller: caller}
	change := func(action string) error { q.Action = action; return m.changeWorker(a.subject(), q) }
	issue := func() link.PairRequest {
		t.Helper()
		before := time.Now()
		if err := change("create"); err != nil {
			t.Fatal(err)
		}
		p := m.workers.pending
		if p.Expires.Before(before.Add(5*time.Minute)) || p.Expires.After(time.Now().Add(5*time.Minute)) {
			t.Fatal("pairing must expire five minutes after creation")
		}
		q.ID = p.ID
		return link.PairRequest{Action: "submit", ID: p.ID, Hello: link.Hello{Protocol: link.Protocol, Scope: p.Scope, Host: "owner@mac", OS: "darwin", Arch: "arm64", MaxWorkers: 1, Adapter: "codex/v1", Capability: link.Execute}}
	}
	key := rand.Text()
	submit := issue()
	bad := submit
	bad.ID = rand.Text()
	if _, ok := r.exchange(bad, key); ok {
		t.Fatal("wrong application")
	}
	preview := link.PairRequest{Action: "preview", ID: q.ID}
	t.Run("LAN pairing page and device preview", func(t *testing.T) {
		const lan = "http://192.168.1.5:8088"
		a.internal, a.activeMode, a.lanHosts = "http://127.0.0.1:8088", accessLAN, []string{"192.168.1.5"}
		a.public, r.origin = a.internal, a.internal
		a.lanHosts = append(a.lanHosts, "fd00::5")
		a.config.Server.AccessMode = accessLAN
		saved := "0.0.0.0:9090"
		a.config.Server.Listen = &saved
		for _, entry := range []string{a.internal, lan} {
			page := httptest.NewRequest("GET", entry+"/v1/collaboration/workers", nil)
			page.RemoteAddr = "127.0.0.1:1234"
			if entry == lan {
				page.RemoteAddr = "192.168.1.6:1234"
			}
			page = page.WithContext(context.WithValue(page.Context(), spaceContextKey{}, authorizedSpace{Subject: a.subject(), SpaceContext: a.space}))
			out := httptest.NewRecorder()
			m.serveWorkers(out, page)
			var view struct {
				ServerVersion string `json:"server_version"`
				Origin        string
				LANOrigin     string   `json:"lan_origin"`
				LANOrigins    []string `json:"lan_origins"`
				Restart       bool     `json:"restart_required"`
				Pending       *workerPair
			}
			if err := json.Unmarshal(out.Body.Bytes(), &view); err != nil || view.ServerVersion != distributionVersion || view.Origin != a.internal || !view.Restart || view.Pending == nil || view.Pending.ID != preview.ID {
				t.Fatalf("pairing page: status %d, origin %q, err %v", out.Code, view.Origin, err)
			}
			if !slices.Equal(view.LANOrigins, []string{lan, "http://[fd00::5]:8088"}) || (entry == lan && view.LANOrigin != lan) || (entry == a.internal && view.LANOrigin != "") {
				t.Fatalf("unexpected LAN choices for %s: %q, default %q", entry, view.LANOrigins, view.LANOrigin)
			}
		}
		body, _ := json.Marshal(preview)
		device := httptest.NewRequest("POST", lan+link.Prefix+"pair", strings.NewReader(string(body)))
		device.RemoteAddr = "192.168.1.7:1234"
		device.Header.Set("Authorization", "Bearer "+key)
		out := httptest.NewRecorder()
		(&spaceServer{access: a, workerRouter: r}).ServeHTTP(out, device)
		var got link.PairResult
		if err := json.Unmarshal(out.Body.Bytes(), &got); err != nil || got.Scope != submit.Hello.Scope || got.Approved || got.Code != "" {
			t.Fatalf("LAN preview: status %d, err %v", out.Code, err)
		}
	})
	r.attempts = 60
	if _, ok := r.exchange(preview, key); ok {
		t.Fatal("rate limit")
	}
	r.window = time.Time{}
	q.Code = "00000000"
	for i := 1; i <= 5; i++ {
		if change("match") == nil || (w.pending == nil) != (i == 5) {
			t.Fatal("wrong code limit", i)
		}
	}
	if _, ok := r.exchange(submit, key); ok {
		t.Fatal("replayed locked application")
	}
	submit = issue()
	w.pending.Expires = time.Now()
	if _, ok := r.exchange(submit, key); ok {
		t.Fatal("accepted expired code")
	}
	submit = issue()
	results := make(chan bool, 2)
	for range 2 {
		go func() { _, ok := r.exchange(submit, key); results <- ok }()
	}
	if <-results == <-results || w.get(link.Fingerprint(key)) != nil {
		t.Fatal("submit must be single-use and grant no access")
	}
	if err := change("cancel"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.exchange(submit, key); ok {
		t.Fatal("replayed rejected request")
	}
	submit = issue()
	// Same command and reported hostname, but independent device credentials.
	otherKey := rand.Text()
	first, ok := r.exchange(submit, otherKey)
	if !ok {
		t.Fatal("first candidate")
	}
	got, ok := r.exchange(submit, key)
	if !ok || len(got.Code) != 8 || strings.Trim(got.Code, link.PairAlphabet) != "" || first.Code == got.Code {
		t.Fatal("distinct short codes")
	}
	view, err := json.Marshal(w.pending)
	if err != nil || strings.Contains(string(view), got.Code) || strings.Contains(string(view), first.Code) || w.pending.Device != "" {
		t.Fatal("candidate leaked before match")
	}
	poll := link.PairRequest{Action: "status", ID: q.ID}
	if v, ok := r.exchange(poll, key); !ok || v.Code != got.Code {
		t.Fatal("resume pending device")
	}
	q.Device = link.Fingerprint(key)
	q.Code = strings.ToLower(got.Code[:4] + " - " + got.Code[4:])
	other := q
	other.Caller.ID = "bob"
	for _, action := range []string{"match", "confirm"} {
		other.Action = action
		if m.changeWorker(userSubject{"bob", 1}, other) == nil {
			t.Fatal("other user", action)
		}
	}
	if change("match") != nil || w.pending.Device != q.Device || w.get(q.Device) != nil {
		t.Fatal("match must select correct candidate without granting")
	}
	if change("match") == nil {
		t.Fatal("replayed code")
	}
	if _, ok := r.exchange(poll, otherKey); ok {
		t.Fatal("unmatched candidate survived")
	}
	if v, ok := r.exchange(poll, key); !ok || v.Code != "" || v.Approved {
		t.Fatal("consumed code or premature approval")
	}
	if err := change("confirm"); err != nil {
		t.Fatal(err)
	}
	q.Name = "Studio"
	q.Previous = w.get(q.Device).Status().Expires
	q.Expires = time.Now().Add(48 * time.Hour)
	if change("renew") == nil {
		t.Fatal("overlong renewal")
	}
	q.Expires = time.Now().Add(24 * time.Hour)
	if !submit.Hello.Scope.PerCollaboration || submit.Hello.Scope.Repository != "" {
		t.Fatal("pairing must leave repository selection to each collaboration")
	}
	for _, action := range []string{"renew", "rename", "pause"} {
		if err := change(action); err != nil {
			t.Fatal(action, err)
		}
	}
	if change("renew") == nil || change("resume") == nil {
		t.Fatal("renewal replay or offline resume")
	}
	status := link.PairRequest{Action: "status", ID: q.ID}
	granted := w.get(q.Device).Status()
	if change("confirm") == nil || !granted.Authorized {
		t.Fatal("duplicate decision")
	}
	if _, ok := r.exchange(issue(), key); ok {
		t.Fatal("duplicate binding")
	}
	if err := w.detach(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err = newWorkerRouter([]SpaceRecord{a.identity.Space})
	if err != nil {
		t.Fatal(err)
	}
	restored, err := r.attach(a, a.identity.Space.Roots.Data)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.detach(t.Context())
	s := restored.get(q.Device).Status()
	if s.Name != "Studio" || s.Hello != submit.Hello || !s.Paused || !s.Expires.Equal(q.Expires) {
		t.Fatal("management changed binding or was not durable")
	}
	if got, ok := r.exchange(status, key); !ok || !got.Approved || !got.Expires.Equal(granted.Expires) {
		t.Fatal("lost approval result")
	}
	if _, ok := r.exchange(status, rand.Text()); ok {
		t.Fatal("wrong credential")
	}

	binding := link.PairRequest{Action: "binding", ID: q.Device}
	if got, ok := r.exchange(binding, key); !ok || got.Binding != link.BindingActive || got.Scope != s.Scope {
		t.Fatal("paused binding must remain active")
	}
	if _, ok := r.exchange(binding, rand.Text()); ok {
		t.Fatal("binding status requires the device key")
	}
	m.workers = restored
	submit = issue()
	binding.PairID = "stale"
	if _, ok := r.exchange(binding, key); !ok || restored.pending.ExistingDevice != "" {
		t.Fatal("an unrelated application must not see the device")
	}
	binding.PairID = submit.ID
	if _, ok := r.exchange(binding, key); !ok || restored.pending.ExistingDevice != q.Device || restored.pending.Device != "" {
		t.Fatal("binding checks may only suggest the original device")
	}
	if _, ok := r.exchange(submit, otherKey); !ok || restored.pending.ExistingDevice != "" {
		t.Fatal("a fresh candidate must still be able to pair")
	}
	if _, ok := r.exchange(binding, key); !ok || restored.pending.ExistingDevice != "" || change("cancel") != ErrConflict {
		t.Fatal("a stale shortcut must not displace or cancel a pairing code")
	}
	device := q.Device
	q.Device = ""
	if err := change("cancel"); err != nil {
		t.Fatal(err)
	}
	binding.PairID = issue().ID
	q.Device = device
	// Reconnect through the same local HTTP origin as the web application.
	main := &spaceServer{access: a, workerRouter: r}
	ts := httptest.NewUnstartedServer(main)
	a.internal = "http://" + ts.Listener.Addr().String()
	a.public, r.origin = a.internal, a.internal
	ts.Start()
	defer ts.Close()
	stop := connectControlled(t, ts, restored.get(q.Device), key, s.Scope, 1)
	defer stop()
	if upgraded := restored.get(q.Device).Status(); upgraded.Scope != s.Scope || !upgraded.Hello.ExecutionScope().Members || upgraded.Expires != s.Expires {
		t.Fatal("upgraded Worker must reuse the original grant and expiry")
	}
	if got := restored.get(q.Device).Status().Origin; got != ts.URL {
		t.Fatalf("reconnect origin = %q, want %q", got, ts.URL)
	}
	if !restored.get(q.Device).Status().Paused || change("resume") != nil || restored.get(q.Device).Status().Paused {
		t.Fatal("resume after reconnect")
	}
	q.Impact = workerImpact(map[string]int{}, nil)
	if err := change("revoke"); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.exchange(binding, key); !ok || got.Binding != link.BindingRevoked || got.Approved || restored.pending.ExistingDevice != "" {
		t.Fatal("revocation must be distinguishable from a missing binding")
	}
	q.Previous, q.Expires = s.Expires, time.Now().Add(24*time.Hour)
	if change("renew") == nil || restored.get(q.Device).Status().Authorized {
		t.Fatal("revoked grant renewed")
	}
	q.Device = ""
	if err := change("cancel"); err != nil {
		t.Fatal(err)
	}
	// Both Worker versions pair without a separate purpose selection.
	if s.Scope.Members || s.Hello.MemberTools != "" || s.Hello.ExecutionScope().Members {
		t.Fatal("legacy worker advertised text support")
	}
	submit = issue()
	submit.Hello.MemberTools = "unknown"
	if _, ok := r.exchange(submit, otherKey); ok {
		t.Fatal("accepted unsupported member tools")
	}
	submit.Hello.MemberTools = link.MemberTools
	candidate, ok := r.exchange(submit, otherKey)
	q.Device, q.Code = link.Fingerprint(otherKey), candidate.Code
	if !ok || change("match") != nil {
		t.Fatal("failed to match device")
	}
	if err := change("confirm"); err != nil || !restored.get(q.Device).Status().Hello.ExecutionScope().Members {
		t.Fatal("missing text capability", err)
	}
}
