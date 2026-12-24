package localtasks

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
)

// One human message can settle once on its bound draft. Both digests and the
// exact change list can be recovered from the immutable version pair, even
// after a later manual edit. No-op receipts do not change the public revision.
type draftEdit struct {
	Base     uint64 `json:"base"`
	Revision uint64 `json:"revision"`
	Version  uint64 `json:"version"`
}

type EditReceipt struct {
	DraftReceipt
	Status string `json:"status"`
	FileChanges
	Moved []TaskMove `json:"moved,omitempty"`
}

// A move explains file changes by task ID. It never adds to the file count.
type TaskMove struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
}

type FileChanges struct {
	Added    []string `json:"added,omitempty"`
	Modified []string `json:"modified,omitempty"`
	Deleted  []string `json:"deleted,omitempty"`
}

func (c FileChanges) CountFiles() int {
	return len(c.Added) + len(c.Modified) + len(c.Deleted)
}

func editReceipt(id string, version uint64, before, after *Package, sum string) EditReceipt {
	r := EditReceipt{DraftReceipt: DraftReceipt{id, version, len(after.Tasks), sum}, Status: "published"}
	r.FileChanges = before.Changes(after.Files)
	if r.CountFiles() == 0 {
		r.Status = "unchanged"
		return r
	}
	for _, task := range after.Tasks {
		if from := before.TaskFile(task.ID); from != "" && from != task.File {
			r.Moved = append(r.Moved, TaskMove{ID: task.ID, From: from, To: task.File})
		}
	}
	return r
}

// Changes also describes an incomplete working copy before it can be parsed.
func (p *Package) Changes(files map[string][]byte) FileChanges {
	var r FileChanges
	for name, data := range files {
		if old, ok := p.Files[name]; !ok {
			r.Added = append(r.Added, name)
		} else if !bytes.Equal(old, data) {
			r.Modified = append(r.Modified, name)
		}
	}
	for name := range p.Files {
		if _, ok := files[name]; !ok {
			r.Deleted = append(r.Deleted, name)
		}
	}
	slices.Sort(r.Added)
	slices.Sort(r.Modified)
	slices.Sort(r.Deleted)
	return r
}

func (s *Store) editBase(o Owner, b DraftSummary, seq uint64) (snapshot, error) {
	v, err := s.load(b.ID)
	if errors.Is(err, os.ErrNotExist) || err == nil && (v.Owner != o || v.Source == nil || v.Source.DraftOrigin != b.DraftOrigin || seq <= b.SourceSeq) {
		return snapshot{}, ErrDenied
	}
	if err != nil {
		return snapshot{}, err
	}
	if b.Version == 0 || b.Version > uint64(len(v.Versions)) || v.Versions[b.Version-1] != b.Digest {
		return snapshot{}, ErrConflict
	}
	if e, ok := v.Edits[seq]; ok && (e.Base != b.Version || e.Revision != b.Revision || e.Version < e.Base || e.Version > e.Base+1 || e.Version > uint64(len(v.Versions))) {
		return snapshot{}, ErrConflict
	}
	return v, nil
}

// SavedEdit is read-only. A retry without a live copy must never collect
// fresh bytes or implicitly submit a recovered directory.
func (s *Store) SavedEdit(o Owner, base DraftSummary, seq uint64) (*EditReceipt, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, err := s.editBase(o, base, seq)
	if err != nil {
		return nil, err
	}
	e, ok := v.Edits[seq]
	if !ok {
		return nil, nil
	}
	before, err := s.version(v, e.Base)
	if err != nil {
		return nil, err
	}
	after, err := s.version(v, e.Version)
	if err != nil {
		return nil, err
	}
	r := editReceipt(v.ID, e.Version, before, after, v.Versions[e.Version-1])
	return &r, nil
}

var ErrAcceptanceHeading = fmt.Errorf("README.md 中的「## 计划级验收标准」不会写入计划验收字段，请将验收内容放在「%s」下", AcceptanceHeading)

var ErrDeletion = errors.New("删除清单与缺失的文件不符")

// SaveDraft accepts only a complete, parsed package. Every missing original
// file must also be explicitly named, including unreferenced attachments.
func (s *Store) SaveDraft(o Owner, base DraftSummary, seq uint64, p *Package, deleted []string) (EditReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.editBase(o, base, seq)
	if err != nil {
		return EditReceipt{}, err
	}
	if p == nil {
		return EditReceipt{}, ErrDenied
	}
	sum := digest(p)
	e, replay := v.Edits[seq]
	if replay {
		if v.Versions[e.Version-1] != sum {
			return EditReceipt{}, fmt.Errorf("%w: 本次改稿已结清，不能更换提交内容", ErrConflict)
		}
	} else {
		switch {
		case v.Archived:
			return EditReceipt{}, fmt.Errorf("%w: 计划已归档", ErrConflict)
		case v.Run != nil:
			return EditReceipt{}, fmt.Errorf("%w: 计划已由协作占用", ErrConflict)
		case len(v.Results) != 0:
			return EditReceipt{}, fmt.Errorf("%w: 计划已有手动结果", ErrConflict)
		case v.Revision != base.Revision || uint64(len(v.Versions)) != base.Version:
			return EditReceipt{}, fmt.Errorf("%w: 基准 v%d，当前 v%d，版本或任务状态已变化", ErrConflict, base.Version, len(v.Versions))
		}
		e = draftEdit{Base: base.Version, Revision: base.Revision, Version: base.Version}
		if sum != base.Digest {
			e.Version++
		}
	}
	before, err := s.version(v, base.Version)
	if err != nil {
		return EditReceipt{}, err
	}
	if !replay && !bytes.Equal(p.Files["README.md"], before.Files["README.md"]) && p.hasPlanAcceptanceHeading() && !before.hasPlanAcceptanceHeading() {
		return EditReceipt{}, ErrAcceptanceHeading
	}
	r := editReceipt(v.ID, e.Version, before, p, sum)
	deleted = slices.Clone(deleted)
	slices.Sort(deleted)
	if !slices.Equal(r.Deleted, deleted) {
		if len(r.Deleted) == 0 {
			return EditReceipt{}, fmt.Errorf("%w，原文件均在。声明不会移除文件。若用户要求删除，请先从编辑副本移除对应原文件，再保留声明重试。本次新增后又移除的文件无需声明", ErrDeletion)
		}
		for _, move := range r.Moved {
			if _, present := p.Files[move.From]; !present && !slices.Contains(deleted, move.From) {
				return EditReceipt{}, fmt.Errorf("%w，缺失 %q。任务 %q 从 %q 移到了 %q。若只改任务内容，请将修改保留在原路径", ErrDeletion, r.Deleted, move.ID, move.From, move.To)
			}
		}
		return EditReceipt{}, fmt.Errorf("%w，缺失 %q", ErrDeletion, r.Deleted)
	}
	if replay {
		return r, nil
	}
	if err := s.writer.Check(true); err != nil {
		return EditReceipt{}, err
	}
	if e.Version != base.Version {
		v.ChangedFiles = r.CountFiles()
		if err := s.publishVersion(&v, p, sum); err != nil {
			return EditReceipt{}, err
		}
		v.Revision++
	}
	if v.Edits == nil {
		v.Edits = make(map[uint64]draftEdit)
	}
	v.Edits[seq] = e
	if err := s.save(v, 1<<20); err != nil {
		return EditReceipt{}, err
	}
	return r, nil
}
