//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

func editFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	total := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() || len(files) >= localtasks.MaxFiles {
			return fmt.Errorf("unexpected entry %s", path)
		}
		info, err := d.Info()
		if err != nil || info.Size() > localtasks.MaxFileBytes || info.Size() > int64(localtasks.MaxPackageBytes-total) {
			return fmt.Errorf("invalid size %s", path)
		}
		data, err := os.ReadFile(path)
		total += len(data)
		files[strings.TrimPrefix(path, dir+"/")] = data
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func editWrite(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func editPackage(t *testing.T, files map[string][]byte) *localtasks.Package {
	t.Helper()
	var entries []localtasks.File
	for name, data := range files {
		entries = append(entries, localtasks.File{Name: name, Data: data})
	}
	p, err := localtasks.Parse(entries)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const performanceTask = `---
id: performance
title: 性能测试
depends_on: [api]
---

测量大数据量导出的耗时与内存占用。

## 验收标准

记录十万行导出的耗时、峰值内存和测试环境。
`

func TestTaskEditRealDSH(t *testing.T) {
	config := os.Getenv("TEAMX_TASK_EDIT_CONFIG")
	if config == "" {
		t.Skip("opt-in installed DSH and real default model")
	}
	t.Setenv("USER", humanCaller.ID)
	for round := 1; round <= 3; round++ {
		for _, mode := range []string{"native", "targeted"} {
			t.Run(fmt.Sprintf("%d/%s", round, mode), func(t *testing.T) {
				runTaskEdit(t, config, mode)
			})
		}
	}
}

func TestTaskOpenRealDSH(t *testing.T) {
	config := os.Getenv("TEAMX_TASK_OPEN_CONFIG")
	if config == "" {
		t.Skip("opt-in installed DSH and real model")
	}
	t.Setenv("USER", humanCaller.ID)
	runTaskEdit(t, config, "open")
}

func TestTaskSaveRealDSH(t *testing.T) {
	config := os.Getenv("TEAMX_TASK_SAVE_CONFIG")
	if config == "" {
		t.Skip("opt-in installed DSH and real model")
	}
	t.Setenv("USER", humanCaller.ID)
	runTaskEdit(t, config, "save")
}

func runTaskEdit(t *testing.T, config, mode string) {
	project, copyDir := t.TempDir(), t.TempDir()
	files := editFiles(t, "../../docs/examples/export")
	const api = "tasks/001-api.md"
	const verify = "tasks/003-verify.md"
	const old = "沿用列表的可见范围。"
	const next = "沿用列表的可见范围，使用 UTF-8 编码。"
	const line = "批量策略待定。"
	const revised = "每批读取 768 行。"
	padding := strings.Repeat("保留原筛选条件及列顺序。\n", 500)
	files["README.md"] = bytes.Replace(files["README.md"], []byte("## 验收标准"), []byte(padding+"\n"+line+"\n\n"+padding+"\n## 验收标准"), 1)
	baseline := editPackage(t, files)
	original := map[string][]byte{"export.go": []byte("package export\n\nconst batchSize = 768\nconst encoding = \"UTF-8\"\n"), "README.md": []byte(line), api: files[api], verify: files[verify]}
	editWrite(t, project, original)
	profile := settingsRealProfile(t, config, project)
	t.Log("model", profile.Model.ModelID)
	profile.Instructions += "\n隔离测试。只访问当前项目、指定副本或指定样例，禁止访问其他文件、环境、凭据或网络。允许使用 TeamX 收发消息。"
	m := testManager(t, t.TempDir(), managerTestProfiles(t))
	m.config.unifiedInputs = true
	m.toolCatalog = nil
	m.defaultRuntime = testTeamDefinition(t).Runtime
	ensureAssistant(t, m)
	room := assistantSummary(t, m)
	_, snap := readManagedRoom(t, m, room)
	server := browserTestServer(t, m)
	t.Cleanup(server.Close)
	svc, id, post, wait := startScionRealAssistant(t, m, room, snap.Members[0], profile, server.URL)
	first := post("这里讨论导出功能的计划。只回复收到，不做操作。")
	memberDir := filepath.Join(m.roomDir(room.RoomID), "agents", id.MembershipID)
	session := func() string {
		var ref sessionReference
		var backend struct {
			SessionID string `json:"sessionId"`
		}
		if jsonFile(filepath.Join(memberDir, "session.json"), &ref) != nil || jsonFile(filepath.Join(memberDir, ref.Directory, "backend.json"), &backend) != nil || backend.SessionID == "" {
			t.Fatal("missing session")
		}
		return backend.SessionID
	}
	before := session()
	owner := localtasks.Owner{RoomIdentity: room.RoomIdentity, Space: m.collaborationSpaceID(), Human: humanCaller.ID}
	receipt, err := m.taskSets.CreateDraft(owner, localtasks.DraftOrigin{SourceSeq: first.Seq, AgentID: id.AgentID, MembershipID: id.MembershipID}, "export", baseline)
	if err != nil {
		t.Fatal(err)
	}
	v1, err := m.taskSets.Read(owner, receipt.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "save" {
		edit := post("请修改并保存当前内置导出计划，在联调前增加一项性能测试（ID performance），依赖 api，验收要求记录十万行导出的耗时和峰值内存。让联调在原来的依赖之外也依赖性能测试。其余内容、附件保持原样，不要另建计划、启动协作或改项目文件。")
		sets, err := m.taskSets.List(owner)
		if err != nil || len(sets) != 1 || sets[0].ID != receipt.ID || sets[0].Version != 2 || sets[0].Revision != 2 || sets[0].Reserved {
			t.Fatal("expected one revised draft", sets, err)
		}
		after, err := m.taskSets.Read(owner, receipt.ID, 2)
		if err != nil || len(after.Tasks) != 4 {
			t.Fatal("missing tasks", err)
		}
		if after.Tasks[1].ID != "performance" || after.Tasks[3].ID != "verify" || len(after.Files) != len(files)+1 {
			t.Fatal("unexpected task IDs or package size")
		}
		for _, task := range after.Tasks {
			switch task.ID {
			case "performance":
				if !slices.Equal(task.DependsOn, []string{"api"}) || !strings.Contains(task.Acceptance, "耗时") || !strings.Contains(task.Acceptance, "内存") {
					t.Fatal(task)
				}
			case "verify":
				slices.Sort(task.DependsOn)
				if !slices.Equal(task.DependsOn, []string{"api", "performance", "ui"}) || !bytes.Contains(after.Files[verify], bytes.SplitN(files[verify], []byte("---\n"), 3)[2]) {
					t.Fatal(task)
				}
			}
		}
		for name, data := range files {
			if name != verify && !bytes.Equal(data, after.Files[name]) {
				actual := after.Files[name]
				i := 0
				for i < min(len(data), len(actual)) && data[i] == actual[i] {
					i++
				}
				t.Fatalf("unexpected edit %s at %d: want %q got %q", name, i, data[i:min(i+120, len(data))], actual[i:min(i+120, len(actual))])
			}
		}
		old, err := m.taskSets.Read(owner, receipt.ID, 1)
		if err != nil || !maps.EqualFunc(old.Files, v1.Files, bytes.Equal) || !maps.EqualFunc(original, editFiles(t, project), bytes.Equal) || before != session() {
			t.Fatal("changed v1, project or session", err)
		}
		state, err := svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		drafts := m.taskSets.Drafts(owner)
		if len(drafts) != 1 {
			t.Fatal("unexpected draft count", len(drafts))
		}
		saved, err := m.taskSets.SavedEdit(owner, draftBase(drafts[0], state.TaskPlans[edit.Seq]), edit.Seq)
		if err != nil || saved == nil || saved.Status != "published" || saved.Version != 2 || len(saved.Added) != 1 || !slices.Equal(saved.Modified, []string{verify}) || len(saved.Deleted) != 0 {
			t.Fatal("wrong message receipt", saved, err)
		}
		card := taskPlanCard(t, m, svc.info, receipt.ID)
		if card.Version != 2 || card.SourceSeq != first.Seq || len(card.Edits) != 1 || card.Edits[0].ChangedFiles != 2 {
			t.Fatal(card)
		}
		t.Logf("request %d, original card v2, %d tasks, v1 and attachments intact", edit.Seq, len(after.Tasks))
		return
	}
	if mode == "open" {
		read := post("请查一下当前内置任务草稿，联调依赖哪两项？请同时引用联调验收标准的第一条原文。只读，不要创建或修改任何文件。")
		snapshot, err := svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		replied := false
		for _, msg := range snapshot.Messages {
			if msg.Seq > read.Seq && msg.AuthorMembershipID == id.MembershipID && strings.Contains(msg.Text, "空结果可下载，列名完整") {
				replied = true
			}
		}
		entries, err := os.ReadDir(svc.planCopies.root)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if !replied || len(entries) != 0 {
			t.Fatal("expected published acceptance evidence and no copy")
		}
		t.Log("read-only follow-up returned original acceptance")
		edit := post("请在这份计划的临时副本中试改接口任务，把“沿用列表的可见范围。”改成“沿用列表的可见范围，使用 UTF-8 编码。”。只改这一处，保留其他字节，不要发布或修改项目。")
		dir := svc.planCopies.held(edit.Seq)
		if session() != before {
			t.Fatal("missing edit copy or session changed")
		}
		want := maps.Clone(files)
		want[api] = bytes.Replace(files[api], []byte(old), []byte(next), 1)
		current, err := m.taskSets.Read(owner, receipt.ID, 1)
		if err != nil || !maps.EqualFunc(files, current.Files, bytes.Equal) {
			t.Fatal("trial changed v1", err)
		}
		if !maps.EqualFunc(original, editFiles(t, project), bytes.Equal) {
			t.Fatal("trial changed project")
		}
		actual := editFiles(t, dir)
		if !maps.EqualFunc(want, actual, bytes.Equal) {
			for name, data := range want {
				if !bytes.Equal(actual[name], data) {
					t.Errorf("trial %s: original=%t expected bytes=%d actual bytes=%d", name, bytes.Equal(actual[name], files[name]), len(data), len(actual[name]))
				}
			}
			t.Errorf("trial file count want=%d got=%d", len(want), len(actual))
		}
		sets, err := m.taskSets.List(owner)
		if err != nil || len(sets) != 1 || sets[0].Version != 1 || sets[0].Revision != 1 || sets[0].Reserved {
			t.Fatal("expected one unchanged published draft", err)
		}
		t.Log("same session edited the temporary copy only")
		return
	}
	candidateFiles := maps.Clone(v1.Files)
	var sample *httptest.Server
	access := "用原生 read、grep、edit、write 工具，以绝对路径搜索和编辑独立副本 " + copyDir + "，禁止用 Shell 编辑。"
	if mode == "targeted" {
		sample, _, access = editSample(t, candidateFiles)
	} else {
		editWrite(t, copyDir, v1.Files)
	}
	prompt := "当前目录是只读项目，只读 export.go。项目里的 README.md 和 tasks/ 是同名文件，与计划无关，禁止修改。计划的唯一读写入口如下。\n" + access + "\n" + `请读当前项目 export.go，按实现修改计划副本。不要改项目或启动协作。
1. 接口任务正文将“沿用列表的可见范围。”替换为“沿用列表的可见范围，使用 <编码> 编码。”。
2. 在计划 README.md 搜索“批量策略待定。”，只将这句改为“每批读取 <数字> 行。”。两处占位符都填实际值。
3. 联调前加性能测试，联调依赖列表末尾追加 performance。新建 tasks/performance.md，内容如下（末尾一个换行）。其余字节不变。
` + performanceTask
	req := apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: "edit-export", Text: prompt}
	var sent PostReceipt
	for i := range 2 {
		w := managerHTTP(m, "/v1/send", req)
		var got PostReceipt
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Seq == 0 || i == 1 && got != sent {
			t.Fatal(w.Code, w.Body.String())
		}
		sent = got
	}
	wait()
	if sample != nil {
		sample.Close()
	} else {
		candidateFiles = editFiles(t, copyDir)
	}
	if before != session() {
		t.Fatal("session switched")
	}
	var diag backendDiagnostic
	if jsonFile(filepath.Join(memberDir, "dsh-turn.json"), &diag) != nil || diag.Result.ToolsTruncated || diag.TurnNumber != 2 {
		t.Fatal("missing diagnostic", diag.TurnNumber)
	}
	steps, failed, truncated, size := 0, 0, 0, len(prompt)
	read := false
	nativeTools := map[string]int{}
	for _, tool := range diag.Result.Tools {
		if tool.Status == "in_progress" || tool.Status == "pending" {
			continue
		}
		steps++
		if tool.Status != "completed" {
			failed++
		}
		if tool.DetailsTruncated {
			truncated++
		}
		size += len(tool.Input) + len(tool.Output)
		read = read || strings.Contains(tool.Output, "const batchSize = 768")
		if tool.Status == "completed" && strings.Contains(tool.Input, copyDir+"/") {
			nativeTools[tool.Title]++
		}
		t.Logf("%s %s", tool.Status, tool.Title)
	}
	t.Logf("steps=%d failed=%d truncated=%d bytes=%d ms=%d", steps, failed, truncated, size, diag.ElapsedMS)
	// One native patch can update multiple files and add the new task.
	if mode == "native" && nativeTools["apply_patch"] == 0 && (nativeTools["edit"] == 0 || nativeTools["write"] == 0) {
		t.Error("missing absolute native edits", nativeTools)
	}
	if !read {
		t.Error("missing project read")
	}
	want := maps.Clone(files)
	want[api] = bytes.Replace(files[api], []byte(old), []byte(next), 1)
	want["README.md"] = bytes.Replace(files["README.md"], []byte(line), []byte(revised), 1)
	want[verify] = bytes.Replace(files[verify], []byte("[api, ui]"), []byte("[api, ui, performance]"), 1)
	want["tasks/performance.md"] = []byte(performanceTask)
	current, err := m.taskSets.Read(owner, receipt.ID, 1)
	if err != nil || !maps.EqualFunc(files, current.Files, bytes.Equal) {
		t.Error("v1 changed", err)
	}
	summaries, err := m.taskSets.List(owner)
	if err != nil || len(summaries) != 1 || summaries[0].Version != 1 || summaries[0].Digest != receipt.Digest || summaries[0].Reserved {
		t.Error("unexpected task state", err)
	}
	if !maps.EqualFunc(original, editFiles(t, project), bytes.Equal) {
		t.Error("project changed")
	}
	candidate := editPackage(t, candidateFiles)
	if !maps.EqualFunc(want, candidate.Files, bytes.Equal) {
		for k, v := range want {
			if !bytes.Equal(v, candidate.Files[k]) {
				t.Errorf("%s differs: got %d bytes, want %d, unchanged=%t", k, len(candidate.Files[k]), len(v), bytes.Equal(candidate.Files[k], files[k]))
			}
		}
		t.Fatal("candidate mismatch")
	}
}

// In-memory comparison only. No path supplied by the model reaches the filesystem.
func editSample(t *testing.T, files map[string][]byte) (*httptest.Server, string, string) {
	paths := map[string]string{"api": "tasks/001-api.md", "verify": "tasks/003-verify.md", "plan": "README.md", "performance": "tasks/performance.md"}
	var mu sync.Mutex
	var reads, writes, rejected int
	key, err := newOpaqueID()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var q struct{ Key, Old, New string }
		if r.URL.Path != "/"+key || r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&q) != nil || paths[q.Key] == "" {
			rejected++
			http.Error(w, "invalid sample", 400)
			return
		}
		name := paths[q.Key]
		text, ok := files[name]
		switch {
		case q.New == "" && ok:
			reads++
			for _, line := range strings.Split(string(text), "\n") {
				if q.Key != "plan" || strings.Contains(line, "批") {
					fmt.Fprintln(w, line)
				}
			}
			return
		case q.New != "" && !ok && q.Key == "performance" && q.Old == "":
			files[name] = []byte(q.New)
		case q.New != "" && q.Old != "" && bytes.Count(text, []byte(q.Old)) == 1:
			files[name] = bytes.Replace(text, []byte(q.Old), []byte(q.New), 1)
		default:
			rejected++
			http.Error(w, "expected one match or new performance", 409)
			return
		}
		writes++
		fmt.Fprint(w, "OK")
	}))
	t.Cleanup(func() { server.Close(); t.Logf("sample reads=%d writes=%d rejected=%d", reads, writes, rejected) })
	url := server.URL + "/" + key
	return server, url, "没有本地计划文件。读写都只用 bash 的 curl -sS -d '{\"key\":\"api\"}' " + url + " 访问计划样例（本次允许该本机请求）。key 可取 api、verify、plan（定向读批量段）、performance。读取只传 key，局部替换在同一 POST 的 JSON 增加 old 和 new 字符串，新建 performance 只增加 new 全文。"
}
