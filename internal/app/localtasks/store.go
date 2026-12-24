package localtasks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/persistence"
)

// The Space manager holds the process-wide directory lock for this Store's
// lifetime. No caller or Room callbacks run inside the publication lock.
type Store struct {
	mu     sync.RWMutex
	root   string
	writer *persistence.Writer
	drafts map[Owner]map[string]DraftActivity
}

func NewStore(dir string, w *persistence.Writer) *Store {
	return &Store{root: filepath.Join(dir, "tasksets"), writer: w}
}

type Owner struct {
	Space string `json:"space"`
	identity.RoomIdentity
	Human string `json:"human"`
}

const stateLimit = 16 << 20

type snapshot struct {
	ChangedFiles int                  `json:"changed_files,omitempty"`
	Edits        map[uint64]draftEdit `json:"edits,omitempty"`
	Source       *draftSource         `json:"source,omitempty"`
	Title        string               `json:"title,omitempty"`
	Count        int                  `json:"count,omitempty"`
	Run          *runState            `json:"run,omitempty"`
	Schema       int                  `json:"schema"`
	Owner        Owner                `json:"owner"`
	ID           string               `json:"id"`
	Revision     uint64               `json:"revision"`
	Versions     []string             `json:"versions"`
	Results      map[string]Result    `json:"results,omitempty"`
	Archived     bool                 `json:"archived,omitempty"`
}

type Result struct {
	State  State     `json:"state"`
	Reason string    `json:"reason,omitempty"`
	At     time.Time `json:"at"`
}

type Summary struct {
	Reserved  bool                   `json:"reserved,omitempty"`
	Room      *identity.RoomIdentity `json:"collaboration_room,omitempty"`
	ID        string                 `json:"task_set"`
	Version   uint64                 `json:"version"`
	Revision  uint64                 `json:"revision"`
	Digest    string                 `json:"digest"`
	Archived  bool                   `json:"archived"`
	Title     string                 `json:"title"`
	Count     int                    `json:"count"`
	Done      int                    `json:"completed"`
	Cancelled int                    `json:"cancelled"`
}

type View struct {
	Summary
	Body       string            `json:"body"`
	DesignDoc  string            `json:"design_doc,omitempty"`
	Acceptance string            `json:"acceptance,omitempty"`
	Tasks      []Task            `json:"tasks"`
	Results    map[string]Result `json:"results,omitempty"`
	Progress
}

var ErrDenied = errors.New("task set unavailable")
var ErrConflict = errors.New("task set conflict")

func validHash(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (s *Store) load(id string) (snapshot, error) {
	var v snapshot
	if !validHash(id) {
		return v, ErrDenied
	}
	err := persistence.ReadJSON(filepath.Join(s.root, id, "state.json"), &v, stateLimit)
	if err != nil {
		return v, err
	}
	if v.Schema != 1 || v.ID != id || len(v.Versions) == 0 || v.Revision < uint64(len(v.Versions)) {
		return v, persistence.ErrInvalid
	}
	for _, sum := range v.Versions {
		if !validHash(sum) {
			return v, persistence.ErrInvalid
		}
	}
	return v, nil
}

func (s *Store) current(o Owner, id string) (snapshot, *Package, error) {
	v, err := s.load(id)
	if errors.Is(err, os.ErrNotExist) || err == nil && v.Owner != o {
		return snapshot{}, nil, ErrDenied
	}
	if err != nil {
		return snapshot{}, nil, err
	}
	p, err := s.version(v, uint64(len(v.Versions)))
	return v, p, err
}

func (s *Store) version(v snapshot, version uint64) (*Package, error) {
	if version == 0 || version > uint64(len(v.Versions)) {
		return nil, ErrDenied
	}
	sum := v.Versions[version-1]
	return readVersion(filepath.Join(s.root, v.ID, "versions", sum), sum)
}

// Only published versions belonging to this exact source may be downloaded.
func (s *Store) Read(o Owner, id string, version uint64) (*Package, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, err := s.load(id)
	if errors.Is(err, os.ErrNotExist) || err == nil && v.Owner != o {
		return nil, ErrDenied
	}
	if err != nil {
		return nil, err
	}
	return s.version(v, version)
}

func (v snapshot) view(p *Package) (View, error) {
	version := uint64(len(v.Versions))
	summary := Summary{ID: v.ID, Version: version, Revision: v.Revision, Digest: v.Versions[version-1], Archived: v.Archived, Title: p.Title, Count: len(p.Tasks)}
	if v.Run != nil {
		summary.Reserved = true
		if v.Run.Room.RoomInstance != "" {
			room := v.Run.Room
			summary.Room = &room
		}
	}
	states := map[string]State{}
	for _, t := range p.Tasks {
		r, ok := v.Results[t.ID]
		if !ok {
			continue
		}
		switch r.State {
		case Completed:
			summary.Done++
		case Cancelled:
			summary.Cancelled++
		default:
			return View{}, persistence.ErrInvalid
		}
		states[t.ID] = r.State
	}
	if len(states) != len(v.Results) {
		return View{}, persistence.ErrInvalid
	}
	occupied := map[string]bool{}
	if v.Run != nil {
		for id := range v.Run.Active {
			occupied[id] = true
		}
	}
	progress, err := p.Evaluate(states, occupied)
	return View{summary, p.Body, p.DesignDoc, p.Acceptance, p.Tasks, v.Results, progress}, err
}

func (s *Store) List(o Owner) ([]Summary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []Summary{}
	dirs, err := os.ReadDir(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if !d.IsDir() || !validHash(d.Name()) {
			continue
		}
		v, err := s.load(d.Name())
		if errors.Is(err, os.ErrNotExist) || err == nil && v.Owner != o {
			continue
		}
		if err != nil {
			return nil, err
		}
		p, err := s.version(v, uint64(len(v.Versions)))
		if err != nil {
			return nil, err
		}
		item, err := v.view(p)
		if err != nil {
			return nil, err
		}
		out = append(out, item.Summary)
	}
	return out, nil
}

func (s *Store) Get(o Owner, id string) (View, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, p, err := s.current(o, id)
	if err != nil {
		return View{}, err
	}
	return v.view(p)
}

type Change struct {
	ID        string `json:"task_set,omitempty"`
	Expected  uint64 `json:"expected_revision,omitempty"`
	Operation string `json:"operation_id,omitempty"`
	Task      string `json:"task,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

func (s *Store) Apply(o Owner, action string, c Change, p *Package) (View, error) {
	return s.apply(o, action, c, p, nil)
}

func (s *Store) apply(o Owner, action string, c Change, p *Package, source *draftSource) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writer.Check(true); err != nil {
		return View{}, err
	}
	if o.Space == "" || o.Human == "" || o.RoomID == "" || o.RoomInstance == "" {
		return View{}, ErrDenied
	}
	var v snapshot
	var err error
	if action == "create" {
		if c.Operation == "" || c.ID != "" || c.Expected != 0 || p == nil {
			return View{}, ErrDenied
		}
		// A lost create reply can be recovered without a second mutable index.
		id := taskSetID(o, c.Operation)
		old, e := s.load(id)
		if e == nil {
			if old.Owner != o || old.Versions[0] != digest(p) {
				return View{}, fmt.Errorf("%w: 创建标识已用于另一份任务包", ErrConflict)
			}
			if source != nil {
				// Only the submitted package matched against v1 is visible to the Agent.
				return View{Summary: Summary{ID: id, Version: 1, Count: len(p.Tasks), Digest: old.Versions[0]}}, nil
			}
			current, e := s.version(old, uint64(len(old.Versions)))
			if e != nil {
				return View{}, e
			}
			return old.view(current)
		}
		if !errors.Is(e, os.ErrNotExist) {
			return View{}, e
		}
		// Check after replay and under the publication lock. A retry cannot
		// turn a single draft into a batch by switching operation IDs.
		if source != nil {
			single := taskSetID(o, source.DraftOrigin.OperationKey(""))
			for _, prior := range s.draftIndex(o) {
				if prior.DraftOrigin == source.DraftOrigin && (id == single || prior.ID == single) {
					return View{}, fmt.Errorf("%w: 同一建稿请求不能混用默认操作和具名操作", ErrConflict)
				}
			}
		}
		v = snapshot{Schema: 1, Owner: o, ID: id, Source: source}
	} else {
		var current *Package
		v, current, err = s.current(o, c.ID)
		if err != nil {
			return View{}, err
		}
		if c.Expected != v.Revision {
			return View{}, fmt.Errorf("%w: 当前版本 v%d，修订号 %d，请重新读取后比较", ErrConflict, len(v.Versions), v.Revision)
		}
		if v.Run != nil {
			return View{}, fmt.Errorf("%w: 任务集已由协作占用", ErrConflict)
		}
		if v.Archived {
			return View{}, fmt.Errorf("%w: 任务集已归档", ErrConflict)
		}
		if action != "update" {
			p = current
		} else if v.Source != nil && p != nil {
			v.ChangedFiles = current.Changes(p.Files).CountFiles()
		}
	}
	switch action {
	case "create", "update":
		if p == nil || len(v.Results) > 0 {
			return View{}, fmt.Errorf("%w: 请复制为新草稿后修改", ErrConflict)
		}
		if err := s.publishVersion(&v, p, digest(p)); err != nil {
			return View{}, err
		}
	case "archive":
		v.Archived = true
	case "complete", "cancel":
		before, err := v.view(p)
		if err != nil {
			return View{}, err
		}
		if _, done := v.Results[c.Task]; done || !slices.ContainsFunc(p.Tasks, func(t Task) bool { return t.ID == c.Task }) {
			return View{}, fmt.Errorf("%w: 请选择未完成的任务", ErrConflict)
		}
		result := Result{State: Completed, At: time.Now().UTC()}
		if action == "cancel" {
			if strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 4096 {
				return View{}, fmt.Errorf("%w: 需要取消原因（最多 4096 字节）", ErrConflict)
			}
			result.State, result.Reason = Cancelled, c.Reason
		} else if !slices.Contains(before.Ready, c.Task) {
			return View{}, fmt.Errorf("%w: 前置任务未完成 %v", ErrConflict, before.BlockedBy[c.Task])
		}
		if v.Results == nil {
			v.Results = map[string]Result{}
		}
		v.Results[c.Task] = result
	default:
		return View{}, ErrDenied
	}
	v.Revision++
	view, err := v.view(p)
	if err != nil {
		return View{}, err
	}
	if err = s.save(v, 1<<20); err != nil {
		return View{}, err
	}
	return view, nil
}

func (s *Store) publishVersion(v *snapshot, p *Package, sum string) error {
	if err := publish(filepath.Join(s.root, v.ID), p, sum); err != nil {
		return err
	}
	v.Versions = append(v.Versions, sum)
	if v.Source != nil {
		v.Title, v.Count = p.Title, len(p.Tasks)
	}
	return nil
}

func taskSetID(o Owner, operation string) string {
	key, _ := json.Marshal([]any{o, operation})
	return fmt.Sprintf("%x", sha256.Sum256(key))
}

func (s *Store) save(v snapshot, limit int64) error {
	if err := s.writer.Save(filepath.Join(s.root, v.ID, "state.json"), v, limit); err != nil {
		if errors.Is(err, persistence.ErrCommitUnknown) {
			s.drafts = nil
		}
		return err
	}
	if s.drafts != nil {
		s.indexDraft(v)
	}
	return nil
}
