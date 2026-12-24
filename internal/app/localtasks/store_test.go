package localtasks

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/persistence"
)

func testOwner() Owner {
	return Owner{Space: "home", RoomIdentity: identity.RoomIdentity{RoomID: "chat", RoomInstance: "first"}, Human: "owner"}
}

func TestPublication(t *testing.T) {
	root := t.TempDir()
	ops := persistence.DefaultOperations()
	fail := false
	rename := ops.Rename
	ops.Rename = func(a, b string) error {
		if fail {
			return errors.New("interrupted before snapshot rename")
		}
		return rename(a, b)
	}
	store := NewStore(root, persistence.NewWriter(ops))
	owner := testOwner()
	p, err := draft("a").Package()
	if err != nil {
		t.Fatal(err)
	}
	origin := DraftOrigin{SourceSeq: 1, AgentID: "agent", MembershipID: "original"}
	fail = true
	if _, err := store.CreateDraft(owner, origin, "lost", p); !errors.Is(err, persistence.ErrCommitUnknown) || len(store.Drafts(owner)) != 0 {
		t.Fatal("unpublished draft", err)
	}
	fail = false
	store = NewStore(root, persistence.NewWriter(ops))
	if len(store.Drafts(owner)) != 0 {
		t.Fatal("orphan package became a card")
	}
	first, err := store.CreateDraft(owner, origin, "lost", p)
	if err != nil {
		t.Fatal(err)
	}
	cards := store.Drafts(owner)
	if len(cards) != 1 || cards[0].DraftOrigin != origin || cards[0].CreatedAt.IsZero() {
		t.Fatal(cards)
	}
	wrong := cards[0]
	wrong.MembershipID = "replacement"
	if _, err := store.ReadDraft(owner, wrong); !errors.Is(err, ErrDenied) {
		t.Fatal("replacement inherited a draft", err)
	}
	create := Change{Operation: "original"}
	v, err := store.Apply(owner, "create", create, p)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.Apply(owner, "create", create, p); err != nil || got.ID != v.ID || got.Revision != 1 {
		t.Fatal(got, err)
	}
	other, err := draft("b").Package()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Apply(owner, "create", create, other); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	change := Change{ID: v.ID, Expected: 1}
	fail = true
	if _, err := store.Apply(owner, "update", change, other); !errors.Is(err, persistence.ErrCommitUnknown) {
		t.Fatal(err)
	}
	if _, err := store.Apply(owner, "archive", change, nil); !errors.Is(err, persistence.ErrCommitUnknown) {
		t.Fatal(err)
	}
	store = NewStore(root, persistence.NewWriter(persistence.DefaultOperations()))
	// Lost response and restart. A legacy create without origin stays uncarded.
	if replay, err := store.CreateDraft(owner, origin, "lost", p); err != nil || replay != first {
		t.Fatal(replay, err)
	}
	if legacy, err := store.CreateDraft(owner, origin, create.Operation, p); err != nil || legacy.ID != v.ID {
		t.Fatal(legacy, err)
	}
	if !slices.Equal(store.Drafts(owner), cards) {
		t.Fatal(store.Drafts(owner))
	}
	if _, err := store.CreateDraft(owner, origin, "lost", other); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := store.Read(owner, v.ID, 2); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if got, err := store.Get(owner, v.ID); err != nil || got.Digest != v.Digest {
		t.Fatal(got, err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := store.Apply(owner, "update", change, other); results <- err }()
	}
	a, b := <-results, <-results
	if !(errors.Is(a, ErrConflict) && b == nil || errors.Is(b, ErrConflict) && a == nil) {
		t.Fatal(a, b)
	}
	got, err := store.Get(owner, v.ID)
	if err != nil || got.Version != 2 || got.Tasks[0].ID != "b" {
		t.Fatal(got, err)
	}
	for _, field := range []string{"space", "instance", "room", "human"} {
		wrong := owner
		switch field {
		case "space":
			wrong.Space += "x"
		case "instance":
			wrong.RoomInstance += "x"
		case "room":
			wrong.RoomID += "x"
		case "human":
			wrong.Human += "x"
		}
		if len(store.Drafts(wrong)) != 0 {
			t.Fatal(field)
		}
		if list, err := store.List(wrong); err != nil || len(list) != 0 {
			t.Fatal(field, list, err)
		}
		if _, err := store.Read(wrong, v.ID, 1); !errors.Is(err, ErrDenied) {
			t.Fatal(field, err)
		}
		if _, err := store.Apply(wrong, "archive", Change{ID: v.ID, Expected: 2}, nil); !errors.Is(err, ErrDenied) {
			t.Fatal(field, err)
		}
	}
	second, err := store.CreateDraft(owner, origin, "another", p)
	if err != nil || second.ID == first.ID || len(store.Drafts(owner)) != 2 {
		t.Fatal(second, err)
	}
	if _, err := store.CreateDraft(owner, origin, origin.OperationKey(""), p); !errors.Is(err, ErrConflict) || len(store.Drafts(owner)) != 2 {
		t.Fatal("default create after named drafts", err)
	}
	pinned := Version{owner, first.ID, first.Version, first.Digest}
	if err := store.Reserve(pinned, "start"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadDraft(owner, cards[0]); !errors.Is(err, ErrConflict) {
		t.Fatal("stale draft after reservation", err)
	}
	target := identity.RoomIdentity{RoomID: "work", RoomInstance: "instance"}
	if err := store.Bind(pinned, "start", target); err != nil {
		t.Fatal(err)
	}
	if replay, err := store.CreateDraft(owner, origin, "lost", p); err != nil || replay != first {
		t.Fatal(replay, err)
	}
	if err := os.WriteFile(filepath.Join(store.root, second.ID, "state.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	store = NewStore(root, persistence.NewWriter(persistence.DefaultOperations()))
	cards = store.Drafts(owner)
	if len(cards) != 1 || !cards[0].Reserved || cards[0].Room != target || cards[0].Revision != 3 {
		t.Fatal(cards)
	}
	file := filepath.Join(root, "tasksets", v.ID, "versions", got.Digest, "README.md")
	if err := os.WriteFile(file, append(other.Files["README.md"], 'x'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(owner, v.ID); !errors.Is(err, persistence.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestManualResults(t *testing.T) {
	o := testOwner()
	s := NewStore(t.TempDir(), persistence.NewWriter(persistence.DefaultOperations()))
	plan := draft("a", "b")
	plan.Tasks[1].DependsOn = []string{"a"}
	p, err := plan.Package()
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Apply(o, "create", Change{Operation: "draft"}, p)
	if err != nil {
		t.Fatal(err)
	}
	c := Change{ID: v.ID, Expected: 1, Task: "b"}
	if _, err = s.Apply(o, "complete", c, nil); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c.Task = "a"
	c.Reason = "out of scope"
	cancelled, err := s.Apply(o, "cancel", c, nil)
	if err != nil || cancelled.Version != 1 || cancelled.Revision != 2 || cancelled.Results["a"].Reason != c.Reason || !slices.Equal(cancelled.BlockedBy["b"], []string{"a"}) {
		t.Fatal(cancelled, err)
	}
	c = Change{ID: v.ID, Expected: 2, Task: "b"}
	if _, err = s.Apply(o, "complete", c, nil); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = s.Apply(o, "update", Change{ID: v.ID, Expected: 2}, p); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = s.Apply(o, "archive", Change{ID: v.ID, Expected: 2}, nil); err != nil {
		t.Fatal(err)
	}
	c.Expected = 3
	c.Reason = "later"
	if _, err = s.Apply(o, "cancel", c, nil); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestZIPRejectsUnsafeEntries(t *testing.T) {
	for _, bad := range []File{
		{Name: "../outside"}, {Name: "assets/link", Mode: fs.ModeSymlink}, {Name: "tasks/A.md"}, {Name: "state.json"},
		{Name: "assets/bomb", Data: make([]byte, MaxFileBytes+1)},
	} {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for _, file := range append(raw("id: a\ntitle: A", "work"), bad) {
			h := &zip.FileHeader{Name: file.Name, Method: zip.Deflate}
			h.SetMode(file.Mode)
			f, err := w.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write(file.Data); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := ParseZIP(buf.Bytes()); err == nil {
			t.Fatal(bad.Name)
		}
	}
}

func TestDraftEditSettlement(t *testing.T) {
	root, owner := t.TempDir(), testOwner()
	ops := persistence.DefaultOperations()
	loseReply := false
	rename := ops.Rename
	ops.Rename = func(from, to string) error {
		if err := rename(from, to); err != nil {
			return err
		}
		if loseReply {
			return errors.New("interrupted after replacement")
		}
		return nil
	}
	store := NewStore(root, persistence.NewWriter(ops))
	initial := draft("api", "unused")
	initial.Body = "旧稿\n\n## 计划级验收标准\n历史原文"
	original, err := initial.Package()
	if err != nil {
		t.Fatal(err)
	}
	origin := DraftOrigin{SourceSeq: 1, AgentID: "assistant", MembershipID: "original"}
	if _, err := store.CreateDraft(owner, origin, "create", original); err != nil {
		t.Fatal(err)
	}
	base := store.Drafts(owner)[0]
	if r, err := store.SaveDraft(owner, base, 2, original, nil); err != nil || r.Status != "unchanged" || r.Version != 1 || store.Drafts(owner)[0] != base {
		t.Fatal(r, err)
	}
	if historical, err := store.Read(owner, base.ID, 1); err != nil || historical.Acceptance != "" || historical.Body != initial.Body {
		t.Fatal("old heading changed meaning", err)
	}
	revision := draft("api")
	revision.Body = "示例\n\n```md\n## 计划级验收标准\n```"
	revision.Acceptance = "原文"
	changed, err := revision.Package()
	if err != nil {
		t.Fatal(err)
	}
	deleted := []string{"tasks/002.md"}
	if _, err := store.SaveDraft(owner, base, 2, changed, deleted); !errors.Is(err, ErrConflict) {
		t.Fatal("no-op reused", err)
	}
	if _, err := store.SaveDraft(owner, base, 3, changed, nil); !errors.Is(err, ErrDeletion) {
		t.Fatal("implicit deletion", err)
	}
	loseReply = true
	if _, err := store.SaveDraft(owner, base, 3, changed, deleted); !errors.Is(err, persistence.ErrCommitUnknown) {
		t.Fatal(err)
	}
	store = NewStore(root, persistence.NewWriter(persistence.DefaultOperations()))
	got, err := store.SavedEdit(owner, base, 3)
	if err != nil || got == nil || got.Status != "published" || got.Version != 2 || got.Count != 1 || store.Drafts(owner)[0].ChangedFiles != got.CountFiles() || !slices.Equal(got.Deleted, deleted) || len(got.Moved) != 0 {
		t.Fatal(got, err)
	}
	if _, err := store.SaveDraft(owner, base, 4, original, nil); !errors.Is(err, ErrConflict) {
		t.Fatal("stale base", err)
	}
	if _, err := store.SaveDraft(owner, base, 3, original, nil); !errors.Is(err, ErrConflict) {
		t.Fatal("changed retry", err)
	}
	if _, err := store.Apply(owner, "update", Change{ID: base.ID, Expected: 2}, original); err != nil {
		t.Fatal(err)
	}
	if replay, err := store.SaveDraft(owner, base, 3, changed, deleted); err != nil || replay.DraftReceipt != got.DraftReceipt || store.Drafts(owner)[0].Version != 3 {
		t.Fatal(replay, err)
	}
	wrong := base
	wrong.MembershipID = "other"
	if _, err := store.SavedEdit(owner, wrong, 3); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	// A declared move can publish on the first attempt. The receipt must
	// explain the same ID at a different path even if its content changed.
	next := store.Drafts(owner)[0]
	move := TaskMove{ID: "api", From: "tasks/001.md", To: "tasks/008.md"}
	moved, err := Parse([]File{
		{Name: "README.md", Data: original.Files["README.md"]},
		{Name: "tasks/002.md", Data: original.Files["tasks/002.md"]},
		{Name: move.To, Data: []byte("---\nid: api\ntitle: API\n---\nupdated")},
	})
	if err != nil {
		t.Fatal(err)
	}
	published, err := store.SaveDraft(owner, next, 5, moved, []string{move.From})
	if err != nil || published.CountFiles() != 2 || !slices.Equal(published.Moved, []TaskMove{move}) {
		t.Fatal(published, err)
	}
	if replay, err := store.SavedEdit(owner, next, 5); err != nil || replay == nil || !slices.Equal(replay.Moved, published.Moved) {
		t.Fatal(replay, err)
	}
	for _, action := range []string{"complete", "archive", "reserve"} {
		s := NewStore(t.TempDir(), persistence.NewWriter(persistence.DefaultOperations()))
		r, err := s.CreateDraft(owner, origin, "create", original)
		if err != nil {
			t.Fatal(err)
		}
		if action == "reserve" {
			err = s.Reserve(Version{owner, r.ID, 1, r.Digest}, "run")
		} else {
			_, err = s.Apply(owner, action, Change{ID: r.ID, Expected: 1, Task: "api"}, nil)
		}
		if err != nil {
			t.Fatal(action, err)
		}
		if _, err = s.SaveDraft(owner, s.Drafts(owner)[0], 3, changed, deleted); !errors.Is(err, ErrConflict) {
			t.Fatal(action, err)
		}
	}
}
