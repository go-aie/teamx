package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

type baseline struct {
	Parent string
	Files  link.Manifest
}

func (t *deviceTurn) prepare(ctx context.Context, j link.Job, writer *persistence.Writer) error {
	if len(j.SourceDigest) != 64 {
		return link.ErrSource
	}
	dir := filepath.Dir(t.dir)
	path := filepath.Join(dir, "baseline.json")
	backup := filepath.Join(dir, "workspace.previous")
	if _, err := os.Lstat(backup); !errors.Is(err, os.ErrNotExist) {
		return link.ErrSource
	}
	const limit = 16 << 20
	var prior baseline
	err := persistence.ReadJSON(path, &prior, limit)
	fresh := errors.Is(err, os.ErrNotExist)
	if fresh {
		if j.Resume {
			return link.ErrSource
		}
		if _, err = os.Lstat(t.dir); !errors.Is(err, os.ErrNotExist) {
			return link.ErrSource
		}
	} else {
		if err != nil || !prior.Files.Valid() {
			return link.ErrSource
		}
		info, err := os.Lstat(t.dir)
		if err != nil || !info.IsDir() {
			return link.ErrSource
		}
		current, err := link.Scan(t.dir, false)
		if err != nil {
			return err
		}
		old := link.Digest(prior.Files)
		if prior.Parent == j.Parent {
			if old != j.SourceDigest {
				return link.ErrSource
			}
			t.base = prior.Files
			return nil
		}
		// After a delivery the local tree may already be the new baseline.
		digest := link.Digest(current.Files)
		if digest == j.SourceDigest {
			t.base = current.Files
			return writer.Save(path, baseline{j.Parent, t.base}, limit)
		}
		if digest != old {
			return link.ErrSource
		}
	}
	var stage string
	_, err = t.call(ctx, link.Event{Kind: "source", Receive: func(r io.Reader) error {
		tmp, e := os.MkdirTemp(dir, "source-")
		if e != nil {
			return e
		}
		files, e := link.ReceiveArchive(r, tmp, j.SourceDigest)
		if e != nil {
			if cleanup := os.RemoveAll(tmp); cleanup != nil {
				return errors.Join(e, cleanup)
			}
			return e
		}
		stage, t.base = tmp, files
		return nil
	}})
	if err != nil {
		return errors.Join(err, link.ErrSnapshotDownload)
	}
	if stage == "" {
		return link.ErrSource
	}
	defer os.RemoveAll(stage)
	if err = ctx.Err(); err != nil {
		return err
	}

	if !fresh {
		// Recheck after the download before moving the original workspace.
		current, err := link.Scan(t.dir, false)
		if err != nil || link.Digest(current.Files) != link.Digest(prior.Files) {
			return link.ErrSource
		}
		if err = os.Rename(t.dir, backup); err != nil {
			return err
		}
	}
	if err = os.Rename(stage, t.dir); err != nil {
		if !fresh {
			return errors.Join(err, os.Rename(backup, t.dir))
		}
		return err
	}
	if err = writer.Save(path, baseline{j.Parent, t.base}, limit); err != nil {
		return err
	}
	if !fresh {
		return os.RemoveAll(backup)
	}
	return nil
}
