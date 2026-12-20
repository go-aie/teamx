//go:build integration || e2e

package collaboration

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Terminate the writer after the bare remote has accepted the exact head but
// before the caller persists the receipt. No defer or Runner cleanup may run.
func TestPublicationProcessExitBeforeReceipt(t *testing.T) {
	const exitAfterPush = 73
	if os.Getenv("TEAMX_TEST_EXIT_AFTER_PUSH") == "1" {
		h, g, in := publicationFixture(t)
		h.r.mu.Lock()
		h.journal = filepath.Join(os.TempDir(), "pending-publication.json")
		h.fail = func(e Execution) bool {
			if len(e.CodePublications) == 1 && e.CodePublications[0].Receipt != nil && g.publications.Load() == 1 {
				os.Exit(exitAfterPush)
			}
			return false
		}
		h.r.mu.Unlock()
		_, err := publishFixture(t, h, "original", in)
		t.Fatal("did not reach receipt save", err)
	}
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPublicationProcessExitBeforeReceipt$")
	cmd.Env = append(os.Environ(), "TEAMX_TEST_EXIT_AFTER_PUSH=1", "TMPDIR="+dir, "TMP="+dir, "TEMP="+dir)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != exitAfterPush {
		t.Fatalf("writer: %v %s", err, out)
	}
	journal := filepath.Join(dir, "pending-publication.json")
	data, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	var e Execution
	if err = json.Unmarshal(data, &e); err != nil || len(e.CodePublications) != 1 || e.CodePreparation == nil {
		t.Fatal("missing durable intent", err)
	}
	pending := e.CodePublications[0]
	if pending.State != "pending" || pending.Receipt != nil || pending.Request.RequestID != "original" {
		t.Fatal("unexpected crash boundary")
	}
	d, _ := codePolicyFixture()
	prep := &preparationGit{t: t, dir: pending.Request.Directory, ref: pending.Request.ExpectedHead.Repository, base: e.Baseline, request: &e.CodePreparation.Request}
	h := preparationRunner(t, d, prep, journal, e)
	g := &publicationGit{preparationGit: prep}
	h.r.host.Code.Repository = g
	start := time.Now()
	if err = h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := h.r.Snapshot()
	p := after.CodePublications[0]
	if p.Request != pending.Request || p.Revision != pending.Revision || p.State != "published" || p.Receipt == nil || p.Receipt.RequestID != pending.Request.RequestID || p.Receipt.Head.Version != pending.Request.ExpectedHead {
		t.Fatal("recovery lost the exact publication intent or receipt")
	}
	if !after.Paused || after.Phase != "paused" || after.Claim != e.Claim || g.reads.Load() != 1 || g.publications.Load() != 0 || h.a.acquired.Load() != 0 || h.started.Load() != 0 || h.r.Admitted() {
		t.Fatal("recovery replayed a write or resumed work", after.Phase, g.reads.Load(), g.publications.Load())
	}
	t.Logf("recovery=%s inspections=%d publication_replays=%d", time.Since(start), g.reads.Load(), g.publications.Load())
}
