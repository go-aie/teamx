package room

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublicAccountQueryAccountSwitchAndReopen(t *testing.T) {
	parallelFixtureTest(t)
	f := newPublicQueryFixture(t, nil)
	c := f.cliConnection(t, "alice")
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(root, 0700); e != nil {
		t.Fatal(e)
	}
	f.m.config.platformTempRoot = root
	b, _ := json.Marshal(f.request(c, "block"))
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		f.m.ServeHTTP(w, httptest.NewRequest("POST", "/v1/platform/controlled-cli/cli-items", bytes.NewReader(b)))
		result <- w
	}()
	private := waitQueryFile(t, root, "started")
	replacement := *c.CLIProfile
	replacement.Profile = "bob"
	changed := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		changed <- managerHTTP(f.m, "/v1/platforms/save", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: c.ID, Version: c.Version, Name: c.Name, Provider: c.Provider, URL: c.URL, CLIProfile: &replacement})
	}()
	waitQueryFile(t, root, "cancelled")
	select {
	case w := <-changed:
		t.Fatal("account switched before old process settled", w.Code, w.Body.String())
	default:
	}
	if e = os.WriteFile(filepath.Join(private, "release"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	select {
	case w := <-result:
		if w.Code == 200 || strings.Contains(w.Body.String(), "alice/process") {
			t.Fatal("old subject published", w.Code, w.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("old query did not settle")
	}
	select {
	case w := <-changed:
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("account switch did not complete")
	}
	w := managerHTTP(f.m, "/v1/platforms/verify", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: c.ID, Version: c.Version})
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || c.Validation.Status != "valid" {
		t.Fatal(w.Code, w.Body.String())
	}
	dir, catalog := f.m.store.dir, f.m.platformCatalog
	if e = f.m.close(); e != nil {
		t.Fatal(e)
	}
	f.m = testManagerWithCatalog(t, dir, managerTestProfiles(t), catalog)
	f.svc = eventLiveService(t, &eventHarness{m: f.m, room: f.room})
	w = managerHTTP(f.m, "/v1/platform/controlled-cli/cli-items", f.request(c, ""))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "bob/process") || strings.Contains(w.Body.String(), "alice/") {
		t.Fatal("reopened account", w.Code, w.Body.String())
	}
	assertActionCallsSettled(t, f.m)
}

func TestPublicAccountQueryMemberRevocation(t *testing.T) {
	parallelFixtureTest(t)
	f := newPublicQueryFixture(t, nil)
	c := f.cliConnection(t, "alice")
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(root, 0700); e != nil {
		t.Fatal(e)
	}
	f.m.config.platformTempRoot = root
	member := f.members[0]
	id := MemberIdentity{RoomIdentity: f.room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
	b, _ := json.Marshal(platformMemberRequest{ServiceInfo: f.svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), Input: &platformMemberInput{PlatformID: c.ID, PlatformVersion: c.Version}, Query: "block"})
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		f.m.ServeHTTP(w, httptest.NewRequest("POST", "/v1/platforms/cli-items", bytes.NewReader(b)))
		result <- w
	}()
	private := waitQueryFile(t, root, "started")
	changed := make(chan error, 1)
	go func() {
		release, err := f.m.beginPlatformMemberChange(t.Context(), f.svc, id)
		if err == nil {
			release()
		}
		changed <- err
	}()
	waitQueryFile(t, root, "cancelled")
	select {
	case err := <-changed:
		t.Fatal("member control returned before process completion", err)
	default:
	}
	if e = os.WriteFile(filepath.Join(private, "release"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	select {
	case w := <-result:
		if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "alice/process") {
			t.Fatal("revoked query published", w.Code, w.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("query did not settle")
	}
	select {
	case err := <-changed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("member control did not settle")
	}
	if _, e = os.Stat(private); !os.IsNotExist(e) {
		t.Fatal("member revocation retained credentials", e)
	}
	assertActionCallsSettled(t, f.m)
}
