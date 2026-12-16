//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

type loginFixture struct {
	m      *roomManager
	svc    *service
	req    platformConnectRequest
	exe    string
	server *httptest.Server
}

func newLoginFixture(t *testing.T) *loginFixture {
	t.Helper()
	catalog, err := platforms.NewCatalog(builtin.Definition)
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	exe := scionAuthProgram(t)
	m.config.environment = append(os.Environ(), "TEAMX_SCION_BIN="+exe)
	room := managerCreateWithMembers(t, m, "connect", 1)
	_, snap := readManagedRoom(t, m, room)
	svc := eventLiveService(t, &eventHarness{m: m, room: room})
	f := &loginFixture{m: m, svc: svc, exe: exe, server: httptest.NewServer(fixtureHTTPHandler(m))}
	t.Cleanup(f.server.Close)
	f.req = platformConnectRequest{ServiceInfo: svc.info, Caller: agentCaller(snap.Members[0].AgentID, snap.Members[0].MembershipID), Input: &platformConnectInput{Provider: "scion", Name: "Scion"}}
	f.next(t)
	return f
}

func (f *loginFixture) next(t *testing.T) {
	f.req.OperationID, _ = newOpaqueID()
	source, err := f.svc.room.Call[PostReceipt](context.Background(), PostMessage{RoomIdentity: f.req.RoomIdentity, Caller: humanCaller, ClientMessageID: f.req.OperationID, Text: "连接 Scion"})
	if err != nil {
		t.Fatal(err)
	}
	f.req.SourceSeq = source.Seq
}

func (f *loginFixture) post(t *testing.T, path string, body any, status int) platformConnectOperation {
	t.Helper()
	data, _ := json.Marshal(body)
	r, err := f.server.Client().Post(f.server.URL+"/v1/platforms/"+path, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	out, err := io.ReadAll(r.Body)
	if err != nil || bytes.Contains(out, []byte("-pat")) || bytes.Contains(out, []byte(f.exe)) || bytes.Contains(out, []byte("profile_id")) {
		t.Fatal("unsafe login response")
	}
	if r.StatusCode != status {
		t.Fatal(path, r.StatusCode, string(out))
	}
	var op platformConnectOperation
	if status == 200 && json.Unmarshal(out, &op) != nil {
		t.Fatal("bad response")
	}
	return op
}

func (f *loginFixture) body(version uint64, pat string) map[string]any {
	b := scionAuthBody(f.m, map[string]any{"operation_id": f.req.OperationID, "version": version, "origin": "https://scion.invalid", "pat": pat})
	raw, _ := json.Marshal(f.req.ServiceInfo)
	json.Unmarshal(raw, &b)
	return b
}

func (f *loginFixture) status(t *testing.T) platformConnectOperation {
	q := connectObservation(f.req)
	return f.post(t, "connect/status", q, 200)
}

func (f *loginFixture) wait(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	if err := platforms.WaitCalls(ctx, f.m.platformCalls.Pending(func(c *platformCall) bool { return c.operationID == f.req.OperationID })); err != nil {
		t.Fatal(err)
	}
}

func TestScionConnectRestart(t *testing.T) {
	for _, point := range []string{"admission", "login", "saved", "verified", "changed"} {
		t.Run(point, func(t *testing.T) {
			f := newLoginFixture(t)
			m := f.m
			if point == "verified" {
				mode := "inbox"
				f.req.Notify = &mode
			}
			start := f.post(t, "connect/start", f.req, 200)
			path := filepath.Join(m.store.dir, "platform-connections.json")
			m.mu.Lock()
			file, err := m.platforms.Load()
			if err != nil || m.store.save(path, file, 128<<10) != nil {
				m.mu.Unlock()
				t.Fatal("initialize registry", err)
			}
			original := m.store.ops
			hit := false
			m.store.ops.rename = func(from, to string) error {
				if to == m.connectPath(start.ID) {
					raw, _ := os.ReadFile(from)
					var op platformConnectOperation
					json.Unmarshal(raw, &op)
					if point == "admission" && op.Stage == "authorization" || point == "login" && op.Stage == "connection" || (point == "verified" || point == "changed") && op.Status == "completed" {
						hit = true
						if point == "admission" {
							if err := original.rename(from, to); err != nil {
								return err
							}
						}
						return errors.New("injected interrupted operation")
					}
				}
				if point == "saved" && to == path {
					hit = true
					if err := original.rename(from, to); err != nil {
						return err
					}
					return errors.New("injected interrupted commit")
				}
				return original.rename(from, to)
			}
			m.mu.Unlock()
			if point == "admission" {
				w := managerHTTP(m, "/v1/platforms/interactions/login", f.body(start.Version, "alice-pat"))
				if w.Code == 200 || strings.Contains(w.Body.String(), "alice-pat") {
					t.Fatal("ambiguous admission accepted")
				}
			} else {
				f.post(t, "interactions/login", f.body(start.Version, "alice-pat"), 200)
			}
			f.wait(t)
			m.mu.Lock()
			m.store.ops = original
			m.mu.Unlock()
			if !hit {
				t.Fatal("fault missed")
			}
			if err := m.close(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if point == "changed" {
				// Simulate a different verified subject even at the same version.
				before = bytes.ReplaceAll(before, []byte(`"alice"`), []byte(`"other"`))
				if err := os.WriteFile(path, before, 0600); err != nil {
					t.Fatal(err)
				}
			}
			reopened := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
			op, err := reopened.readPlatformConnectLocked(start.ID)
			after, _ := os.ReadFile(path)
			calls, _ := os.ReadFile(filepath.Join(filepath.Dir(f.exe), "calls"))
			want := 1
			if point == "admission" {
				want = 0
			}
			if err != nil || !bytes.Equal(before, after) || bytes.Count(calls, []byte("\n")) != want || op.ResultVersion != 1 || op.Login.Pending {
				t.Fatal("recovery replayed or lost evidence", err, op.Status, op.Login)
			}
			_, stat := os.Stat(filepath.Join(m.store.dir, "scion-profiles", op.Login.ID, "credentials.json"))
			switch point {
			case "verified":
				if op.Status != "completed" || op.Connection.Version != 2 || op.Account.ID.Value != "alice" || stat != nil {
					t.Fatal(op.Status, op.Connection, stat)
				}
				// The interruption also precedes notification handoff. On restart
				// the recovered receipt must reach the original member exactly once.
				eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: op.RoomIdentity}})
				reopened.deliverConnectNotifications(t.Context())
				first := waitConnectDelivery(t, reopened, op.ID)
				reopened.deliverConnectNotifications(t.Context())
				again := connectNotification(t, reopened, op.ID)
				if first.Event == nil || first.Event.ResultRef != "platforms/connect/"+op.ID || first.Event.ResultVersion != op.ResultVersion || first.MemberIdentity != op.MemberIdentity || again.Receipt == nil || first.Receipt.Seq != again.Receipt.Seq {
					t.Fatal("lost or repeated recovered connection result")
				}
			case "changed":
				if op.Status != "unknown" || op.Connection.Status == "connected" || stat != nil {
					t.Fatal("adopted another identity", op.Status, op.Connection, stat)
				}
			case "saved":
				if op.Status != "unknown" || op.Connection.Status != "applied" || op.Connection.Version != 1 || stat != nil {
					t.Fatal(op.Status, op.Connection, stat)
				}
			default:
				if op.Status != "unknown" || !os.IsNotExist(stat) {
					t.Fatal(op.Status, stat)
				}
			}
		})
	}
}

func TestScionConnectHTTP(t *testing.T) {
	f := newLoginFixture(t)
	for _, change := range []func(*platformConnectInput){
		func(i *platformConnectInput) { i.ApplicationID = "app" },
		func(i *platformConnectInput) { i.PlatformVersion = 1 },
		func(i *platformConnectInput) { i.AccountUsername = "alice" },
		func(i *platformConnectInput) { i.OnlyPlatform = true },
		func(i *platformConnectInput) { i.Notifications = new(bool) },
		func(i *platformConnectInput) { i.Origin = "https://example.org/path" },
	} {
		req := f.req
		input := *req.Input
		change(&input)
		req.Input = &input
		f.post(t, "connect/start", req, 400)
	}
	mode := "inbox"
	f.req.Notify = &mode
	start := f.post(t, "connect/start", f.req, 200)
	duplicate := f.req
	duplicate.OperationID, _ = newOpaqueID()
	f.post(t, "connect/start", duplicate, 409)
	if start.Status != "waiting" || start.Interaction.Kind != "scion_login" || start.Application.Status != "not_applicable" {
		t.Fatal(start.Status, start.Interaction)
	}
	for key, value := range map[string]any{"executable": f.exe, "cli_profile": map[string]any{}, "origin": "http://invalid", "platform_id": start.PlatformID, "pat": ""} {
		b := f.body(start.Version, "alice-pat")
		b[key] = value
		f.post(t, "interactions/login", b, 400)
	}
	b := f.body(start.Version, "alice-pat")
	b["caller"] = f.req.Caller
	f.post(t, "interactions/login", b, 403)
	f.post(t, "interactions/login", f.body(start.Version, "rejected-pat"), 200)
	f.wait(t)
	retry := f.status(t)
	if retry.Status != "waiting" || retry.ErrorCode != "credential_rejected" || retry.Version <= start.Version {
		t.Fatal(retry.Status, retry.ErrorCode)
	}
	f.post(t, "interactions/login", f.body(start.Version, "alice-pat"), 409)
	f.post(t, "interactions/login", f.body(retry.Version, "alice-pat"), 200)
	f.post(t, "interactions/login", f.body(retry.Version, "alice-pat"), 409)
	f.wait(t)
	done := f.status(t)
	if done.Status != "completed" || done.Account.ID.Value != "alice" || done.Connection.Version != 2 || done.ResultVersion != 1 || done.Profile != nil || done.Login != nil {
		t.Fatal(done.Status, done.ErrorCode, done.Connection)
	}
	if replay := f.post(t, "connect/start", f.req, 200); replay.Version != done.Version {
		t.Fatal("replayed login")
	}
	repoID, _ := newOpaqueID()
	repo := platformSelectionRequest{ServiceInfo: f.req.ServiceInfo, Caller: f.req.Caller, SourceSeq: f.req.SourceSeq, OperationID: repoID, Input: &platformSelectionInput{Provider: "scion", Kind: "repositories", PlatformID: done.PlatformID, PlatformVersion: done.Connection.Version}}
	if got := selectionCall(t, f.m, "start", repo, false); got.Status != "waiting" {
		t.Fatal(got)
	}
	notice := waitConnectDelivery(t, f.m, done.ID)
	f.m.deliverConnectNotifications(t.Context())
	again := connectNotification(t, f.m, done.ID)
	if notice.Event == nil || notice.Event.ResultRef != "platforms/connect/"+done.ID || again.Receipt == nil || again.Receipt.Seq != notice.Receipt.Seq {
		t.Fatal("unstable delivery")
	}
	ack := connectObservation(f.req)
	ack.ResultVersion = done.ResultVersion
	if got := f.post(t, "connect/acknowledge", ack, 200); got.Continuation == nil || got.Continuation.HandledVersion != done.ResultVersion {
		t.Fatal("missing acknowledgement")
	}
	f.req.Notify = nil
	bySource := connectObservation(f.req)
	bySource.OperationID, bySource.SourceSeq = "", f.req.SourceSeq
	if got := f.post(t, "connect/status", bySource, 200); got.ID != done.ID || got.ResultVersion != done.ResultVersion {
		t.Fatal("lost source association")
	}
	for _, path := range []string{f.m.connectPath(start.ID), f.m.connectNotificationPath(start.ID), filepath.Join(f.m.store.dir, "platform-connections.json")} {
		raw, err := os.ReadFile(path)
		if err != nil || bytes.Contains(raw, []byte("-pat")) {
			t.Fatal("snapshot leaked secret", err)
		}
	}
	f.next(t)
	f.req.Input.PlatformID = done.PlatformID
	f.req.Input.PlatformVersion = 1
	f.post(t, "connect/start", f.req, 409)
	f.req.Input.PlatformVersion = 2
	reused := f.post(t, "connect/start", f.req, 200)
	if reused.PlatformID != done.PlatformID || reused.Authorization.Status != "reused" || reused.Account != done.Account {
		t.Fatal("wrong reuse")
	}
	calls, _ := os.ReadFile(filepath.Join(filepath.Dir(f.exe), "calls"))
	if bytes.Count(calls, []byte("\n")) != 2 {
		t.Fatal("unexpected login count")
	}
	f.next(t)
	f.req.Input.PlatformID, f.req.Input.PlatformVersion = "", 0
	second := f.post(t, "connect/start", f.req, 200)
	f.post(t, "interactions/login", f.body(second.Version, "alice-pat"), 200)
	f.wait(t)
	if got := f.status(t); got.Status != "failed" || got.ErrorCode != "connection_conflict" || got.Hint == "" {
		t.Fatal("duplicate account", got.Status, got.ErrorCode)
	}
	if file, err := f.m.platforms.Load(); err != nil || len(file.Platforms) != 1 || file.Platforms[0].Version != 2 {
		t.Fatal("modified original connection", err)
	}
}

func TestScionConnectCancel(t *testing.T) {
	f := newLoginFixture(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(f.exe), "mode"), []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	start := f.post(t, "connect/start", f.req, 200)
	running := f.post(t, "interactions/login", f.body(start.Version, "alice-pat"), 200)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(filepath.Dir(f.exe), "started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("login did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m := f.m
	m.mu.Lock()
	op, err := m.readPlatformConnectLocked(start.ID)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	profile := platform.CLIProfile{Brand: "scion", Version: 1, Profile: op.Login.ID, Executable: f.exe, CLIVersion: scion.CLIVersion}
	if _, err := m.updatePlatform(managedPlatformRequest{Provider: "scion", ID: start.PlatformID, URL: op.ConfiguredOrigin, Name: "Scion", CLIProfile: &profile}, false); !errors.Is(err, ErrBusy) {
		t.Fatal("reserved profile accepted", err)
	}
	b := f.body(running.Version, "")
	delete(b, "origin")
	delete(b, "pat")
	cancelled := f.post(t, "interactions/cancel", b, 200)
	if cancelled.Status != "cancelled" || f.status(t).Status != "cancelled" {
		t.Fatal(cancelled.Status)
	}
	if entries, _ := os.ReadDir(filepath.Join(m.store.dir, "scion-profiles")); len(entries) != 0 {
		t.Fatal("unsettled private credentials")
	}
}

// A successful native return can race member revocation or service shutdown.
// Neither may release its lifecycle gate before the private profile is settled.
func TestScionConnectLateSuccess(t *testing.T) {
	for _, stop := range []string{"member", "shutdown"} {
		t.Run(stop, func(t *testing.T) {
			f := newLoginFixture(t)
			m := f.m
			done := make(chan error, 1)
			adapter := m.connectionProviders["scion"].LoginConnect
			prepare := adapter.Prepare
			adapter.Prepare = func(r platforms.ConnectionRuntime, e platforms.ConnectionEnvironment, origin, id, owner string, pat platform.Secret) (platforms.LoginAttempt, error) {
				attempt, err := prepare(r, e, origin, id, owner, pat)
				if err != nil {
					return attempt, err
				}
				run := attempt.Run
				attempt.Run = func(ctx context.Context) (platform.CLIProfile, platform.Validation, error) {
					p, v, err := run(ctx)
					done <- err
					<-ctx.Done()
					return p, v, err
				}
				return attempt, nil
			}
			if stop == "member" {
				adapter.Settle = func(platforms.ConnectionEnvironment, string, string, bool) error {
					return errors.New("injected cleanup failure")
				}
			}
			start := f.post(t, "connect/start", f.req, 200)
			f.post(t, "interactions/login", f.body(start.Version, "alice-pat"), 200)
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("login not finished")
			}
			if stop == "member" {
				release, err := m.beginPlatformMemberChange(t.Context(), f.svc, start.MemberIdentity)
				if err != nil {
					t.Fatal(err)
				}
				release()
				op, err := m.readPlatformConnectLocked(start.ID)
				if err != nil || !op.Login.Pending || op.Status != "cancelled" {
					t.Fatal("lost cleanup evidence", err)
				}
			}
			if err := m.close(); err != nil {
				t.Fatal(err)
			}
			recovered := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
			op, err := recovered.readPlatformConnectLocked(start.ID)
			if err != nil || op.Login.Pending || op.Status != "cancelled" || op.ResultVersion != 1 {
				t.Fatal("late result escaped cancellation", err, op.Status)
			}
			if file, err := recovered.platforms.Load(); err != nil || len(file.Platforms) != 0 {
				t.Fatal("connection saved after cancellation", err)
			}
			if entries, err := os.ReadDir(filepath.Join(m.store.dir, "scion-profiles")); err != nil || len(entries) != 0 {
				t.Fatal("credential survived restart", err)
			}
		})
	}
}

func TestScionConnectWaitingExpiry(t *testing.T) {
	f := newLoginFixture(t)
	start := f.post(t, "connect/start", f.req, 200)
	m := f.m
	m.mu.Lock()
	err := m.recoverPlatformConnectLocked()
	op, readErr := m.readPlatformConnectLocked(start.ID)
	m.mu.Unlock()
	if err != nil || readErr != nil || op.Status != "waiting" || op.Version != start.Version {
		t.Fatal("waiting card lost", err, readErr)
	}
	op.CreatedAt = time.Now().Add(-loginLifetime)
	m.mu.Lock()
	err = m.savePlatformConnectLocked(&op)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if f.status(t).Status != "waiting" {
		t.Fatal("status mutated expiry")
	}
	f.post(t, "interactions/login", f.body(op.Version, "alice-pat"), 409)
	m.deliverConnectNotifications(t.Context())
	if f.status(t).Status != "expired" {
		t.Fatal("waiting login did not expire")
	}
}
