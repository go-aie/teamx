package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Independently selected task fixture: no Scion, native submission or lease.
// Inspection proves this exact request and the original exclusive generation.
type codeReviewAuthority struct {
	*preparationAuthority
	mu               sync.Mutex
	review           bool
	saved            map[taskapi.RequestID]taskapi.AuthorityTransition
	writes, reads    atomic.Int32
	lose             taskapi.AuthorityAction
	unknown          bool
	entered, release chan struct{}
}

func (a *codeReviewAuthority) observationLocked() taskapi.AuthorityObservation {
	o := a.preparationAuthority.observation()
	// Ordinary workflow assertions use a stable observation interval. The
	// maintenance race tests explicitly advance the saved DueAt before calling
	// maintenance, rather than racing every CLI revision assertion with a tick.
	o.Maintenance.DueAt = o.ObservedAt.Add(20 * time.Second)
	o.Allowed = []taskapi.AuthorityAction{taskapi.EditCode, taskapi.EnterReview, taskapi.ReleaseResponsibility}
	if a.review {
		o.Allowed = []taskapi.AuthorityAction{taskapi.ResumeEditing, taskapi.MergeReview, taskapi.ReleaseResponsibility}
	}
	return o
}
func (a *codeReviewAuthority) Acquire(ctx context.Context, q taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	a.acquired.Add(1)
	return a.Observe(ctx, taskapi.InspectRequest{})
}
func (a *codeReviewAuthority) Observe(context.Context, taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.observationLocked(), nil
}
func (a *codeReviewAuthority) Maintain(ctx context.Context, q taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	a.maintained.Add(1)
	return a.Observe(ctx, taskapi.InspectRequest{})
}
func (a *codeReviewAuthority) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	if q.Action == taskapi.ReleaseResponsibility {
		return a.preparationAuthority.Transition(ctx, q)
	}
	a.mu.Lock()
	o := a.observationLocked()
	if q.ClaimRef != o.ClaimRef || q.Task != o.Task || !o.Allows(q.Action, time.Now()) || q.Review == nil {
		a.mu.Unlock()
		return o, errors.Join(codeapi.ErrNotApplied, taskapi.ErrOwnershipLost)
	}
	if a.saved == nil {
		a.saved = map[taskapi.RequestID]taskapi.AuthorityTransition{}
	}
	if _, ok := a.saved[q.RequestID]; ok {
		a.mu.Unlock()
		return o, errors.New("native transition replayed")
	}
	a.writes.Add(1)
	a.saved[q.RequestID] = q
	switch q.Action {
	case taskapi.EnterReview:
		a.review = true
	case taskapi.ResumeEditing:
		a.review = false
	case taskapi.ReleaseResponsibility:
		a.ended.Store(true)
	}
	o = a.observationLocked()
	lost := a.lose == q.Action
	entered, release := a.entered, a.release
	a.mu.Unlock()
	if entered != nil {
		close(entered)
		select {
		case <-ctx.Done():
		case <-release:
		}
	}
	if lost {
		return o, codeapi.ErrOutcomeUnknown
	}
	return o, nil
}
func (a *codeReviewAuthority) InspectTransition(_ context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	a.reads.Add(1)
	a.mu.Lock()
	defer a.mu.Unlock()
	old, ok := a.saved[q.RequestID]
	if a.unknown || !ok || !reflect.DeepEqual(old, q) || a.review != (q.Action == taskapi.EnterReview) {
		return taskapi.AuthorityObservation{}, codeapi.ErrOutcomeUnknown
	}
	return a.observationLocked(), nil
}

type independentReviews struct {
	*reviewService
	allowed atomic.Bool
	onRead  func()
}

func (v *independentReviews) Read(ctx context.Context, q codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	o, e := v.reviewService.Read(ctx, q)
	o.MergeAllowed = v.allowed.Load()
	if v.onRead != nil {
		v.onRead()
	}
	return o, e
}
func codeAcceptanceFixture(t *testing.T) (*preparationHarness, *codeReviewAuthority, *independentReviews) {
	t.Helper()
	h, v, _ := reviewFixture(t)
	a := &codeReviewAuthority{preparationAuthority: h.a}
	return h, a, deliverReviewFixture(t, h, v, a)
}
func deliverReviewFixture(t *testing.T, h *preparationHarness, v *reviewService, a taskapi.Authority) *independentReviews {
	t.Helper()
	h.r.mu.Lock()
	h.r.host.Code.Authority = a
	reviews := &independentReviews{reviewService: v}
	reviews.allowed.Store(true)
	h.r.host.Code.Reviews = reviews
	h.r.host.TechnicalReady = func(_ context.Context, e Execution, q TechnicalRequest) (uint64, error) {
		if e.Assignment != h.r.assignment || q.ID == "" {
			t.Error("replaced technical owner")
		}
		return 23, nil
	}
	h.r.mu.Unlock()
	in := reviewPublish(t, h, "one")
	if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Deliver(t.Context(), "delivery-one", reviewDelivery(h)); err != nil {
		t.Fatal(err)
	}
	return reviews
}
func codeReviewer(h *preparationHarness) string {
	l := h.r.Lead()
	return "agent:" + l.AgentID + "/" + l.MembershipID
}
func codeAcceptance(h *preparationHarness, decision string) AcceptanceInput {
	e := h.r.Snapshot()
	s := *e.Delivery.ReviewSnapshot
	return AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: DeliveryDigest(e.Assignment.Task, e.Delivery), Decision: decision, Subject: &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: s, Version: s.Head}, Checks: []AcceptanceCheck{{Commit: s.Head.ID, Description: "independently inspect the exact remote tree", Result: "passed", Source: "independent_execution", Executor: codeReviewer(h), Evidence: []string{"reviewer report of actual independent Git inspection"}, Required: true}}, Summary: "Independent author-version conclusion"}
}
func acceptCodeFixture(t *testing.T, h *preparationHarness, id, decision string) {
	t.Helper()
	if err := h.r.Accept(t.Context(), id, codeReviewer(h), h.r.Snapshot().Revision, codeAcceptance(h, decision)); err != nil {
		t.Fatal(err)
	}
}
func submitCodeFixture(t *testing.T, h *preparationHarness, id, acceptance string) {
	t.Helper()
	if err := h.r.Finish(t.Context(), id, codeReviewer(h), taskapi.Submit, h.r.Snapshot().DeliveryID, acceptance); err != nil {
		t.Fatal(err)
	}
}

func TestCodeAcceptanceAndOriginalResponsibilityRework(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-handoff", true: "after-handoff"}[after], func(t *testing.T) {
			h, a, v := codeAcceptanceFixture(t)
			before := h.r.Snapshot()
			// Reuse the Lead's independent clone across both author versions.
			lead := &preparationGit{t: t, dir: t.TempDir()}
			lead.git("clone", "--no-checkout", h.g.git("remote", "get-url", "origin"), ".")
			verify := func(e Execution, files ...string) {
				t.Helper()
				if e.Delivery.ReviewSnapshot == nil || e.Delivery.ReviewSnapshot.Head.ID != e.Delivery.Commit {
					t.Fatal("review and delivery disagree", e.DeliveryID)
				}
				lead.git("checkout", "--detach", e.Delivery.Commit)
				for _, name := range files {
					if b, err := os.ReadFile(filepath.Join(lead.dir, name+".txt")); err != nil || string(b) != name {
						t.Fatal("independent checkout", e.DeliveryID, name, string(b), err)
					}
				}
			}
			verify(before, "one")
			acceptCodeFixture(t, h, "ready", "ready_for_review")
			if after {
				submitCodeFixture(t, h, "handoff", "ready")
				acceptCodeFixture(t, h, "approved", "accepted")
			}
			acceptance := "ready"
			if after {
				acceptance = "approved"
			}
			revision := h.r.Snapshot().Revision
			input := TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: acceptance, Kind: "rework", Summary: "Add the second change; rerun independent checks"}
			if err := h.r.RequestChanges(t.Context(), "original-rework", codeReviewer(h), revision, input); err != nil {
				t.Fatal(err, h.r.Snapshot().View())
			}
			if err := h.r.RequestChanges(t.Context(), "original-rework", codeReviewer(h), revision, input); err != nil {
				t.Fatal(err)
			}
			rework := h.r.Snapshot()
			if rework.currentAcceptance() != nil || !h.r.Admitted() || h.started.Load() != 2 || rework.TechnicalRequests[0].Seq != 23 || rework.Assignment != before.Assignment || rework.Baseline != before.Baseline || h.a.acquired.Load() != 1 {
				t.Fatal(rework.View())
			}
			in := reviewPublish(t, h, "two")
			if err := h.r.Review(t.Context(), "review-two", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
				t.Fatal(err)
			}
			delivery := reviewDelivery(h)
			delivery.Changes = []string{"one.txt", "two.txt"}
			if err := h.r.DeliverRevision(t.Context(), "delivery-two", "agent:worker/original-membership", h.r.Snapshot().Revision, "delivery-one", delivery); err != nil {
				t.Fatal(err)
			}
			if err := h.r.Finish(t.Context(), "stale-finish", codeReviewer(h), taskapi.Submit, "delivery-two", "ready"); err == nil {
				t.Fatal("old acceptance reused")
			}
			revised := h.r.Snapshot()
			lead.git("fetch", "origin", revised.Delivery.Branch)
			verify(revised, "one", "two")
			if revised.Delivery.Commit == before.Delivery.Commit || revised.Delivery.ReviewSnapshot.Review != before.Delivery.ReviewSnapshot.Review {
				t.Fatal("rework must advance the original review")
			}
			acceptCodeFixture(t, h, "ready-two", "ready_for_review")
			submitCodeFixture(t, h, "handoff-two", "ready-two")
			acceptCodeFixture(t, h, "approved-two", "accepted")
			final := h.r.Snapshot()
			if final.Phase != "awaiting_review" || final.BusinessCompleted() || final.CanArchive() || final.View().DeliveryAccepted || h.r.Admitted() || !final.LocalSettled || final.Baseline != before.Baseline || len(final.DeliveryVersions) != 2 || v.creates.Load() != 1 || v.updates.Load() != 1 || final.CodeReviews[0].Snapshot.Review != final.CodeReviews[1].Snapshot.Review || final.Acceptances[0].Verifier == nil || *final.Acceptances[0].Verifier != h.r.Lead() {
				t.Fatal(final.View())
			}
			want := int32(1)
			if after {
				want = 3
			}
			if a.writes.Load() != want {
				t.Fatal("incorrect transition count", a.writes.Load())
			}
			if err := h.r.Finish(t.Context(), "early-completion", codeReviewer(h), taskapi.CloseCompleted, "delivery-two", "approved-two"); !errors.Is(err, codeapi.ErrUnsupported) {
				t.Fatal(err)
			}
			b, _ := json.Marshal(final.View())
			for _, private := range []string{"private-original-owner", h.g.dir, "account-generation-and-program-fingerprint"} {
				if strings.Contains(string(b), private) {
					t.Fatal("private transition leaked")
				}
			}
		})
	}
}
func TestCodeAcceptanceRejectsWrongEvidenceAndIdentity(t *testing.T) {
	// Evidence and identity refusals share one delivered candidate. The real
	// publication/delivery and restart boundaries have their own tests.
	h, _, _ := codeAcceptanceFixture(t)
	before := h.r.Snapshot()
	for _, mode := range []string{"author", "other-membership", "report-only", "manual-only", "executor", "failed", "pending", "commit", "subject", "token", "result", "accepted-before-handoff", "unverified"} {
		t.Run(mode, func(t *testing.T) {
			t.Cleanup(func() {
				h.r.mu.Lock()
				h.r.record = cloneExecution(before)
				h.r.publishAdmission()
				h.r.mu.Unlock()
			})
			input := codeAcceptance(h, "ready_for_review")
			by := codeReviewer(h)
			switch mode {
			case "author":
				by = "agent:worker/original-membership"
			case "other-membership":
				by += "-other"
			case "report-only":
				input.Checks[0].Source = "author_report"
			case "manual-only":
				input.Checks[0].Source = "manual"
			case "executor":
				input.Checks[0].Executor = "different verifier"
			case "failed":
				input.Checks[0].Result = "failed"
			case "pending":
				input.Checks[0].Result = "pending"
			case "commit":
				input.Checks[0].Commit = h.g.base
			case "subject":
				input.Subject = nil
			case "token":
				input.Subject.Snapshot.Token = "other"
			case "result":
				input.Subject.Stage = codeapi.VerifyResult
			case "accepted-before-handoff":
				input.Decision = "accepted"
			case "unverified":
				h.r.mu.Lock()
				h.r.record.Delivery.Unverified = []string{"required extra check"}
				h.r.mu.Unlock()
				input.DeliveryDigest = DeliveryDigest(h.r.assignment.Task, h.r.Snapshot().Delivery)
			}
			if err := h.r.Accept(t.Context(), "bad", by, h.r.Snapshot().Revision, input); err == nil {
				t.Fatal("invalid conclusion accepted")
			} else if mode == "unverified" {
				var d *Diagnostic
				if !errors.As(err, &d) || d.OperationID != "bad" || d.Outcome != "not_applied" || len(d.MissingIndices) != 1 || d.MissingIndices[0] != 0 {
					t.Fatal("author acceptance lost missing-item diagnostic", err)
				}
			}
			if len(h.r.Snapshot().Acceptances) != 0 {
				t.Fatal("rejection saved a conclusion")
			}
		})
	}
}
func TestCodeAcceptanceRejectsSourceDriftAndNativeGates(t *testing.T) {
	for _, mode := range []string{"source", "head", "token", "target", "closed", "merged", "ownership", "binding", "checks"} {
		t.Run(mode, func(t *testing.T) {
			h, a, v := codeAcceptanceFixture(t)
			acceptCodeFixture(t, h, "ready", "ready_for_review")
			submitCodeFixture(t, h, "handoff", "ready")
			v.mu.Lock()
			switch mode {
			case "source":
				source := h.r.Snapshot().currentCodePublication().Receipt.Head
				source.Version.ID = "external"
				h.r.host.Code.Reviews = &pairedReviews{Reviews: v, source: source}
			case "head":
				v.current.Head.ID = "external"
			case "token":
				v.current.Token = "external"
			case "target":
				v.current.Target.Branch.Name = "unauthorized"
			case "closed":
				v.current.State = codeapi.ReviewClosed
			case "merged":
				v.current.State = codeapi.ReviewMerged
			}
			v.mu.Unlock()
			if mode == "ownership" {
				a.lost.Store(true)
			}
			if mode == "binding" {
				h.r.host.Code.BindingID = "replacement"
			}
			if mode == "checks" {
				v.allowed.Store(false)
			}
			if err := h.r.Accept(t.Context(), "approval", codeReviewer(h), h.r.Snapshot().Revision, codeAcceptance(h, "accepted")); err == nil {
				t.Fatal("changed facts accepted")
			}
			if mode != "checks" && mode != "ownership" && h.r.Snapshot().currentAcceptance() != nil {
				t.Fatal("changed candidate retained old conclusion")
			}
			q := TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "legitimate rework"}
			if mode != "checks" {
				if err := h.r.RequestChanges(t.Context(), "rework", codeReviewer(h), h.r.Snapshot().Revision, q); err == nil {
					t.Fatal("changed owner/review reopened")
				}
			}
			if a.writes.Load() != 1 || h.a.acquired.Load() != 1 || h.r.Admitted() {
				t.Fatal("rejected facts caused write/start")
			}
		})
	}
}
func TestCodeTransitionLostResponseAndRestartInspection(t *testing.T) {
	for _, action := range []taskapi.AuthorityAction{taskapi.EnterReview, taskapi.ResumeEditing} {
		for _, mode := range []string{"response", "save"} {
			t.Run(string(action)+"-"+mode, func(t *testing.T) {
				h, a, _ := codeAcceptanceFixture(t)
				acceptCodeFixture(t, h, "ready", "ready_for_review")
				if action == taskapi.ResumeEditing {
					submitCodeFixture(t, h, "handoff", "ready")
				}
				if mode == "response" {
					a.lose = action
				} else {
					h.r.mu.Lock()
					h.fail = func(e Execution) bool {
						for _, v := range e.CodeTransitions {
							if v.Request.Action == action && v.State == "applied" {
								return true
							}
						}
						return false
					}
					h.r.mu.Unlock()
				}
				id := "lost-transition"
				rev := h.r.Snapshot().Revision
				q := TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "original rework"}
				invoke := func() error {
					if action == taskapi.EnterReview {
						return h.r.Finish(t.Context(), id, codeReviewer(h), taskapi.Submit, "delivery-one", "ready")
					}
					return h.r.RequestChanges(t.Context(), id, codeReviewer(h), rev, q)
				}
				if err := invoke(); err == nil {
					t.Fatal("injected loss absent")
				}
				h.r.mu.Lock()
				h.fail = nil
				h.r.mu.Unlock()
				writes := a.writes.Load()
				if err := invoke(); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal("retry must inspect only", err)
				}
				if a.writes.Load() != writes || h.r.Admitted() {
					t.Fatal("unknown transition replayed")
				}
				if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
				raw, err := os.ReadFile(h.journal)
				if err != nil {
					t.Fatal(err)
				}
				var saved Execution
				if err = json.Unmarshal(raw, &saved); err != nil {
					t.Fatal(err)
				}
				old := h.r
				if err = old.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				h.r, err = newRunner(old.definition, saved, h.f, nil, nil, old.host)
				if err != nil {
					t.Fatal(err)
				}
				if err = h.r.Recover(t.Context()); err != nil {
					t.Fatal(err, h.r.Snapshot().View())
				}
				if a.writes.Load() != writes || a.reads.Load() != 1 || h.started.Load() != 1 || !h.r.Snapshot().Paused || h.r.Snapshot().codeTransitionPending() {
					t.Fatal(h.r.Snapshot().View())
				}
				if err = h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
					t.Fatal(err)
				}
				e := h.r.Snapshot()
				if action == taskapi.EnterReview {
					if e.Phase != "awaiting_review" || h.r.Admitted() || h.started.Load() != 1 {
						t.Fatal(e.View())
					}
				} else {
					if !h.r.Admitted() || h.started.Load() != 2 || e.TechnicalRequests[0].Seq != 23 {
						t.Fatal(e.View())
					}
				}
				if a.writes.Load() != writes || h.a.acquired.Load() != 1 {
					t.Fatal("recovery created new authority")
				}
			})
		}
	}
}
func TestCodeTransitionPauseAndMaintenanceRace(t *testing.T) {
	for _, action := range []taskapi.AuthorityAction{taskapi.EnterReview, taskapi.ResumeEditing} {
		t.Run(string(action), func(t *testing.T) {
			h, a, _ := codeAcceptanceFixture(t)
			acceptCodeFixture(t, h, "ready", "ready_for_review")
			if action == taskapi.ResumeEditing {
				submitCodeFixture(t, h, "handoff", "ready")
			}
			a.entered = make(chan struct{})
			a.release = make(chan struct{})
			result := make(chan error, 1)
			go func() {
				if action == taskapi.EnterReview {
					result <- h.r.Finish(t.Context(), "racing", codeReviewer(h), taskapi.Submit, "delivery-one", "ready")
				} else {
					result <- h.r.RequestChanges(t.Context(), "racing", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "specific rework"})
				}
			}()
			awaitPreparation(t, a.entered)
			before := a.maintained.Load()
			h.r.mu.Lock()
			h.r.record.Authority.Maintenance.DueAt = time.Now()
			h.r.mu.Unlock()
			h.r.maintainCode(t.Context())
			if a.maintained.Load() <= before {
				t.Fatal("transition blocked maintenance")
			}
			if err := h.r.Control(t.Context(), "pause-race", "pause", 0); err != nil {
				t.Fatal(err)
			}
			if err := <-result; err == nil {
				t.Fatal("late transition ignored pause")
			}
			e := h.r.Snapshot()
			if !e.Paused || !e.LocalSettled || h.r.Admitted() || h.started.Load() != 1 || len(e.TechnicalRequests) > 0 && e.TechnicalRequests[0].Seq != 0 {
				t.Fatal(e.View())
			}
		})
	}
}

func TestCodeAcceptanceTargetInputAndOriginalReceipt(t *testing.T) {
	for _, dependent := range []bool{false, true} {
		t.Run(map[bool]string{false: "author-only", true: "target-dependent"}[dependent], func(t *testing.T) {
			h, a, v := codeAcceptanceFixture(t)
			input := codeAcceptance(h, "ready_for_review")
			input.Checks[0].TargetInput = dependent
			revision := h.r.Snapshot().Revision
			if err := h.r.Accept(t.Context(), "ready", codeReviewer(h), revision, input); err != nil {
				t.Fatal(err)
			}
			if err := h.r.Accept(t.Context(), "ready", codeReviewer(h), revision, input); err != nil {
				t.Fatal(err)
			}
			v.mu.Lock()
			v.current.Target.Version.ID = "advanced-target-tip"
			v.mu.Unlock()
			err := h.r.Finish(t.Context(), "handoff", codeReviewer(h), taskapi.Submit, "delivery-one", "ready")
			if dependent {
				if err == nil || a.writes.Load() != 0 || h.r.Snapshot().currentAcceptance() != nil {
					t.Fatal("target-dependent conclusion survived", err)
				}
			} else if err != nil || a.writes.Load() != 1 {
				t.Fatal("author-only check incorrectly pins target tip", err)
			}
		})
	}
}
func TestCodeTransitionUnknownCannotInferFromCurrentGrant(t *testing.T) {
	h, a, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	a.lose = taskapi.EnterReview
	_ = h.r.Finish(t.Context(), "original", codeReviewer(h), taskapi.Submit, "delivery-one", "ready")
	a.mu.Lock()
	a.unknown = true
	a.mu.Unlock()
	if err := h.r.Control(t.Context(), "reconcile", "reconcile", 0); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	if a.writes.Load() != 1 || !h.r.Snapshot().codeTransitionPending() || h.r.Admitted() {
		t.Fatal("current review grant inferred lost request outcome")
	}
	q := TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "cannot bypass unknown"}
	if err := h.r.RequestChanges(t.Context(), "different-id", codeReviewer(h), h.r.Snapshot().Revision, q); err == nil {
		t.Fatal("unknown replaced")
	}
	if err := h.r.Stop(t.Context(), "stop"); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	if a.ended.Load() {
		t.Fatal("unknown transition released original responsibility")
	}
	a.mu.Lock()
	a.unknown = false
	a.mu.Unlock()
	if err := h.r.Stop(t.Context(), "stop"); err != nil {
		t.Fatal(err)
	}
}

func TestCodeTransitionReceiptSurvivesLostAuthorityAndRestart(t *testing.T) {
	for _, action := range []taskapi.AuthorityAction{taskapi.EnterReview, taskapi.ResumeEditing} {
		for _, ended := range []bool{false, true} {
			t.Run(string(action)+"/ended="+strconv.FormatBool(ended), func(t *testing.T) {
				h, a, _ := codeAcceptanceFixture(t)
				t.Cleanup(func() { a.lost.Store(false) })
				acceptCodeFixture(t, h, "ready", "ready_for_review")
				if action == taskapi.ResumeEditing {
					submitCodeFixture(t, h, "handoff", "ready")
				}
				a.lose = action
				id := "original-transition"
				var err error
				if action == taskapi.EnterReview {
					err = h.r.Finish(t.Context(), id, codeReviewer(h), taskapi.Submit, "delivery-one", "ready")
				} else {
					err = h.r.RequestChanges(t.Context(), id, codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "original rework"})
				}
				if !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal("missing original lost response", err)
				}
				if ended {
					a.ended.Store(true)
				} else {
					a.lost.Store(true)
				}
				h.r.mu.Lock()
				h.r.record.PendingID, h.r.record.PendingAction = "original-heartbeat", "maintain"
				h.r.record.RenewalFailure = &RenewalFailure{Stage: "heartbeat", Reason: "ownership_lost", ObservedAt: time.Now().UTC()}
				h.r.mu.Unlock()
				writes := a.writes.Load()
				old := h.r
				crashMergeRunner(old)
				h.r, err = newRunner(old.definition, old.Snapshot(), h.f, nil, nil, old.host)
				if err != nil {
					t.Fatal(err)
				}
				if err = h.r.Recover(t.Context()); !errors.Is(err, taskapi.ErrOwnershipLost) {
					t.Fatal(err)
				}
				e := h.r.Snapshot()
				transition := e.CodeTransitions[len(e.CodeTransitions)-1]
				if transition.State != "applied" || e.codeTransitionPending() || e.PendingID != "" || e.PendingAction != "" || e.RenewalFailure == nil || transition.Failure == nil || transition.Failure.Reason != "ownership_lost" || e.RecoveryFailure == nil || !e.Paused || h.r.Admitted() || a.writes.Load() != writes || a.reads.Load() != 1 || a.acquired.Load() != 1 || h.started.Load() != 1 {
					t.Fatal("historical receipt lost or execution resumed", e.View())
				}
				if action == taskapi.EnterReview && (!e.FinishReceipts[id].Done || e.FinishID != "") {
					t.Fatal("confirmed submit retained uncertain finish", e.View())
				}
				if action == taskapi.ResumeEditing && e.TechnicalRequests[len(e.TechnicalRequests)-1].Seq != 0 {
					t.Fatal("lost owner resumed rework")
				}
			})
		}
	}
}

type transitionLosesAuthority struct{ *codeReviewAuthority }

func (a transitionLosesAuthority) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	o, err := a.codeReviewAuthority.Transition(ctx, q)
	if err != nil {
		return o, err
	}
	a.lost.Store(true)
	return a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, ClaimRef: q.ClaimRef})
}

func TestCodeTransitionConfirmedResultSurvivesLostAuthority(t *testing.T) {
	h, a, _ := codeAcceptanceFixture(t)
	t.Cleanup(func() { a.lost.Store(false) })
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	h.r.mu.Lock()
	h.r.host.Code.Authority = transitionLosesAuthority{a}
	h.r.mu.Unlock()
	err := h.r.Finish(t.Context(), "original", codeReviewer(h), taskapi.Submit, "delivery-one", "ready")
	var diagnostic *Diagnostic
	if !errors.Is(err, taskapi.ErrOwnershipLost) || !errors.As(err, &diagnostic) || diagnostic.Outcome != "applied" {
		t.Fatal("proven transition reported as uncertain", err)
	}
	e := h.r.Snapshot()
	if e.CodeTransitions[0].State != "applied" || !e.FinishReceipts["original"].Done || e.FinishID != "" || e.Phase != "blocked" || h.r.Admitted() || a.writes.Load() != 1 {
		t.Fatal("confirmed result lost or execution admitted", e.View())
	}
}
func TestCodeTransitionPrewriteFailureCanBeSuperseded(t *testing.T) {
	h, a, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	h.r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
	if err := h.r.Finish(t.Context(), "prewrite", codeReviewer(h), taskapi.Submit, "delivery-one", "ready"); err == nil {
		t.Fatal("revoked tool bypassed")
	}
	e := h.r.Snapshot()
	f := e.FinishReceipts["prewrite"]
	if a.writes.Load() != 0 || f.NativeStarted || f.FailureStage == "" || !e.LocalSettled {
		t.Fatal(e.View())
	}
	h.r.host.CheckTechnical = nil
	if err := h.r.RequestChanges(t.Context(), "correct", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "verification", Summary: "additional exact-version verification"}); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Finish(t.Context(), "prewrite", codeReviewer(h), taskapi.Submit, "delivery-one", "ready"); !errors.Is(err, ErrSuperseded) {
		t.Fatal(err)
	}
	if h.started.Load() != 2 || a.writes.Load() != 0 {
		t.Fatal("prewrite supersession replaced responsibility")
	}
}
func TestCodeTechnicalInputCancellationNeverStartsWorker(t *testing.T) {
	h, _, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	entered := make(chan struct{})
	h.r.host.TechnicalReady = func(ctx context.Context, _ Execution, _ TechnicalRequest) (uint64, error) {
		close(entered)
		<-ctx.Done()
		return 23, nil
	}
	result := make(chan error, 1)
	go func() {
		result <- h.r.RequestChanges(t.Context(), "rework", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", AcceptanceID: "ready", Kind: "rework", Summary: "original rework"})
	}()
	awaitPreparation(t, entered)
	if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil {
		t.Fatal("late input success ignored pause")
	}
	if h.started.Load() != 1 || h.r.Admitted() || !h.r.Snapshot().Paused {
		t.Fatal("input callback reopened coding")
	}
}

// Passive legacy task handoff facts must not make the original reviewer lose
// its legal responsibility. Their numeric revision is not a generic token.
type handoffFacts struct {
	taskapi.TaskFacts
	task      taskapi.TaskRef
	handoff   *taskapi.Handoff
	authority *codeReviewAuthority
}

func (f *handoffFacts) ReadScope(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	o, e := f.TaskFacts.ReadScope(ctx, q)
	handoff := f.handoff
	if f.authority != nil {
		f.authority.mu.Lock()
		if !f.authority.review {
			handoff = nil
		}
		f.authority.mu.Unlock()
	}
	for i, t := range o.Tasks {
		if t.Ref == f.task {
			o.Tasks[i].Handoff = handoff
			o.Tasks[i].AwaitingIndependentReview = handoff != nil
		}
	}
	return o, e
}
func TestCodeReviewTaskHandoffFactsRetainOriginalResponsibility(t *testing.T) {
	h, a, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	submitCodeFixture(t, h, "handoff", "ready")
	e := h.r.Snapshot()
	facts := &handoffFacts{authority: a, TaskFacts: h.f, task: e.Assignment.Task, handoff: &taskapi.Handoff{ReviewID: e.Delivery.ReviewID, Head: e.Delivery.Commit}}
	h.r.facts = facts
	acceptCodeFixture(t, h, "approved", "accepted")
	observed, err := facts.ReadScope(t.Context(), taskapi.Scope{Root: h.r.definition.Root})
	if err != nil {
		t.Fatal(err)
	}
	h.r.refreshCodeFacts(t.Context(), observed, nil)
	if h.r.Snapshot().Phase != "awaiting_review" {
		t.Fatal("task handoff blocked code authority")
	}
	if err = h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err = h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = h.r.Control(t.Context(), "continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	facts.handoff.Head = "foreign-head"
	if err = h.r.RequestChanges(t.Context(), "bad", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: e.DeliveryID, AcceptanceID: "approved", Kind: "rework", Summary: "specific change"}); err == nil {
		t.Fatal("foreign handoff accepted")
	}
	facts.handoff.Head = e.Delivery.Commit
	acceptCodeFixture(t, h, "approved-again", "accepted")
	if err = h.r.RequestChanges(t.Context(), "legitimate", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: e.DeliveryID, AcceptanceID: "approved-again", Kind: "rework", Summary: "specific change"}); err != nil {
		t.Fatal(err)
	}
	if !h.r.Admitted() || h.a.acquired.Load() != 1 || h.started.Load() != 2 {
		t.Fatal("task handoff caused replacement authority")
	}
}

func TestCodeAcceptanceCapacityPreservesPreviousConclusions(t *testing.T) {
	h, _, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	h.r.mu.Lock()
	h.r.maintenanceReady.Store(false) // Keep the deliberately oversized fixture out of unrelated maintenance writes.
	h.r.record.Checkpoint.Progress = strings.Repeat("x", 8<<20)
	h.r.mu.Unlock()
	defer func() {
		h.r.mu.Lock()
		h.r.record.Checkpoint.Progress = ""
		h.r.maintenanceReady.Store(true)
		h.r.mu.Unlock()
	}()
	err := h.r.Accept(t.Context(), "over-capacity", codeReviewer(h), h.r.Snapshot().Revision, codeAcceptance(h, "ready_for_review"))
	if !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	if e := h.r.Snapshot(); len(e.Acceptances) != 1 || e.Acceptances[0].ID != "ready" {
		t.Fatal("capacity rejection removed historical conclusion")
	}
}

func TestCodeReviewProgressSeparatesTransitionAndCompletion(t *testing.T) {
	in := taskProgressFixture()
	in.LeadToolReason = ""
	in.Definition.CodePolicy = &CodePolicy{Authorization: CodeAuthorization{MergeEpic: true}}
	e := &in.Executions[1]
	repo := codeapi.RepositoryRef{Provider: "git", Instance: "local", RepositoryID: "code"}
	s := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: "review", Instance: "local", Scope: "reviews", NativeID: "review", Repository: repo}, Head: codeapi.VersionRef{Repository: repo, ID: e.Delivery.Commit}, Token: "opaque", State: codeapi.ReviewOpen}
	e.CodeReviews = []CodeReview{{State: "saved", Snapshot: &s}}
	e.CodeTransitions = []CodeTransition{{State: "applied", Request: taskapi.AuthorityTransition{RequestID: "handoff", Action: taskapi.EnterReview}}}
	e.Phase = "awaiting_review"
	e.LocalSettled = true
	s.ObservedAt = in.Now
	e.CodeReviewObservation = &codeapi.ReviewObservation{Snapshot: s, MergeAllowed: true}
	a := testAcceptance(*e)
	a.Subject = &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: s, Version: s.Head}
	e.Acceptances = []Acceptance{{ID: "accepted", AcceptanceInput: a, Epoch: e.AcceptanceEpoch}}
	p := ProjectProgress(in).Tasks[1]
	if p.Stage != "accepted" || p.Next.Action != "merge" || hasProgressReason(p, "managed_merge_unavailable") {
		t.Fatal(p)
	}
	e.CodeTransitions[0].State = "planned"
	p = ProjectProgress(in).Tasks[1]
	if p.Next.Action != "await_transition" || hasProgressReason(p, "write_outcome_unknown") {
		t.Fatal("planned write mislabeled unknown", p)
	}
	e.CodeTransitions[0].State = "pending"
	p = ProjectProgress(in).Tasks[1]
	if p.Next.Action != "reconcile" || !hasProgressReason(p, "write_outcome_unknown") {
		t.Fatal(p)
	}
}
