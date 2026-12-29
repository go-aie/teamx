package codex

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
)

func SupportsPageRecovery(version string) bool { return supportsMemberText(version) }

// PageRecovery describes the original generation, even when the next
// execution will receive a different projection on a fresh thread.
type PageRecovery struct {
	Released, Supplemental       bool
	Binding                      agent.ExecutionBinding
	StateDir, Workspace          string
	Call, BodyDigest, RoleDigest string
}

// RecoverPage checks the settled generation before the device replaces
// its exit receipt. No app-server is started during this check.
func (f factory) RecoverPage(p PageRecovery, authorize func(context.Context) error) (agent.Factory, bool, error) {
	supported := SupportsPageRecovery(f.expected.Version)
	if slices.Equal(f.tools, membertools.RoomMaterialsV1()) {
		supported = SupportsRoomMaterials(f.expected.Version)
	}
	if authorize == nil || !f.inject || !f.reuse || f.tool == nil || f.checkedAccount == "" || !supported {
		return nil, false, errProof
	}
	owner, err := lock(p.StateDir)
	if err != nil {
		return nil, false, err
	}
	defer owner.Close()
	v, err := read(p.StateDir)
	if err != nil {
		return nil, false, err
	}
	if v.Binding != p.Binding || v.Workspace != p.Workspace || hashText(v.Instructions) != p.RoleDigest ||
		v.runtimeID() != f.expected || v.Account != f.checkedAccount || v.selection() != f.choice ||
		v.ConfigDigest != hashText(f.choice.config(newSessionConfig())) || f.checkDelivery(v) != nil {
		return nil, false, errProof
	}
	if !v.hasMemberPage() || !v.matchesRelease(p.Released, p.Supplemental) || v.More || v.ExitedRequest != "" ||
		v.Call != p.Call || v.BodySHA256 != p.BodyDigest || !sha256Digest.MatchString(v.HistorySHA256) {
		return nil, false, errProof
	}
	if err := f.expected.check(f.binary); err != nil {
		return nil, false, err
	}
	if _, account, err := f.login(); err != nil || account != v.Account {
		return nil, false, ErrLogin
	}
	w := worker{dir: p.StateDir, v: v}
	missing, err := w.checkPageHistory()
	if err != nil {
		return nil, false, err
	}
	f.authorize = authorize
	return f, missing, nil
}

// A failed scan is not proof of absence. Require the exact recorded parent,
// a readable tree without aliases and no replacement history anywhere in it.
func (w *worker) checkPageHistory() (bool, error) {
	path := w.v.Rollout
	if ok, _ := filepath.Match("*/*/*/rollout-*.jsonl", path); !ok || !fs.ValidPath(path) || !strings.HasSuffix(path, "-"+w.v.Thread+".jsonl") {
		return false, errProof
	}
	native := filepath.Join(w.dir, "native")
	sessions := filepath.Join(native, "sessions")
	for _, dir := range []string{w.dir, native, sessions} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return false, errProof
		}
	}
	root, err := os.OpenRoot(sessions)
	if err != nil {
		return false, err
	}
	defer root.Close()
	if info, err := root.Lstat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return false, errProof
	}
	_, err = root.Lstat(path)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return false, err
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type()&fs.ModeSymlink != 0 || strings.HasSuffix(name, ".jsonl") && (missing || name != path) {
			return errProof
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	if missing {
		return true, nil
	}
	return false, w.checkHistory()
}

// The supplemental receive replaces the last page, but never undoes the
// preceding grant. Do not treat a second release as a pre-work interruption.
func (v state) matchesRelease(released, supplemental bool) bool {
	if supplemental {
		return released && v.afterWork() && !v.Ready
	}
	return !v.afterWork() && v.Ready == released
}

// InterruptedPage runs after RunPage joined the native process, while this
// component still owns the generation lock. Check the persisted snapshot.
func (w *worker) InterruptedPage() (agent.ClosedPage, bool) {
	v, err := read(w.dir)
	if err != nil || w.owner == nil || w.pending != 0 || v.Binding != w.v.Binding || v.Call != w.v.Call ||
		!v.hasMemberPage() || v.More || v.ExitedRequest != "" || !v.matchesRelease(true, v.afterWork()) || v.HistorySHA256 == "" || v.Rollout == "" {
		return agent.ClosedPage{}, false
	}
	reader := worker{dir: w.dir, v: v}
	if reader.checkHistory() != nil {
		return agent.ClosedPage{}, false
	}
	return agent.ClosedPage{Call: v.Call, BodySHA256: v.BodySHA256}, v.afterWork()
}
