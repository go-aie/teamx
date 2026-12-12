package collaboration

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Edges retain native order. Postorder puts each prerequisite before its
// consumers, including when multiple paths share the same prerequisite.
type codeGraph struct {
	tasks     map[taskapi.TaskRef]taskapi.Task
	edges     map[taskapi.TaskRef][]taskapi.TaskRef
	ancestors []taskapi.TaskRef
}

type dependencyConflict string

func (e dependencyConflict) Error() string { return string(e) }
func (e dependencyConflict) Unwrap() error { return codeapi.ErrConflict }
func graphConflict(format string, args ...any) error {
	return dependencyConflict(fmt.Sprintf(format, args...))
}

// Only acceptance callers know no intent has been saved. Completion and
// merge reconciliation retain the original outcome and receipts.
func (r *Runner) acceptanceInspectionError(id string, err error) error {
	if r.assignment.Task != r.definition.Integration {
		return err
	}
	var conflict dependencyConflict
	if errors.As(err, &conflict) {
		return rejected(err, "final_dependency_conflict", "integration", conflict.Error(), id)
	}
	if errors.Is(err, taskapi.ErrConflict) {
		return rejected(err, "final_scope_changed", "integration", fmt.Sprintf("最终任务 #%s 的范围、状态或直接前置发生变化，请刷新任务后核对原准备记录。", r.assignment.Task.NativeID), id)
	}
	if errors.Is(err, taskapi.ErrUnavailable) || errors.Is(err, codeapi.ErrUnavailable) {
		return rejected(err, "final_observation_unavailable", "integration", "暂时无法取得完整、新鲜的核验依据，请刷新后再验收。", id)
	}
	return err
}

// CheckCodeIntegration checks structure only. A launch has no frozen task
// list yet, and its prerequisites need not have started.
func CheckCodeIntegration(root, final taskapi.TaskRef, o taskapi.Observation) error {
	if final == (taskapi.TaskRef{}) {
		return nil
	}
	_, err := buildCodeGraph(Definition{Root: root, Integration: final}, o)
	return err
}

func buildCodeGraph(d Definition, o taskapi.Observation) (*codeGraph, error) {
	if o.Root != d.Root || o.Truncated || !freshCode(o.ObservedAt) || len(o.Tasks) == 0 || len(o.Tasks) > MaxTasks || len(d.Tasks) > 0 && len(d.Tasks) != len(o.Tasks) {
		return nil, taskapi.ErrUnavailable
	}
	g := &codeGraph{tasks: map[taskapi.TaskRef]taskapi.Task{}, edges: map[taskapi.TaskRef][]taskapi.TaskRef{}}
	containers := map[taskapi.TaskRef]bool{}
	for _, t := range o.Tasks {
		v := t.Ref
		if !validRef(v) || v.Provider != d.Root.Provider || v.Instance != d.Root.Instance || v.Scope != d.Root.Scope {
			return nil, graphConflict("任务 #%s 超出协作范围", v.NativeID)
		}
		if _, ok := g.tasks[v]; ok {
			return nil, graphConflict("任务 #%s 重复", v.NativeID)
		}
		g.tasks[v] = t
		if t.Parent != nil {
			containers[*t.Parent] = true
		}
	}
	if _, ok := g.tasks[d.Root]; !ok {
		return nil, taskapi.ErrUnavailable
	}
	for _, v := range d.Tasks {
		if _, ok := g.tasks[v]; !ok {
			return nil, graphConflict("原任务 #%s 已离开范围", v.NativeID)
		}
	}
	leaf := func(v taskapi.TaskRef) bool {
		t, ok := g.tasks[v]
		return ok && !containers[v] && t.Kind != "epic" && !(t.State == taskapi.NotPlanned && !t.Claimed && t.Handoff == nil)
	}
	if !leaf(d.Integration) || g.tasks[d.Integration].State == taskapi.NotPlanned {
		return nil, graphConflict("最终任务 #%s 必须是范围内未取消的叶子任务", d.Integration.NativeID)
	}
	for _, t := range o.Tasks {
		if t.Parent != nil && t.Ref != d.Root {
			if _, ok := g.tasks[*t.Parent]; !ok {
				return nil, graphConflict("任务 #%s 的父任务不在范围内", t.Ref.NativeID)
			}
		}
		seen := map[taskapi.TaskRef]bool{}
		for _, rel := range t.Relations {
			if rel.Kind != "blocked_by" {
				continue
			}
			if rel.Target == nil || rel.UnresolvedTargetID != "" {
				return nil, graphConflict("任务 #%s 的前置无法解析", t.Ref.NativeID)
			}
			v := *rel.Target
			if !leaf(v) || g.tasks[v].State == taskapi.NotPlanned || rel.State == taskapi.NotPlanned {
				return nil, graphConflict("任务 #%s 的前置 #%s 不在范围内、已取消或不是叶子任务", t.Ref.NativeID, v.NativeID)
			}
			if seen[v] {
				return nil, graphConflict("任务 #%s 重复依赖 #%s", t.Ref.NativeID, v.NativeID)
			}
			seen[v] = true
			if len(seen) > 32 {
				return nil, graphConflict("任务 #%s 的直接前置超过 32 个", t.Ref.NativeID)
			}
			g.edges[t.Ref] = append(g.edges[t.Ref], v)
		}
	}
	state := map[taskapi.TaskRef]int{}
	var path []string
	var visit func(taskapi.TaskRef) error
	visit = func(v taskapi.TaskRef) error {
		switch state[v] {
		case -1:
			return nil
		case 0:
		default:
			return graphConflict("前置依赖成环 %s → #%s", strings.Join(path[state[v]-1:], " → "), v.NativeID)
		}
		path = append(path, "#"+v.NativeID)
		state[v] = len(path)
		for _, p := range g.edges[v] {
			if err := visit(p); err != nil {
				return err
			}
		}
		path = path[:len(path)-1]
		state[v] = -1
		if v != d.Integration {
			g.ancestors = append(g.ancestors, v)
		}
		return nil
	}
	if err := visit(d.Integration); err != nil {
		return nil, err
	}
	reachable := g.ancestors
	var missing []string
	for _, t := range o.Tasks {
		if leaf(t.Ref) && state[t.Ref] == 0 {
			missing = append(missing, "#"+t.Ref.NativeID)
		}
	}
	// Check disconnected components too, so a cycle is actionable at launch.
	for _, t := range o.Tasks {
		if err := visit(t.Ref); err != nil {
			return nil, err
		}
	}
	if len(missing) > 0 {
		return nil, graphConflict("最终任务 #%s 未覆盖 %s", d.Integration.NativeID, strings.Join(missing, "、"))
	}
	g.ancestors = reachable
	return g, nil
}
