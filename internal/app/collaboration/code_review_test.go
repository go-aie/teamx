package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type reviewGit struct {
	*preparationGit
	published atomic.Int32
}

func (g *reviewGit) Publish(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	if g.git("rev-parse", "HEAD") != q.ExpectedHead.ID {
		return codeapi.Publication{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
	}
	g.git("push", "origin", "HEAD:refs/heads/"+q.Branch.Name)
	g.published.Add(1)
	return g.InspectPublication(ctx, q)
}
func (g *reviewGit) InspectPublication(_ context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	out := strings.Fields(g.git("ls-remote", "origin", "refs/heads/"+q.Branch.Name))
	if len(out) != 2 || out[0] != q.ExpectedHead.ID {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	return codeapi.Publication{RequestID: q.RequestID, Head: codeapi.BranchHead{Branch: q.Branch, Version: q.ExpectedHead}, ObservedAt: time.Now().UTC()}, nil
}

func (g *reviewGit) ReadBranch(_ context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	fields := strings.Fields(g.git("ls-remote", "origin", "refs/heads/"+q.Name))
	if len(fields) != 2 {
		return codeapi.BranchObservation{}, codeapi.ErrConflict
	}
	return codeapi.BranchObservation{Head: codeapi.BranchHead{Branch: q, Version: codeapi.VersionRef{Repository: q.Repository, ID: fields[0]}}, ObservedAt: time.Now().UTC()}, nil
}
func (g *reviewGit) InspectWorkspace(_ context.Context, q codeapi.PrepareRequest) (codeapi.VersionObservation, error) {
	g.requestMu.Lock()
	original := g.request
	g.requestMu.Unlock()
	if original == nil || !reflect.DeepEqual(*original, q) || g.git("status", "--porcelain") != "" || g.git("branch", "--show-current") != q.Branch.Name || g.git("merge-base", q.Base.ID, "HEAD") != q.Base.ID {
		return codeapi.VersionObservation{}, codeapi.ErrConflict
	}
	return codeapi.VersionObservation{Version: codeapi.VersionRef{Repository: g.ref, ID: g.git("rev-parse", "HEAD")}, ObservedAt: time.Now().UTC()}, nil
}

type reviewService struct {
	codeapi.Reviews
	mu                         sync.Mutex
	binding                    codeapi.ReviewBinding
	saved                      map[string]codeapi.ReviewSnapshot
	current                    codeapi.ReviewSnapshot
	creates, updates, inspects atomic.Int32
	lost                       bool
	entered                    chan struct{}
	release                    chan struct{}
	bad                        func(*codeapi.ReviewSnapshot)
}

func (v *reviewService) Create(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	v.creates.Add(1)
	return v.write(ctx, q)
}
func (v *reviewService) Update(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	v.updates.Add(1)
	return v.write(ctx, q)
}
func (v *reviewService) write(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	v.mu.Lock()
	if v.saved == nil {
		v.saved = map[string]codeapi.ReviewSnapshot{}
	}
	token := "candidate/token:a"
	if q.Existing != nil {
		token = "candidate/token:b"
	}
	s := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: v.binding.Provider, Instance: v.binding.Instance, Scope: v.binding.Scope, Repository: v.binding.Repository, NativeID: "original-review"}, Head: q.Publication.Head.Version, Target: codeapi.BranchHead{Branch: q.Target, Version: codeapi.VersionRef{Repository: q.Target.Repository, ID: "actual-target-input"}}, Token: token, State: codeapi.ReviewOpen, ObservedAt: time.Now().UTC()}
	if v.bad != nil {
		v.bad(&s)
	}
	v.current = s
	v.saved[q.RequestID] = s
	v.mu.Unlock()
	if v.entered != nil {
		close(v.entered)
		select {
		case <-ctx.Done():
		case <-v.release:
		}
	}
	if v.lost {
		return codeapi.ReviewSnapshot{}, codeapi.ErrOutcomeUnknown
	}
	return s, nil
}
func (v *reviewService) InspectWrite(_ context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	v.inspects.Add(1)
	v.mu.Lock()
	defer v.mu.Unlock()
	s, ok := v.saved[q.RequestID]
	if !ok {
		return s, codeapi.ErrOutcomeUnknown
	}
	s.ObservedAt = time.Now().UTC()
	return s, nil
}
func (v *reviewService) Read(_ context.Context, _ codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s := v.current
	s.ObservedAt = time.Now().UTC()
	return codeapi.ReviewObservation{Snapshot: s}, nil
}
func reviewFixture(t *testing.T) (*preparationHarness, *reviewService, *reviewGit) {
	t.Helper()
	return beginReviewFixture(t, preparationFixture(t))
}
func beginReviewFixture(t *testing.T, h *preparationHarness) (*preparationHarness, *reviewService, *reviewGit) {
	t.Helper()
	g := &reviewGit{preparationGit: h.g}
	v := &reviewService{binding: h.r.host.Code.Bindings.Review}
	h.r.host.Code.Repository = g
	h.r.host.Code.Reviews = v
	if err := h.r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	return h, v, g
}
func reviewPublish(t *testing.T, h *preparationHarness, name string) ReviewInput {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.g.dir, name+".txt"), []byte(name), 0600); err != nil {
		t.Fatal(err)
	}
	h.g.git("add", ".")
	h.g.git("commit", "-m", name)
	head := codeapi.VersionRef{Repository: h.g.ref, ID: h.g.git("rev-parse", "HEAD")}
	if err := h.r.Publish(t.Context(), "publish-"+name, h.r.Worker(), h.r.Snapshot().Revision, PublishInput{ExpectedHead: head}); err != nil {
		t.Fatal(err)
	}
	return ReviewInput{PublicationID: "publish-" + name, Title: "Review " + name, Body: "Actual code and verification"}
}
func reviewDelivery(h *preparationHarness) taskapi.Delivery {
	e := h.r.Snapshot()
	s := *e.currentCodeReview()
	return taskapi.Delivery{Base: e.Baseline, Branch: e.CodePreparation.Request.Branch.Name, Commit: s.Head.ID, Changes: []string{"one.txt"}, VerificationRefs: []string{"actual fixture check"}, ReviewID: s.Review.NativeID, PublicationID: e.CodeReviews[len(e.CodeReviews)-1].Input.PublicationID, ReviewSnapshot: &s}
}
func TestCodeReviewRealPublicationAndDeliveryBinding(t *testing.T) {
	h, v, g := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	revision := h.r.Snapshot().Revision
	if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), revision, in); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), revision, in); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	s := e.currentCodeReview()
	if g.published.Load() != 1 || v.creates.Load() != 1 || s == nil || s.Head.ID != h.g.git("rev-parse", "HEAD") || s.Target.Branch != h.r.definition.CodePolicy.Target || s.Token != "candidate/token:a" {
		t.Fatal(e.View())
	}
	d := reviewDelivery(h)
	for name, change := range map[string]func(*taskapi.Delivery){"missing-publication": func(d *taskapi.Delivery) { d.PublicationID = "" }, "missing-snapshot": func(d *taskapi.Delivery) { d.ReviewSnapshot = nil }, "token": func(d *taskapi.Delivery) { d.ReviewSnapshot.Token = "old" }, "target": func(d *taskapi.Delivery) { d.ReviewSnapshot.Target.Branch.Name = "other" }, "commit": func(d *taskapi.Delivery) { d.Commit = h.g.base }, "review-id": func(d *taskapi.Delivery) { d.ReviewID = "unmanaged" }} {
		t.Run(name, func(t *testing.T) {
			var copy taskapi.Delivery
			b, _ := json.Marshal(d)
			_ = json.Unmarshal(b, &copy)
			change(&copy)
			if err := h.r.Deliver(t.Context(), "bad-"+name, copy); err == nil {
				t.Fatal("invalid delivery accepted")
			}
		})
	}
	if err := h.r.Deliver(t.Context(), "delivery", d); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Deliver(t.Context(), "delivery", d); err != nil {
		t.Fatal(err)
	}
	e = h.r.Snapshot()
	if e.Phase != "delivery_ready" || e.BusinessCompleted() || e.CanArchive() || e.View().DeliveryDigest == "" {
		t.Fatal(e.View())
	}
	b, _ := json.Marshal(e.View())
	for _, secret := range []string{h.g.dir, "private-original-owner", "account-generation-and-program-fingerprint"} {
		if strings.Contains(string(b), secret) {
			t.Fatal("private evidence leaked")
		}
	}
}

type pairedReviews struct {
	codeapi.Reviews
	source codeapi.BranchHead
	reads  int
}

func (v *pairedReviews) ReadCandidate(ctx context.Context, ref codeapi.ReviewRef, branch codeapi.BranchRef) (codeapi.ReviewCandidate, error) {
	v.reads++
	review, err := v.Read(ctx, ref)
	return codeapi.ReviewCandidate{Source: codeapi.BranchObservation{Head: v.source, ObservedAt: time.Now()}, Review: review}, err
}

func TestCodeReviewUpdatesOriginalAndRejectsOldDelivery(t *testing.T) {
	h, v, _ := reviewFixture(t)
	one := reviewPublish(t, h, "one")
	if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), h.r.Snapshot().Revision, one); err != nil {
		t.Fatal(err)
	}
	old := reviewDelivery(h)
	baseline := h.r.Snapshot().Baseline
	two := reviewPublish(t, h, "two")
	paired := &pairedReviews{Reviews: v, source: h.r.Snapshot().currentCodePublication().Receipt.Head}
	h.r.host.Code.Reviews = paired
	if err := h.r.Review(t.Context(), "review-two", h.r.Worker(), h.r.Snapshot().Revision, two); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if v.creates.Load() != 1 || v.updates.Load() != 1 || e.Baseline != baseline || len(e.CodeReviews) != 2 || e.CodeReviews[1].Snapshot.Review != e.CodeReviews[0].Snapshot.Review || e.CodeReviews[1].Snapshot.Token == old.ReviewSnapshot.Token {
		t.Fatal(e.View())
	}
	if err := h.r.Deliver(t.Context(), "old-delivery", old); err == nil {
		t.Fatal("stale candidate accepted")
	}
	current := reviewDelivery(h)
	if DeliveryDigest(e.Assignment.Task, &old) == DeliveryDigest(e.Assignment.Task, &current) {
		t.Fatal("digest ignored snapshot")
	}
	paired.source.Version = old.ReviewSnapshot.Head
	if err := h.r.Deliver(t.Context(), "drifted", current); !errors.Is(err, codeapi.ErrConflict) {
		t.Fatal("stale source accepted", err)
	}
	paired.source.Version = current.ReviewSnapshot.Head
	if err := h.r.Deliver(t.Context(), "current-delivery", current); err != nil || paired.reads != 3 {
		t.Fatal(err, paired.reads)
	}
}
func TestCodeReviewLostResponseAndSaveFailureInspectOnly(t *testing.T) {
	for _, mode := range []string{"response", "save"} {
		t.Run(mode, func(t *testing.T) {
			h, v, _ := reviewFixture(t)
			in := reviewPublish(t, h, "one")
			revision := h.r.Snapshot().Revision
			if mode == "response" {
				v.lost = true
			} else {
				h.r.mu.Lock()
				h.fail = func(e Execution) bool { return len(e.CodeReviews) > 0 && e.CodeReviews[0].Snapshot != nil }
				h.r.mu.Unlock()
			}
			if err := h.r.Review(t.Context(), "original-review-request", h.r.Worker(), revision, in); err == nil {
				t.Fatal("injected failure absent")
			}
			h.r.mu.Lock()
			h.fail = nil
			h.r.mu.Unlock()
			if err := h.r.Review(t.Context(), "original-review-request", h.r.Worker(), revision, in); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
				t.Fatal(err)
			}
			if err := h.r.Review(t.Context(), "another-review-request", h.r.Worker(), h.r.Snapshot().Revision, in); err == nil {
				t.Fatal("unknown write allowed new request")
			}
			// Reload the durable journal; no replacement responsibility or remote write.
			raw, err := os.ReadFile(h.journal)
			if err != nil {
				t.Fatal(err)
			}
			var saved Execution
			if json.Unmarshal(raw, &saved) != nil {
				t.Fatal("journal")
			}
			old := h.r
			if err := old.Control(t.Context(), "retain", "pause", 0); err != nil {
				t.Fatal(err)
			}
			if err := old.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			h.r, err = newRunner(old.definition, saved, h.f, nil, nil, old.host)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.r.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			e := h.r.Snapshot()
			if e.currentCodeReview() == nil || !e.Paused || v.creates.Load() != 1 || v.inspects.Load() != 1 || h.a.acquired.Load() != 1 {
				t.Fatal(e.View())
			}
		})
	}
}
func TestCodeReviewLiveCreateProjection(t *testing.T) {
	h, v, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	r := h.r
	v.entered, v.release, v.lost = make(chan struct{}), make(chan struct{}), true
	result := make(chan error, 1)
	go func() { result <- r.Review(t.Context(), "review-one", r.Worker(), r.Snapshot().Revision, in) }()
	awaitPreparation(t, v.entered)
	e := r.Snapshot()
	check := func(snapshot Execution, owner, action string) {
		t.Helper()
		n := snapshot.CodeReviewNext(r.definition, time.Now())
		if n == nil || n.Owner != owner || n.Action != action || n.OperationID != "review-one" {
			t.Errorf("want %s/%s, got %+v", owner, action, n)
		}
	}
	live := r.ForDisplay(e)
	check(live, "service", "await_review_create")
	check(e, "operator", "reconcile")
	check(cloneExecution(live), "operator", "reconcile")
	for _, change := range []func(*Execution){
		func(s *Execution) { s.Revision++ },
		func(s *Execution) { s.Paused = true },
		func(s *Execution) { s.StopRequested = true },
		func(s *Execution) { s.CodeReviews[0].State = "unknown" },
	} {
		stale := cloneExecution(e)
		change(&stale)
		check(r.ForDisplay(stale), "operator", "reconcile")
	}
	close(v.release)
	if err := <-result; err == nil || v.creates.Load() != 1 {
		t.Fatal("expected one create with lost response", err)
	}
	check(r.ForDisplay(e), "operator", "reconcile")
	check(r.ForDisplay(r.Snapshot()), "operator", "reconcile")
}

func TestCodeReviewPauseAndMaintenanceDuringIO(t *testing.T) {
	h, v, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	v.entered = make(chan struct{})
	v.release = make(chan struct{})
	result := make(chan error, 1)
	go func() { result <- h.r.Review(t.Context(), "review-one", h.r.Worker(), h.r.Snapshot().Revision, in) }()
	awaitPreparation(t, v.entered)
	before := h.a.maintained.Load()
	h.r.mu.Lock()
	h.r.record.Authority.Maintenance.DueAt = time.Now()
	h.r.mu.Unlock()
	h.r.maintainCode(t.Context())
	if h.a.maintained.Load() <= before {
		t.Fatal("Review I/O blocked maintenance")
	}
	if err := h.r.Control(t.Context(), "pause-review", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil {
		t.Fatal("late success accepted after pause")
	}
	e := h.r.Snapshot()
	if !e.Paused || !e.LocalSettled || e.currentCodeReview() == nil || h.r.Admitted() || v.creates.Load() != 1 {
		t.Fatal(e.View())
	}
	if err := h.r.reconcileReviews(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.r.Admitted() || h.started.Load() != 1 || !h.r.Snapshot().Paused {
		t.Fatal("inspection resumed model")
	}
}

func TestCodeReviewConfirmedResultSurvivesLostAuthority(t *testing.T) {
	h, v, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	v.bad = func(*codeapi.ReviewSnapshot) { h.a.lost.Store(true) }
	err := h.r.Review(t.Context(), "original-review", h.r.Worker(), h.r.Snapshot().Revision, in)
	var diagnostic *Diagnostic
	if !errors.Is(err, taskapi.ErrOwnershipLost) || !errors.As(err, &diagnostic) || diagnostic.Outcome != "applied" {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if e.currentCodeReview() == nil || e.CodeReviews[0].Failure.Stage != "authority_observe" || e.CodeReviews[0].Failure.Reason != "ownership_lost" || h.r.Admitted() {
		t.Fatal(e.View())
	}
	if err := h.r.Recover(t.Context()); !errors.Is(err, taskapi.ErrOwnershipLost) {
		t.Fatal(err)
	}
	e = h.r.Snapshot()
	if e.currentCodeReview() == nil || e.CodePublications[0].State != "published" || e.RecoveryFailure == nil || e.RecoveryFailure.Reason != "ownership_lost" || !e.Paused || h.r.Admitted() || v.creates.Load() != 1 || h.a.acquired.Load() != 1 {
		t.Fatal(e.View())
	}
	h.a.lost.Store(false)
	if err := h.r.Control(t.Context(), "repair-original", "reconcile", 0); err != nil || h.r.Snapshot().RecoveryFailure != nil || h.r.Admitted() {
		t.Fatal("successful reconciliation retained an old failure or resumed execution", err)
	}
}

func TestCodeReviewRecoveryOfStoppedExpiredResponsibilityIsReadOnly(t *testing.T) {
	h, v, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	v.lost = true
	if err := h.r.Review(t.Context(), "original-review", h.r.Worker(), h.r.Snapshot().Revision, in); err == nil {
		t.Fatal("lost response absent")
	}
	if err := h.r.Control(t.Context(), "retained-pause", "pause", 0); err != nil {
		t.Fatal(err)
	}
	h.r.mu.Lock()
	h.r.record.Phase, h.r.record.StopRequested = "stopping", true
	h.r.record.PendingID, h.r.record.PendingAction = "original-maintain", "maintain"
	if err := h.r.save(); err != nil {
		t.Fatal(err)
	}
	h.r.mu.Unlock()
	h.a.ended.Store(true)
	// Rebuild from the original durable journal, including its pending maintain
	// and stop. Recovery must not require an editing grant or issue a release.
	raw, err := os.ReadFile(h.journal)
	if err != nil {
		t.Fatal(err)
	}
	var saved Execution
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	old := h.r
	crashMergeRunner(old)
	h.r, err = newRunner(old.definition, saved, h.f, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
	started, published := h.started.Load(), h.r.Snapshot().CodePublications[0].Receipt.Head
	if err := h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if !e.CanArchive() || !e.StopRequested || !e.Paused || e.currentCodeReview() == nil || e.CodePublications[0].Receipt.Head != published || h.r.Admitted() || h.started.Load() != started || v.creates.Load() != 1 || h.a.acquired.Load() != 1 {
		t.Fatal(e.View())
	}
}
func TestCodeReviewRejectsExternalChangesAndIdentity(t *testing.T) {
	for _, mode := range []string{"retarget", "external-head", "closed", "foreign-review", "stale-publication", "worker", "binding"} {
		t.Run(mode, func(t *testing.T) {
			h, v, _ := reviewFixture(t)
			in := reviewPublish(t, h, "one")
			worker := h.r.Worker()
			if mode == "worker" {
				worker.MembershipID = "other"
				if err := h.r.Review(t.Context(), "review", worker, h.r.Snapshot().Revision, in); !errors.Is(err, taskapi.ErrPermissionDenied) {
					t.Fatal(err)
				}
				return
			}
			if err := h.r.Review(t.Context(), "review", worker, h.r.Snapshot().Revision, in); err != nil {
				t.Fatal(err)
			}
			d := reviewDelivery(h)
			v.mu.Lock()
			switch mode {
			case "retarget":
				v.current.Target.Branch.Name = "other"
			case "external-head":
				v.current.Head.ID = "changed"
			case "closed":
				v.current.State = codeapi.ReviewClosed
			case "foreign-review":
				v.current.Review.Scope = "elsewhere"
			}
			v.mu.Unlock()
			if mode == "stale-publication" {
				h.g.git("push", "--force", "origin", h.g.base+":refs/heads/"+d.Branch)
			}
			if mode == "binding" {
				h.r.mu.Lock()
				h.r.record.CodeReviews[0].BindingID = "other"
				h.r.mu.Unlock()
			}
			if err := h.r.Deliver(t.Context(), "delivery", d); err == nil {
				t.Fatal("changed facts accepted")
			}
			if h.r.Snapshot().Delivery != nil {
				t.Fatal("rejected delivery persisted")
			}
		})
	}
}
func TestCodeReviewUnknownStatusDoesNotCreate(t *testing.T) {
	h, v, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	v.lost = true
	_ = h.r.Review(t.Context(), "original", h.r.Worker(), h.r.Snapshot().Revision, in)
	v.mu.Lock()
	v.saved = nil
	v.mu.Unlock()
	if err := h.r.reconcileReviews(t.Context()); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	if v.creates.Load() != 1 || !h.r.Snapshot().reviewPending() {
		t.Fatal("unknown intent replaced")
	}
}

func TestValidReviewSnapshot(t *testing.T) {
	d, c := codePolicyFixture()
	r := Runner{
		definition: d,
		assignment: Assignment{Task: d.Integration},
		host:       ExecutionHost{Code: &CodeServices{Bindings: c.Bindings}},
	}
	b := c.Bindings.Review
	head := codeapi.VersionRef{Repository: b.Repository, ID: "candidate"}
	valid := codeapi.ReviewSnapshot{
		Review: codeapi.ReviewRef{Provider: b.Provider, Instance: b.Instance, Scope: b.Scope, Repository: b.Repository, NativeID: "review"},
		Head:   head,
		Target: codeapi.BranchHead{Branch: d.CodePolicy.Target, Version: codeapi.VersionRef{Repository: b.Repository, ID: "base"}},
		Token:  "candidate/token:a", State: codeapi.ReviewOpen, ObservedAt: time.Now(),
	}
	if !r.validReview(valid, head) {
		t.Fatal("valid review snapshot rejected")
	}
	for _, tc := range []struct {
		name   string
		change func(*codeapi.ReviewSnapshot)
	}{
		{"target", func(s *codeapi.ReviewSnapshot) { s.Target.Branch.Name = "other" }},
		{"repository", func(s *codeapi.ReviewSnapshot) { s.Review.Repository.RepositoryID = "other" }},
		{"empty-token", func(s *codeapi.ReviewSnapshot) { s.Token = "" }},
		{"expired", func(s *codeapi.ReviewSnapshot) { s.ObservedAt = s.ObservedAt.Add(-time.Hour) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := valid
			tc.change(&s)
			if r.validReview(s, head) {
				t.Fatal("invalid review snapshot accepted")
			}
		})
	}
}

func TestCodeReviewWrongAdapterSnapshotBlocked(t *testing.T) {
	h, v, _ := reviewFixture(t)
	v.bad = func(s *codeapi.ReviewSnapshot) { s.Target.Branch.Name = "other" }
	in := reviewPublish(t, h, "one")
	err := h.r.Review(t.Context(), "review", h.r.Worker(), h.r.Snapshot().Revision, in)
	if v.creates.Load() != 1 || !errors.Is(err, codeapi.ErrConflict) || !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatalf("creates = %d, review error = %v", v.creates.Load(), err)
	}
	e := h.r.Snapshot()
	if len(e.CodeReviews) != 1 || e.CodeReviews[0].State != "blocked" || e.CodeReviews[0].Snapshot != nil {
		t.Fatalf("invalid review record: %+v", e.CodeReviews)
	}
	raw, err := os.ReadFile(h.journal)
	if err != nil {
		t.Fatal(err)
	}
	var saved Execution
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.CodeReviews) != 1 || saved.CodeReviews[0].State != "blocked" || saved.CodeReviews[0].Snapshot != nil {
		t.Fatalf("invalid persisted review: %+v", saved.CodeReviews)
	}
	if reviews := e.View().CodeReviews; len(reviews) != 1 || reviews[0].Snapshot != nil {
		t.Fatalf("invalid review view: %+v", reviews)
	}
}

func TestCodeReviewDeliveryRecoveryRemainsAwaitingVerification(t *testing.T) {
	h, v, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	if err := h.r.Review(t.Context(), "review", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
		t.Fatal(err)
	}
	d := reviewDelivery(h)
	if err := h.r.Deliver(t.Context(), "delivery", d); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if e.Phase != "delivery_ready" || e.Paused || h.r.Admitted() || h.started.Load() != 1 || !e.LocalSettled || e.BusinessCompleted() || v.creates.Load() != 1 {
		t.Fatal(e.View())
	}
}
func TestCodeReviewKnownPreconditionRejectionIsCorrectable(t *testing.T) {
	h, v, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	// Simulate an external source pointer change after a saved publication.
	h.g.git("push", "--force", "origin", h.g.base+":refs/heads/"+h.r.Snapshot().CodePreparation.Request.Branch.Name)
	revision := h.r.Snapshot().Revision
	err := h.r.Review(t.Context(), "rejected", h.r.Worker(), revision, in)
	var diagnostic *Diagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Outcome != "not_applied" || h.r.Snapshot().reviewPending() || v.creates.Load() != 0 {
		t.Fatal(err)
	}
	h.g.git("push", "origin", "HEAD:refs/heads/"+h.r.Snapshot().CodePreparation.Request.Branch.Name)
	if err = h.r.Review(t.Context(), "corrected", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
		t.Fatal(err)
	}
	if v.creates.Load() != 1 || h.r.Snapshot().currentCodeReview() == nil {
		t.Fatal("known rejection forced reconciliation")
	}
}

func TestCodeReviewStopRetainsUnknownWriteResponsibility(t *testing.T) {
	h, v, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	v.lost = true
	_ = h.r.Review(t.Context(), "original", h.r.Worker(), h.r.Snapshot().Revision, in)
	v.mu.Lock()
	known := v.saved
	v.saved = nil
	v.mu.Unlock()
	if err := h.r.Stop(t.Context(), "stop"); err == nil {
		t.Fatal("unknown Review allowed responsibility release")
	}
	e := h.r.Snapshot()
	if h.a.ended.Load() || !e.LocalSettled || !e.StopRequested || !e.reviewPending() {
		t.Fatal(e.View())
	}
	v.mu.Lock()
	v.saved = known
	v.mu.Unlock()
	if err := h.r.Stop(t.Context(), "stop"); err != nil {
		t.Fatal(err)
	}
	if !h.a.ended.Load() || v.creates.Load() != 1 || h.r.Snapshot().Phase != "released" {
		t.Fatal(h.r.Snapshot().View())
	}
}

func TestCodeReviewKnownRejectedPublicationPreservesUsableReceipt(t *testing.T) {
	h, _, _ := reviewFixture(t)
	in := reviewPublish(t, h, "one")
	wrong := PublishInput{ExpectedHead: codeapi.VersionRef{Repository: h.g.ref, ID: h.g.base}}
	if err := h.r.Publish(t.Context(), "rejected-publication", h.r.Worker(), h.r.Snapshot().Revision, wrong); err == nil {
		t.Fatal("wrong head accepted")
	}
	if err := h.r.Review(t.Context(), "review", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
		t.Fatal("known rejected attempt hid successful publication", err)
	}
	if err := h.r.Deliver(t.Context(), "delivery", reviewDelivery(h)); err != nil {
		t.Fatal(err)
	}
}
