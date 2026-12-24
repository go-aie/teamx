package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func diamondScope(d Definition) taskapi.Observation {
	tasks := make([]taskapi.Task, 6)
	for i := range tasks {
		v := d.Root
		v.NativeID = fmt.Sprint(i)
		tasks[i] = taskapi.Task{Ref: v, State: taskapi.Completed}
	}
	tasks[0].Kind = "epic"
	tasks[4].Ref = d.Integration
	tasks[4].State = taskapi.Open
	tasks[1].Parent = &tasks[5].Ref
	tasks[5].Parent = &tasks[0].Ref
	for _, edge := range [][2]int{{2, 1}, {3, 1}, {4, 3}, {4, 2}} {
		c := &tasks[edge[0]]
		c.Relations = append(c.Relations, taskapi.Relation{Kind: "blocked_by", Target: &tasks[edge[1]].Ref, State: taskapi.Completed})
	}
	return taskapi.Observation{Root: tasks[0].Ref, Tasks: tasks, ObservedAt: time.Now().UTC()}
}

func TestFinalScopeLaunchGraph(t *testing.T) {
	d, _ := codePolicyFixture()
	for _, tc := range []struct {
		name, want string
		change     func([]taskapi.Task)
	}{
		{"diamond", "", func([]taskapi.Task) {}},
		{"redundant", "", func(ts []taskapi.Task) { ts[4].Relations = append(ts[4].Relations, ts[2].Relations[0]) }},
		{"isolated", "#2", func(ts []taskapi.Task) { ts[4].Relations = ts[4].Relations[:1] }},
		{"cycle", "#1 → #2 → #1", func(ts []taskapi.Task) { ts[1].Relations = ts[4].Relations[1:] }},
		{"self", "#2 → #2", func(ts []taskapi.Task) { ts[2].Relations = ts[4].Relations[1:] }},
		{"unresolved", "解析", func(ts []taskapi.Task) { ts[2].Relations[0].Target = nil }},
		{"outside", "范围", func(ts []taskapi.Task) { v := ts[1].Ref; v.Scope = "other"; ts[3].Relations[0].Target = &v }},
		{"duplicate", "重复", func(ts []taskapi.Task) { ts[3].Ref = ts[2].Ref }},
		{"duplicate edge", "重复", func(ts []taskapi.Task) { ts[4].Relations[1] = ts[4].Relations[0] }},
		{"cancelled", "取消", func(ts []taskapi.Task) { ts[1].State = taskapi.NotPlanned }},
		{"container", "叶子", func(ts []taskapi.Task) { ts[5].Parent = &ts[4].Ref }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := diamondScope(d)
			for i := range o.Tasks {
				o.Tasks[i].State = taskapi.Open
			}
			tc.change(o.Tasks)
			err := CheckCodeIntegration(o.Root, d.Integration, o)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatal(err)
			}
		})
	}
	o := diamondScope(d)
	o.Truncated = true
	if !errors.Is(CheckCodeIntegration(o.Root, d.Integration, o), taskapi.ErrUnavailable) {
		t.Fatal("truncated")
	}
	o.Truncated = false
	o.ObservedAt = time.Now().Add(-time.Hour)
	if !errors.Is(CheckCodeIntegration(o.Root, d.Integration, o), taskapi.ErrUnavailable) {
		t.Fatal("stale")
	}
	if err := CheckCodeIntegration(o.Root, taskapi.TaskRef{}, o); err != nil {
		t.Fatal(err)
	}
}

func TestFinalScopeDirectLimit(t *testing.T) {
	d, _ := codePolicyFixture()
	o := diamondScope(d)
	for i := 0; i < 31; i++ {
		v := d.Root
		v.NativeID = fmt.Sprintf("extra-%d", i)
		o.Tasks = append(o.Tasks, taskapi.Task{Ref: v, State: taskapi.Open})
		o.Tasks[4].Relations = append(o.Tasks[4].Relations, taskapi.Relation{Kind: "blocked_by", Target: &v})
		err := CheckCodeIntegration(o.Root, d.Integration, o)
		if (err != nil) != (i == 30) {
			t.Fatal(i+3, err)
		}
	}
}

type finalProofRepository struct {
	codeapi.Repository
	targetOverride string
	calls          []codeapi.ContainmentRequest
	alter          func(*codeapi.Containment)
}

func (f *finalProofRepository) ReadBranch(ctx context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	o, err := f.Repository.ReadBranch(ctx, q)
	if f.targetOverride != "" {
		o.Head.Version.ID = f.targetOverride
	}
	return o, err
}

func (f *finalProofRepository) Contains(_ context.Context, q codeapi.ContainmentRequest) (codeapi.Containment, error) {
	f.calls = append(f.calls, q)
	p := codeapi.Containment{ContainmentRequest: q, Contains: true, ObservedAt: time.Now().UTC()}
	if f.alter != nil {
		f.alter(&p)
	}
	return p, nil
}

func TestFinalScopeContainmentBatches(t *testing.T) {
	repo := &finalProofRepository{}
	r := &Runner{host: ExecutionHost{Code: &CodeServices{Repository: repo}}}
	var deps []CodeDependency
	for i := range 32 {
		deps = append(deps, CodeDependency{Result: codeapi.VersionRef{ID: fmt.Sprint(i)}})
	}
	deps = append(deps, deps[0])
	result, head := codeapi.VersionRef{ID: "actual"}, codeapi.VersionRef{ID: "fixed"}
	check := func() error { repo.calls = nil; return r.checkContainment(t.Context(), "target", head, deps, &result) }
	if err := check(); err != nil || len(repo.calls) != 2 || len(repo.calls[0].Required) != 32 || len(repo.calls[1].Required) != 1 || repo.calls[0].Version != head || repo.calls[1].Version != head || repo.calls[1].Required[0] != deps[31].Result {
		t.Fatal(err, repo.calls)
	}
	for _, change := range []func(*codeapi.Containment){
		func(p *codeapi.Containment) { p.Contains = false },
		func(p *codeapi.Containment) { p.ObservedAt = time.Time{} },
		func(p *codeapi.Containment) { p.Version.ID = "moving" },
		func(p *codeapi.Containment) { p.Required[0].ID = "different" },
	} {
		repo.alter = func(p *codeapi.Containment) {
			if len(repo.calls) == 2 {
				change(p)
			}
		}
		if check() == nil {
			t.Fatal("accepted invalid second batch")
		}
	}
}

func TestResultAncestryReusesOnlyProvenVersions(t *testing.T) {
	repo := &finalProofRepository{}
	r := &Runner{host: ExecutionHost{Code: &CodeServices{Repository: repo}}}
	version := func(id string) codeapi.VersionRef {
		return codeapi.VersionRef{Repository: codeapi.RepositoryRef{RepositoryID: "repo"}, ID: id}
	}
	result, target := version("result"), version("advanced")
	m := codeapi.MergeResult{Result: &result, TargetBefore: version("parent"), AuthorHead: version("author")}
	deps := []CodeDependency{{Result: m.TargetBefore}, {Result: m.AuthorHead}, {Result: version("other")}}
	deps[2].Delivery.Task.NativeID = "17"
	check := func() error {
		repo.calls = nil
		return r.checkResultAncestry(t.Context(), m, target, deps)
	}
	if err := check(); err != nil || len(repo.calls) != 2 ||
		repo.calls[0].Version != result || !slices.Equal(repo.calls[0].Required, []codeapi.VersionRef{deps[2].Result}) ||
		repo.calls[1].Version != target || !slices.Equal(repo.calls[1].Required, []codeapi.VersionRef{result}) {
		t.Fatal(err, repo.calls)
	}
	repo.alter = func(p *codeapi.Containment) { p.Contains = false }
	if err := check(); !errors.Is(err, codeapi.ErrConflict) || !strings.Contains(err.Error(), "#17") || len(repo.calls) != 1 {
		t.Fatal("missing dependency", err, repo.calls)
	}
	repo.alter = nil
	deps[2].Result = m.TargetBefore
	deps[2].Result.Repository.Instance = "foreign"
	if err := check(); !errors.Is(err, codeapi.ErrConflict) || len(repo.calls) != 0 {
		t.Fatal("same ID in different repository", err, repo.calls)
	}
}

func setFinalScopeInputs(e *Execution, deps ...CodeDependency) {
	p := e.CodePreparation
	p.Dependencies = deps
	for _, dep := range deps {
		p.Request.Required = append(p.Request.Required, dep.Result)
		e.Dependencies = append(e.Dependencies, dep.Delivery)
	}
	p.Receipt.Required = slices.Clone(p.Request.Required)
	e.Delivery.Dependencies = slices.Clone(e.Dependencies)
}

type recordingProofRepository struct {
	codeapi.Repository
	calls []codeapi.ContainmentRequest
}

func (r *recordingProofRepository) Contains(ctx context.Context, q codeapi.ContainmentRequest) (codeapi.Containment, error) {
	r.calls = append(r.calls, q)
	return r.Repository.Contains(ctx, q)
}

// Model separate archived automatic assignments using a completed Git fixture
// as the receipt template. The final runner uses the older reviewed format.
func TestFinalScopeDiamondRecovery(t *testing.T) {
	upstream, _, _, _, delivery := automaticFixture(t)
	deliverAutomatic(t, upstream, delivery)
	if err := upstream.r.SubmitAutomatic(t.Context(), "submit"); err != nil {
		t.Fatal(err)
	}
	if err := upstream.r.MergeAutomatic(t.Context(), "merge"); err != nil {
		t.Fatal(err)
	}
	ordinary := &recordingProofRepository{Repository: upstream.r.host.Code.Repository}
	upstream.r.host.Code.Repository = ordinary
	if err := upstream.r.FinishAutomatic(t.Context(), "finish"); err != nil {
		t.Fatal(err)
	}
	template := upstream.r.Snapshot()
	// With no dependencies and an unchanged target, only the two parent
	// proofs remain, once before closing the task and once afterwards.
	receipt := template.appliedMerge().Receipt
	if len(ordinary.calls) != 2 {
		t.Fatalf("unexpected ordinary task proofs: %+v", ordinary.calls)
	}
	for _, q := range ordinary.calls {
		if q.Version != *receipt.Result || !slices.Equal(q.Required, []codeapi.VersionRef{receipt.AuthorHead, receipt.TargetBefore}) {
			t.Fatal(q)
		}
	}
	h, reviews := finalReviewFixture(t)
	r := h.r
	o := diamondScope(r.definition)
	d := r.definition
	d.CodePolicy.SubtaskMergeMode = SubtaskMergeAuto
	d.Root = o.Root
	d.Tasks = nil
	for _, task := range o.Tasks {
		d.Tasks = append(d.Tasks, task.Ref)
	}
	var runs []Execution
	var deps []CodeDependency
	for i := 1; i <= 3; i++ {
		e := cloneExecution(template)
		e.Assignment.Task = o.Tasks[i].Ref
		e.Assignment.ID = fmt.Sprint("assignment-", i)
		p, m, c := e.CodePreparation, e.appliedMerge(), e.CodeCompletion
		p.Assignment, m.Assignment, c.Assignment = e.Assignment, e.Assignment, e.Assignment
		e.currentCodeReviewRecord().Assignment = e.Assignment
		e.currentCodePublication().Assignment = e.Assignment
		c.Request.Task, c.Receipt.Task, c.Receipt.Fact.Ref = e.Assignment.Task, e.Assignment.Task, e.Assignment.Task
		if i > 1 {
			setFinalScopeInputs(&e, deps[0])
		}
		m.Receipt.Result.ID = fmt.Sprint("result-", i)
		c.Request.Merge = *m.Receipt
		m.Basis.DeliveryDigest = DeliveryDigest(e.Assignment.Task, e.Delivery)
		f := e.FinishReceipts["finish"]
		f.Basis.DeliveryDigest = m.Basis.DeliveryDigest
		f.Basis.Result = *m.Receipt.Result
		e.FinishReceipts["finish"] = f
		runs = append(runs, cloneExecution(e))
		dep, err := completedDependency(d, e.Assignment.Task, &e)
		if err != nil {
			t.Fatal(err)
		}
		deps = append(deps, dep)
	}
	direct := []CodeDependency{deps[2], deps[1]}
	versions, err := DependencyVersions(d, o.Tasks[4], o, runs)
	if err != nil || !slices.Equal(versions, []taskapi.DependencyVersion{direct[0].Delivery, direct[1].Delivery}) {
		t.Fatal(versions, err)
	}
	repo := &finalProofRepository{Repository: r.host.Code.Repository}
	r.mu.Lock()
	r.definition = d
	r.host.Code.Dependencies = direct
	r.host.Code.Repository = repo
	r.host.Code.ReadExecutions = func(context.Context) ([]Execution, error) { return runs, nil }
	authority := &completionAuthority{Authority: r.host.Code.Authority, h: h}
	r.host.Code.Closure.SafeTaskCompletion = true
	r.host.Code.Authority = authority
	r.facts = diamondFacts{codeDependencyFacts{scope: o}, authority}
	setFinalScopeInputs(&r.record, direct...)
	r.mu.Unlock()
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	submitCodeFixture(t, h, "handoff", "ready")
	acceptCodeFixture(t, h, "accepted", "accepted")
	want := []codeapi.VersionRef{deps[0].Result, deps[2].Result, deps[1].Result}
	if len(repo.calls) == 0 || !slices.Equal(repo.calls[len(repo.calls)-1].Required, want) || !slices.Equal(r.Snapshot().Dependencies, versions) {
		t.Fatal(repo.calls)
	}
	input := MergeInput{DeliveryID: r.Snapshot().DeliveryID, AcceptanceID: "accepted"}
	runs = append(runs, Execution{Assignment: runs[0].Assignment})
	if err := runMerge(t, h, input); err == nil || reviews.writes.Load() != 0 {
		t.Fatal("fell back to superseded execution", err)
	}
	runs = runs[:3]
	e := r.Snapshot()
	for _, mutate := range []func(*Execution){
		func(b *Execution) { b.CodePreparation.Dependencies[0].Result.ID = "wrong" },
		func(b *Execution) { b.CodePreparation.Receipt = nil },
		func(b *Execution) { b.CodePreparation.BindingID = "other" },
		func(b *Execution) { b.CodeCompletion.Receipt = nil },
		func(b *Execution) { b.currentCodeReviewRecord().Snapshot.Review.NativeID = "another-pr" },
		func(b *Execution) { b.appliedMerge().Request.Expected.Target.Branch.Name = "other-epic" },
		func(b *Execution) { b.currentCodePublication().Receipt.Head.Version.ID = "another-head" },
	} {
		old := runs[1]
		runs[1] = cloneExecution(old)
		mutate(&runs[1])
		if _, err := r.codeInputs(t.Context(), o, e); err == nil {
			t.Fatal("missing proof")
		}
		runs[1] = old
	}
	rel := o.Tasks[2].Relations
	o.Tasks[2].Relations = nil
	if _, err := r.codeInputs(t.Context(), o, e); err == nil {
		t.Fatal("changed edges")
	}

	o.Tasks[2].Relations = rel
	acceptCodeFixture(t, h, "rechecked", "accepted")
	input.AcceptanceID = "rechecked"
	if err := runMerge(t, h, input); err != nil {
		t.Fatal(err)
	}
	completionRestart(t, h)
	r = h.r
	merged := r.Snapshot().resultSubject().Version
	targetRequired := []codeapi.VersionRef{merged}
	// The old receipt has no proof. Supply one from the merger clone
	// on inspection. The merged result still needs all graph dependencies.
	id := r.Snapshot().appliedMerge().Request.RequestID
	parents := strings.Fields(reviews.git.git("show", "-s", "--format=%P", merged.ID))
	if len(parents) != 2 {
		t.Fatal(parents)
	}
	reviews.mu.Lock()
	observed := reviews.saved[id]
	observed.DirectParents = &codeapi.MergeParents{Result: merged, TargetID: parents[0], AuthorID: parents[1]}
	reviews.saved[id] = observed
	reviews.mu.Unlock()
	repo.calls = nil
	repo.alter = func(p *codeapi.Containment) {
		if len(repo.calls) == 1 {
			p.Contains = false
		}
	}
	if err := r.inspectCodeResult(t.Context(), r.Snapshot()); err == nil || len(repo.calls) != 1 || !slices.Equal(repo.calls[0].Required, want) {
		t.Fatal("missing dependency must block the immutable result", err, repo.calls)
	}
	repo.targetOverride = "different-target-tip"
	repo.calls = nil
	repo.alter = func(p *codeapi.Containment) {
		if len(repo.calls) == 2 {
			p.Contains = false
		}
	}
	err = r.Accept(t.Context(), "reverted", codeReviewer(h), r.Snapshot().Revision, resultAcceptance(t, h))
	var diagnostic *Diagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Outcome != "not_applied" || !strings.Contains(diagnostic.Hint, "当前目标") || authority.writes.Load() != 0 {
		t.Fatal(err)
	}
	if len(repo.calls) != 2 || repo.calls[0].Version != merged || !slices.Equal(repo.calls[0].Required, want) ||
		repo.calls[1].Version.ID != repo.targetOverride || !slices.Equal(repo.calls[1].Required, targetRequired) {
		t.Fatal(repo.calls)
	}
	repo.alter = nil
	repo.calls = nil
	acceptResult(t, h)
	if len(repo.calls) != 2 || !slices.Equal(repo.calls[0].Required, want) || !slices.Equal(repo.calls[1].Required, targetRequired) {
		t.Fatal("advanced target", repo.calls)
	}
	repo.targetOverride = ""
	repo.calls = nil
	if err := finishResult(h); err != nil {
		t.Fatal(err)
	}
	if len(repo.calls) != 2 || reviews.writes.Load() != 1 || authority.writes.Load() != 1 || !r.Snapshot().BusinessCompleted() {
		t.Fatal(len(repo.calls), r.Snapshot().Phase)
	}
	for _, q := range repo.calls {
		if q.Version != merged || !slices.Equal(q.Required, want) {
			t.Fatal(q)
		}
	}
}

type diamondFacts struct {
	codeDependencyFacts
	a *completionAuthority
}

func (f diamondFacts) ReadScope(ctx context.Context, s taskapi.Scope) (taskapi.Observation, error) {
	o, err := f.codeDependencyFacts.ReadScope(ctx, s)
	if f.a.completed.Load() {
		o.Tasks = slices.Clone(o.Tasks)
		o.Tasks[4].State = taskapi.Completed
	}
	return o, err
}

func TestMergeParentQueries(t *testing.T) {
	repo := &finalProofRepository{}
	r := &Runner{host: ExecutionHost{Code: &CodeServices{Repository: repo}}}
	store := codeapi.RepositoryRef{Provider: "test", Instance: "instance", RepositoryID: "repo"}
	version := func(id string) codeapi.VersionRef { return codeapi.VersionRef{Repository: store, ID: id} }
	s := codeapi.ReviewSnapshot{Head: version("author"), Token: "1"}
	s.Target.Version = version("earlier-tip")
	m := CodeMerge{Request: codeapi.MergeRequest{RequestID: "original", Expected: s, Strategy: codeapi.MergeCommit}}
	m.Bindings.Repository.Repository, m.Bindings.Review.Repository = store, store
	tip, target := version("result"), version("actual-target")
	result := codeapi.MergeResult{RequestID: "original", State: codeapi.MergeApplied, Snapshot: s, AuthorHead: s.Head, TargetBefore: target, Result: &tip, ObservedAt: time.Now().UTC()}
	check := func(got codeapi.MergeResult, queries int) {
		t.Helper()
		repo.calls = nil
		if err := r.checkMergeResult(t.Context(), m, got); err != nil || len(repo.calls) != queries {
			t.Fatal(err, repo.calls)
		}
		for _, q := range repo.calls {
			if q.Version != tip || !slices.Equal(q.Required, []codeapi.VersionRef{s.Head, target}) {
				t.Fatal(q)
			}
		}
	}
	check(result, 1)
	proof := codeapi.MergeParents{Result: tip, TargetID: target.ID, AuthorID: s.Head.ID}
	result.DirectParents = &proof
	check(result, 0)
	m.Bindings.Repository.Access.PlatformVersion++
	check(result, 1)
	m.Bindings.Repository.Access.PlatformVersion--
	m.Request.Strategy = "other"
	check(result, 1)
	m.Request.Strategy = codeapi.MergeCommit
	for _, change := range []func(*codeapi.MergeParents){
		func(p *codeapi.MergeParents) { p.Result.Repository.Instance = "elsewhere" },
		func(p *codeapi.MergeParents) { p.Result.ID = "other" },
		func(p *codeapi.MergeParents) { p.TargetID = s.Target.Version.ID },
		func(p *codeapi.MergeParents) { p.AuthorID, p.TargetID = p.TargetID, p.AuthorID },
	} {
		bad := proof
		change(&bad)
		result.DirectParents = &bad
		repo.calls = nil
		if err := r.checkMergeResult(t.Context(), m, result); !errors.Is(err, codeapi.ErrConflict) || len(repo.calls) != 0 {
			t.Fatal("contradictory evidence", err, repo.calls)
		}
	}
	data, err := json.Marshal(result)
	var restored codeapi.MergeResult
	if err != nil || json.Unmarshal(data, &restored) != nil || restored.DirectParents != nil {
		t.Fatal("ephemeral evidence survived restart", err)
	}
	check(restored, 1)
}

func TestFinalScopeSize(t *testing.T) {
	root := taskapi.TaskRef{Provider: "builtin", Instance: "space", Scope: "plan", NativeID: "/set"}
	o := taskapi.Observation{Root: root, ObservedAt: time.Now(), Tasks: []taskapi.Task{{Ref: root, Kind: "epic"}}}
	add := func(id string, deps ...taskapi.TaskRef) taskapi.TaskRef {
		ref := root
		ref.NativeID = id
		task := taskapi.Task{Ref: ref, Parent: &root, Kind: "task", State: taskapi.Open}
		for _, dep := range deps {
			task.Relations = append(task.Relations, taskapi.Relation{Kind: "blocked_by", Target: &dep, State: taskapi.Open})
		}
		o.Tasks = append(o.Tasks, task)
		return ref
	}
	a, b := add("a"), add("b")
	for i := range 252 {
		b = add(fmt.Sprint(i), b)
	}
	final := add("/integration", a, b)
	if err := CheckCodeIntegration(root, final, o); err != nil {
		t.Fatal(err)
	}
	o.Tasks = o.Tasks[:255]
	last := add("last", b)
	final = add("/integration", a, last)
	if err := CheckCodeIntegration(root, final, o); !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	o.Tasks = o.Tasks[:255]
	last = add("last", a, b)
	if err := CheckCodeIntegration(root, last, o); err != nil {
		t.Fatal(err)
	}
}
