package codeapi_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// These deliberately small, in-memory fixtures exercise consumer shapes only.
// They are not registered sources or proof of native exclusion/CAS/ancestry.
var (
	_ codeapi.Repository = (*repositoryFixture)(nil)
	_ codeapi.Reviews    = (*reviewFixture)(nil)
	_ taskapi.Authority  = (*authorityFixture)(nil)
)

func TestIndependentSourcesAndUnknownMergeObservation(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC()
	repo := codeapi.RepositoryRef{Provider: "git-fixture", Instance: "local-storage", RepositoryID: "code-repository"}
	access := codeapi.AccessRef{SpaceID: "space"}
	bindings := codeapi.Bindings{
		Task:       codeapi.TaskBinding{Provider: "task-fixture", Instance: "local-tasks", Scope: "task-board", Access: access},
		Repository: codeapi.RepositoryBinding{Repository: repo, Kind: "git", Access: access},
		Review:     codeapi.ReviewBinding{Provider: "review-fixture", Instance: "local-reviews", Scope: "review-space", Repository: repo, Access: access},
	}
	version := func(id string) codeapi.VersionRef { return codeapi.VersionRef{Repository: repo, ID: id} }
	branch := codeapi.BranchRef{Repository: repo, Name: "task/unique"}
	target := codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: repo, Name: "epic/unique"}, Version: version("epic-base")}
	prepare := codeapi.PrepareRequest{RequestID: "prepare-intent", Directory: t.TempDir(), Branch: branch, Base: target.Version, Required: []codeapi.VersionRef{version("dependency-merge")}}
	code := &repositoryFixture{request: prepare, head: version("author-head"), now: now}
	prepared, err := code.Prepare(ctx, prepare)
	if err != nil || prepared.Base != target.Version {
		t.Fatalf("prepare: %+v, %v", prepared, err)
	}
	publication, err := code.Publish(ctx, codeapi.PublishRequest{RequestID: "publish-intent", Directory: prepare.Directory, Branch: branch, ExpectedHead: code.head})
	if err != nil {
		t.Fatal(err)
	}
	reviews := &reviewFixture{ref: codeapi.ReviewRef{Provider: bindings.Review.Provider, Instance: bindings.Review.Instance, Scope: bindings.Review.Scope, NativeID: "opaque-review", Repository: repo}, target: target, now: now}
	write := codeapi.ReviewWrite{RequestID: "create-intent", Publication: publication, Target: target.Branch}
	snapshot, err := reviews.Create(ctx, write)
	if err != nil {
		t.Fatal(err)
	}
	task := taskapi.TaskRef{Provider: bindings.Task.Provider, Instance: bindings.Task.Instance, Scope: bindings.Task.Scope, NativeID: "task"}
	authority := &authorityFixture{observation: taskapi.AuthorityObservation{Task: task, ClaimRef: "private-reference", Responsibility: taskapi.ResponsibilityHeld, Allowed: []taskapi.AuthorityAction{taskapi.EditCode, taskapi.EnterReview}, ObservedAt: now, ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.ObserveAuthority, DueAt: now.Add(30 * time.Second)}}}
	grant, err := authority.Transition(ctx, taskapi.AuthorityTransition{Task: task, ClaimRef: "private-reference", RequestID: "review-intent", Action: taskapi.EnterReview, Review: &snapshot})
	if err != nil || grant.Allows(taskapi.EditCode, now) || !grant.Allows(taskapi.ResumeEditing, now) {
		t.Fatalf("review must retain responsibility without editing: %+v, %v", grant, err)
	}
	firstReview := snapshot
	grant, err = authority.Transition(ctx, taskapi.AuthorityTransition{Task: task, ClaimRef: grant.ClaimRef, RequestID: "resume-intent", Action: taskapi.ResumeEditing, Review: &snapshot})
	if err != nil || grant.ClaimRef != "private-reference" || !grant.Allows(taskapi.EditCode, now) {
		t.Fatalf("resume original responsibility: %+v, %v", grant, err)
	}
	code.head = version("reworked-author-head")
	publication, err = code.Publish(ctx, codeapi.PublishRequest{RequestID: "republish-intent", Directory: prepare.Directory, Branch: branch, ExpectedHead: code.head})
	if err != nil {
		t.Fatal(err)
	}
	write = codeapi.ReviewWrite{RequestID: "update-intent", Publication: publication, Target: target.Branch, Existing: &snapshot}
	snapshot, err = reviews.Update(ctx, write)
	if err != nil || snapshot.Review != firstReview.Review || snapshot.SameVersion(firstReview) {
		t.Fatalf("rework must update the original review and invalidate its conclusion: %+v, %v", snapshot, err)
	}
	grant, err = authority.Transition(ctx, taskapi.AuthorityTransition{Task: task, ClaimRef: grant.ClaimRef, RequestID: "review-again-intent", Action: taskapi.EnterReview, Review: &snapshot})
	if err != nil {
		t.Fatal(err)
	}
	// Retargeting after preflight must be refused even with unchanged head/token.
	stale := snapshot
	reviews.snapshot.Target.Branch.Name = "unauthorized-target"
	merge := codeapi.MergeRequest{RequestID: "merge-intent", Expected: stale, Strategy: codeapi.MergeCommit}
	if _, err := reviews.Merge(ctx, merge); !errors.Is(err, codeapi.ErrConflict) || reviews.mergeWrites != 0 {
		t.Fatalf("stale target admitted: %v, writes=%d", err, reviews.mergeWrites)
	}
	reviews.snapshot.Target.Branch = stale.Target.Branch
	// The same target's tip may advance. An author conclusion survives; an exact
	// target-input conclusion does not. The receipt must contain the REAL input.
	reviews.snapshot.Target.Version = version("advanced-target")
	if reviews.snapshot.SameVersion(stale) || !reviews.snapshot.SameCandidate(stale) {
		t.Fatal("target tip drift confused with candidate/target identity drift")
	}
	// Model a successful write with a lost response. Recovery reads the original
	// intent and result, rather than performing another merge or closing a task.
	if _, err := reviews.Merge(ctx, merge); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal("expected lost merge response:", err)
	}
	result, err := reviews.InspectMerge(ctx, merge)
	if err != nil || result.State != codeapi.MergeApplied || result.Result == nil || result.AuthorHead != publication.Head.Version || *result.Result == result.AuthorHead || result.TargetBefore != reviews.snapshot.Target.Version || result.TargetBefore == stale.Target.Version || reviews.mergeWrites != 1 {
		t.Fatalf("unknown recovery: %+v, %v, writes=%d", result, err, reviews.mergeWrites)
	}
	authorSubject := codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: stale, Version: stale.Head}
	resultSubject := codeapi.VerificationSubject{Stage: codeapi.VerifyResult, Snapshot: result.Snapshot, Version: *result.Result, MergeRequestID: result.RequestID}
	if authorSubject.SameSubject(resultSubject) || resultSubject.SameSubject(authorSubject) || !resultSubject.SameSubject(resultSubject) {
		t.Fatal("author acceptance substituted for exact result acceptance")
	}
	for name, change := range map[string]func(*codeapi.VerificationSubject){
		"result": func(s *codeapi.VerificationSubject) { s.Version.ID = "later-tip" },
		"merge":  func(s *codeapi.VerificationSubject) { s.MergeRequestID = "other-merge" },
		"stage":  func(s *codeapi.VerificationSubject) { s.Stage = codeapi.VerifyAuthor },
	} {
		t.Run(name, func(t *testing.T) {
			changed := resultSubject
			change(&changed)
			if resultSubject.SameSubject(changed) {
				t.Fatal("stale result acceptance retained")
			}
		})
	}
	wrongIntent := merge
	wrongIntent.RequestID = "replacement-intent"
	if _, err := reviews.InspectMerge(ctx, wrongIntent); !errors.Is(err, codeapi.ErrOutcomeUnknown) || reviews.mergeWrites != 1 {
		t.Fatal("recovery substituted a different intent or performed a write:", err)
	}
	if prepared.Base != target.Version || grant.Fact != nil || grant.Responsibility != taskapi.ResponsibilityHeld {
		t.Fatal("rework/merge must not rewrite the initial base or assert task completion")
	}
	if _, err := code.Contains(ctx, codeapi.ContainmentRequest{Version: *result.Result, Required: []codeapi.VersionRef{publication.Head.Version}}); !errors.Is(err, codeapi.ErrUnsupported) {
		t.Fatal("fixture must not assert native ancestry:", err)
	}
	// Landing may end native liveness. Formal completion still uses the original
	// private responsibility, rather than an edit grant or a replacement acquire.
	authority.observation.Responsibility = taskapi.ResponsibilityEnded
	authority.observation.Allowed = nil
	completion := taskapi.CompletionRequest{Task: task, RequestID: "complete-intent", ClaimRef: grant.ClaimRef, Merge: result}
	authority.failCompletion = true
	if _, err := authority.Complete(ctx, completion); !errors.Is(err, taskapi.ErrUnavailable) || reviews.mergeWrites != 1 {
		t.Fatal("completion failure must preserve the successful merge:", err)
	}
	authority.failCompletion = false
	if _, err := authority.Complete(ctx, completion); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal("expected lost completion response:", err)
	}
	completed, err := authority.InspectCompletion(ctx, completion)
	if err != nil || completed.Fact.Ref != task || completed.Fact.State != taskapi.Completed || completed.MergeRequestID != result.RequestID || authority.completionWrites != 1 || reviews.mergeWrites != 1 {
		t.Fatalf("completion recovery: %+v, %v", completed, err)
	}
	for name, change := range map[string]func(*taskapi.CompletionRequest){
		"request": func(q *taskapi.CompletionRequest) { q.RequestID = "new-intent" },
		"task":    func(q *taskapi.CompletionRequest) { q.Task.NativeID = "other-task" },
		"owner":   func(q *taskapi.CompletionRequest) { q.ClaimRef = "replacement-owner" },
		"merge":   func(q *taskapi.CompletionRequest) { q.Merge.RequestID = "another-merge" },
		"result":  func(q *taskapi.CompletionRequest) { v := version("other-result"); q.Merge.Result = &v },
	} {
		t.Run(name, func(t *testing.T) {
			wrong := completion
			change(&wrong)
			if _, err := authority.InspectCompletion(ctx, wrong); err == nil {
				t.Fatal("substituted completion identity accepted")
			}
		})
	}
	authority.observation.Fact = &taskapi.Task{Ref: task, State: taskapi.Open} // external reopen
	if _, err := authority.InspectCompletion(ctx, completion); !errors.Is(err, taskapi.ErrConflict) || authority.completionWrites != 1 {
		t.Fatal("recovery overwrote an external reopen:", err)
	}
	// Even if a later lifecycle is completed again, the old owner cannot claim
	// that completion as its own recovered result.
	authority.observation.Fact.State = taskapi.Completed
	authority.observation.ClaimRef = "new-lifecycle-owner"
	if _, err := authority.InspectCompletion(ctx, completion); !errors.Is(err, taskapi.ErrOwnershipLost) || authority.completionWrites != 1 {
		t.Fatal("recovery adopted completion from a replacement lifecycle:", err)
	}
}

func TestReviewSnapshotUsesOpaqueTokenAndExactIdentities(t *testing.T) {
	repo := codeapi.RepositoryRef{Provider: "code", Instance: "storage", RepositoryID: "repository"}
	snapshot := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: "reviews", Instance: "reviews", Scope: "space", NativeID: "id", Repository: repo}, Head: codeapi.VersionRef{Repository: repo, ID: "source"}, Target: codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: repo, Name: "epic"}, Version: codeapi.VersionRef{Repository: repo, ID: "target"}}, Token: "etag:opaque/a", State: codeapi.ReviewOpen, ObservedAt: time.Now()}
	later := snapshot
	later.ObservedAt = later.ObservedAt.Add(time.Minute)
	if !snapshot.SameVersion(later) {
		t.Fatal("re-observation changed version identity")
	}
	for name, change := range map[string]func(*codeapi.ReviewSnapshot){
		"token":      func(s *codeapi.ReviewSnapshot) { s.Token = "etag:opaque/b" },
		"head":       func(s *codeapi.ReviewSnapshot) { s.Head.ID = "new-source" },
		"target":     func(s *codeapi.ReviewSnapshot) { s.Target.Version.ID = "new-target" },
		"branch":     func(s *codeapi.ReviewSnapshot) { s.Target.Branch.Name = "other" },
		"scope":      func(s *codeapi.ReviewSnapshot) { s.Review.Scope = "other" },
		"repository": func(s *codeapi.ReviewSnapshot) { s.Review.Repository.RepositoryID = "other" },
		"state":      func(s *codeapi.ReviewSnapshot) { s.State = codeapi.ReviewClosed },
		"empty":      func(s *codeapi.ReviewSnapshot) { s.Token = "" },
	} {
		t.Run(name, func(t *testing.T) {
			changed := snapshot
			change(&changed)
			if snapshot.SameVersion(changed) || (name != "target" && snapshot.SameCandidate(changed)) {
				t.Fatal("changed input retained old conclusion")
			}
		})
	}
}

type repositoryFixture struct {
	request codeapi.PrepareRequest
	head    codeapi.VersionRef
	now     time.Time
}

func (f *repositoryFixture) Prepare(_ context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	if q.RequestID != f.request.RequestID || q.Directory != f.request.Directory || q.Base != f.request.Base || q.Branch != f.request.Branch {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	return codeapi.Preparation{RequestID: q.RequestID, Branch: q.Branch, Base: q.Base, Required: q.Required, ObservedAt: f.now}, nil
}
func (f *repositoryFixture) InspectPreparation(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	return f.Prepare(ctx, q) // Read fixed fixture facts; no mutation.
}
func (f *repositoryFixture) Publish(_ context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	if q.Branch != f.request.Branch || q.Directory != f.request.Directory || q.ExpectedHead != f.head {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	return codeapi.Publication{RequestID: q.RequestID, Head: codeapi.BranchHead{Branch: q.Branch, Version: f.head}, ObservedAt: f.now}, nil
}
func (f *repositoryFixture) InspectPublication(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	return f.Publish(ctx, q) // Read fixed fixture facts; no mutation.
}
func (f *repositoryFixture) ReadBranch(_ context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	if q != f.request.Branch {
		return codeapi.BranchObservation{}, codeapi.ErrConflict
	}
	return codeapi.BranchObservation{Head: codeapi.BranchHead{Branch: q, Version: f.head}, ObservedAt: f.now}, nil
}
func (f *repositoryFixture) InspectVersion(_ context.Context, q codeapi.VersionRef) (codeapi.VersionObservation, error) {
	if q != f.head {
		return codeapi.VersionObservation{}, codeapi.ErrUnavailable
	}
	return codeapi.VersionObservation{Version: q, TreeID: "fixture-tree", ObservedAt: f.now}, nil
}
func (f *repositoryFixture) Contains(context.Context, codeapi.ContainmentRequest) (codeapi.Containment, error) {
	// Real repository ancestry is explicitly deferred; no fake positive proof.
	return codeapi.Containment{}, codeapi.ErrUnsupported
}

type reviewFixture struct {
	ref         codeapi.ReviewRef
	target      codeapi.BranchHead
	snapshot    codeapi.ReviewSnapshot
	now         time.Time
	mergeWrites int
	result      codeapi.MergeResult
}

func (f *reviewFixture) Create(_ context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	if q.Existing != nil || q.Target != f.target.Branch || q.Publication.Head.Version.Repository != f.ref.Repository || f.snapshot.Token != "" {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	f.snapshot = codeapi.ReviewSnapshot{Review: f.ref, Head: q.Publication.Head.Version, Target: f.target, Token: "etag:opaque/a", State: codeapi.ReviewOpen, ObservedAt: f.now}
	return f.snapshot, nil
}
func (f *reviewFixture) Update(_ context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	if q.Existing == nil || !f.snapshot.SameVersion(*q.Existing) || q.Target != f.snapshot.Target.Branch || q.Publication.Head.Version.Repository != f.ref.Repository {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	f.snapshot.Head = q.Publication.Head.Version
	f.snapshot.Token = "etag:opaque/b"
	return f.snapshot, nil
}
func (f *reviewFixture) InspectWrite(context.Context, codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	return codeapi.ReviewSnapshot{}, codeapi.ErrOutcomeUnknown // Fixture has no durable create index.
}
func (f *reviewFixture) Read(_ context.Context, q codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	if q != f.ref {
		return codeapi.ReviewObservation{}, codeapi.ErrConflict
	}
	return codeapi.ReviewObservation{Snapshot: f.snapshot, MergeAllowed: f.snapshot.State == codeapi.ReviewOpen}, nil
}
func (f *reviewFixture) Merge(_ context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	if !f.snapshot.SameCandidate(q.Expected) || q.Strategy != codeapi.MergeCommit || f.result.RequestID != "" {
		return codeapi.MergeResult{}, codeapi.ErrConflict
	}
	f.mergeWrites++
	version := codeapi.VersionRef{Repository: f.ref.Repository, ID: "actual-merge-result"}
	f.result = codeapi.MergeResult{RequestID: q.RequestID, State: codeapi.MergeApplied, Snapshot: q.Expected, AuthorHead: q.Expected.Head, TargetBefore: f.snapshot.Target.Version, Result: &version, ObservedAt: f.now}
	f.snapshot.State = codeapi.ReviewMerged
	return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
}
func (f *reviewFixture) InspectMerge(_ context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	if q.RequestID != f.result.RequestID || q.Strategy != codeapi.MergeCommit || !q.Expected.SameVersion(f.result.Snapshot) {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	return f.result, nil
}

// The fixture starts with one fixed owner and has no native lease/submission.
// Only the test calls it; it is not proof of production atomic exclusion.
type authorityFixture struct {
	observation      taskapi.AuthorityObservation
	transition       taskapi.AuthorityTransition
	completion       taskapi.CompletionRequest
	completionWrites int
	failCompletion   bool
}

func (f *authorityFixture) Acquire(context.Context, taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	return taskapi.AuthorityObservation{}, taskapi.ErrConflict // Already exclusively held.
}
func (f *authorityFixture) Observe(context.Context, taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	return f.observation, nil
}
func (f *authorityFixture) Maintain(context.Context, taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	return taskapi.AuthorityObservation{}, taskapi.ErrUnsupported // Observe, no lease renewal.
}
func (f *authorityFixture) Transition(_ context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	if q.Task != f.observation.Task || q.ClaimRef != f.observation.ClaimRef || !f.observation.Allows(q.Action, f.observation.ObservedAt) {
		return taskapi.AuthorityObservation{}, taskapi.ErrOwnershipLost
	}
	f.transition = q
	switch q.Action {
	case taskapi.EnterReview:
		if q.Review == nil || q.Review.State != codeapi.ReviewOpen {
			return taskapi.AuthorityObservation{}, taskapi.ErrInvalid
		}
		f.observation.Allowed = []taskapi.AuthorityAction{taskapi.ResumeEditing, taskapi.MergeReview, taskapi.ReleaseResponsibility}
	case taskapi.ResumeEditing:
		f.observation.Allowed = []taskapi.AuthorityAction{taskapi.EditCode, taskapi.EnterReview, taskapi.ReleaseResponsibility}
	case taskapi.ReleaseResponsibility:
		f.observation.Responsibility = taskapi.ResponsibilityEnded
		f.observation.Allowed = nil
	default:
		return taskapi.AuthorityObservation{}, taskapi.ErrUnsupported
	}
	return f.observation, nil
}

func (f *authorityFixture) InspectTransition(_ context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	if q.RequestID != f.transition.RequestID || q.ClaimRef != f.transition.ClaimRef || q.Action != f.transition.Action || q.Task != f.transition.Task || q.Review == nil || f.transition.Review == nil || !q.Review.SameVersion(*f.transition.Review) {
		return taskapi.AuthorityObservation{}, taskapi.ErrOutcomeUnknown
	}
	return f.observation, nil
}

func (f *authorityFixture) Complete(_ context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	if q.Task != f.observation.Task || q.ClaimRef != f.observation.ClaimRef {
		return taskapi.CompletionObservation{}, taskapi.ErrOwnershipLost
	}
	if q.RequestID == "" || q.Merge.State != codeapi.MergeApplied || q.Merge.Result == nil || f.completionWrites != 0 {
		return taskapi.CompletionObservation{}, taskapi.ErrInvalid
	}
	if f.failCompletion {
		return taskapi.CompletionObservation{}, taskapi.ErrUnavailable // Known no write.
	}
	f.completion = q
	f.completionWrites++
	f.observation.Fact = &taskapi.Task{Ref: q.Task, State: taskapi.Completed}
	return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
}

func (f *authorityFixture) InspectCompletion(_ context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	want := f.completion
	if f.completionWrites == 0 || q.RequestID != want.RequestID || q.Task != want.Task || q.ClaimRef != want.ClaimRef || q.Merge.RequestID != want.Merge.RequestID || !q.Merge.Snapshot.SameVersion(want.Merge.Snapshot) || q.Merge.State != want.Merge.State || q.Merge.AuthorHead != want.Merge.AuthorHead || q.Merge.TargetBefore != want.Merge.TargetBefore || q.Merge.Result == nil || *q.Merge.Result != *want.Merge.Result {
		return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
	}
	if q.Task != f.observation.Task || q.ClaimRef != f.observation.ClaimRef || f.observation.Responsibility == taskapi.ResponsibilityLost {
		return taskapi.CompletionObservation{}, taskapi.ErrOwnershipLost
	}
	if f.observation.Responsibility == taskapi.ResponsibilityUnknown {
		return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
	}
	if f.observation.Fact == nil || f.observation.Fact.State != taskapi.Completed {
		return taskapi.CompletionObservation{}, taskapi.ErrConflict
	}
	return taskapi.CompletionObservation{RequestID: q.RequestID, Task: q.Task, MergeRequestID: q.Merge.RequestID, Fact: *f.observation.Fact, ObservedAt: f.observation.ObservedAt}, nil
}
