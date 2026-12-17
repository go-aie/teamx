package room

import (
	"crypto/rand"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func TestWorkerPairing(t *testing.T) {
	m, room, platform, dir := scionWorkspaceManager(t)
	a := workerTestAccess(t.TempDir(), link.Scope{Account: "alice", Space: "private"})
	r, _ := newWorkerRouter(nil)
	w, err := r.attach(a, a.identity.Space.Roots.Data)
	if err != nil {
		t.Fatal(err)
	}
	defer w.detach(t.Context())
	m.workers = w
	caller := Caller{Kind: "human", ID: "alice"}
	q := workerRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: caller, PlatformID: platform.ID, PlatformVersion: platform.Version, Project: "demo/teamx-demo"}
	change := func(action string) error { q.Action = action; return m.changeWorker(t.Context(), a.subject(), q) }
	issue := func() link.PairRequest {
		t.Helper()
		if err := change("create"); err != nil {
			t.Fatal(err)
		}
		p := w.pending
		q.ID = p.ID
		return link.PairRequest{Action: "submit", Code: p.Code, ID: p.ID, Hello: link.Hello{Protocol: link.Protocol, Scope: p.Scope, Host: "owner@mac", OS: "darwin", Arch: "arm64", MaxWorkers: 1, Adapter: "codex/v1", Capability: link.Execute}}
	}
	key := rand.Text()
	submit := issue()
	bad := submit
	bad.Code = rand.Text()[:12]
	if _, ok := r.exchange(bad, key); ok {
		t.Fatal("accepted wrong code")
	}
	preview := link.PairRequest{Action: "preview", Code: submit.Code}
	if got, ok := r.exchange(preview, ""); !ok || got.Scope != submit.Hello.Scope || got.Approved {
		t.Fatal("preview")
	}
	r.attempts = 60
	if _, ok := r.exchange(preview, ""); ok {
		t.Fatal("rate limit")
	}
	r.window = time.Time{}
	if _, ok := r.exchange(link.PairRequest{Action: "cancel", Code: submit.Code, ID: submit.ID}, ""); !ok {
		t.Fatal("terminal cancellation")
	}
	if _, ok := r.exchange(submit, key); ok {
		t.Fatal("replayed cancelled code")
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
	if _, ok := r.exchange(submit, key); !ok {
		t.Fatal("submit")
	}
	q.Device = link.Fingerprint(key)
	q.Action = "confirm"
	other := q
	other.Caller.ID = "bob"
	if m.changeWorker(t.Context(), userSubject{"bob", 1}, other) == nil {
		t.Fatal("other user confirmed")
	}
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("permission"), 0600); err != nil {
		t.Fatal(err)
	}
	if change("confirm") == nil || w.get(q.Device) != nil || w.pending != nil {
		t.Fatal("permission change ignored")
	}
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	submit = issue()
	if _, ok := r.exchange(submit, key); !ok {
		t.Fatal("submit")
	}
	if err := change("confirm"); err != nil {
		t.Fatal(err)
	}
	q.Project, q.PlatformID, q.PlatformVersion = "", "", 0
	q.Name = "Studio"
	q.Previous = w.get(q.Device).Status().Expires
	q.Expires = time.Now().Add(48 * time.Hour)
	if change("renew") == nil {
		t.Fatal("overlong renewal")
	}
	q.Expires = time.Now().Add(24 * time.Hour)
	q.Project = "other/repo"
	if change("renew") == nil {
		t.Fatal("changed repository")
	}
	q.Project = ""
	for _, action := range []string{"renew", "rename", "pause"} {
		if err := change(action); err != nil {
			t.Fatal(action, err)
		}
	}
	if change("renew") == nil || change("resume") == nil {
		t.Fatal("renewal replay or offline resume")
	}
	q.Project, q.PlatformID, q.PlatformVersion = "demo/teamx-demo", platform.ID, platform.Version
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

	m.workers = restored
	// Reconnect through the same local HTTP origin as the web application.
	main := &spaceServer{access: a, workerRouter: r}
	ts := httptest.NewUnstartedServer(main)
	a.internal = "http://" + ts.Listener.Addr().String()
	a.public, r.origin = a.internal, a.internal
	ts.Start()
	defer ts.Close()
	stop := connectControlled(t, ts, restored.get(q.Device), key, s.Scope, 1)
	defer stop()
	if !restored.get(q.Device).Status().Paused || change("resume") != nil || restored.get(q.Device).Status().Paused {
		t.Fatal("resume after reconnect")
	}
	q.Impact = workerImpact(map[string]int{}, nil)
	if err := change("revoke"); err != nil {
		t.Fatal(err)
	}
	q.Project, q.PlatformID, q.PlatformVersion = "", "", 0
	q.Previous, q.Expires = s.Expires, time.Now().Add(24*time.Hour)
	if change("renew") == nil || restored.get(q.Device).Status().Authorized {
		t.Fatal("revoked grant renewed")
	}
}
