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
	"strconv"
	"strings"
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
	groupRequest := apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: "draft-here", Text: "draft-here", PlanTasks: true}
	if w := managerHTTP(m, "/v1/send", groupRequest); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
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
	for _, args := range [][]string{{"tasks", "open", "--source-seq", "1"}, {"tasks", "list"}, {"tasks", "create", "--input", "-", "--id", "agent", "--source-seq", "1"}, {"tasks", "create", "--input", "-", "--id", "agent", "--source-seq", "999"}} {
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
		if !bytes.Equal(got, agentDraft) || json.Unmarshal(got, &fields) != nil || len(fields) != 5 || !strings.Contains(string(got), "查看计划") || !strings.Contains(string(got), "无需 send 重述或 open") || summary.Version != 1 || summary.Count != 2 || summary.Digest == "" {
			t.Fatal(string(got))
		}
	}
	replay()
	if cards := list(svc.info, other.Human); len(cards) != 0 {
		t.Fatal("private revision exposed", cards)
	}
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
	if len(current) != 1 || current[0].CreatedAt != cards[0].CreatedAt || current[0].Count != 1 || current[0].Title != "Second" || current[0].FirstVersion != 1 || current[0].Version != 2 || current[0].ChangedFiles == 0 || current[0].Revision != 4 || !current[0].HasResults || !current[0].Archived || current[0].CanStartCode {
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

func TestTaskSaveArguments(t *testing.T) {
	for _, args := range [][]string{
		{"--path", "."}, {"--id", "."}, {"--input", "-"},
		{"--edit-directory", "."}, {"."}, {"--source-seq", "0"},
	} {
		var out bytes.Buffer
		err := taskSetCLI(t.Context(), append([]string{"save"}, args...), nil, &out, &out, func(string) string { return "" })
		if err == nil || out.Len() != 0 || !strings.Contains(err.Error(), "未发出保存请求") ||
			!strings.Contains(err.Error(), "collaboration tasks save") || !strings.Contains(err.Error(), "--delete") {
			t.Fatal(args, err, out.String())
		}
		name := args[0]
		if name == "--edit-directory" {
			name = "edit-directory" // flag normalizes unknown options to one dash.
		}
		if name != "." && !strings.Contains(err.Error(), name) {
			t.Fatal("missing invalid flag", args, err)
		}
	}
}

func TestDirectTaskPlanOpen(t *testing.T) {
	catalog, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	access, _, _ := accessFixture(t)
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.config = serviceConfig{endpoint: "http://127.0.0.1:1", cliPath: os.Args[0], access: access, unifiedInputs: true}
	m.factory = controlledActivationFactory(nil, nil)
	m.defaultRuntime = testTeamDefinition(t).Runtime
	ensureAssistant(t, m)
	source := assistantSummary(t, m)
	svc := openRoomOK(t, m, source, "open")
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	member := state.Members[0]
	// Drive the request windows explicitly without scheduling synthetic replies.
	if _, err := svc.control(t.Context(), apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
		t.Fatal(err)
	}
	caller := agentCaller(member.AgentID, member.MembershipID)
	token, release, err := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	handler := access.wrap(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "127.0.0.1:8088"; handler.ServeHTTP(w, r) }))
	defer server.Close()
	env := map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": source.RoomID, "TEAMX_ROOM_INSTANCE": source.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": caller.ID, "TEAMX_MEMBERSHIP_ID": caller.MembershipID, "TEAMX_EXECUTION_TOKEN": token}
	call := func(ok bool, action, seq string, args ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		cmd := []string{action}
		if seq != "" {
			cmd = append(cmd, "--source-seq", seq)
		}
		err := taskSetCLI(t.Context(), append(cmd, args...), nil, &out, &out, func(k string) string { return env[k] })
		if (err == nil) != ok {
			t.Fatal(action, seq, args, err, out.String())
		}
		if err != nil {
			return []byte(err.Error())
		}
		return out.Bytes()
	}
	open := func(ok bool, seq string, args ...string) []byte {
		t.Helper()
		return call(ok, "open", seq, args...)
	}
	number := func(seq string) uint64 {
		n, err := strconv.ParseUint(seq, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	owner := localtasks.Owner{RoomIdentity: source.RoomIdentity, Space: access.space.SpaceID, Human: humanCaller.ID}
	post := func(id, text string) string {
		t.Helper()
		w := managerHTTP(m, "/v1/send", apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: id, Text: text})
		var receipt PostReceipt
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || receipt.Seq == 0 {
			t.Fatal(w.Code, w.Body.String())
		}
		return strconv.FormatUint(receipt.Seq, 10)
	}
	draft := func(id, title string) string {
		t.Helper()
		seq, _ := strconv.ParseUint(post(id, "新建"+title), 10, 64)
		p, err := localtasks.Parse([]localtasks.File{
			{Name: "README.md", Data: []byte("---\ntitle: " + title + "\n---\n" + strings.Repeat("长期保留", 900))},
			{Name: "tasks/api.md", Data: []byte("---\nid: api\ntitle: API\n---\nsecret-" + id)},
			{Name: "tasks/test.md", Data: []byte("---\nid: test\ntitle: Test\ndepends_on: [api]\n---\ncheck")},
			{Name: "assets/data.bin", Data: []byte{0, 1, 255}},
		})
		if err != nil {
			t.Fatal(err)
		}
		v, err := m.taskSets.CreateDraft(owner, localtasks.DraftOrigin{SourceSeq: seq, AgentID: caller.ID, MembershipID: caller.MembershipID}, id, p)
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	first := draft("one", "导出")
	seq := post("question", "当前计划有哪些依赖？")
	second := draft("two", "下载")
	later := post("second", "查看计划")
	if post("question", "当前计划有哪些依赖？") != seq {
		t.Fatal("lost receipt")
	}
	var view planOverview
	if got := open(true, seq); json.Unmarshal(got, &view) != nil || view.Title != "导出" || len(view.Tasks) != 2 || len(view.Tasks[1].DependsOn) != 1 || view.Directory != "" || view.AcceptanceHeading != "" || bytes.Contains(got, []byte("secret")) {
		t.Fatal(string(got))
	}
	if got := open(true, later, "--task", "api"); !bytes.Contains(got, []byte("secret-two")) || !bytes.Contains(got, []byte("send --reply-to "+later+" ")) {
		t.Fatal("new selection")
	}
	if !bytes.Equal(open(true, seq, "--path", "assets/data.bin"), []byte{0, 1, 255}) {
		t.Fatal("wrong attachment")
	}
	read := func(offset int) (string, int) {
		var part struct {
			Text string
			Next int `json:"next_offset"`
		}
		if err := json.Unmarshal(open(true, seq, "--path", "README.md", "--offset", strconv.Itoa(offset)), &part); err != nil {
			t.Fatal(err)
		}
		return part.Text, part.Next
	}
	start, offset := read(0)
	end, next := read(offset)
	p, err := m.taskSets.Read(owner, first, 1)
	if err != nil || offset == 0 || next != 0 || start+end != string(p.Files["README.md"]) {
		t.Fatal("lost original markdown", err)
	}
	open(false, seq, "--set", first)
	open(false, seq, "--path", "../README.md")
	open(false, seq, "--version", "2")
	open(false, post("external", "查看 https://scion.invalid/a/b/issues/1"))
	open(false, post("after-external", "继续看它"))
	open(false, post("unknown", "查看《不存在的计划》"))
	open(false, post("conflict", "比较《下载》和《导出》"))
	choice := post("choose", "再看《导出》")
	if !bytes.Contains(open(true, choice, "--task", "api"), []byte("secret-one")) {
		t.Fatal("explicit target")
	}
	launchSeq := number(post("launch", "按这份计划启动代码协作"))
	snapshotAtStart, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	request, err := roomHumanMessage(snapshotAtStart, launchSeq)
	if err != nil {
		t.Fatal(err)
	}
	// Only live input for the bound assistant should suggest draft commands.
	id := MemberIdentity{RoomIdentity: snapshotAtStart.RoomIdentity, AgentID: caller.ID, MembershipID: caller.MembershipID}
	explicit := snapshotAtStart.Messages[number(choice)-1]
	if hint := snapshotAtStart.planInputHint(explicit, id, true); !strings.Contains(hint, "tasks open") || !strings.Contains(hint, "--edit") || strings.Contains(hint, first) {
		t.Fatal("explicit plan input", hint)
	}
	if !strings.Contains(snapshotAtStart.planInputHint(request, id, true), "send") || strings.Contains(snapshotAtStart.planInputHint(explicit, id, false), "--edit") {
		t.Fatal("wrong follow-up or restricted plan hint")
	}
	replacement := id
	replacement.MembershipID = "replacement"
	if snapshotAtStart.planInputHint(explicit, replacement, true) != "" || snapshotAtStart.planInputHint(snapshotAtStart.Messages[0], id, true) != "" {
		t.Fatal("plan hint without binding")
	}
	input := collaborationSelection{SourceSeq: launchSeq}
	if err := m.bindTaskLaunch(snapshotAtStart, request, caller, &input); err != nil || input.TaskSet != first || input.TaskVersion != 1 {
		t.Fatal("launch did not follow explicit switch", input, err)
	}
	for _, wrong := range []collaborationSelection{{TaskSet: second}, {TaskVersion: 2}} {
		wrong.SourceSeq = launchSeq
		if m.bindTaskLaunch(snapshotAtStart, request, caller, &wrong) == nil {
			t.Fatal("launch changed send-time selection", wrong)
		}
	}
	edit := post("edit", "请调整当前计划")
	open(false, "")
	endTurn := svc.planCopies.begin(t.Context(), launchSeq-1, number(edit))
	open(false, "", "--edit")
	call(false, "save", "")
	endTurn()
	endTurn = svc.planCopies.begin(t.Context(), number(edit)-1, number(edit))
	open(false, "0")
	if got := open(true, "", "--task", "api", "--json"); !bytes.Contains(got, []byte("secret-one")) || bytes.Contains(got, []byte("--reply-to")) {
		t.Fatal("missing current turn task")
	}
	call(false, "save", "")
	if got := string(open(false, seq, "--edit")); !strings.Contains(got, "本轮的改稿消息") ||
		!strings.Contains(got, "outcome=not_applied") || !strings.Contains(got, "省略 --source-seq") || strings.Contains(got, "snapshot identity mismatch") {
		t.Fatal("wrong edit request diagnostic", got)
	}
	if len(svc.planCopies.dirs) != 0 {
		t.Fatal("read created a copy")
	}
	copyPath := func() string {
		var v planOverview
		if got := open(true, "", "--edit"); json.Unmarshal(got, &v) != nil || v.Directory == "" || v.AcceptanceHeading != "## 验收标准" || v.Title != "导出" || strings.Contains(v.Guidance, "--source-seq") {
			t.Fatal(string(got))
		}
		return v.Directory
	}
	dir := copyPath()
	for name, want := range p.Files {
		if got, e := os.ReadFile(filepath.Join(dir, name)); e != nil || !bytes.Equal(got, want) {
			t.Fatal(name, e)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("unsaved"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, e := os.ReadFile(filepath.Join(copyPath(), "README.md")); e != nil || string(got) != "unsaved" {
		t.Fatal("copy overwritten", e)
	}
	if v, e := m.taskSets.Get(owner, first); e != nil || v.Version != 1 || v.Revision != 1 || v.Body == "unsaved" {
		t.Fatal("published", e)
	}
	call(false, "save", edit, "--set", first)
	call(false, "save", later)
	call(false, "save", edit) // invalid Markdown remains repairable
	if dir != copyPath() {
		t.Fatal("lost edit")
	}
	endTurn()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("old path still active", err)
	}
	call(false, "save", edit)
	editTwo := post("edit-two", "修改《下载》，增加性能测试")
	endTurn = svc.planCopies.begin(t.Context(), number(editTwo)-1, number(editTwo))
	open(false, editTwo, "--edit", "--recover", edit)
	var w planOverview
	if err := json.Unmarshal(open(true, editTwo, "--edit"), &w); err != nil || w.Directory == "" || w.Directory == dir {
		t.Fatal(err, w)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(w.Directory, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	swapped := w.Directory + "-original"
	if err := os.Rename(w.Directory, swapped); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(w.Directory, 0700); err != nil {
		t.Fatal(err)
	}
	open(false, editTwo, "--edit")
	call(false, "save", editTwo)
	if err := os.Remove(w.Directory); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(swapped, w.Directory); err != nil {
		t.Fatal(err)
	}
	const revisedTest = "---\nid: test\ntitle: Test\ndepends_on: [api, perf]\n---\ncheck"
	write("tasks/extra.md", revisedTest)
	if msg := string(call(false, "save", editTwo)); !strings.Contains(msg, `原文件是 "tasks/test.md"`) || !strings.Contains(msg, "tasks/extra.md") || !strings.Contains(msg, `["api"] 和 ["api" "perf"]`) || strings.Contains(msg, "--delete") {
		t.Fatal("missing original path for duplicate ID", msg)
	}
	if err := os.Remove(filepath.Join(w.Directory, "tasks/extra.md")); err != nil {
		t.Fatal(err)
	}
	if got := string(call(false, "save", editTwo)); !strings.Contains(got, "正文和依赖均未修改") || !strings.Contains(got, "未保存") {
		t.Fatal("lost changes after duplicate repair", got)
	}
	const extra = "---\nid: test\ntitle: Test\ndepends_on: [api]\n---\ncheck more"
	write("tasks/extra.md", extra)
	call(false, "save", editTwo)
	write("tasks/extra.md", strings.Replace(extra, "id: test", "id: another", 1))
	write("tasks/test.md", extra)
	if got := string(call(false, "save", editTwo)); !strings.Contains(got, "内容和依赖完全相同") {
		t.Fatal("duplicate renamed after merge", got)
	}
	write("tasks/test.md", strings.TrimSuffix(extra, " more"))
	write("tasks/extra.md", extra)
	call(false, "save", editTwo)
	if err := os.Remove(filepath.Join(w.Directory, "tasks/extra.md")); err != nil {
		t.Fatal(err)
	}
	write("tasks/test.md", strings.Replace(strings.TrimSuffix(extra, " more"), "[api]", "[]", 1))
	if got := string(call(false, "save", editTwo)); !strings.Contains(got, "正文变更未保留") {
		t.Fatal("lost body after dependency edit", got)
	}
	write("tasks/extra.md", revisedTest)
	if err := os.Remove(filepath.Join(w.Directory, "tasks/test.md")); err != nil {
		t.Fatal(err)
	}
	if msg := string(call(false, "save", editTwo)); !strings.Contains(msg, `unknown task "perf"`) {
		t.Fatal("missing dependency", msg)
	}
	write("tasks/perf.md", "---\nid: perf\ntitle: Perf\ndepends_on: [api]\n---\nmeasure")
	if msg := string(call(false, "save", editTwo)); !strings.Contains(msg, `任务 "test" 从 "tasks/test.md" 移到了 "tasks/extra.md"`) {
		t.Fatal("missing task move", msg)
	}
	if err := os.Rename(filepath.Join(w.Directory, "tasks/extra.md"), filepath.Join(w.Directory, "tasks/test.md")); err != nil {
		t.Fatal(err)
	}
	if msg := string(call(false, "save", editTwo, "--delete", "tasks/extra.md")); !strings.Contains(msg, "原文件均在") || !strings.Contains(msg, "无需声明") {
		t.Fatal("new file removed during the edit", msg)
	}
	link := filepath.Join(w.Directory, "assets/link")
	if err := os.Symlink(filepath.Join(w.Directory, "README.md"), link); err != nil {
		t.Fatal(err)
	}
	call(false, "save", editTwo)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(w.Directory, "README.md"), link); err != nil {
		t.Fatal(err)
	}
	call(false, "save", editTwo)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	write("other", "outside package")
	call(false, "save", editTwo)
	if err := os.Remove(filepath.Join(w.Directory, "other")); err != nil {
		t.Fatal(err)
	}
	// An unrecognized plan heading would leave the integration criteria
	// empty even though the raw text reached the README.
	readme, err := os.ReadFile(filepath.Join(w.Directory, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	write("README.md", string(readme)+"\n\n## 计划级验收标准\nkeep this")
	if got := string(call(false, "save", editTwo)); !strings.Contains(got, "## 验收标准") || !strings.Contains(got, "未保存") {
		t.Fatal("missing repair instructions", got)
	}
	write("README.md", string(readme))
	// A wrong explicit sequence must not fall back to the active copy.
	if got := string(call(false, "save", "999999")); !strings.Contains(got, "identity: source_seq") ||
		!strings.Contains(got, "outcome=not_applied") || !strings.Contains(got, "open --edit") || strings.Contains(got, second) {
		t.Fatal("wrong source diagnostic", got)
	}
	receipt := call(true, "save", "", "--json")
	var saved localtasks.EditReceipt
	if err := json.Unmarshal(receipt, &saved); err != nil || saved.ID != second || saved.Version != 2 || saved.Count != 3 || len(saved.Modified) != 1 || len(saved.Added) != 1 || len(saved.Moved) != 0 || saved.Status != "published" {
		t.Fatal(err, string(receipt))
	}
	if _, err := os.Stat(w.Directory); !os.IsNotExist(err) {
		t.Fatal("saved copy remained", err)
	}
	if replay := call(true, "save", ""); !bytes.Equal(replay, receipt) {
		t.Fatal("receipt changed", string(replay))
	}
	call(false, "save", editTwo, "--delete", "assets/data.bin")
	before, err := m.taskSets.Read(owner, second, 1)
	if err != nil {
		t.Fatal(err)
	}
	after, err := m.taskSets.Read(owner, second, 2)
	if err != nil || len(after.Tasks) != 3 || len(after.Tasks[2].DependsOn) != 2 {
		t.Fatal(err)
	}
	for _, name := range []string{"tasks/api.md", "README.md", "assets/data.bin"} {
		if !bytes.Equal(before.Files[name], after.Files[name]) {
			t.Fatal("changed", name)
		}
	}
	endTurn()
	same := post("same", "调整《下载》")
	endTurn = svc.planCopies.begin(t.Context(), number(same)-1, number(same))
	open(true, "", "--edit")
	unchanged := call(true, "save", "")
	if msg := string(open(false, same, "--edit")); !strings.Contains(msg, "已结清") || !strings.Contains(msg, "新的改稿请求") {
		t.Fatal("reopening a settled copy", msg)
	}
	endTurn()
	if !bytes.Contains(unchanged, []byte(`"status":"unchanged"`)) || !bytes.Contains(unchanged, []byte("未发布新版本")) || !bytes.Contains(unchanged, []byte("追问请用 send")) ||
		!bytes.Equal(unchanged, call(true, "save", same)) {
		t.Fatal("unchanged edit or replay", string(unchanged))
	}
	draft("three", "导出")
	ambiguous := post("which", "《导出》")
	if got := open(true, ambiguous); !bytes.Contains(got, []byte("needs_input")) || bytes.Contains(got, []byte("secret")) || bytes.Contains(got, []byte("下载")) {
		t.Fatal(string(got))
	}
	open(false, ambiguous, "--path", "assets/data.bin")
	open(false, post("still-ambiguous", "继续"))
	resolved := post("resolve", "计划#"+first[:8])
	if !bytes.Contains(open(true, resolved, "--task", "api"), []byte("secret-one")) {
		t.Fatal("wrong selection")
	}
	stale := post("stale", "改一下当前计划")
	endTurn = svc.planCopies.begin(t.Context(), number(stale)-1, number(stale))
	open(true, stale, "--edit")
	if _, err := m.taskSets.Apply(owner, "update", localtasks.Change{ID: first, Expected: 1}, p); err != nil {
		t.Fatal(err)
	}
	call(false, "save", "")
	endTurn()
	open(false, resolved)
	check := post("update", "再次查看，调整接口并删除测试任务")
	open(true, check, "--version", "2")
	endTurn = svc.planCopies.begin(t.Context(), number(check)-1, number(check))
	open(false, check, "--recover", edit, "--edit")
	if got := open(true, check, "--recover", edit, "--path", "README.md"); !bytes.Contains(got, []byte("unsaved")) {
		t.Fatal(string(got))
	}
	if err := json.Unmarshal(open(true, check, "--edit"), &w); err != nil {
		t.Fatal(err)
	}
	write("tasks/api.md", string(p.Files["tasks/api.md"])+"-interrupted")
	if msg := string(call(false, "save", check, "--delete", "tasks/test.md")); !strings.Contains(msg, "从编辑副本移除") {
		t.Fatal("declaration alone must not remove the task", msg)
	}
	if err := os.Remove(filepath.Join(w.Directory, "tasks/test.md")); err != nil {
		t.Fatal(err)
	}
	call(false, "save", check) // an absent file alone cannot authorize its deletion
	endTurn()
	if got := taskPlanCard(t, m, svc.info, first).Edits; len(got) != 3 || got[1] != (taskPlanFeedback{SourceSeq: number(stale), Status: "conflict"}) || got[2] != (taskPlanFeedback{SourceSeq: number(check), Status: "unsaved"}) {
		t.Fatal("wrong pending feedback", got)
	}
	post("restore", "请核对并恢复上次修改，确认删除测试任务并保存")
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	// An uncertain writer must not describe a retained copy as a definite failure.
	endTurn = svc.planCopies.begin(t.Context(), snapshot.LatestSeq-1, snapshot.LatestSeq)
	m.store.markUncertain()
	if got := string(call(false, "save", check)); !strings.Contains(got, "outcome=unknown") ||
		!strings.Contains(got, "--source-seq") || !strings.Contains(got, "--delete") {
		t.Fatal("missing reconciliation guidance", got)
	}
	call(false, "discard", strconv.FormatUint(snapshot.LatestSeq, 10), "--recover", check)
	endTurn()
	if _, err := os.Stat(svc.planCopies.held(number(check))); err != nil {
		t.Fatal("lost copy before reconciliation", err)
	}
	if got := taskPlanCard(t, m, svc.info, first).Edits; len(got) != 3 || got[2].Status != "unknown" {
		t.Fatal("ambiguous result", got)
	}
	// Reopen from the persisted Room and draft index, without relying on the
	// original service, in-memory summaries, or a reassigned member ID.
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.Directory); !os.IsNotExist(err) {
		t.Fatal("copy survived service close", err)
	}
	// Reproduce a process exit before the turn-release rename. The next
	// service must retire the leaked path before any new Session runs.
	if err := os.Rename(svc.planCopies.held(number(check)), w.Directory); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, managerTestProfiles(t), catalog)
	restored.config = m.config
	restored.defaultRuntime = m.defaultRuntime
	restored.factory = controlledActivationFactory(nil, nil)
	recovered := openRoomOK(t, restored, source, "reopen")
	if _, err := os.Stat(w.Directory); !os.IsNotExist(err) {
		t.Fatal("crash path survived", err)
	}
	reopen := func() int {
		w := managerHTTP(restored, taskSetsPath, taskSetRequest{ServiceInfo: recovered.info, Caller: caller, Action: "open", SourceSeq: snapshot.LatestSeq})
		return w.Code
	}
	if code := reopen(); code != 200 {
		t.Fatal("recovered open", code)
	}
	restoredCall := func(action string, seq, recover uint64, edit bool) *httptest.ResponseRecorder {
		return managerHTTP(restored, taskSetsPath, taskSetRequest{ServiceInfo: recovered.info, Caller: caller, Action: action, SourceSeq: seq, Recover: recover, Edit: edit})
	}
	if replay := restoredCall("save", number(editTwo), 0, false); replay.Code != 200 || !bytes.Equal(bytes.TrimSpace(replay.Body.Bytes()), bytes.TrimSpace(receipt)) {
		t.Fatal(replay.Code, replay.Body.String())
	}
	if r := restoredCall("save", number(stale), 0, false); r.Code == 200 {
		t.Fatal("old save accepted")
	}
	endTurn = recovered.planCopies.begin(t.Context(), snapshot.LatestSeq-1, snapshot.LatestSeq)
	if r := restoredCall("discard", snapshot.LatestSeq, number(edit), false); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	diff := restoredCall("open", 0, number(check), false)
	if diff.Code != 200 || !strings.Contains(diff.Body.String(), `"missing":["tasks/test.md"]`) || !strings.Contains(diff.Body.String(), `"modified":["tasks/api.md"]`) {
		t.Fatal(diff.Code, diff.Body.String())
	}
	restoredCopy := restoredCall("open", snapshot.LatestSeq, number(check), true)
	var resumed planOverview
	if restoredCopy.Code != 200 || json.Unmarshal(restoredCopy.Body.Bytes(), &resumed) != nil || resumed.Directory == "" || resumed.Directory == w.Directory {
		t.Fatal(restoredCopy.Code, restoredCopy.Body.String())
	}
	if r := restoredCall("save", number(check), 0, false); r.Code == 200 {
		t.Fatal("old request borrowed another copy")
	}
	publish := managerHTTP(restored, taskSetsPath, taskSetRequest{ServiceInfo: recovered.info, Caller: caller, Action: "save", SourceSeq: snapshot.LatestSeq, Delete: []string{"tasks/test.md"}})
	if publish.Code != 200 {
		t.Fatal(publish.Code, publish.Body.String())
	}
	if got := taskPlanCard(t, restored, recovered.info, first).Edits; len(got) != 2 || got[0].SourceSeq != number(stale) || got[1].SourceSeq != snapshot.LatestSeq || got[1].Status != "published" || got[1].Version != 3 {
		t.Fatal("discarded or transferred copy still offered", got)
	}
	final, err := restored.taskSets.Read(owner, first, 3)
	if err != nil || len(final.Tasks) != 1 || !strings.HasSuffix(final.Tasks[0].Body, "-interrupted") || !bytes.Equal(final.Files["assets/data.bin"], p.Files["assets/data.bin"]) {
		t.Fatal("recovered bytes", err)
	}
	endTurn()
	if _, err := restored.taskSets.Apply(owner, "archive", localtasks.Change{ID: first, Expected: 3}, nil); err != nil {
		t.Fatal(err)
	}
	if code := reopen(); code == 200 {
		t.Fatal("reused stale revision")
	}
	// Keep the same title and all source messages. Changing any owner axis or
	// the member generation must exclude this private draft.
	msg := snapshot.Messages[len(snapshot.Messages)-1]
	for _, axis := range []string{"human", "room", "membership", "space"} {
		o := owner
		state := snapshot
		state.Members = append([]MemberState(nil), snapshot.Members...)
		switch axis {
		case "human":
			o.Human += "other"
		case "room":
			o.RoomInstance += "other"
		case "membership":
			state.Members[0].MembershipID += "other"
		case "space":
			o.Space += "other"
		}
		if plans := restored.visiblePlans(state, msg, o); len(plans) != 0 {
			t.Fatal(axis, plans)
		}
	}
}

func taskPlanCard(t *testing.T, m *roomManager, info ServiceInfo, id string) taskSetInteraction {
	t.Helper()
	w := managerHTTP(m, "/v1/platforms/interactions/list", platformConnectInteractionRequest{ServiceInfo: info, Caller: humanCaller})
	var result struct {
		Cards []taskSetInteraction `json:"task_sets"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	var found taskSetInteraction
	for _, c := range result.Cards {
		if c.ID == id {
			if found.ID != "" {
				t.Fatal("duplicate draft card")
			}
			found = c
		}
	}
	if found.ID == "" {
		t.Fatal("missing draft card", id)
	}
	return found
}

// The turn ends at the input snapshot. Later human messages must not
// redirect creation, replies, launch, or retries of a previously saved card.
func TestTaskPlanTurnDefaults(t *testing.T) {
	m, in, _, _ := builtinRoomFixture(t)
	m.config.unifiedInputs = true
	ensureAssistant(t, m)
	source := assistantSummary(t, m)
	svc := openRoomOK(t, m, source, "open-dm")
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	member := snapshot.Members[0]
	if _, err := svc.control(t.Context(), apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
		t.Fatal(err)
	}
	caller := agentCaller(member.AgentID, member.MembershipID)
	managedPost(t, m, svc, "建一份导出计划")
	managedPost(t, m, svc, "另一条排队的消息")
	plan := localtasks.Plan{Document: localtasks.Document{Title: "导出"}, Tasks: []localtasks.PlanTask{{Key: "api", Document: localtasks.Document{Title: "API", Body: "CSV"}}}}
	create := taskSetRequest{ServiceInfo: svc.info, Caller: caller, Action: "create", Plan: &plan}
	end := svc.planCopies.begin(t.Context(), 0, 1)
	first := managerHTTP(m, taskSetsPath, create)
	if first.Code != 200 {
		t.Fatal(first.Code, first.Body.String())
	}
	if retry := managerHTTP(m, taskSetsPath, create); retry.Code != 200 || retry.Body.String() != first.Body.String() {
		t.Fatal("create retry", retry.Body.String())
	}
	plan.Title = "替换"
	if w := managerHTTP(m, taskSetsPath, create); w.Code != 409 {
		t.Fatal("changed draft retry", w.Code, w.Body.String())
	}
	plan.Title = "导出"
	fix := create
	fix.Operation, fix.SourceSeq = "export-fix", 1
	plan.Tasks[0].Body = "updated CSV"
	if w := managerHTTP(m, taskSetsPath, fix); w.Code != 409 || !strings.Contains(w.Body.String(), "勿换 ID") || !strings.Contains(w.Body.String(), "send") {
		t.Fatal("named retry created another draft", w.Code, w.Body.String())
	}
	plan.Tasks[0].Body = "CSV"
	end()
	var d localtasks.DraftReceipt
	if err := json.Unmarshal(first.Body.Bytes(), &d); err != nil || taskPlanCard(t, m, svc.info, d.ID).SourceSeq != 1 {
		t.Fatal("wrong creation request", err)
	}
	repo := in.Root.Instance + "/" + in.Root.Scope
	managedPost(t, m, svc, "计划包含哪些任务？")
	managedPost(t, m, svc, "按计划启动协作 "+repo+" 目标分支 main")
	launch := collaborationConversationRequest{ServiceInfo: svc.info, Caller: caller, Input: collaborationSelection{RepositoryURL: repo, TargetBranch: "main"}}
	const path = "/v1/collaboration/launch"
	end = svc.planCopies.begin(t.Context(), 2, 4)
	for _, w := range []*httptest.ResponseRecorder{managerHTTP(m, taskSetsPath, create), managerHTTP(m, path, launch)} {
		if w.Code != 400 || !strings.Contains(w.Body.String(), "source_seq") {
			t.Fatal("ambiguous request", w.Code, w.Body.String())
		}
	}
	end()
	end = svc.planCopies.begin(t.Context(), 2, 3)
	reply := apiRequest{ServiceInfo: svc.info, Caller: caller, ClientMessageID: "answer", Text: "API"}
	sent := managerHTTP(m, "/v1/send", reply)
	if sent.Code != 200 {
		t.Fatal(sent.Body.String())
	}
	end()
	end = svc.planCopies.begin(t.Context(), 3, 4)
	if retry := managerHTTP(m, "/v1/send", reply); retry.Code != 200 || retry.Body.String() != sent.Body.String() {
		t.Fatal("reply retry", retry.Body.String())
	}
	reply.ReplyTo = 4
	if changed := managerHTTP(m, "/v1/send", reply); changed.Code != 409 {
		t.Fatal("changed reply target", changed.Code, changed.Body.String())
	}
	snapshot, err = svc.store.LoadRoom()
	if err != nil || snapshot.LatestSeq != 5 || snapshot.Messages[4].ReplyTo != 3 {
		t.Fatal("wrong reply", err, snapshot.LatestSeq)
	}
	missing := launch
	missing.OperationID = "missing-repository"
	missing.Input = collaborationSelection{SourceSeq: 4}
	w := managerHTTP(m, path, missing)
	var needs collaborationLaunchView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &needs) != nil || needs.Status != "needs_input" || len(needs.Missing) != 1 || needs.Missing[0] != "repository_url" || !strings.Contains(needs.NextAction, "send") || needs.Effects.Dispatch != "not_started" {
		t.Fatal("bound plan missing repository", w.Code, w.Body.String())
	}
	// Neither an Agent reply nor a missing message may fall back to the
	// unique human request. Both must give the same recovery instructions.
	var denial string
	for _, seq := range []uint64{5, 99} {
		wrong := launch
		wrong.OperationID = "plan-export-launch-1"
		wrong.Input.SourceSeq = seq
		w := managerHTTP(m, path, wrong)
		var failure apiError
		if w.Code != http.StatusForbidden || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Code != "identity" || failure.Field != "source_seq" || failure.Outcome != "not_applied" {
			t.Fatal("wrong startup source", w.Code, w.Body.String())
		}
		got := failure.cliError().Error()
		if !strings.Contains(got, "省略 source_seq") || strings.Contains(got, "snapshot identity mismatch") || denial != "" && denial != got {
			t.Fatal(got)
		}
		if _, err := os.Stat(m.collaborationStartupPath(wrong.OperationID)); !os.IsNotExist(err) {
			t.Fatal("unexpected startup after source rejection", err)
		}
		denial = got
	}
	start := managerHTTP(m, path, launch)
	var card collaborationStartup
	if start.Code != 200 || json.Unmarshal(start.Body.Bytes(), &card) != nil || card.ID == "" || card.SourceSeq != 4 || card.Status != "waiting" || card.Selection.Root.Scope != d.ID {
		t.Fatal("wrong startup", start.Code, start.Body.String())
	}
	end()
	launch.Input.SourceSeq = 4
	if retry := managerHTTP(m, path, launch); retry.Code != 200 || retry.Body.String() != start.Body.String() {
		t.Fatal("launch replay", retry.Body.String())
	}
	launch.Input.TargetBranch = "other"
	if w := managerHTTP(m, path, launch); w.Code != 409 {
		t.Fatal("changed startup", w.Code, w.Body.String())
	}

	// A planning request can refer to a prior plan and still request a new
	// draft. Its flag is part of the send identity and never permits launch.
	planning := apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: "another-plan", Text: "参考刚才的方案另建一份", ReplyTo: 1, PlanTasks: true}
	for range 2 {
		if w := managerHTTP(m, "/v1/send", planning); w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	planning.PlanTasks = false
	if w := managerHTTP(m, "/v1/send", planning); w.Code != 409 {
		t.Fatal("different intent reused original send", w.Code, w.Body.String())
	}
	snapshot, err = svc.store.LoadRoom()
	if err != nil || snapshot.LatestSeq != 6 || !snapshot.Messages[5].PlanTasks || snapshot.Messages[5].Text != planning.Text {
		t.Fatal("missing draft request", err)
	}
	id := MemberIdentity{RoomIdentity: svc.info.RoomIdentity, AgentID: caller.ID, MembershipID: caller.MembershipID}
	hint := snapshot.planInputHint(snapshot.Messages[5], id, true)
	if ref := snapshot.TaskPlans[6]; ref.ID != d.ID || ref.Version != 1 || !strings.Contains(hint, "tasks create") || !strings.Contains(hint, "open --edit") {
		t.Fatal("planning request lost its target or actions", ref, hint)
	}
	if strings.Contains(snapshot.planInputHint(snapshot.Messages[5], id, false), "--edit") {
		t.Fatal("restricted member offered a writable copy")
	}
	launch.Input.SourceSeq = 6
	if w := managerHTTP(m, path, launch); w.Code != 400 || !strings.Contains(w.Body.String(), "仅请求规划任务") {
		t.Fatal("draft request allowed startup", w.Code, w.Body.String())
	}
	prepare := collaborationStartupRequest{
		ServiceInfo: ServiceInfo{RoomIdentity: source.RoomIdentity, ServiceEpoch: m.epoch},
		Caller:      humanCaller, OperationID: "draft-is-not-startup",
		Input: &collaborationSelection{SourceSeq: 6, TaskSet: d.ID, TaskVersion: 1, RepositoryURL: repo, TargetBranch: "main"}}
	if _, err := m.controlCollaborationStartup(t.Context(), prepare, "startup"); err == nil || !strings.Contains(err.Error(), "仅请求规划任务") {
		t.Fatal("sidebar accepted planning as launch authorization", err)
	}
	end = svc.planCopies.begin(t.Context(), 5, 6)
	plan.Title, create.Operation = "导出", "another"
	another := managerHTTP(m, taskSetsPath, create)
	end()
	var latest localtasks.DraftReceipt
	if another.Code != 200 || json.Unmarshal(another.Body.Bytes(), &latest) != nil || latest.ID == "" || latest.ID == d.ID {
		t.Fatal("separate draft", another.Code, another.Body.String())
	}
	// An unquoted planning follow-up must select the new draft, even when
	// its creation request explicitly referred to the older one.
	revision := apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: "revise", Text: "把 api 改得详细一点", PlanTasks: true}
	if w := managerHTTP(m, "/v1/send", revision); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	snapshot, err = svc.store.LoadRoom()
	if err != nil || snapshot.TaskPlans[7].ID != latest.ID || !strings.Contains(snapshot.planInputHint(snapshot.Messages[6], id, true), "open --edit") {
		t.Fatal("wrong revision target", err, snapshot.TaskPlans[7])
	}
	// A named create retried during a later revision must not silently
	// acquire a new source and create a duplicate.
	end = svc.planCopies.begin(t.Context(), 6, 7)
	defer end()
	if w := managerHTTP(m, taskSetsPath, create); w.Code != 400 || !strings.Contains(w.Body.String(), "tasks open") {
		t.Fatal("old create ID rebound", w.Code, w.Body.String())
	}
	create.SourceSeq = 6
	if retry := managerHTTP(m, taskSetsPath, create); retry.Code != 200 || retry.Body.String() != another.Body.String() {
		t.Fatal("old create receipt", retry.Body.String())
	}
}
