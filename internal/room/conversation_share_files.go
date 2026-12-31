package room

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxSharedFiles      = 10
	maxSharedFileBytes  = 16 << 20
	maxSharedTotalBytes = 32 << 20
	maxSpaceShareBytes  = 512 << 20
)

var (
	errShareCopyFailed      = errors.New("could not prepare share copies")
	errShareFilesChanged    = errors.New("share files changed")
	errShareScanLimit       = errors.New("share file scan limit")
	errShareFilesLimit      = errors.New("share file limit")
	errShareFileUnavailable = errors.New("shared copy unavailable")
)

// Only this view, with a fresh ID per grant, may cross the visitor boundary.
type shareFileView struct {
	ID    string    `json:"file_id,omitempty"`
	Name  string    `json:"name"`
	Size  int64     `json:"size"`
	Mtime time.Time `json:"mtime,omitzero"`
	Kind  string    `json:"kind,omitempty"`
}

type shareFileInfo struct {
	shareFileView
	Candidate string `json:"candidate_id"`
	Source    string `json:"source"`
	Path      string `json:"path"`
	Author    string `json:"author"`
	Messages  []int  `json:"messages"`
	Version   string `json:"version,omitempty"`
}

type shareFileCandidate struct {
	shareFileInfo
	Reason string         `json:"reason,omitempty"`
	Refs   []shareFileRef `json:"-"`
}

type sharedFile struct {
	shareFileInfo
	Refs   []shareFileRef `json:"refs"`
	Digest string         `json:"digest"`
}

type shareFileSelection struct {
	FileIDs     []string `json:"file_ids,omitempty"`
	FilesDigest string   `json:"files_digest,omitempty"`
}

func (s shareFileSelection) validate() error {
	if len(s.FileIDs) > maxSharedFiles {
		return errShareFilesLimit
	}
	if !validContentDigest(s.FilesDigest) || len(s.FileIDs) == 0 && s.FilesDigest != "" {
		return ErrRequest
	}
	slices.Sort(s.FileIDs)
	for i, id := range s.FileIDs {
		if id == "" || !validContentDigest(id) || i > 0 && s.FileIDs[i-1] == id {
			return ErrRequest
		}
	}
	return nil
}

func sharedFileKind(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown":
		return "markdown"
	case ".txt":
		return "text"
	case ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".pdf":
		return "download"
	case ".png", ".jpg", ".jpeg", ".webp":
		return "image"
	}
	return ""
}

func sharedFileDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (f *shareFileCandidate) checkContent(ctx context.Context, data []byte) error {
	switch f.Kind {
	case "image":
		mimeType, _, err := workspaceImage(ctx, data)
		if err != nil {
			return err
		}
		ext := strings.ToLower(path.Ext(f.Name))
		if ext == ".jpg" {
			ext = ".jpeg"
		}
		if mimeType != "image/"+ext[1:] {
			return fileError("preview_type_unavailable")
		}
	case "text", "markdown":
		if len(data) > workspaceFileTextBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || strings.HasPrefix(http.DetectContentType(data), "text/html") {
			f.Kind = "download"
		}
	}
	return nil
}

// A file is located only via a visible message and its original member
// generation. No current workspace is substituted for an old binding.
func (m *roomManager) inspectShareFile(ctx context.Context, h shareMessageHistory, snapshot workspaceFileSnapshot, f *shareFileCandidate, read bool) ([]byte, error) {
	f.Kind = sharedFileKind(f.Name)
	if f.Kind == "" {
		return nil, fileError("preview_type_unavailable")
	}
	seq := f.Refs[0].Seq
	original, err := snapshot.withReference(h.room, seq)
	if err != nil {
		return nil, err
	}
	msg := original.reference
	var member managedMember
	for _, candidate := range snapshot.members {
		if candidate.MembershipID == msg.AuthorMembershipID {
			member = candidate
			break
		}
	}
	source, root, err := snapshot.source(member)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if source.RootID != msg.WorkspaceRootID {
		return nil, fileError("workspace_source_changed")
	}
	file, info, err := root.regular(f.Path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	f.Size, f.Mtime = info.Size(), info.ModTime().UTC()
	if f.Size > maxSharedFileBytes {
		return nil, fileError("file_too_large")
	}
	if !read {
		return nil, nil
	}
	data := make([]byte, int(info.Size()))
	if _, err := io.ReadFull(&contextFileReader{ctx: ctx, reader: file}, data); err != nil {
		return nil, err
	}
	if err = f.checkContent(ctx, data); err != nil {
		return nil, err
	}
	err = admitWorkspaceFile(func() (workspaceFileSnapshot, error) {
		current, err := m.workspaceFilesForRoom(snapshot.id)
		if err != nil {
			return current, err
		}
		room, err := readPublishedRoom(current.roomDir, current.id)
		if err != nil {
			return current, err
		}
		current, err = current.withReference(room, seq)
		if err != nil || shareFileSourceID(current.id, *current.reference, f.Path) != f.Source || current.reference.Text != msg.Text {
			return current, errShareFilesChanged
		}
		return current, nil
	}, source, root, f.Path, info)
	return data, err
}

type checkedShareFiles struct {
	candidates []shareFileCandidate
	files      []sharedFile
	data       [][]byte
	digest     string
}

// Unselected items need only metadata. Recheck every selected byte on apply,
// and use these same buffers for publication. A failed item never downgrades
// a request to a smaller grant.
func (m *roomManager) checkShareFiles(ctx context.Context, h shareMessageHistory, p shareMessagePreview, b shareBoundary, selection shareFileSelection, list bool) (checkedShareFiles, error) {
	var out checkedShareFiles
	if err := selection.validate(); err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	candidates, err := h.fileCandidates(ctx, p, b.Digest)
	if err != nil {
		return out, err
	}
	config, configErr := m.workspaceFilesForRoom(p.room)
	var total int64
	for i := range candidates {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		f := &candidates[i]
		selected := slices.Contains(selection.FileIDs, f.Candidate)
		if !list && !selected {
			continue
		}
		var data []byte
		err = configErr
		if err == nil {
			data, err = m.inspectShareFile(ctx, h, config, f, selected)
		}
		if err != nil {
			f.Reason = "workspace_source_unavailable"
			var reason workspaceFileError
			if errors.As(err, &reason) {
				f.Reason = string(reason)
			}
			if selected && selection.FilesDigest != "" {
				return out, errShareFilesChanged
			}
		} else if selected {
			total += f.Size
			if total > maxSharedTotalBytes {
				return out, errShareFilesLimit
			}
			digest := sharedFileDigest(data)
			f.Version, _ = shareDigest([]string{digest, f.Mtime.Format(time.RFC3339Nano)})
			out.files = append(out.files, sharedFile{f.shareFileInfo, f.Refs, digest})
			out.data = append(out.data, data)
		}
		out.candidates = append(out.candidates, *f)
	}
	if len(out.files) != len(selection.FileIDs) {
		if selection.FilesDigest != "" || len(out.candidates) < len(selection.FileIDs) {
			return out, errShareFilesChanged
		}
		return out, nil
	}
	if len(out.files) > 0 {
		out.digest, err = shareDigest(struct {
			Audience, Boundary string
			Files              []sharedFile
		}{"authenticated_link", b.Digest, out.files})
		if err != nil {
			return out, err
		}
		if selection.FilesDigest != "" && selection.FilesDigest != out.digest {
			return out, errShareFilesChanged
		}
	}
	return out, ctx.Err()
}

func serveShareFile(w http.ResponseWriter, f shareFileView, data []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
