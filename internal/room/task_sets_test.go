package room

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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
	agentDraft := cli(plan, "create", "--input", "-", "--id", "agent", "--source-seq", "1")
	var summary localtasks.Summary
	if err = json.Unmarshal(agentDraft, &summary); err != nil || summary.ID == "" {
		t.Fatal(err)
	}
	owner := localtasks.Owner{RoomIdentity: source.RoomIdentity, Space: access.space.SpaceID, Human: humanCaller.ID}
	if _, err = m.taskSets.Get(owner, summary.ID); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"tasks", "list"}, {"tasks", "create", "--input", "-", "--id", "agent", "--source-seq", "999"}} {
		var out bytes.Buffer
		if err = runCollaborationCLI(t.Context(), args, bytes.NewReader(plan), &out, &out, func(k string) string { return env[k] }); err == nil {
			t.Fatal(args)
		}
	}
}
