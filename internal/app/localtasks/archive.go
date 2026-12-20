package localtasks

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/persistence"
)

const MaxArchiveBytes = MaxPackageBytes + 5<<20

// Read each entry through its actual EOF (including the ZIP checksum), with
// independent limits on compressed input and expanded content.
func ParseZIP(data []byte) (*Package, error) {
	if len(data) > MaxArchiveBytes {
		return nil, fmt.Errorf("ZIP 超过大小限制")
	}
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	if len(r.File) > 2*MaxFiles {
		return nil, fmt.Errorf("ZIP 条目过多")
	}
	var files []File
	total := 0
	for _, entry := range r.File {
		name := entry.Name
		if entry.Mode().IsDir() && entry.UncompressedSize64 == 0 {
			dir := strings.TrimSuffix(name, "/")
			if validPath(dir+"/x.md") && (dir == "tasks" || dir == "assets" || strings.HasPrefix(dir, "assets/")) {
				continue
			}
		}
		if !entry.Mode().IsRegular() || !validPath(name) || len(files) >= MaxFiles {
			return nil, fmt.Errorf("无效的 ZIP 条目 %q", name)
		}
		r, err := entry.Open()
		if err != nil {
			return nil, err
		}
		data, err := readLimited(r, &total)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		files = append(files, File{Name: name, Data: data})
	}
	return Parse(files)
}

func (p *Package) ZIP() ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(p.Files)) {
		f, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(p.Files[name]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func digest(p *Package) string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(p.Files)) {
		for _, b := range [][]byte{[]byte(name), p.Files[name]} {
			h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(b))))
			h.Write(b)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func readVersion(dir, want string) (*Package, error) {
	var files []File
	total := 0
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !validPath(name) || !entry.Type().IsRegular() || len(files) >= MaxFiles {
			return persistence.ErrInvalid
		}
		f, err := os.Open(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		data, err := readLimited(f, &total)
		if err != nil {
			return err
		}
		files = append(files, File{Name: name, Data: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	p, err := Parse(files)
	if err != nil || digest(p) != want {
		return nil, persistence.ErrInvalid
	}
	return p, nil
}

func readLimited(r io.ReadCloser, total *int) ([]byte, error) {
	defer r.Close()
	limit := min(MaxFileBytes, MaxPackageBytes-*total)
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("文件或任务包超过大小限制")
	}
	*total += len(data)
	return data, nil
}

// Only state.json publishes a version. A rename interrupted before Save can
// leave an unreferenced directory, which is checked before reuse.
func publish(base string, p *Package, sum string) error {
	versions := filepath.Join(base, "versions")
	if err := persistence.MakeDurableDir(versions); err != nil {
		return err
	}
	dest := filepath.Join(versions, sum)
	if info, err := os.Lstat(dest); err == nil {
		if !info.IsDir() {
			return persistence.ErrInvalid
		}
		if _, err = readVersion(dest, sum); err != nil {
			return err
		}
		return persistence.SyncDirectory(versions)
	} else if !os.IsNotExist(err) {
		return err
	}
	stage, err := os.MkdirTemp(versions, ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for name, data := range p.Files {
		if !validPath(name) {
			return persistence.ErrInvalid
		}
		target := filepath.Join(stage, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		if _, err = f.Write(data); err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if _, err := readVersion(stage, sum); err != nil {
		return err
	}
	if err := filepath.WalkDir(stage, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			return persistence.SyncDirectory(path)
		}
		return err
	}); err != nil {
		return err
	}
	if err = os.Rename(stage, dest); err != nil {
		return err
	}
	return persistence.SyncDirectory(versions)
}
