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
