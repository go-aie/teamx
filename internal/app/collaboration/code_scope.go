package collaboration

import (
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Legacy ScopeCheck intentionally rejects native handoffs. The code workflow
// retains the original responsibility during review instead. A matching passive
// task handoff is permitted only for that original saved review/transition;
// Authority and Reviews still independently authorize every action. Do not parse
// the opaque review token as the legacy task projection's numeric revision.
func (r *Runner) codeScopeCheck(o taskapi.Observation) (taskapi.Task, error) {
	return scopeCheckCode(r.definition, r.Snapshot(), o)
}

func scopeCheckCode(d Definition, e Execution, o taskapi.Observation) (taskapi.Task, error) {
	if e.appliedMerge() != nil {
		o.Tasks = slices.Clone(o.Tasks)
		for i, t := range o.Tasks {
			if t.Ref == e.Assignment.Task && t.State == taskapi.Completed {
				// Only scope validation is normalized. Official completion must still
				// prove the original task lifecycle via Authority.Complete/InspectCompletion.
				o.Tasks[i].State = taskapi.Open
			}
		}
	}
	for i, t := range o.Tasks {
		if t.Ref != e.Assignment.Task || t.Handoff == nil {
			continue
		}
		allowed := e.reviewHandedOff()
		for _, v := range e.CodeTransitions {
			allowed = allowed || (v.State == "pending" || v.State == "planned") && v.Request.Action == taskapi.EnterReview
		}
		s := e.currentCodeReview()
		if !allowed || s == nil || t.Handoff.ReviewID != s.Review.NativeID || t.Handoff.Head != s.Head.ID {
			return taskapi.Task{}, codeapi.ErrConflict
		}
		copy := o
		copy.Tasks = slices.Clone(o.Tasks)
		copy.Tasks[i].Handoff = nil
		task, err := ScopeCheck(d, e.Assignment.Task, copy)
		task.Handoff = t.Handoff
		return task, err
	}
	return ScopeCheck(d, e.Assignment.Task, o)
}
