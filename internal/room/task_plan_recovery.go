package room

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

func (t planTarget) recoveryTarget(seq uint64, caller Caller) (taskPlanRequest, bool) {
	room, msg, ref := t.room, t.msg, t.ref
	old, ok := room.TaskPlans[seq]
	if !ok || seq >= msg.Seq || old.ID != ref.ID || old.Digest == "" || old.Space != ref.Space || old.AgentID != ref.AgentID || old.MembershipID != ref.MembershipID {
		return taskPlanRequest{}, false
	}
	source, err := roomHumanMessage(room, seq)
	return old, err == nil && source.Author == msg.Author && roomVisible(source, caller, true)
}

func (c *planCopies) remove(seq uint64) error {
	if err := os.RemoveAll(c.held(seq)); err != nil {
		return err
	}
	if c.changed != nil {
		c.changed()
	}
	return syncDirectory(c.root)
}

func (c *planCopies) heldRequests() (map[uint64]bool, error) {
	entries, err := os.ReadDir(c.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	pending := make(map[uint64]bool)
	for _, entry := range entries {
		id, ok := strings.CutPrefix(entry.Name(), "held-")
		if !ok || !entry.IsDir() {
			continue
		}
		seq, err := strconv.ParseUint(id, 10, 64)
		if err != nil {
			return nil, ErrInvalid
		}
		pending[seq] = true
	}
	return pending, nil
}

// Read back the task store before describing an interrupted save. A crash
// after publication but before cleanup must not offer the bytes for recovery.
func (t planTarget) unsaved(c *planCopies, store *localtasks.Store, caller Caller) ([]uint64, error) {
	held, err := c.heldRequests()
	if err != nil {
		return nil, err
	}
	var pending []uint64
	for seq := range held {
		old, ok := t.recoveryTarget(seq, caller)
		if !ok {
			continue
		}
		receipt, err := store.SavedEdit(t.owner, draftBase(t.draft, old), seq)
		if err != nil {
			return nil, err
		}
		if receipt != nil {
			if err := c.remove(seq); err != nil {
				return nil, err
			}
			continue
		}
		pending = append(pending, seq)
	}
	slices.Sort(pending)
	return pending, nil
}

func (t planTarget) recover(c *planCopies, store *localtasks.Store, q taskSetRequest) (map[string][]byte, any, error) {
	bound, owner, msg, ref := t.draft, t.owner, t.msg, t.ref
	if !c.admitted(q.SourceSeq) {
		return nil, nil, ErrIdentity
	}
	old, ok := t.recoveryTarget(q.Recover, q.Caller)
	if !ok {
		return nil, nil, ErrIdentity
	}
	receipt, err := store.SavedEdit(owner, draftBase(bound, old), q.Recover)
	if err != nil {
		return nil, nil, err
	}
	if receipt != nil {
		return nil, nil, invalidField("recover", "原操作已结清，请用原消息序号执行 tasks save 核对回执。")
	}
	if q.Action == "discard" {
		if err := c.remove(q.Recover); err != nil {
			return nil, nil, err
		}
		return nil, map[string]any{"status": "discarded", "request": q.Recover}, nil
	}
	if _, active := c.dirs[msg.Seq]; q.Edit && (old.Version != ref.Version || old.Revision != ref.Revision || old.Digest != ref.Digest || active) {
		return nil, nil, conflictReason("recover", "已有新版本、状态变化或本轮已有副本，未替换。", "用 --recover 和 --path 对照原修改，再在新副本中按需修改。")
	}
	recovered, err := collectPlan(c.held(q.Recover))
	if err != nil {
		return nil, nil, invalidField("recover", err.Error())
	}
	if q.Path != "" {
		result, err := readPlanPart(&localtasks.Package{Files: recovered}, q, old.Version, false)
		return nil, result, err
	}
	if !q.Edit {
		before, err := store.Read(owner, bound.ID, old.Version)
		if err != nil {
			return nil, nil, err
		}
		diff := before.Changes(recovered)
		return nil, map[string]any{"status": "unsaved", "base_version": old.Version, "added": diff.Added, "modified": diff.Modified, "missing": diff.Deleted}, nil
	}
	return recovered, nil, nil
}
