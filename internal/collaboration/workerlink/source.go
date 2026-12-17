package workerlink

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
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
func (t Tree) valid() bool {
	size := 0
	names := map[string]bool{}
	if len(t) > 8192 {
		return false
	}
	for name, f := range t {
		size += len(f.Data)
		key := strings.ToLower(name)
		if size > 32<<20 || len(f.Data) > 8<<20 || !allowed(name) || names[key] || f.Data == nil {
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
func Scan(dir string, managed bool) (Tree, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	tree := Tree{}
	size := 0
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
		if e != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 || int64(size)+info.Size() > 32<<20 || len(tree) >= 8192 {
			return ErrSource
		}
		data, e := root.ReadFile(name)
		if e != nil || int64(len(data)) != info.Size() {
			return ErrSource
		}
		size += len(data)
		tree[name] = File{data, info.Mode()&0100 != 0}
		return nil
	})
	if err != nil || !tree.valid() {
		return nil, ErrSource
	}
	return tree, nil
}
func (base Tree) Diff(target Tree) Delta {
	d := Delta{Base: Digest(base), Target: Digest(target), Put: Tree{}}
	for n := range base {
		if _, ok := target[n]; !ok {
			d.Remove = append(d.Remove, n)
		}
	}
	slices.Sort(d.Remove)
	for n, f := range target {
		if old, ok := base[n]; !ok || old.Executable != f.Executable || !slices.Equal(old.Data, f.Data) {
			d.Put[n] = f
		}
	}
	return d
}
func (base Tree) Target(d Delta) (Tree, error) {
	if Digest(base) != d.Base || len(d.Remove)+len(d.Put) > 256 {
		return nil, ErrSource
	}
	t := Tree{}
	for n, f := range base {
		t[n] = f
	}
	for _, n := range d.Remove {
		if _, ok := t[n]; !ok {
			return nil, ErrSource
		}
		delete(t, n)
	}
	for n, f := range d.Put {
		t[n] = f
	}
	if !t.valid() || Digest(t) != d.Target || Digest(base.Diff(t)) != Digest(d) {
		return nil, ErrSource
	}
	return t, nil
}

// Materialize only in a fresh directory. Exclusive creation also catches
// aliases on case-insensitive and Unicode-normalizing file systems.
func (t Tree) Materialize(dir string) error {
	if !t.valid() {
		return ErrSource
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	for n, f := range t {
		if e = put(root, n, f); e != nil {
			return e
		}
	}
	got, e := Scan(dir, false)
	if e != nil || Digest(got) != Digest(t) {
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
func Apply(ctx context.Context, dir, stage string, base Tree, d Delta) error {
	target, e := base.Target(d)
	if e != nil {
		return e
	}
	if e = os.Mkdir(stage, 0700); e != nil {
		return e
	}
	if e = target.Materialize(stage); e != nil {
		return e
	}
	current, e := Scan(dir, true)
	if e != nil || Digest(current) != d.Base {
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
		if _, ok := base[n]; ok {
			if e = root.Remove(n); e != nil {
				return e
			}
		}
		if e = put(root, n, f); e != nil {
			return e
		}
	}
	current, e = Scan(dir, true)
	if e != nil || Digest(current) != d.Target {
		return ErrSource
	}
	return os.RemoveAll(filepath.Clean(stage))
}
