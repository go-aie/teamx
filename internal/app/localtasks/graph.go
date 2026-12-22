package localtasks

import (
	"fmt"
	"slices"
	"strings"
)

// Neither path is necessarily the original. Only a revision has a baseline.
type DuplicateTaskIDError struct {
	First, Second Task
}

func (e *DuplicateTaskIDError) Error() string {
	return fmt.Sprintf("%s: duplicate id %q from %s", e.Second.File, e.First.ID, e.First.File)
}

func (p *Package) validateGraph() error {
	if len(p.Tasks) == 0 {
		return fmt.Errorf("tasks/: at least one task required")
	}
	byID := map[string]Task{}
	for _, t := range p.Tasks {
		if prev, ok := byID[t.ID]; ok {
			return &DuplicateTaskIDError{First: prev, Second: t}
		}
		byID[t.ID] = t
	}
	done := map[string]bool{}
	var visit func(Task, []string) error
	visit = func(t Task, stack []string) error {
		if done[t.ID] {
			return nil
		}
		stack = append(stack, t.ID)
		for i, id := range t.DependsOn {
			dep, ok := byID[id]
			if !ok {
				return fmt.Errorf("%s: depends_on[%d]: unknown task %q", t.File, i, id)
			}
			if slices.Contains(t.DependsOn[:i], id) {
				return fmt.Errorf("%s: depends_on[%d]: duplicate %q", t.File, i, id)
			}
			if j := slices.Index(stack, id); j >= 0 {
				return fmt.Errorf("%s: depends_on[%d]: cycle %s", t.File, i, strings.Join(append(stack[j:], id), " → "))
			}
			if err := visit(dep, stack); err != nil {
				return err
			}
		}
		done[t.ID] = true
		return nil
	}
	for _, t := range p.Tasks {
		if err := visit(t, nil); err != nil {
			return err
		}
	}
	return nil
}

type State string

const (
	Open      State = "open"
	Completed State = "completed"
	Cancelled State = "cancelled"
)

type Progress struct {
	Ready        []string            `json:"ready"`
	BlockedBy    map[string][]string `json:"blocked_by"`
	AllCancelled bool                `json:"all_cancelled"`
	// AllCompleted only makes the set eligible for acceptance.
	AllCompleted bool `json:"all_completed"`
}

// Evaluate derives readiness from one snapshot. Missing states mean open.
// Cancelled prerequisites remain blockers even when every other task finished.
func (p *Package) Evaluate(states map[string]State, occupied map[string]bool) (Progress, error) {
	out := Progress{BlockedBy: map[string][]string{}}
	completed, cancelled := 0, 0
	for _, t := range p.Tasks {
		state, ok := states[t.ID]
		if !ok {
			state = Open
		}
		switch state {
		case Completed:
			completed++
		case Cancelled:
			cancelled++
		case Open:
			for _, id := range t.DependsOn {
				if states[id] != Completed {
					out.BlockedBy[t.ID] = append(out.BlockedBy[t.ID], id)
				}
			}
			if !occupied[t.ID] && len(out.BlockedBy[t.ID]) == 0 {
				out.Ready = append(out.Ready, t.ID)
			}
		default:
			return Progress{}, fmt.Errorf("%s: invalid state %q", t.ID, state)
		}
	}
	out.AllCancelled = cancelled == len(p.Tasks)
	out.AllCompleted = completed > 0 && completed+cancelled == len(p.Tasks)
	return out, nil
}
