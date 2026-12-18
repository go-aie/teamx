package workerlink

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path"
)

const ArchiveType = "application/gzip"

func (s Snapshot) WriteArchive(ctx context.Context, w io.Writer) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	err := s.each(func(name string, f File) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		mode := int64(0600)
		if f.Executable {
			mode = 0700
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(f.Data)), Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := tw.Write(f.Data)
		return err
	})
	// An interrupted archive must never have a valid gzip trailer.
	if err != nil {
		return err
	}
	if err = tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// ReceiveArchive only writes into an empty staging directory. Bound both
// compressed input and expanded tar metadata, including extended headers.
func ReceiveArchive(r io.Reader, dir, digest string) (Manifest, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	gz, err := gzip.NewReader(io.LimitReader(r, maxSource+32<<20))
	if err != nil {
		return nil, ErrSource
	}
	defer gz.Close()
	expanded := &io.LimitedReader{R: gz, N: maxSource + 24<<20}
	tr := tar.NewReader(expanded)
	var size int64
	count := 0
	buf := make([]byte, 32<<10)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || h.Typeflag != tar.TypeReg || !allowed(h.Name) || h.Size < 0 || h.Size > maxFile || size+h.Size > maxSource || count >= maxFiles || h.Mode != 0600 && h.Mode != 0700 {
			return nil, ErrSource
		}
		size += h.Size
		count++
		if err = root.MkdirAll(path.Dir(h.Name), 0700); err != nil {
			return nil, err
		}
		out, err := root.OpenFile(h.Name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, h.FileInfo().Mode().Perm())
		if err != nil {
			return nil, err
		}
		n, err := io.CopyBuffer(out, tr, buf)
		if out.Close() != nil || err != nil || n != h.Size {
			return nil, ErrSource
		}
	}
	// Read through the gzip checksum and reject trailing payloads.
	if n, err := expanded.Read(buf); n != 0 || err != io.EOF || expanded.N == 0 {
		return nil, ErrSource
	}
	got, err := Scan(dir, false)
	if err != nil || len(got.Files) != count || Digest(got.Files) != digest {
		return nil, ErrSource
	}
	return got.Files, nil
}
