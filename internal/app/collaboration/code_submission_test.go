package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func submissionFixture(t *testing.T) (*preparationHarness, *reviewService, *reviewGit, DeliverySubmissionInput) {
	t.Helper()
	h, v, g := reviewFixture(t)
	h.r.mu.Lock()
	h.r.record.Version = 4
	h.r.mu.Unlock()
	if err := os.WriteFile(filepath.Join(g.dir, "one.txt"), []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	g.git("add", "one.txt")
	g.git("commit", "-m", "one")
	in := DeliverySubmissionInput{Commit: g.git("rev-parse", "HEAD"), Changes: []string{"one.txt"}, VerificationRefs: []string{"actual author evidence"}}
	in.AuthorChecks = []taskapi.AuthorCheck{{Commit: in.Commit, Description: "check one.txt", Result: "passed", Required: true, Evidence: in.VerificationRefs}}
	in.Review.Title, in.Review.Body = "One", "Actual author evidence"
	return h, v, g, in
}
func submitFixture(t *testing.T, h *preparationHarness, id string, in DeliverySubmissionInput) uint64 {
	t.Helper()
	rev := h.r.Snapshot().Revision
	if err := h.r.SubmitDelivery(t.Context(), id, h.r.Worker(), rev, in); err != nil {
		t.Fatal(err)
	}
	return rev
}
func advanceSubmission(t *testing.T, h *preparationHarness) {
	t.Helper()
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err, h.r.Snapshot().View())
	}
}
func restartSubmission(t *testing.T, h *preparationHarness) {
	t.Helper()
	raw, err := os.ReadFile(h.journal)
	var e Execution
	if err != nil || json.Unmarshal(raw, &e) != nil {
		t.Fatal(err)
	}
	old := h.r
	crashMergeRunner(old)
	h.r, err = newRunner(old.definition, e, old.facts, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
}
func TestCodeSubmissionOneIntentOriginalStepsAndRestart(t *testing.T) {
	for _, boundary := range []int{0, 1, 2, 3} {
		t.Run(string(rune('0'+boundary)), func(t *testing.T) {
			h, v, g, in := submissionFixture(t)
			rev := submitFixture(t, h, "delivery", in)
			if g.published.Load() != 0 || v.creates.Load() != 0 || h.r.Admitted() {
				t.Fatal("admission wrote or reopened coding")
			}
			h.r.TurnFinished(7, "original-work", false)
			if h.r.Snapshot().Phase != "running" {
				t.Fatal("turn end treated submission as no progress")
			}
			for i := 0; i < 3; i++ {
				if i == boundary {
					restartSubmission(t, h)
					if err := h.r.Control(t.Context(), "restart-continue", "continue", 0); err != nil {
						t.Fatal(err)
					}
				}
				advanceSubmission(t, h)
				e := h.r.Snapshot()
				if i == 0 && (len(e.CodePublications) != 1 || len(e.CodeReviews) != 0 || e.Delivery != nil) || i == 1 && (len(e.CodeReviews) != 1 || e.Delivery != nil) {
					t.Fatal("more than one step per dispatch")
				}
			}
			if boundary == 3 {
				restartSubmission(t, h)
			}
			before := h.r.Snapshot()
			if before.DeliveryID != "delivery" || before.Delivery.Commit != in.Commit || before.Delivery.Base != g.base || before.Delivery.ReviewSnapshot == nil || before.Delivery.PublicationID != before.DeliverySubmissions[0].PublicationID || before.DeliveryVersions[0].Author != h.r.Worker() || before.DeliveryVersions[0].RecordedBy != "agent:"+h.r.Worker().AgentID+"/"+h.r.Worker().MembershipID || before.View().DeliverySubmissions[0].State != "delivered" {
				t.Fatal(before.View())
			}
			for range 2 {
				if err := h.r.SubmitDelivery(t.Context(), "delivery", h.r.Worker(), rev, in); err != nil {
					t.Fatal(err)
				}
				advanceSubmission(t, h)
			}
			if !reflect.DeepEqual(before.DeliveryVersions, h.r.Snapshot().DeliveryVersions) || g.published.Load() != 1 || v.creates.Load() != 1 {
				t.Fatal("replay changed delivery or wrote again")
			}
			for _, change := range []string{"body", "commit", "revision", "supersedes", "identity"} {
				t.Run(change, func(t *testing.T) {
					q := canonicalSubmission(in)
					newRev := rev
					worker := h.r.Worker()
					switch change {
					case "body":
						q.Review.Body = "other"
					case "commit":
						q.Commit = g.base
					case "revision":
						newRev++
					case "supersedes":
						q.SupersedesDeliveryID = "other"
					case "identity":
						worker.MembershipID = "replacement"
					}
					if err := h.r.SubmitDelivery(t.Context(), "delivery", worker, newRev, q); err == nil {
						t.Fatal("changed original accepted")
					}
				})
			}
		})
	}
}
func TestCodeSubmissionStaticRejectionBeforeWrites(t *testing.T) {
	// These refusals never change Git or create an intent. Prepare once and
	// restore the execution for each case instead of repeating the workflow.
	h, v, g, original := submissionFixture(t)
	before := h.r.Snapshot()
	for _, kind := range []string{"checks", "head", "report", "review", "supersedes", "legacy", "capacity", "child-conflict"} {
		t.Run(kind, func(t *testing.T) {
			in := original
			in.AuthorChecks = append([]taskapi.AuthorCheck(nil), original.AuthorChecks...)
			t.Cleanup(func() {
				h.r.mu.Lock()
				h.r.record = cloneExecution(before)
				h.r.publishAdmission()
				h.r.mu.Unlock()
			})
			h.r.mu.Lock()
			switch kind {
			case "checks":
				in.AuthorChecks[0].Commit = "other"
			case "head":
				in.Commit = "HEAD"
			case "report":
				in.VerificationRefs = nil
			case "review":
				in.Review.Body = ""
			case "supersedes":
				in.SupersedesDeliveryID = "other"
			case "legacy":
				h.r.record.Version = 3
			case "capacity":
				h.r.record.CodePublications = make([]CodePublication, 32)
			case "child-conflict":
				h.r.record.ProgressReceipts = map[string]ProgressReceipt{submissionChildID(h.r.AssignmentID(), "delivery", "publication"): {}}
			}
			h.r.mu.Unlock()
			if err := h.r.SubmitDelivery(t.Context(), "delivery", h.r.Worker(), h.r.Snapshot().Revision, in); err == nil {
				t.Fatal("bad intent accepted")
			}
			if len(h.r.Snapshot().DeliverySubmissions) != 0 || g.published.Load() != 0 || v.creates.Load() != 0 {
				t.Fatal("bad static input wrote")
			}
		})
	}
}
func TestCodeSubmissionConcurrentAndLegacyInterleaving(t *testing.T) {
	h, v, g, in := submissionFixture(t)
	revision := h.r.Snapshot().Revision
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := h.r.SubmitDelivery(t.Context(), "delivery", h.r.Worker(), revision, in); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	e := h.r.Snapshot()
	s := e.DeliverySubmissions[0]
	if len(e.DeliverySubmissions) != 1 {
		t.Fatal("duplicate submission")
	}
	if err := h.r.SubmitDelivery(t.Context(), "other", h.r.Worker(), e.Revision, in); err == nil {
		t.Fatal("overlapping submission")
	}
	for _, id := range []string{"legacy", s.PublicationID} {
		if err := h.r.PublishCommit(t.Context(), id, h.r.Worker(), e.Revision, in.Commit); err == nil {
			t.Fatal("legacy publish bypass")
		}
		if err := h.r.Review(t.Context(), id, h.r.Worker(), e.Revision, ReviewInput{PublicationID: s.PublicationID, Title: in.Review.Title, Body: in.Review.Body}); err == nil {
			t.Fatal("legacy Review bypass")
		}
	}
	for range 8 {
		wg.Go(func() { _ = h.r.AdvanceCode(t.Context()) })
	}
	wg.Wait()
	for range 3 {
		advanceSubmission(t, h)
	}
	if g.published.Load() != 1 || v.creates.Load() != 1 || len(h.r.Snapshot().deliveryVersions()) != 1 {
		t.Fatal("concurrent advance duplicated writes")
	}
}
func TestCodeSubmissionWaitsOriginalToolsAndRejectsWorkspaceDrift(t *testing.T) {
	h, v, g, in := submissionFixture(t)
	h.r.host.CheckDeliverySubmission = func(context.Context, Execution) error { return errors.New("original turn/tools still running") }
	submitFixture(t, h, "delivery", in)
	if err := h.r.AdvanceCode(t.Context()); err == nil || g.published.Load() != 0 || len(h.r.Snapshot().CodePublications) != 0 {
		t.Fatal("advanced before tools settled")
	}
	h.r.host.CheckDeliverySubmission = nil
	if err := os.WriteFile(filepath.Join(g.dir, "one.txt"), []byte("unreported drift"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.r.AdvanceCode(t.Context()); err == nil || g.published.Load() != 0 || v.creates.Load() != 0 || h.r.Snapshot().submissionViews()[0].State != "not_applied" || !h.r.Admitted() {
		t.Fatal("dirty/unreported work published", err, h.r.Snapshot().View())
	}
	g.git("restore", "one.txt")
	// A known refusal is never overwritten or replayed. A new explicit intent
	// can use the original exact commit after correcting the prerequisite.
	advanceSubmission(t, h)
	submitFixture(t, h, "corrected", in)
	for range 3 {
		advanceSubmission(t, h)
	}
	if g.published.Load() != 1 || v.creates.Load() != 1 {
		t.Fatal("replayed refusal or lost corrected intent")
	}
}
func TestCodeSubmissionSaveBoundariesNeverReplayWrites(t *testing.T) {
	for _, boundary := range []string{"submission", "publication-intent", "publication-receipt", "review-intent", "review-receipt", "delivery"} {
		t.Run(boundary, func(t *testing.T) {
			h, v, g, in := submissionFixture(t)
			h.fail = func(e Execution) bool {
				switch boundary {
				case "submission":
					return len(e.DeliverySubmissions) > 0
				case "publication-intent":
					return len(e.CodePublications) > 0
				case "publication-receipt":
					return len(e.CodePublications) > 0 && e.CodePublications[0].State == "published"
				case "review-intent":
					return len(e.CodeReviews) > 0
				case "review-receipt":
					return len(e.CodeReviews) > 0 && e.CodeReviews[0].State == "saved"
				case "delivery":
					return e.Delivery != nil
				}
				return false
			}
			err := h.r.SubmitDelivery(t.Context(), "delivery", h.r.Worker(), h.r.Snapshot().Revision, in)
			if boundary != "submission" && err != nil {
				t.Fatal(err)
			}
			for range 3 {
				_ = h.r.AdvanceCode(t.Context())
			}
			if boundary == "submission" || boundary == "publication-intent" {
				if g.published.Load() != 0 {
					t.Fatal("unpersisted intent wrote")
				}
			}
			writes, creates := g.published.Load(), v.creates.Load()
			for range 2 {
				_ = h.r.AdvanceCode(t.Context())
			}
			if g.published.Load() != writes || v.creates.Load() != creates || boundary != "submission" && h.r.Snapshot().Error != "execution_persistence_unavailable" && h.r.Snapshot().Phase != "blocked" {
				t.Fatal("write repeated after failed persistence")
			}
			h.fail = nil
			restartSubmission(t, h)
			// Restart recovers only what is durable; the original operator inspection
			// resolves pending receipts. No recovery is allowed to issue another write.
			_ = h.r.Control(t.Context(), "reconcile", "reconcile", 0)
			if g.published.Load() != writes || v.creates.Load() != creates {
				t.Fatal("inspection rewrote")
			}
		})
	}
}
func TestCodeSubmissionUnknownReviewPauseRecoveryContinuesOriginal(t *testing.T) {
	h, v, g, in := submissionFixture(t)
	rev := submitFixture(t, h, "delivery", in)
	advanceSubmission(t, h)
	v.lost = true
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	for range 2 {
		_ = h.r.AdvanceCode(t.Context())
	}
	if g.published.Load() != 1 || v.creates.Load() != 1 || h.r.Snapshot().Delivery != nil {
		t.Fatal("unknown replayed or reported delivery")
	}
	restartSubmission(t, h)
	if err := h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	advanceSubmission(t, h)
	if h.r.Snapshot().DeliveryID != "delivery" || h.started.Load() != 1 || h.r.Admitted() || g.published.Load() != 1 || v.creates.Load() != 1 {
		t.Fatal(h.r.Snapshot().View())
	}
	if err := h.r.SubmitDelivery(t.Context(), "delivery", h.r.Worker(), rev, in); err != nil {
		t.Fatal(err)
	}
}
func TestCodeSubmissionControlsNeverWriteOrRestartWorker(t *testing.T) {
	for _, kind := range []string{"pause", "stop", "frozen", "revoked", "authority"} {
		t.Run(kind, func(t *testing.T) {
			h, v, g, in := submissionFixture(t)
			submitFixture(t, h, "delivery", in)
			switch kind {
			case "pause":
				if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
			case "stop":
				if err := h.r.Stop(t.Context(), "stop"); err != nil {
					t.Fatal(err)
				}
			case "frozen":
				h.r.Freeze(true)
			case "revoked":
				h.r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
			case "authority":
				h.r.mu.Lock()
				h.r.record.Authority = nil
				h.r.mu.Unlock()
			}
			_ = h.r.AdvanceCode(t.Context())
			if g.published.Load() != 0 || v.creates.Load() != 0 || h.r.Snapshot().Delivery != nil || h.started.Load() != 1 {
				t.Fatal("control bypass")
			}
			if kind == "pause" {
				if err := h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
					t.Fatal(err)
				}
				for range 3 {
					advanceSubmission(t, h)
				}
				if h.started.Load() != 1 {
					t.Fatal("restarted submitted worker")
				}
			}
		})
	}
}
func TestCodeSubmissionFormatAndReservedIDs(t *testing.T) {
	h, _, _, in := submissionFixture(t)
	submitFixture(t, h, "delivery", in)
	e := h.r.Snapshot()
	if e.ValidateFormat() != nil {
		t.Fatal(e.ValidateFormat())
	}
	s := e.DeliverySubmissions[0]
	for _, id := range []string{s.ID, s.PublicationID, s.ReviewRequestID} {
		if !e.idUsed(id) {
			t.Fatal("unreserved ID")
		}
	}
	for _, kind := range []string{"old-format", "child", "member", "duplicate", "report"} {
		t.Run(kind, func(t *testing.T) {
			bad := cloneExecution(e)
			switch kind {
			case "old-format":
				bad.Version = 3
			case "child":
				bad.DeliverySubmissions[0].PublicationID = "other"
			case "member":
				bad.DeliverySubmissions[0].Author.MembershipID = "other"
			case "duplicate":
				bad.DeliverySubmissions = append(bad.DeliverySubmissions, s)
			case "report":
				bad.DeliverySubmissions[0].Input.Commit = "HEAD"
			}
			if bad.ValidateFormat() == nil {
				t.Fatal("invalid saved submission accepted")
			}
		})
	}
}

func TestCodeSubmissionReworkAndSupplementKeepOriginalReview(t *testing.T) {
	for _, kind := range []string{"verification", "rework"} {
		t.Run(kind, func(t *testing.T) {
			h, v, g, first := submissionFixture(t)
			h.r.host.Code.Authority = &codeReviewAuthority{preparationAuthority: h.a}
			independent := &independentReviews{reviewService: v}
			independent.allowed.Store(true)
			h.r.host.Code.Reviews = independent
			h.r.host.Code.Closure.SafeTaskCompletion = true
			h.r.host.TechnicalReady = func(context.Context, Execution, TechnicalRequest) (uint64, error) { return 23, nil }
			submitFixture(t, h, "first", first)
			for range 3 {
				advanceSubmission(t, h)
			}
			acceptCodeFixture(t, h, "ready", "ready_for_review")
			submitCodeFixture(t, h, "handoff", "ready")
			acceptCodeFixture(t, h, "accepted", "accepted")
			initial := h.r.Snapshot()
			if err := h.r.RequestChanges(t.Context(), "technical", codeReviewer(h), initial.Revision, TechnicalInput{DeliveryID: initial.DeliveryID, AcceptanceID: "accepted", Kind: kind, Summary: "Actual additional check/change"}); err != nil {
				t.Fatal(err)
			}
			commit := initial.Delivery.Commit
			if kind == "rework" {
				if err := os.WriteFile(filepath.Join(h.g.dir, "two.txt"), []byte("two"), 0600); err != nil {
					t.Fatal(err)
				}
				h.g.git("add", "two.txt")
				h.g.git("commit", "-m", "rework")
				commit = h.g.git("rev-parse", "HEAD")
			}
			in := DeliverySubmissionInput{Commit: commit, Changes: []string{"one.txt"}, VerificationRefs: []string{"actual supplemental evidence"}, SupersedesDeliveryID: initial.DeliveryID}
			in.Review.Title, in.Review.Body = "Updated", "Actual supplemental evidence"
			if kind == "rework" {
				bad := in
				bad.Commit = initial.Delivery.Commit
				if err := h.r.SubmitDelivery(t.Context(), "bad-rework", h.r.Worker(), h.r.Snapshot().Revision, bad); err == nil {
					t.Fatal("rework kept commit")
				}
			}
			revision := submitFixture(t, h, "revised-delivery", in)
			technical := h.r.Snapshot().TechnicalRequests[len(h.r.Snapshot().TechnicalRequests)-1]
			// A retry of the already saved request remains legal while delivery owns the
			// next step; it cannot reopen the worker or replace the saved submission.
			if err := h.r.RequestChanges(t.Context(), technical.ID, technical.Reviewer, technical.Revision, technical.TechnicalInput); err != nil {
				t.Fatal(err)
			}
			if err := h.r.RequestChanges(t.Context(), "interleaved", codeReviewer(h), h.r.Snapshot().Revision, technical.TechnicalInput); err == nil {
				t.Fatal("technical request interleaved")
			}
			advanceSubmission(t, h)
			if kind == "rework" {
				h.r.host.Code.Repository = &submissionBranchFault{reviewGit: g, fail: failFirstBranchRead}
				h.r.host.Code.Authority = &submissionAuthorityFault{Authority: h.r.host.Code.Authority, failures: 1, written: func() bool { return v.updates.Load() > 0 }}
				if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
					t.Fatal(err)
				}
				blocked := h.r.Snapshot()
				if blocked.reviewCheckID() != blocked.DeliverySubmissions[1].ReviewRequestID || blocked.DeliveryID != initial.DeliveryID || blocked.TechnicalID != technical.ID {
					t.Fatal(blocked.View())
				}
			}
			advanceSubmission(t, h)
			h.r.host.Code.Repository = g
			advanceSubmission(t, h)
			e := h.r.Snapshot()
			update := e.CodeReviews[1].Request
			if v.creates.Load() != 1 || v.updates.Load() != 1 || update.RequestID != e.DeliverySubmissions[1].ReviewRequestID || update.Existing == nil || !update.Existing.SameCandidate(*initial.CodeReviews[0].Snapshot) || update.Publication.Head.Version.ID != commit {
				t.Fatal(update)
			}
			if e.Assignment != initial.Assignment || e.Baseline != initial.Baseline || e.Claim != initial.Claim || e.DeliveryID != "revised-delivery" || e.TechnicalID != "" || e.CodeReviews[0].Snapshot.Review != e.CodeReviews[1].Snapshot.Review || len(e.deliveryVersions()) != 2 {
				t.Fatal(e.View())
			}
			restartSubmission(t, h)
			if err := h.r.SubmitDelivery(t.Context(), "revised-delivery", h.r.Worker(), revision, in); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCodeSubmissionUnknownPublicationUsesOriginalInspection(t *testing.T) {
	h, g, pub := publicationFixture(t)
	h.r.mu.Lock()
	h.r.record.Version = 4
	v := &reviewService{binding: h.r.host.Code.Bindings.Review}
	h.r.host.Code.Reviews = v
	h.r.mu.Unlock()
	in := DeliverySubmissionInput{Commit: pub.ExpectedHead.ID, Changes: []string{"work.txt"}, VerificationRefs: []string{"actual author evidence"}}
	in.Review.Title, in.Review.Body = "Work", "Actual author evidence"
	submitFixture(t, h, "delivery", in)
	g.lost.Store(true)
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	intent := h.r.Snapshot().CodePublications[0].Request
	g.unavailable.Store(true)
	for range 3 {
		next := h.r.Snapshot().CodeReviewNext(h.r.definition, time.Now())
		if next == nil || next.Owner != "service" || next.Action != "inspect_publication" || next.OperationID != intent.RequestID {
			t.Fatal("wrong inspection owner or request", next)
		}
		if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
			t.Fatal("missing read-only publication inspection", err)
		}
	}
	_ = h.r.AdvanceCode(t.Context())
	if g.reads.Load() != 3 || h.r.Snapshot().publicationCheckIndex() >= 0 || g.publications.Load() != 1 || v.creates.Load() != 0 {
		t.Fatal("unknown publication replayed")
	}
	g.unavailable.Store(false)
	restartSubmission(t, h)
	saved := h.r.Snapshot()
	p := saved.CodePublications[0]
	next := saved.CodeReviewNext(h.r.definition, time.Now())
	if p.Request != intent || p.Inspections != 3 || p.FirstFailure == nil || p.FirstFailure.Stage != "publication_write" || next == nil || next.Owner != "operator" || next.OperationID != intent.RequestID {
		t.Fatal("restart lost original intent or reset inspection budget", next, p.Inspections)
	}
	if err := h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	advanceSubmission(t, h)
	advanceSubmission(t, h)
	if e := h.r.Snapshot(); e.DeliveryID != "delivery" || g.publications.Load() != 1 || v.creates.Load() != 1 || h.started.Load() != 1 {
		t.Fatal(e.View())
	}
}

func TestCodeSubmissionAutomaticDownstreamClosure(t *testing.T) {
	h, a, v, c, d := automaticFixture(t)
	h.r.mu.Lock()
	h.r.record.Version = 4
	h.r.host.Code.Repository = struct {
		codeapi.Repository
		codeapi.WorkspaceInspector
	}{h.r.host.Code.Repository, &reviewGit{preparationGit: h.g}}
	h.r.mu.Unlock()
	in := DeliverySubmissionInput{Commit: d.Commit, Changes: d.Changes, AuthorChecks: d.AuthorChecks, VerificationRefs: d.VerificationRefs}
	in.Review.Title, in.Review.Body = "Actual author delivery", "Actual author evidence"
	submitFixture(t, h, "combined-delivery", in)
	for step, action := range []string{"submit_delivery", "submit_delivery", "submit_delivery", "automatic_submit", "automatic_merge", "automatic_finish"} {
		before := h.r.Snapshot()
		if p := automaticProgress(t, h); p.Next.Owner != "service" || p.Next.Action != action {
			t.Fatalf("step %d projected %+v", step, p.Next)
		}
		advanceSubmission(t, h)
		e := h.r.Snapshot()
		if !e.CodeAdvancedSince(before) || len(e.DeliverySubmissions) != 1 || (e.DeliveryID == "combined-delivery") != (step >= 2) || (a.writes.Load() == 1) != (step >= 3) || (v.writes.Load() == 1) != (step >= 4) || (c.writes.Load() == 1) != (step >= 5) {
			t.Fatal("unexpected dispatch boundary", step, e.View())
		}
	}
	if e := h.r.Snapshot(); !e.CanArchive() || len(e.Acceptances) != 0 || !e.completedCodeBasis(h.r.definition) || v.writes.Load() != 1 || c.writes.Load() != 1 {
		t.Fatal(e.View())
	}
}

func TestCodeSubmissionControlJoinsOriginalPublication(t *testing.T) {
	for _, action := range []string{"pause", "stop"} {
		t.Run(action, func(t *testing.T) {
			h, g, pub := publicationFixture(t)
			h.r.record.Version = 4
			h.r.host.Code.Reviews = &reviewService{binding: h.r.host.Code.Bindings.Review}
			in := DeliverySubmissionInput{Commit: pub.ExpectedHead.ID, Changes: []string{"work.txt"}, VerificationRefs: []string{"actual evidence"}}
			in.Review.Title, in.Review.Body = "Work", "Actual evidence"
			submitFixture(t, h, "delivery", in)
			g.entered = make(chan struct{})
			done := make(chan error, 1)
			go func() { done <- h.r.AdvanceCode(t.Context()) }()
			awaitPreparation(t, g.entered)
			pending := h.r.Snapshot()
			if n := pending.CodeReviewNext(h.r.definition, time.Now()); n == nil || n.Owner != "service" || n.Action != "submit_delivery" || pending.publicationCheckIndex() >= 0 || pending.View().DeliverySubmissions[0].Owner != "service" {
				t.Fatal("in-flight publication offered for reconciliation", n)
			}
			var err error
			if action == "pause" {
				err = h.r.Control(t.Context(), "pause", "pause", 0)
			} else {
				err = h.r.Stop(t.Context(), "stop")
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := <-done; err == nil {
				t.Fatal("canceled write claimed success")
			}
			h.r.mu.Lock()
			joined := h.r.preparationDone == nil
			h.r.mu.Unlock()
			if !joined || g.publications.Load() != 1 || h.r.Admitted() || h.r.Snapshot().Delivery != nil {
				t.Fatal("control did not join original I/O")
			}
			if action == "pause" {
				if err := h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
					t.Fatal(err)
				}
				advanceSubmission(t, h)
				advanceSubmission(t, h)
			}
			if g.publications.Load() != 1 || h.started.Load() != 1 {
				t.Fatal("control replayed publication/worker")
			}
		})
	}
}

func TestCodeSubmissionNotificationRecoveryAndNoticeFormat(t *testing.T) {
	h, v, g, in := submissionFixture(t)
	calls := 0
	h.r.host.DeliveryReady = func(context.Context, Execution) error {
		calls++
		if calls == 1 {
			return errors.New("lost notification response")
		}
		return nil
	}
	submitFixture(t, h, "delivery", in)
	notice := OperationNotice{Key: "original", Kind: "operator_reconcile", Source: h.r.definition.Source, HumanID: h.r.definition.CodePolicy.Authorization.HumanID, Text: "Original operator fact", Basis: "actual original operation", CreatedAt: time.Now().UTC()}
	if err := h.r.SaveOperationNotice(notice); err != nil || h.r.Snapshot().Version != 4 {
		t.Fatal("notice downgraded v4", err)
	}
	advanceSubmission(t, h)
	advanceSubmission(t, h)
	if err := h.r.AdvanceCode(t.Context()); err == nil || h.r.Snapshot().DeliveryID != "delivery" {
		t.Fatal("lost notification erased delivery", err)
	}
	restartSubmission(t, h)
	if err := h.r.AdvanceCode(t.Context()); err != nil || calls != 2 || g.published.Load() != 1 || v.creates.Load() != 1 || h.r.Snapshot().ValidateFormat() != nil {
		t.Fatal("notification recovery replayed writes", err)
	}
}

func TestCodeSubmissionEvidenceCorrections(t *testing.T) {
	h, _, _, in := submissionFixture(t)
	rev := h.r.Snapshot().Revision
	check := func(id, field string) {
		t.Helper()
		err := h.r.SubmitDelivery(t.Context(), id, h.r.Worker(), rev, in)
		var d *Diagnostic
		if !errors.Is(err, taskapi.ErrInvalid) || !errors.As(err, &d) || d.Field != field || d.Outcome != "not_applied" {
			t.Fatalf("expected correctable rejection for %s, got %v", field, err)
		}
		if s := h.r.Snapshot(); s.Revision != rev || len(s.DeliverySubmissions) != 0 {
			t.Fatal("invalid evidence changed the execution")
		}
	}
	in.AuthorChecks[0].Evidence = []string{"test passed", " ", "OK"}
	check("blank-line", "delivery.author_checks[0].evidence")
	in.AuthorChecks[0].Evidence = []string{"test passed", "OK"}
	in.VerificationRefs = nil
	check("missing-refs", "delivery.verification_refs")
	in.VerificationRefs = []string{"test passed"}
	submitFixture(t, h, "corrected", in)
}

type submissionBranchFault struct {
	*reviewGit
	reads int
	fail  func(int) error
}

func (f *submissionBranchFault) ReadBranch(ctx context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	f.reads++
	if err := f.fail(f.reads); err != nil {
		return codeapi.BranchObservation{}, err
	}
	return f.reviewGit.ReadBranch(ctx, q)
}

func failFirstBranchRead(i int) error {
	if i == 1 {
		return codeapi.ErrUnavailable
	}
	return nil
}

func TestCodeSubmissionReviewReadBudget(t *testing.T) {
	for _, err := range []error{
		&codeapi.OperationError{Failure: codeapi.Failure{Reason: "unavailable"}, Cause: codeapi.ErrUnavailable, ReadRetriesExhausted: true},
		errors.Join(taskapi.ErrUnavailable, taskapi.ErrInvalidResponse),
		errors.Join(codeapi.ErrNotApplied, codeapi.ErrUnavailable),
		errors.Join(taskapi.ErrPermissionDenied, context.DeadlineExceeded),
		context.Canceled,
	} {
		if retryImmediateRead(err) {
			t.Fatal("unexpected retry", err)
		}
	}
	if !retryImmediateRead(errors.Join(taskapi.ErrUnavailable, context.DeadlineExceeded)) {
		t.Fatal("lost transient task read")
	}
}

func TestCodeSubmissionReviewPreflight(t *testing.T) {
	for _, kind := range []string{"once", "persistent", "denied", "revoked", "drift", "paused"} {
		t.Run(kind, func(t *testing.T) {
			h, v, g, in := submissionFixture(t)
			submitFixture(t, h, "delivery", in)
			advanceSubmission(t, h)
			before := h.r.Snapshot()
			original := before.DeliverySubmissions[0]
			notices := 0
			h.r.host.Attention = func(context.Context, Execution) error { notices++; return nil }
			fault := &submissionBranchFault{reviewGit: g, fail: func(i int) error {
				switch kind {
				case "persistent":
					return codeapi.ErrUnavailable
				case "denied":
					return taskapi.ErrPermissionDenied
				case "revoked":
					grant := h.a.observation()
					grant.Allowed = []taskapi.AuthorityAction{taskapi.ReleaseResponsibility}
					h.r.host.Code.Authority = &revisionAuthority{next: grant}
				case "paused":
					h.r.externallyPaused.Store(true)
				case "drift":
					if i == 2 {
						return codeapi.ErrConflict
					}
				}
				return failFirstBranchRead(i)
			}}
			h.r.host.Code.Repository = fault
			err := h.r.AdvanceCode(t.Context())
			h.r.host.Code.Repository = g
			e := h.r.Snapshot()
			if len(e.CodeReviews) != 1 || e.CodeReviews[0].Request.RequestID != original.ReviewRequestID || !reflect.DeepEqual(e.CodePublications, before.CodePublications) || g.published.Load() != 1 || v.inspects.Load() != 0 {
				t.Fatal(e.View())
			}
			reads := 2
			if kind == "denied" || kind == "paused" {
				reads = 1
			}
			if fault.reads != reads {
				t.Fatalf("reads %d want %d: %v", fault.reads, reads, err)
			}
			if kind == "once" {
				if err != nil || e.CodeReviews[0].State != "saved" || v.creates.Load() != 1 || notices != 0 {
					t.Fatal(err, e.View())
				}
				advanceSubmission(t, h)
				e = h.r.Snapshot()
				if len(e.DeliveryVersions) != 1 || e.DeliveryID != original.ID || e.Delivery.Commit != in.Commit || e.DeliveryVersions[0].Author != original.Author || e.submissionView(original).Owner != "lead" || notices != 0 {
					t.Fatal(e.View())
				}
				return
			}
			if err == nil || e.CodeReviews[0].State != "not_applied" || e.submissionView(original).Owner != "worker" || len(e.DeliveryVersions) != 0 || v.creates.Load() != 0 || notices != 1 {
				t.Fatal(err, e.View(), notices)
			}
			if kind == "revoked" && e.CodeReviews[0].Failure.Reason != "permission_denied" {
				t.Fatal(e.CodeReviews[0].Failure)
			}
			if kind == "persistent" {
				if e.CodeReviews[0].Failure.Reason != "unavailable" || e.CodeReviews[0].Failure.Stage != "review_source" || e.submissionView(original).OperationID != original.ReviewRequestID {
					t.Fatal(e.submissionView(original))
				}
				restartSubmission(t, h)
				for range 3 {
					advanceSubmission(t, h)
				}
				if h.r.Snapshot().CodeReviews[0].State != "not_applied" || v.creates.Load() != 0 || g.published.Load() != 1 || notices != 1 {
					t.Fatal(h.r.Snapshot().View(), notices)
				}
			}
		})
	}
}

// Fail only after a native receipt exists. The pre-write grant must succeed.
type submissionAuthorityFault struct {
	taskapi.Authority
	written  func() bool
	failures int
	calls    int
	onRetry  func() error
}

func (a *submissionAuthorityFault) Observe(ctx context.Context, q taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	if a.written() {
		a.calls++
		if a.calls == 2 && a.onRetry != nil {
			if err := a.onRetry(); err != nil {
				return taskapi.AuthorityObservation{}, err
			}
		}
		if a.calls <= a.failures {
			return taskapi.AuthorityObservation{}, taskapi.ErrUnavailable
		}
	}
	return a.Authority.Observe(ctx, q)
}

func TestCodeSubmissionConfirmedAuthority(t *testing.T) {
	for _, step := range []string{"publication", "review"} {
		for _, mode := range []string{"once", "persistent", "revoked", "scope-denied", "in-flight-denial"} {
			t.Run(step+"/"+mode, func(t *testing.T) {
				h, v, g, in := submissionFixture(t)
				submitFixture(t, h, "delivery", in)
				s := h.r.Snapshot().DeliverySubmissions[0]
				id, action := s.PublicationID, "inspect_publication"
				fault := &submissionAuthorityFault{Authority: h.a, failures: 1, written: func() bool { return g.published.Load() > 0 }}
				if step == "review" {
					advanceSubmission(t, h)
					id, action = s.ReviewRequestID, "inspect_authority"
					fault.written = func() bool { return v.creates.Load() > 0 }
				}
				if mode == "persistent" {
					fault.failures = 10
				}
				notices := 0
				h.r.host.Attention = func(context.Context, Execution) error { notices++; return nil }
				h.r.host.Code.Authority = fault
				if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
					t.Fatal(err)
				}
				before := h.r.Snapshot()
				if before.CodePublications[0].Receipt == nil || step == "review" && before.currentCodeReview() == nil {
					t.Fatal("missing receipt")
				}
				p := automaticProgress(t, h)
				if p.Next.Owner != "service" || p.Next.Action != action || p.Next.OperationID != id || before.View().DeliverySubmissions[0].OperationID != id || notices != 0 || h.r.Admitted() {
					t.Fatal(p.Stage, p.Next, before.View().DeliverySubmissions, notices)
				}
				if step == "review" && mode == "once" {
					for _, change := range []func(*Execution){
						func(e *Execution) { e.Paused = true }, func(e *Execution) { e.StopRequested = true },
						func(e *Execution) { e.ControlRevision++ }, func(e *Execution) { e.CodeReviews[0].InspectionControl = 0 },
						func(e *Execution) { e.TechnicalID = "other" }, func(e *Execution) { e.DeliverySubmissions[0].Author.MembershipID = "replacement" },
						func(e *Execution) { e.CodeReviews[0].Snapshot.Head.ID = "drift" }, func(e *Execution) { e.ScopeFailure = &ScopeFailure{} },
						func(e *Execution) { e.RenewalFailure = &RenewalFailure{} }, func(e *Execution) { e.RecoveryFailure = &codeapi.Failure{} },
					} {
						other := cloneExecution(before)
						change(&other)
						if other.reviewCheckID() != "" {
							t.Fatal("unsafe authority recovery")
						}
					}
					h.r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
				}
				switch mode {
				case "once":
					advanceSubmission(t, h)
					e := h.r.Snapshot()
					if e.Phase != "running" || e.Error != "" || e.Delivery != nil || fault.calls != 2 || e.submissionView(s).Failure != nil || notices != 0 {
						t.Fatal(e.View(), fault.calls, notices)
					}
					if step == "publication" {
						advanceSubmission(t, h)
					}
					advanceSubmission(t, h)
					e = h.r.Snapshot()
					if len(e.DeliveryVersions) != 1 || e.DeliveryID != s.ID || e.Delivery.Commit != in.Commit || e.DeliveryVersions[0].Author != s.Author || v.creates.Load() != 1 || notices != 0 {
						t.Fatal(e.View())
					}
				case "revoked", "scope-denied", "in-flight-denial":
					// Denial may come from the authority retry or an independent
					// scope refresh. A later successful read cannot lift it.
					started := time.Now()
					wantCalls := 2
					denyScope := func() { h.r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrPermissionDenied) }
					switch mode {
					case "scope-denied":
						wantCalls = 1
						denyScope()
					case "in-flight-denial":
						fault.onRetry = func() error { denyScope(); return nil }
						if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrConflict) {
							t.Fatal(err)
						}
					case "revoked":
						fault.onRetry = func() error { return taskapi.ErrPermissionDenied }
						if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrPermissionDenied) {
							t.Fatal(err)
						}
					}
					for i := range 2 {
						if i == 1 {
							restartSubmission(t, h)
						}
						_ = h.r.AdvanceCode(t.Context())
						e := h.r.Snapshot()
						next := e.CodeReviewNext(h.r.definition, time.Now())
						progress := automaticProgress(t, h)
						if next == nil || next.Owner != "operator" || next.Action != "reconcile" || next.OperationID != id || len(next.Reasons) != 1 || next.Reasons[0] != "platform_access_denied" || progress.Next.Owner != next.Owner || progress.Next.Action != next.Action || progress.Next.OperationID != id || !hasProgressReason(progress, "platform_access_denied") {
							t.Fatal(next, progress.Next, progress.Reasons)
						}
						if h.r.Admitted() || e.Delivery != nil || e.Phase != "blocked" || fault.calls != wantCalls || (step == "review" && v.creates.Load() != 1) || (step == "publication" && v.creates.Load() != 0) {
							t.Fatal("revocation lost after dispatch or restart", fault.calls, v.creates.Load(), e.Phase)
						}
					}
					t.Logf("denial through restart=%s authority_reads=%d publications=%d reviews=%d", time.Since(started), fault.calls, g.published.Load(), v.creates.Load())
				case "persistent":
					for i := range 3 {
						if i == 1 {
							restartSubmission(t, h)
						}
						if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
							t.Fatal(i, err)
						}
					}
					for range 2 {
						_ = h.r.AdvanceCode(t.Context())
					}
					e := h.r.Snapshot()
					n := e.CodeReviewNext(h.r.definition, time.Now())
					if n == nil || n.Owner != "operator" || n.Action != "reconcile" || n.OperationID != id || e.Delivery != nil || fault.calls != 4 || notices != 0 || e.Phase != "blocked" {
						t.Fatal(n, e.Phase, fault.calls, notices)
					}
				}
				after := h.r.Snapshot()
				if !reflect.DeepEqual(before.CodePublications[0].Receipt, after.CodePublications[0].Receipt) || step == "review" && !reflect.DeepEqual(before.currentCodeReview(), after.currentCodeReview()) || g.published.Load() != 1 || v.inspects.Load() != 0 || v.updates.Load() != 0 || h.started.Load() != 1 {
					t.Fatal("receipt changed or repeated work")
				}
			})
		}
	}
}

func TestCodeSubmissionReviewAuthorityBoundaries(t *testing.T) {
	for _, mode := range []string{"save", "lost", "workspace", "control"} {
		t.Run(mode, func(t *testing.T) {
			// Reserve the injected loss for the original Review inspection.
			// An unrelated heartbeat must not observe it first on slow hosts.
			synctest.Test(t, func(t *testing.T) {
				h, v, g, in := submissionFixture(t)
				submitFixture(t, h, "original", in)
				advanceSubmission(t, h)
				fault := &submissionAuthorityFault{Authority: h.a, failures: 1, written: func() bool { return v.creates.Load() > 0 }}
				h.r.host.Code.Authority = fault
				if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
					t.Fatal(err)
				}
				before := h.r.Snapshot()
				switch mode {
				case "save":
					h.fail = func(e Execution) bool { return e.Error == "" && e.CodeReviews[0].Inspections == 1 }
				case "lost":
					h.a.lost.Store(true)
				case "workspace":
					if err := os.WriteFile(filepath.Join(g.dir, "one.txt"), []byte("changed"), 0600); err != nil {
						t.Fatal(err)
					}
				case "control":
					h.r.host.CheckDeliverySubmission = func(context.Context, Execution) error {
						h.r.mu.Lock()
						defer h.r.mu.Unlock()
						h.r.record.ControlRevision++
						h.r.record.Paused = true
						return nil
					}
				}
				if err := h.r.AdvanceCode(t.Context()); err == nil {
					t.Fatal("recovery bypassed guard")
				}
				if mode == "save" {
					h.fail = nil
					restartSubmission(t, h)
					if e := h.r.Snapshot(); e.CodeReviews[0].Inspections != 1 || e.reviewCheckID() == "" {
						t.Fatal("lost reserved attempt")
					}
					advanceSubmission(t, h)
					if h.r.Snapshot().Phase != "running" {
						t.Fatal("could not resume")
					}
				} else {
					e := h.r.Snapshot()
					if e.reviewCheckID() != "" || e.Phase != "blocked" || h.r.Admitted() {
						t.Fatal(e.View())
					}
				}
				e := h.r.Snapshot()
				if e.Delivery != nil || !reflect.DeepEqual(e.currentCodeReview(), before.currentCodeReview()) || v.inspects.Load() != 0 || v.creates.Load() != 1 || g.published.Load() != 1 {
					t.Fatal("saved review changed")
				}
			})
		})
	}
}

func TestCodeSubmissionDeliveryWorkspaceConflict(t *testing.T) {
	h, v, g, in := submissionFixture(t)
	submitFixture(t, h, "delivery", in)
	advanceSubmission(t, h)
	advanceSubmission(t, h)
	if err := os.WriteFile(filepath.Join(g.dir, "one.txt"), []byte("changed after review"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		err := h.r.AdvanceCode(t.Context())
		e := h.r.Snapshot()
		s := e.submissionViews()[0]
		if i > 0 && err != nil {
			t.Fatal(err)
		}
		if i == 0 && !errors.Is(err, codeapi.ErrConflict) {
			t.Fatal(err)
		}
		if i == 0 {
			bad := cloneExecution(e)
			bad.DeliverySubmissions[0].Proof.Failure.Stage = "future"
			if bad.ValidateFormat() == nil {
				t.Fatal("unknown proof stage accepted")
			}
		}
		if s.State != "blocked" || s.Owner != "operator" || s.Failure == nil || s.Failure.Stage != "delivery_workspace" || h.r.CodeStepBudget(e).Limit != 0 {
			t.Error("expected original workspace block")
		}
	}
	restartSubmission(t, h)
	if err := h.r.Recover(t.Context()); !errors.Is(err, codeapi.ErrConflict) {
		t.Fatal(err)
	}
	if h.r.Snapshot().submissionViews()[0].State != "blocked" {
		t.Fatal("restart lost conflict")
	}
	if err := h.r.Control(t.Context(), "inspect", "reconcile", 0); err == nil {
		t.Fatal("dirty workspace accepted")
	}
	g.git("restore", "one.txt")
	v.mu.Lock()
	original := v.current
	v.current.Target.Branch.Name = "other-target"
	v.mu.Unlock()
	if err := h.r.Control(t.Context(), "inspect", "reconcile", 0); !errors.Is(err, codeapi.ErrConflict) {
		t.Fatal("changed candidate accepted", err)
	}
	if e := h.r.Snapshot(); e.CodeReviews[0].State != "saved" || e.CodePublications[0].State != "published" || e.DeliverySubmissions[0].Proof == nil {
		t.Fatal("lost evidence")
	}
	v.mu.Lock()
	v.current = original
	// The authorized branch may advance while keeping the same candidate.
	v.current.Target.Version.ID = "advanced"
	v.mu.Unlock()
	if err := h.r.Control(t.Context(), "inspect", "reconcile", 0); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Control(t.Context(), "resume", "continue", 0); err != nil {
		t.Fatal(err)
	}
	advanceSubmission(t, h)
	if h.r.Snapshot().DeliveryID != "delivery" || g.published.Load() != 1 || v.creates.Load() != 1 || v.updates.Load() != 0 || v.inspects.Load() != 0 {
		t.Fatal("lost intent or replayed write")
	}
}

func TestCodeSubmissionDeliveryReadBudget(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fail     func(int) error
		attempts int
	}{
		{"temporary", failFirstBranchRead, 1},
		{"persistent", func(int) error { return context.DeadlineExceeded }, 4},
		{"denied", func(int) error { return taskapi.ErrPermissionDenied }, 1},
		{"changed", func(int) error { return codeapi.ErrConflict }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, v, g, in := submissionFixture(t)
			submitFixture(t, h, "delivery", in)
			for range 2 {
				advanceSubmission(t, h)
			}
			probe := &submissionBranchFault{reviewGit: g, fail: tc.fail}
			h.r.host.Code.Repository = probe
			var first time.Time
			for i := 1; i <= tc.attempts; i++ {
				start := time.Now()
				if err := h.r.AdvanceCode(t.Context()); err == nil {
					t.Fatal("expected proof failure")
				}
				e := h.r.Snapshot()
				c := e.DeliverySubmissions[0].Proof
				if c == nil || c.Attempts != i || c.Failure.Stage != "delivery_candidate" || h.r.CodeStepBudget(e).Limit != 0 {
					t.Fatal(c)
				}
				if i == 1 {
					first = c.FirstAt
				}
				if !first.Equal(c.FirstAt) {
					t.Fatal("reset failure window")
				}
				advanceSubmission(t, h)
				if probe.reads != i {
					t.Fatal("early retry")
				}
				if c.RetryAt.IsZero() {
					n := e.CodeReviewNext(h.r.definition, time.Now())
					if i != tc.attempts || n == nil || n.Owner != "operator" || n.OperationID != "delivery" || n.Action != "reconcile" {
						t.Fatal(n)
					}
					break
				}
				if c.RetryAt.Before(start.Add(10 * time.Second << (i - 1))) {
					t.Fatal(c)
				}
				if i == 1 {
					raw, err := os.ReadFile(h.journal)
					var restored Execution
					if err != nil || json.Unmarshal(raw, &restored) != nil || restored.ValidateFormat() != nil || !reflect.DeepEqual(restored.DeliverySubmissions[0].Proof, c) || h.r.CodeStepBudget(restored).Limit != 0 {
						t.Fatal("restart reset retry")
					}
				}
				h.r.mu.Lock()
				check := h.r.record.DeliverySubmissions[0].Proof
				check.RetryAt = time.Now().UTC().Add(-time.Nanosecond)
				h.r.mu.Unlock()
			}
			if tc.name == "temporary" {
				advanceSubmission(t, h)
				if e := h.r.Snapshot(); e.DeliveryID != "delivery" || e.DeliverySubmissions[0].Proof != nil {
					t.Fatal(e.Phase)
				}
			} else if h.r.Snapshot().Phase != "blocked" {
				t.Fatal("did not stop")
			}
			if g.published.Load() != 1 || v.creates.Load() != 1 || v.updates.Load() != 0 {
				t.Fatal("repeated native writes")
			}
		})
	}
}
