package collaboration

import (
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

const CodePolicyVersion = 2

// IndependentPolicyVersion pins an immutable task publication. Older hosts
// reject this policy even when they ignore unknown JSON fields.
const IndependentPolicyVersion = 3

type TaskPublication struct {
	Version uint64 `json:"version"`
	Digest  string `json:"digest"`
}

const LeadFinishDefinitionVersion = 3 // Existing Rooms keep explicit Lead finish.

// New code Rooms freeze service handoff and completion together.
const CodeDefinitionVersion = 4
const reviewedExecutionVersion = 5

type SubtaskMergeMode string

const (
	SubtaskMergeAuto       SubtaskMergeMode = "auto"
	SubtaskMergeLeadReview SubtaskMergeMode = "lead_review"
)

func (m SubtaskMergeMode) Valid() bool {
	return m == SubtaskMergeAuto || m == SubtaskMergeLeadReview
}

// ResolveSubtaskMergeMode defaults only new input. Saved policies must carry a
// valid discriminator; v1 retains its original strict semantics verbatim.
func ResolveSubtaskMergeMode(p *CodePolicy, requested SubtaskMergeMode) (SubtaskMergeMode, error) {
	if requested != "" && !requested.Valid() {
		return "", taskapi.ErrInvalid
	}
	if p != nil {
		mode, err := p.MergeMode()
		if err != nil || requested != "" && requested != mode {
			return "", taskapi.ErrInvalid
		}
		return mode, nil
	}
	if requested == "" {
		return SubtaskMergeAuto, nil
	}
	return requested, nil
}

func (p CodePolicy) MergeMode() (SubtaskMergeMode, error) {
	if p.Version == 1 && p.SubtaskMergeMode == "" {
		return SubtaskMergeLeadReview, nil
	}
	if (p.Version == CodePolicyVersion || p.Version == IndependentPolicyVersion) && p.SubtaskMergeMode.Valid() {
		return p.SubtaskMergeMode, nil
	}
	return "", taskapi.ErrInvalid
}

// EffectiveCodeMergeMode is a policy decision, not execution authorization.
// The final integration task always retains independent Lead verification.
func (d Definition) EffectiveCodeMergeMode(task taskapi.TaskRef) (SubtaskMergeMode, error) {
	if d.CodePolicy == nil {
		return "", taskapi.ErrInvalid
	}
	mode, err := d.CodePolicy.MergeMode()
	if err != nil {
		return "", err
	}
	for _, ref := range d.Tasks {
		if ref == task {
			if task == d.Integration {
				return SubtaskMergeLeadReview, nil
			}
			return mode, nil
		}
	}
	return "", taskapi.ErrInvalid
}

// CodePolicy is frozen with Definition. Bindings are independent; no source is
// inferred from Root, and task scope is never interpreted as a repository.
// Only code-bearing tasks belong in this fixed workflow.
type CodePolicy struct {
	Publication      *TaskPublication      `json:"publication,omitempty"`
	Version          int                   `json:"version"`
	SubtaskMergeMode SubtaskMergeMode      `json:"subtask_merge_mode,omitempty"`
	Bindings         codeapi.Bindings      `json:"bindings"`
	Target           codeapi.BranchRef     `json:"target"`
	Epic             codeapi.BranchRef     `json:"epic"`
	TaskBranchPrefix string                `json:"task_branch_prefix"` // Append the immutable Assignment ID.
	Strategy         codeapi.MergeStrategy `json:"strategy"`
	Authorization    CodeAuthorization     `json:"authorization"`
}

// Authorization names the original human evidence, not an Agent assertion.
// The host verifies that evidence before freezing this value. A later grant
// belongs in the existing receipt owner, never a mutation of Definition.
type CodeAuthorization struct {
	Source     identity.RoomIdentity `json:"source"`
	SourceSeq  uint64                `json:"source_seq"`
	HumanID    string                `json:"human_id"`
	CreateEpic bool                  `json:"create_epic"`
	MergeEpic  bool                  `json:"merge_epic"`
	MergeFinal bool                  `json:"merge_final"`
}

func codeText(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && len(s) <= 4096 && !strings.ContainsAny(s, "\x00\r\n")
}
func validCodeRepository(r codeapi.RepositoryRef) bool {
	return codeText(r.Provider) && codeText(r.Instance) && codeText(r.RepositoryID)
}
func validCodeAccess(a codeapi.AccessRef) bool {
	return codeText(a.SpaceID) && ((a.PlatformID == "" && a.PlatformVersion == 0) || (codeText(a.PlatformID) && a.PlatformVersion > 0))
}
func (p CodePolicy) Validate(root taskapi.TaskRef, source identity.RoomIdentity, seq uint64) error {
	b, a := p.Bindings, p.Authorization
	if p.Version == IndependentPolicyVersion {
		if p.Publication == nil || p.Publication.Version == 0 || len(p.Publication.Digest) != 64 || strings.Trim(p.Publication.Digest, "0123456789abcdef") != "" || b.Task.Access.PlatformID != "" || b.Task.Instance != b.Task.Access.SpaceID || b.Repository.Access.PlatformID == "" || b.Review.Access.PlatformID == "" {
			return taskapi.ErrInvalid
		}
	} else if p.Publication != nil {
		return taskapi.ErrInvalid
	}
	_, modeErr := p.MergeMode()
	if modeErr != nil || !codeText(b.Task.Provider) || !codeText(b.Task.Instance) || !codeText(b.Task.Scope) ||
		b.Task.Provider != root.Provider || b.Task.Instance != root.Instance || b.Task.Scope != root.Scope ||
		!validCodeAccess(b.Task.Access) || !validCodeRepository(b.Repository.Repository) || !codeText(b.Repository.Kind) || !validCodeAccess(b.Repository.Access) ||
		!codeText(b.Review.Provider) || !codeText(b.Review.Instance) || !codeText(b.Review.Scope) || !validCodeAccess(b.Review.Access) ||
		b.Review.Repository != b.Repository.Repository || p.Target.Repository != b.Repository.Repository || p.Epic.Repository != b.Repository.Repository ||
		!codeText(p.Target.Name) || !codeText(p.Epic.Name) || p.Target.Name == p.Epic.Name || !codeText(p.TaskBranchPrefix) ||
		!strings.HasSuffix(p.TaskBranchPrefix, "/") || strings.HasPrefix(p.Target.Name, p.TaskBranchPrefix) || strings.HasPrefix(p.Epic.Name, p.TaskBranchPrefix) ||
		p.Strategy != codeapi.MergeCommit || a.Source != source || a.SourceSeq != seq || seq == 0 ||
		!codeText(source.RoomID) || !codeText(source.RoomInstance) || !codeText(a.HumanID) ||
		b.Task.Access.SpaceID != b.Repository.Access.SpaceID || b.Task.Access.SpaceID != b.Review.Access.SpaceID {
		return taskapi.ErrInvalid
	}
	return nil
}

// CodeCapabilities describes only the fixed workflow. It is supplied by normal
// application composition after resolving each binding, never decoded from a
// launch request. Native support alone does not mean managed writes are wired.
type CodeCapabilities struct {
	Bindings      codeapi.Bindings
	TaskAuthority bool // Observe/maintain, enter review, resume original responsibility.
	Repository    bool // Exact preparation, publication, immutable facts and containment.
	Reviews       bool // Versioned create/update/read and original-intent recovery.
	MergeCommit   bool // Preserve source/history and inspect actual merge inputs/result.
	Closure       codeapi.ClosureGates
	ManagedWrites bool // All fixed-flow host gates and owners are connected.
}

type CodePreflight struct {
	Summary CodeLaunchSummary  `json:"summary"`
	Sources []CodeSourceStatus `json:"sources,omitempty"`
	Steps   []CodeStepStatus   `json:"steps,omitempty"`
	Missing []string           `json:"missing"`
}

// These projections describe observed prerequisites, never task completion.
type CodeSourceStatus struct {
	ObservedAt time.Time           `json:"observed_at,omitempty"`
	Head       *codeapi.BranchHead `json:"head,omitempty"`
	Role       string              `json:"role"`
	Status     string              `json:"status"`
	Reason     string              `json:"reason,omitempty"`
}
type CodeStepStatus struct {
	Step      string `json:"step"`
	Available bool   `json:"available"`
}

// CodePreflight binds the summary to the outer workflow, independently of the
// subtask merge policy. New launches use the current definition.
func (d Definition) CodePreflight(c CodeCapabilities) CodePreflight {
	if d.CodePolicy == nil {
		return CodePreflight{Missing: []string{"code_policy"}}
	}
	p := d.CodePolicy.preflight(c)
	if d.Version == CodeDefinitionVersion {
		p.Summary.ReviewedExecution = "独立验收流程中，服务在已授权范围内按技术结论交接与收尾，合入仍由 Lead 明确请求。"
	}
	return p
}

type CodeLaunchSummary struct {
	Publication                  *TaskPublication      `json:"publication,omitempty"`
	ReviewedExecution            string                `json:"reviewed_execution,omitempty"`
	SubtaskMergeMode             SubtaskMergeMode      `json:"subtask_merge_mode"`
	FinalIndependentVerification bool                  `json:"final_independent_verification"`
	Bindings                     codeapi.Bindings      `json:"bindings"`
	Target                       codeapi.BranchRef     `json:"target"`
	Epic                         codeapi.BranchRef     `json:"epic"`
	TaskBranchPrefix             string                `json:"task_branch_prefix"`
	Strategy                     codeapi.MergeStrategy `json:"strategy"`
	MandatoryReview              bool                  `json:"mandatory_review"`
	IndependentVerification      bool                  `json:"independent_verification"` // Ordinary subtasks; final verification is separate.
	Authorization                CodeAuthorization     `json:"authorization"`
	FinalAuthorizationRequired   bool                  `json:"final_authorization_required"`
	DeploymentIncluded           bool                  `json:"deployment_included"`
}

func (p CodePolicy) Preflight(c CodeCapabilities) CodePreflight {
	return (Definition{Version: CodeDefinitionVersion, CodePolicy: &p}).CodePreflight(c)
}

func (p CodePolicy) preflight(c CodeCapabilities) CodePreflight {
	// Public startup and runtime assembly share the complete-workflow checks.
	// Merge mode changes subtask verification, never platform or authorization gates.
	mode, _ := p.MergeMode()
	r := CodePreflight{Summary: CodeLaunchSummary{Publication: p.Publication, Bindings: p.Bindings, Target: p.Target, Epic: p.Epic, TaskBranchPrefix: p.TaskBranchPrefix, Strategy: p.Strategy,
		SubtaskMergeMode: mode, MandatoryReview: true, IndependentVerification: mode == SubtaskMergeLeadReview, FinalIndependentVerification: true, Authorization: p.Authorization, FinalAuthorizationRequired: !p.Authorization.MergeFinal}, Missing: []string{}}
	bindingRoot := taskapi.TaskRef{Provider: p.Bindings.Task.Provider, Instance: p.Bindings.Task.Instance, Scope: p.Bindings.Task.Scope}
	checks := []struct {
		ok     bool
		reason string
	}{
		{p.Validate(bindingRoot, p.Authorization.Source, p.Authorization.SourceSeq) == nil, "code_policy_invalid"},
		{c.Bindings.Task == p.Bindings.Task, "task_binding_unresolved"},
		{c.Bindings.Repository == p.Bindings.Repository, "repository_binding_unresolved"},
		{c.Bindings.Review == p.Bindings.Review, "review_binding_unresolved"},
		{c.TaskAuthority, "task_authority_unsupported"}, {c.Repository, "repository_workflow_unsupported"},
		{c.Reviews, "review_workflow_unsupported"}, {c.MergeCommit, "merge_commit_unsupported"},
	}
	for _, check := range checks {
		if !check.ok {
			r.Missing = append(r.Missing, check.reason)
		}
	}
	r.Missing = append(r.Missing, c.CompletionBlockers()...)
	if !p.Authorization.CreateEpic {
		r.Missing = append(r.Missing, "epic_creation_not_authorized")
	}

	// Launch admission covers the complete workflow, not individual ready steps.
	for _, step := range []string{"prepare", "publish", "review", "verify_author", "merge", "verify_result", "complete"} {
		r.Steps = append(r.Steps, CodeStepStatus{Step: step, Available: c.ManagedWrites && len(r.Missing) == 0})
	}
	return r
}

// CompletionBlockers is shared with the connection capability preview. It does
// not resolve bindings or grant launch admission; Preflight checks those too.
func (c CodeCapabilities) CompletionBlockers() []string {
	missing := []string{}
	if !c.Closure.TargetProtection {
		missing = append(missing, string(codeapi.MissingTargetProtection))
	}
	if !c.Closure.SafeTaskCompletion {
		missing = append(missing, string(codeapi.MissingSafeTaskCompletion))
	}
	if !c.ManagedWrites {
		missing = append(missing, "managed_code_workflow_unavailable")
	}
	return missing
}
func (r CodePreflight) Check() error {
	if len(r.Missing) == 0 {
		return nil
	}
	return &CodePolicyUnsupported{Preflight: r}
}

type CodePolicyUnsupported struct{ Preflight CodePreflight }

func (e *CodePolicyUnsupported) Error() string {
	return codeapi.ErrUnsupported.Error() + ": " + strings.Join(e.Preflight.Missing, ", ")
}
func (e *CodePolicyUnsupported) Unwrap() error { return codeapi.ErrUnsupported }

// InitialExecutionVersion applies only to new assignments. Never upgrade a saved execution.
func (d Definition) InitialExecutionVersion() int {
	if d.CodePolicy != nil {
		switch d.Version {
		case CodeDefinitionVersion:
			return reviewedExecutionVersion
		case LeadFinishDefinitionVersion:
			return 4
		}
	}
	return 1
}
