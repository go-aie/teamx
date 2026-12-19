package collaboration

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type timedPublication struct {
	*reviewGit
	inspections int
}

func (g *timedPublication) InspectPublication(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	g.inspections++
	if g.inspections == 1 {
		return codeapi.Publication{}, codeapi.ErrOutcomeUnknown
	}
	return g.reviewGit.InspectPublication(ctx, q)
}

type unavailablePublicationAuthority struct{ taskapi.Authority }

func (unavailablePublicationAuthority) Observe(context.Context, taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	return taskapi.AuthorityObservation{}, taskapi.ErrUnavailable
}

func (g timedPublication) Publish(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	_, err := g.reviewGit.Publish(ctx, q)
	return codeapi.Publication{}, errors.Join(err, context.DeadlineExceeded)
}

func TestCodeAdvancePublicationInspection(t *testing.T) {
	h, v, g, in := submissionFixture(t)
	repo := &timedPublication{reviewGit: g}
	h.r.host.Code.Repository = repo
	submitFixture(t, h, "original", in)
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	h.r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
	e := h.r.Snapshot()
	if e.publicationCheckIndex() != 0 {
		t.Fatal(e.Error, e.CodePublications)
	}
	// Hold the submission lock through four otherwise eligible turns.
	// The diagnostic must not consume an inspection or manufacture a wake.
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	func() {
		defer slog.SetDefault(old)
		h.r.submissionMu.Lock()
		defer h.r.submissionMu.Unlock()
		for i := 1; i <= 4; i++ {
			if err := h.r.AdvanceCode(t.Context()); err != nil || repo.inspections != 0 {
				t.Fatal(err, repo.inspections)
			}
			if count := strings.Count(out.String(), "collaboration service step did not advance"); (i < 3 && count != 0) || (i >= 3 && count != 1) {
				t.Fatal(i, count)
			}
		}
		// A known wait is not an idle error. Repeated unowned errors remain
		// diagnostic even when saving the same facts changed the revision.
		out.Reset()
		for range 5 {
			h.r.checkIdleCodeTurn(t.Context(), e, ErrSubmissionWaiting)
		}
		if out.Len() != 0 {
			t.Fatal(out.String())
		}
		for range 4 {
			before := h.r.Snapshot()
			h.r.mu.Lock()
			err := h.r.save()
			h.r.mu.Unlock()
			if err != nil || h.r.Snapshot().CodeAdvancedSince(before) {
				t.Fatal("revision-only save counted as progress", err)
			}
			h.r.checkIdleCodeTurn(t.Context(), before, codeapi.ErrConflict)
		}
		if strings.Count(out.String(), "collaboration service step did not advance") != 1 || !strings.Contains(out.String(), "reason=conflict") {
			t.Fatal(out.String())
		}
	}()
	for _, change := range []func(*Execution){
		func(e *Execution) { e.Paused = true },
		func(e *Execution) { e.ControlRevision++ },
		func(e *Execution) { e.CodePublications[0].Inspections = 3 },
		func(e *Execution) { e.CodePublications[0].Request.ExpectedHead.ID = "different" },
		func(e *Execution) { e.CodePublications[0].State = "pending" },
	} {
		other := cloneExecution(e)
		change(&other)
		if other.publicationCheckIndex() >= 0 {
			t.Fatal("unsafe inspection")
		}
	}
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal("expected an unresolved first inspection", err)
	}
	p := h.r.Snapshot().View().Publications[0]
	if p.FirstFailure == nil || p.FirstFailure.Stage != "publication_write" || p.FirstFailure.Reason != "timeout" || p.Failure == nil || p.Failure.Stage != "publication_inspect" || p.Inspections != 1 {
		t.Fatal("lost publication history", p)
	}
	h.r.mu.Lock()
	authority := h.r.host.Code.Authority
	h.r.host.Code.Authority = unavailablePublicationAuthority{authority}
	h.r.mu.Unlock()
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	if e = h.r.Snapshot(); e.CodePublications[0].Receipt == nil || e.Phase != "blocked" || v.creates.Load() != 0 {
		t.Fatal("receipt lost or authority bypassed")
	}
	h.r.mu.Lock()
	h.r.host.Code.Authority = authority
	h.r.mu.Unlock()
	advanceSubmission(t, h)
	if repo.inspections != 2 {
		t.Fatal("repeated inspection of confirmed publication")
	}
	if e = h.r.Snapshot(); e.Phase != "running" || v.creates.Load() != 0 || e.CodePublications[0].State != "published" || e.CodePublications[0].Failure != nil || e.CodePublications[0].FirstFailure == nil {
		t.Fatal(e.Phase, e.Error)
	}
	advanceSubmission(t, h)
	advanceSubmission(t, h)
	if g.published.Load() != 1 || v.creates.Load() != 1 || h.r.Snapshot().DeliveryID != "original" || h.started.Load() != 1 {
		t.Fatal("original publication not retained")
	}
}

// Block the actual review read on a channel so the clock can advance while
// both the refresh and the caller are waiting. Run inside synctest.Test.
func duringReviewRefresh(t *testing.T, r *Runner, v *independentReviews, mode string, apply func(context.Context) error) error {
	t.Helper()
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	v.onRead = sync.OnceFunc(func() { <-release })
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.refreshCodeReview(t.Context())
	}()
	synctest.Wait()
	if !r.refreshingReview {
		t.Fatal("refresh did not start")
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	start := time.Now()
	go func() { result <- apply(ctx) }()
	synctest.Wait()
	if r.reviewWaiters != 1 {
		t.Fatal("caller did not wait for refresh")
	}
	r.mu.Lock()
	switch mode {
	case "revision":
		r.record.Revision++
	case "pause":
		r.record.Paused = true
		r.record.ControlRevision++
	case "gate":
		v.allowed.Store(false)
	case "cancel":
		cancel()
	}
	r.mu.Unlock()
	if mode != "timeout" && mode != "cancel" {
		unblock()
	}
	err := <-result
	if mode == "timeout" && time.Since(start) != codeRefreshLimit {
		t.Fatal("unexpected refresh wait", time.Since(start))
	}
	unblock()
	<-done
	if r.reviewWaiters != 0 {
		t.Fatal("waiter leaked")
	}
	return err
}

func TestReviewedAcceptanceWaitsForRefresh(t *testing.T) {
	for _, mode := range []string{"save", "revision", "pause", "cancel", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, _, v := codeAcceptanceFixture(t)
				acceptCodeFixture(t, h, "ready", "ready_for_review")
				submitCodeFixture(t, h, "submit", "ready")
				r := h.r
				a := codeAcceptance(h, "accepted")
				rev := r.Snapshot().Revision
				accept := func(ctx context.Context) error {
					err := r.Accept(ctx, "verdict", codeReviewer(h), rev, a)
					if mode == "timeout" && r.Snapshot().AcceptanceRetryID() != "verdict" {
						t.Error("missing retry ID before the refresh finished")
					}
					return err
				}
				err := duringReviewRefresh(t, r, v, mode, accept)
				if mode == "save" {
					if err != nil || accept(t.Context()) != nil || len(r.Snapshot().Acceptances) != 2 {
						t.Fatal(err)
					}
				} else if err == nil || len(r.Snapshot().Acceptances) != 1 {
					t.Fatal("stale verdict saved")
				}
				if mode == "timeout" {
					var d *Diagnostic
					if !errors.As(err, &d) || d.Outcome != "not_applied" || d.Reason != ReasonOperationPending || d.OperationID != "verdict" {
						t.Fatal(err)
					}
				}
			})
		})
	}
}

func TestCodeAdvanceTechnicalRequestRecovery(t *testing.T) {
	h, a, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	submitCodeFixture(t, h, "submit", "ready")
	a.lose = taskapi.ResumeEditing
	attempts, starts := 0, 0
	r := h.r
	r.host.TechnicalReady = func(_ context.Context, e Execution, q TechnicalRequest) (uint64, error) {
		attempts++
		if q.ID != "repair" || e.reviewHandedOff() {
			t.Fatal("wrong request")
		}
		if attempts == 1 {
			return 0, ErrTechnicalBusy
		}
		return 42, nil
	}
	r.host.WorkerExecution = func(context.Context) (uint64, error) { return uint64(starts), nil }
	r.host.Start = func(context.Context) error { starts++; return context.DeadlineExceeded }
	q := TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "resolve conflict"}
	rev := r.Snapshot().Revision
	if err := r.RequestChanges(t.Context(), "repair", codeReviewer(h), rev, q); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	if err := r.AdvanceCode(t.Context()); !errors.Is(err, ErrTechnicalBusy) {
		t.Fatal(err)
	}
	if err := r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	restartSubmission(t, h)
	r = h.r
	if err := r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	advanceSubmission(t, h)
	if !r.Snapshot().Paused || starts != 1 {
		t.Fatal("recovery lifted pause")
	}
	if err := r.Control(t.Context(), "resume", "continue", 0); err != nil {
		t.Fatal(err)
	}
	e := r.Snapshot()
	if e.TechnicalPending != "" || e.TechnicalRequests[0].Seq != 42 || attempts != 2 || starts != 1 || a.writes.Load() != 2 {
		t.Fatal(e.TechnicalPending, e.TechnicalAttempts, attempts, starts, a.writes.Load())
	}
}

func TestCodeAdvanceTechnicalRequestLostSequenceAndSameID(t *testing.T) {
	h, _, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	r := h.r
	rev := r.Snapshot().Revision
	q := TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "Resolve confirmed conflict"}
	receipts := map[string]uint64{}
	calls := 0
	r.host.TechnicalReady = func(_ context.Context, e Execution, q TechnicalRequest) (uint64, error) {
		calls++
		key := e.Assignment.ID + "/" + q.ID
		if receipts[key] == 0 {
			receipts[key] = uint64(len(receipts) + 1)
		}
		return receipts[key], nil
	}
	r.mu.Lock()
	failed := false
	h.fail = func(e Execution) bool {
		if !failed && len(e.TechnicalRequests) > 0 && e.TechnicalRequests[0].Seq != 0 {
			failed = true
			return true
		}
		return false
	}
	r.mu.Unlock()
	request := func() error { return r.RequestChanges(t.Context(), "repair", codeReviewer(h), rev, q) }
	if err := request(); !errors.Is(err, ErrTechnicalBusy) {
		t.Fatal(err)
	}
	if r.Snapshot().TechnicalRequests[0].Seq != 0 || h.started.Load() != 1 {
		t.Fatal("unconfirmed delivery admitted")
	}
	done := make(chan error, 2)
	go func() { done <- r.AdvanceCode(t.Context()) }()
	go func() { done <- request() }()
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	e := r.Snapshot()
	if len(receipts) != 1 || calls != 2 || e.TechnicalPending != "" || e.TechnicalRequests[0].Seq != 1 || h.started.Load() != 2 {
		t.Fatal(calls, receipts, e.TechnicalPending, h.started.Load())
	}
}

func TestCodeAdvanceTechnicalRequestBusyLimit(t *testing.T) {
	h, _, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	r := h.r
	calls := 0
	r.host.TechnicalReady = func(context.Context, Execution, TechnicalRequest) (uint64, error) {
		calls++
		return 0, ErrTechnicalBusy
	}
	if err := r.RequestChanges(t.Context(), "repair", codeReviewer(h), r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "Resolve confirmed conflict"}); !errors.Is(err, ErrTechnicalBusy) {
		t.Fatal(err)
	}
	for range 5 {
		_ = r.AdvanceCode(t.Context())
	}
	e := r.Snapshot()
	if calls != 3 || h.started.Load() != 1 || e.technicalRecovery() || e.CodeReviewNext(r.definition, time.Now()).Owner != "operator" {
		t.Fatal(calls, e.TechnicalAttempts)
	}
}

func TestReviewedMergeWaitsForRefresh(t *testing.T) {
	for _, mode := range []string{"merge", "revision", "pause", "cancel", "gate", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, v, input := mergeFixture(t)
				r := h.r
				by, rev := codeReviewer(h), r.Snapshot().Revision
				merge := func(ctx context.Context) error { return r.Merge(ctx, "original", by, rev, input) }
				err := duringReviewRefresh(t, r, v.independentReviews, mode, merge)
				if mode == "merge" {
					if err != nil || merge(t.Context()) != nil || v.writes.Load() != 1 || r.Snapshot().appliedMerge() == nil {
						t.Fatal("expected exactly one applied merge", err, v.writes.Load())
					}
					return
				}
				if err == nil || v.writes.Load() != 0 || len(r.Snapshot().CodeMerges) != 0 {
					t.Fatal("unexpected merge admission", err)
				}
				if mode == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if mode == "timeout" {
					var d *Diagnostic
					if !errors.As(err, &d) || d.Reason != ReasonOperationPending || d.Outcome != "not_applied" || d.OperationID != "original" {
						t.Fatal(err)
					}
				}
			})
		})
	}
}

type timedReviewReceipt struct {
	*reviewService
	unavailable int
}

func (v *timedReviewReceipt) Create(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	if _, err := v.reviewService.Create(ctx, q); err != nil {
		return codeapi.ReviewSnapshot{}, err
	}
	return codeapi.ReviewSnapshot{}, &codeapi.OperationError{Failure: codeapi.Failure{Stage: "op_status", Reason: "timeout"}, Cause: context.DeadlineExceeded}
}

func (v *timedReviewReceipt) InspectWrite(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	s, err := v.reviewService.InspectWrite(ctx, q)
	if err == nil && v.unavailable > 0 {
		v.unavailable--
		return codeapi.ReviewSnapshot{}, codeapi.ErrUnavailable
	}
	return s, err
}

func TestCodeAdvanceReviewInspection(t *testing.T) {
	for _, mode := range []string{"recover", "exhaust", "pause", "drift"} {
		t.Run(mode, func(t *testing.T) {
			h, v, g, in := submissionFixture(t)
			reviews := &timedReviewReceipt{reviewService: v, unavailable: 1}
			h.r.host.Code.Reviews = reviews
			submitFixture(t, h, "delivery", in)
			advanceSubmission(t, h)
			if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			h.r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
			e := h.r.Snapshot()
			id := e.DeliverySubmissions[0].ReviewRequestID
			n := e.CodeReviewNext(h.r.definition, time.Now())
			if n == nil || n.Owner != "service" || n.OperationID != id || e.View().DeliverySubmissions[0].Owner != "service" || h.r.Admitted() || h.r.CodeStepBudget(e).Minimum != codeLongMinimum {
				t.Fatal("missing service inspection", n, e.Error)
			}
			if p := automaticProgress(t, h); p.Stage != "submitting_delivery" || p.Next.Owner != "service" || p.Next.OperationID != id {
				t.Fatal("projected premature operator action", p.Stage, p.Next)
			}
			switch mode {
			case "recover":
				if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrUnavailable) {
					t.Fatal(err)
				}
				advanceSubmission(t, h)
				if e := h.r.Snapshot(); e.CodeReviews[0].State != "saved" || e.Delivery != nil || v.inspects.Load() != 2 {
					t.Fatal("inspection did not preserve separate delivery verification")
				}
				advanceSubmission(t, h)
				if h.r.Snapshot().DeliveryID != "delivery" {
					t.Fatal("original delivery lost")
				}
			case "drift":
				reviews.unavailable = 0
				v.mu.Lock()
				snapshot := v.saved[id]
				snapshot.Head.ID = "different-head"
				v.saved[id] = snapshot
				v.mu.Unlock()
				if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrConflict) {
					t.Fatal("accepted a different candidate", err)
				}
				advanceSubmission(t, h)
				if e := h.r.Snapshot(); e.reviewCheckID() != "" || e.Delivery != nil || v.inspects.Load() != 1 || e.CodeReviews[0].State != "blocked" {
					t.Fatal("candidate conflict retried or delivered")
				}
			case "exhaust":
				reviews.unavailable = 4
				for range 4 {
					_ = h.r.AdvanceCode(t.Context())
				}
				e = h.r.Snapshot()
				if n := e.CodeReviewNext(h.r.definition, time.Now()); n == nil || n.Owner != "operator" || n.OperationID != id || v.inspects.Load() != 3 || e.Phase != "blocked" || e.Delivery != nil {
					t.Fatal("missing operator recovery", n, v.inspects.Load())
				}
			case "pause":
				if err := h.r.Control(t.Context(), "pause", "pause", e.ControlRevision); err != nil {
					t.Fatal(err)
				}
				advanceSubmission(t, h)
				if e := h.r.Snapshot(); !e.Paused || v.inspects.Load() != 0 || e.reviewCheckID() != "" {
					t.Fatal("pause bypassed")
				}
			}
			if g.published.Load() != 1 || v.creates.Load() != 1 || v.updates.Load() != 0 || h.started.Load() != 1 {
				t.Fatal("write or worker repeated")
			}
		})
	}
}
