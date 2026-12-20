package room

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

func TestTaskLinkLifecycle(t *testing.T) {
	t.Setenv("USER", humanCaller.ID)
	m, req, dir := collaborationMembersFixture(t)
	access, _, _ := accessFixture(t)
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.mu.Lock()
	m.config.access = access
	svc, _ := m.runtimeServiceLocked(req.Source)
	m.mu.Unlock()
	q := taskLinkRequest{collaborationUIRequest: collaborationUIRequest{
		collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.Source, ServiceEpoch: svc.info.ServiceEpoch, Caller: humanCaller, OperationID: "save"},
		Root:                       req.Root,
		PlatformID:                 req.PlatformID,
		PlatformVersion:            req.PlatformVersion,
		TaskURL:                    req.Root.Instance + "/fixture/repo/issues/1",
	}}
	post := func(path string, in taskLinkRequest, status int, out any) {
		t.Helper()
		w := managerHTTP(m, path, in)
		if w.Code != status || out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	var accounts taskLinkOptions
	post(taskLinkOptionsPath, q, 200, &accounts)
	q.Binding = "stale"
	post(taskLinkSavePath, q, 409, nil)
	q.Binding = accounts.Accounts[0].Binding
	concurrent := q
	concurrent.OperationID = "other"
	concurrent.TaskURL += "/"
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- managerHTTP(m, taskLinkSavePath, concurrent) }()
	var saved, duplicate taskLinkSummary
	post(taskLinkSavePath, q, 200, &saved)
	w := <-done
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &duplicate) != nil || saved != duplicate || saved.ID == "" || saved.Root != req.Root {
		t.Fatal(saved, w.Code, w.Body.String())
	}
	owner := localtasks.Owner{RoomIdentity: req.Source, Human: q.Caller.ID, Space: m.collaborationSpaceID()}
	b, err := os.ReadFile(m.taskLinkPath(owner))
	if err != nil || strings.Contains(string(b), "Synthetic task body") || strings.Contains(string(b), "credentials") || strings.Contains(string(b), "Fixture task") {
		t.Fatal(err, string(b))
	}
	others := []localtasks.Owner{owner, owner, owner, owner}
	others[0].Space += "x"
	others[1].Human += "x"
	others[2].RoomInstance += "x"
	others[3].RoomID += "x"
	for _, other := range others {
		if f, e := m.loadTaskLinks(other); e != nil || len(f.Links) != 0 || len(f.Operations) != 0 {
			t.Fatal(other, e, f)
		}
	}
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	m = restored
	q.ServiceEpoch = openRoomOK(t, m, roomSummary{RoomIdentity: req.Source}, "reopen").info.ServiceEpoch
	var options taskLinkOptions
	post(taskLinkOptionsPath, q, 200, &options)
	post(taskLinkSavePath, q, 200, &duplicate)
	data, err := os.ReadFile(filepath.Join(dir, "queries"))
	if err != nil || len(options.Links) != 1 || options.Links[0] != saved || duplicate != saved || strings.Count(string(data), "GET ") != 4 {
		t.Fatal(options, duplicate, err, string(data))
	}
	var read taskLinkRequest
	read.RoomIdentity, read.ServiceEpoch, read.Caller, read.LinkID = req.Source, q.ServiceEpoch, humanCaller, saved.ID
	read.ExpectedRevision = saved.Revision + 1
	post(taskLinkRemovePath, read, 409, nil)
	read.ExpectedRevision = saved.Revision
	data, err = os.ReadFile(filepath.Join(dir, "ls.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "ls.json"), []byte(`{"issues":[],"totalCount":"0"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var v taskScopePreview
	post(taskLinkReadPath, read, 200, &v)
	if len(v.Tasks) != 1 {
		t.Fatal(v)
	}
	if err = os.WriteFile(filepath.Join(dir, "ls.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	post(taskLinkReadPath, read, 200, &v)
	if len(v.Tasks) != 2 || v.Root != req.Root {
		t.Fatal(v)
	}
	// Hold one response across removal and recreation of the same root.
	transport := m.platformHTTP
	started, resume := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-resume:
		default:
			close(resume)
		}
	}()
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		select {
		case <-started:
		default:
			close(started)
			<-resume
		}
		return transport.RoundTrip(r)
	})
	go func() { done <- managerHTTP(m, taskLinkReadPath, read) }()
	select {
	case <-started:
	case w = <-done:
		t.Fatal(w.Code, w.Body.String())
	}
	post(taskLinkRemovePath, read, 200, nil)
	post(taskLinkSavePath, q, 409, nil)
	q.OperationID = "relink"
	var replacement taskLinkSummary
	post(taskLinkSavePath, q, 200, &replacement)
	close(resume)
	w = <-done
	if replacement.ID == saved.ID || replacement.Revision <= saved.Revision || w.Code < 400 || strings.Contains(w.Body.String(), "Synthetic task body") {
		t.Fatal(replacement, w.Code, w.Body.String())
	}
	post(taskLinkRemovePath, read, 200, nil)
	read.LinkID, read.ExpectedRevision = replacement.ID, replacement.Revision
	post(taskLinkReadPath, read, 200, nil)
	scionWriteCredential(t, m, strings.Repeat("c", 32), "bob")
	verifyScion(t, m, managedPlatform{ID: q.PlatformID, Version: q.PlatformVersion})
	post(taskLinkReadPath, read, 409, nil)
	post(taskLinkRemovePath, read, 200, nil)
	post(taskLinkRemovePath, read, 200, nil)
	target := roomSummary{RoomIdentity: req.Source}
	beginDeletion(t, m, target)
	if left := awaitDeletion(t, m, target); left != nil {
		t.Fatal(left)
	}
	if _, err = os.Stat(m.taskLinkPath(owner)); !os.IsNotExist(err) {
		t.Fatal("private receipts survived room deletion", err)
	}
}
