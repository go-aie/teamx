package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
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

type completionAuthority struct {
	taskapi.Authority
	h                          *preparationHarness
	mu                         sync.Mutex
	saved                      *taskapi.CompletionRequest
	completed, reopened, taken atomic.Bool
	writes, reads              atomic.Int32
	lose, unknown              bool
	bad                        func(*taskapi.CompletionObservation)
	entered                    chan struct{}
}

func (a *completionAuthority) observation(q taskapi.CompletionRequest) taskapi.CompletionObservation {
	return taskapi.CompletionObservation{RequestID: q.RequestID, Task: q.Task, MergeRequestID: q.Merge.RequestID, Fact: taskapi.Task{Ref: q.Task, Kind: "code", State: taskapi.Completed}, ObservedAt: time.Now().UTC()}
}
func (a *completionAuthority) Complete(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.writes.Add(1)
	var durable Execution
	b, err := os.ReadFile(a.h.journal)
	if err != nil || json.Unmarshal(b, &durable) != nil || durable.CodeCompletion == nil || durable.CodeCompletion.State != "pending" || !durable.FinishReceipts[string(q.RequestID)].NativeStarted {
		a.h.g.t.Error("write before saved finish intent")
	}
	if a.saved != nil {
		a.h.g.t.Error("completion replayed")
	}
	if q.ClaimRef != "private-original-owner" || q.Merge.State != codeapi.MergeApplied || q.Merge.Result == nil || q.Task != a.h.r.assignment.Task {
		return taskapi.CompletionObservation{}, codeapi.ErrConflict
	}
	if a.reopened.Load() || a.taken.Load() {
		return taskapi.CompletionObservation{}, errors.Join(codeapi.ErrNotApplied, taskapi.ErrOwnershipLost)
	}
	a.saved = &q
	a.completed.Store(true)
	a.h.a.ended.Store(true)
	if a.entered != nil {
		close(a.entered)
		<-ctx.Done()
		return taskapi.CompletionObservation{}, ctx.Err()
	}
	if a.lose {
		return taskapi.CompletionObservation{}, codeapi.ErrOutcomeUnknown
	}
	o := a.observation(q)
	if a.bad != nil {
		a.bad(&o)
	}
	return o, nil
}
func (a *completionAuthority) InspectCompletion(_ context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	a.reads.Add(1)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.unknown || a.saved == nil || !reflect.DeepEqual(*a.saved, q) || a.reopened.Load() || a.taken.Load() {
		return taskapi.CompletionObservation{}, codeapi.ErrOutcomeUnknown
	}
	return a.observation(q), nil
}

type completionFacts struct {
	*preparationFacts
	a *completionAuthority
}

func (f *completionFacts) ReadScope(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	o, err := f.preparationFacts.ReadScope(ctx, q)
	if f.a.completed.Load() {
		for i := range o.Tasks {
			if o.Tasks[i].Ref == f.a.h.r.assignment.Task {
				o.Tasks[i].State = taskapi.Completed
			}
		}
	}
	if f.a.reopened.Load() {
		for i := range o.Tasks {
			if o.Tasks[i].Ref == f.a.h.r.assignment.Task {
				o.Tasks[i].State = taskapi.Open
			}
		}
	}
	return o, err
}
func completionFixture(t *testing.T) (*preparationHarness, *mergeReviews, *completionAuthority) {
	t.Helper()
	h, v, in := mergeFixture(t)
	if err := runMerge(t, h, in); err != nil {
		t.Fatal(err)
	}
	h.r.mu.Lock()
	a := &completionAuthority{Authority: h.r.host.Code.Authority, h: h}
	h.r.host.Code.Authority = a
	h.r.host.Code.Closure.SafeTaskCompletion = true
	h.r.facts = &completionFacts{h.f, a}
	h.r.mu.Unlock()
	return h, v, a
}
func resultAcceptance(t *testing.T, h *preparationHarness) AcceptanceInput {
	t.Helper()
	e := h.r.Snapshot()
	a := codeAcceptance(h, "accepted")
	a.Subject = e.resultSubject()
	a.Checks[0].Commit = a.Subject.Version.ID
	// Actual independent result tree check, separate from the author's clone.
	dir := filepath.Join(t.TempDir(), "result-verifier")
	for _, args := range [][]string{{"clone", h.g.git("remote", "get-url", "origin"), dir}, {"-C", dir, "checkout", "--detach", a.Subject.Version.ID}} {
		if b, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatal(string(b), err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "one.txt"))
	if err != nil || string(b) != "one" {
		t.Fatal(string(b), err)
	}
	a.Checks[0].Evidence = []string{"independent clone checked exact merged tree one.txt=one"}
	return a
}
func acceptResult(t *testing.T, h *preparationHarness) {
	t.Helper()
	if err := h.r.Accept(t.Context(), "result-accepted", codeReviewer(h), h.r.Snapshot().Revision, resultAcceptance(t, h)); err != nil {
		t.Fatal(err)
	}
}
func finishResult(h *preparationHarness) error {
	return h.r.Finish(context.Background(), "complete-one", codeReviewer(h), taskapi.CloseCompleted, h.r.Snapshot().DeliveryID, "result-accepted")
}
func completionRestart(t *testing.T, h *preparationHarness) {
	t.Helper()
	b, err := os.ReadFile(h.journal)
	var saved Execution
	if err != nil || json.Unmarshal(b, &saved) != nil {
		t.Fatal(err)
	}
	old := h.r
	crashMergeRunner(old)
	old.host.Code.Facts = old.facts
	old.host.Code.ManagedWrites = true
	h.r, err = NewRunner(old.definition, saved, old.facts, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
}
func TestCodeCompletionSeparateFactsAndDependencyRelease(t *testing.T) {
	h, v, a := completionFixture(t)
	before := h.r.Snapshot()
	a.completed.Store(true)
	h.a.ended.Store(true) // formal source may complete on land
	scope, _ := h.r.facts.ReadScope(t.Context(), taskapi.Scope{})
	child := taskapi.Task{Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &before.Assignment.Task, State: taskapi.Completed}}}
	if _, err := DependencyVersions(h.r.definition, child, scope, []Execution{before}); err == nil {
		t.Fatal("early native completion unlocked dependencies")
	}
	if err := finishResult(h); err == nil || a.writes.Load() != 0 {
		t.Fatal("author acceptance closed task", err)
	}
	acceptResult(t, h)
	if err := finishResult(h); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if !e.BusinessCompleted() || !e.CanArchive() || !e.FinishReceipts["complete-one"].Done || e.CodeCompletion.Receipt == nil || v.writes.Load() != 1 || a.writes.Load() != 1 || h.started.Load() != 1 || h.a.acquired.Load() != 1 {
		t.Fatal(e.View())
	}
	if len(e.Acceptances) != len(before.Acceptances)+1 || e.Acceptances[len(e.Acceptances)-2].Subject.Stage != codeapi.VerifyAuthor || e.Acceptances[len(e.Acceptances)-1].Subject.Stage != codeapi.VerifyResult || e.Baseline != before.Baseline {
		t.Fatal("overwrote author history")
	}
	if err := finishResult(h); err != nil || a.writes.Load() != 1 {
		t.Fatal("finish replayed", err)
	}
	deps, err := CompletedCodeDependencies(h.r.definition, child, scope, []Execution{e})
	if err != nil || len(deps) != 1 || deps[0].Delivery.Commit != e.Delivery.Commit || deps[0].Result != *e.CodeMerges[0].Receipt.Result {
		t.Fatal(deps, err)
	}
	for _, mutate := range []func(*Execution){func(e *Execution) { e.LocalSettled = false }, func(e *Execution) { e.Phase = "awaiting_review" }, func(e *Execution) { e.CodeCompletion.State = "pending" }, func(e *Execution) { e.Acceptances[len(e.Acceptances)-1].Decision = "needs_verification" }} {
		bad := cloneExecution(e)
		mutate(&bad)
		if _, err := DependencyVersions(h.r.definition, child, scope, []Execution{bad}); err == nil {
			t.Fatal("incomplete predecessor released dependency")
		}
	}
	b, _ := json.Marshal(e.View())
	for _, secret := range []string{"private-original-owner", h.g.dir, h.r.host.Code.BindingID} {
		if strings.Contains(string(b), secret) {
			t.Fatal("private completion leaked")
		}
	}
}
func TestCodeResultMissingResolutionDiagnostic(t *testing.T) {
	h, _, _ := completionFixture(t)
	h.r.mu.Lock()
	h.r.record.Delivery.Unverified = []string{"required result verification"}
	h.r.mu.Unlock()
	in := resultAcceptance(t, h)
	before := h.r.Snapshot()
	err := h.r.Accept(t.Context(), "result-missing-resolution", codeReviewer(h), before.Revision, in)
	var d *Diagnostic
	if !errors.Is(err, taskapi.ErrConflict) || !errors.As(err, &d) || d.OperationID != "result-missing-resolution" || d.Reason != ReasonAcceptanceChecks || d.Outcome != "not_applied" || !reflect.DeepEqual(d.MissingIndices, []int{0}) {
		t.Fatal("result acceptance lost original operation or missing position", err)
	}
	after := h.r.Snapshot()
	if after.Revision != before.Revision || len(after.Acceptances) != len(before.Acceptances) || after.FinishID != before.FinishID {
		t.Fatal("missing resolution changed result acceptance", after)
	}
}

func TestCodeResultAcceptanceRejectsWrongOrFailedEvidence(t *testing.T) {
	h, _, a := completionFixture(t)
	good := resultAcceptance(t, h)
	for _, kind := range []string{"author-commit", "wrong-result", "wrong-merge", "wrong-snapshot", "self", "pending", "failed", "missing-independent", "optional-only", "unverified"} {
		t.Run(kind, func(t *testing.T) {
			b, _ := json.Marshal(good)
			var in AcceptanceInput
			_ = json.Unmarshal(b, &in)
			by := codeReviewer(h)
			switch kind {
			case "author-commit":
				in.Checks[0].Commit = h.r.Snapshot().Delivery.Commit
			case "wrong-result":
				in.Subject.Version.ID = "wrong"
			case "wrong-merge":
				in.Subject.MergeRequestID = "another"
			case "wrong-snapshot":
				in.Subject.Snapshot.Token = "new-token"
			case "self":
				by = "agent:" + h.r.Worker().AgentID + "/" + h.r.Worker().MembershipID
			case "pending":
				in.Checks[0].Result = "pending"
			case "failed":
				in.Checks[0].Result = "failed"
			case "missing-independent":
				in.Checks[0].Source = "author_report"
			case "optional-only":
				in.Checks[0].Required = false
			case "unverified":
				in.Resolutions = []AcceptanceResolution{{Index: 0, Original: "invented"}}
			}
			if err := h.r.Accept(t.Context(), "bad-"+kind, by, h.r.Snapshot().Revision, in); err == nil {
				t.Fatal("bad result accepted")
			} else if kind == "optional-only" {
				var d *Diagnostic
				if !errors.As(err, &d) || d.Field != "acceptance.checks[0].required" || d.Outcome != "not_applied" || !strings.Contains(d.Hint, "required=true") {
					t.Fatal("missing required flag misdiagnosed", err)
				}
			}
		})
	}
	if err := finishResult(h); err == nil || a.writes.Load() != 0 {
		t.Fatal("invalid conclusion finished task")
	}
	good.Decision = "needs_verification"
	good.Checks[0].Result = "failed"
	if err := h.r.Accept(t.Context(), "failed-report", codeReviewer(h), h.r.Snapshot().Revision, good); err != nil {
		t.Fatal(err)
	}
	if err := finishResult(h); err == nil {
		t.Fatal("failed result finished")
	}
	acceptResult(t, h)
}

// Restore the applied merge before result acceptance. Each case still checks
// the merged tree independently and owns its Git fetches and durable journal.
func restoredCompletionFixture(t *testing.T, seed *preparationHarness, merged *mergeReviews) (*preparationHarness, *mergeReviews, *completionAuthority) {
	t.Helper()
	dir := t.TempDir()
	if b, err := exec.Command("git", "clone", seed.g.git("remote", "get-url", "origin"), dir).CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	g := &preparationGit{t: t, ref: seed.g.ref, dir: dir}
	d, e := seed.r.definition, seed.r.Snapshot()
	h := &preparationHarness{g: g, a: &preparationAuthority{task: e.Assignment.Task}, f: &preparationFacts{d: d}, journal: filepath.Join(t.TempDir(), "execution.json")}
	a := &completionAuthority{Authority: &codeReviewAuthority{preparationAuthority: h.a, review: true}, h: h}
	facts := &completionFacts{h.f, a}
	v := &mergeReviews{git: g, saved: maps.Clone(merged.saved), independentReviews: &independentReviews{reviewService: &reviewService{current: merged.current}}}
	code := *seed.r.host.Code
	code.Directory, code.Authority, code.Facts, code.Reviews = dir, a, facts, v
	code.Repository = &mergeRepository{Repository: &reviewGit{preparationGit: g}, git: g}
	code.Merges, code.ManagedWrites = &MergeCoordinator{}, true
	host := h.recoveryHost(t, &code)
	if err := h.save(e); err != nil {
		t.Fatal(err)
	}
	var err error
	h.r, err = NewRunner(d, e, facts, nil, nil, host)
	if err != nil {
		t.Fatal(err)
	}
	h.cleanup(t)
	return h, v, a
}

func TestCodeCompletionUnknownReadOnlyRestartAndCleanup(t *testing.T) {
	seed, merged, _ := completionFixture(t)
	if merged.writes.Load() != 1 || seed.a.acquired.Load() != 1 {
		t.Fatal("expected one merge and one acquisition")
	}
	for _, kind := range []string{"lost-response", "lost-save", "intent-save", "cleanup", "wrong-receipt", "reopen", "takeover", "unsupported"} {
		t.Run(kind, func(t *testing.T) {
			h, v, a := restoredCompletionFixture(t, seed, merged)
			acceptResult(t, h)
			switch kind {
			case "lost-response":
				a.lose = true
			case "lost-save":
				h.fail = func(e Execution) bool { return e.CodeCompletion != nil && e.CodeCompletion.State == "applied" }
			case "intent-save":
				h.fail = func(e Execution) bool { return e.CodeCompletion != nil && e.CodeCompletion.State == "pending" }
			case "cleanup":
				h.r.host.CloseWork = func(context.Context, bool) error { return errors.New("cleanup failed") }
			case "wrong-receipt":
				a.bad = func(o *taskapi.CompletionObservation) { o.MergeRequestID = "other" }
			case "reopen":
				a.reopened.Store(true)
			case "takeover":
				a.taken.Store(true)
			case "unsupported":
				h.r.host.Code.Closure.SafeTaskCompletion = false
			}
			if err := finishResult(h); err == nil {
				t.Fatal("incomplete finish reported done")
			}
			if e := h.r.Snapshot(); e.BusinessCompleted() || e.CanArchive() {
				t.Fatal("premature completion")
			}
			writes := a.writes.Load()
			wantWrites := int32(1)
			if kind == "intent-save" || kind == "unsupported" {
				wantWrites = 0
			}
			if writes != wantWrites {
				t.Fatalf("completion writes = %d, want %d", writes, wantWrites)
			}
			_ = finishResult(h)
			if a.writes.Load() != writes || v.writes.Load() != 0 || h.a.acquired.Load() != 0 {
				t.Fatal("replayed a remote write")
			}
			h.r.mu.Lock()
			h.fail = nil
			h.r.mu.Unlock()
			if kind == "lost-response" || kind == "lost-save" || kind == "cleanup" || kind == "wrong-receipt" {
				h.r.host.CloseWork = nil
				completionRestart(t, h)
				if err := h.r.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				e := h.r.Snapshot()
				if !e.BusinessCompleted() || !e.CanArchive() || !e.Paused || a.writes.Load() != writes || v.writes.Load() != 0 || h.a.acquired.Load() != 0 {
					t.Fatal(e.View())
				}
			}
		})
	}
}
func TestCodeCompletionPauseCancelsAndPreservesUnknown(t *testing.T) {
	h, v, a := completionFixture(t)
	acceptResult(t, h)
	a.entered = make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- finishResult(h) }()
	awaitPreparation(t, a.entered)
	if err := h.r.Control(t.Context(), "pause-complete", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("cancelled write reported done")
	}
	if err := h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !h.r.Snapshot().Paused || a.writes.Load() != 1 || v.writes.Load() != 1 || h.started.Load() != 1 {
		t.Fatal(h.r.Snapshot().View())
	}
}
func TestCodeFinalAuthorizationFrozenAndScoped(t *testing.T) {
	h, v, in := mergeFixture(t)
	h.r.definition.CodePolicy.Authorization.MergeFinal = false
	original := *h.r.definition.CodePolicy
	if err := runMerge(t, h, in); err == nil || v.writes.Load() != 0 {
		t.Fatal("unauthorized final merge")
	}
	p := h.r.definition.CodePolicy
	revision := h.r.Snapshot().Revision
	if err := h.r.AuthorizeFinalMerge(t.Context(), "final-grant", codeReviewer(h), revision, p.Authorization.Source, 9); err == nil {
		t.Fatal("lead self authorized")
	}
	if err := h.r.AuthorizeFinalMerge(t.Context(), "final-grant", p.Authorization.HumanID, revision, p.Authorization.Source, 9); err != nil {
		t.Fatal(err)
	}
	if err := h.r.AuthorizeFinalMerge(t.Context(), "final-grant", p.Authorization.HumanID, revision, p.Authorization.Source, 9); err != nil {
		t.Fatal("same receipt failed", err)
	}
	if *p != original {
		t.Fatal("mutated Definition")
	}
	if err := runMerge(t, h, in); err != nil {
		t.Fatal(err)
	}
}

// A failed merge inspection must cancel and join the concurrent scope read
// before a retry can begin or the account can be released.
type blockedResultReads struct {
	taskapi.TaskFacts
	codeapi.Reviews
	started, stopped chan struct{}
}

func (b *blockedResultReads) ReadScope(ctx context.Context, _ taskapi.Scope) (taskapi.Observation, error) {
	close(b.started)
	<-ctx.Done()
	close(b.stopped)
	return taskapi.Observation{}, ctx.Err()
}

func (b *blockedResultReads) InspectMerge(ctx context.Context, _ codeapi.MergeRequest) (codeapi.MergeResult, error) {
	select {
	case <-b.started:
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	case <-ctx.Done():
		return codeapi.MergeResult{}, ctx.Err()
	}
}

func TestCodeCompletionPreflightRetryAndExternalReopen(t *testing.T) {
	h, v, a := completionFixture(t)
	acceptResult(t, h)
	h.r.host.CheckRecovery = func(context.Context) error { return taskapi.ErrPermissionDenied }
	if err := finishResult(h); err == nil || a.writes.Load() != 0 {
		t.Fatal("revoked tool permitted completion", err)
	}
	f := h.r.Snapshot().FinishReceipts["complete-one"]
	if f.NativeStarted || f.FailureStage != "result_verification" {
		t.Fatal(f)
	}
	h.r.host.CheckRecovery = nil
	reads := &blockedResultReads{started: make(chan struct{}), stopped: make(chan struct{})}
	// Use a separate runner without background claim maintenance.
	probe := &Runner{assignment: h.r.assignment, definition: h.r.definition, facts: reads, host: h.r.host}
	services := *h.r.host.Code
	services.Reviews = reads
	probe.host.Code = &services
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := probe.inspectCodeResult(ctx, h.r.Snapshot()); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal("lost merge error", err)
	}
	select {
	case <-reads.stopped:
	default:
		t.Fatal("scope read outlived verification")
	}
	if err := finishResult(h); err != nil {
		t.Fatal(err)
	}
	a.reopened.Store(true)
	if err := h.r.Recover(t.Context()); err == nil {
		t.Fatal("external reopen overwritten")
	}
	if h.r.Snapshot().BusinessCompleted() || a.writes.Load() != 1 || v.writes.Load() != 1 {
		t.Fatal(h.r.Snapshot().View())
	}
	if err := finishResult(h); err == nil || a.writes.Load() != 1 {
		t.Fatal("reacquired/reclosed reopened task")
	}
}

func TestCodeFinalResultRequiresEveryLeafAndRealContainment(t *testing.T) {
	for _, kind := range []string{"missing-leaf", "missing-ancestry"} {
		t.Run(kind, func(t *testing.T) {
			h, _, _ := completionFixture(t)
			review := h.r.Snapshot().CodeMerges[0].Receipt.Snapshot.Review
			if kind == "missing-ancestry" {
				h.g.git("push", "origin", h.g.tip+":refs/heads/unmerged-required")
			}
			// The fixture runner already owns an active maintenance goroutine.
			// Install changed task/dependency facts under its original lock.
			h.r.mu.Lock()
			dep := h.r.definition.Root
			dep.NativeID = "required-leaf"
			h.r.definition.Tasks = append(h.r.definition.Tasks, dep)
			h.f.d = h.r.definition
			if kind == "missing-ancestry" {
				h.f.relations = []taskapi.Relation{{Kind: "blocked_by", Target: &dep, State: taskapi.Completed}}
				version := taskapi.DependencyVersion{Task: dep, Commit: h.g.tip}
				h.r.record.Dependencies = []taskapi.DependencyVersion{version}
				h.r.host.Code.Dependencies = []CodeDependency{{Delivery: version, Result: codeapi.VersionRef{Repository: h.g.ref, ID: h.g.tip}, Review: review}}
			}
			h.r.mu.Unlock()
			a := resultAcceptance(t, h)
			if err := h.r.Accept(t.Context(), "result-rejected", codeReviewer(h), h.r.Snapshot().Revision, a); err == nil {
				t.Fatal("final result ignored missing required work")
			}
		})
	}
}

func TestCodeFinalMergeRejectsMissingLeafBeforeTargetWrite(t *testing.T) {
	h, v, in := mergeFixture(t)
	h.r.mu.Lock()
	dep := h.r.definition.Root
	dep.NativeID = "unaccounted-required-leaf"
	h.r.definition.Tasks = append(h.r.definition.Tasks, dep)
	h.f.d = h.r.definition
	h.r.mu.Unlock()
	if err := runMerge(t, h, in); err == nil || v.writes.Load() != 0 {
		t.Fatal("final target advanced before required work was accounted for", err)
	}
}

func TestCodeCompletionRecoversEndedAuthorityMaintenanceWithoutReplay(t *testing.T) {
	h, _, a := completionFixture(t)
	h.a.ended.Store(true)
	h.r.mu.Lock()
	h.r.record.PendingID = "original-maintenance"
	h.r.record.RenewalFailure = &RenewalFailure{Stage: "authority_observe", Reason: "unavailable", OutcomeUnknown: true, ObservedAt: time.Now().UTC()}
	h.r.record.Error = "code_authority_requires_reconciliation"
	h.r.record.PendingAction = "maintain"
	h.r.record.Phase = "blocked"
	if err := h.r.save(); err != nil {
		t.Fatal(err)
	}
	// Simulate a heartbeat tick while reconcileMergedAuthority has dropped
	// the lock for the original observation.
	_, finish, err := h.r.codeInspection(t.Context())
	h.r.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	count := h.a.maintained.Load()
	h.r.maintainCode(t.Context())
	h.r.mu.Lock()
	finish()
	pending := h.r.record.PendingID
	h.r.mu.Unlock()
	if pending != "original-maintenance" {
		t.Fatal("heartbeat consumed the in-flight recovery")
	}
	if err := h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e := h.r.Snapshot(); e.PendingID != "" || e.RenewalFailure != nil || e.Error != "" || !e.Paused || e.Authority.Responsibility != taskapi.ResponsibilityEnded || h.a.maintained.Load() != count || a.writes.Load() != 0 {
		t.Fatal(e.View())
	}
	if err := h.r.Control(t.Context(), "continue-ended", "continue", 0); err != nil {
		t.Fatal(err)
	}
	acceptResult(t, h)
	if err := finishResult(h); err != nil {
		t.Fatal(err)
	}
}

type codeDependencyFacts struct {
	scope taskapi.Observation
	ready taskapi.TaskRef
}

func (f codeDependencyFacts) ReadScope(context.Context, taskapi.Scope) (taskapi.Observation, error) {
	o := f.scope
	o.ObservedAt = time.Now().UTC()
	return o, nil
}
func (f codeDependencyFacts) Ready(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	o, _ := f.ReadScope(ctx, q)
	for _, task := range o.Tasks {
		if task.Ref == f.ready {
			o.Tasks = []taskapi.Task{task}
			return o, nil
		}
	}
	return taskapi.Observation{}, taskapi.ErrUnavailable
}

func TestCodeCompletedDependencyPreparesRealMergedBaseline(t *testing.T) {
	h, _, _, _, delivery := automaticFixture(t)
	deliverAutomatic(t, h, delivery)
	for i, step := range []func(context.Context, string) error{h.r.SubmitAutomatic, h.r.MergeAutomatic, h.r.FinishAutomatic} {
		if err := step(t.Context(), []string{"submit", "merge", "finish"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	parent := h.r.Snapshot()
	d := h.r.definition
	child := d.Integration
	f := codeDependencyFacts{scope: taskapi.Observation{Root: d.Root, Tasks: []taskapi.Task{{Ref: d.Root, Kind: "code", State: taskapi.Completed}, {Ref: child, Kind: "code", State: taskapi.Open, Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &d.Root, State: taskapi.Completed}}}}}, ready: child}
	scope, _ := f.ReadScope(t.Context(), taskapi.Scope{})
	ready, _ := f.Ready(t.Context(), taskapi.Scope{})
	candidates, err := Candidates(d, scope, ready, nil, nil, 1)
	if err != nil || len(candidates) != 1 || candidates[0].Ref != child {
		t.Fatal(candidates, err)
	}
	deps, err := CompletedCodeDependencies(d, candidates[0], scope, []Execution{parent})
	if err != nil {
		t.Fatal(err)
	}
	// Supply an Epic baseline containing the proven predecessor result.
	h.g.git("fetch", "origin")
	h.g.git("push", "origin", deps[0].Result.ID+":refs/heads/"+d.CodePolicy.Epic.Name)
	directory := filepath.Join(t.TempDir(), "dependent-workspace")
	if b, err := exec.Command("git", "clone", h.g.git("remote", "get-url", "origin"), directory).CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	g := &preparationGit{t: t, ref: h.g.ref, dir: directory, base: deps[0].Result.ID}
	authority := &preparationAuthority{task: child}
	assignment := h.r.assignment
	assignment.ID = "dependent-assignment"
	assignment.Task = child
	assignment.Worker.MembershipID = "dependent-membership"
	var started atomic.Bool
	host := ExecutionHost{SharedFacts: true, Code: &CodeServices{Bindings: d.CodePolicy.Bindings, BindingID: parent.CodePreparation.BindingID, ReadExecutions: func(context.Context) ([]Execution, error) { return []Execution{parent}, nil }, Directory: directory, Repository: &reviewGit{preparationGit: g}, Authority: authority, Dependencies: deps}, Save: func(Execution) error { return nil }, Settle: func(context.Context) error { return nil }, Handoff: func(_ context.Context, e Execution) (uint64, error) {
		if e.Baseline != deps[0].Result.ID || e.Dependencies[0].Commit != parent.Delivery.Commit || !reflect.DeepEqual(e.CodePreparation.Receipt.Required, []codeapi.VersionRef{deps[0].Result}) {
			t.Error("lost author/result distinction at handoff")
		}
		return 1, nil
	}, Start: func(context.Context) error { started.Store(true); return nil }}
	r, err := newRunner(d, Execution{Version: 1, Assignment: assignment, StartID: "dependent-start", Phase: "reserved", Dependencies: []taskapi.DependencyVersion{deps[0].Delivery}}, f, nil, nil, host)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = r.Control(context.Background(), "pause-child", "pause", 0)
		_ = r.Close(context.Background())
	}()
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !started.Load() || g.git("rev-parse", "HEAD") != deps[0].Result.ID {
		t.Fatal("dependent did not start from actual merged baseline")
	}
	b, err := os.ReadFile(filepath.Join(directory, "one.txt"))
	if err != nil || string(b) != "one" {
		t.Fatal("dependency tree missing", string(b), err)
	}
}

func checkCompletionRefresh(t *testing.T, r *Runner) {
	t.Helper()
	e := r.Snapshot()
	closed := e.CodeCompletion.Receipt.ObservedAt
	for _, mode := range []string{"before", "confirmed", "equal", "reopened", "cancelled", "stale", "read-failed", "not-settled", "wrong-receipt", "wrong-version"} {
		t.Run("refresh-"+mode, func(t *testing.T) {
			scope, err := r.facts.ReadScope(t.Context(), taskapi.Scope{})
			if err != nil {
				t.Fatal(err)
			}
			s := cloneExecution(e)
			in := ProgressInput{Now: closed.Add(time.Second), Definition: r.definition, Assignments: []Assignment{s.Assignment}}
			scope.ObservedAt = closed.Add(-time.Second)
			for i := range scope.Tasks {
				f := &scope.Tasks[i]
				if f.Ref != e.Assignment.Task {
					continue
				}
				f.State, f.Claimed = taskapi.Open, true
				switch mode {
				case "confirmed":
					f.State, f.Claimed = taskapi.Completed, false
					scope.ObservedAt = in.Now
				case "equal":
					scope.ObservedAt = closed
				case "reopened":
					scope.ObservedAt = in.Now
				case "cancelled":
					f.State = taskapi.NotPlanned
				case "stale":
					in.Now = closed.Add(time.Minute)
				case "read-failed":
					in.SourceError = "unavailable"
				case "not-settled":
					s.LocalSettled = false
				case "wrong-receipt":
					s.CodeCompletion.Receipt.RequestID = "other"
				case "wrong-version":
					s.Verification.Commit = "other"
				}
			}
			in.Scope, in.ReadyAt, in.Executions = scope, scope.ObservedAt, []Execution{s}
			out := ProjectProgress(in)
			for _, p := range out.Tasks {
				if p.Task != e.Assignment.Task {
					continue
				}
				switch mode {
				case "before":
					if p.Stage != "finalizing" || p.Next.Action != "refresh_source" || p.Next.Owner != "external" || hasProgressReason(p, "completion_needs_reconciliation") || out.OperatorItems != 0 {
						t.Errorf("expected refresh, got %s %+v %v", p.Stage, p.Next, p.Reasons)
					}
				case "confirmed":
					if p.Stage != "completed" {
						t.Error(p.Stage, p.Reasons)
					}
				default:
					if p.Next.Action != "reconcile" || !hasProgressReason(p, "completion_needs_reconciliation") {
						t.Error(p.Stage, p.Next, p.Reasons)
					}
				}
				return
			}
			t.Fatal("missing task")
		})
	}
}
