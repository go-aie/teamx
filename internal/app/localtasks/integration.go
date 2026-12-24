package localtasks

import (
	"fmt"
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Like /set, this cannot collide with a Markdown task ID. The Room binding
// and pinned publication identify the execution, not the string alone.
const IntegrationID = "/integration"

// CodeScope extends only a complete observation of a validated package.
// An explicit user task must pass the original coverage check on its own.
func CodeScope(o taskapi.Observation, selected taskapi.TaskRef, limit int) (taskapi.Observation, taskapi.TaskRef, error) {
	if o.Truncated || len(o.Tasks) < 2 || o.Tasks[0].Ref != o.Root {
		return taskapi.Observation{}, selected, taskapi.ErrUnavailable
	}
	if selected != (taskapi.TaskRef{}) && selected.NativeID != IntegrationID {
		return o, selected, nil
	}
	depended := make(map[taskapi.TaskRef]bool)
	for _, t := range o.Tasks[1:] {
		for _, r := range t.Relations {
			if r.Kind == "blocked_by" && r.Target != nil {
				depended[*r.Target] = true
			}
		}
	}
	// Package.Tasks and hence the observation are sorted by stable ID.
	var ends []taskapi.Relation
	for _, t := range o.Tasks[1:] {
		if !depended[t.Ref] {
			ref := t.Ref
			ends = append(ends, taskapi.Relation{Kind: "blocked_by", Target: &ref, State: t.State})
		}
	}
	if len(ends) == 0 {
		return taskapi.Observation{}, selected, taskapi.ErrInvalid
	}
	if len(ends) == 1 {
		return o, *ends[0].Target, nil
	}
	if len(ends) > MaxDependencies {
		return taskapi.Observation{}, selected, fmt.Errorf("计划有 %d 个终点，最终集成最多支持 %d 个直接前置", len(ends), MaxDependencies)
	}
	if len(o.Tasks)+1 > limit {
		return taskapi.Observation{}, selected, fmt.Errorf("计划有 %d 项任务，加上任务集根和最终集成共 %d 项，超过执行范围上限 %d", len(o.Tasks)-1, len(o.Tasks)+1, limit)
	}
	root := o.Root
	final := taskapi.Task{Ref: root, Parent: &root, Kind: "task", Title: "最终集成与验证", Body: "按整份计划及各项验收标准验证集成结果。仅修复集成问题。无需修改时直接交付验证证据，不创建空提交。", Acceptance: o.Tasks[0].Acceptance, State: taskapi.Open, Relations: ends}
	final.Ref.NativeID = IntegrationID
	o.Tasks = append(slices.Clip(o.Tasks), final)
	return o, final.Ref, nil
}
