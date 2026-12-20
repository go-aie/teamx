package room

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/platform"
)

type taskLinkSummary struct {
	ID         string          `json:"link_id"`
	Revision   uint64          `json:"revision"`
	PlatformID string          `json:"platform_id"`
	Root       taskapi.TaskRef `json:"root"`
}

type taskLinkRecord struct {
	taskLinkSummary
	Account platform.AccountIdentity `json:"account"`
}

// Keep only a request fingerprint and the original result ID after unlink.
// A retry must never recreate a removed link or resolve to its replacement.
type taskLinkReceipt struct {
	Request string `json:"request"`
	ID      string `json:"link_id"`
}

type taskLinkFile struct {
	Owner      localtasks.Owner           `json:"owner"`
	Revision   uint64                     `json:"revision"`
	Links      []taskLinkRecord           `json:"links"`
	Operations map[string]taskLinkReceipt `json:"operations"`
}

func taskLinkDigest(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// m.mu serializes local read/modify/write with the source lifecycle. Keeping
// the snapshot inside the Room also covers interrupted deletion and recovery.
func (m *roomManager) taskLinkPath(o localtasks.Owner) string {
	return filepath.Join(m.roomDir(o.RoomID), "task-links", taskLinkDigest(o)+".json")
}

func (m *roomManager) loadTaskLinks(o localtasks.Owner) (taskLinkFile, error) {
	var f taskLinkFile
	err := readSnapshot(m.taskLinkPath(o), &f, maxPrivateFileBytes)
	if errors.Is(err, os.ErrNotExist) {
		return taskLinkFile{Owner: o, Operations: map[string]taskLinkReceipt{}}, nil
	}
	if err != nil {
		return f, err
	}
	if f.Owner != o || f.Operations == nil {
		return f, ErrIdentity
	}
	for _, l := range f.Links {
		if !safeMembershipID(l.ID) || l.Revision == 0 || l.Revision > f.Revision || !l.Account.Valid() || l.Account.Instance != l.Root.Instance || l.Account.Provider != l.Root.Provider || l.PlatformID == "" {
			return f, ErrIdentity
		}
	}
	return f, nil
}

func (f taskLinkFile) find(id string) int {
	return slices.IndexFunc(f.Links, func(l taskLinkRecord) bool { return l.ID == id })
}

func (m *roomManager) removeTaskLink(f taskLinkFile, q taskLinkRequest) (any, error) {
	if !safeMembershipID(q.LinkID) || q.ExpectedRevision == 0 {
		return nil, ErrRequest
	}
	if i := f.find(q.LinkID); i >= 0 {
		if f.Links[i].Revision != q.ExpectedRevision {
			return nil, ErrConflict
		}
		f.Links = slices.Delete(f.Links, i, i+1)
		f.Revision++
		if err := m.store.save(m.taskLinkPath(f.Owner), f, maxPrivateFileBytes); err != nil {
			return nil, err
		}
	}
	return struct{}{}, nil
}

func (f taskLinkFile) replay(q taskLinkRequest) (*taskLinkSummary, error) {
	receipt, ok := f.Operations[q.OperationID]
	if !ok {
		return nil, nil
	}
	if receipt.Request != q.fingerprint() {
		return nil, ErrConflict
	}
	i := f.find(receipt.ID)
	if i < 0 {
		return nil, conflictReason("operation_id", "该操作对应的关联已解除，请返回目录核对。", "")
	}
	return &f.Links[i].taskLinkSummary, nil
}

func (q taskLinkRequest) fingerprint() string {
	return taskLinkDigest([]any{q.PlatformID, q.PlatformVersion, q.Binding, q.Root})
}

func (m *roomManager) saveTaskLink(f taskLinkFile, q taskLinkRequest, a platform.AccountIdentity, started uint64) (any, error) {
	if prior, err := f.replay(q); err != nil || prior != nil {
		return prior, err
	}
	i := slices.IndexFunc(f.Links, func(l taskLinkRecord) bool { return l.Account == a && l.Root == q.Root })
	if i < 0 {
		// If a link was removed during the read, require a fresh explicit save.
		if f.Revision != started {
			return nil, conflictReason("revision", "关联目录已变化，请刷新后重试。", "")
		}
		f.Revision++
		i = len(f.Links)
		f.Links = append(f.Links, taskLinkRecord{taskLinkSummary{rand.Text(), f.Revision, q.PlatformID, q.Root}, a})
	}
	l := f.Links[i]
	f.Operations[q.OperationID] = taskLinkReceipt{q.fingerprint(), l.ID}
	if err := m.store.save(m.taskLinkPath(f.Owner), f, maxPrivateFileBytes); err != nil {
		return nil, err
	}
	return l.taskLinkSummary, nil
}
