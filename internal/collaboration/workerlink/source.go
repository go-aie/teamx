package workerlink

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const MaxTransfer = 64 << 20

var ErrSource = errors.New("unsupported source tree or changed baseline; inspect original workspace")

type File struct {
	Data       []byte
	Executable bool
}
type Tree map[string]File
type Delta struct {
	Base, Target string
	Remove       []string
	Put          Tree
}

func Digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return Fingerprint(string(b))
}

func allowed(name string) bool {
	if !fs.ValidPath(name) || name == "." || len(name) > 1024 || strings.ContainsAny(name, "\\:\r\n\x00") {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(name), "/") {
		if strings.TrimSpace(part) != part || strings.HasSuffix(part, ".") || strings.HasPrefix(part, ".env.") || strings.HasSuffix(part, ".pem") || strings.HasSuffix(part, ".key") {
			return false
		}
		switch part {
		case ".git", ".scion", ".teamx", ".codex", ".ssh", ".aws", ".env", ".npmrc", ".netrc", "auth.json", "credentials", "id_rsa", "id_ed25519", "node_modules", "__pycache__":
			return false
		}
	}
	return true
}

const (
	maxFiles  = 8192
	maxFile   = 8 << 20
	maxSource = 128 << 20
	maxDelta  = 32 << 20
)

type Entry struct {
	SHA256     string
	Size       int64
	Executable bool
}
type Manifest map[string]Entry

// Snapshot reads unchanged files from the workspace. The overlay holds only
// uploaded files or the originals from a durable undo receipt.
type Snapshot struct {
	Files   Manifest
	dir     string
	overlay Tree
}

func entry(f File) Entry {
	sum := sha256.Sum256(f.Data)
	return Entry{hex.EncodeToString(sum[:]), int64(len(f.Data)), f.Executable}
}

func (t Manifest) Valid() bool {
	if t == nil || len(t) > maxFiles {
		return false
	}
	var size int64
	names := map[string]bool{}
	for name, f := range t {
		size += f.Size
		key := strings.ToLower(name)
		if f.Size < 0 || f.Size > maxFile || size > maxSource || len(f.SHA256) != 64 || !allowed(name) || names[key] {
			return false
		}
		names[key] = true
	}
	for name := range names {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if names[dir] {
				return false
			}
		}
	}
	return true
}

func Scan(dir string, managed bool) (Snapshot, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Snapshot{}, err
	}
	defer root.Close()
	files := Manifest{}
	var size int64
	buf := make([]byte, 32<<10)
	hash := sha256.New()
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if name == "." {
			return nil
		}
		if managed && d.IsDir() && (name == ".git" || name == ".scion") {
			return fs.SkipDir
		}
		if !allowed(name) {
			return ErrSource
		}
		if d.IsDir() {
			return nil
		}
		info, e := d.Info()
		if e != nil || !info.Mode().IsRegular() || info.Size() > maxFile || size+info.Size() > maxSource || len(files) >= maxFiles {
			return ErrSource
		}
		in, e := root.Open(name)
		if e != nil {
			return e
		}
		hash.Reset()
		n, e := io.CopyBuffer(hash, io.LimitReader(in, info.Size()+1), buf)
		if in.Close() != nil || e != nil || n != info.Size() {
			return ErrSource
		}
		size += n
		files[name] = Entry{hex.EncodeToString(hash.Sum(nil)), n, info.Mode()&0100 != 0}
		return nil
	})
	if err != nil || !files.Valid() {
		return Snapshot{}, ErrSource
	}
	return Snapshot{Files: files, dir: dir}, nil
}

// Verify before releasing any bytes to the peer, even if the file changed
// between dispatch and download.
func (s Snapshot) read(root *os.Root, name string, buf []byte) (File, error) {
	meta := s.Files[name]
	f, ok := s.overlay[name]
	if !ok {
		if root == nil {
			return File{}, ErrSource
		}
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() != meta.Size || (info.Mode()&0100 != 0) != meta.Executable {
			return File{}, ErrSource
		}
		in, err := root.Open(name)
		if err != nil {
			return File{}, err
		}
		if int64(cap(buf)) < meta.Size || buf == nil {
			buf = make([]byte, meta.Size)
		}
		f = File{buf[:meta.Size], meta.Executable}
		_, err = io.ReadFull(in, f.Data)
		if in.Close() != nil || err != nil {
			return File{}, ErrSource
		}
	}
	if entry(f) != meta {
		return File{}, ErrSource
	}
	return f, nil
}

func (base Manifest) Changes(target Manifest) (put, remove []string) {
	for n := range base {
		if _, ok := target[n]; !ok {
			remove = append(remove, n)
		}
	}
	for n, f := range target {
		if base[n] != f {
			put = append(put, n)
		}
	}
	slices.Sort(remove)
	return
}

func (base Manifest) Diff(target Snapshot) (Delta, error) {
	put, remove := base.Changes(target.Files)
	if len(put)+len(remove) > 256 {
		return Delta{}, ErrSource
	}
	d := Delta{Base: Digest(base), Target: Digest(target.Files), Remove: remove, Put: Tree{}}
	var size int64
	root, err := os.OpenRoot(target.dir)
	if err != nil {
		return Delta{}, err
	}
	defer root.Close()
	for _, n := range put {
		size += target.Files[n].Size
		if size > maxDelta {
			return Delta{}, ErrSource
		}
		f, err := target.read(root, n, nil)
		if err != nil {
			return Delta{}, err
		}
		d.Put[n] = f
	}
	return d, nil
}

func (base Snapshot) Target(d Delta) (Snapshot, error) {
	if Digest(base.Files) != d.Base || len(d.Remove)+len(d.Put) > 256 || d.Put == nil || !slices.IsSorted(d.Remove) {
		return Snapshot{}, ErrSource
	}
	t := maps.Clone(base.Files)
	for _, n := range d.Remove {
		if _, ok := t[n]; !ok {
			return Snapshot{}, ErrSource
		}
		delete(t, n)
	}
	size := 0
	for n, f := range d.Put {
		size += len(f.Data)
		if size > maxDelta || f.Data == nil || len(f.Data) > maxFile {
			return Snapshot{}, ErrSource
		}
		meta := entry(f)
		if old, exists := base.Files[n]; exists && (old == meta || slices.Contains(d.Remove, n)) {
			return Snapshot{}, ErrSource
		}
		t[n] = meta
	}
	if !t.Valid() || Digest(t) != d.Target {
		return Snapshot{}, ErrSource
	}
	overlay := Tree{}
	for n, f := range base.overlay {
		if _, ok := t[n]; ok {
			overlay[n] = f
		}
	}
	maps.Copy(overlay, d.Put)
	return Snapshot{Files: t, dir: base.dir, overlay: overlay}, nil
}

func (s Snapshot) each(fn func(string, File) error) error {
	if !s.Files.Valid() {
		return ErrSource
	}
	var root *os.Root
	if s.dir != "" {
		var err error
		root, err = os.OpenRoot(s.dir)
		if err != nil {
			return err
		}
		defer root.Close()
	}
	var buf []byte
	for _, n := range slices.Sorted(maps.Keys(s.Files)) {
		if int64(cap(buf)) < s.Files[n].Size {
			buf = make([]byte, min(maxFile, max(s.Files[n].Size, int64(cap(buf))*2)))
		}
		f, err := s.read(root, n, buf)
		if err != nil {
			return err
		}
		if err = fn(n, f); err != nil {
			return err
		}
	}
	return nil
}

func (t Tree) Materialize(dir string) error {
	files := Manifest{}
	for n, f := range t {
		files[n] = entry(f)
	}
	return (Snapshot{Files: files, overlay: t}).materialize(dir)
}
func (s Snapshot) materialize(dir string) error {
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	if e = s.each(func(n string, f File) error { return put(root, n, f) }); e != nil {
		return e
	}
	got, e := Scan(dir, false)
	if e != nil || !maps.Equal(got.Files, s.Files) {
		return ErrSource
	}
	return nil
}
func put(root *os.Root, n string, f File) error {
	if err := root.MkdirAll(path.Dir(n), 0700); err != nil {
		return err
	}
	mode := fs.FileMode(0600)
	if f.Executable {
		mode = 0700
	}
	out, e := root.OpenFile(n, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if e != nil {
		return e
	}
	_, e = out.Write(f.Data)
	return errors.Join(e, out.Close())
}

// Apply never overwrites a divergent workspace. Keep the verified staging
// tree on interruption so a partial application cannot become a new baseline.
func Apply(ctx context.Context, dir, stage string, base Snapshot, d Delta) error {
	target, e := base.Target(d)
	if e != nil {
		return e
	}
	if e = os.Mkdir(stage, 0700); e != nil {
		return e
	}
	if e = target.materialize(stage); e != nil {
		return e
	}
	current, e := Scan(dir, true)
	if e != nil || Digest(current.Files) != d.Base {
		return ErrSource
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	for _, n := range d.Remove {
		if e = root.Remove(n); e != nil {
			return e
		}
	}
	for n, f := range d.Put {
		if _, ok := base.Files[n]; ok {
			if e = root.Remove(n); e != nil {
				return e
			}
		}
		if e = put(root, n, f); e != nil {
			return e
		}
	}
	current, e = Scan(dir, true)
	if e != nil || Digest(current.Files) != d.Target {
		return ErrSource
	}
	return os.RemoveAll(filepath.Clean(stage))
}
