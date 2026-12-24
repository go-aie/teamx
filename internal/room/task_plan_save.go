package room

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

func draftBase(d localtasks.DraftSummary, ref taskPlanRequest) localtasks.DraftSummary {
	d.Version, d.Revision, d.Digest = ref.Version, ref.Revision, ref.Digest
	return d
}

// Serialize against turn release and service shutdown. The sequence selects
// both the working copy and the durable receipt. No directory, user-supplied
// operation key or replacement payload is accepted from the CLI.
func (m *roomManager) saveTaskPlan(r *http.Request, svc *service, q taskSetRequest, owner localtasks.Owner, base localtasks.DraftSummary) (any, error) {
	c, seq := &svc.planCopies, q.SourceSeq
	prior, err := m.taskSets.SavedEdit(owner, base, seq)
	if err != nil {
		return nil, err
	}
	if prior != nil {
		slices.Sort(q.Delete)
		if !slices.Equal(q.Delete, prior.Deleted) {
			return nil, conflictReason("delete", "原请求已结清，删除清单不同。", "用原命令核对回执。")
		}
		return finishTaskPlan(c, seq, *prior)
	}
	dir, active := c.dirs[seq]
	if !c.admitted(seq) || !active {
		return nil, invalidField("source_seq", "本次请求没有保存回执或活动副本。用 tasks open 查看未保存请求。跨轮核对请用原改稿消息的 --source-seq，勿重复建稿。")
	}
	if err := c.freeze(seq); err != nil {
		return nil, err
	}
	repair := func(err error) (any, error) {
		if c.admitted(seq) && os.Rename(c.held(seq), dir.path) == nil {
			c.dirs[seq] = dir
			return nil, invalidField("edit", "未保存。"+err.Error()+"。可在原副本修正后重试。")
		}
		return nil, invalidField("edit", "未保存。"+err.Error()+"。请在新请求中核对未保存副本。")
	}
	files, err := collectPlan(c.held(seq))
	if err != nil {
		return repair(err)
	}
	entries := make([]localtasks.File, 0, len(files))
	for name, data := range files {
		entries = append(entries, localtasks.File{Name: name, Data: data})
	}
	p, err := localtasks.Parse(entries)
	if err != nil {
		var duplicate *localtasks.DuplicateTaskIDError
		if !errors.As(err, &duplicate) {
			return repair(err)
		}
		// Collection order cannot tell us which file the user already had.
		// Consult the bound draft only when explaining a duplicate.
		if original, readErr := m.taskSets.ReadDraft(owner, base); readErr == nil {
			return repair(dir.duplicateTaskEdit(original, duplicate, files))
		}
		return repair(fmt.Errorf("%w。请为不同任务使用不同的 ID", err))
	}

	// A repair that simply dropped the different copy may lose the requested
	// revision. Warn once without assuming which version the user intended.
	if d := dir.duplicate; d != nil {
		dir.duplicate = nil
		if err := d.checkRepair(p); err != nil {
			return repair(err)
		}
	}

	// History clear and roster changes publish under roomCommit. Keep the
	// original evidence live from this final check through task publication.
	svc.store.roomCommit.Lock()
	defer svc.store.roomCommit.Unlock()
	current, err := svc.store.LoadRoom()
	if err != nil {
		return nil, err
	}
	ref := current.TaskPlans[seq]
	msg, err := roomHumanMessage(current, seq)
	if err != nil || !current.IsDirect || current.RoomIdentity != owner.RoomIdentity || msg.Author.ID != owner.Human || !roomVisible(msg, q.Caller, true) ||
		current.ClearedThrough >= base.SourceSeq || current.Members[0].MembershipID != base.MembershipID || current.Members[0].AgentID != base.AgentID ||
		ref.Space != owner.Space || ref.MembershipID != base.MembershipID || ref.AgentID != base.AgentID || ref.ID != base.ID || ref.Version != base.Version || ref.Revision != base.Revision || ref.Digest != base.Digest {
		return nil, ErrIdentity
	}
	auth, ok := r.Context().Value(spaceContextKey{}).(authorizedSpace)
	if !ok || !c.admitted(seq) || svc.closing.Load() || svc.restarting.Load() || r.Context().Err() != nil {
		return nil, ErrIdentity
	}
	if _, err := svc.access.authorizeSpace(auth.Subject, owner.Space); err != nil {
		return nil, err
	}
	receipt, err := m.taskSets.SaveDraft(owner, base, seq, p, q.Delete)
	switch {
	case errors.Is(err, localtasks.ErrDenied):
		return nil, ErrIdentity
	case errors.Is(err, localtasks.ErrAcceptanceHeading):
		return repair(err)
	case errors.Is(err, localtasks.ErrDeletion):
		return repair(fmt.Errorf("%w。仅对用户明确要求移除的原文件逐个传 --delete，否则请保留原文件", err))
	case errors.Is(err, localtasks.ErrConflict):
		return nil, conflictReason("edit", "未保存。"+err.Error(), "副本已保留。TeamX 已在改稿消息下提示冲突、未保存和下一步，无需 send。停止本轮修改。等用户发新消息确认后再用 tasks open 对照副本，不要覆盖当前计划。")
	case errors.Is(err, ErrCommitUnknown):
		return nil, &requestDiagnostic{cause: ErrConflict, Field: "edit", Outcome: "unknown", Message: "保存结果待核对，已保留副本。", Hint: "TeamX 已提示待核对。服务重新打开后用原 tasks save 命令核对，勿重新提交或建稿。"}
	case err != nil:
		return nil, invalidField("edit", "未保存，副本已保留。请核查存储后在新消息中恢复。")
	}
	return finishTaskPlan(c, seq, receipt)
}

// Only the active copy needs this comparison. Never cache task bodies.
type duplicateEdit struct {
	id, original, extra string
	bodyChanged         bool
	digest              [sha256.Size]byte
}

func (d *duplicateEdit) checkRepair(p *localtasks.Package) error {
	for _, t := range p.Tasks {
		switch t.File {
		case d.extra:
			for _, other := range p.Tasks {
				if other.ID != t.ID && other.Document == t.Document && slices.Equal(other.DependsOn, t.DependsOn) {
					return fmt.Errorf("%q 改用不同 ID 后与 %q 的内容和依赖完全相同。请移除多余副本，若确需两项独立任务可原样重试", t.File, other.File)
				}
			}
		case d.original:
			if _, exists := p.Files[d.extra]; exists || t.ID != d.id {
				continue
			}
			if d.bodyChanged && sha256.Sum256([]byte(t.Body)) == d.digest {
				return fmt.Errorf("已移除 %q，但 %q 正文仍与基准相同。副本中的正文变更未保留，请补入所需原文。若确实无需修改正文可原样重试", d.extra, t.File)
			}
			if !d.bodyChanged && sha256.Sum256(p.Files[t.File]) == d.digest {
				return fmt.Errorf("已移除 %q，但 %q 与基准完全相同，任务 %q 的正文和依赖均未修改。请核对并补入所需变更。若确实只需移除重复文件，可原样重试", d.extra, t.File, d.id)
			}
		}
	}
	return nil
}

func (dir *planDirectory) duplicateTaskEdit(base *localtasks.Package, duplicate *localtasks.DuplicateTaskIDError, files map[string][]byte) error {
	a, b := duplicate.First, duplicate.Second
	path := base.TaskFile(a.ID)
	if path == "" {
		return fmt.Errorf("%w。请为不同任务使用不同的 ID", duplicate)
	}
	if b.File == path {
		a, b = b, a
	}
	// A duplicate can contain the requested change. Show conflicting edges
	// without copying task bodies into the diagnostic.
	detail := ""
	if !slices.Equal(a.DependsOn, b.DependsOn) {
		detail = fmt.Sprintf("两处的 depends_on 分别为 %q 和 %q。", a.DependsOn, b.DependsOn)
		if len(detail) > 1024 {
			detail = "两处的 depends_on 不同，请核对文件中的依赖。"
		}
	}
	hint := "请保留各原任务的 ID，新增任务请用不同的 ID"
	if _, existed := base.Files[b.File]; a.File == path && !existed {
		if bytes.Equal(files[path], base.Files[path]) && (a.Document != b.Document || !slices.Equal(a.DependsOn, b.DependsOn)) {
			d := &duplicateEdit{id: a.ID, original: path, extra: b.File, bodyChanged: a.Body != b.Body}
			if d.bodyChanged {
				d.digest = sha256.Sum256([]byte(a.Body))
				detail += "两处正文不同，请逐字保留需要的两份原文。"
			} else {
				d.digest = sha256.Sum256(files[path])
			}
			dir.duplicate = d
			detail += "原文件与基准完全相同，仅移除副本会丢失差异。"
		}
		hint = "修改已有任务时，在原文件中保留原文并补入新增正文和依赖，再移除多建的副本，无需声明删除。仅当用户另要一项独立任务时才给副本分配新 ID"
	}
	return fmt.Errorf("任务 ID %q 重复，文件为 %q 和 %q。%s原文件是 %q。%s", a.ID, a.File, b.File, detail, path, hint)
}

func finishTaskPlan(c *planCopies, seq uint64, receipt localtasks.EditReceipt) (any, error) {
	next := fmt.Sprintf("仅消息 %d 的保存结果已显示，无需重复通知。原消息仍绑定保存前的版本。新消息追问请用 send 答复，必要时用 collaboration tasks open 核对当前版本。", seq)
	if err := c.remove(seq); err != nil && !errors.Is(err, os.ErrNotExist) {
		next = fmt.Sprintf("操作已结清，清理副本失败。用原消息 %d 的保存命令重试清理。", seq)
	}
	if receipt.Status == "unchanged" {
		next = fmt.Sprintf("保存内容与基准 v%d 相同，未发布新版本。", receipt.Version) + next
	}

	return struct {
		localtasks.EditReceipt
		Next string `json:"next_action"`
	}{receipt, next}, nil
}
