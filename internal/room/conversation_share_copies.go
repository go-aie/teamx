package room

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const shareCopiesDir = "conversation-share-files"

func (g conversationShareGrant) validateFiles() error {
	if len(g.Files) > maxSharedFiles || (len(g.Files) == 0) != (g.FilesDigest == "") || !validContentDigest(g.FilesDigest) {
		return ErrInvalid
	}
	var total int64
	ids := map[string]bool{}
	positions := map[shareFileRef]bool{}
	for _, f := range g.Files {
		if !validSpaceID(f.ID) || ids[f.ID] || !validWorkspaceFilePath(f.Path) || f.Name != path.Base(f.Path) || f.Size < 0 || f.Size > maxSharedFileBytes || f.Mtime.IsZero() || len(f.Refs) == 0 || sharedFileKind(f.Name) == "" || f.Kind != "download" && f.Kind != sharedFileKind(f.Name) {
			return ErrInvalid
		}
		for _, v := range []string{f.Source, f.Candidate, f.Version, f.Digest} {
			if v == "" || !validContentDigest(v) {
				return ErrInvalid
			}
		}
		ids[f.ID] = true
		total += f.Size
		for _, ref := range f.Refs {
			if positions[ref] || ref.Seq <= g.ClearedThrough || ref.Seq > g.ThroughSeq || ref.Number < 1 || ref.Link < 1 {
				return ErrInvalid
			}
			positions[ref] = true
		}
	}
	if total > maxSharedTotalBytes || len(positions) > maxShareLinks {
		return ErrCapacity
	}
	return nil
}

func (s *conversationShareStore) copiesPath() string {
	return filepath.Join(filepath.Dir(s.path), shareCopiesDir)
}

func privateShareDirectory(name string) error {
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return ErrInvalid
	}
	return nil
}

// Serialize staging and collection independently of the grant lock. A stop
// can still revoke while another request is copying. The writer will then
// lose its revision check and collect the unused directory on exit.
func (s *conversationShareStore) collectCopies() {
	s.copiesMu.Lock()
	defer s.copiesMu.Unlock()
	s.collectCopiesLocked()
}

func (s *conversationShareStore) collectCopiesLocked() {
	if privateShareDirectory(s.copiesPath()) != nil {
		return
	}
	s.mu.Lock()
	catalog := s.catalog()
	if s.loadErr != nil || s.pending != "" || catalog == nil {
		s.mu.Unlock()
		return
	}
	keep := map[string]bool{}
	now := s.now()
	for _, r := range s.file.Records {
		if r.Grant != nil && len(r.Grant.Files) > 0 && now.Before(r.Grant.ExpiresAt) && slices.ContainsFunc(catalog.rooms, func(room roomRuntimeSummary) bool { return room.RoomIdentity == r.RoomIdentity }) {
			keep[r.Grant.ShareID] = true
		}
	}
	s.mu.Unlock()
	entries, err := os.ReadDir(s.copiesPath())
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !keep[name] && (validSpaceID(name) || strings.HasPrefix(name, ".prepare-")) {
			_ = os.RemoveAll(filepath.Join(s.copiesPath(), name))
		}
	}
}

func (s *conversationShareStore) prepareCopies(ctx context.Context, checked checkedShareFiles) (string, error) {
	s.collectCopiesLocked()
	base := s.copiesPath()
	if err := os.Mkdir(base, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if err := privateShareDirectory(base); err != nil {
		return "", err
	}
	if err := syncDirectory(filepath.Dir(base)); err != nil {
		return "", err
	}
	var size int64
	for _, file := range checked.files {
		size += file.Size
	}
	err := filepath.WalkDir(base, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			size += info.Size()
			if size > maxSpaceShareBytes {
				return errShareFilesLimit
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return "", err
	}
	id, err := newOpaqueID()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, ".prepare-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	for i, data := range checked.data {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		f := &checked.files[i]
		f.ID, err = newOpaqueID()
		if err != nil {
			return "", err
		}
		file, err := os.OpenFile(filepath.Join(dir, f.ID), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return "", err
		}
		_, err = file.Write(data)
		if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
			return "", err
		}
	}
	if err := syncDirectory(dir); err != nil {
		return "", err
	}
	if err := os.Rename(dir, filepath.Join(base, id)); err != nil {
		return "", err
	}
	return id, syncDirectory(base)
}

// Resolve identifiers from the verified manifest only. Never recover missing
// bytes by consulting a live workspace, even when its path still exists.
func (s *conversationShareStore) readCopy(ctx context.Context, grant conversationShareGrant, id string) (shareFileView, []byte, error) {
	var empty shareFileView
	index := slices.IndexFunc(grant.Files, func(f sharedFile) bool { return f.ID == id })
	if index < 0 {
		return empty, nil, errShareUnavailable
	}
	f := grant.Files[index]
	dir := filepath.Join(s.copiesPath(), grant.ShareID)
	if privateShareDirectory(s.copiesPath()) != nil || privateShareDirectory(dir) != nil {
		return empty, nil, errShareFileUnavailable
	}
	name := filepath.Join(dir, f.ID)
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != f.Size {
		return empty, nil, errShareFileUnavailable
	}
	file, err := os.Open(name)
	if err != nil {
		return empty, nil, errShareFileUnavailable
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return empty, nil, errShareFileUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	data := make([]byte, int(f.Size))
	if _, err := io.ReadFull(&contextFileReader{ctx: ctx, reader: file}, data); err != nil || sharedFileDigest(data) != f.Digest || ctx.Err() != nil {
		return empty, nil, errShareFileUnavailable
	}
	return f.shareFileView, data, nil
}
