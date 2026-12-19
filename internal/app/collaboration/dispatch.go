package collaboration

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Candidates uses the provider's native ready order. Parentage never supplies
// dependencies, and an empty or incomplete observation never asserts completion.
func Candidates(d Definition, scope, ready taskapi.Observation, active []Assignment, stopped []taskapi.TaskRef, limit int) ([]taskapi.Task, error) {
	tasks, _, err := CandidatesExplained(d, scope, ready, active, stopped, limit)
	return tasks, err
}

func dispatchScope(d Definition, scope taskapi.Observation) (map[taskapi.TaskRef]taskapi.State, error) {
	if scope.Root != d.Root || scope.Truncated || scope.ObservedAt.IsZero() || time.Since(scope.ObservedAt) > time.Minute || len(scope.Tasks) != len(d.Tasks) {
		return nil, taskapi.ErrUnavailable
	}
	states := make(map[taskapi.TaskRef]taskapi.State, len(scope.Tasks))
	for _, t := range scope.Tasks {
		if _, seen := states[t.Ref]; seen || !slices.Contains(d.Tasks, t.Ref) {
			return nil, taskapi.ErrConflict
		}
		states[t.Ref] = t.State
	}
	return states, nil
}

// CompleteScope checks the frozen task set and freshness only. Each caller
// must still validate its own task, dependencies and authority.
func (d Definition) CompleteScope(scope taskapi.Observation) bool {
	_, err := dispatchScope(d, scope)
	return err == nil && !scope.ObservedAt.After(time.Now())
}

// NeedsReady only rules out dispatch. A positive answer still requires the
// provider's order and all admission checks, even when capacity is exhausted.
func NeedsReady(d Definition, scope taskapi.Observation, assignments []Assignment, runs []Execution) (bool, error) {
	states, err := dispatchScope(d, scope)
	if err != nil {
		return false, err
	}
	executed := make(map[string]bool, len(runs))
	for i := range runs {
		executed[runs[i].Assignment.ID] = true
	}
	occupied := make(map[taskapi.TaskRef]bool)
	for _, a := range assignments {
		if a.Phase == "prepared" && !executed[a.ID] {
			// Resume this reservation in native ready order.
			return true, nil
		}
		if a.Phase != "archived" {
			occupied[a.Task] = true
		}
	}
	for _, t := range scope.Tasks {
		if t.Kind == "epic" || t.State == taskapi.Completed || occupied[t.Ref] {
			continue
		}
		blocked := slices.ContainsFunc(t.Relations, func(r taskapi.Relation) bool {
			return r.Kind == "blocked_by" && r.Target != nil && r.UnresolvedTargetID == "" &&
				r.State == taskapi.Open && states[*r.Target] == taskapi.Open
		})
		if !blocked {
			return true, nil
		}
	}
	return false, nil
}

// CandidatesExplained returns bounded explanations from the same admission pass.
func CandidatesExplained(d Definition, scope, ready taskapi.Observation, active []Assignment, stopped []taskapi.TaskRef, limit int) ([]taskapi.Task, []DispatchDecision, error) {
	if limit < 1 || limit > MaxParallelWorkers || ready.Root != d.Root || ready.Truncated || ready.ObservedAt.IsZero() || time.Since(ready.ObservedAt) > time.Minute {
		return nil, nil, taskapi.ErrUnavailable
	}
	if _, err := dispatchScope(d, scope); err != nil {
		return nil, nil, err
	}
	used := 0
	occupied := map[taskapi.TaskRef]bool{}
	for _, a := range active {
		if a.Phase != "archived" {
			used++
			occupied[a.Task] = true
		}
	}
	seen := map[taskapi.TaskRef]bool{}
	out := []taskapi.Task{}
	decisions := []DispatchDecision{}
	record := func(t taskapi.Task, code string) {
		decisions = append(decisions, DispatchDecision{Task: t.Ref, Code: code, ObservedAt: ready.ObservedAt})
	}
	for _, t := range ready.Tasks {
		if seen[t.Ref] || !slices.Contains(d.Tasks, t.Ref) {
			return nil, nil, taskapi.ErrConflict
		}
		seen[t.Ref] = true
		if occupied[t.Ref] {
			record(t, "assignment_occupied")
			continue
		}
		if slices.Contains(stopped, t.Ref) {
			record(t, "task_stopped")
			continue
		}
		if t.Claimed {
			record(t, "native_claimed")
			continue
		}
		checked, err := ScopeCheck(d, t.Ref, scope)
		if err != nil {
			if errors.Is(err, taskapi.ErrUnavailable) || errors.Is(err, taskapi.ErrUnsupported) {
				return nil, nil, err
			}
			record(t, "scope_rejected")
			continue
		}
		if len(out)+used < limit {
			out = append(out, checked)
			record(t, "eligible")
		} else {
			record(t, "capacity")
		}
	}
	for _, t := range scope.Tasks {
		if !seen[t.Ref] {
			record(t, "native_not_ready")
		}
	}
	return out, decisions, nil
}

// DependencyVersions records only exact, published predecessor deliveries.
// Completed state without version evidence cannot unlock an execution handoff.
func DependencyVersions(d Definition, t taskapi.Task, scope taskapi.Observation, executions []Execution) ([]taskapi.DependencyVersion, error) {
	if d.CodePolicy != nil && t.Ref == d.Integration && validRef(t.Ref) {
		g, err := buildCodeGraph(d, scope)
		if err != nil {
			return nil, err
		}
		proven, err := g.prove(d, executions, "")
		if err != nil {
			return nil, err
		}
		var direct []taskapi.DependencyVersion
		for _, parent := range g.edges[t.Ref] {
			direct = append(direct, proven[parent].Delivery)
		}
		if !dependencySetMatches(g.tasks[t.Ref], direct) || !dependencySetMatches(t, direct) {
			return nil, taskapi.ErrConflict
		}
		return direct, nil
	}
	var out []taskapi.DependencyVersion
	for _, rel := range t.Relations {
		if rel.Kind != "blocked_by" {
			continue
		}
		if rel.Target == nil || rel.State != taskapi.Completed {
			return nil, taskapi.ErrConflict
		}
		var fact taskapi.Task
		for _, f := range scope.Tasks {
			if f.Ref == *rel.Target {
				fact = f
			}
		}
		if fact.State != taskapi.Completed || fact.Claimed || fact.Handoff != nil {
			return nil, taskapi.ErrConflict
		}
		commit := ""
		var latest *Execution
		for i := range executions {
			if executions[i].Assignment.Task == *rel.Target {
				latest = &executions[i]
			}
		}
		if latest != nil && latest.CodePreparation != nil {
			one := t
			one.Relations = []taskapi.Relation{rel}
			deps, err := CompletedCodeDependencies(d, one, scope, executions)
			if err != nil {
				return nil, err
			}
			out = append(out, deps[0].Delivery)
			continue
		}
		if latest != nil {
			if !latest.BusinessCompleted() {
				return nil, taskapi.ErrOutcomeUnknown
			}
			if latest.Delivery != nil && latest.Verification != nil && latest.Verification.Commit == latest.Delivery.Commit {
				commit = latest.Delivery.Commit
			}
		}

		if commit == "" && fact.Checkpoint != nil {
			commit = fact.Checkpoint.Commit
		}
		if fact.Checkpoint != nil && fact.Checkpoint.Commit != "" && fact.Checkpoint.Commit != commit {
			return nil, taskapi.ErrConflict
		}
		if commit == "" || commit == "HEAD" {
			return nil, fmt.Errorf("dependency_version_missing: %w", taskapi.ErrUnavailable)
		}
		out = append(out, taskapi.DependencyVersion{Task: *rel.Target, Commit: commit})
	}
	if !dependencySetMatches(t, out) {
		return nil, taskapi.ErrConflict
	}
	return out, nil
}
