package collaboration

import (
	"context"
	"reflect"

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
	var out []CodeDependency
	for _, rel := range t.Relations {
		if rel.Kind != "blocked_by" {
			continue
		}
		if rel.Target == nil || rel.State != taskapi.Completed {
			return nil, codeapi.ErrConflict
		}
		var fact *taskapi.Task
		for i := range scope.Tasks {
			if scope.Tasks[i].Ref == *rel.Target {
				fact = &scope.Tasks[i]
			}
		}
		if fact == nil || fact.State != taskapi.Completed || fact.Claimed || fact.Handoff != nil {
			return nil, codeapi.ErrConflict
		}
		var latest *Execution
		for i := range executions {
			if executions[i].Assignment.Task == *rel.Target {
				latest = &executions[i]
			}
		}
		if latest == nil || !latest.BusinessCompleted() || !latest.CanArchive() || latest.CodeCompletion == nil || latest.CodeCompletion.State != "applied" || latest.CodeCompletion.Receipt == nil || latest.Delivery == nil || latest.CodePreparation == nil || latest.CodePreparation.Receipt == nil {
			return nil, taskapi.ErrOutcomeUnknown
		}
		m := latest.appliedMerge()
		if !latest.completedCodeBasis(d) {
			return nil, codeapi.ErrConflict
		}
		out = append(out, CodeDependency{Delivery: taskapi.DependencyVersion{Task: *rel.Target, Commit: latest.Delivery.Commit}, Result: *m.Receipt.Result, Review: m.Receipt.Snapshot.Review})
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

// Required leaves are read from the frozen task scope, not inferred from
// checkpoint prose. Each must be an explicit source dependency with a completed,
// settled original merge receipt before the final target can advance.
func (r *Runner) checkFinalCodeDependencies(scope taskapi.Observation) error {
	if r.assignment.Task != r.definition.Integration {
		return nil
	}
	for _, fact := range scope.Tasks {
		if fact.Ref == r.assignment.Task || fact.Kind == "epic" {
			continue
		}
		// Cancelled historical leaves contribute no required delivery. Explicit
		// blocked_by edges still require Completed in ScopeCheck and dependency
		// verification; cancellation never satisfies a predecessor requirement.
		if fact.State == taskapi.NotPlanned && !fact.Claimed && fact.Handoff == nil {
			continue
		}
		container := false
		for _, child := range scope.Tasks {
			container = container || child.Parent != nil && *child.Parent == fact.Ref
		}
		if container {
			continue
		}
		found := false
		for _, dep := range r.host.Code.Dependencies {
			found = found || dep.Delivery.Task == fact.Ref
		}
		if !found || fact.State != taskapi.Completed || fact.Claimed || fact.Handoff != nil {
			return codeapi.ErrConflict
		}
	}
	return nil
}

func (r *Runner) inspectFinalCodeInputs(ctx context.Context, scope taskapi.Observation, head codeapi.VersionRef) error {
	if err := r.checkFinalCodeDependencies(scope); err != nil {
		return err
	}
	if r.assignment.Task != r.definition.Integration || len(r.host.Code.Dependencies) == 0 {
		return nil
	}
	required := make([]codeapi.VersionRef, 0, len(r.host.Code.Dependencies))
	for _, d := range r.host.Code.Dependencies {
		required = append(required, d.Result)
	}
	proof, err := r.host.Code.Repository.Contains(ctx, codeapi.ContainmentRequest{Version: head, Required: required})
	if err != nil {
		return err
	}
	if proof.Version != head || !reflect.DeepEqual(proof.Required, required) || !proof.Contains || !freshCode(proof.ObservedAt) {
		return codeapi.ErrConflict
	}
	return nil
}
