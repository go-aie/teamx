// Package collaboration owns collaboration scope, assignment identity and task
// execution intents through injected host capabilities. It does not open
// Sessions, access credentials or depend on provider schemas.
package collaboration

import (
	"errors"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

const DefaultParallelWorkers = 3
const MaxParallelWorkers = 31
const MaxTasks = 256

var ErrPrepared = errors.New("collaboration_prepared_execution_unavailable")

// Definition is immutable after creation. Binding references an existing account;
// it never contains credentials or a provider's native claim handle.
type Definition struct {
	ManagedCommit      bool                    `json:"managed_commit,omitempty"`
	Version            int                     `json:"version,omitempty"`
	CodePolicy         *CodePolicy             `json:"code_policy,omitempty"`
	ID                 string                  `json:"id"`
	Source             identity.RoomIdentity   `json:"source"`
	SourceSeq          uint64                  `json:"source_seq"`
	Root               taskapi.TaskRef         `json:"root"`
	Integration        taskapi.TaskRef         `json:"integration"`
	Tasks              []taskapi.TaskRef       `json:"tasks"`
	PlatformID         string                  `json:"platform_id"`
	PlatformVersion    uint64                  `json:"platform_version"`
	Lead               identity.MemberIdentity `json:"lead"`
	MaxParallelWorkers int                     `json:"max_parallel_workers"`
	BranchScope        []string                `json:"branch_scope"`
	OperationScope     []string                `json:"operation_scope"`
}

func (d Definition) Validate() error {
	if d.ManagedCommit && (d.CodePolicy == nil || d.Version != CodeDefinitionVersion) {
		return taskapi.ErrInvalid
	}
	if d.CodePolicy == nil {
		if d.Version != 0 {
			return taskapi.ErrInvalid
		}
	} else {
		knownVersion := d.Version == LeadFinishDefinitionVersion && d.CodePolicy.Version != IndependentPolicyVersion ||
			d.Version == 2 && d.CodePolicy.Version == 1 ||
			d.Version == CodeDefinitionVersion && (d.CodePolicy.Version == CodePolicyVersion || d.CodePolicy.Version == IndependentPolicyVersion)
		if !knownVersion || d.CodePolicy.Validate(d.Root, d.Source, d.SourceSeq) != nil {
			return taskapi.ErrInvalid
		}
	}

	if d.ID == "" || d.Source.RoomID == "" || d.Source.RoomInstance == "" || d.SourceSeq == 0 ||
		(d.CodePolicy == nil && (d.PlatformID == "" || d.PlatformVersion == 0)) || d.Lead.AgentID == "" || d.Lead.MembershipID == "" ||
		d.Lead.RoomID == "" || d.Lead.RoomInstance == "" || d.MaxParallelWorkers < 1 || d.MaxParallelWorkers > MaxParallelWorkers ||
		len(d.Tasks) == 0 || len(d.Tasks) > MaxTasks || len(d.BranchScope) == 0 || len(d.OperationScope) == 0 || !validRef(d.Root) {
		return taskapi.ErrInvalid
	}
	// New records deliberately leave legacy account fields empty. Old builds
	// ignore unknown JSON fields but reject these records before execution.
	if d.CodePolicy != nil && (d.PlatformID != "" || d.PlatformVersion != 0) {
		return taskapi.ErrInvalid
	}
	seen := map[taskapi.TaskRef]bool{}
	for _, t := range d.Tasks {
		if !inTaskScope(d.Root, t) || seen[t] {
			return taskapi.ErrInvalid
		}
		seen[t] = true
	}
	if !seen[d.Root] || !seen[d.Integration] {
		return taskapi.ErrInvalid
	}
	for _, values := range [][]string{d.BranchScope, d.OperationScope} {
		if len(values) > 32 {
			return taskapi.ErrInvalid
		}
		for _, v := range values {
			if strings.TrimSpace(v) == "" || len(v) > 1024 || strings.ContainsAny(v, "\x00\r\n") {
				return taskapi.ErrInvalid
			}
		}
	}
	return nil
}
func validRef(t taskapi.TaskRef) bool {
	for _, s := range []string{t.Provider, t.Instance, t.Scope, t.NativeID} {
		if s == "" || len(s) > 4096 || strings.ContainsAny(s, "\x00\r\n") {
			return false
		}
	}
	return true
}

func inTaskScope(root, ref taskapi.TaskRef) bool {
	return validRef(ref) && ref.Provider == root.Provider && ref.Instance == root.Instance && ref.Scope == root.Scope
}

// CompleteTaskScope checks the observed range only. Dependencies may refer to
// tasks outside it, and the selected root may itself have an external parent.
func CompleteTaskScope(root taskapi.TaskRef, o taskapi.Observation) bool {
	if o.Root != root || o.Truncated || len(o.Tasks) > MaxTasks || !freshCode(o.ObservedAt) {
		return false
	}
	seen := make(map[taskapi.TaskRef]bool, len(o.Tasks))
	for _, t := range o.Tasks {
		r := t.Ref
		if !inTaskScope(root, r) || seen[r] {
			return false
		}
		seen[r] = true
	}
	for _, t := range o.Tasks {
		if t.Ref != root && t.Parent != nil && !seen[*t.Parent] {
			return false
		}
	}
	return seen[root]
}

type Assignment struct {
	ID        string                  `json:"id"`
	Task      taskapi.TaskRef         `json:"task"`
	Worker    identity.MemberIdentity `json:"worker"`
	Preset    string                  `json:"preset"`
	PrepareID string                  `json:"prepare_id"`
	RetireID  string                  `json:"retire_id,omitempty"`
	Phase     string                  `json:"phase"` // preparing, prepared, retiring, archived; no task completion assertion
}

func (d Definition) Admit(assignments []Assignment, task taskapi.TaskRef) error {
	included := false
	for _, t := range d.Tasks {
		included = included || t == task
	}
	if !included {
		return taskapi.ErrInvalid
	}
	active := 0
	for _, a := range assignments {
		if a.Phase != "archived" {
			active++
			if a.Task == task {
				return taskapi.ErrConflict
			}
		}
	}
	if active >= d.MaxParallelWorkers || len(assignments) >= MaxTasks {
		return taskapi.ErrConflict
	}
	return nil
}
