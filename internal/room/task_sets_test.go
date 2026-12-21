package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestTaskSetsEmptyCatalog(t *testing.T) {
	catalog, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	m.config = serviceConfig{endpoint: "http://127.0.0.1:1", cliPath: os.Args[0]}
	m.factory = controlledActivationFactory(nil, nil)
	source := managerCreateWithMembers(t, m, "draft", 1)
	svc := openRoomOK(t, m, source, "open")
	managedPost(t, m, svc, "draft-here")
	cfg, _ := testAccessConfig(t, t.TempDir())
	access, err := newServerAccess(cfg, "http://127.0.0.1:8088")
	if err != nil {
		t.Fatal(err)
	}
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.mu.Lock()
	m.config.access = access
	m.mu.Unlock()
	handler := access.wrap(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "127.0.0.1:8088"; handler.ServeHTTP(w, r) }))
	defer server.Close()
	env := map[string]string{"TEAMX_ADMIN_TOKEN_FILE": adminTokenPath(cfg), "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": source.RoomID}
	cli := func(input []byte, args ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		err := runCollaborationCLI(t.Context(), append([]string{"tasks"}, args...), bytes.NewReader(input), &out, &out, func(k string) string { return env[k] })
		if err != nil {
			t.Fatal(args, err, out.String())
		}
		return out.Bytes()
	}
	plan := []byte(`{"title":"First","tasks":[{"key":"a","title":"A","body":"work"}]}`)
	created := cli(plan, "create", "--input", "-", "--id", "first")
	var v localtasks.View
	if err = json.Unmarshal(created, &v); err != nil || v.Title != "First" || v.Version != 1 {
		t.Fatal(string(created), err)
	}
	id := v.ID
	if !bytes.Contains(cli(nil, "list"), []byte(id)) {
		t.Fatal("missing set")
	}
	zip := cli(nil, "export", "--set", id, "--version", "1")
	p, err := localtasks.ParseZIP(zip)
	if err != nil || len(p.Files) != 2 {
		t.Fatal(err)
	}
	p.Files["README.md"] = []byte("---\ntitle: Second\n---\n![x](assets/a.png)")
	p.Files["assets/a.png"] = make([]byte, 1<<20)
	rand.Read(p.Files["assets/a.png"])
	updated, err := p.ZIP()
	if err != nil {
		t.Fatal(err)
	}
	cli(updated, "update", "--set", id, "--revision", "1", "--zip", "-")
	if got := cli(nil, "file", "--set", id, "--version", "2", "--path", "README.md"); !bytes.Equal(got, p.Files["README.md"]) {
		t.Fatal(string(got))
	}
	if !bytes.Equal(zip, cli(nil, "export", "--set", id, "--version", "1")) {
		t.Fatal("old version changed")
	}
	cli(nil, "complete", "--set", id, "--task", "a", "--revision", "2")
	if got := cli(nil, "get", "--set", id); !bytes.Contains(got, []byte(`"all_completed":true`)) {
		t.Fatal(string(got))
	}
	if got := cli(nil, "copy", "--set", id, "--version", "2", "--id", "fresh"); bytes.Contains(got, []byte(id)) || bytes.Contains(got, []byte(`"results"`)) {
		t.Fatal(string(got))
	}
	cli(nil, "archive", "--set", id, "--revision", "3")
	bad := taskSetRequest{ServiceInfo: svc.info, Caller: humanCaller, Action: "get", Change: localtasks.Change{ID: id}}
	bad.RoomInstance += "old"
	if managerHTTP(m, taskSetsPath, bad).Code == 200 {
		t.Fatal("stale room")
	}
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	caller := agentCallerIdentity(MemberIdentity{RoomIdentity: source.RoomIdentity, AgentID: snapshot.Members[0].AgentID, MembershipID: snapshot.Members[0].MembershipID})
	credential, release, err := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	delete(env, "TEAMX_ADMIN_TOKEN_FILE")
	env["TEAMX_ROOM_INSTANCE"] = svc.info.RoomInstance
	env["TEAMX_SERVICE_EPOCH"] = svc.info.ServiceEpoch
	env["TEAMX_AGENT_ID"] = caller.ID
	env["TEAMX_MEMBERSHIP_ID"] = caller.MembershipID
	env["TEAMX_EXECUTION_TOKEN"] = credential
	agentPlan := []byte(`{"title":"First","tasks":[{"key":"a","title":"A","body":"work"},{"key":"b","title":"B","body":"more"}]}`)
	agentDraft := cli(agentPlan, "create", "--input", "-", "--id", "agent", "--source-seq", "1")
	var summary localtasks.Summary
	if err = json.Unmarshal(agentDraft, &summary); err != nil || summary.ID == "" {
		t.Fatal(err)
	}
	owner := localtasks.Owner{RoomIdentity: source.RoomIdentity, Space: access.space.SpaceID, Human: humanCaller.ID}
	saved, err := m.taskSets.Get(owner, summary.ID)
	if err != nil || saved.Digest != summary.Digest || saved.Count != summary.Count {
		t.Fatal(saved, err)
	}
	for _, args := range [][]string{{"tasks", "list"}, {"tasks", "create", "--input", "-", "--id", "agent", "--source-seq", "1"}, {"tasks", "create", "--input", "-", "--id", "agent", "--source-seq", "999"}} {
		var out bytes.Buffer
		if err = runCollaborationCLI(t.Context(), args, bytes.NewReader(plan), &out, &out, func(k string) string { return env[k] }); err == nil {
			t.Fatal(args)
		}
	}
	list := func(info ServiceInfo, human string) []taskSetInteraction {
		t.Helper()
		who := humanCaller
		who.ID = human
		data, _ := json.Marshal(platformConnectInteractionRequest{ServiceInfo: info, Caller: who})
		req := httptest.NewRequest(http.MethodPost, "/v1/platforms/interactions/list", bytes.NewReader(data))
		scope := authorizedSpace{Subject: userSubject{UserID: human, AuthVersion: 1}, SpaceContext: access.space}
		w := httptest.NewRecorder()
		req = req.WithContext(context.WithValue(req.Context(), spaceContextKey{}, scope))
		if human != owner.Human {
			m.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatal("another user entered the Space", w.Code)
			}
			// Exercise message ownership independently of the outer Space gate.
			w = httptest.NewRecorder()
			m.servePlatformConnectInteraction(w, req)
		} else {
			m.ServeHTTP(w, req)
		}
		var resp struct {
			Cards []taskSetInteraction `json:"task_sets"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Cards == nil {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, secret := range []string{"agent.", "assets/a.png", `"body"`, `"tasks"`, `"digest"`, `"files"`} {
			if bytes.Contains(w.Body.Bytes(), []byte(secret)) {
				t.Fatal(w.Body.String())
			}
		}
		return resp.Cards
	}
	// Ordinary Room messages stay shared. Only the interaction projection
	// adds the author's private plan, never a second public message.
	snapshot, err = svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{owner.Human, "other"} {
		reader := humanCaller
		reader.ID = id
		page, err := (&Room{state: snapshot}).Read(nil, ReadMessages{RoomIdentity: owner.RoomIdentity, Caller: reader, Mode: ReadAll})
		if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "draft-here" {
			t.Fatal(id, page.Messages, err)
		}
	}
	// Even an indexed record for another user cannot claim this user's message.
	other := owner
	other.Human = "other"
	p, err = localtasks.ParseZIP(updated)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.taskSets.CreateDraft(other, localtasks.DraftOrigin{SourceSeq: 1, AgentID: caller.ID, MembershipID: caller.MembershipID}, "other", p); err != nil {
		t.Fatal(err)
	}
	if cards := list(svc.info, other.Human); len(cards) != 0 {
		t.Fatal(cards)
	}
	cards := list(svc.info, owner.Human)
	if len(cards) != 1 || cards[0].OperationID != "task-set."+summary.ID || cards[0].SourceSeq != 1 || cards[0].SourceAuthor != humanCaller.Author || cards[0].AgentID != caller.ID || cards[0].MembershipID != caller.MembershipID || cards[0].CreatedAt.IsZero() || cards[0].CanStartCode || cards[0].Count != 2 || cards[0].Version != 1 || cards[0].Title != "First" {
		t.Fatal(cards)
	}
	change := taskSetRequest{ServiceInfo: svc.info, Caller: humanCaller, Action: "update", Change: localtasks.Change{ID: summary.ID, Expected: 1}, ZIP: updated}
	if w := managerHTTP(m, taskSetsPath, change); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	replay := func() {
		t.Helper()
		got := cli(agentPlan, "create", "--input", "-", "--id", "agent", "--source-seq", "1")
		var fields map[string]any
		if !bytes.Equal(got, agentDraft) || json.Unmarshal(got, &fields) != nil || len(fields) != 4 || summary.Version != 1 || summary.Count != 2 || summary.Digest == "" {
			t.Fatal(string(got))
		}
	}
	replay()
	change.Action, change.Expected, change.ZIP, change.Task = "complete", 2, nil, "a"
	if w := managerHTTP(m, taskSetsPath, change); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	change.Action, change.Expected, change.Task = "archive", 3, ""
	if w := managerHTTP(m, taskSetsPath, change); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	replay()
	// A hot refresh needs neither the updated attachment nor any per-set state file.
	root := filepath.Join(m.store.dir, "tasksets")
	if err := os.Rename(root, root+".offline"); err != nil {
		t.Fatal(err)
	}
	current := list(svc.info, owner.Human)
	if err := os.Rename(root+".offline", root); err != nil {
		t.Fatal(err)
	}
	if len(current) != 1 || current[0].CreatedAt != cards[0].CreatedAt || current[0].Count != 1 || current[0].Title != "Second" || current[0].FirstVersion != 1 || current[0].Version != 2 || current[0].Revision != 4 || !current[0].HasResults || !current[0].Archived || current[0].CanStartCode {
		t.Fatal(current)
	}
	if w := managerHTTP(m, "/v1/messages/clear", apiRequest{ServiceInfo: svc.info, Caller: humanCaller, SnapshotSeq: &snapshot.LatestSeq}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if cards := list(svc.info, owner.Human); len(cards) != 0 {
		t.Fatal(cards)
	}
	beginDeletion(t, m, source)
	if remaining := awaitDeletion(t, m, source); remaining != nil {
		t.Fatal(remaining)
	}
	replacement := managerCreateWithMembers(t, m, "draft", 1)
	next := openRoomOK(t, m, replacement, "reopen")
	managedPost(t, m, next, "draft-here")
	if cards := list(next.info, owner.Human); len(cards) != 0 || next.info.RoomInstance == svc.info.RoomInstance {
		t.Fatal(cards, next.info)
	}

}
