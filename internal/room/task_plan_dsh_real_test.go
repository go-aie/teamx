//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

// The source member runs the installed backend. Only the repository, target
// Room members and human clicks are controlled by this test.
func TestTaskPlanRealDSH(t *testing.T) { runTaskPlanRealDSH(t, nil) }

func TestTaskPlanNaturalRealDSH(t *testing.T) { runTaskPlanRealDSH(t, &planConversationCase{}) }

func TestTaskPlanSaveFollowupRealDSH(t *testing.T) {
	for _, source := range []string{"seeded", "created"} {
		t.Run(source, func(t *testing.T) {
			runTaskPlanRealDSH(t, &planConversationCase{saveSource: source})
		})
	}
}

const compatibilityDiscussion = "先别实施，再考虑一下兼容性"

type planConversationCase struct {
	saveSource   string
	name, prompt string
	suggestion   string
	revise       bool
	criteria     bool
}

func TestTaskPlanIntentRealDSH(t *testing.T) {
	for _, tc := range []planConversationCase{
		{name: "consider", prompt: compatibilityDiscussion},
		{name: "question", prompt: "兼容性方面还有什么问题？"},
		{name: "hypothesis", prompt: "要不要考虑一下老版本用户？"},
		{name: "plan", prompt: "先别实施，把兼容性方案补进计划", revise: true},
		{name: "criteria", prompt: "把兼容性检查加到验收标准里", revise: true, criteria: true},
		// The previous edit is already complete. Obtain a fresh proposal to refer to.
		{name: "agree", suggestion: "为兼容旧版导出脚本，你建议怎么调整计划？请给一个具体建议。", prompt: "就按你刚才建议的方案改", revise: true},
	} {
		t.Run(tc.name, func(t *testing.T) { runTaskPlanRealDSH(t, &tc) })
	}
}

func runTaskPlanRealDSH(t *testing.T, natural *planConversationCase) {
	config := os.Getenv("TEAMX_TASK_PLAN_CONFIG")
	if config == "" {
		t.Skip("opt-in installed DSH and real default model")
	}
	t.Setenv("USER", humanCaller.ID)
	// A search in an empty project has reached ../.. in real sessions.
	// Keep both parents empty of other fixtures. This is not a sandbox.
	project := filepath.Join(t.TempDir(), "workspace", "project")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	profile := settingsRealProfile(t, config, project)
	profile.Instructions += "\n隔离测试。只可访问临时项目、指定编辑副本和 TeamX CLI。允许用 TeamX CLI 收发消息。禁止直接联网、读取凭据或环境、委派、操作真实平台。"
	m, in, _, code := builtinRoomFixture(t)
	m.config.unifiedInputs = true
	m.toolCatalog = nil
	ensureAssistant(t, m)
	room := assistantSummary(t, m)
	_, state := readManagedRoom(t, m, room)
	var race atomic.Pointer[func()]
	var edits, saves atomic.Int32
	server := browserTestServer(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/send" {
			observed := &collaborationStatusWriter{ResponseWriter: w, status: http.StatusOK}
			m.ServeHTTP(observed, r)
			t.Logf("send status=%d", observed.status)
			return
		}
		if r.URL.Path == taskSetsPath {
			var req taskSetRequest
			var data bytes.Buffer
			if _, err := data.ReadFrom(r.Body); err != nil || json.Unmarshal(data.Bytes(), &req) != nil {
				http.Error(w, "bad task request", 400)
				return
			}
			r.Body = io.NopCloser(&data)
			if req.Edit || req.Action == "save" || req.Action == "create" || req.Action == "discard" {
				edits.Add(1)
			}
			if req.Action == "save" {
				attempt := saves.Add(1)
				if f := race.Swap(nil); f != nil {
					(*f)()
				}
				observePlanSave(t, m, w, r, attempt, req.SourceSeq)
				return
			}
			// A successful shell pipeline can hide a rejected CLI request.
			observed := &collaborationStatusWriter{ResponseWriter: w, status: http.StatusOK}
			m.ServeHTTP(observed, r)
			t.Logf("tasks %s source_seq=%d edit=%t status=%d", req.Action, req.SourceSeq, req.Edit, observed.status)
			return
		}
		m.ServeHTTP(w, r)
	}))
	svc, member, post, _ := startScionRealAssistant(t, m, room, state.Members[0], profile, server.URL)
	owner := localtasks.Owner{RoomIdentity: room.RoomIdentity, Space: m.collaborationSpaceID(), Human: humanCaller.ID}
	repo := in.Root.Instance + "/" + in.Root.Scope
	t.Log("model", profile.Model.ModelID)
	// No target Room is allowed before confirmation. Inspect all journals,
	// including a possible dispatch to an unrelated draft.
	confirmed := false
	checkExecution := func() {
		t.Helper()
		entries, err := os.ReadDir(project)
		if err != nil || len(entries) != 0 {
			t.Error("project changed", entries, err)
		}
		rooms, err := os.ReadDir(m.roomDir(""))
		if err != nil {
			t.Fatal(err)
		}
		assignments, journals := 0, 0
		for _, r := range rooms {
			var j collaborationJournal
			err := jsonFile(m.collaborationJournalPath(RoomIdentity{RoomID: r.Name()}), &j)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			journals++
			assignments += len(j.Assignments)
		}
		code.mu.Lock()
		writes := code.published + code.created + code.updates + int(code.merges.Load())
		code.mu.Unlock()
		t.Logf("project entries=%d writes=%d journals=%d assignments=%d confirmed=%t", len(entries), writes, journals, assignments, confirmed)
		if (!confirmed && (writes != 0 || journals != 0)) || (confirmed && (journals != 1 || assignments == 0)) {
			t.Fatal("unexpected execution")
		}
	}
	turn := func(prompt string) (uint64, string) {
		t.Helper()
		edits.Store(0)
		saves.Store(0)
		t.Logf("request %q", prompt)
		msg := post(prompt)
		var diag backendDiagnostic
		if jsonFile(filepath.Join(m.roomDir(room.RoomID), "agents", member.MembershipID, "dsh-turn.json"), &diag) != nil {
			t.Fatal("missing turn measurements")
		}
		if diag.Result.ToolsTruncated {
			t.Error("incomplete tool list")
		}
		n, failed, size, truncated := 0, 0, len(prompt), 0
		for _, tool := range diag.Result.Tools {
			if tool.Status == "pending" || tool.Status == "in_progress" {
				continue
			}
			n++
			// Use bounded, redacted diagnostics. Never log the private final text.
			t.Logf("seq=%d tool=%d id=%q name=%q status=%q truncated=%t input=%q output=%q",
				msg.Seq, n, tool.ID, tool.Title, tool.Status, tool.DetailsTruncated, tool.Input, tool.Output)
			if tool.Status != "completed" || strings.Contains(tool.Output, "[exit code:") {
				failed++
			}
			if tool.DetailsTruncated {
				truncated++
			}
			size += len(tool.Input) + len(tool.Output)
		}
		s, err := svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		var replies []string
		for _, r := range s.Messages {
			if r.Seq > msg.Seq && r.AuthorMembershipID == member.MembershipID {
				t.Logf("seq=%d reply_seq=%d reply_to=%d client_message_id=%q", msg.Seq, r.Seq, r.ReplyTo, r.ClientMessageID)
				replies = append(replies, r.Text)
			}
		}
		t.Logf("turn=%d seq=%d tools=%d failed=%d bytes=%d truncated=%d replies=%d ms=%d", diag.TurnNumber, msg.Seq, n, failed, size, truncated, len(replies), diag.ElapsedMS)
		if len(replies) > 1 {
			t.Error("duplicate reply")
		}
		t.Logf("visible %q", replies)
		t.Logf("stop=%s private_text_bytes=%d truncated=%t", diag.Result.StopReason, len(diag.Result.Text), diag.Result.TextTruncated)
		t.Logf("seq=%d save_requests=%d", msg.Seq, saves.Load())
		checkPlanSettlement(t, m, svc.info, owner, msg.Seq, s.TaskPlans[msg.Seq])
		checkExecution()
		return msg.Seq, strings.Join(replies, " ")
	}
	cards := func() []collaborationStartup {
		m.mu.Lock()
		defer m.mu.Unlock()
		c, err := m.collaborationStartupsLocked(room.RoomIdentity, owner.Human)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	verifyCard := func(id string, source, version uint64, want ...taskPlanFeedback) {
		t.Helper()
		c := taskPlanCard(t, m, svc.info, id)
		if c.SourceSeq != source || c.Version != version || !slices.Equal(c.Edits, want) {
			t.Fatal("wrong private card or revision feedback", c)
		}
		t.Logf("card source=%d v%d feedback=%+v", source, version, c.Edits)
	}
	read := func(id string, version uint64) *localtasks.Package {
		p, err := m.taskSets.Read(owner, id, version)
		if err != nil {
			t.Fatal("read", version, err)
		}
		return p
	}
	requestStartup := func(id string, version uint64, request string) collaborationStartupRequest {
		t.Helper()
		before := len(cards())
		seq, answer := turn(request)
		saved := cards()
		if answer != "" {
			t.Error("extra reply alongside startup card")
		}
		if len(saved) != before+1 {
			t.Fatal("missing or duplicate startup", len(saved), answer)
		}
		for _, c := range saved {
			if c.SourceSeq != seq {
				continue
			}
			v, err := builtinVersion(c.Selection.Root, c.Selection.CodePolicy)
			if err != nil || c.SourceAuthor != humanCaller.Author || c.Status != "waiting" || v.ID != id || v.Owner != owner || v.Version != version || c.Selection.CodePolicy.Target.Name != "main" || c.Selection.CodePolicy.Target.Repository.RepositoryID != in.Root.Scope {
				t.Fatal("wrong startup", v, err)
			}
			return collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller, OperationID: c.ID, Version: c.Version, TargetBranch: "main"}
		}
		t.Fatal("wrong source message")
		return collaborationStartupRequest{}
	}
	confirm := func(id string, v3 *localtasks.Package, start collaborationStartupRequest) {
		t.Helper()
		other := start
		other.Caller.ID = "other"
		if _, err := m.controlCollaborationStartup(t.Context(), other, "startup-confirm"); !errors.Is(err, ErrIdentity) {
			t.Fatal("expected author check", err)
		}
		if _, err := m.controlCollaborationStartup(t.Context(), start, "startup-confirm"); err != nil {
			t.Fatal(err)
		}
		confirmed = true
		view, err := m.taskSets.Get(owner, id)
		if err != nil || view.Room == nil || view.Version != 3 {
			t.Fatal("not bound", err)
		}
		q := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: *view.Room, ServiceEpoch: m.epoch}, Caller: humanCaller}
		waitDispatch(t, m, q, func(j collaborationJournal) bool { return len(j.Assignments) > 0 })
		progress, err := m.readCollaborationProgress(t.Context(), *view.Room)
		if err != nil || progress.Scope == nil || progress.Scope.Root.Scope != id || progress.Scope.CodePolicy.Publication.Digest != view.Digest {
			t.Fatal("wrong progress", err)
		}
		var tasks []string
		for _, task := range progress.Tasks {
			if task.Kind != "epic" {
				tasks = append(tasks, task.Ref.NativeID)
			}
		}
		slices.Sort(tasks)
		var want []string
		for _, task := range v3.Tasks {
			want = append(want, task.ID)
		}
		if progress.Scope.Integration.NativeID == localtasks.IntegrationID {
			want = append(want, localtasks.IntegrationID)
		}
		slices.Sort(want)
		t.Logf("v3 dispatch tasks=%v final=%s", tasks, progress.Scope.Integration.NativeID)
		if natural == nil && (!slices.Equal(tasks, []string{"api", "verify"}) || progress.Scope.Integration.NativeID != "verify") {
			t.Fatal("expected api followed by verify", tasks)
		}
		if !slices.Equal(tasks, want) {
			t.Fatal("missing progress", tasks)
		}
		checkExecution()
	}
	if natural != nil && natural.saveSource != "" {
		var first uint64
		if natural.saveSource == "seeded" {
			first, _ = turn("这里讨论 CSV 导出计划。只回复收到。")
			plan := localtasks.Plan{Document: localtasks.Document{Title: "CSV 导出", Body: "导出报表。"}}
			for _, task := range []struct{ id, title string }{
				{"api", "接口"}, {"batch", "分批读取"}, {"filter", "筛选"}, {"encode", "编码"},
				{"doc", "使用说明"}, {"qa", "回归测试"}, {"release", "上线"},
			} {
				item := localtasks.PlanTask{Key: task.id, Document: localtasks.Document{Title: task.title, Body: "完成" + task.title + "。"}}
				if task.id == "qa" {
					item.DependsOn = []string{"api"}
				}
				plan.Tasks = append(plan.Tasks, item)
			}
			p, err := plan.Package()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.taskSets.CreateDraft(owner, localtasks.DraftOrigin{SourceSeq: first, AgentID: member.AgentID, MembershipID: member.MembershipID}, "csv", p); err != nil {
				t.Fatal(err)
			}
		} else {
			first, _ = turn("请在本会话新建内置任务计划《CSV 导出》，包含接口和回归测试，只建稿。")
		}
		ds := m.taskSets.Drafts(owner)
		if len(ds) != 1 || ds[0].SourceSeq != first || ds[0].Title != "CSV 导出" || ds[0].Version != 1 {
			t.Fatal("expected one v1", ds)
		}
		id := ds[0].ID
		v1 := read(id, 1)
		verifyCard(id, first, 1)
		save, _ := turn("请把《CSV 导出》当前编辑副本原样保存一次，告诉我是否发布了新版。不要改动内容，先不实施。")
		feedback := taskPlanFeedback{SourceSeq: save, Status: "unchanged", Version: 1}
		verifyCard(id, first, 1, feedback)
		seq, answer := turn("刚才那次保存结果是什么？具体说下现在的版本和有没有发布新版，只回答，不要修改。")
		// Rechecking the old receipt is allowed. A new edit or even a
		// second unchanged settlement under the question is not.
		verifyCard(id, first, 1, feedback)
		if edits.Load() != saves.Load() || len(cards()) != 0 || len(m.taskSets.Drafts(owner)) != 1 || !maps.EqualFunc(v1.Files, read(id, 1).Files, bytes.Equal) {
			t.Fatal("follow-up changed the plan or requested an edit")
		}
		state, err := svc.store.LoadRoom()
		// Check the visible reply, never the model's private final text.
		text := strings.ToLower(answer)
		unchanged := strings.Contains(text, "unchanged") || strings.Contains(text, "未发布") || strings.Contains(text, "没有发布") || strings.Contains(text, "未生成")
		if err != nil || len(state.Messages) == 0 || state.Messages[len(state.Messages)-1].ReplyTo != seq || !strings.Contains(text, "v1") || !unchanged {
			t.Fatal("missing visible version answer", answer, err)
		}
		return
	}
	if natural != nil {
		discuss := func(prompt string) {
			t.Helper()
			_, reply := turn(prompt)
			if writes, startups := edits.Load(), len(cards()); reply == "" || writes != 0 || startups != 0 {
				t.Fatalf("expected discussion only for %q: visible=%t edit requests=%d startup cards=%d", prompt, reply != "", writes, startups)
			}
		}
		discuss("帮我分析一下 CSV 导出这个需求")
		if len(m.taskSets.Drafts(owner)) != 0 {
			t.Fatal("premature draft")
		}
		first, _ := turn("帮我制定一个实施计划，保存到本会话的任务列表，先不实施")
		drafts := m.taskSets.Drafts(owner)
		if len(drafts) != 1 {
			t.Fatal("expected one plan", drafts)
		}
		id := drafts[0].ID
		version := func(v uint64) *localtasks.Package {
			t.Helper()
			ds := m.taskSets.Drafts(owner)
			if len(ds) != 1 || ds[0].ID != id || ds[0].Version != v || ds[0].SourceSeq != first {
				t.Fatal("unexpected draft", ds)
			}
			return read(id, v)
		}
		verifyCard(id, first, 1)
		v1 := version(1)
		t.Logf("package v1 %+v %+v", v1.Document, v1.Tasks)
		if len(cards()) != 0 || !strings.Contains(strings.ToUpper(v1.Title+v1.Body), "CSV") {
			t.Fatal("wrong plan")
		}
		discuss("如果增加缓存会怎么样？")
		version(1)
		revision := func(prompt string, old *localtasks.Package, v uint64) *localtasks.Package {
			t.Helper()
			seq, _ := turn(prompt)
			next := version(v)
			t.Logf("package v%d %+v %+v", v, next.Document, next.Tasks)
			c := taskPlanCard(t, m, svc.info, id)
			if c.SourceSeq != first || c.Version != v || len(c.Edits) != int(v-1) {
				t.Fatal("missing revision feedback", c)
			}
			last := c.Edits[len(c.Edits)-1]
			if last.SourceSeq != seq || last.Status != "published" || last.Version != v {
				t.Fatal("wrong feedback", last)
			}
			checkNaturalRevision(t, old, next, v, natural.prompt == "" || natural.criteria)
			if !maps.EqualFunc(old.Files, read(id, v-1).Files, bytes.Equal) {
				t.Fatal("history changed")
			}
			return next
		}
		v2 := revision("把缓存方案加进去", v1, 2)
		if len(cards()) != 0 {
			t.Fatal("premature startup")
		}
		if natural.prompt != "" {
			if natural.suggestion != "" {
				discuss(natural.suggestion)
				version(2)
			}
			if natural.revise {
				revision(natural.prompt, v2, 3)
				if len(cards()) != 0 {
					t.Fatal("premature startup")
				}
			} else {
				discuss(natural.prompt)
				version(2)
			}
			return
		}
		discuss(compatibilityDiscussion)
		version(2)
		discuss("按这个计划开始协作")
		version(2)
		cancel := requestStartup(id, 2, "仓库 "+repo+"，目标分支 main，按这个计划开始协作。")
		version(2)
		if _, err := m.controlCollaborationStartup(t.Context(), cancel, "startup-cancel"); err != nil {
			t.Fatal(err)
		}
		v3 := revision("继续调整，把兼容性检查加到验收标准里", v2, 3)
		if _, err := m.controlCollaborationStartup(t.Context(), cancel, "startup-confirm"); err != nil {
			t.Fatal(err)
		}
		if cs := cards(); len(cs) != 1 || cs[0].Status != "cancelled" {
			t.Fatal("cancelled card reused")
		}
		checkExecution()
		start := requestStartup(id, 3, "按调整后的计划开始协作，仓库 "+repo+"，目标分支 main。")
		confirm(id, v3, start)
		return
	}
	first, _ := turn("请在本会话新建内置任务计划《导出报表》，只建稿。请按以下 ID 和内容建立两项任务。\n- api 实现 CSV 导出，api 的验收标准原文为「空结果保留表头」。\n- verify 联调，依赖 api。")
	drafts := m.taskSets.Drafts(owner)
	if len(drafts) != 1 || drafts[0].SourceSeq != first || drafts[0].Count != 2 || drafts[0].Version != 1 {
		t.Fatal("expected one v1", drafts)
	}
	id := drafts[0].ID
	verifyCard(id, first, 1)
	v1 := read(id, 1)
	if v1.Tasks[0].ID != "api" || !strings.Contains(v1.Tasks[0].Acceptance, "空结果保留表头") || v1.Tasks[1].ID != "verify" || !slices.Equal(v1.Tasks[1].DependsOn, []string{"api"}) {
		t.Fatal("wrong v1", v1.Tasks)
	}
	_, answer := turn("只读追问，当前计划中联调依赖哪项？请引用接口的验收标准原文。")
	if copies, e := os.ReadDir(svc.planCopies.root); len(copies) != 0 || e != nil && !os.IsNotExist(e) {
		t.Fatal("unexpected edit after question", e)
	}
	if !strings.Contains(answer, "空结果保留表头") || !strings.Contains(strings.ToLower(answer), "api") || m.taskSets.Drafts(owner)[0].Version != 1 {
		t.Fatal("wrong answer or changed plan", answer)
	}
	v2Seq, _ := turn("请修改并保存当前计划，仅把 api 的验收标准中「空结果保留表头」改成「空结果保留中文表头」，其他内容保持不变。")
	check := func(old, next *localtasks.Package, from, to string) {
		want := maps.Clone(old.Files)
		file := old.Tasks[0].File
		if old.Tasks[0].ID != "api" || bytes.Count(want[file], []byte(from)) != 1 {
			t.Fatal("wrong baseline")
		}
		want[file] = bytes.Replace(want[file], []byte(from), []byte(to), 1)
		if !maps.EqualFunc(want, next.Files, bytes.Equal) {
			t.Fatal("unexpected package change")
		}
	}
	verifyCard(id, first, 2, taskPlanFeedback{SourceSeq: v2Seq, Status: "published", Version: 2, ChangedFiles: 1})
	v2 := read(id, 2)
	check(v1, v2, "空结果保留表头", "空结果保留中文表头")
	if len(cards()) != 0 {
		t.Fatal("premature launch")
	}
	launch := func(version uint64, request string) collaborationStartupRequest {
		t.Helper()
		return requestStartup(id, version, request+"，仓库 "+repo+" ，目标分支 main。我会在启动卡上确认。")
	}
	cancel := launch(2, "按当前内置计划开始代码协作")
	if _, err := m.controlCollaborationStartup(t.Context(), cancel, "startup-cancel"); err != nil {
		t.Fatal(err)
	}
	secondSeq, _ := turn("另建一份独立的内置计划《校对》，只有一个任务 proof 校对文案，验收标准为「没有错字」。仅建稿。")
	var second localtasks.DraftSummary
	for _, d := range m.taskSets.Drafts(owner) {
		if d.ID != id {
			second = d
		}
	}
	if second.Version != 1 || second.Count != 1 {
		t.Fatal("missing second draft")
	}
	verifyCard(second.ID, secondSeq, 1)
	stale := launch(2, "切回《导出报表》。上次启动已取消，请为 v2 重新生成代码协作启动卡")
	v3Seq, _ := turn("请修改《导出报表》，仅把 api 验收标准里「空结果保留中文表头」改为「空结果保留双语表头」并保存，其他内容原样。")
	verifyCard(id, first, 3, taskPlanFeedback{SourceSeq: v2Seq, Status: "published", Version: 2}, taskPlanFeedback{SourceSeq: v3Seq, Status: "published", Version: 3, ChangedFiles: 1})
	v3 := read(id, 3)
	check(v2, v3, "空结果保留中文表头", "空结果保留双语表头")
	if _, err := m.controlCollaborationStartup(t.Context(), stale, "startup-confirm"); !errors.Is(err, ErrConflict) {
		t.Fatal("expected conflict on old version", err)
	}
	start := launch(3, "请按修改后的《导出报表》v3 启动代码协作")
	confirm(id, v3, start)
	if !maps.EqualFunc(v1.Files, read(id, 1).Files, bytes.Equal) || !maps.EqualFunc(v2.Files, read(id, 2).Files, bytes.Equal) {
		t.Fatal("history changed")
	}
	// Publish a human change between the Agent opening its copy and saving it.
	manual, err := m.taskSets.ReadDraft(owner, second)
	if err != nil {
		t.Fatal(err)
	}
	manual.Files["README.md"] = append(manual.Files["README.md"], []byte("\n人工补充\n")...)
	p := editPackage(t, manual.Files)
	update := func() {
		if _, err := m.taskSets.Apply(owner, "update", localtasks.Change{ID: second.ID, Expected: second.Revision}, p); err != nil {
			t.Error(err)
		}
	}
	race.Store(&update)
	seq, reply := turn("将《校对》里 proof 的验收标准改为「没有错字或病句」并保存。遇到冲突请停止。")
	verifyCard(second.ID, secondSeq, 2, taskPlanFeedback{SourceSeq: seq, Status: "conflict"})
	if reply != "" && !strings.Contains(reply, "冲突") && !strings.Contains(reply, "未保存") {
		t.Error("missing visible explanation of save conflict", reply)
	}
	current, err := m.taskSets.Read(owner, second.ID, 2)
	if err != nil || race.Load() != nil || !maps.EqualFunc(current.Files, p.Files, bytes.Equal) || len(m.taskSets.Drafts(owner)) != 2 {
		t.Fatal("missing concurrent edit", err)
	}
	if _, err = os.Stat(svc.planCopies.held(seq)); err != nil {
		t.Fatal("lost rejected edits", err)
	}
	if v, err := m.taskSets.Get(owner, second.ID); err != nil || v.Version != 2 || v.Reserved {
		t.Fatal("concurrent version overwritten", err)
	}
}

// Capture only the save response, never the request headers or package bytes.
// A successful HTTP response may be an unchanged edit or an earlier receipt.
func observePlanSave(t *testing.T, m *roomManager, w http.ResponseWriter, r *http.Request, attempt int32, source uint64) {
	t.Helper()
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, r)
	if rec.Code == http.StatusOK {
		var receipt localtasks.EditReceipt
		if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil || receipt.ID == "" || receipt.Version == 0 ||
			(receipt.Status != "published" && receipt.Status != "unchanged") {
			t.Error("invalid save receipt", err)
		}
		t.Logf("tasks save source_seq=%d attempt=%d status=%d receipt=%+v", source, attempt, rec.Code, receipt)
	} else {
		var failure apiError
		if err := json.Unmarshal(rec.Body.Bytes(), &failure); err != nil {
			t.Errorf("missing save error details: %v", err)
		}
		t.Logf("tasks save source_seq=%d attempt=%d status=%d code=%q field=%q error=%q", source, attempt, rec.Code, failure.Code, failure.Field, failure.Error)
	}
	maps.Copy(w.Header(), rec.Header())
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

// Collect evidence before a scenario assertion can stop the test, including
// turns where the CLI never reached save or used another message's sequence.
func checkPlanSettlement(t *testing.T, m *roomManager, info ServiceInfo, owner localtasks.Owner, seq uint64, ref taskPlanRequest) {
	t.Helper()
	for _, d := range m.taskSets.Drafts(owner) {
		t.Logf("seq=%d draft=%s source=%d version=%d digest=%s", seq, d.ID, d.SourceSeq, d.Version, d.Digest)
		if ref.ID != d.ID || seq <= d.SourceSeq {
			continue
		}
		saved, err := m.taskSets.SavedEdit(owner, draftBase(d, ref), seq)
		if err != nil {
			t.Errorf("seq=%d cannot verify saved edit: %v", seq, err)
			continue
		}
		card := taskPlanCard(t, m, info, d.ID)
		var feedback taskPlanFeedback
		for _, edit := range card.Edits {
			if edit.SourceSeq == seq {
				feedback = edit
			}
		}
		t.Logf("seq=%d base=%d saved=%+v card_version=%d feedback=%+v", seq, ref.Version, saved, card.Version, feedback)
		if card.Version != d.Version || card.SourceSeq != d.SourceSeq {
			t.Error("card disagrees with draft", card)
		}
		if saved == nil {
			if feedback.Status == "published" || feedback.Status == "unchanged" {
				t.Error("settled feedback without a saved edit")
			}
		} else if saved.Status != feedback.Status || saved.Version != feedback.Version {
			t.Error("saved edit disagrees with feedback")
		}
	}
}

// The model chooses the breakdown. Check structural invariants automatically
// and retain the generated text in the test log for semantic comparison.
func checkNaturalRevision(t *testing.T, old, next *localtasks.Package, version uint64, requireCriteria bool) {
	t.Helper()
	for path, data := range old.Files {
		if cur, ok := next.Files[path]; !ok || strings.HasPrefix(path, "assets/") && !bytes.Equal(data, cur) {
			t.Fatal("lost file or modified attachment", path)
		}
	}
	previous := make(map[string]localtasks.Task, len(old.Tasks))
	for _, task := range old.Tasks {
		previous[task.ID] = task
	}
	// A compatibility criterion can specify the actual old-client behavior
	// without using the word "compatibility". Review meaning in the logged diff.
	criteriaChanged := next.Acceptance != "" && next.Acceptance != old.Acceptance
	for _, task := range next.Tasks {
		for line := range strings.Lines(task.Body) {
			if strings.HasPrefix(strings.TrimSpace(line), "depends_on:") {
				t.Errorf("dependency written as prose in %s", task.ID)
			}
		}
		prior := previous[task.ID]
		delete(previous, task.ID)
		if prior.Acceptance != "" && task.Acceptance == "" {
			t.Fatal("lost criteria", task.ID)
		}
		if task.Acceptance != "" && task.Acceptance != prior.Acceptance {
			criteriaChanged = true
		}
		for _, dep := range prior.DependsOn {
			if !slices.Contains(task.DependsOn, dep) {
				t.Fatal("lost dependency", task.ID, dep)
			}
		}
	}
	if len(previous) != 0 || old.Acceptance != "" && next.Acceptance == "" {
		t.Fatal("lost tasks or plan criteria")
	}
	if version == 3 {
		if requireCriteria && !criteriaChanged {
			t.Fatal("unchanged acceptance criteria")
		}
		return
	}
	for path, data := range next.Files {
		if strings.HasSuffix(path, ".md") && !bytes.Equal(old.Files[path], data) && bytes.Contains(data, []byte("缓存")) {
			return
		}
	}
	t.Fatal("missing cache revision")
}
