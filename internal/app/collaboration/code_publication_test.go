package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// Real Git publication to a bare remote; task/authority/review identities stay
// independent. The private request file survives replacement of the Runner.
type publicationGit struct {
	*preparationGit
	publications, reads     atomic.Int32
	lost, unavailable       atomic.Bool
	entered, inspectEntered chan struct{}
	late                    bool
	wrongReceipt            bool
}

func (g *publicationGit) InspectWorkspace(_ context.Context, q codeapi.PrepareRequest) (codeapi.VersionObservation, error) {
	g.requestMu.Lock()
	original := g.request
	g.requestMu.Unlock()
	if original == nil || !reflect.DeepEqual(*original, q) || g.git("status", "--porcelain") != "" || g.git("branch", "--show-current") != q.Branch.Name || g.git("merge-base", q.Base.ID, "HEAD") != q.Base.ID {
		return codeapi.VersionObservation{}, codeapi.ErrConflict
	}
	return codeapi.VersionObservation{Version: codeapi.VersionRef{Repository: g.ref, ID: g.git("rev-parse", "HEAD")}, ObservedAt: time.Now().UTC()}, nil
}
func (g *publicationGit) Publish(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	g.publications.Add(1)
	if g.git("rev-parse", "HEAD") != q.ExpectedHead.ID {
		return codeapi.Publication{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
	}
	b, _ := json.Marshal(q)
	if err := os.WriteFile(filepath.Join(g.dir, ".git", q.RequestID+".json"), b, 0600); err != nil {
		return codeapi.Publication{}, err
	}
	g.git("push", "origin", "HEAD:refs/heads/"+q.Branch.Name)
	if g.entered != nil {
		close(g.entered)
		<-ctx.Done()
		if !g.late {
			return codeapi.Publication{}, codeapi.ErrOutcomeUnknown
		}
	}
	if g.lost.Load() {
		return codeapi.Publication{}, codeapi.ErrOutcomeUnknown
	}
	return g.InspectPublication(ctx, q)
}
func (g *publicationGit) InspectPublication(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	g.reads.Add(1)
	if g.inspectEntered != nil {
		close(g.inspectEntered)
		<-ctx.Done()
		return codeapi.Publication{}, ctx.Err()
	}
	if g.unavailable.Load() {
		return codeapi.Publication{}, codeapi.ErrOutcomeUnknown
	}
	b, err := os.ReadFile(filepath.Join(g.dir, ".git", q.RequestID+".json"))
	var saved codeapi.PublishRequest
	if err != nil || json.Unmarshal(b, &saved) != nil || saved != q {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	remote := g.git("ls-remote", "origin", "refs/heads/"+q.Branch.Name)
	if remote != q.ExpectedHead.ID+"\trefs/heads/"+q.Branch.Name {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	head := q.ExpectedHead
	if g.wrongReceipt {
		head.Repository.RepositoryID = "unselected-repository"
	}
	return codeapi.Publication{RequestID: q.RequestID, Head: codeapi.BranchHead{Branch: q.Branch, Version: head}, ObservedAt: time.Now().UTC()}, nil
}
func publicationFixture(t *testing.T) (*preparationHarness, *publicationGit, PublishInput) {
	t.Helper()
	h := preparationFixture(t)
	g := &publicationGit{preparationGit: h.g}
	h.r.host.Code.Repository = g
	if err := h.r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g.dir, "work.txt"), []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	g.git("add", "work.txt")
	g.git("commit", "-m", "author change")
	return h, g, PublishInput{ExpectedHead: codeapi.VersionRef{Repository: g.ref, ID: g.git("rev-parse", "HEAD")}}
}
func publishFixture(t *testing.T, h *preparationHarness, id string, input PublishInput) (uint64, error) {
	t.Helper()
	e := h.r.Snapshot()
	return e.Revision, h.r.Publish(t.Context(), id, e.Assignment.Worker, e.Revision, input)
}
func TestCodePublicationRealGitReplayHistoryAndRecovery(t *testing.T) {
	h, g, input := publicationFixture(t)
	revision, err := publishFixture(t, h, "publish-one", input)
	if err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if len(e.CodePublications) != 1 || e.CodePublications[0].Receipt.Head.Version != input.ExpectedHead || e.Baseline != g.base || !h.r.Admitted() || e.BusinessCompleted() {
		t.Fatal(e.View())
	}
	if err := h.r.Publish(t.Context(), "publish-one", e.Assignment.Worker, revision, input); err != nil || g.publications.Load() != 1 {
		t.Fatal("replay wrote", err)
	}
	if err := os.WriteFile(filepath.Join(g.dir, "work.txt"), []byte("second\n"), 0600); err != nil {
		t.Fatal(err)
	}
	g.git("add", "work.txt")
	g.git("commit", "-m", "next author change")
	next := PublishInput{ExpectedHead: codeapi.VersionRef{Repository: g.ref, ID: g.git("rev-parse", "HEAD")}}
	if _, err = publishFixture(t, h, "publish-two", next); err != nil {
		t.Fatal(err)
	}
	if err = h.r.Publish(t.Context(), "publish-one", e.Assignment.Worker, revision, input); err != nil || g.publications.Load() != 2 {
		t.Fatal(err)
	}
	if err = h.r.PublishCommit(t.Context(), "publish-one", e.Assignment.Worker, revision, input.ExpectedHead.ID); err != nil || g.publications.Load() != 2 {
		t.Fatal("compact retry selected the newer publication", err)
	}
	if err = h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err = h.r.Recover(t.Context()); err != nil {
		t.Fatal("committed workspace recovery", err)
	}
	if h.r.Admitted() || h.started.Load() != 1 || h.r.Snapshot().Baseline != g.base || g.publications.Load() != 2 {
		t.Fatal("recovery resumed or republished")
	}
	if err = h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	e = h.r.Snapshot()
	if !h.r.Admitted() || len(e.CodePublications) != 2 || e.CodePublications[0].Receipt.Head.Version != input.ExpectedHead {
		t.Fatal("history or admission lost")
	}
	b, _ := json.Marshal(e.View())
	for _, private := range []string{g.dir, h.r.host.Code.BindingID, "private-original-owner"} {
		if strings.Contains(string(b), private) {
			t.Fatal("private publication evidence leaked")
		}
	}
}
func TestCodePublicationLostResponseAndFailedReceiptSave(t *testing.T) {
	for _, mode := range []string{"lost", "save", "bad-receipt"} {
		t.Run(mode, func(t *testing.T) {
			h, g, input := publicationFixture(t)
			var failed atomic.Bool
			if mode == "save" {
				h.r.mu.Lock()
				h.r.host.Save = func(e Execution) error {
					if len(e.CodePublications) > 0 && e.CodePublications[0].Receipt != nil && !failed.Swap(true) {
						return errors.New("injected receipt persistence failure")
					}
					b, _ := json.Marshal(e)
					return os.WriteFile(h.journal, b, 0600)
				}
				h.r.mu.Unlock()
			}
			g.lost.Store(mode == "lost")
			g.wrongReceipt = mode == "bad-receipt"
			revision, err := publishFixture(t, h, "original-publication", input)
			if err == nil {
				t.Fatal("expected retained failure")
			}
			if h.r.Admitted() || g.publications.Load() != 1 {
				t.Fatal("unknown write admitted coding")
			}
			if err = h.r.Publish(t.Context(), "original-publication", h.r.Worker(), revision, input); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
				t.Fatal("unknown replay", err)
			}
			if _, err = publishFixture(t, h, "replacement", input); err == nil {
				t.Fatal("replacement publication bypassed unknown")
			}
			if mode == "bad-receipt" {
				g.wrongReceipt = false
			}
			// Replacement Runner reads the saved intent under the same host/owner.
			old := h.r
			var saved Execution
			b, _ := os.ReadFile(h.journal)
			if json.Unmarshal(b, &saved) != nil {
				t.Fatal("missing durable intent")
			}
			if err = old.Control(t.Context(), "retain", "pause", 0); err != nil {
				t.Fatal(err)
			}
			if err = old.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			h.r, err = newRunner(old.definition, saved, h.f, nil, nil, old.host)
			if err != nil {
				t.Fatal(err)
			}
			if err = h.r.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			if h.r.Admitted() || g.publications.Load() != 1 || h.a.acquired.Load() != 1 || h.r.Snapshot().CodePublications[0].State != "published" {
				t.Fatal("recovery wrote or changed owner")
			}
		})
	}
}
func TestCodePublicationKnownRejectionCanBeCorrected(t *testing.T) {
	h, g, input := publicationFixture(t)
	wrong := input
	wrong.ExpectedHead.ID = g.base
	if _, err := publishFixture(t, h, "wrong-local-head", wrong); err == nil {
		t.Fatal("wrong head published")
	} else {
		var d *Diagnostic
		if !errors.As(err, &d) || d.Outcome != "not_applied" {
			t.Fatal(err)
		}
	}
	if !h.r.Admitted() || h.r.Snapshot().publicationPending() {
		t.Fatal("known rejection required reconcile")
	}
	if _, err := publishFixture(t, h, "corrected", input); err != nil {
		t.Fatal(err)
	}
	if g.publications.Load() != 2 || h.r.Snapshot().CodePublications[0].State != "not_applied" {
		t.Fatal("rejected receipt lost")
	}
}
func TestCodePublicationCancellationMaintenanceAndUnknownSettlement(t *testing.T) {
	for _, action := range []string{"pause", "stop"} {
		t.Run(action, func(t *testing.T) {
			h, g, input := publicationFixture(t)
			g.entered = make(chan struct{})
			g.late = true
			g.unavailable.Store(action == "stop")
			t.Cleanup(func() { g.unavailable.Store(false) })
			h.r.mu.Lock()
			h.r.record.Authority.Maintenance.DueAt = time.Now()
			h.r.mu.Unlock()
			done := make(chan error, 1)
			go func() { _, err := publishFixture(t, h, "slow-publication", input); done <- err }()
			awaitPreparation(t, g.entered)
			h.r.maintainCode(t.Context())
			if h.a.maintained.Load() == 0 {
				t.Fatal("publication blocked maintenance")
			}
			if action == "pause" {
				if err := h.r.Control(t.Context(), "pause-during-publish", "pause", 0); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := h.r.Stop(t.Context(), "stop-during-publish"); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal("stop must retain uncertain publication", err)
				}
			}
			if err := <-done; err == nil {
				t.Fatal("late success was admitted")
			}
			e := h.r.Snapshot()
			if h.r.Admitted() || !e.LocalSettled || action == "pause" && e.CodePublications[0].State != "published" || action == "stop" && e.CodePublications[0].State == "published" || e.PendingID != "" || h.a.ended.Load() {
				t.Fatal("cancelled publication released or resumed", e.View())
			}
			if action == "pause" {
				if err := h.r.Control(t.Context(), "reconcile", "reconcile", 0); err != nil {
					t.Fatal(err)
				}
				if h.r.Admitted() || g.publications.Load() != 1 {
					t.Fatal("reconcile resumed or repeated")
				}
			}
		})
	}
}
func TestCodePublicationIdentityAndVersionGates(t *testing.T) {
	for _, mode := range []string{"worker", "revision", "repository", "binding", "lost-authority", "task-unknown", "paused"} {
		t.Run(mode, func(t *testing.T) {
			h, g, input := publicationFixture(t)
			e := h.r.Snapshot()
			worker, revision := e.Assignment.Worker, e.Revision
			switch mode {
			case "worker":
				worker.MembershipID = "replacement"
			case "revision":
				revision++
			case "repository":
				input.ExpectedHead.Repository.RepositoryID = "other"
			case "binding":
				h.r.host.Code.BindingID = "changed-program"
			case "lost-authority":
				h.a.lost.Store(true)
			case "task-unknown":
				h.r.mu.Lock()
				h.r.record.PendingID = "unknown-task-write"
				h.r.mu.Unlock()
			case "paused":
				if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.r.Publish(t.Context(), "refused", worker, revision, input); err == nil || g.publications.Load() != 0 {
				t.Fatal("inadmissible publication", err)
			}
		})
	}
}

func TestCodeUnknownPublicationSurvivesHostClose(t *testing.T) {
	h, g, input := publicationFixture(t)
	g.lost.Store(true)
	g.unavailable.Store(true)
	t.Cleanup(func() { g.unavailable.Store(false) })
	if _, err := publishFixture(t, h, "saved-publish", input); err == nil {
		t.Fatal("expected lost response")
	}
	if err := h.r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	var saved Execution
	data, err := os.ReadFile(h.journal)
	if err != nil || json.Unmarshal(data, &saved) != nil || !saved.StopRequested || !saved.LocalSettled || saved.CanArchive() || !saved.publicationPending() || saved.CodePublications[0].Request.RequestID != "saved-publish" || g.publications.Load() != 1 || h.a.ended.Load() {
		t.Fatal("lost or replayed pending operation", err)
	}

	old := h.r
	h.r, err = newRunner(old.definition, saved, h.f, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.r.Recover(t.Context()); err == nil || h.r.Admitted() || g.publications.Load() != 1 || h.a.ended.Load() || h.r.Snapshot().CanArchive() {
		t.Fatal("recovery lost pending operation or resumed work", err)
	}
	g.unavailable.Store(false)
	_ = h.r.Recover(t.Context())
	if h.r.Snapshot().publicationPending() || h.r.Admitted() || g.publications.Load() != 1 || h.a.acquired.Load() != 1 {
		t.Fatal("failed to inspect original publication")
	}
}
