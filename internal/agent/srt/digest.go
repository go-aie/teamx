package srt

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Read a bounded batch ahead on cold filesystems. Hashing still consumes the
// original lexical stream, including modes, sizes and symlink text. This is not
// a hash of per-file hashes: existing deployment identities must stay identical.
func digestProtectedTree(root string, check func(string, os.FileInfo) error) (string, error) {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return digestPath(root, check)
	}
	type entry struct {
		path, rel string
		info      os.FileInfo
		data      []byte
		file      *os.File
		err       error
	}
	hash := sha256.New()
	batch := make([]entry, 0, 32)
	flush := func() error {
		var workers sync.WaitGroup
		for worker := range min(8, len(batch)) {
			workers.Go(func() {
				for i := worker; i < len(batch); i += 8 {
					e := &batch[i]
					if e.err = check(e.path, e.info); e.err != nil {
						continue
					}
					switch {
					case e.info.IsDir():
					case e.info.Mode().IsRegular():
						e.file, e.err = os.Open(e.path)
						if e.err == nil && e.info.Size() <= 128<<10 {
							e.data = make([]byte, e.info.Size()+1)
							var n int
							n, e.err = io.ReadFull(e.file, e.data)
							_ = e.file.Close()
							e.file = nil
							if (e.err == io.EOF || e.err == io.ErrUnexpectedEOF) && int64(n) == e.info.Size() {
								e.data, e.err = e.data[:n], nil
							} else if e.err == nil {
								e.err = errors.New("dependency changed size while measuring")
							}
						}
					case e.info.Mode()&os.ModeSymlink != 0:
						var target string
						target, e.err = filepath.EvalSymlinks(e.path)
						if e.err != nil || !within(root, target) {
							e.err = errors.New("dependency symlink leaves pinned release")
						} else {
							var link string
							link, e.err = os.Readlink(e.path)
							e.data = []byte(link)
						}
					default:
						e.err = errors.New("unsupported dependency file")
					}
				}
			})
		}
		workers.Wait()
		var result error
		buffer := make([]byte, 32<<10)
		for _, e := range batch {
			if result == nil {
				result = e.err
			}
			if result == nil {
				fmt.Fprintf(hash, "%s\x00%d\x00%d\x00", e.rel, e.info.Mode(), e.info.Size())
				if e.file != nil {
					_, result = io.CopyBuffer(hash, e.file, buffer)
				} else {
					_, result = hash.Write(e.data)
				}
				fmt.Fprint(hash, "\x00")
			}
			if e.file != nil {
				_ = e.file.Close()
			}
		}
		clear(batch)
		batch = batch[:0]
		return result
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		batch = append(batch, entry{path: path, rel: rel, info: info})
		if len(batch) == cap(batch) {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	return hex.EncodeToString(hash.Sum(nil)), err
}
