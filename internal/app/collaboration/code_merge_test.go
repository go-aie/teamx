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

// Independent test review source plus real Git. No Scion credentials,
// submission, registration, or production fallback. The review mutex stands
// for the source's atomic candidate/target/check precondition, not a host lock.
type mergeReviews struct {
	*independentReviews
	mu                    sync.Mutex
	git                   *preparationGit // independent merger clone, never the author directory
	saved                 map[string]codeapi.MergeResult
	writes, reads         atomic.Int32
	lost, queued, unknown bool
	refusal               string
	before                func()
	bad                   func(*codeapi.MergeResult)
	entered, release      chan struct{}
}

func (v *mergeReviews) Merge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	v.writes.Add(1)
	if v.before != nil {
		v.before()
	}
	v.mu.Lock()
	v.reviewService.mu.Lock()
	s := v.current
	v.reviewService.mu.Unlock()
	if !q.Expected.SameCandidate(s) || !v.allowed.Load() || v.refusal != "" {
		reason := v.refusal
		if reason == "" {
			reason = "candidate_changed"
			if q.Expected.SameCandidate(s) {
				reason = codeapi.NativeGateUnknown
			}
		}
		v.mu.Unlock()
		return codeapi.MergeResult{RequestID: q.RequestID, Snapshot: q.Expected, AuthorHead: q.Expected.Head, State: codeapi.MergeRejected, Rejection: reason, ObservedAt: time.Now().UTC()}, nil
	}
	if _, ok := v.saved[q.RequestID]; ok {
		v.git.t.Error("merge replayed")
	}
	result := codeapi.MergeResult{RequestID: q.RequestID, Snapshot: q.Expected, AuthorHead: q.Expected.Head, State: codeapi.MergePending, ObservedAt: time.Now().UTC()}
	if !v.queued {
		// Merge against the actual target after preflight, preserving both
		// parents and the source branch. A bare push CAS guards external tips.
		v.git.git("fetch", "origin")
		v.git.git("switch", "--detach", "origin/"+q.Expected.Target.Branch.Name)
		result.TargetBefore = codeapi.VersionRef{Repository: v.git.ref, ID: v.git.git("rev-parse", "HEAD")}
		v.git.git("merge", "--no-ff", "-m", "merge original review", q.Expected.Head.ID)
		v.git.git("push", "origin", "HEAD:refs/heads/"+q.Expected.Target.Branch.Name)
		head := codeapi.VersionRef{Repository: v.git.ref, ID: v.git.git("rev-parse", "HEAD")}
		result.State, result.Result = codeapi.MergeApplied, &head
		v.reviewService.mu.Lock()
		v.current.State = codeapi.ReviewMerged
		v.reviewService.mu.Unlock()
	}
	if v.bad != nil {
		v.bad(&result)
	}
	v.saved[q.RequestID] = result
	v.mu.Unlock()
	if v.entered != nil {
		close(v.entered)
		select {
		case <-v.release:
		case <-ctx.Done():
		}
	}
	if v.lost {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	return result, nil
}
func (v *mergeReviews) InspectMerge(_ context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	v.reads.Add(1)
	v.mu.Lock()
	defer v.mu.Unlock()
	result, ok := v.saved[q.RequestID]
	if !ok || v.unknown || !result.Snapshot.SameVersion(q.Expected) {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	result.ObservedAt = time.Now().UTC()
	return result, nil
}

type mergeRepository struct {
	codeapi.Repository
	git      *preparationGit
	badProof bool
}

func (g *mergeRepository) InspectWorkspace(ctx context.Context, q codeapi.PrepareRequest) (codeapi.VersionObservation, error) {
	return g.Repository.(codeapi.WorkspaceInspector).InspectWorkspace(ctx, q)
}

func (g *mergeRepository) Contains(_ context.Context, q codeapi.ContainmentRequest) (codeapi.Containment, error) {
	g.git.git("fetch", "origin")
	contains := !g.badProof
	for _, required := range q.Required {
		contains = contains && g.git.git("merge-base", q.Version.ID, required.ID) == required.ID
	}
	return codeapi.Containment{ContainmentRequest: q, Contains: contains, ObservedAt: time.Now().UTC()}, nil
}
func finalReviewFixture(t *testing.T) (*preparationHarness, *mergeReviews) {
	t.Helper()
	h, _, independent := codeAcceptanceFixture(t)
	return h, attachMerger(t, h, independent)
}
func attachMerger(t *testing.T, h *preparationHarness, independent *independentReviews) *mergeReviews {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "merger")
	if b, err := exec.Command("git", "clone", h.g.git("remote", "get-url", "origin"), clone).CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	g := &preparationGit{t: t, ref: h.g.ref, dir: clone}
	g.git("config", "user.name", "Independent merger")
	g.git("config", "user.email", "merger@example.test")
	v := &mergeReviews{independentReviews: independent, git: g, saved: make(map[string]codeapi.MergeResult)}
	v.reviewService.mu.Lock()
	v.current.Target.Version.ID = g.git("rev-parse", "origin/main")
	v.reviewService.mu.Unlock()
	h.r.host.Code.Reviews = v
	h.r.host.Code.Repository = &mergeRepository{Repository: h.r.host.Code.Repository, git: g}
	h.r.host.Code.Merges = &MergeCoordinator{}
	h.r.host.Code.MergeCommit = true
	h.r.host.Code.Closure.TargetProtection = true
	h.r.definition.CodePolicy.Authorization.MergeFinal = true
	return v
}

func mergeFixture(t *testing.T) (*preparationHarness, *mergeReviews, MergeInput) {
	t.Helper()
	h, v := finalReviewFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	submitCodeFixture(t, h, "handoff", "ready")
	acceptCodeFixture(t, h, "accepted", "accepted")
	return h, v, MergeInput{DeliveryID: h.r.Snapshot().DeliveryID, AcceptanceID: "accepted"}
}
func runMerge(t *testing.T, h *preparationHarness, input MergeInput) error {
	t.Helper()
	return h.r.Merge(t.Context(), "merge-one", codeReviewer(h), h.r.Snapshot().Revision, input)
}

func TestCodeMergeReportsAuthorConclusionBeforeFinalAuthorization(t *testing.T) {
	for _, mode := range []SubtaskMergeMode{SubtaskMergeLeadReview, SubtaskMergeAuto} {
		t.Run(string(mode), func(t *testing.T) {
			h, reviews, input := mergeFixture(t)
			h.r.definition.CodePolicy.SubtaskMergeMode = mode
			h.r.definition.CodePolicy.Authorization.MergeFinal = false
			accepted := h.r.record.Acceptances[len(h.r.record.Acceptances)-1]
			h.r.record.Acceptances = h.r.record.Acceptances[:len(h.r.record.Acceptances)-1]
			transitions := h.r.record.CodeTransitions
			h.r.record.CodeTransitions = nil
			h.r.record.Phase, h.r.record.LocalSettled = "delivery_ready", false
			input.AcceptanceID = "ready"
			var handoff *Diagnostic
			if err := runMerge(t, h, input); !errors.As(err, &handoff) || handoff.Reason != "code_merge_handoff_required" || !strings.Contains(handoff.Hint, "action=submit") {
				t.Fatal("missing handoff must explain the actual prerequisite", err)
			}
			h.r.record.CodeTransitions = transitions
			h.r.record.Phase, h.r.record.LocalSettled = "awaiting_review", true
			for _, id := range []string{"", "ready"} {
				input.AcceptanceID = id
				err := runMerge(t, h, input)
				var diagnostic *Diagnostic
				if !errors.As(err, &diagnostic) || diagnostic.Reason != ReasonAcceptanceStale || !strings.Contains(diagnostic.Hint, "After handoff") {
					t.Fatal("missing conclusion must not ask for premature authorization", err)
				}
			}
			h.r.record.Acceptances = append(h.r.record.Acceptances, accepted)
			input.AcceptanceID = accepted.ID
			err := runMerge(t, h, input)
			var diagnostic *Diagnostic
			if !errors.As(err, &diagnostic) || diagnostic.Reason != "code_merge_not_authorized" || reviews.writes.Load() != 0 || len(h.r.Snapshot().CodeMerges) != 0 {
				t.Fatal("authorization must still precede any merge intent or write", err)
			}
		})
	}
}

// A process restart does not invoke Stop/release. Join background owners while
// retaining the durable intent and remote responsibility for the next process.
func crashMergeRunner(r *Runner) {
	r.cancel()
	<-r.done
	<-r.refreshDone
	r.closed.Store(true)
}
func TestCodeMergeActualGitInputsAndNoEarlyCompletion(t *testing.T) {
	h, v, input := mergeFixture(t)
	before := h.r.Snapshot()
	// Advance the SAME authorized target after the host's preflight. Its actual
	// input is distinct from the saved Review target observation.
	v.before = func() {
		raw, err := os.ReadFile(h.journal)
		var durable Execution
		if err != nil || json.Unmarshal(raw, &durable) != nil || len(durable.CodeMerges) != 1 || durable.CodeMerges[0].State != codeapi.MergePending || durable.CodeMerges[0].Request.RequestID != "merge-one" {
			t.Fatal("remote write preceded its durable exact intent", err)
		}
		v.git.git("switch", "--detach", "origin/main")
		if err := os.WriteFile(filepath.Join(v.git.dir, "external.txt"), []byte("external\n"), 0600); err != nil {
			t.Fatal(err)
		}
		v.git.git("add", "external.txt")
		v.git.git("commit", "-m", "external advance")
		v.git.git("push", "origin", "HEAD:refs/heads/main")
	}
	if err := runMerge(t, h, input); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	m := e.CodeMerges[0]
	if m.State != codeapi.MergeApplied || m.Receipt == nil || m.Receipt.TargetBefore == m.Request.Expected.Target.Version || m.Receipt.AuthorHead != before.Delivery.ReviewSnapshot.Head || m.Receipt.Result == nil {
		t.Fatal(m)
	}
	parents := strings.Fields(v.git.git("show", "-s", "--format=%P", m.Receipt.Result.ID))
	if len(parents) != 2 || parents[0] != m.Receipt.TargetBefore.ID || parents[1] != m.Receipt.AuthorHead.ID {
		t.Fatal(parents)
	}
	if e.BusinessCompleted() || e.CanArchive() || e.Phase != "awaiting_review" || e.Baseline != before.Baseline || e.AcceptedBy != "" || h.started.Load() != 1 || h.a.acquired.Load() != 1 {
		t.Fatal(e.View())
	}
	if got := v.git.git("ls-remote", "origin", "refs/heads/"+before.Delivery.Branch); !strings.HasPrefix(got, before.Delivery.Commit) {
		t.Fatal("source branch lost", got)
	}
	if err := h.r.Merge(t.Context(), "merge-one", codeReviewer(h), before.Revision, input); err != nil || v.writes.Load() != 1 {
		t.Fatal(err, v.writes.Load())
	}
	if err := h.r.Merge(t.Context(), "second", codeReviewer(h), e.Revision, input); err == nil {
		t.Fatal("second merge admitted")
	}
	if err := h.r.RequestChanges(t.Context(), "rework-after-merge", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: input.DeliveryID, AcceptanceID: input.AcceptanceID, Kind: "rework", Summary: "cannot rewrite merged result"}); err == nil {
		t.Fatal("author rework after merge")
	}
	if err := h.r.Finish(t.Context(), "complete", codeReviewer(h), taskapi.CloseCompleted, input.DeliveryID, input.AcceptanceID); !errors.Is(err, codeapi.ErrUnsupported) {
		t.Fatal(err)
	}
	view, _ := json.Marshal(e.View())
	for _, private := range []string{h.g.dir, "private-original-owner", h.r.host.Code.BindingID} {
		if strings.Contains(string(view), private) {
			t.Fatal("private merge data leaked")
		}
	}
}

func TestCodeMergePreflightRefusals(t *testing.T) {
	// Refusals inspect the same accepted candidate and must never merge it.
	// Share the expensive author/reviewer Git setup, isolating changed facts.
	h, v, original := mergeFixture(t)
	before := h.r.Snapshot()
	policy, services := *h.r.definition.CodePolicy, *h.r.host.Code
	v.reviewService.mu.Lock()
	candidate := v.current
	v.reviewService.mu.Unlock()
	for _, kind := range []string{"target-protection", "authorization", "final-authorization", "worker", "revision", "settlement", "stale-acceptance", "source-head", "token", "target-identity", "native-check", "authority", "binding", "revoked", "revoked-during-read", "paused", "target-input-check"} {
		t.Run(kind, func(t *testing.T) {
			input := original
			t.Cleanup(func() {
				h.r.mu.Lock()
				p, c := policy, services
				h.r.definition.CodePolicy, h.r.host.Code = &p, &c
				h.r.host.CheckTechnical = nil
				h.r.record = cloneExecution(before)
				h.r.publishAdmission()
				h.r.mu.Unlock()
				h.a.lost.Store(false)
				v.allowed.Store(true)
				v.onRead = nil
				v.reviewService.mu.Lock()
				v.current = candidate
				v.reviewService.mu.Unlock()
			})
			by, revision := codeReviewer(h), h.r.Snapshot().Revision
			switch kind {
			case "target-protection":
				h.r.host.Code.Closure.TargetProtection = false
			case "authorization":
				h.r.definition.CodePolicy.Authorization.MergeFinal = false
			case "final-authorization":
				h.r.definition.Integration.NativeID = "ordinary-task-scope"
				h.r.definition.CodePolicy.Authorization.MergeEpic = false
			case "worker":
				by = "agent:" + h.r.Worker().AgentID + "/" + h.r.Worker().MembershipID
			case "revision":
				revision++
			case "settlement":
				h.r.mu.Lock()
				h.r.record.LocalSettled = false
				h.r.mu.Unlock()
			case "stale-acceptance":
				input.AcceptanceID = "ready"
			case "source-head":
				v.reviewService.mu.Lock()
				v.current.Head.ID = "foreign-head"
				v.reviewService.mu.Unlock()
			case "token":
				v.reviewService.mu.Lock()
				v.current.Token = "new-token"
				v.reviewService.mu.Unlock()
			case "target-identity":
				v.reviewService.mu.Lock()
				v.current.Target.Branch.Name = "unauthorized"
				v.reviewService.mu.Unlock()
			case "native-check":
				v.allowed.Store(false)
			case "authority":
				h.a.lost.Store(true)
			case "binding":
				h.r.host.Code.BindingID = "replacement"
			case "revoked":
				h.r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
			case "revoked-during-read":
				var revoked atomic.Bool
				h.r.host.CheckTechnical = func() error {
					if revoked.Load() {
						return taskapi.ErrPermissionDenied
					}
					return nil
				}
				v.onRead = func() { revoked.Store(true) }
			case "paused":
				if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
				revision = h.r.Snapshot().Revision
			case "target-input-check":
				h.r.mu.Lock()
				h.r.record.Acceptances[len(h.r.record.Acceptances)-1].Checks[0].TargetInput = true
				h.r.mu.Unlock()
			}
			if err := h.r.Merge(t.Context(), "merge-one", by, revision, input); err == nil {
				t.Fatal("unsafe merge admitted")
			}
			if v.writes.Load() != 0 || len(h.r.Snapshot().CodeMerges) != 0 {
				t.Fatal("preflight issued write or intent")
			}
		})
	}
}

func TestCodeMergeAtomicRetargetAndGateRefusal(t *testing.T) {
	for _, kind := range []string{"retarget", "token", "checks"} {
		t.Run(kind, func(t *testing.T) {
			h, v, input := mergeFixture(t)
			target := v.git.git("ls-remote", "origin", "refs/heads/main")
			v.before = func() {
				v.reviewService.mu.Lock()
				defer v.reviewService.mu.Unlock()
				switch kind {
				case "retarget":
					v.current.Target.Branch.Name = "epics/unique"
				case "token":
					v.current.Token = "changed"
				case "checks":
					v.allowed.Store(false)
				}
			}
			if err := runMerge(t, h, input); !errors.Is(err, codeapi.ErrNotApplied) {
				t.Fatal(err)
			}
			if e := h.r.Snapshot(); e.CodeMerges[0].State != codeapi.MergeRejected || e.BusinessCompleted() {
				t.Fatal(e.View())
			}
			if v.git.git("ls-remote", "origin", "refs/heads/main") != target || !strings.HasPrefix(v.git.git("ls-remote", "origin", "refs/heads/epics/unique"), h.g.base) {
				t.Fatal("target advanced after atomic rejection")
			}
		})
	}
}

func (h *preparationHarness) recoveryHost(t *testing.T, code *CodeServices) ExecutionHost {
	return ExecutionHost{
		SharedFacts: true, Code: code, Save: h.save,
		Settle:  func(context.Context) error { return nil },
		Start:   func(context.Context) error { t.Error("restarted worker"); return nil },
		Handoff: func(context.Context, Execution) (uint64, error) { t.Error("replayed handoff"); return 0, nil },
	}
}

// Share only the published candidate and the settled handoff. A merge pushes
// to origin, so even the bare remote must be private to each failure case.
func mergeRecoveryCases(t *testing.T, seed *preparationHarness, reviews *mergeReviews) func(*testing.T) (*preparationHarness, *mergeReviews, *completionAuthority) {
	t.Helper()
	d, before := seed.r.definition, seed.r.Snapshot()
	if seed.started.Load() != 1 || seed.a.acquired.Load() != 1 || !before.reviewHandedOff() || reviews.writes.Load() != 0 {
		t.Fatal("expected one worker and one acquisition before merge")
	}
	authority := seed.r.host.Code.Authority
	completer, automatic := authority.(*completionAuthority)
	if automatic {
		authority = completer.Authority
	}
	handoff := authority.(*codeReviewAuthority)
	origin := seed.g.git("remote", "get-url", "origin")
	return func(t *testing.T) (*preparationHarness, *mergeReviews, *completionAuthority) {
		t.Helper()
		root := t.TempDir()
		remote := filepath.Join(root, "remote.git")
		e := cloneExecution(before)
		request := *seed.g.request
		g := &preparationGit{t: t, ref: seed.g.ref, dir: root, base: seed.g.base, request: &request}
		g.git("clone", "--bare", origin, remote)
		g.git("clone", "--branch", g.request.Branch.Name, remote, "worker")
		g.git("clone", "-c", "user.name=Merger", "-c", "user.email=merger@example.test", remote, "merger")
		g.dir = filepath.Join(root, "worker")
		// Rebind only the private checkout path. Recovery rechecks both
		// preparation and publication against the original provider receipts.
		request.Directory = g.dir
		e.CodePreparation.Request.Directory = g.dir
		for i := range e.CodePublications {
			e.CodePublications[i].Request.Directory = g.dir
		}
		merger := &preparationGit{t: t, ref: g.ref, dir: filepath.Join(root, "merger")}
		h := &preparationHarness{g: g, a: &preparationAuthority{task: e.Assignment.Task}, f: &preparationFacts{d: d}, journal: filepath.Join(root, "execution.json")}
		source := &reviewService{current: reviews.current, binding: reviews.binding, saved: maps.Clone(reviews.reviewService.saved)}
		v := &mergeReviews{git: merger, saved: make(map[string]codeapi.MergeResult), independentReviews: &independentReviews{reviewService: source}}
		v.allowed.Store(reviews.allowed.Load())
		code := *seed.r.host.Code
		code.Directory, code.Reviews, code.Merges = g.dir, v, &MergeCoordinator{}
		code.Repository = &mergeRepository{Repository: &reviewGit{preparationGit: g}, git: merger}
		a := &codeReviewAuthority{preparationAuthority: h.a, review: handoff.review, saved: maps.Clone(handoff.saved)}
		code.Authority = a
		var facts taskapi.TaskFacts = h.f
		var completion *completionAuthority
		if automatic {
			completion = &completionAuthority{Authority: code.Authority, h: h}
			code.Authority = completion
			facts = &completionFacts{h.f, completion}
		}
		host := h.recoveryHost(t, &code)
		if err := h.save(e); err != nil {
			t.Fatal(err)
		}
		var err error
		h.r, err = newRunner(d, e, facts, nil, nil, host)
		if err != nil {
			t.Fatal(err)
		}
		h.cleanup(t)
		t.Cleanup(func() {
			if h.a.acquired.Load() != 0 || a.writes.Load() != 0 || source.creates.Load() != 0 || source.updates.Load() != 0 {
				t.Error("replayed acquisition, handoff or Review write")
			}
		})
		return h, v, completion
	}
}

func TestCodeMergeLostResponseSaveAndReadOnlyRecovery(t *testing.T) {
	seed, reviews, input := mergeFixture(t)
	restore := mergeRecoveryCases(t, seed, reviews)
	for _, kind := range []string{"lost-response", "lost-save", "unknown", "pending", "bad-receipt", "bad-proof", "intent-save"} {
		t.Run(kind, func(t *testing.T) {
			h, v, _ := restore(t)
			revision := h.r.Snapshot().Revision
			switch kind {
			case "lost-response":
				v.lost = true
			case "unknown":
				v.lost, v.unknown = true, true
			case "pending":
				v.queued = true
			case "bad-receipt":
				v.bad = func(r *codeapi.MergeResult) { r.RequestID = "foreign" }
			case "bad-proof":
				h.r.host.Code.Repository.(*mergeRepository).badProof = true
			case "lost-save":
				h.fail = func(e Execution) bool { return len(e.CodeMerges) != 0 && e.CodeMerges[0].State == codeapi.MergeApplied }
			case "intent-save":
				h.fail = func(e Execution) bool { return len(e.CodeMerges) != 0 }
			}
			if err := runMerge(t, h, input); err == nil {
				t.Fatal("uncertain/queued write reported done")
			}
			writes := v.writes.Load()
			wantWrites := int32(1)
			if kind == "intent-save" {
				wantWrites = 0
			}
			if writes != wantWrites {
				t.Fatalf("merge writes = %d, want %d", writes, wantWrites)
			}
			if err := h.r.Merge(t.Context(), "merge-one", codeReviewer(h), revision, input); err == nil {
				t.Fatal("uncertain replay accepted")
			}
			err := h.r.Merge(t.Context(), "replacement", codeReviewer(h), h.r.Snapshot().Revision, input)
			if err == nil || v.writes.Load() != writes {
				t.Fatal("unknown write replayed", err)
			}
			if kind == "unknown" || kind == "pending" {
				var d *Diagnostic
				if !errors.As(err, &d) || d.OperationID != "merge-one" || d.Outcome != kind || len(h.r.Snapshot().CodeMerges) != 1 {
					t.Fatal("replacement lost the original unresolved intent", err)
				}
			}
			h.r.mu.Lock()
			h.fail = nil
			h.r.mu.Unlock()
			// Simulate restart from the durable pending intent. No new acquire,
			// model start, open-Review requirement or authority observation needed
			// to recover a provider merge that may have ended responsibility.
			if kind == "lost-response" || kind == "lost-save" {
				savedBytes, err := os.ReadFile(h.journal)
				if err != nil {
					t.Fatal(err)
				}
				var saved Execution
				if err = json.Unmarshal(savedBytes, &saved); err != nil {
					t.Fatal(err)
				}
				old := h.r
				crashMergeRunner(old)
				h.r.host.Code.Merges = &MergeCoordinator{}
				h.r, err = newRunner(old.definition, saved, h.f, nil, nil, old.host)
				if err != nil {
					t.Fatal(err)
				}
				h.a.ended.Store(true)
			}
			err = h.r.Recover(t.Context())
			wantRecovered := kind == "lost-response" || kind == "lost-save"
			if wantRecovered && err != nil || !wantRecovered && err == nil {
				t.Fatal(kind, err)
			}
			if wantRecovered {
				e := h.r.Snapshot()
				if e.appliedMerge() == nil || !e.Paused || e.BusinessCompleted() || e.CanArchive() {
					t.Fatal(e.View())
				}
			}
			if v.writes.Load() != writes || v.reads.Load() == 0 {
				t.Fatal("recovery wrote or skipped inspection")
			}
		})
	}
}

func TestCodeMergeSharedTargetCoordinationAndCancellation(t *testing.T) {
	h, v, input := mergeFixture(t)
	v.entered, v.release = make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() { result <- runMerge(t, h, input) }()
	awaitPreparation(t, v.entered)
	// Different Assignment and task/review bindings still share the code target.
	e := h.r.Snapshot()
	other := e.CodeMerges[0]
	other.Assignment.ID, other.Request.RequestID = "other-assignment", "other-merge"
	other.Bindings.Task.Provider, other.Bindings.Review.Provider = "other-task-source", "other-review-source"
	if h.r.host.Code.Merges.reserve(other) {
		t.Fatal("same target not serialized")
	}
	other.Request.Expected.Target.Branch.Name = "another-target"
	if !h.r.host.Code.Merges.reserve(other) {
		t.Fatal("unrelated target blocked")
	}
	h.r.host.Code.Merges.release(other)
	// Maintenance and pause progress while the original merge I/O waits. The
	// source may already have committed when cancellation reaches it.
	beforeMaintenance := h.a.maintained.Load()
	h.r.mu.Lock()
	h.r.record.Authority.Maintenance.DueAt = time.Now()
	h.r.mu.Unlock()
	h.r.maintainCode(t.Context())
	if h.a.maintained.Load() <= beforeMaintenance {
		t.Fatal("merge blocked maintenance")
	}
	if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal("cancelled merge proof should need inspection", err)
	}
	if err := h.r.Control(t.Context(), "inspect", "reconcile", 0); err != nil {
		t.Fatal(err)
	}
	e = h.r.Snapshot()
	if !e.Paused || e.appliedMerge() == nil || e.BusinessCompleted() || h.started.Load() != 1 {
		t.Fatal(e.View())
	}
	other.Request.Expected.Target.Branch = e.CodeMerges[0].Request.Expected.Target.Branch
	if !h.r.host.Code.Merges.reserve(other) {
		t.Fatal("verified result did not free target")
	}
	h.r.host.Code.Merges.release(other)
}

func TestCodeMergeRestoredUnknownRetainsTarget(t *testing.T) {
	h, v, input := mergeFixture(t)
	v.lost, v.unknown = true, true
	if err := runMerge(t, h, input); err == nil {
		t.Fatal("lost response")
	}
	saved := h.r.Snapshot()
	old := h.r
	crashMergeRunner(old)
	old.host.Code.Merges = &MergeCoordinator{}
	var err error
	h.r, err = newRunner(old.definition, saved, h.f, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
	other := saved.CodeMerges[0]
	other.Assignment.ID = "other"
	if h.r.host.Code.Merges.reserve(other) {
		t.Fatal("restart dropped unresolved target")
	}
	if err = h.r.Stop(t.Context(), "stop"); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	if h.a.ended.Load() || h.r.Snapshot().CanArchive() || !reflect.DeepEqual(h.r.Snapshot().CodeMerges[0].Request, saved.CodeMerges[0].Request) {
		t.Fatal("stop released unresolved responsibility")
	}
	crashMergeRunner(h.r)
}

func TestCodeMergeQueuedSourceSettlementIsInspectionOnly(t *testing.T) {
	for _, applied := range []bool{false, true} {
		t.Run(map[bool]string{false: "rejected", true: "merged"}[applied], func(t *testing.T) {
			h, v, input := mergeFixture(t)
			v.queued = true
			if err := runMerge(t, h, input); err == nil {
				t.Fatal("queued merge reported success")
			}
			v.mu.Lock()
			result := v.saved["merge-one"]
			if applied {
				// Native queue processing, not a second host Merge call.
				v.git.git("fetch", "origin")
				v.git.git("switch", "--detach", "origin/main")
				result.TargetBefore = codeapi.VersionRef{Repository: v.git.ref, ID: v.git.git("rev-parse", "HEAD")}
				v.git.git("merge", "--no-ff", "-m", "native queue settles", result.AuthorHead.ID)
				v.git.git("push", "origin", "HEAD:refs/heads/main")
				head := codeapi.VersionRef{Repository: v.git.ref, ID: v.git.git("rev-parse", "HEAD")}
				result.State, result.Result = codeapi.MergeApplied, &head
				v.reviewService.mu.Lock()
				v.current.State = codeapi.ReviewMerged
				v.reviewService.mu.Unlock()
			} else {
				result.State = codeapi.MergeRejected
			}
			v.saved["merge-one"] = result
			v.mu.Unlock()
			err := h.r.Recover(t.Context())
			if applied && err != nil || !applied && !errors.Is(err, codeapi.ErrNotApplied) {
				t.Fatal(err)
			}
			e := h.r.Snapshot()
			if e.unresolvedMerge() != nil || (e.appliedMerge() != nil) != applied || !e.Paused || e.BusinessCompleted() || v.writes.Load() != 1 || v.reads.Load() != 1 {
				t.Fatal(e.View())
			}
			other := e.CodeMerges[0]
			other.Request.RequestID = "another-merge"
			if !h.r.host.Code.Merges.reserve(other) {
				t.Fatal("settled queue retained target")
			}
			h.r.host.Code.Merges.release(other)
		})
	}
}

func TestCodeMergeProgressDoesNotClaimNativeCompletion(t *testing.T) {
	in := taskProgressFixture()
	in.LeadToolReason = ""
	in.Definition.CodePolicy = &CodePolicy{}
	e := &in.Executions[1]
	e.CodeMerges = []CodeMerge{{State: codeapi.MergePending, Request: codeapi.MergeRequest{RequestID: "merge"}}}
	p := ProjectProgress(in).Tasks[1]
	if p.Stage != "merge_pending" || p.Next.Action != "reconcile" {
		t.Fatal(p)
	}
	e.CodeMerges[0].State = codeapi.MergeUnknown
	p = ProjectProgress(in).Tasks[1]
	if !hasProgressReason(p, "write_outcome_unknown") || p.Next.Action != "reconcile" {
		t.Fatal(p)
	}
	e.CodeMerges[0].State, e.CodeMerges[0].Receipt = codeapi.MergeApplied, &codeapi.MergeResult{State: codeapi.MergeApplied}
	in.Scope.Tasks[1].State = taskapi.Completed // A native early close is not local completion.
	p = ProjectProgress(in).Tasks[1]
	if p.Stage != "merged_awaiting_verification" || p.Next.Action != "verify_merge_result" || e.BusinessCompleted() || e.CanArchive() {
		t.Fatal(p)
	}
	// RuntimeComplete is runtime-observation coverage, not business completion.
	if progress := ProjectProgress(in); progress.Occupied != 1 || progress.Counts["completed"] != 0 || progress.Tasks[2].Stage != "waiting_dependencies" {
		t.Fatal(progress)
	}
}

func TestCodeMergeCoordinatorKeysAndUnknownRetention(t *testing.T) {
	c := &MergeCoordinator{}
	m := CodeMerge{Assignment: Assignment{ID: "one"}, Request: codeapi.MergeRequest{RequestID: "one", Expected: codeapi.ReviewSnapshot{Target: codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: codeapi.RepositoryRef{Provider: "git", Instance: "store", RepositoryID: "repository"}, Name: "epic"}}}}}
	if !c.reserve(m) {
		t.Fatal("first target reservation")
	}
	other := m
	other.Assignment.ID, other.Request.RequestID = "two", "two"
	other.Bindings.Task.Provider, other.Bindings.Review.Provider = "different-tasks", "different-reviews"
	if c.reserve(other) {
		t.Fatal("task/review source bypassed target owner")
	}
	c.release(other) // Another owner cannot release an unknown write.
	if c.reserve(other) {
		t.Fatal("foreign release succeeded")
	}
	other.Request.Expected.Target.Branch.Repository.RepositoryID = "another-repository"
	if !c.reserve(other) {
		t.Fatal("unrelated repository serialized")
	}
	c.release(other)
	c.release(m)
	other.Request.Expected.Target.Branch = m.Request.Expected.Target.Branch
	if !c.reserve(other) {
		t.Fatal("settled reservation retained")
	}
}

type failingMergeReviews struct {
	codeapi.Reviews
	failure error
	calls   []codeapi.MergeRequest
}

func (v *failingMergeReviews) Merge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	v.calls = append(v.calls, q)
	if v.failure != nil {
		return codeapi.MergeResult{}, v.failure
	}
	return v.Reviews.Merge(ctx, q)
}

func TestCodeMergeAmbiguousFailureNeverProvesRejection(t *testing.T) {
	h, _, v, _, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	adapter := &failingMergeReviews{Reviews: v, failure: errors.Join(codeapi.ErrNotApplied, context.DeadlineExceeded)}
	h.r.host.Code.Reviews = adapter
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	automaticRestart(t, h)
	if err := h.r.ObservePendingMerge(t.Context()); err == nil {
		t.Fatal("no native receipt")
	}
	e := h.r.Snapshot()
	if m := e.unresolvedMerge(); m == nil || m.State != codeapi.MergeUnknown || m.Receipt != nil {
		t.Fatal("lost unknown intent")
	}
	for range 2 {
		_ = h.r.AdvanceCode(t.Context())
	}
	if n := e.CodeReviewNext(h.r.definition, time.Now()); n.Owner != "service" || n.Action != "reconcile" {
		t.Fatal("lost grace", n)
	}
	if n := e.CodeReviewNext(h.r.definition, time.Now().Add(MergeObservationGrace)); n.Owner != "operator" || n.Action != "reconcile" || len(adapter.calls) != 1 || v.writes.Load() != 0 {
		t.Fatal(n)
	}
	for _, reason := range []string{"", "permission_denied", "ownership_lost", "candidate_changed"} {
		e.CodeMerges[0].State = codeapi.MergeRejected
		e.CodeMerges[0].Receipt = &codeapi.MergeResult{Rejection: reason}
		if n := e.CodeReviewNext(h.r.definition, time.Now()); n.Owner != "operator" || n.Action != "reconcile" {
			t.Fatal(reason, n)
		}
	}
}
