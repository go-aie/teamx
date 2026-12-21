package room

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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

func TestTaskLinkStartupAndHistory(t *testing.T) {
	t.Setenv("USER", humanCaller.ID)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(in.Source)
	m.mu.Unlock()
	q := taskLinkRequest{collaborationUIRequest: collaborationUIRequest{
		collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: in.Source, ServiceEpoch: svc.info.ServiceEpoch, Caller: humanCaller, OperationID: "save"},
		Root:                       in.Root, PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion, TaskURL: in.Root.Instance + "/fixture/repo/issues/1"}}
	post := func(path string, input, out any) {
		t.Helper()
		w := managerHTTP(m, path, input)
		if w.Code != 200 || out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	var options taskLinkOptions
	post(taskLinkOptionsPath, q, &options)
	q.Binding = options.Accounts[0].Binding
	var link taskLinkSummary
	post(taskLinkSavePath, q, &link)
	q.LinkID, q.ExpectedRevision, q.OperationID = link.ID, link.Revision, "first"
	if w := managerHTTP(m, taskLinkStartupPath, q); w.Code == 200 {
		t.Fatal("missing source accepted")
	}
	q.SourceSeq = in.SourceSeq
	stale := q
	stale.Binding = "changed"
	if w := managerHTTP(m, taskLinkStartupPath, stale); w.Code != 409 {
		t.Fatal("changed account", w.Code)
	}
	stale = q
	stale.SourceSeq++
	if w := managerHTTP(m, taskLinkStartupPath, stale); w.Code == 200 {
		t.Fatal("invalid message accepted")
	}
	var card, replay collaborationStartup
	post(taskLinkStartupPath, q, &card)
	q.OperationID = "retry"
	post(taskLinkStartupPath, q, &replay)
	if card.ID != "first" || replay.ID != card.ID || card.Status != "waiting" || card.AccountBinding == "" || len(m.index.Rooms) != 1 {
		t.Fatal(card, replay)
	}
	path := filepath.Join(dir, "ls.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Replace(string(data), "Fixture task", "Revised task", 1))
	confirm := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: humanCaller, OperationID: card.ID, Version: card.Version, DeliveryMode: "task_branch", Integration: in.Integration, MaxParallelWorkers: 1}
	const endpoint = "/v1/collaboration/startup-confirm"
	var revised collaborationStartup
	post(endpoint, confirm, &revised)
	if revised.Status != "waiting" || revised.Version <= card.Version || !strings.Contains(revised.Blocker, "更新 #2") || len(m.index.Rooms) != 1 {
		t.Fatal(revised)
	}
	if w := managerHTTP(m, endpoint, confirm); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	confirm.Version = revised.Version
	var first collaborationStartup
	post(endpoint, confirm, &first)
	if first.Status != "completed" || first.Launch.Room == nil {
		t.Fatal(first)
	}
	var scope struct {
		Total  string           `json:"totalCount"`
		Issues []map[string]any `json:"issues"`
	}
	if err := json.Unmarshal(data, &scope); err != nil {
		t.Fatal(err)
	}
	extra := maps.Clone(scope.Issues[0])
	extra["number"] = "4"
	scope.Issues = append(scope.Issues, extra)
	scope.Total = "2"
	b, err := json.Marshal(scope)
	if err != nil {
		t.Fatal(err)
	}
	write(string(b))
	var now taskScopePreview
	post(taskLinkReadPath, q, &now)
	progress, err := m.refreshCollaborationProjection(t.Context(), collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: first.Launch.Room.RoomIdentity, Caller: humanCaller, ServiceEpoch: m.epoch}})
	if err != nil || len(now.Tasks) != 3 || len(progress.Tasks) != 2 {
		t.Fatal(err, now, progress.Tasks)
	}
	end := func(run collaborationStartup) {
		t.Helper()
		ctl := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: run.Launch.Room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller}
		dispatchControl(t, m, ctl, "end", "end-"+run.ID, 0)
	}
	end(first)
	managedPost(t, m, svc, "start-again")
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	in.SourceSeq = state.LatestSeq
	input := launchLinkInput(in)
	input["integration_id"] = in.Integration.NativeID
	if direct := launchLinkCLI(t, env, "second", input); direct.Status != "awaiting_confirmation" {
		t.Fatal(direct)
	}
	q.SourceSeq = state.LatestSeq
	q.OperationID = "reopen-direct-card"
	var next collaborationStartup
	post(taskLinkStartupPath, q, &next)
	if next.ID != "second" {
		t.Fatal("new card for the same request", next.ID)
	}
	confirm.OperationID, confirm.Version = next.ID, next.Version
	var done collaborationStartup
	post(endpoint, confirm, &done)
	if done.Status != "completed" || done.Launch.Room == nil || len(next.Tasks) != 3 {
		t.Fatal(done)
	}
	end(done)
	var history taskLinkOptions
	post(taskLinkOptionsPath, q, &history)
	ids := history.Executions[link.ID]
	if len(ids) != 2 || ids[0] == ids[1] || !slices.Contains(ids, first.Launch.Room.RoomIdentity) || !slices.Contains(ids, done.Launch.Room.RoomIdentity) {
		t.Fatal(ids)
	}
	m.mu.Lock()
	owner := localtasks.Owner{RoomIdentity: in.Source, Human: humanCaller.ID, Space: m.collaborationSpaceID()}
	f, err := m.loadTaskLinks(owner)
	if err == nil && len(f.Links) == 1 {
		original := f.Links[0]
		f.Links[0].Account.ID.Value += "other"
		if len(m.taskLinkOptionsLocked(f).Executions) != 0 {
			t.Error("matched a different account")
		}
		f.Links[0] = original
		f.Links[0].Root.Scope += "other"
		if len(m.taskLinkOptionsLocked(f).Executions) != 0 {
			t.Error("matched a different root")
		}
		f.Links[0] = original
		f.Owner.RoomInstance += "other"
		if len(m.taskLinkOptionsLocked(f).Executions) != 0 {
			t.Error("matched a different source")
		}
	} else {
		t.Error("missing link", err)
	}
	m.mu.Unlock()
	post(taskLinkRemovePath, q, nil)
	var unlinked taskLinkOptions
	post(taskLinkOptionsPath, q, &unlinked)
	if len(unlinked.Executions) != 0 || len(m.index.Rooms) != 3 {
		t.Fatal(unlinked)
	}
}

func TestSourceTaskLink(t *testing.T) {
	t.Setenv("USER", humanCaller.ID)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	url := in.Root.Instance + "/fixture/repo/issues/1"
	run := func(action string, seq uint64, ok bool) {
		t.Helper()
		var out bytes.Buffer
		err := runCLIWithCatalog(t.Context(), []string{"collaboration", action, "--source-seq", strconv.FormatUint(seq, 10)}, strings.NewReader(""), &out, io.Discard, env, m.platformCatalog)
		if (err == nil) != ok {
			t.Fatal(err, out.String())
		}
		if ok && action == "plan" {
			var preview taskScopePreview
			if json.Unmarshal(out.Bytes(), &preview) != nil || preview.Root != in.Root || len(preview.Tasks) != 2 {
				t.Fatal(out.String())
			}
		} else if ok {
			var receipt map[string]string
			if json.Unmarshal(out.Bytes(), &receipt) != nil || len(receipt) != 2 || receipt["status"] != "linked" || receipt["message"] != "已关联到本会话，仅你可见。请打开本会话的「任务」查看。" {
				t.Fatal(out.String())
			}
		}
	}
	owner := localtasks.Owner{RoomIdentity: in.Source, Human: humanCaller.ID, Space: m.collaborationSpaceID()}
	run("link", 99999, false)
	run("link", collaborationNewSourceMessage(t, m, in.Source, "关联 "+url+" 或 "+url+"2"), false)
	run("plan", collaborationNewSourceMessage(t, m, in.Source, "分析 "+url), true)
	if _, err := os.Stat(m.taskLinkPath(owner)); !os.IsNotExist(err) {
		t.Fatal("preview persisted a link", err)
	}
	seq := collaborationNewSourceMessage(t, m, in.Source, "请把[这个任务]("+url+")关联到本会话。")
	run("link", seq, true)
	run("link", seq, true)
	if queries, err := os.ReadFile(filepath.Join(dir, "queries")); err != nil || bytes.Count(queries, []byte("\n")) != 4 {
		t.Fatal("expected only root and descendants for each read", err, string(queries))
	}
	f, err := m.loadTaskLinks(owner)
	if err != nil || len(f.Operations) != 1 || len(f.Links) != 1 || f.Links[0].Root != in.Root || len(m.index.Rooms) != 1 {
		t.Fatal(err, f)
	}
	client := cliClient{endpoint: env("TEAMX_ENDPOINT"), http: http.DefaultClient}
	id, err := client.identity(t.Context(), in.Source.RoomID, env)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{taskLinkOptionsPath, taskLinkReadPath, taskLinkRemovePath} {
		req := taskLinkRequest{LinkID: f.Links[0].ID}
		req.RoomIdentity, req.ServiceEpoch, req.Caller, req.ExpectedRevision = in.Source, id.ServiceEpoch, id.Caller, f.Links[0].Revision
		if err := client.request(t.Context(), path, req, new(json.RawMessage)); err == nil {
			t.Fatal("member accessed private management", path)
		}
	}
	var q taskLinkRequest
	q.RoomIdentity, q.ServiceEpoch, q.Caller = in.Source, env("TEAMX_SERVICE_EPOCH"), humanCaller
	q.LinkID, q.ExpectedRevision = f.Links[0].ID, f.Links[0].Revision
	if w := managerHTTP(m, taskLinkRemovePath, q); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	run("link", seq, false)
	f, err = m.loadTaskLinks(owner)
	if err != nil || len(f.Links) != 0 {
		t.Fatal(err, f)
	}

	file, err := m.readPlatforms()
	if err != nil {
		t.Fatal(err)
	}
	account := file.Platforms[0]
	second := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("e", 32), Name: "Another Scion account", Provider: account.Provider, URL: account.URL, CLIProfile: account.CLIProfile})
	verifyScion(t, m, second)
	run("link", collaborationNewSourceMessage(t, m, in.Source, "重新关联 "+url), false)
}
