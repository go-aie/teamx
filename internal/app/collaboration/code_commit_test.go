package collaboration

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type commitGit struct {
	*reviewGit
	writes, reads int
	changeErrors  []error
}

func (g *commitGit) Changes(_ context.Context, q codeapi.PrepareRequest) (codeapi.Changes, error) {
	if len(g.changeErrors) > 0 {
		err := g.changeErrors[0]
		g.changeErrors = g.changeErrors[1:]
		return codeapi.Changes{}, err
	}
	d := codeapi.Changes{Parent: g.git("rev-parse", "HEAD")}
	if g.git("status", "--porcelain") != "" {
		d.Files = []codeapi.FileChange{{Path: "one.txt", Kind: "M"}}
	}
	data, err := os.ReadFile(filepath.Join(q.Directory, "one.txt"))
	if os.IsNotExist(err) && len(d.Files) == 0 {
		err = nil
	}
	d.Digest = fmt.Sprintf("%x", sha256.Sum256(data))
	return d, err
}
func (g *commitGit) Commit(ctx context.Context, q codeapi.CommitRequest) (string, error) {
	d, err := g.Changes(ctx, q.Preparation)
	if err != nil || d.Digest != q.Changes.Digest {
		return "", codeapi.ErrNotApplied
	}
	g.writes++
	g.git("add", "one.txt")
	g.git("commit", "-m", q.ID)
	return g.git("rev-parse", "HEAD"), nil
}
func (g *commitGit) InspectCommit(_ context.Context, q codeapi.CommitRequest) (string, error) {
	g.reads++
	if g.git("log", "-1", "--format=%s") != q.ID {
		return "", codeapi.ErrOutcomeUnknown
	}
	return g.git("rev-parse", "HEAD"), nil
}

type publicationScopeFault struct {
	taskapi.TaskFacts
	reads    int
	failures int
}

func (f *publicationScopeFault) ReadScope(ctx context.Context, scope taskapi.Scope) (taskapi.Observation, error) {
	f.reads++
	if f.reads <= f.failures {
		return taskapi.Observation{}, taskapi.ErrUnavailable
	}
	return f.TaskFacts.ReadScope(ctx, scope)
}

func TestCodeSubmissionManagedCommit(t *testing.T) {
	for _, scenario := range []string{"prepared", "drift", "lost-save", "pending-before-write", "verification", "rework", "scope-transient", "scope-unavailable"} {
		t.Run(scenario, func(t *testing.T) {
			h, v, repo := reviewFixture(t)
			g := &commitGit{reviewGit: repo}
			r := h.r
			r.mu.Lock()
			r.definition.Version, r.record.Version = CodeDefinitionVersion, reviewedExecutionVersion
			r.definition.ManagedCommit, r.record.ManagedCommit = true, true
			r.host.Code.Repository = g
			r.host.Code.Authority = &codeReviewAuthority{preparationAuthority: h.a}
			independent := &independentReviews{reviewService: v}
			independent.allowed.Store(true)
			r.host.Code.Reviews = independent
			r.host.Code.Closure.SafeTaskCompletion = true
			r.host.TechnicalReady = func(context.Context, Execution, TechnicalRequest) (uint64, error) { return 23, nil }
			r.mu.Unlock()
			write := func(text string) {
				if err := os.WriteFile(filepath.Join(g.dir, "one.txt"), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			input := func() DeliverySubmissionInput {
				delta, err := h.r.WorkspaceChanges(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				in := DeliverySubmissionInput{CheckedDigest: delta.Digest, Changes: []string{"update"}, VerificationRefs: []string{"check"}, AuthorChecks: []taskapi.AuthorCheck{{Description: "check", Required: true, Result: "passed", Evidence: []string{"ok"}}}}
				if len(delta.Files) > 0 {
					in.Paths = []string{"one.txt"}
					in.Message = "update one"
				}
				in.Review.Title, in.Review.Body = "One", "Checked one"
				return in
			}
			if scenario == "prepared" {
				in := input()
				in.Changes = nil
				rev := r.Snapshot().Revision
				if err := r.SubmitDelivery(t.Context(), "ordinary", r.Worker(), rev, in); err == nil {
					t.Fatal("ordinary first delivery without changes")
				}
				r.host.Code.PreparedIntegration = true
				missing := in
				missing.AuthorChecks = nil
				if err := r.SubmitDelivery(t.Context(), "missing", r.Worker(), rev, missing); err == nil {
					t.Fatal("missing checks")
				}
				pending := in
				pending.Unverified = []string{"Waiting for the release label"}
				var diagnostic *Diagnostic
				err := r.SubmitDelivery(t.Context(), "pending", r.Worker(), rev, pending)
				if !errors.As(err, &diagnostic) || diagnostic.Field != "delivery.unverified" || diagnostic.Outcome != "not_applied" || !strings.Contains(diagnostic.Hint, "collaboration question") || len(r.Snapshot().DeliverySubmissions) != 0 {
					t.Fatal("unresolved prepared integration", err)
				}
				submitFixture(t, h, "delivery", in)
				advanceSubmission(t, h)
				e := r.Snapshot()
				if e.CodePublications[0].Receipt.PreparedFrom != e.CodePreparation.Request.RequestID {
					t.Fatal("lost preparation")
				}
				ordinary := r.host
				services := *r.host.Code
				services.PreparedIntegration = false
				ordinary.Code = &services
				if _, err := newRunner(r.definition, e, r.facts, nil, nil, ordinary); !errors.Is(err, codeapi.ErrConflict) {
					t.Fatal("prepared candidate without frozen permission", err)
				}
				v.lost = true
				if err := r.AdvanceCode(t.Context()); err == nil || v.creates.Load() != 1 {
					t.Fatal("lost review", err)
				}
				restartSubmission(t, h)
				if err := h.r.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if err := h.r.Control(t.Context(), "resume", "continue", 0); err != nil {
					t.Fatal(err)
				}
				advanceSubmission(t, h)
				e = h.r.Snapshot()
				if e.Delivery == nil || e.Delivery.Commit != g.base || g.writes != 0 || g.published.Load() != 0 || v.creates.Load() != 1 || v.inspects.Load() == 0 {
					t.Fatal(e.View())
				}
				return
			}
			write("one")
			if scenario == "verification" {
				g.changeErrors = []error{codeapi.ErrConflict, codeapi.ErrUnavailable, codeapi.ErrUnavailable, codeapi.ErrUnavailable}
				if _, err := r.WorkspaceChanges(t.Context()); !errors.Is(err, codeapi.ErrConflict) || len(g.changeErrors) != 3 {
					t.Fatal("retried a conflicting workspace", err)
				}
				if _, err := r.WorkspaceChanges(t.Context()); !errors.Is(err, codeapi.ErrUnavailable) || len(g.changeErrors) != 1 {
					t.Fatal("expected one retry for an unavailable workspace", err)
				}
				// The remaining transient failure must recover before submission.
			}
			in := input()
			rev := r.Snapshot().Revision
			if err := r.PublishCommit(t.Context(), "bypass", r.Worker(), rev, g.base); err == nil {
				t.Fatal("manual publish admitted")
			}
			if scenario == "drift" {
				write("changed")
				if err := r.SubmitDelivery(t.Context(), "delivery", r.Worker(), rev, in); err == nil {
					t.Fatal("stale checks accepted")
				}
				write("one")
				bad := in
				bad.Paths = []string{"../one.txt"}
				if err := r.SubmitDelivery(t.Context(), "delivery", r.Worker(), rev, bad); err == nil {
					t.Fatal("wrong scope accepted")
				}
			}
			submitFixture(t, h, "delivery", in)
			if r.Admitted() || g.writes != 0 {
				t.Fatal("early commit or coding remained open")
			}
			if scenario == "drift" {
				write("changed")
				if err := r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrNotApplied) || g.writes != 0 || r.Snapshot().HasActiveDeliverySubmission() {
					t.Fatal("drift advanced", err)
				}
				return
			}
			if scenario == "lost-save" || scenario == "pending-before-write" {
				h.fail = func(e Execution) bool { return e.DeliverySubmissions[0].Managed.State == "committed" }
				if scenario == "pending-before-write" {
					r.mu.Lock()
					r.record.DeliverySubmissions[0].Managed.State = "pending"
					err := r.save()
					r.mu.Unlock()
					if err != nil {
						t.Fatal(err)
					}
				} else if err := r.AdvanceCode(t.Context()); err == nil || g.writes != 1 {
					t.Fatal("missing injected crash", err)
				}
				h.fail = nil
				restartSubmission(t, h)
				r = h.r
				err := r.Recover(t.Context())
				if scenario == "pending-before-write" {
					if !errors.Is(err, codeapi.ErrOutcomeUnknown) || g.writes != 0 || g.reads != 1 || g.published.Load() != 0 || r.Snapshot().CanArchive() {
						t.Fatal(err)
					}
					return
				}
				if err != nil || g.reads != 1 {
					t.Fatal("inspect", err, g.reads)
				}
				if err = r.Control(t.Context(), "continue", "continue", 0); err != nil {
					t.Fatal(err)
				}
			} else {
				advanceSubmission(t, h)
			}
			if err := r.SubmitDelivery(t.Context(), "delivery", r.Worker(), rev, in); err != nil {
				t.Fatal("response loss", err)
			}
			changed := in
			changed.Message = "another"
			if err := r.SubmitDelivery(t.Context(), "delivery", r.Worker(), rev, changed); err == nil {
				t.Fatal("changed message accepted")
			}
			var fault *publicationScopeFault
			if scenario == "scope-transient" || scenario == "scope-unavailable" {
				fault = &publicationScopeFault{TaskFacts: r.facts, failures: 1}
				r.facts = fault
				if scenario == "scope-unavailable" {
					fault.failures = 3
					err := r.AdvanceCode(t.Context())
					e := r.Snapshot()
					if err == nil || fault.reads != 2 || len(e.CodePublications) != 1 || e.submissionViews()[0].State != "not_applied" {
						t.Fatal("expected bounded rejection", err, fault.reads)
					}
					p := e.CodePublications[0]
					if p.State != "not_applied" || p.Failure == nil || p.Failure.Stage != "publication_scope" || p.Failure.Reason != "unavailable" {
						t.Fatal(p.State, p.Failure)
					}
					advanceSubmission(t, h)
					if g.writes != 1 || g.published.Load() != 0 || v.creates.Load() != 0 || len(r.Snapshot().CodePublications) != 1 || !r.Admitted() {
						t.Fatal("replayed rejected publication or lost worker ownership")
					}
					r.facts = fault.TaskFacts
					submitFixture(t, h, "retry", input())
					tampered := r.Snapshot()
					tampered.CodePublications[0].State = "unknown"
					if tampered.validateSubmissions() == nil {
						t.Fatal("accepted a fresh publication without a definitive refusal")
					}
					restartSubmission(t, h)
					r = h.r
					if err := r.Control(t.Context(), "continue", "continue", 0); err != nil {
						t.Fatal(err)
					}
					for range 3 {
						advanceSubmission(t, h)
					}
					after := r.Snapshot()
					if after.DeliveryID != "retry" || after.Delivery.Commit != p.Request.ExpectedHead.ID || g.writes != 1 || g.published.Load() != 1 || v.creates.Load() != 1 || len(after.CodePublications) != 2 || after.CodePublications[0].State != "not_applied" || after.CodePublications[1].Request.RequestID == p.Request.RequestID {
						t.Fatal("failed to publish original commit under fresh intent")
					}
					return
				}
			}
			for range 3 {
				advanceSubmission(t, h)
			}
			e := r.Snapshot()
			s := e.DeliverySubmissions[0]
			if g.writes != 1 || g.published.Load() != 1 || s.Input.Commit != "" || s.Input.AuthorChecks[0].Commit != "" || e.Delivery == nil || e.Delivery.Commit != g.git("rev-parse", "HEAD") || e.Delivery.Commit != s.Managed.Result || e.Delivery.AuthorChecks[0].Commit != e.Delivery.Commit || !s.MatchesDeliveryVersion(e.DeliveryVersions[0]) {
				t.Fatal("report or receipt mismatch", e.Phase)
			}
			if fault != nil {
				if fault.reads < 2 || len(e.CodePublications) != 1 || v.creates.Load() != 1 {
					t.Fatal("original delivery did not recover exactly once")
				}
				return
			}
			if scenario == "lost-save" {
				return
			}
			acceptCodeFixture(t, h, "ready", "ready_for_review")
			if err := r.RequestChanges(t.Context(), "technical", codeReviewer(h), r.Snapshot().Revision, TechnicalInput{DeliveryID: e.DeliveryID, AcceptanceID: "ready", Kind: scenario, Summary: "check again"}); err != nil {
				t.Fatal("changes", err)
			}
			next := input()

			next.Changes = []string{}
			want := 1
			if scenario == "verification" {
				rev := r.Snapshot().Revision
				var diagnostic *Diagnostic
				err := r.SubmitDelivery(t.Context(), "technical", r.Worker(), rev, next)
				if !errors.As(err, &diagnostic) || diagnostic.Reason != "technical_request_id_reused" || diagnostic.Outcome != "not_applied" {
					t.Fatal("technical request reused as submission", err)
				}
				err = r.SubmitDelivery(t.Context(), e.DeliveryID, r.Worker(), rev, next)
				if !errors.As(err, &diagnostic) || diagnostic.Reason != "delivery_id_reused" || diagnostic.Outcome != "not_applied" || diagnostic.OperationID != e.DeliveryID || r.Snapshot().Revision != rev {
					t.Fatal("earlier delivery reused as revision", err)
				}
				if err := r.SubmitDelivery(t.Context(), s.ID, r.Worker(), s.Revision, s.Input); err != nil {
					t.Fatal("earlier delivery replay", err)
				}
				missing := next
				missing.Review.Title, missing.Review.Body = "", ""
				err = r.SubmitDelivery(t.Context(), "replacement", r.Worker(), rev, missing)
				if !errors.As(err, &diagnostic) || diagnostic.Reason != "review_text_invalid" || diagnostic.Outcome != "not_applied" || r.Snapshot().Revision != rev {
					t.Fatal("missing review text", err)
				}
			}
			if scenario == "rework" {
				if err := r.SubmitDelivery(t.Context(), "noop", r.Worker(), r.Snapshot().Revision, next); err == nil {
					t.Fatal("empty rework")
				}
				write("updated")
				next = input()

				want++
			}
			submitFixture(t, h, "replacement", next)
			for range want * 2 {
				advanceSubmission(t, h)
			}
			after := r.Snapshot()
			if len(after.CodePublications) != want || g.writes != want || int(g.published.Load()) != want || after.DeliveryID != "replacement" || after.DeliveryVersions[1].Supersedes != e.DeliveryID || (after.Delivery.Commit == e.Delivery.Commit) != (want == 1) {
				t.Fatal("wrong replacement", after.Phase, g.writes, g.published.Load())
			}
		})
	}
}
