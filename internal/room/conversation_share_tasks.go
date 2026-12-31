package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
)

const (
	sharedTaskRules        = 1
	maxSharedTaskRelations = collaboration.MaxTasks * (localtasks.MaxDependencies + 1)
	maxSharedTaskText      = 64 << 10
	maxSharedTaskBytes     = 1 << 20
)

var (
	errShareTasksUnavailable = errors.New("任务范围暂无法确认，请稍后重试或仅分享讨论")
	errShareTasksLimit       = errors.New("任务内容超过分享上限，可取消「包含任务与进展」后仅分享讨论")
)

// A snapshot retains the panel alone. A live share retains only these ordered
// bindings. Position + 1 is the permanent number in both the list and graph.
type sharedTaskBinding struct {
	Ref taskapi.TaskRef `json:"ref"`
	sharedTaskText
}

type sharedTaskText struct {
	Title      string `json:"title"`
	Body       string `json:"body,omitempty"`
	Acceptance string `json:"acceptance,omitempty"`
}

type sharedTaskPreview struct {
	Panel      sharedTaskPanel `json:"tasks"`
	TaskDigest string          `json:"task_digest"`
	live       []sharedTaskBinding
}

// Immutable once committed. A snapshot contains no source references and a
// live grant contains no mutable progress or observations.
type sharedTaskGrant struct {
	Rules    int                 `json:"rules"`
	Snapshot *sharedTaskPanel    `json:"snapshot,omitempty"`
	Live     []sharedTaskBinding `json:"live,omitempty"`
}

func (p sharedTaskPreview) grant() *sharedTaskGrant {
	g := &sharedTaskGrant{Rules: sharedTaskRules, Live: p.live}
	if p.live == nil {
		g.Snapshot = &p.Panel
	}
	return g
}

func (g *sharedTaskGrant) digest(id RoomIdentity, mode string) string {
	if g == nil {
		return ""
	}
	if g.Snapshot != nil {
		return referenceDigest("", id, mode, g.Rules, g.Snapshot.Version)
	}
	return referenceDigest("", id, mode, g.Rules, g.Live)
}

func (g *sharedTaskGrant) validate(mode string) error {
	if g.Rules != sharedTaskRules {
		return ErrVersion
	}
	if mode == "live" {
		if g.Snapshot != nil {
			return ErrInvalid
		}
		return validateSharedTaskScope(g.Live)
	}
	if g.Snapshot == nil || g.Live != nil {
		return ErrInvalid
	}
	p := g.Snapshot
	if len(p.Tasks) == 0 || len(p.Tasks) > collaboration.MaxTasks || p.Counts == nil || p.Version != p.version() {
		return ErrInvalid
	}
	for i, task := range p.Tasks {
		if task.Number != i+1 {
			return ErrInvalid
		}
	}
	if data, err := json.Marshal(p); err != nil || len(data) > maxSharedTaskBytes {
		return errShareTasksLimit
	}
	return nil
}

// Only this type goes to a reader. Counts use the owner's stage vocabulary.
// A stale or incomplete panel does not establish a completion percentage.
type sharedTaskPanel struct {
	Version      string         `json:"version"`
	ObservedAt   time.Time      `json:"observed_at,omitzero"`
	Stale        bool           `json:"stale"`
	Unclassified int            `json:"unclassified"`
	Total        int            `json:"total"`
	Cancelled    int            `json:"cancelled"`
	Counts       map[string]int `json:"counts"`
	Tasks        []sharedTask   `json:"tasks"`
}

type sharedTask struct {
	sharedTaskText
	Number             int                 `json:"number"`
	Integration        bool                `json:"integration,omitempty"`
	Parent             int                 `json:"parent,omitempty"`
	DependsOn          []int               `json:"depends_on,omitempty"`
	BlockedBy          []int               `json:"blocked_by,omitempty"`
	ExternalDependency bool                `json:"external_dependency,omitempty"`
	Assignee           string              `json:"assignee,omitempty"`
	Stage              string              `json:"stage"`
	Blockers           []string            `json:"blockers,omitempty"`
	Delivery           *sharedTaskDelivery `json:"delivery,omitempty"`
	Review             string              `json:"review,omitempty"`
	Merge              string              `json:"merge,omitempty"`
	ResultVerification string              `json:"result_verification,omitempty"`
}

type sharedTaskDelivery struct {
	Acceptance      string `json:"acceptance"`
	VersionVerified bool   `json:"version_verified,omitempty"`
}

type sharedTaskFacts struct {
	in    collaboration.ProgressInput
	names map[string]string
}

// The caller checks the sharing grant and lifecycle separately. Never use the
// owner's progress endpoint here: it inspects members and decorates task URLs.
func (m *roomManager) readSharedTaskFacts(id RoomIdentity, now time.Time) (sharedTaskFacts, error) {
	// A cache miss may read the full history. Keep it outside the manager
	// gate, then validate the roster against the current journal under lock.
	origin, err := m.shareMessageOrigin(id)
	if err != nil {
		return sharedTaskFacts{}, err
	}
	if !origin.entry.selection.Collaboration || origin.entry.IsDirect {
		return sharedTaskFacts{}, ErrIdentity
	}
	_, pub, err := m.shareHistory(origin, true)
	if err != nil {
		return sharedTaskFacts{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, err := m.workspaceRoom(id)
	if err != nil || !entry.Selection.Collaboration || entry.IsDirect || entry.Status != "ready" {
		return sharedTaskFacts{}, ErrIdentity
	}
	// During roster transitions the owner may inspect an unvalidated journal.
	if m.closing || m.roomBusyLocked(id) {
		return sharedTaskFacts{}, ErrBusy
	}
	// The publication was validated against this collaboration. Only its
	// roster and notice proofs are needed by the journal and question checks.
	state := RoomSnapshot{RoomIdentity: id, Version: collaborationRoomVersion, Members: pub.members, FollowupNoticeReceipts: pub.notices}
	_, in, err := m.localCollaborationProgressLocked(id, &state)
	if err != nil {
		return sharedTaskFacts{}, err
	}
	in.Now = now
	names := make(map[string]string, len(in.Assignments))
	for i, a := range in.Assignments {
		name := m.agentNames.name(a.Worker)
		if !validAgentName(name) || name == a.Worker.AgentID || name == a.Worker.MembershipID || strings.ContainsAny(name, "/\\@:") {
			name = fmt.Sprintf("协作成员 %d", i+1)
		}
		names[a.ID] = name
	}
	return sharedTaskFacts{in: in, names: names}, nil
}

// Index by full identity. Ambiguous observations cannot supply text or
// progress, even when one of the candidates has the expected title.
func (f sharedTaskFacts) observedTasks() (map[taskapi.TaskRef]taskapi.Task, error) {
	in := f.in
	if len(in.Scope.Tasks) > collaboration.MaxTasks {
		return nil, errShareTasksLimit
	}
	if in.Scope.Root != in.Definition.Root {
		return nil, nil
	}
	tasks := make(map[taskapi.TaskRef]taskapi.Task, len(in.Scope.Tasks))
	for _, t := range in.Scope.Tasks {
		if _, exists := tasks[t.Ref]; exists {
			// Keep other confirmed tasks readable during a partial update.
			tasks[t.Ref] = taskapi.Task{}
			continue
		}
		tasks[t.Ref] = t
	}
	return tasks, nil
}

func (f sharedTaskFacts) preview(mode string) (sharedTaskPreview, error) {
	if mode != "snapshot" && mode != "live" {
		return sharedTaskPreview{}, ErrRequest
	}
	refs := f.in.Definition.Tasks
	if len(refs) > collaboration.MaxTasks {
		return sharedTaskPreview{}, errShareTasksLimit
	}
	tasks, err := f.observedTasks()
	if err != nil {
		return sharedTaskPreview{}, err
	}
	// A new grant must not include tasks the owner could not preview.
	scope := make([]sharedTaskBinding, len(refs))
	for i, ref := range refs {
		t := tasks[ref]
		if t.Ref != ref || f.in.Scope.Truncated {
			return sharedTaskPreview{}, errShareTasksUnavailable
		}
		scope[i] = sharedTaskBinding{Ref: ref, sharedTaskText: sharedTaskText{Title: t.Title, Body: t.Body, Acceptance: t.Acceptance}}
	}
	panel, err := f.project(scope, tasks)
	if err != nil {
		return sharedTaskPreview{}, err
	}
	preview := sharedTaskPreview{Panel: panel}
	// Observation time is informational. A new poll with identical facts
	// must neither invalidate confirmation nor wake a live reader.
	id := f.in.Definition.Lead.RoomIdentity
	if mode == "live" {
		preview.live = scope
	}
	preview.TaskDigest = preview.grant().digest(id, mode)
	return preview, nil
}

func (f sharedTaskFacts) livePanel(scope []sharedTaskBinding) (sharedTaskPanel, error) {
	tasks, err := f.observedTasks()
	if err != nil {
		return sharedTaskPanel{}, err
	}
	return f.project(scope, tasks)
}

func validateSharedTaskScope(scope []sharedTaskBinding) error {
	if len(scope) == 0 {
		return errShareTasksUnavailable
	}
	if len(scope) > collaboration.MaxTasks {
		return errShareTasksLimit
	}
	size := 0
	seen := make(map[taskapi.TaskRef]bool, len(scope))
	for _, b := range scope {
		if seen[b.Ref] || b.Ref == (taskapi.TaskRef{}) {
			return ErrInvalid
		}
		seen[b.Ref] = true
		for _, s := range []string{b.Title, b.Body, b.Acceptance} {
			size += len(s)
			if len(s) > maxSharedTaskText || size > maxSharedTaskBytes {
				return errShareTasksLimit
			}
			if !utf8.ValidString(s) {
				return ErrInvalid
			}
		}
	}
	if data, err := json.Marshal(scope); err != nil || len(data) > maxSharedTaskBytes {
		return errShareTasksLimit
	}
	return nil
}

// Narrow both the definition and observation before computing progress. A new
// task must not change container detection, totals or dependency resolution.
// The dispatcher's published observation is immutable. Only the local copy
// receives new slices; neither the observation nor the bindings are edited.
func (f sharedTaskFacts) project(scope []sharedTaskBinding, tasks map[taskapi.TaskRef]taskapi.Task) (sharedTaskPanel, error) {
	if err := validateSharedTaskScope(scope); err != nil {
		return sharedTaskPanel{}, err
	}
	in := f.in
	noObservation := in.Scope.Root == (taskapi.TaskRef{}) && len(in.Scope.Tasks) == 0
	in.Scope.Tasks = make([]taskapi.Task, 0, len(scope))
	numbers := make(map[taskapi.TaskRef]int, len(scope))
	refs := make([]taskapi.TaskRef, len(scope))
	relations := 0
	for i, b := range scope {
		refs[i] = b.Ref
		// A removed task keeps its number and text, but no links or
		// execution details, even if its old assignment is still on disk.
		if !slices.Contains(in.Definition.Tasks, b.Ref) {
			continue
		}
		numbers[b.Ref] = i + 1
		t := tasks[b.Ref]
		if t.Ref != b.Ref {
			continue
		}
		in.Scope.Tasks = append(in.Scope.Tasks, t)
		relations += len(t.Relations)
		if t.Parent != nil {
			relations++
		}
		if relations > maxSharedTaskRelations {
			return sharedTaskPanel{}, errShareTasksLimit
		}
	}
	in.Definition.Tasks = refs
	progress := collaboration.ProjectProgress(in)
	step := countPlanTasks(&in.Definition, &progress)
	panel := sharedTaskPanel{Stale: progress.Freshness.Stale, Unclassified: progress.Unclassified,
		Total: progress.Total, Cancelled: progress.Cancelled, Counts: make(map[string]int)}
	for stage, n := range progress.Counts {
		panel.Counts[sharedTaskStage(stage, panel.Stale)] += n
	}
	for i := range progress.Tasks {
		p := &progress.Tasks[i]
		t := sharedTask{sharedTaskText: scope[i].sharedTaskText, Number: i + 1, Stage: sharedTaskStage(p.Stage, panel.Stale), Integration: p == step}
		if numbers[p.Task] != 0 && (p.Native != nil || noObservation) {
			t.Assignee = f.names[p.AssignmentID]
			t.addDependencies(tasks[p.Task], numbers)
			t.addProgress(p, numbers)
		}
		panel.Tasks = append(panel.Tasks, t)
	}
	panel.Version = panel.version()
	panel.ObservedAt = progress.Freshness.ObservedAt
	if data, err := json.Marshal(panel); err != nil || len(data) > maxSharedTaskBytes {
		return sharedTaskPanel{}, errShareTasksLimit
	}
	return panel, nil
}

func (p sharedTaskPanel) version() string {
	p.Version, p.ObservedAt = "", time.Time{}
	return referenceDigest("", sharedTaskRules, p)
}

// Stage can come from an acceptance decision. Unknown values must not
// introduce arbitrary strings into either the detail or the count keys.
func sharedTaskStage(stage string, stale bool) string {
	if stale && stage == "not_started" {
		return "unknown"
	}
	switch stage {
	case "container", "cancelled", "not_started", "waiting_dependencies", "waiting_dependency_verification",
		"waiting_dispatch", "preparing", "executing", "needs_check", "checking_authority",
		"checking_publication", "submitting_delivery", "awaiting_acceptance", "awaiting_automatic_handoff",
		"accepted", "ready_for_review", "needs_verification", "changes_requested", "rework_pending",
		"supplemental_verification", "reworking", "native_review", "awaiting_review", "merge_pending",
		"merged_awaiting_verification", "merged_awaiting_task_completion", "source_completed_awaiting_settlement",
		"finalizing", "stopping", "stopped", "completed", "native_completed":
		return stage
	}
	return "unknown"
}

func (t *sharedTask) addDependencies(task taskapi.Task, numbers map[taskapi.TaskRef]int) {
	if task.Parent != nil {
		t.Parent = numbers[*task.Parent]
	}
	for _, r := range task.Relations {
		if r.Kind != "blocked_by" {
			continue
		}
		if r.Target == nil || r.UnresolvedTargetID != "" || numbers[*r.Target] == 0 {
			t.ExternalDependency = true
			continue
		}
		t.DependsOn = append(t.DependsOn, numbers[*r.Target])
	}
	slices.Sort(t.DependsOn)
	t.DependsOn = slices.Compact(t.DependsOn)
}

func (t *sharedTask) addProgress(p *collaboration.TaskProgress, numbers map[taskapi.TaskRef]int) {
	if d := p.Delivery; d != nil {
		t.Delivery = &sharedTaskDelivery{Acceptance: "unknown", VersionVerified: d.VersionVerified}
		switch d.Acceptance {
		case "pending", "accepted", "ready_for_review", "needs_verification", "changes_requested", "legacy_completed", "automatic_completed":
			t.Delivery.Acceptance = d.Acceptance
		}
	}
	if p.Stage == "native_review" || p.Native != nil && p.Native.ReviewPending {
		t.Review = "pending"
	}
	if c := p.Code; c != nil {
		if n := len(c.Reviews); n > 0 {
			r := c.Reviews[n-1]
			switch {
			case r.State == "saved" && r.Snapshot != nil && r.Snapshot.State == codeapi.ReviewOpen:
				t.Review = "open"
			case r.State == "pending":
				t.Review = "pending"
			default:
				t.Review = "unknown"
			}
		}
		if n := len(c.Merges); n > 0 {
			m := c.Merges[n-1]
			switch m.State {
			case codeapi.MergeApplied:
				if m.Receipt != nil && m.Receipt.Result != nil {
					t.Merge, t.Review = "merged", "merged"
				} else {
					t.Merge = "unknown"
				}
			case codeapi.MergePending, codeapi.MergeRejected, codeapi.MergeNotApplied:
				t.Merge = string(m.State)
			default:
				t.Merge = "unknown"
			}
		}
		if c.Completion != nil && c.Completion.ResultVerified {
			t.ResultVerification = "verified"
		}
	}
	for _, r := range p.Reasons {
		var blocker string
		switch r.Code {
		case "dependency_incomplete":
			if r.Task != nil && numbers[*r.Task] != 0 {
				t.BlockedBy = append(t.BlockedBy, numbers[*r.Task])
			}
			blocker = "dependency"
		case "dependency_outside_scope", "dependency_unresolved":
			blocker = "dependency"
		case "dependency_version_missing", "dependency_version_unavailable", "merge_result_verification_pending", "merge_result_verification_failed_or_pending":
			blocker = "verification"
		case "post_merge_verification_failed":
			t.ResultVerification, blocker = "failed", "verification"
		case "human_answer_pending":
			blocker = "waiting_answer"
		case "execution_paused", "dispatch_paused", "dispatch_disabled", "collaboration_ended", "task_stopped", "parallel_capacity":
			blocker = r.Code
		case codeapi.ReviewDraft, codeapi.NativeChecksFailed, codeapi.NativeChecksPending, codeapi.NativeApprovalRequired, codeapi.NativeGateUnknown:
			blocker = r.Code
		case "source_stale", "candidate_changed":
			if t.Review == "open" {
				t.Review = "unknown"
			}
			if r.Code == "candidate_changed" {
				blocker = "needs_check"
			}
		case "task_observation_missing", "ready_unobserved", "task_completion_pending":
			continue
		default:
			blocker = "needs_check"
		}
		if blocker != "" {
			t.Blockers = append(t.Blockers, blocker)
		}
	}
	slices.Sort(t.BlockedBy)
	t.BlockedBy = slices.Compact(t.BlockedBy)
	slices.Sort(t.Blockers)
	t.Blockers = slices.Compact(t.Blockers)
}
