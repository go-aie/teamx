package collaboration

import (
	"context"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// CompletedCodeDependencies preserves source delivery commits while adding the
// original Review and actual merged result. No checkpoint-only fallback exists
// for code policy. The host supplies these to the same preparation/containment
// path; readiness continues to belong exclusively to the task source.
func CompletedCodeDependencies(d Definition, t taskapi.Task, scope taskapi.Observation, executions []Execution) ([]CodeDependency, error) {
	if scope.Truncated || !freshCode(scope.ObservedAt) {
		return nil, taskapi.ErrUnavailable
	}
	latest := latestCodeExecutions(executions)
	facts := make(map[taskapi.TaskRef]taskapi.Task, len(scope.Tasks))
	for _, fact := range scope.Tasks {
		facts[fact.Ref] = fact
	}
	var out []CodeDependency
	for _, rel := range t.Relations {
		if rel.Kind != "blocked_by" {
			continue
		}
		if rel.Target == nil || rel.State != taskapi.Completed {
			return nil, codeapi.ErrConflict
		}
		fact := facts[*rel.Target]
		if fact.State != taskapi.Completed || fact.Claimed || fact.Handoff != nil {
			return nil, codeapi.ErrConflict
		}
		dep, err := completedDependency(d, *rel.Target, latest[*rel.Target])
		if err != nil {
			return nil, err
		}
		out = append(out, dep)
	}
	versions := make([]taskapi.DependencyVersion, 0, len(out))
	for _, d := range out {
		versions = append(versions, d.Delivery)
	}
	if !dependencySetMatches(t, versions) {
		return nil, codeapi.ErrConflict
	}
	return out, nil
}

func completedDependency(d Definition, task taskapi.TaskRef, latest *Execution) (CodeDependency, error) {
	if latest == nil || !latest.BusinessCompleted() || !latest.CanArchive() || latest.CodeCompletion == nil || latest.CodeCompletion.State != "applied" || latest.CodeCompletion.Receipt == nil || latest.Delivery == nil || latest.CodePreparation == nil || latest.CodePreparation.Receipt == nil {
		return CodeDependency{}, taskapi.ErrOutcomeUnknown
	}
	m := latest.appliedMerge()
	if !latest.completedCodeBasis(d) {
		return CodeDependency{}, codeapi.ErrConflict
	}
	return CodeDependency{Delivery: taskapi.DependencyVersion{Task: task, Commit: latest.Delivery.Commit}, Result: *m.Receipt.Result, Review: m.Receipt.Snapshot.Review}, nil
}

func latestCodeExecutions(runs []Execution) map[taskapi.TaskRef]*Execution {
	latest := make(map[taskapi.TaskRef]*Execution, len(runs))
	for i := range runs {
		latest[runs[i].Assignment.Task] = &runs[i]
	}
	return latest
}

// Resolve every task before deduplicating repository versions. The last
// responsibility wins even when its records are missing or incomplete.
func (g *codeGraph) prove(d Definition, runs []Execution, binding string) (map[taskapi.TaskRef]CodeDependency, error) {
	latest := latestCodeExecutions(runs)
	proven := map[taskapi.TaskRef]CodeDependency{}
	for _, v := range g.ancestors {
		t, e := g.tasks[v], latest[v]
		if t.State != taskapi.Completed || t.Claimed || t.Handoff != nil {
			return nil, graphConflict("前置 #%s 尚未完成或仍有责任", v.NativeID)
		}
		dep, err := completedDependency(d, v, e)
		if err != nil {
			return nil, graphConflict("前置 #%s 缺少有效的交付、合入或完成回执", v.NativeID)
		}
		if binding == "" {
			binding = e.CodePreparation.BindingID
		}
		if err := e.checkAncestorReceipts(d.CodePolicy, binding, dep); err != nil {
			return nil, err
		}
		if err := checkPreparedEdges(t, e, proven); err != nil {
			return nil, err
		}
		proven[v] = dep
	}
	return proven, nil
}

// The saved merge and preparation are historical. Compare their original
// identities and versions without asking a moving branch to reconstruct them.
func (e *Execution) checkAncestorReceipts(policy *CodePolicy, binding string, dep CodeDependency) error {
	m, p := e.appliedMerge(), e.CodePreparation
	review, pub := e.currentCodeReviewRecord(), e.currentCodePublication()
	id, b := e.Assignment.Task.NativeID, policy.Bindings
	if review == nil || pub == nil || binding == "" ||
		p.Assignment != e.Assignment || review.Assignment != e.Assignment || pub.Assignment != e.Assignment ||
		p.BindingID != binding || m.BindingID != binding || review.BindingID != binding || pub.BindingID != binding ||
		p.Bindings != b || m.Bindings != b || review.Bindings != b || pub.Bindings != b {
		return graphConflict("前置 #%s 缺少原执行记录或绑定不符", id)
	}
	repo, pr := b.Repository.Repository, dep.Review
	delivery := e.Delivery
	if !codeText(delivery.PublicationID) || review.Input.PublicationID != delivery.PublicationID || pub.Request.RequestID != delivery.PublicationID ||
		pub.Receipt.Head.Version != m.Receipt.AuthorHead || pub.Receipt.Head.Branch != p.Request.Branch ||
		delivery.Branch != p.Request.Branch.Name || p.Request.Branch.Repository != repo || p.Request.Base.Repository != repo || delivery.Base != p.Request.Base.ID ||
		!codeText(e.DeliveryID) || m.Input.DeliveryID != e.DeliveryID || !codeText(delivery.Commit) {
		return graphConflict("前置 #%s 的原发布与交付不符", id)
	}
	expected := m.Request.Expected
	if pr.Provider != b.Review.Provider || pr.Instance != b.Review.Instance || pr.Scope != b.Review.Scope || pr.Repository != repo || !codeText(pr.NativeID) ||
		delivery.ReviewID != pr.NativeID || delivery.ReviewSnapshot == nil || !expected.SameCandidate(*delivery.ReviewSnapshot) ||
		!review.Snapshot.SameCandidate(expected) || expected.Target.Branch != policy.Epic || expected.Target.Version.Repository != repo || !codeText(expected.Target.Version.ID) {
		return graphConflict("前置 #%s 的评审或 Epic 目标不符", id)
	}
	receipt := m.Receipt
	if m.Request.Strategy != codeapi.MergeCommit || receipt.State != codeapi.MergeApplied ||
		!codeText(m.Request.RequestID) || receipt.RequestID != m.Request.RequestID || !receipt.Snapshot.SameVersion(expected) ||
		receipt.AuthorHead != expected.Head || receipt.AuthorHead.Repository != repo || dep.Result.Repository != repo || !codeText(dep.Result.ID) ||
		receipt.TargetBefore.Repository != repo || !codeText(receipt.TargetBefore.ID) {
		return graphConflict("前置 #%s 的合入版本与原回执不符", id)
	}
	return nil
}

func checkPreparedEdges(t taskapi.Task, e *Execution, proven map[taskapi.TaskRef]CodeDependency) error {
	p := e.CodePreparation
	if p == nil || p.State != "prepared" || p.Receipt == nil || p.Receipt.RequestID != p.Request.RequestID || p.Receipt.Base != p.Request.Base || p.Receipt.Branch != p.Request.Branch ||
		!slices.Equal(p.Receipt.Required, p.Request.Required) || len(p.Request.Required) != len(p.Dependencies) || len(e.Dependencies) != len(p.Dependencies) ||
		!dependencySetMatches(t, e.Dependencies) || e.Delivery != nil && !slices.Equal(e.Delivery.Dependencies, e.Dependencies) {
		return graphConflict("任务 #%s 的前置关系已变化或缺少准备回执", t.Ref.NativeID)
	}
	seen := map[taskapi.TaskRef]bool{}
	for i, dep := range p.Dependencies {
		v := dep.Delivery.Task
		if parent, ok := proven[v]; !ok || seen[v] || parent != dep || p.Request.Required[i] != dep.Result || !slices.Contains(e.Dependencies, dep.Delivery) {
			return graphConflict("任务 #%s 使用的 #%s 版本与原回执不符", t.Ref.NativeID, v.NativeID)
		}
		seen[v] = true
	}
	return nil
}

func (r *Runner) codeInputs(ctx context.Context, scope taskapi.Observation, e Execution) ([]CodeDependency, error) {
	c := r.host.Code
	if r.assignment.Task != r.definition.Integration {
		return c.Dependencies, nil
	}
	g, err := buildCodeGraph(r.definition, scope)
	if err != nil {
		return nil, err
	}
	var runs []Execution
	if len(g.ancestors) > 0 {
		if c.ReadExecutions == nil {
			return nil, taskapi.ErrUnavailable
		}
		runs, err = c.ReadExecutions(ctx)
		if err != nil {
			return nil, err
		}
	}
	proven, err := g.prove(r.definition, runs, c.BindingID)
	if err != nil {
		return nil, err
	}
	deps := make([]CodeDependency, 0, len(g.ancestors))
	for _, v := range g.ancestors {
		deps = append(deps, proven[v])
	}
	t := g.tasks[r.assignment.Task]
	if e.CodePreparation != nil {
		if e.CodePreparation.Assignment != r.assignment || e.CodePreparation.Bindings != c.Bindings || e.CodePreparation.BindingID != c.BindingID {
			return nil, graphConflict("最终任务 #%s 的原准备绑定不符", t.Ref.NativeID)
		}
		if err := checkPreparedEdges(t, &e, proven); err != nil {
			return nil, err
		}
	} else if e.Delivery != nil {
		return nil, graphConflict("最终任务 #%s 缺少准备回执", t.Ref.NativeID)
	}
	if len(g.edges[t.Ref]) != len(c.Dependencies) {
		return nil, graphConflict("最终任务 #%s 的直接前置已变化", t.Ref.NativeID)
	}
	for _, dep := range c.Dependencies {
		if proven[dep.Delivery.Task] != dep {
			return nil, graphConflict("最终任务 #%s 的前置 #%s 版本已变化", t.Ref.NativeID, dep.Delivery.Task.NativeID)
		}
	}
	return deps, nil
}

func (r *Runner) inspectFinalCodeInputs(ctx context.Context, scope taskapi.Observation, e Execution, head codeapi.VersionRef) error {
	if r.assignment.Task != r.definition.Integration {
		return nil
	}
	deps, err := r.codeInputs(ctx, scope, e)
	if err != nil {
		return err
	}
	return r.checkContainment(ctx, "最终作者版本", head, deps, nil)
}

func (r *Runner) checkContainment(ctx context.Context, label string, head codeapi.VersionRef, deps []CodeDependency, result *codeapi.VersionRef) error {
	var required []codeapi.VersionRef
	names := map[codeapi.VersionRef]string{}
	add := func(v codeapi.VersionRef, id string) {
		if _, ok := names[v]; !ok {
			required = append(required, v)
			names[v] = "#" + id
		}
	}
	if result != nil {
		add(*result, r.assignment.Task.NativeID)
	}
	for _, dep := range deps {
		add(dep.Result, dep.Delivery.Task.NativeID)
	}
	for _, v := range required {
		if v.Repository != head.Repository {
			return graphConflict("%s 与 %s 的合入结果不在同一仓库", label, names[v])
		}
	}
	for batch := range slices.Chunk(required, 32) {
		proof, err := r.host.Code.Repository.Contains(ctx, codeapi.ContainmentRequest{Version: head, Required: slices.Clone(batch)})
		if err != nil {
			return err
		}
		if !freshCode(proof.ObservedAt) {
			return codeapi.ErrUnavailable
		}
		if proof.Version != head || !slices.Equal(proof.Required, batch) {
			return graphConflict("%s 的版本包含证明与核验请求不符", label)
		}
		if !proof.Contains {
			var ids []string
			for _, v := range batch {
				ids = append(ids, names[v])
			}
			return graphConflict("%s 未包含全部合入结果（%s）", label, strings.Join(ids, "、"))
		}
	}
	return ctx.Err()
}
