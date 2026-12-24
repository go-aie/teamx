package room

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

type planItem struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	File      string   `json:"file"`
	DependsOn []string `json:"depends_on,omitempty"`
}

type planOverview struct {
	Source            string     `json:"source"`
	Title             string     `json:"title"`
	Version           uint64     `json:"version"`
	Tasks             []planItem `json:"tasks"`
	Assets            []string   `json:"assets,omitempty"`
	Directory         string     `json:"edit_directory,omitempty"`
	AcceptanceHeading string     `json:"acceptance_heading,omitempty"`
	Unsaved           []uint64   `json:"unsaved_requests,omitempty"`
	Guidance          string     `json:"next_action"`
}

func (m *roomManager) handleTaskPlan(r *http.Request, q taskSetRequest) (any, error) {
	part := q.Task != "" || q.Path != ""
	if q.ID != "" || q.Expected != 0 || q.Operation != "" || q.Reason != "" || q.Plan != nil || q.ZIP != nil || q.Files != nil {
		return nil, ErrRequest
	}
	if q.Task != "" && q.Path != "" || q.Offset < 0 || q.Edit && part || q.Offset > 0 && !part {
		return nil, ErrRequest
	}
	if q.Action != "open" && (q.Edit || part || q.Offset != 0 || q.Version != 0) ||
		q.Action != "save" && q.Delete != nil || len(q.Delete) > localtasks.MaxFiles ||
		q.Action == "save" && q.Recover != 0 || q.Action == "discard" && q.Recover == 0 ||
		q.Recover != 0 && q.Task != "" {
		return nil, ErrRequest
	}
	m.mu.Lock()
	svc, err := m.taskSetServiceLocked(q.ServiceInfo)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	room, msg, err := m.taskSourceLocked(r.Context(), svc, q)
	space := m.collaborationSpaceID()
	m.mu.Unlock()
	// Member admission also checks writer health, before a target is known.
	if q.Action == "save" && errors.Is(err, ErrCommitUnknown) {
		return nil, pendingPlanStorage(err, q.Action)
	}
	if err != nil {
		return nil, err
	}
	if !room.IsDirect || len(room.Members) != 1 || msg.Author.ID != requestOperator(r) || space == "" || space != requestSpaceID(r) {
		return nil, ErrIdentity
	}
	member := room.Members[0]
	if member.AgentID != q.Caller.ID || member.MembershipID != q.Caller.MembershipID {
		return nil, ErrIdentity
	}
	q.SourceSeq = msg.Seq
	if q.Recover >= q.SourceSeq {
		return nil, ErrRequest
	}
	ref, ok := room.TaskPlans[msg.Seq]
	if ref.ID == "" && len(ref.Choices) == 0 && sourceTaskURL.MatchString(msg.Text) {
		return nil, invalidField("source_seq", "消息含链接。平台任务请用 collaboration plan --source-seq 查看，失败时不要回退到内置计划。")
	}
	if !ok || ref.ID == "" && len(ref.Choices) == 0 {
		return nil, invalidField("source_seq", "该消息发送时没有绑定计划。建稿以 create 回执为准，建稿消息无法打开刚建的计划。本轮仅一个请求时，追问或改稿用 tasks open，省略 --source-seq。仍有歧义请用户指定《完整标题》。")
	}
	if ref.Space != space || ref.AgentID != member.AgentID || ref.MembershipID != member.MembershipID {
		return nil, ErrIdentity
	}
	owner := localtasks.Owner{RoomIdentity: room.RoomIdentity, Human: msg.Author.ID, Space: space}
	m.store.taskSetLife.RLock()
	defer m.store.taskSetLife.RUnlock()
	if err = m.store.check(false); err != nil {
		return nil, err
	}
	var bound localtasks.DraftSummary
	var options []string
	for _, d := range m.visiblePlans(room, msg, owner) {
		if d.ID == ref.ID {
			bound = d
		}
		if slices.Contains(ref.Choices, d.ID) {
			options = append(options, fmt.Sprintf("%s（计划#%s，建稿消息 %d）", d.Title, d.ID[:8], d.SourceSeq))
		}
	}
	if len(options) > 0 {
		slices.Sort(options)
		if q.Action != "open" || strings.HasPrefix(q.Path, "assets/") {
			return nil, invalidField("path", "目标不明确。请先省略 --path 查看候选。")
		}
		return map[string]any{"status": "needs_input", "choices": options, "next_action": "请用户在新消息中指定一个计划#编号。未打开任何计划。"}, nil
	}
	if bound.ID == "" {
		return nil, ErrIdentity
	}
	target := planTarget{room: room, msg: msg, ref: ref, owner: owner, draft: bound}
	return target.run(m, svc, r, q)
}

// These facts belong to one authenticated request. They are rechecked at
// publication and never supplied by the editor or exposed in CLI responses.
type planTarget struct {
	room  RoomSnapshot
	msg   RoomMessage
	ref   taskPlanRequest
	owner localtasks.Owner
	draft localtasks.DraftSummary
}

func pendingPlanStorage(cause error, action string) error {
	hint := "服务恢复后核对原请求，勿重复提交或放弃副本。"
	if action == "save" {
		hint = "服务恢复后用 tasks save 指定原改稿消息的 --source-seq 和原 --delete 清单查回执，勿重新提交或放弃副本。"
	}
	return &requestDiagnostic{
		cause: cause, Field: "edit", Outcome: "unknown",
		Message: "存储结果待核对，未执行本次操作。",
		Hint:    hint,
	}
}

func (t planTarget) run(m *roomManager, svc *service, r *http.Request, q taskSetRequest) (any, error) {
	member := t.room.Members[0]
	ref, bound := t.ref, t.draft
	writable := member.Runner.Kind == "dsh" && !svc.hostTools.restricted && ref.Digest != ""
	if !writable && (q.Action != "open" || q.Edit || q.Recover != 0) {
		return nil, invalidField("edit", "当前执行环境或历史请求仅支持读取计划。")
	}
	c := &svc.planCopies
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, ErrClosing
	}
	if writable && c.checkRoot() != nil {
		return nil, invalidField("edit", "副本存储目录不可用。")
	}
	// Even an overview can retire a held copy after reading a settlement.
	// Keep that evidence until the writer has been reopened after an ambiguous commit.
	if writable && errors.Is(m.store.check(true), ErrCommitUnknown) {
		if q.Action != "open" || q.Edit || q.Recover != 0 {
			return nil, pendingPlanStorage(ErrConflict, q.Action)
		}
		writable = false
	}
	if q.Action == "save" {
		base := draftBase(bound, ref)
		return m.saveTaskPlan(r, svc, q, t.owner, base)
	}
	if q.Version != 0 && q.Version != ref.Version || bound.Version != ref.Version || bound.Revision != ref.Revision || ref.Digest != "" && bound.Digest != ref.Digest {
		return nil, conflictReason("version", fmt.Sprintf("消息绑定 v%d，当前为 v%d，版本或任务状态不符。", ref.Version, bound.Version), "请用户重新确认目标和版本，不要新建。")
	}
	var recovered map[string][]byte
	if q.Recover != 0 {
		files, result, err := t.recover(c, m.taskSets, q)
		if err != nil || !q.Edit {
			return result, err
		}
		recovered = files
	}
	return t.open(m.taskSets, c, q, writable, svc.dshProfiles[member.Runner.Profile].Workspace, recovered)
}

func (t planTarget) open(store *localtasks.Store, c *planCopies, q taskSetRequest, writable bool, workspace string, recovered map[string][]byte) (any, error) {
	bound, owner, msg, ref := t.draft, t.owner, t.msg, t.ref
	p, err := store.ReadDraft(owner, bound)
	if errors.Is(err, localtasks.ErrConflict) {
		return nil, conflictReason("version", "读取期间计划发生变化。", "请用户重新确认目标和版本。")
	}
	if errors.Is(err, localtasks.ErrDenied) {
		return nil, ErrIdentity
	}
	if err != nil {
		return nil, err
	}
	single := c.admitted(msg.Seq) && c.directTurn.singleRequest(t.room) == msg.Seq
	if q.Task != "" || q.Path != "" {
		return readPlanPart(p, q, ref.Version, single)
	}
	overview := planOverview{
		Source: "builtin", Title: p.Title, Version: ref.Version,
		Guidance: "按需用 --task ID 或 --path README.md 读原文。" + planAnswerHint(msg.Seq, single),
	}
	for _, task := range p.Tasks {
		overview.Tasks = append(overview.Tasks, planItem{task.ID, task.Title, task.File, task.DependsOn})
	}
	for name := range p.Files {
		if strings.HasPrefix(name, "assets/") {
			overview.Assets = append(overview.Assets, name)
		}
	}
	slices.Sort(overview.Assets)
	editable := !bound.Reserved && !bound.Archived && !bound.HasResults
	if writable && editable && c.admitted(msg.Seq) {
		overview.Guidance += "明确要求修改时可加 --edit。"
	}
	if writable {
		overview.Unsaved, err = t.unsaved(c, store, q.Caller)
		if err != nil {
			return nil, err
		}
		if len(overview.Unsaved) != 0 {
			recover := "--recover 旧消息序号"
			if len(overview.Unsaved) == 1 {
				recover = fmt.Sprintf("--recover %d", overview.Unsaved[0])
			}
			if !single {
				recover += fmt.Sprintf(" --source-seq %d", msg.Seq)
			}
			overview.Guidance += "有未保存副本。先用 tasks open " + recover + " 核对差异，加 --path 文件看原文，恢复或放弃需用户明确授权。"
		}
	}
	if q.Edit {
		if !editable {
			return nil, invalidField("edit", "已归档、已有手动结果或已绑定协作的计划只能读取。")
		}
		receipt, err := store.SavedEdit(owner, bound, msg.Seq)
		if err != nil {
			return nil, err
		}
		if receipt != nil {
			return nil, invalidField("edit", "本次改稿已结清，不能再编辑或恢复该副本。用 tasks save 核对回执。如漏改，请告知用户并等新的改稿请求。")
		}
		files := p.Files
		if recovered != nil {
			files = recovered
		}
		dir, err := c.open(msg.Seq, workspace, files)
		if err != nil {
			return nil, err
		}
		if recovered != nil {
			if err := c.remove(q.Recover); err != nil {
				return nil, err
			}
			overview.Unsaved = slices.DeleteFunc(overview.Unsaved, func(seq uint64) bool { return seq == q.Recover })
		}
		overview.Directory = dir
		overview.AcceptanceHeading = localtasks.AcceptanceHeading
		save := "collaboration tasks save"
		if !single {
			save += fmt.Sprintf(" --source-seq %d", msg.Seq)
		}
		overview.Guidance = "仅在 edit_directory 用绝对路径编辑，勿改项目。局部改稿保留未要求变更的原文。计划级验收标准写在 README.md 的 " + localtasks.AcceptanceHeading + " 下。依赖写在任务文件顶部 YAML 中，如 depends_on: [api]，正文不生效。未要求同步总览时保留 README.md、流程图和附件原样。保存会结清副本，即使内容未变。需要修改时，先完成编辑，确认成功后再单独执行 " + save + "。明确删除的文件逐个加 --delete 包内路径。"
	}
	return overview, nil
}

func planAnswerHint(seq uint64, single bool) string {
	if single {
		return "追问请用 send --text '答案' 回复，读取结果不会自动送达。"
	}
	return fmt.Sprintf("追问请用 send --reply-to %d --text '答案' 回复，读取结果不会自动送达。", seq)
}

func readPlanPart(p *localtasks.Package, q taskSetRequest, version uint64, single bool) (any, error) {
	name := q.Path
	if q.Task != "" {
		name = p.TaskFile(q.Task)
	}
	data, ok := p.Files[name]
	if !ok {
		return nil, invalidField("path", "该计划中没有此任务或文件。--path 是包内已有路径，不是输出位置。省略 --path 查看概览，按任务 ID 用 --task 读取。")
	}
	if strings.HasPrefix(name, "assets/") {
		if q.Offset != 0 {
			return nil, ErrRequest
		}
		return taskSetFile{Name: name, Data: data}, nil
	}
	if q.Recover != 0 && !utf8.Valid(data) {
		return nil, invalidField("path", "副本中的 Markdown 不是有效 UTF-8。")
	}
	if q.Offset > len(data) || q.Offset < len(data) && !utf8.RuneStart(data[q.Offset]) {
		return nil, invalidField("offset", "请使用上次返回的 next_offset。")
	}
	end := min(q.Offset+8192, len(data))
	result := map[string]any{"version": version, "path": name, "offset": q.Offset}
	if q.Recover != 0 {
		result["status"] = "unsaved"
		result["base_version"] = version
		delete(result, "version")
	}
	if end < len(data) {
		if last := bytes.LastIndexByte(data[q.Offset:end], '\n'); last >= 4096 {
			end = q.Offset + last + 1
		}
		for !utf8.RuneStart(data[end]) {
			end--
		}
		result["next_offset"] = end
		result["next_action"] = fmt.Sprintf("后文已省略。使用相同命令加 --offset %d 继续。", end)
	} else if q.Recover == 0 {
		result["next_action"] = planAnswerHint(q.SourceSeq, single)
	}
	result["text"] = string(data[q.Offset:end])
	return result, nil
}
