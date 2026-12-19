package scion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type scionDelta struct {
	Schema, From, To string
	Files            []scionDeltaFile
}
type scionDeltaFile struct {
	Path, Status string
	OldID        string `json:"old_id"`
	NewID        string `json:"new_id"`
	OldMode      string `json:"old_mode"`
	NewMode      string `json:"new_mode"`
}

// Compare immutable blob IDs and modes from diff and show. A clean directory
// alone cannot prove what the interrupted commit actually included.
func (d scionDelta) changes(q codeapi.PrepareRequest, parent string) (codeapi.Changes, error) {
	var out codeapi.Changes
	if d.Schema != "scion.cli.diff/v1" || d.Files == nil || len(d.Files) > 256 {
		return out, codeapi.ErrConflict
	}
	slices.SortFunc(d.Files, func(a, b scionDeltaFile) int { return strings.Compare(a.Path, b.Path) })
	valid := func(id, mode string, missing bool) bool {
		if missing {
			return id == "" && mode == ""
		}
		if len(id) != 66 || !strings.HasPrefix(id, "b1") || mode != "file" && mode != "executable" {
			return false
		}
		_, err := hex.DecodeString(id[2:])
		return err == nil
	}
	for i, f := range d.Files {
		if !fs.ValidPath(f.Path) || f.Path == "." || strings.ContainsAny(f.Path, "\\\x00\n\r") || strings.EqualFold(strings.Split(f.Path, "/")[0], ".scion") || i > 0 && f.Path == d.Files[i-1].Path || !slices.Contains([]string{"A", "M", "D"}, f.Status) || !valid(f.OldID, f.OldMode, f.Status == "A") || !valid(f.NewID, f.NewMode, f.Status == "D") {
			return out, codeapi.ErrConflict
		}
		out.Files = append(out.Files, codeapi.FileChange{Path: f.Path, Kind: f.Status})
	}
	raw, _ := json.Marshal([]any{q.RequestID, q.Branch, q.Base, q.Required, parent, d.Files})
	out.Parent = parent
	out.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	return out, nil
}

func (a *scionPreparation) Changes(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Changes, error) {
	var dirty map[string]string
	head, err := a.inspectWorkspace(ctx, q, &dirty)
	if err != nil {
		return codeapi.Changes{}, err
	}
	var d scionDelta
	if err = a.read(ctx, q.Directory, &d, "diff", "--name-status"); err != nil {
		return codeapi.Changes{}, err
	}
	if d.Schema != "scion.cli.diff/v1" || d.Files == nil {
		return codeapi.Changes{}, codeExecutionFailure("scion_diff", taskapi.ErrInvalidResponse)
	}
	if d.To != "working copy" || len(d.From) < 12 || !strings.HasPrefix(head.Version.ID, d.From) || len(d.Files) != len(dirty) {
		return codeapi.Changes{}, codeapi.ErrConflict
	}
	for _, f := range d.Files {
		if dirty[f.Path] != f.Status {
			return codeapi.Changes{}, codeapi.ErrConflict
		}
	}
	changes, err := d.changes(q, head.Version.ID)
	if err != nil {
		return codeapi.Changes{}, err
	}
	// Status omits ignored files. The native dry run also sees ignored
	// test inputs. Never remove files or guess which of them affected a test.
	var extra struct {
		Schema  string
		DryRun  bool `json:"dry_run"`
		Removed []string
	}
	if err = a.read(ctx, q.Directory, &extra, "clean", "--dry-run", "-x"); err != nil {
		return codeapi.Changes{}, err
	}
	if extra.Schema != "scion.cli.clean/v1" || !extra.DryRun || extra.Removed == nil {
		return codeapi.Changes{}, codeExecutionFailure("scion_clean", taskapi.ErrInvalidResponse)
	}
	for _, name := range extra.Removed {
		if !onlyAdded(q.Directory, name, dirty) {
			changes.Excluded++
		}
	}
	return changes, nil
}

// scn clean -nx collapses a new directory into one entry, including any
// ignored children. Accept it only if the entire subtree is in the diff.
func onlyAdded(dir, name string, dirty map[string]string) bool {
	if !strings.HasSuffix(name, "/") {
		return dirty[name] == "A"
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	expected := make(map[string]bool)
	for file, kind := range dirty {
		if kind != "A" || !strings.HasPrefix(file, name) {
			continue
		}
		expected[file] = false
		for parent := path.Dir(file); strings.HasPrefix(parent+"/", name) && parent != "."; parent = path.Dir(parent) {
			expected[parent] = true
		}
	}
	err = fs.WalkDir(root.FS(), strings.TrimSuffix(name, "/"), func(file string, entry fs.DirEntry, err error) error {
		isDir, ok := expected[file]
		if err != nil || !ok || entry.IsDir() != isDir || !isDir && !entry.Type().IsRegular() {
			return codeapi.ErrConflict
		}
		delete(expected, file)
		return nil
	})
	return err == nil && len(expected) == 0
}

// Explicit provenance prevents scn from inferring an unrelated active claim
// and appending variable trailers. Recovery compares the complete message.
func commitMessage(q codeapi.CommitRequest) string {
	return q.Message + "\n\nAgent: " + q.AgentID + "\nTeamX-Operation: " + q.ID
}
func (a *scionPreparation) Commit(ctx context.Context, q codeapi.CommitRequest) (string, error) {
	got, err := readBeforeWrite(ctx, func() (codeapi.Changes, error) {
		return a.Changes(ctx, q.Preparation)
	})
	if err != nil {
		return "", errors.Join(codeapi.ErrNotApplied, err)
	}
	if !reflect.DeepEqual(got, q.Changes) || len(got.Files) == 0 {
		return "", errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
	}
	args := []string{"--json", "--repo", a.binding.Repository.RepositoryID, "commit", "-m", commitMessage(q), "--author", q.AgentID + " <" + q.MembershipID + "@teamx.invalid>", "--"}
	for _, f := range got.Files {
		args = append(args, f.Path)
	}
	// The original pending intent is durable. Even a lost CLI response can
	// only be resolved by inspecting the bound copy.
	_, _ = a.run(ctx, q.Preparation.Directory, args...)
	return a.InspectCommit(ctx, q)
}

func (a *scionPreparation) InspectCommit(ctx context.Context, q codeapi.CommitRequest) (string, error) {
	head, err := a.InspectWorkspace(ctx, q.Preparation)
	if err != nil {
		return "", errors.Join(codeapi.ErrOutcomeUnknown, err)
	}
	if head.Version.ID == q.Changes.Parent {
		return "", codeapi.ErrOutcomeUnknown
	}
	var show struct {
		Schema string
		Commit struct {
			ID, Author, Email, Message string
			Parents                    []string
		}
		Diff scionDelta
	}
	if err = a.read(ctx, q.Preparation.Directory, &show, "show", "--name-status", head.Version.ID); err != nil {
		return "", errors.Join(codeapi.ErrOutcomeUnknown, err)
	}
	c := show.Commit
	changes, err := show.Diff.changes(q.Preparation, q.Changes.Parent)
	// Excluded inputs are not part of the native commit.
	changes.Excluded = q.Changes.Excluded
	if err != nil || show.Schema != "scion.cli.show/v1" || c.ID != head.Version.ID || !slices.Equal(c.Parents, []string{q.Changes.Parent}) || c.Author != q.AgentID || c.Email != q.MembershipID+"@teamx.invalid" || c.Message != commitMessage(q) || show.Diff.From != q.Changes.Parent || show.Diff.To != c.ID || !reflect.DeepEqual(changes, q.Changes) {
		return "", codeapi.ErrOutcomeUnknown
	}
	return c.ID, nil
}
